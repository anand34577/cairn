package acceptance

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"cairn/internal/brain"
	"cairn/internal/testkit"
)

// AT-23: every limit in section 1.6 of the requirements. Slow 3G (Q-05) is
// measured in a real browser by web/tests.
func TestAT23_Program(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "cairn")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	build := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", exe, "cairn/cmd/cairn")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	info, _ := os.Stat(exe)
	size := float64(info.Size()) / 1e6
	t.Logf("Q-01 size: %.1f MB of 40", size)
	if size > 40 {
		t.Error("too large")
	}

	start := func(round int) (time.Duration, *exec.Cmd, string) {
		addr := fmt.Sprintf("127.0.0.1:%d", 18700+round)
		c := exec.Command(exe, "serve")
		c.Env = append(os.Environ(), "CAIRN_HOME="+filepath.Join(dir, "home"), "CAIRN_CHANNELS_WEB_LISTEN="+addr)
		began := time.Now()
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		for time.Since(began) < 10*time.Second {
			if res, err := http.Get("http://" + addr + "/"); err == nil {
				res.Body.Close()
				return time.Since(began), c, addr
			}
			time.Sleep(5 * time.Millisecond)
		}
		_ = c.Process.Kill()
		t.Fatal("did not start")
		return 0, nil, ""
	}
	var times []time.Duration
	for i := range 5 {
		d, c, addr := start(i)
		times = append(times, d)
		if i == 4 {
			time.Sleep(8 * time.Second) // let it become idle
			if mb := memory(t, c.Process.Pid); mb > 0 {
				t.Logf("Q-02 memory while idle: %.1f MB of 80", mb)
				if mb > 80 {
					t.Error("too much memory")
				}
			}
			t.Logf("Q-04 first page load: %.1f KB of 200", firstLoad(t, addr))
			if kb := firstLoad(t, addr); kb > 200 || kb < 50 {
				t.Errorf("first page load is %.1f KB", kb)
			}
		}
		_ = c.Process.Kill()
		_ = c.Wait()
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	t.Logf("Q-03 start until the page answers: %v (slowest %v) of 1s", times[2].Round(time.Millisecond), times[4].Round(time.Millisecond))
	if times[2] > time.Second {
		t.Error("starts too slowly")
	}
}

func memory(t *testing.T, pid int) float64 {
	if runtime.GOOS == "windows" {
		out, err := exec.Command("powershell", "-NoProfile", "-Command", fmt.Sprintf("(Get-Process -Id %d).WorkingSet64", pid)).Output()
		if err != nil {
			t.Fatal(err)
		}
		var n float64
		fmt.Sscan(strings.TrimSpace(string(out)), &n)
		return n / 1e6
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	_, rest, _ := strings.Cut(string(b), "VmRSS:")
	var kb float64
	fmt.Sscan(strings.TrimSpace(rest), &kb)
	return kb / 1000
}

func firstLoad(t *testing.T, addr string) float64 {
	total := 0
	var page string
	get := func(path string) string {
		r, _ := http.NewRequest("GET", "http://"+addr+path, nil)
		r.Header.Set("Accept-Encoding", "gzip")
		res, err := http.DefaultTransport.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		total += len(raw)
		if res.Header.Get("Content-Encoding") == "gzip" {
			z, err := gzip.NewReader(strings.NewReader(string(raw)))
			if err != nil {
				t.Fatal(err)
			}
			raw, _ = io.ReadAll(z)
		}
		return string(raw)
	}
	page = get("/")
	for _, part := range strings.Split(page, `"`) {
		if strings.HasPrefix(part, "/assets/") || part == "/icon.svg" {
			get(part)
		}
	}
	return float64(total) / 1000
}

// The fixed part is what every request carries, whatever was asked.
func TestAT23_Request(t *testing.T) {
	k := newKit(t, priced)
	size := 0
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		tools, _ := json.Marshal(r.Tools)
		size = len(r.System) + len(tools)
		return brain.Reply{Text: "ok"}, nil
	})
	k.until(k.ask(k.chat(), "hi").ID, "finished")
	// English text is about four bytes a token; three is the cautious count.
	t.Logf("Q-06 fixed part: about %d tokens of 4000", size/3)
	if size == 0 || size/3 > 4000 {
		t.Error("too long")
	}
}

func TestAT23_OwnDelay(t *testing.T) {
	k := newKit(t, priced+"limits: { month: 1000 }\n")
	k.script(func(context.Context, brain.Request) (brain.Reply, error) { return brain.Reply{Text: "ok"}, nil })
	var times []time.Duration
	for range 40 {
		chat := k.chat()
		began := time.Now()
		x := k.ask(chat, "hi")
		for k.task(x.ID).State != "finished" {
			time.Sleep(200 * time.Microsecond)
		}
		times = append(times, time.Since(began))
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	t.Logf("Q-07 own delay per step: %v (95%% within %v) of 50ms", times[20].Round(time.Microsecond), times[37].Round(time.Microsecond))
	if times[20] > 50*time.Millisecond {
		t.Error("too slow")
	}
}

func TestAT23_ManyTasks(t *testing.T) {
	k := newKit(t, priced)
	agent, chat, month := k.agent(), k.chat(), k.cfg.Current().Month()
	k.close()
	testkit.Fill(t, filepath.Join(k.dir, "cairn.db"), k.owner.ID, agent, chat, month, 100_000)
	k.open()
	b := k.browser()
	var times []time.Duration
	for range 9 {
		began := time.Now()
		code, body := b.call("GET", "/tasks?limit=50", nil)
		times = append(times, time.Since(began))
		var l struct{ Recent []json.RawMessage }
		if json.Unmarshal(body, &l) != nil || code != 200 || len(l.Recent) != 50 {
			t.Fatalf("%d %.200s", code, body)
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	t.Logf("Q-08 Today with 100,000 tasks: %v (slowest %v) of 200ms", times[4].Round(time.Millisecond), times[8].Round(time.Millisecond))
	if times[4] > 200*time.Millisecond {
		t.Error("too slow")
	}
}
