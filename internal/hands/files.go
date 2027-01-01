package hands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"cairn/internal/brain"
	"cairn/internal/gate"
	"cairn/internal/proof"
	"cairn/internal/store"
)

const (
	mostFile = 50 << 20 // the largest file to read
	mostList = 500
)

// Refusal codes for places.
const (
	NoFolder     = "no_folder"
	OutsideSpace = "place"
	ReadOnly     = "read_only"
)

func same(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// inside reports whether path is folder or below it.
func inside(folder, path string) bool {
	folder, path = filepath.Clean(folder), filepath.Clean(path)
	if same(folder, path) {
		return true
	}
	end := folder
	if !strings.HasSuffix(end, string(filepath.Separator)) {
		end += string(filepath.Separator)
	}
	return len(path) > len(end) && same(path[:len(end)], end)
}

// spot is a checked place: a real path inside a shared folder.
type spot struct {
	path   string
	folder store.Folder
}

// where finds the shared folder a path belongs to. Links that lead out of the
// folder are refused, because the real place decides.
func (e *Env) where(path string) (spot, string) {
	if len(e.Folders) == 0 {
		return spot{}, NoFolder
	}
	path = strings.TrimSpace(path)
	full := filepath.Clean(filepath.FromSlash(path))
	if !filepath.IsAbs(full) {
		// "Trip/a.jpg" means the folder called Trip, or a place in the first folder.
		first, rest, _ := strings.Cut(full, string(filepath.Separator))
		full = filepath.Join(e.Folders[0].Path, full)
		for _, f := range e.Folders {
			if same(filepath.Base(f.Path), first) {
				full = filepath.Join(f.Path, rest)
				break
			}
		}
	}
	for _, f := range e.Folders {
		if !inside(f.Path, full) {
			continue
		}
		rel, err := filepath.Rel(f.Path, full)
		if err != nil || !filepath.IsLocal(rel) {
			return spot{}, OutsideSpace
		}
		realFolder, err := filepath.EvalSymlinks(f.Path)
		if err != nil {
			return spot{}, OutsideSpace
		}
		// The part of the path that exists must really be inside.
		for p := full; ; p = filepath.Dir(p) {
			if realPath, err := filepath.EvalSymlinks(p); err == nil {
				if !inside(realFolder, realPath) {
					return spot{}, OutsideSpace
				}
				break
			}
			if _, err := os.Lstat(p); err == nil || same(p, f.Path) { // a link that leads nowhere
				return spot{}, OutsideSpace
			}
		}
		return spot{full, f}, ""
	}
	return spot{}, OutsideSpace
}

// Allowed reports whether a path may be changed.
func (e *Env) Allowed(path string) bool {
	s, code := e.where(path)
	return code == "" && s.folder.CanChange
}

type pathsIn struct {
	Path   string
	Folder string
	Paths  []string
	Moves  []struct{ From, To string }
	Text   string
	From   int
}

func (p pathsIn) all() []string {
	list := append([]string{}, p.Paths...)
	if p.Path != "" {
		list = append(list, p.Path)
	}
	if p.Folder != "" {
		list = append(list, p.Folder)
	}
	for _, m := range p.Moves {
		list = append(list, m.From, m.To)
	}
	return list
}

// PlaceToLook refuses paths that are not shared.
func PlaceToLook(e *Env, in json.RawMessage) string {
	for _, p := range parse[pathsIn](in).all() {
		if _, code := e.where(p); code != "" {
			return code
		}
	}
	return ""
}

// PlaceToChange refuses paths that may not be changed.
func PlaceToChange(e *Env, in json.RawMessage) string {
	for _, p := range parse[pathsIn](in).all() {
		s, code := e.where(p)
		if code != "" {
			return code
		}
		if !s.folder.CanChange {
			return ReadOnly
		}
		if same(s.path, filepath.Clean(s.folder.Path)) {
			return OutsideSpace // never the shared folder itself
		}
	}
	return ""
}

func pathCard(e *Env, in json.RawMessage) []Field {
	p := parse[pathsIn](in)
	var out []Field
	for i, x := range p.all() {
		if i == 10 {
			out = append(out, Field{Name: "more", Value: fmt.Sprint(len(p.all()) - 10)})
			break
		}
		out = append(out, Field{Name: "file", Value: x})
	}
	return out
}

// FileTools returns the abilities that work with files.
func FileTools() []*Tool {
	path := P("string", "Path, starting with the shared folder's name")
	return []*Tool{
		{Name: "file.list", Kind: gate.Look, Enabled: true, Private: true, Place: PlaceToLook, Run: fileList,
			About:  "List a folder: names, sizes, dates, and when a photo was taken. Without a folder, lists the shared folders.",
			Schema: object("", map[string]any{"folder": path})},
		{Name: "file.read", Kind: gate.Look, Enabled: true, Private: true, Outside: true, Place: PlaceToLook, Run: fileRead,
			About:  "Read a text, PDF, Word, Excel, CSV, calendar or picture file.",
			Schema: object("path", map[string]any{"path": path})},
		{Name: "file.find", Kind: gate.Look, Enabled: true, Private: true, Outside: true, Place: PlaceToLook, Run: fileFind,
			About:  "Find files by words in their name or text.",
			Schema: object("text", map[string]any{"text": P("string", "Words to look for"), "folder": path})},
		{Name: "file.write", Kind: gate.Undoable, Enabled: true, Repeatable: true, Place: PlaceToChange, Card: pathCard, Run: fileWrite,
			About:  "Create or replace a file. The ending decides the kind. For .docx give Markdown text, for .xlsx give CSV text (simple formulas such as =SUM(B2:B9) work), for .ics a calendar. Never for .pdf or pictures.",
			Schema: object("path text", map[string]any{"path": path, "text": P("string", "The whole content")})},
		{Name: "file.move", Kind: gate.Undoable, Enabled: true, Repeatable: true, Place: PlaceToChange, Card: pathCard, Run: fileMove,
			About: "Move or rename files. Give all of them in one call. Never replaces an existing file.",
			Schema: object("moves", map[string]any{"moves": map[string]any{"type": "array", "minItems": 1, "maxItems": 1000,
				"items": object("from to", map[string]any{"from": path, "to": path})}})},
		{Name: "file.trash", Kind: gate.Undoable, Enabled: true, Repeatable: true, Place: PlaceToChange, Card: pathCard, Run: fileTrash,
			About:  "Put files in Cairn's trash. They can be brought back for 30 days.",
			Schema: object("paths", map[string]any{"paths": map[string]any{"type": "array", "minItems": 1, "maxItems": 1000, "items": path}})},
		{Name: "file.delete", Kind: gate.Careful, Final: true, Enabled: true, Repeatable: true, Place: PlaceToChange, Card: pathCard, Run: fileDelete,
			About:  "Delete files for ever. Use file__trash unless the owner asked for this.",
			Schema: object("paths", map[string]any{"paths": map[string]any{"type": "array", "minItems": 1, "maxItems": 1000, "items": path}})},
	}
}

var takenRule = regexp.MustCompile(`(\d{4}):(\d{2}):(\d{2}) (\d{2}:\d{2}:\d{2})`)

// taken reads when a photo was made, from the first part of the file.
func taken(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".tif", ".tiff", ".heic":
	default:
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, 64<<10)
	n, _ := f.Read(b)
	if m := takenRule.FindSubmatch(b[:n]); m != nil {
		return fmt.Sprintf("%s-%s-%s %s", m[1], m[2], m[3], m[4])
	}
	return ""
}

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

func fileProblem(err error) (Result, error) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return failed("not_there", "There is no such file or folder.")
	case errors.Is(err, fs.ErrPermission):
		return failed("no_access", "The computer does not allow this.")
	}
	return failed("file_problem", "%v", err)
}

func fileList(_ context.Context, e *Env, in json.RawMessage) (Result, error) {
	p := parse[pathsIn](in)
	var b strings.Builder
	if p.Folder == "" {
		if len(e.Folders) == 0 {
			return failed(NoFolder, "The owner has not shared any folder yet. They can add one in Settings.")
		}
		for _, f := range e.Folders {
			mode := "read and change"
			if !f.CanChange {
				mode = "read only"
			}
			fmt.Fprintf(&b, "%s (%s) %s\n", filepath.Base(f.Path), mode, f.Path)
		}
		return Result{Text: b.String()}, nil
	}
	s, code := e.where(p.Folder)
	if code != "" {
		return failed(code, "This place is not shared.")
	}
	list, err := os.ReadDir(s.path)
	if err != nil {
		return fileProblem(err)
	}
	fmt.Fprintf(&b, "%d entries in %s\n", len(list), s.path)
	for i, d := range list {
		if i == mostList {
			fmt.Fprintf(&b, "… and %d more\n", len(list)-i)
			break
		}
		info, err := d.Info()
		if err != nil {
			continue
		}
		if d.IsDir() {
			fmt.Fprintf(&b, "%s/\n", d.Name())
			continue
		}
		fmt.Fprintf(&b, "%s | %s | changed %s", d.Name(), size(info.Size()), info.ModTime().In(e.Settings.Zone()).Format("2006-01-02 15:04"))
		if t := taken(filepath.Join(s.path, d.Name())); t != "" {
			fmt.Fprintf(&b, " | taken %s", t)
		}
		b.WriteByte('\n')
	}
	return Result{Text: b.String()}, nil
}

func readLimited(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("this is not a file")
	}
	if info.Size() > mostFile {
		return nil, fmt.Errorf("the file is larger than %d MB", mostFile>>20)
	}
	return os.ReadFile(path)
}

func fileRead(_ context.Context, e *Env, in json.RawMessage) (Result, error) {
	s, code := e.where(parse[pathsIn](in).Path)
	if code != "" {
		return failed(code, "This place is not shared.")
	}
	b, err := readLimited(s.path)
	if err != nil {
		return fileProblem(err)
	}
	if pic := AsPicture(b); pic != nil {
		return Result{Picture: pic, Text: "The picture follows."}, nil
	}
	text, err := TextOf(filepath.Base(s.path), b)
	if err != nil {
		return failed("unreadable", "Cairn cannot read this file: %v", err)
	}
	if strings.TrimSpace(text) == "" {
		return failed("unreadable", "The file has no text. It may be empty, or a scan without words.")
	}
	return Result{Text: text}, nil
}

// AsPicture returns a picture the models can see, or nil.
func AsPicture(b []byte) *brain.Picture {
	kind := http.DetectContentType(b)
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		if len(b) <= 5<<20 {
			return &brain.Picture{Type: kind, Data: b}
		}
	}
	return nil
}

func fileFind(ctx context.Context, e *Env, in json.RawMessage) (Result, error) {
	p := parse[pathsIn](in)
	words := strings.Fields(strings.ToLower(p.Text))
	if len(words) == 0 {
		return failed("bad_input", "Give at least one word.")
	}
	var roots []string
	if p.Folder != "" {
		s, code := e.where(p.Folder)
		if code != "" {
			return failed(code, "This place is not shared.")
		}
		roots = []string{s.path}
	} else {
		for _, f := range e.Folders {
			roots = append(roots, f.Path)
		}
	}
	if len(roots) == 0 {
		return failed(NoFolder, "The owner has not shared any folder yet.")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	has := func(s string) bool {
		s = strings.ToLower(s)
		for _, w := range words {
			if !strings.Contains(s, w) {
				return false
			}
		}
		return true
	}
	var found []string
	seen, stopped := 0, false
	enough := errors.New("enough")
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil // links are not followed
			}
			if seen++; ctx.Err() != nil || seen > 20_000 || len(found) >= 100 {
				stopped = true
				return enough
			}
			if has(d.Name()) {
				found = append(found, path)
				return nil
			}
			info, err := d.Info()
			if err != nil || info.Size() > 2<<20 || !readable(path) {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			text, err := TextOf(d.Name(), b)
			if err != nil || !has(text) {
				return nil
			}
			for _, line := range strings.Split(text, "\n") {
				if strings.Contains(strings.ToLower(line), words[0]) {
					path += " | " + short(strings.TrimSpace(line), 160)
					break
				}
			}
			found = append(found, path)
			return nil
		})
	}
	sort.Strings(found)
	out := fmt.Sprintf("%d found in %d files looked at.\n%s", len(found), seen, strings.Join(found, "\n"))
	if stopped {
		out += "\nThe search stopped early. There may be more."
	}
	return Result{Text: out}, nil
}

func fileWrite(_ context.Context, e *Env, in json.RawMessage) (Result, error) {
	p := parse[pathsIn](in)
	s, code := e.where(p.Path)
	if code != "" {
		return failed(code, "This place is not shared.")
	}
	body, err := FileFrom(s.path, p.Text)
	if err != nil {
		return failed("bad_input", "%v", err)
	}
	return e.write(s, body)
}

// ReadFile returns a shared file, or what went wrong.
func (e *Env) ReadFile(path string) ([]byte, string, *Result) {
	s, code := e.where(path)
	if code != "" {
		r, _ := failed(code, "This place is not shared.")
		return nil, "", &r
	}
	b, err := readLimited(s.path)
	if err != nil {
		r, _ := fileProblem(err)
		return nil, "", &r
	}
	return b, filepath.Base(s.path), nil
}

// WriteFile saves bytes into a shared folder, with a copy for undo.
func (e *Env) WriteFile(path string, body []byte) (Result, error) {
	s, code := e.where(path)
	if code != "" {
		return failed(code, "This place is not shared.")
	}
	return e.write(s, body)
}

func (e *Env) write(s spot, body []byte) (Result, error) {
	j, again, err := e.Undo.open(e.RepeatKey)
	if err != nil {
		return Result{}, err
	}
	want := hashBytes(body)
	if !again {
		o := op{Do: "write", Path: s.path, Hash: want}
		if info, err := os.Stat(s.path); err == nil {
			if info.IsDir() {
				return failed("not_there", "There is a folder with this name.")
			}
			if o.Copy, err = j.keep(s.path); err != nil {
				return fileProblem(err)
			}
		}
		j.Ops = []op{o}
		if err := j.save(); err != nil {
			return Result{}, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fileProblem(err)
	}
	if err := writeWhole(s.path, body); err != nil {
		e.Undo.Drop(e.RepeatKey)
		return fileProblem(err)
	}
	r := Result{Looked: true, Found: proof.DidNotHappen, Undo: e.RepeatKey}
	if got, err := hashFile(s.path); err == nil && got == want {
		r.Found = proof.Happened
	}
	word := "Created"
	if j.Ops[0].Copy != "" {
		word = "Replaced"
	}
	r.Text = fmt.Sprintf("%s %s (%s).", word, s.path, size(int64(len(body))))
	return r, nil
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

func fileMove(_ context.Context, e *Env, in json.RawMessage) (Result, error) {
	p := parse[pathsIn](in)
	j, again, err := e.Undo.open(e.RepeatKey)
	if err != nil {
		return Result{}, err
	}
	if !again {
		sources, targets := map[string]bool{}, map[string]bool{}
		fold := func(s string) string {
			if same("a", "A") {
				return strings.ToLower(s)
			}
			return s
		}
		for _, m := range p.Moves {
			from, code := e.where(m.From)
			to, code2 := e.where(m.To)
			if code != "" || code2 != "" {
				return failed(OutsideSpace, "This place is not shared.")
			}
			info, err := os.Lstat(from.path)
			if err != nil {
				return failed("not_there", "There is no file %s. Nothing was moved.", m.From)
			}
			if !info.Mode().IsRegular() {
				return failed("bad_input", "%s is not a file. Nothing was moved.", m.From)
			}
			if targets[fold(to.path)] || sources[fold(from.path)] {
				return failed("bad_input", "%s appears twice. Nothing was moved.", m.To)
			}
			sources[fold(from.path)], targets[fold(to.path)] = true, true
			h, err := hashFile(from.path)
			if err != nil {
				return fileProblem(err)
			}
			j.Ops = append(j.Ops, op{Do: "move", Path: to.path, From: from.path, Hash: h})
		}
		for _, o := range j.Ops {
			if exists(o.Path) && !sources[fold(o.Path)] {
				return failed("taken", "%s already exists. Nothing was moved.", o.Path)
			}
		}
		if err := j.save(); err != nil {
			return Result{}, err
		}
	}
	// Step aside first, then take the new names. After a crash, each file is
	// found under its old, its temporary or its new name.
	var problem error
	for i, o := range j.Ops {
		if h, err := hashFile(o.Path); err == nil && h == o.Hash && !exists(o.From) && !exists(aside(o.Path, i)) {
			continue
		}
		if exists(aside(o.Path, i)) {
			continue
		}
		if problem = os.MkdirAll(filepath.Dir(o.Path), 0o755); problem == nil {
			problem = moveFile(o.From, aside(o.Path, i))
		}
		if problem != nil {
			break
		}
	}
	if problem == nil {
		for i, o := range j.Ops {
			if exists(aside(o.Path, i)) {
				if exists(o.Path) {
					problem = ErrTaken
				} else {
					problem = os.Rename(aside(o.Path, i), o.Path)
				}
				if problem != nil {
					break
				}
			}
		}
	}
	if problem != nil { // put everything back
		for i := range j.Ops {
			o := j.Ops[i]
			switch {
			case exists(aside(o.Path, i)) && !exists(o.From):
				_ = moveFile(aside(o.Path, i), o.From)
			case !exists(o.From):
				if h, err := hashFile(o.Path); err == nil && h == o.Hash {
					_ = moveFile(o.Path, o.From)
				}
			}
		}
		back := true
		for _, o := range j.Ops {
			back = back && exists(o.From)
		}
		if back {
			e.Undo.Drop(e.RepeatKey)
			return failed("file_problem", "%v. Every file is back where it was.", problem)
		}
		return Result{Failed: true, Reason: "file_problem", Undo: e.RepeatKey, Text: fmt.Sprintf("%v. Some files may have moved.", problem)}, ErrUnsure
	}
	good := 0
	for _, o := range j.Ops {
		if h, err := hashFile(o.Path); err == nil && h == o.Hash {
			good++
		}
	}
	r := Result{Looked: true, Found: proof.DidNotHappen, Undo: e.RepeatKey, Text: fmt.Sprintf("%d of %d files have their new place.", good, len(j.Ops))}
	if good == len(j.Ops) {
		r.Found = proof.Happened
	}
	return r, nil
}

func fileTrash(_ context.Context, e *Env, in json.RawMessage) (Result, error) {
	j, again, err := e.Undo.open(e.RepeatKey)
	if err != nil {
		return Result{}, err
	}
	if !again {
		for i, x := range parse[pathsIn](in).Paths {
			s, _ := e.where(x)
			info, err := os.Lstat(s.path)
			if err != nil || !info.Mode().IsRegular() {
				return failed("not_there", "There is no file %s. Nothing was moved to the trash.", x)
			}
			h, err := hashFile(s.path)
			if err != nil {
				return fileProblem(err)
			}
			j.Ops = append(j.Ops, op{Do: "trash", Path: s.path, Copy: fmt.Sprintf("%d.copy", i), Hash: h})
		}
		if err := j.save(); err != nil {
			return Result{}, err
		}
	}
	good := 0
	for _, o := range j.Ops {
		kept := filepath.Join(j.dir, o.Copy)
		if !exists(kept) {
			if err := copyFile(o.Path, kept); err != nil {
				continue
			}
		}
		if h, err := hashFile(kept); err != nil || h != o.Hash {
			continue
		}
		if exists(o.Path) {
			if h, err := hashFile(o.Path); err != nil || h != o.Hash || os.Remove(o.Path) != nil {
				continue
			}
		}
		good++
	}
	r := Result{Looked: true, Found: proof.DidNotHappen, Undo: e.RepeatKey, Text: fmt.Sprintf("%d of %d files are in the trash. They can be brought back for 30 days.", good, len(j.Ops))}
	if good == len(j.Ops) {
		r.Found = proof.Happened
	}
	return r, nil
}

func fileDelete(_ context.Context, e *Env, in json.RawMessage) (Result, error) {
	paths := parse[pathsIn](in).Paths
	j, again, err := e.Undo.open(e.RepeatKey)
	if err != nil {
		return Result{}, err
	}
	defer e.Undo.Drop(e.RepeatKey)
	if !again {
		for _, x := range paths {
			s, _ := e.where(x)
			if info, err := os.Lstat(s.path); err != nil || !info.Mode().IsRegular() {
				return failed("not_there", "There is no file %s. Nothing was deleted.", x)
			}
			j.Ops = append(j.Ops, op{Do: "delete", Path: s.path})
		}
		if err := j.save(); err != nil {
			return Result{}, err
		}
	}
	gone := 0
	for _, o := range j.Ops {
		_ = os.Remove(o.Path)
		if !exists(o.Path) {
			gone++
		}
	}
	r := Result{Looked: true, Found: proof.DidNotHappen, Text: fmt.Sprintf("%d of %d files are deleted.", gone, len(j.Ops))}
	if gone == len(j.Ops) {
		r.Found = proof.Happened
	}
	return r, nil
}

// readable reports whether a name looks like something with text in it.
func readable(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".txt", ".md", ".csv", ".json", ".yaml", ".yml", ".xml", ".html", ".htm", ".ics", ".log", ".docx", ".xlsx", ".pdf", ".tex", ".srt", ".ini", ".toml", ".go", ".py", ".js", ".ts", "":
		return true
	}
	return false
}

func looksLikeText(b []byte) bool {
	head := b[:min(len(b), 8000)]
	return bytes.IndexByte(head, 0) < 0 && (utf8.Valid(b) || bytes.Count(head, []byte{0xFF, 0xFE}) == 0 && utf8.Valid(head[:max(0, len(head)-4)]))
}
