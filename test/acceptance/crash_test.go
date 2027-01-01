package acceptance

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// AT-08: the real program is killed again and again in the middle of its work.
// Every file is written once, nothing is lost, and the history stays whole.
func TestAT08_KilledManyTimes(t *testing.T) {
	t.Parallel()
	const files = 25
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Messages []struct{ Role string }
			Tools    []json.RawMessage
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		n := 0
		for _, x := range in.Messages {
			if x.Role == "tool" {
				n++
			}
		}
		time.Sleep(15 * time.Millisecond)
		w.Header().Set("Content-Type", "text/event-stream")
		say := func(delta any, finish string) {
			c := m{"index": 0, "delta": delta}
			if finish != "" {
				c["finish_reason"] = finish
			}
			b, _ := json.Marshal(m{"id": "x", "object": "chat.completion.chunk", "model": "m", "choices": []any{c}})
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		if n < files {
			args, _ := json.Marshal(m{"path": fmt.Sprintf("Trip/file %02d.txt", n), "text": fmt.Sprint("number ", n)})
			say(m{"role": "assistant", "tool_calls": []any{m{"index": 0, "id": fmt.Sprintf("c%d", n), "type": "function", "function": m{"name": "file__write", "arguments": string(args)}}}}, "")
			say(m{}, "tool_calls")
		} else {
			say(m{"role": "assistant", "content": "All files are written."}, "")
			say(m{}, "stop")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer ai.Close()

	dir := t.TempDir()
	home, trip := filepath.Join(dir, "home"), filepath.Join(dir, "Trip")
	for _, d := range []string{home, trip} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// What a crash in the middle of writing leaves behind.
	if err := os.WriteFile(filepath.Join(trip, ".cairn-1-77.part"), []byte("num"), 0o600); err != nil {
		t.Fatal(err)
	}
	yaml := fmt.Sprintf("version: 1\nlimits: { steps: 200 }\nmodels:\n  local: { type: openai-style, model: m, url: '%s/v1' }\nuse: { tasks: local }\nchannels: { web: { listen: '127.0.0.1:18761' } }\n", ai.URL)
	if err := os.WriteFile(filepath.Join(home, "cairn.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "cairn")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", exe, "cairn/cmd/cairn").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	run := func(args ...string) *exec.Cmd {
		c := exec.Command(exe, args...)
		c.Env = append(os.Environ(), "CAIRN_HOME="+home)
		return c
	}
	start := func() (*exec.Cmd, string) {
		c := run("serve")
		out, _ := c.StdoutPipe()
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			if _, secret, ok := strings.Cut(lines.Text(), "#sign-in="); ok {
				go func() {
					for lines.Scan() {
					}
				}()
				return c, strings.TrimSpace(secret)
			}
		}
		t.Fatal("it did not start")
		return nil, ""
	}
	k := &kit{t: t}
	c, secret := start()
	b := k.signIn("http://127.0.0.1:18761", secret)
	b.do("POST", "/folders", m{"path": trip, "can_change": true}, nil)
	var chat struct{ ID string }
	b.do("POST", "/chats", m{}, &chat)
	var asked struct{ Task struct{ ID string } }
	b.do("POST", "/chats/"+chat.ID+"/messages", m{"text": "Write the files"}, &asked)
	for range 12 {
		time.Sleep(time.Duration(20+rand.Intn(160)) * time.Millisecond)
		_ = c.Process.Kill()
		_ = c.Wait()
		c, _ = start()
	}
	defer func() { _ = c.Process.Kill(); _ = c.Wait() }()
	var story struct {
		Task  struct{ State, Outcome, Reason string }
		Steps []struct{ Kind, State, Proof, Reason string }
	}
	for end := time.Now().Add(60 * time.Second); story.Task.State != "finished" && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		b.get("/tasks/"+asked.Task.ID, &story)
	}
	written, cut := 0, 0
	for _, s := range story.Steps {
		if s.Kind == "action" {
			written++
			if s.State != "done" || s.Proof != "checked" {
				t.Errorf("%+v", s)
			}
		} else if s.State != "done" {
			cut++
		}
	}
	list, _ := os.ReadDir(trip)
	if story.Task.Outcome != "done" || written != files || len(list) != files {
		t.Errorf("%+v, %d writes, %d files", story.Task, written, len(list))
	}
	t.Logf("killed 12 times, %d calls to the AI were cut", cut)
	for i := range files {
		if x, _ := os.ReadFile(filepath.Join(trip, fmt.Sprintf("file %02d.txt", i))); string(x) != fmt.Sprint("number ", i) {
			t.Errorf("file %d holds %q", i, x)
		}
	}
	if out, err := run("history", "check").CombinedOutput(); err != nil {
		t.Errorf("%v %s", err, out)
	}
}
