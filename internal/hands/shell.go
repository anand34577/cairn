package hands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"cairn/internal/gate"
)

// ShellPhrase must be typed before a command runs outside a container.
const ShellPhrase = "run on my computer"

type shellIn struct {
	Command string
	Folder  string
	Change  bool
}

// ShellTools returns the command ability for the chosen setting, or nothing.
func ShellTools(mode string) []*Tool {
	card := func(_ *Env, in json.RawMessage) []Field {
		p := parse[shellIn](in)
		out := []Field{{Name: "command", Value: p.Command}}
		if p.Folder != "" {
			out = append(out, Field{Name: "file", Value: p.Folder})
		}
		return out
	}
	place := func(e *Env, in json.RawMessage) string {
		p := parse[shellIn](in)
		if p.Folder == "" {
			return ""
		}
		s, code := e.where(p.Folder)
		if code == "" && p.Change && !s.folder.CanChange {
			return ReadOnly
		}
		return code
	}
	switch mode {
	case "container":
		return []*Tool{{Name: "shell.run", Kind: gate.Careful, Enabled: true, Private: true, Outside: true, Card: card, Place: place, Run: inContainer,
			About:  "Run a command in a fresh container without internet. It sees only one shared folder, at /work.",
			Schema: object("command", map[string]any{"command": P("string", "A sh command"), "folder": P("string", "Shared folder to show at /work"), "change": P("boolean", "True if the command must change files there")})}}
	case "computer":
		return []*Tool{{Name: "shell.run", Kind: gate.Careful, Final: true, Enabled: true, Private: true, Outside: true, Phrase: ShellPhrase, Card: card, Place: place, Run: onComputer,
			About:  "Run a command on the owner's computer, in a shared folder. The owner must type a phrase each time, so use it rarely.",
			Schema: object("command folder", map[string]any{"command": P("string", "The command"), "folder": P("string", "Shared folder to run it in")})}}
	}
	return nil
}

// ContainerArgs are the limits of the container. Tests check them.
func ContainerArgs(image, folder string, change bool, command string) []string {
	args := []string{"run", "--rm", "--init", "--network", "none", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--read-only", "--tmpfs", "/tmp:size=256m",
		"--memory", "512m", "--memory-swap", "512m", "--cpus", "1", "--pids-limit", "128", "--user", "1000:1000", "--log-driver", "none"}
	if folder != "" {
		mount := "type=bind,source=" + folder + ",target=/work"
		if !change {
			mount += ",readonly"
		}
		args = append(args, "--mount", mount, "--workdir", "/work")
	}
	return append(args, image, "sh", "-c", command)
}

func inContainer(ctx context.Context, e *Env, in json.RawMessage) (Result, error) {
	p := parse[shellIn](in)
	folder := ""
	if p.Folder != "" {
		s, code := e.where(p.Folder)
		if code != "" || strings.Contains(s.path, ",") {
			return failed(OutsideSpace, "This place is not shared.")
		}
		folder = s.path
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		if docker, err = exec.LookPath("podman"); err != nil {
			return failed("no_container", "Docker or Podman is needed for commands, and neither was found.")
		}
	}
	probe, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := exec.CommandContext(probe, docker, "version", "--format", "{{.Server.Version}}").Run(); err != nil {
		return failed("no_container", "Docker is installed but not running. Nothing was started.")
	}
	return runCommand(exec.CommandContext(ctx, docker, ContainerArgs(e.Settings.Safety.ShellImage, folder, p.Change, p.Command)...))
}

func onComputer(ctx context.Context, e *Env, in json.RawMessage) (Result, error) {
	p := parse[shellIn](in)
	s, code := e.where(p.Folder)
	if code != "" {
		return failed(code, "This place is not shared.")
	}
	c := exec.CommandContext(ctx, "sh", "-c", p.Command)
	if runtime.GOOS == "windows" {
		c = exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", p.Command)
	}
	c.Dir = s.path
	return runCommand(c)
}

type limited struct {
	bytes.Buffer
	lost int
}

func (l *limited) Write(p []byte) (int, error) {
	if room := 200_000 - l.Len(); room < len(p) {
		l.lost += len(p) - max(room, 0)
		l.Buffer.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return l.Buffer.Write(p)
}

func runCommand(c *exec.Cmd) (Result, error) {
	var out limited
	c.Stdout, c.Stderr, c.WaitDelay = &out, &out, 5*time.Second
	err := c.Run()
	text := strings.ToValidUTF8(out.String(), "�")
	if out.lost > 0 {
		text += fmt.Sprintf("\n[%d more bytes were left out]", out.lost)
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && exit.Exited():
		return failed("command_failed", "The command ended with code %d.\n%s", exit.ExitCode(), text)
	case err != nil:
		return Result{Text: text}, fmt.Errorf("%w: %v", ErrUnsure, err)
	}
	return Result{Text: "The command ended with code 0.\n" + text, Reference: "0"}, nil
}
