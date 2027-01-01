// Package update replaces the program with a newer, signed one. The new
// program is tried on a copy of the data first, and the old one is kept.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Release is what the update address answers. The signature covers version,
// platform and sha256, joined by new lines.
type Release struct {
	Version string          `json:"version"`
	Notes   string          `json:"notes"`
	Files   map[string]File `json:"files"` // for example windows-amd64
}

// File is the program for one platform.
type File struct {
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

// Updater finds and installs releases.
type Updater struct {
	URL, PublicKey string
	Version        string // of the running program
	Program        string // path of the running program
	// Copy puts a copy of all data and settings in a folder.
	Copy func(ctx context.Context, folder string) error
}

// Problems an update can have.
var (
	ErrOff      = errors.New("updates_off")
	ErrUnsigned = errors.New("update_unsigned")
	ErrBroken   = errors.New("update_broken")
	ErrNone     = errors.New("update_none")
)

// Platform names this computer's kind.
func Platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

// Message is the text that a release signature covers.
func Message(version, platform, sum string) []byte {
	return []byte(version + "\n" + platform + "\n" + strings.ToLower(sum))
}

func newer(a, b string) bool {
	part := func(v string) (n [3]int) {
		v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "-")
		for i, x := range strings.SplitN(v, ".", 3) {
			n[i], _ = strconv.Atoi(x)
		}
		return
	}
	x, y := part(a), part(b)
	for i := range 3 {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return strings.Contains(b, "-") && !strings.Contains(a, "-")
}

func get(ctx context.Context, url string, most int64) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://127.0.0.1:") {
		return nil, errors.New("updates come only over https")
	}
	r, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("the update address answered with %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, most+1))
	if err == nil && int64(len(b)) > most {
		err = errors.New("the download is too large")
	}
	return b, err
}

// Look returns a newer release, or ErrNone.
func (u *Updater) Look(ctx context.Context) (Release, error) {
	var r Release
	if u.URL == "" || u.PublicKey == "" {
		return r, ErrOff
	}
	b, err := get(ctx, u.URL, 1<<20)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, err
	}
	if _, ok := r.Files[Platform()]; !ok || !newer(r.Version, u.Version) {
		return r, ErrNone
	}
	return r, nil
}

// Install downloads, checks, tries and installs a release. The program that
// runs now is kept beside it with the ending .old.
func (u *Updater) Install(ctx context.Context, r Release) error {
	f, ok := r.Files[Platform()]
	if !ok {
		return ErrNone
	}
	key, err := base64.StdEncoding.DecodeString(u.PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return ErrOff
	}
	sign, err := base64.StdEncoding.DecodeString(f.Signature)
	if err != nil || !ed25519.Verify(key, Message(r.Version, Platform(), f.SHA256), sign) {
		return ErrUnsigned
	}
	b, err := get(ctx, f.URL, 200<<20)
	if err != nil {
		return err
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != strings.ToLower(f.SHA256) {
		return ErrUnsigned
	}
	next := strings.TrimSuffix(u.Program, ".exe") + ".new"
	if runtime.GOOS == "windows" {
		next += ".exe"
	}
	if err := os.WriteFile(next, b, 0o755); err != nil {
		return err
	}
	defer os.Remove(next)
	if err := u.try(ctx, next, r.Version); err != nil {
		return fmt.Errorf("%w: %v", ErrBroken, err)
	}
	old := u.Program + ".old"
	_ = os.Remove(old)
	if err := os.Rename(u.Program, old); err != nil { // works on Windows while it runs
		return err
	}
	if err := os.Rename(next, u.Program); err != nil {
		_ = os.Rename(old, u.Program)
		return err
	}
	return nil
}

// Back returns to the program that was kept.
func Back(program string) error {
	if _, err := os.Stat(program + ".old"); err != nil {
		return err
	}
	broken := program + ".broken"
	_ = os.Remove(broken)
	if err := os.Rename(program, broken); err != nil {
		return err
	}
	if err := os.Rename(program+".old", program); err != nil {
		_ = os.Rename(broken, program)
		return err
	}
	_ = os.Remove(broken)
	return nil
}

// try starts the new program with a copy of everything and waits until it answers.
func (u *Updater) try(ctx context.Context, program, version string) error {
	dir, err := os.MkdirTemp("", "cairn-try-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := u.Copy(ctx, dir); err != nil {
		return err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := l.Addr().String()
	l.Close()
	return Healthy(ctx, exec.Command(program, "serve"), addr, version, append(os.Environ(), "CAIRN_HOME="+dir, "CAIRN_CHANNELS_WEB_LISTEN="+addr, "CAIRN_TRIAL=1"), true)
}

// Healthy starts a program and waits until it answers with the right version.
// With end set, the program is stopped again.
func Healthy(ctx context.Context, c *exec.Cmd, addr, version string, env []string, end bool) error {
	c.Env = env
	if err := c.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	kill := func() { _ = c.Process.Kill(); <-done }
	limit := time.After(30 * time.Second)
	for {
		select {
		case <-ctx.Done():
			kill()
			return ctx.Err()
		case <-done:
			return errors.New("the new version stopped by itself")
		case <-limit:
			kill()
			return errors.New("the new version did not answer")
		case <-time.After(200 * time.Millisecond):
		}
		res, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + addr + "/api/v1/health")
		if err != nil {
			continue
		}
		var h struct{ App, Version string }
		err = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&h)
		res.Body.Close()
		if err != nil || h.App != "cairn" || h.Version != version {
			kill()
			return errors.New("the new version answers wrongly")
		}
		if end {
			kill()
		}
		return nil
	}
}

// Self returns the path of the running program.
func Self() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}
