// Package backup keeps complete copies: all data, the settings and the
// instructions. Keys are never part of a copy.
//
// A copy is a zip file with data.jsonl (see store.Dump), about.json, and the
// settings files. It works with SQLite and PostgreSQL alike.
package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cairn/internal/config"
	"cairn/internal/store"
)

var settingFiles = []string{"cairn.yaml", "helper.md"}

// About describes a copy.
type About struct {
	Cairn   string `json:"cairn"` // always "backup"
	Version string `json:"version"`
	MadeAt  int64  `json:"made_at"`
	Hash    string `json:"sha256"` // of data.jsonl
}

// Info is one copy in the backup folder.
type Info struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	MadeAt int64  `json:"made_at"`
}

// Keeper makes and restores copies.
type Keeper struct {
	Store    *store.Store
	Settings string // folder
	Folder   string // where copies go
	Version  string
}

// Make writes a copy and proves it by restoring it into an empty database.
func (k *Keeper) Make(ctx context.Context, person string) (Info, error) {
	if err := os.MkdirAll(k.Folder, 0o700); err != nil {
		return Info{}, err
	}
	name := "cairn-" + time.Now().Format("2006-01-02-150405.000") + ".zip"
	path := filepath.Join(k.Folder, name)
	half := path + ".part"
	defer os.Remove(half)
	if err := k.write(ctx, half); err != nil {
		return Info{}, err
	}
	if err := k.Check(ctx, half); err != nil {
		return Info{}, fmt.Errorf("the copy could not be restored: %w", err)
	}
	if err := os.Rename(half, path); err != nil {
		return Info{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Info{}, err
	}
	_ = k.Store.Record(ctx, store.Event{Person: person, Name: "backup.made", Facts: map[string]any{"size": info.Size()}})
	return Info{name, info.Size(), info.ModTime().UnixMilli()}, nil
}

func (k *Keeper) write(ctx context.Context, path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	z := zip.NewWriter(f)
	w, err := z.Create("data.jsonl")
	if err != nil {
		return err
	}
	h := sha256.New()
	if err := k.Store.Dump(ctx, io.MultiWriter(w, h)); err != nil {
		return err
	}
	for _, n := range settingFiles {
		b, err := os.ReadFile(filepath.Join(k.Settings, n))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if w, err = z.Create(n); err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	if w, err = z.Create("about.json"); err != nil {
		return err
	}
	if err := json.NewEncoder(w).Encode(About{"backup", k.Version, time.Now().UnixMilli(), hex.EncodeToString(h.Sum(nil))}); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return f.Sync()
}

func read(z *zip.ReadCloser, name string, most int64) ([]byte, error) {
	f, err := z.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, most))
}

// ErrNotCopy means a file is not one of Cairn's copies, or is damaged.
var ErrNotCopy = errors.New("this file is not a complete Cairn copy")

func open(path string) (*zip.ReadCloser, About, error) {
	var a About
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, a, ErrNotCopy
	}
	b, err := read(z, "about.json", 1<<20)
	if err != nil || json.Unmarshal(b, &a) != nil || a.Cairn != "backup" {
		z.Close()
		return nil, a, ErrNotCopy
	}
	f, err := z.Open("data.jsonl")
	if err != nil {
		z.Close()
		return nil, a, ErrNotCopy
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil || hex.EncodeToString(h.Sum(nil)) != a.Hash {
		z.Close()
		return nil, a, ErrNotCopy
	}
	if b, err := read(z, "cairn.yaml", 4<<20); err == nil {
		if _, err := config.Parse(b, nil); err != nil {
			z.Close()
			return nil, a, err
		}
	}
	return z, a, nil
}

// Check restores a copy into a new, empty database and compares it.
func (k *Keeper) Check(ctx context.Context, path string) error {
	z, a, err := open(path)
	if err != nil {
		return err
	}
	defer z.Close()
	dir, err := os.MkdirTemp(k.Folder, "check-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	db, err := store.Open(filepath.Join(dir, "cairn.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	f, err := z.Open("data.jsonl")
	if err != nil {
		return err
	}
	defer f.Close()
	if err := db.Load(ctx, f); err != nil {
		return err
	}
	h := sha256.New()
	if err := db.Dump(ctx, h); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != a.Hash {
		return errors.New("the restored copy is different")
	}
	return nil
}

// Restore replaces everything with a copy. The engine must not be working.
func (k *Keeper) Restore(ctx context.Context, path string) error {
	z, _, err := open(path)
	if err != nil {
		return err
	}
	defer z.Close()
	f, err := z.Open("data.jsonl")
	if err != nil {
		return err
	}
	defer f.Close()
	if err := k.Store.Load(ctx, f); err != nil {
		return err
	}
	for _, n := range settingFiles {
		b, err := read(z, n, 4<<20)
		if err != nil {
			continue
		}
		had, err := os.ReadFile(filepath.Join(k.Settings, n))
		if err == nil && bytes.Equal(had, b) {
			continue
		}
		if err := os.WriteFile(filepath.Join(k.Settings, n), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// List returns the copies, newest first.
func (k *Keeper) List() ([]Info, error) {
	out := []Info{}
	files, err := os.ReadDir(k.Folder)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		info, err := f.Info()
		if err != nil || !strings.HasPrefix(f.Name(), "cairn-") || !strings.HasSuffix(f.Name(), ".zip") {
			continue
		}
		out = append(out, Info{f.Name(), info.Size(), info.ModTime().UnixMilli()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// Path returns the file of a listed copy. Other names are refused.
func (k *Keeper) Path(name string) (string, error) {
	list, err := k.List()
	if err != nil {
		return "", err
	}
	for _, x := range list {
		if x.Name == name {
			return filepath.Join(k.Folder, name), nil
		}
	}
	return "", store.ErrNotFound
}

// Tidy keeps only the newest copies.
func (k *Keeper) Tidy(keep int) error {
	list, err := k.List()
	if err != nil {
		return err
	}
	for i, x := range list {
		if i >= keep {
			if err := os.Remove(filepath.Join(k.Folder, x.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}
