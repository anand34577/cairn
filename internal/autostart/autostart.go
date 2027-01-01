// Package autostart lets Cairn start together with the computer.
package autostart

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// entry returns the file that starts a program at sign-in on Linux and macOS.
func entry(home, program string) (path, body string) {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", "cairn.plist"), fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Label</key><string>cairn</string><key>ProgramArguments</key><array><string>%s</string><string>serve</string></array><key>RunAtLoad</key><true/></dict></plist>
`, strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(program))
	}
	return filepath.Join(home, ".config", "autostart", "cairn.desktop"), "[Desktop Entry]\nType=Application\nName=Cairn\nExec=\"" + program + "\" serve\nX-GNOME-Autostart-enabled=true\n"
}

func setFile(home, program string, on bool) error {
	path, body := entry(home, program)
	if !on {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(body), 0o644)
}
