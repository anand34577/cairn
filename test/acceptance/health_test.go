package acceptance

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"cairn/internal/app"
)

// AT-02: each part is broken on purpose. The page names it, with a fix.
func TestAT02_BrokenOnPurpose(t *testing.T) {
	t.Parallel()
	g := newTelegram(t)
	k := newKit(t, priced, func(o *app.Options) { o.Telegram = g.URL })
	b := k.browser()
	see := func(code string) {
		t.Helper()
		var h struct {
			Checks []struct{ State, Say, Fix, Code, Place string }
		}
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			b.get("/health", &h)
			for _, c := range h.Checks {
				if c.Code == code {
					if c.Say == "" || c.Fix == "" || c.Place == "" || c.State == "ok" {
						t.Errorf("%+v", c)
					}
					return
				}
			}
		}
		t.Errorf("%s is not shown: %+v", code, h.Checks)
	}
	settings := func(s string) {
		k.must(os.WriteFile(filepath.Join(k.dir, "cairn.yaml"), []byte(s), 0o600))
		_ = k.cfg.Reload() // the program does this by itself every few seconds
	}
	mark := func(name, value string) { k.must(k.db.Mark(t.Context(), name, value)) }

	see("model_untested")
	mark("backup.problem", "disk")
	see("backup_failed")
	mark("clock.last", "99999999999999")
	see("clock_wrong")
	mark("history.problem", "12")
	see("history_changed")
	settings(priced + "telegram: { key: nobody }\n")
	see("telegram_no_key")
	settings("models:\n  main: { type: claude, model: claude-haiku-5-5, key: gone }\nuse: { tasks: main }\n")
	see("model_no_key")
	settings("limits: { month: much }\n")
	see("settings_broken")
	settings("version: 1\n")
	see("model_missing")
}
