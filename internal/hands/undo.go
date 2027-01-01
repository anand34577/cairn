package hands

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Undo keeps copies of files before they change. Each action has one folder,
// named after its repeat key, with a list of what it did.
type Undo struct{ Folder string }

type op struct {
	Do   string `json:"do"`             // write, move or trash
	Path string `json:"path"`           // the file as it is after the action
	From string `json:"from,omitempty"` // where it was
	Copy string `json:"copy,omitempty"` // name of the saved copy
	Hash string `json:"hash,omitempty"` // of the file after the action
}

type journal struct {
	dir string
	Ops []op `json:"ops"`
}

func (u Undo) open(key string) (*journal, bool, error) {
	if key == "" || strings.ContainsAny(key, `/\.`) {
		return nil, false, errors.New("no undo key")
	}
	j := &journal{dir: filepath.Join(u.Folder, key)}
	b, err := os.ReadFile(filepath.Join(j.dir, "ops.json"))
	if err == nil {
		return j, true, json.Unmarshal(b, j)
	}
	return j, false, os.MkdirAll(j.dir, 0o700)
}

func (j *journal) save() error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return writeWhole(filepath.Join(j.dir, "ops.json"), b)
}

func (j *journal) keep(path string) (string, error) {
	name := strconv.Itoa(len(j.Ops)) + ".copy"
	return name, copyFile(path, filepath.Join(j.dir, name))
}

// Drop deletes the copies of an action.
func (u Undo) Drop(key string) {
	if key != "" && !strings.ContainsAny(key, `/\.`) {
		_ = os.RemoveAll(filepath.Join(u.Folder, key))
	}
}

// ErrChanged means a file was changed after the action, so undo would lose work.
var ErrChanged = errors.New("the file changed since")

// ErrTaken means something else is now where the file was.
var ErrTaken = errors.New("another file is in the way")

// Back reverses an action. It checks every file first, so it does everything or nothing.
func (u Undo) Back(key string, allowed func(path string) bool) error {
	j, had, err := u.open(key)
	if err != nil {
		return err
	}
	if !had {
		return fs.ErrNotExist
	}
	leaving := map[string]bool{}
	for _, o := range j.Ops {
		leaving[o.Path] = true
	}
	for _, o := range j.Ops {
		if !allowed(o.Path) || (o.From != "" && !allowed(o.From)) {
			return fs.ErrPermission // the folder is no longer shared with agents
		}
		if o.Do != "trash" {
			if h, err := hashFile(o.Path); err != nil || h != o.Hash {
				return ErrChanged
			}
		}
		if back := o.From; back != "" || o.Do == "trash" {
			if back == "" {
				back = o.Path
			}
			if _, err := os.Lstat(back); err == nil && !leaving[back] {
				return ErrTaken
			}
		}
	}
	// Renamed files step aside first, because names may have been swapped.
	for i, o := range j.Ops {
		if o.Do == "move" {
			if err := os.Rename(o.Path, aside(o.Path, i)); err != nil {
				return err
			}
		}
	}
	for i := len(j.Ops) - 1; i >= 0; i-- {
		o := j.Ops[i]
		switch o.Do {
		case "move":
			if err := os.MkdirAll(filepath.Dir(o.From), 0o755); err != nil {
				return err
			}
			err = moveFile(aside(o.Path, i), o.From)
		case "trash":
			if err := os.MkdirAll(filepath.Dir(o.Path), 0o755); err != nil {
				return err
			}
			err = moveFile(filepath.Join(j.dir, o.Copy), o.Path)
		case "write":
			if o.Copy == "" {
				err = os.Remove(o.Path)
			} else {
				err = copyFile(filepath.Join(j.dir, o.Copy), o.Path)
			}
		}
		if err != nil {
			return err
		}
	}
	u.Drop(key)
	return nil
}

func aside(path string, i int) string { return path + ".cairn-" + strconv.Itoa(i) }

func hashBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

var unfinished = regexp.MustCompile(`^\.cairn-(\d+)-\d+\.part$`)

// beside creates the file that will take the place of another once it is
// complete. It first removes unfinished ones that a crash left in that folder.
// Their names hold the number of the program that made them, so work that is
// going on now is never touched.
func beside(path string) (*os.File, error) {
	dir, own := filepath.Dir(path), strconv.Itoa(os.Getpid())
	list, _ := os.ReadDir(dir)
	for _, f := range list {
		if m := unfinished.FindStringSubmatch(f.Name()); m != nil && m[1] != own {
			_ = os.Remove(filepath.Join(dir, f.Name()))
		}
	}
	return os.CreateTemp(dir, ".cairn-"+own+"-*.part")
}

// writeWhole replaces a file completely or not at all.
func writeWhole(path string, b []byte) error {
	f, err := beside(path)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := beside(to)
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	if _, err = io.Copy(out, in); err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	_ = os.Chtimes(out.Name(), info.ModTime(), info.ModTime())
	return os.Rename(out.Name(), to)
}

// moveFile renames, or copies and checks when the places are on different disks.
func moveFile(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	if err := copyFile(from, to); err != nil {
		return err
	}
	a, errA := hashFile(from)
	b, errB := hashFile(to)
	if errA != nil || errB != nil || a != b {
		_ = os.Remove(to)
		return errors.New("the copy did not match")
	}
	return os.Remove(from)
}
