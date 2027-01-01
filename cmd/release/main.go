// Command release builds Cairn for every platform and signs the result, so that
// installed programs accept it as an update.
//
//	go run ./cmd/release key                      make a signing key
//	go run ./cmd/release build 1.2.0 https://…/   build and sign into dist/
//
// The private key is read from CAIRN_SIGNING_KEY. Keep it away from the project.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"cairn/internal/update"
)

var platforms = []string{"windows-amd64", "windows-arm64", "linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64"}

func main() {
	var err error
	switch a := os.Args[1:]; {
	case len(a) == 1 && a[0] == "key":
		err = key()
	case len(a) == 3 && a[0] == "build":
		err = build(a[1], a[2])
	default:
		err = errors.New("use: release key, or release build <version> <address of the files>")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func key() error {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	fmt.Printf("Private, keep it secret (CAIRN_SIGNING_KEY): %s\nPublic (updates.public_key):                 %s\n",
		base64.StdEncoding.EncodeToString(private.Seed()), base64.StdEncoding.EncodeToString(public))
	return nil
}

func build(version, base string) error {
	if !regexp.MustCompile(`^\d+\.\d+\.\d+(-[a-z0-9.]+)?$`).MatchString(version) {
		return errors.New("the version must look like 1.2.0")
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("CAIRN_SIGNING_KEY")))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("CAIRN_SIGNING_KEY is missing or wrong. Make one with: release key")
	}
	private := ed25519.NewKeyFromSeed(seed)
	if err := os.MkdirAll("dist", 0o755); err != nil {
		return err
	}
	notes, err := os.ReadFile("RELEASE_NOTES.md")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r := update.Release{Version: version, Notes: string(notes), Files: map[string]update.File{}}
	for _, p := range platforms {
		system, chip, _ := strings.Cut(p, "-")
		name := "cairn-" + version + "-" + p
		if system == "windows" {
			name += ".exe"
		}
		c := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w -X main.version="+version, "-o", filepath.Join("dist", name), "./cmd/cairn")
		c.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+system, "GOARCH="+chip)
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		b, err := os.ReadFile(filepath.Join("dist", name))
		if err != nil {
			return err
		}
		h := sha256.Sum256(b)
		sum := hex.EncodeToString(h[:])
		r.Files[p] = update.File{URL: strings.TrimRight(base, "/") + "/" + name, SHA256: sum,
			Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, update.Message(version, p, sum)))}
		fmt.Printf("%s  %.1f MB\n", name, float64(len(b))/1e6)
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join("dist", "release.json"), append(b, '\n'), 0o644)
}
