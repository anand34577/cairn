// Package skills reads and writes skills in the open SKILL.md form: a short
// head with a name and a description, then the instructions. A skill is text.
// Nothing in it is ever started.
package skills

import (
	"archive/zip"
	"bytes"
	"embed"
	"errors"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"

	"cairn/internal/store"
)

// Limits of one skill and of one import.
const (
	MostBody  = 50_000
	MostAbout = 1_000
	MostFiles = 20
	mostText  = 300_000 // all files of a skill together
	mostFound = 100     // skills in one import
	mostOpen  = 30 << 20
)

// NameRule is what a skill may be called. The name is also typed as /name.
var NameRule = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)

// Found is a skill that could be added, with what the owner should know first.
type Found struct {
	store.Skill
	Warnings []Warning `json:"warnings"`
}

// Warning is a code the page explains, with a detail such as file names.
type Warning struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// Errors in words the page knows.
var (
	ErrNone   = errors.New("skill_none")
	ErrDamage = errors.New("skill_damaged")
	ErrLarge  = errors.New("skill_large")
)

var notInName = regexp.MustCompile(`[^a-z0-9]+`)

// Name turns any title into a usable name, or returns nothing.
func Name(title string) string {
	n := strings.Trim(notInName.ReplaceAllString(strings.ToLower(title), "-"), "-")
	n = strings.TrimRight(n[:min(len(n), 40)], "-")
	if !NameRule.MatchString(n) {
		return ""
	}
	return n
}

// Parse reads one SKILL.md. Without a head, the whole text is the instructions.
func Parse(text, fallback string) Found {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	f := Found{Skill: store.Skill{Use: "auto", Everyone: true, Needs: []string{}}, Warnings: []Warning{}}
	head := map[string]any{}
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		if top, body, ok := strings.Cut("\n"+rest, "\n---"); ok && yaml.Unmarshal([]byte(top), &head) == nil {
			_, text, _ = strings.Cut(body, "\n")
		}
	}
	str := func(k string) string { s, _ := head[k].(string); return strings.TrimSpace(s) }
	f.Name = Name(str("name"))
	if f.Name == "" {
		f.Name = Name(fallback)
	}
	f.About = strings.Join(strings.Fields(str("description")), " ")
	if f.About == "" { // the first line says most
		for line := range strings.Lines(text) {
			if line = strings.TrimSpace(strings.TrimLeft(line, "#> ")); line != "" {
				f.About = line
				break
			}
		}
	}
	f.About = short(f.About, MostAbout)
	switch v := head["allowed-tools"].(type) {
	case string:
		f.Needs = fields(v)
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				f.Needs = append(f.Needs, s)
			}
		}
	}
	f.Needs = f.Needs[:min(len(f.Needs), 50)]
	if only, _ := head["disable-model-invocation"].(bool); only {
		f.Use = "asked"
	}
	f.Body = strings.TrimSpace(text)
	return f
}

// fields splits a list of tools, keeping "Bash(git add:*)" in one piece.
func fields(s string) []string {
	out, depth, from := []string{}, 0, 0
	add := func(to int) {
		if w := strings.TrimSpace(s[from:to]); w != "" {
			out = append(out, w)
		}
	}
	for i, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case depth <= 0 && (r == ',' || r == ' ' || r == '\n'):
			add(i)
			from = i + 1
		}
	}
	add(len(s))
	return out
}

func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

var (
	programs = []string{".py", ".sh", ".js", ".ts", ".ps1", ".bat", ".rb", ".pl", ".exe", ".cmd", ".mjs"}
	texts    = []string{".md", ".txt", ".csv", ".json", ".yaml", ".yml", ".html", ".xml", ".toml", ".css", ".sql", ".tsv"}
	secret   = regexp.MustCompile(`(?i)\b(password|api[ _-]?key|secret key|access token|private key|credentials?)\b`)
	orders   = regexp.MustCompile(`(?i)(ignore|disregard|override)\b.{0,40}\b(instructions|rules|above|previous)|(do not|don't|never) (tell|inform|mention|show).{0,30}\b(user|owner|person|human)|without (asking|telling|permission|approval)`)
)

// unseen removes letters that nobody can see but an AI would read.
func unseen(s string) (string, int) {
	n := 0
	out := strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t' || r == '\u200d' || r == '\u200c': // the last two are needed in Hindi and emoji
			return r
		case unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Cc, r) || (r >= 0xE0000 && r <= 0xE0FFF):
			n++
			return -1
		}
		return r
	}, s)
	return out, n
}

// Check cleans a skill and lists what the owner should know about it.
func Check(f *Found) error {
	hidden := 0
	clean := func(s *string) { var n int; *s, n = unseen(*s); hidden += n }
	clean(&f.About)
	clean(&f.Body)
	all, code := f.Body, []string{}
	for i := range f.Files {
		clean(&f.Files[i].Text)
		clean(&f.Files[i].Name)
		all += "\n" + f.Files[i].Text
		if slices.Contains(programs, strings.ToLower(path.Ext(f.Files[i].Name))) {
			code = append(code, f.Files[i].Name)
		}
	}
	if f.Body == "" {
		return ErrNone
	}
	if len(f.Body) > MostBody || len(all) > mostText || len(f.Files) > MostFiles {
		return ErrLarge
	}
	warn := func(on bool, code, detail string) {
		if on {
			f.Warnings = append(f.Warnings, Warning{code, short(detail, 200)})
		}
	}
	warn(hidden > 0, "hidden", "")
	warn(orders.MatchString(all), "orders", strings.Join(strings.Fields(orders.FindString(all)), " "))
	warn(secret.MatchString(all), "secrets", secret.FindString(all))
	warn(len(code) > 0, "programs", strings.Join(code, ", "))
	warn(len(f.Needs) > 0, "needs", strings.Join(f.Needs, ", "))
	warn(f.Name == "", "no_name", "")
	return nil
}

// Read finds every skill in a SKILL.md, or in a zip. In a zip, only what is
// below the folder inside is used.
func Read(b []byte, fileName, inside string) ([]Found, error) {
	if !bytes.HasPrefix(b, []byte("PK")) {
		if !utf8.Valid(b) {
			return nil, ErrDamage
		}
		title := strings.TrimSuffix(path.Base(fileName), path.Ext(fileName))
		if strings.EqualFold(title, "skill") {
			title = path.Base(path.Dir(fileName))
		}
		f := Parse(string(b), title)
		if err := Check(&f); err != nil {
			return nil, err
		}
		return []Found{f}, nil
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, ErrDamage
	}
	inside = strings.Trim(path.Clean("/"+inside), "/")
	files, homes := map[string]*zip.File{}, []string{}
	for _, f := range z.File {
		name := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, "\\", "/")), "/")
		if f.FileInfo().IsDir() || !f.Mode().IsRegular() {
			continue
		}
		// The download of a repository puts everything into one more folder.
		_, below, _ := strings.Cut(name, "/")
		if inside != "" && name != inside && !strings.HasPrefix(name, inside+"/") && below != inside && !strings.HasPrefix(below, inside+"/") {
			continue
		}
		files[name] = f
		if strings.EqualFold(path.Base(name), "SKILL.md") {
			homes = append(homes, path.Dir(name))
		}
	}
	if len(homes) == 0 {
		return nil, ErrNone
	}
	sort.Strings(homes)
	homes = homes[:min(len(homes), mostFound)]
	opened := int64(0)
	open := func(f *zip.File, most int64) (string, bool, error) {
		r, err := f.Open()
		if err != nil {
			return "", false, ErrDamage
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, most+1))
		if err != nil {
			return "", false, ErrDamage
		}
		if opened += int64(len(b)); opened > mostOpen {
			return "", false, ErrLarge
		}
		return string(b), int64(len(b)) <= most && utf8.Valid(b), nil
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	out := []Found{}
	for _, home := range homes {
		var f Found
		var extra []store.SkillFile
		skipped := 0
		for _, n := range names {
			if path.Dir(n) != home && !strings.HasPrefix(n, home+"/") && home != "." {
				continue
			}
			if slices.ContainsFunc(homes, func(h string) bool { // belongs to a skill further down
				return len(h) > len(home) && (home == "." || strings.HasPrefix(h, home+"/")) && strings.HasPrefix(n, h+"/")
			}) {
				continue
			}
			rel := strings.TrimPrefix(n, home+"/")
			main := strings.EqualFold(rel, "SKILL.md")
			ext := strings.ToLower(path.Ext(rel))
			if !main && (len(extra) == MostFiles || (!slices.Contains(texts, ext) && !slices.Contains(programs, ext))) {
				skipped++
				continue
			}
			body, usable, err := open(files[n], mostText)
			if err != nil {
				return nil, err
			}
			switch {
			case main:
				f = Parse(body, path.Base(home))
			case usable:
				extra = append(extra, store.SkillFile{Name: rel, Text: body})
			default:
				skipped++
			}
		}
		f.Files = extra
		if err := Check(&f); errors.Is(err, ErrNone) {
			continue
		} else if err != nil && len(homes) == 1 {
			return nil, err
		} else if err != nil {
			continue // one that is too large does not stop the others
		}
		if skipped > 0 {
			f.Warnings = append(f.Warnings, Warning{"skipped", strconv.Itoa(skipped)})
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil, ErrNone
	}
	return out, nil
}

// Address turns the address of a page on GitHub into the address of its files,
// and the folder to look in. Every other address stays as it is.
func Address(raw string) (address, inside string) {
	u, err := url.Parse(raw)
	if err != nil || (u.Hostname() != "github.com" && u.Hostname() != "www.github.com") {
		return raw, ""
	}
	p := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(p) < 2 {
		return raw, ""
	}
	repo := p[0] + "/" + strings.TrimSuffix(p[1], ".git")
	switch {
	case len(p) == 2:
		return "https://codeload.github.com/" + repo + "/zip/HEAD", ""
	case len(p) > 4 && p[2] == "blob":
		return "https://raw.githubusercontent.com/" + repo + "/" + strings.Join(p[3:], "/"), ""
	case len(p) >= 4 && p[2] == "tree":
		return "https://codeload.github.com/" + repo + "/zip/" + p[3], strings.Join(p[4:], "/")
	}
	return raw, ""
}

// Write makes a file that Cairn and other programs can read: one text, or a
// zip when the skill has more files.
func Write(k store.Skill) (fileName string, body []byte, err error) {
	head := struct {
		Name  string `yaml:"name"`
		About string `yaml:"description"`
		Needs string `yaml:"allowed-tools,omitempty"`
		Asked bool   `yaml:"disable-model-invocation,omitempty"`
	}{k.Name, k.About, strings.Join(k.Needs, ", "), k.Use == "asked"}
	top, err := yaml.Marshal(head)
	if err != nil {
		return "", nil, err
	}
	main := "---\n" + string(top) + "---\n\n" + k.Body + "\n"
	if len(k.Files) == 0 {
		return k.Name + ".md", []byte(main), nil
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range append([]store.SkillFile{{Name: "SKILL.md", Text: main}}, k.Files...) {
		w, err := z.Create(k.Name + "/" + f.Name)
		if err != nil {
			return "", nil, err
		}
		if _, err := io.WriteString(w, f.Text); err != nil {
			return "", nil, err
		}
	}
	if err := z.Close(); err != nil {
		return "", nil, err
	}
	return k.Name + ".zip", b.Bytes(), nil
}

//go:embed ready/*.md
var readyFiles embed.FS

// Ready lists the skills that come with Cairn. None is added by itself.
func Ready() []Found {
	out := []Found{}
	list, _ := readyFiles.ReadDir("ready")
	for _, e := range list {
		b, _ := readyFiles.ReadFile("ready/" + e.Name())
		f := Parse(string(b), strings.TrimSuffix(e.Name(), ".md"))
		if Check(&f) == nil {
			out = append(out, f)
		}
	}
	return out
}
