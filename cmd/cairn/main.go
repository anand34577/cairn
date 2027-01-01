// Command cairn is a personal helper that shows its work.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
	_ "time/tzdata" // Windows has no time zone list of its own

	"cairn/internal/config"
	"cairn/internal/secrets"
)

// version is set when a release is built.
var version = "0.1.0"

const usage = `Cairn, a personal helper that shows its work.

  cairn                          start, and open the page
  cairn serve                    start without opening a browser
  cairn sign-in                  print a new one-time sign-in link
  cairn doctor                   check that everything works
  cairn run <request>            ask for something and wait for the answer
  cairn replay <task>            run a task again without real actions
                                 (--model <name>, --instructions <text>)
  cairn backup [file]            make a backup that was checked by restoring it
  cairn restore <file>           return everything to a backup, or move to this computer
  cairn history [check]          print the whole history, or check that nobody changed it
  cairn database postgres        move the data to PostgreSQL. Reads the address from the input
  cairn database sqlite          move the data back to a file on this computer
  cairn update [back]            install a newer version, or return to the earlier one
  cairn demo                     look around with invented accounts and no AI
  cairn config check             check the settings file
  cairn config explain <name>    describe a setting, its value and its source
  cairn version                  show the version

Add --json for output that programs can read.
`

// Exit codes.
const (
	okay     = 0
	failed   = 1
	wrongUse = 2
	needsYou = 3
)

func main() {
	// Half a sweep more often: small and steady matters more here than speed.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	os.Exit(run(os.Args[1:], os.Stdout))
}

func run(args []string, out io.Writer) int {
	asJSON := false
	var rest []string
	for _, a := range args {
		if a == "--json" {
			asJSON = true
			continue
		}
		rest = append(rest, a)
	}
	say := func(data any, words string) {
		if asJSON {
			b, _ := json.Marshal(data)
			fmt.Fprintln(out, string(b))
			return
		}
		fmt.Fprintln(out, words)
	}
	problem := func(err error) int {
		if asJSON {
			b, _ := json.Marshal(map[string]string{"error": err.Error()})
			fmt.Fprintln(out, string(b))
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		return failed
	}
	command := strings.Join(rest, " ")
	switch {
	case command == "" || command == "serve":
		if err := serve(command == ""); err != nil {
			return problem(err)
		}
	case command == "sign-in":
		link, err := signInLink()
		if err != nil {
			return problem(err)
		}
		say(map[string]string{"link": link}, link+"\n\nThe link works once, within 5 minutes, while Cairn is running.")
	case command == "doctor":
		return doctor(say, asJSON)
	case command == "config check":
		f := folders()
		b, err := os.ReadFile(filepath.Join(f.settings, "cairn.yaml"))
		if errors.Is(err, os.ErrNotExist) {
			say(map[string]bool{"ok": true}, "There is no settings file yet. Cairn creates it at the first start.")
			return okay
		}
		if err == nil {
			_, err = config.Parse(b, os.Environ())
		}
		if err != nil {
			return problem(err)
		}
		say(map[string]bool{"ok": true}, "The settings are valid.")
	case len(rest) == 3 && rest[0] == "config" && rest[1] == "explain":
		m, err := config.Open(folders().settings)
		if err != nil {
			return problem(err)
		}
		s, f, ok := m.Current(), config.Field{}, false
		if f, ok = config.Find(rest[2]); !ok {
			problem(fmt.Errorf("there is no setting called %s", rest[2]))
			return wrongUse
		}
		value, source := s.Values[rest[2]], s.Sources[rest[2]]
		if source == "" {
			source = "not set"
		}
		say(map[string]any{"name": rest[2], "title": f.Title("en"), "help": f.Help("en"), "value": value, "source": source, "default": f.Default},
			fmt.Sprintf("%s\n%s\n\nValue:   %v\nFrom:    %s\nDefault: %v", f.Title("en"), f.Help("en"), value, source, f.Default))
	case command == "version" || command == "--version":
		say(map[string]string{"version": version, "go": runtime.Version(), "platform": runtime.GOOS + "/" + runtime.GOARCH}, fmt.Sprintf("Cairn %s (%s, %s/%s)", version, runtime.Version(), runtime.GOOS, runtime.GOARCH))
	case command == "help" || command == "--help" || command == "-h":
		fmt.Fprint(out, usage)
	case len(rest) > 0:
		code, known := more(rest, say, problem)
		if !known {
			fmt.Fprint(os.Stderr, usage)
		}
		return code
	default:
		fmt.Fprint(os.Stderr, usage)
		return wrongUse
	}
	return okay
}

type places struct{ settings, data, scope string }

func folders() places {
	if home := os.Getenv("CAIRN_HOME"); home != "" {
		if full, err := filepath.Abs(home); err == nil {
			home = full
		}
		h := sha256.Sum256([]byte(home))
		return places{home, home, hex.EncodeToString(h[:4])}
	}
	settings, err := os.UserConfigDir()
	if err != nil {
		settings = "."
	}
	if runtime.GOOS == "windows" {
		return places{filepath.Join(settings, "Cairn"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Cairn"), ""}
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, _ := os.UserHomeDir()
		data = filepath.Join(home, ".local", "share")
	}
	return places{filepath.Join(settings, "cairn"), filepath.Join(data, "cairn"), ""}
}

func openBrowser(link string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", link).Start()
	case "darwin":
		return exec.Command("open", link).Start()
	}
	return exec.Command("xdg-open", link).Start()
}

func alreadyRunning(addr string) bool {
	res, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + addr + "/api/v1/health")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var h struct{ App string }
	return json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&h) == nil && h.App == "cairn"
}

type check struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Say  string `json:"say"`
}

func doctor(say func(any, string), _ bool) int {
	f := folders()
	var list []check
	add := func(name string, err error, good string) bool {
		c := check{name, err == nil, good}
		if err != nil {
			c.Say = err.Error()
		}
		list = append(list, c)
		return err == nil
	}
	code := okay
	cfg, err := config.Open(f.settings)
	if err == nil && cfg.Broken() != nil {
		err = cfg.Broken()
	}
	add("Settings", err, "valid")
	if db, _, err := openStore(); add("Data", err, "opens") {
		n, err := db.VerifyHistory(context.Background())
		if err == nil && n > 0 {
			err = fmt.Errorf("line %d does not match the line before it", n)
		}
		add("History", err, "every line matches")
		db.Close()
	}
	if cfg != nil {
		s := cfg.Current()
		m, ok := s.Models[s.Use.Tasks]
		if !ok {
			add("AI model", errors.New("none chosen yet. Open the page and add one"), "")
			code = needsYou
		} else if m.Key != "" {
			keys, err := secrets.Open(f.settings, f.scope)
			if err == nil {
				_, err = keys.Get(m.Key)
			}
			add("AI key", err, "saved")
		}
		if alreadyRunning(s.Channels.Web.Listen) {
			add("Page", nil, "running at http://"+s.Channels.Web.Listen)
		} else {
			add("Page", nil, "not running")
		}
	}
	var words strings.Builder
	for _, c := range list {
		mark := "ok     "
		if !c.OK {
			mark = "PROBLEM"
			if code == okay {
				code = failed
			}
		}
		fmt.Fprintf(&words, "%s  %-9s %s\n", mark, c.Name, c.Say)
	}
	say(map[string]any{"checks": list}, strings.TrimRight(words.String(), "\n"))
	return code
}
