package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v4"
)

const (
	namePattern  = "^[a-z0-9][a-z0-9-]{0,31}$"
	keptVersions = 50
)

var nameRule = regexp.MustCompile(namePattern)

// Price is what a model costs, in currency units per million tokens.
type Price struct {
	Input  float64 `yaml:"input" json:"input"`
	Reused float64 `yaml:"reused" json:"reused"`
	Output float64 `yaml:"output" json:"output"`
}

// Model is one AI model the owner has set up.
type Model struct {
	Type     string  `yaml:"type" json:"type"`
	Model    string  `yaml:"model" json:"model"`
	URL      string  `yaml:"url" json:"url,omitempty"`
	Key      string  `yaml:"key" json:"-"`
	Price    *Price  `yaml:"price" json:"price,omitempty"`
	Month    float64 `yaml:"month" json:"month,omitempty"`       // most to spend on it each month, 0 for no own limit
	Thinking string  `yaml:"thinking" json:"thinking,omitempty"` // how hard it thinks unless an agent or a chat says otherwise
}

// Hash identifies these exact settings, so an old test is not trusted for new ones.
func (m Model) Hash() string {
	h := sha256.Sum256([]byte(m.Type + "\n" + m.Model + "\n" + m.URL + "\n" + m.Key))
	return hex.EncodeToString(h[:8])
}

// Settings are the values in effect. Never change one: load a new one.
type Settings struct {
	Helper struct {
		Name         string `yaml:"name"`
		Instructions string `yaml:"instructions"`
		Language     string `yaml:"language"`
		TimeZone     string `yaml:"time_zone"`
		Currency     string `yaml:"currency"`
	} `yaml:"helper"`
	Models map[string]Model `yaml:"models"`
	Use    struct {
		Tasks     string   `yaml:"tasks"`
		Jobs      string   `yaml:"jobs"`
		Short     string   `yaml:"short"`
		Fallback  string   `yaml:"fallback"`
		Companies []string `yaml:"companies"`
	} `yaml:"use"`
	Chat struct {
		Tidy   bool `yaml:"tidy"`
		TidyAt int  `yaml:"tidy_at"`
	} `yaml:"chat"`
	Quiet struct {
		From           string `yaml:"from"`
		To             string `yaml:"to"`
		MessagesPerDay int    `yaml:"messages_per_day"`
	} `yaml:"quiet"`
	Block struct {
		Sites     []string `yaml:"sites"`
		Abilities []string `yaml:"abilities"`
	} `yaml:"block"`
	Safety struct {
		LocalOnly     bool   `yaml:"local_only"`
		CarefulReader bool   `yaml:"careful_reader"`
		Shell         string `yaml:"shell"`
		ShellImage    string `yaml:"shell_image"`
	} `yaml:"safety"`
	Search struct {
		Source string `yaml:"source"`
		URL    string `yaml:"url"`
		Key    string `yaml:"key"`
	} `yaml:"search"`
	Telegram struct {
		Key string `yaml:"key"`
	} `yaml:"telegram"`
	Email struct {
		Address    string `yaml:"address"`
		ReadServer string `yaml:"read_server"`
		SendServer string `yaml:"send_server"`
		Key        string `yaml:"key"`
	} `yaml:"email"`
	Voice struct {
		URL         string `yaml:"url"`
		Key         string `yaml:"key"`
		ListenModel string `yaml:"listen_model"`
		SpeakModel  string `yaml:"speak_model"`
		Voice       string `yaml:"voice"`
	} `yaml:"voice"`
	Traces struct {
		URL     string `yaml:"url"`
		Content bool   `yaml:"content"`
	} `yaml:"traces"`
	Updates struct {
		URL       string `yaml:"url"`
		PublicKey string `yaml:"public_key"`
	} `yaml:"updates"`
	Database struct {
		Key string `yaml:"key"`
	} `yaml:"database"`
	Limits struct {
		Month           float64 `yaml:"month"`
		Day             float64 `yaml:"day"`
		Task            float64 `yaml:"task"`
		Steps           int     `yaml:"steps"`
		Minutes         int     `yaml:"minutes"`
		Messages        int     `yaml:"messages"`
		ApprovalMinutes int     `yaml:"approval_minutes"`
	} `yaml:"limits"`
	Channels struct {
		Web struct {
			Listen string `yaml:"listen"`
		} `yaml:"web"`
	} `yaml:"channels"`
	Keep struct {
		TextDays int `yaml:"text_days"`
		Backups  int `yaml:"backups"`
		DiskGB   int `yaml:"disk_gb"`
	} `yaml:"keep"`

	Instructions string            `yaml:"-"` // the text of helper.md
	Version      int64             `yaml:"-"` // grows by one with every change
	Hash         string            `yaml:"-"`
	Sources      map[string]string `yaml:"-"` // path to default, file or environment
	Values       map[string]any    `yaml:"-"`
}

// Micros turns an amount into millionths.
func Micros(v float64) int64 { return int64(math.Round(v * 1e6)) }

// Zone is the owner's time zone.
func (s *Settings) Zone() *time.Location {
	if s.Helper.TimeZone != "" {
		if z, err := time.LoadLocation(s.Helper.TimeZone); err == nil {
			return z
		}
	}
	return time.Local
}

// For returns the settings as one person sees them, with their own language and time zone.
func (s *Settings) For(language, zone string) *Settings {
	own := *s
	if language != "" {
		own.Helper.Language = language
	}
	if zone != "" {
		own.Helper.TimeZone = zone
	}
	return &own
}

// Day is today's date in the owner's time zone.
func (s *Settings) Day() string { return time.Now().In(s.Zone()).Format("2006-01-02") }

// InQuietHours reports whether it is quiet time now, and when it ends.
func (s *Settings) InQuietHours(at time.Time) (bool, time.Time) {
	if s.Quiet.From == "" || s.Quiet.To == "" || s.Quiet.From == s.Quiet.To {
		return false, at
	}
	at = at.In(s.Zone())
	of := func(day time.Time, c string) time.Time {
		x, _ := time.Parse("15:04", c)
		return time.Date(day.Year(), day.Month(), day.Day(), x.Hour(), x.Minute(), 0, 0, day.Location())
	}
	for _, d := range []int{-1, 0} {
		from := of(at.AddDate(0, 0, d), s.Quiet.From)
		to := of(at.AddDate(0, 0, d), s.Quiet.To)
		if !to.After(from) {
			to = of(at.AddDate(0, 0, d+1), s.Quiet.To)
		}
		if !at.Before(from) && at.Before(to) {
			return true, to
		}
	}
	return false, at
}

// Month is the current budget month in the owner's time zone.
func (s *Settings) Month() string { return time.Now().In(s.Zone()).Format("2006-01") }

const defaultHelper = `You are a calm, capable helper.
Answer the question first, then add only what is useful.
If something is unclear, ask one question.
`

const defaultFile = `# Cairn settings. Everything here can also be changed on the Settings page.
version: 1

limits:
  month: 10.00   # the most to spend each month
  task: 0.50     # the most to spend on one task
`

// Manager owns the settings file.
type Manager struct {
	folder   string
	mu       sync.RWMutex
	current  *Settings
	broken   error // set while the file on disk has mistakes
	seen     string
	onChange func(*Settings)
}

// Open loads the settings, creating the file on first use. If the file has
// mistakes, the last good version stays in use when there is one.
func Open(folder string) (*Manager, error) {
	if err := os.MkdirAll(filepath.Join(folder, "settings-history"), 0o700); err != nil {
		return nil, err
	}
	m := &Manager{folder: folder}
	for name, body := range map[string]string{"cairn.yaml": defaultFile, "helper.md": defaultHelper} {
		if _, err := os.Stat(m.file(name)); errors.Is(err, os.ErrNotExist) {
			if err := writeFile(m.file(name), []byte(body)); err != nil {
				return nil, err
			}
		}
	}
	if err := m.Reload(); err != nil {
		history, _ := m.history()
		for i := len(history) - 1; i >= 0; i-- {
			y, h, readErr := m.readVersion(history[i])
			if readErr != nil {
				continue
			}
			if s, parseErr := Parse(y, os.Environ()); parseErr == nil {
				s.Instructions, s.Version, s.Hash = string(h), history[i].number, hashOf(y, h)
				m.current = s
				return m, nil
			}
		}
		return nil, err
	}
	return m, nil
}

func (m *Manager) file(name string) string { return filepath.Join(m.folder, name) }

// Folder is where the settings live.
func (m *Manager) Folder() string { return m.folder }

// OnChange is called after every change.
func (m *Manager) OnChange(fn func(*Settings)) { m.mu.Lock(); m.onChange = fn; m.mu.Unlock() }

// Current returns the settings in effect.
func (m *Manager) Current() *Settings { m.mu.RLock(); defer m.mu.RUnlock(); return m.current }

// Broken returns the mistakes in the file on disk, if it has any.
func (m *Manager) Broken() error { m.mu.RLock(); defer m.mu.RUnlock(); return m.broken }

func hashOf(y, h []byte) string {
	sum := sha256.Sum256(append(append(append([]byte{}, y...), 0), h...))
	return hex.EncodeToString(sum[:8])
}

func (m *Manager) read() (y, h []byte, err error) {
	if y, err = os.ReadFile(m.file("cairn.yaml")); err != nil {
		return
	}
	h, err = os.ReadFile(m.file("helper.md"))
	return
}

// Reload reads the files again if they were edited outside Cairn.
func (m *Manager) Reload() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	y, h, err := m.read()
	if err != nil {
		return err
	}
	hash := hashOf(y, h)
	if hash == m.seen {
		return m.broken
	}
	m.seen = hash
	return m.accept(y, h, 0)
}

// accept makes new content current and keeps it in the history.
func (m *Manager) accept(y, h []byte, from int64) error {
	s, err := Parse(y, os.Environ())
	m.broken = err
	if err != nil {
		return err
	}
	s.Instructions, s.Hash = string(h), hashOf(y, h)
	history, err := m.history()
	if err != nil {
		return err
	}
	if n := len(history); n > 0 {
		last := history[n-1]
		s.Version = last.number
		if oy, oh, err := m.readVersion(last); err == nil && hashOf(oy, oh) == s.Hash {
			m.current = s
			return nil
		}
	}
	s.Version++
	name := fmt.Sprintf("%06d", s.Version)
	if from > 0 {
		name += fmt.Sprintf("-from-%06d", from)
	}
	if err := errors.Join(writeFile(m.file("settings-history/"+name+".md"), h), writeFile(m.file("settings-history/"+name+".yaml"), y)); err != nil {
		return err
	}
	for i := 0; i < len(history)+1-keptVersions; i++ {
		_ = os.Remove(m.file("settings-history/" + history[i].name + ".yaml"))
		_ = os.Remove(m.file("settings-history/" + history[i].name + ".md"))
	}
	m.current = s
	if m.onChange != nil {
		go m.onChange(s)
	}
	return nil
}

type version struct {
	number, from int64 // from is the version whose content this one repeats
	name         string
}

func (m *Manager) history() ([]version, error) {
	entries, err := os.ReadDir(m.file("settings-history"))
	if err != nil {
		return nil, err
	}
	var out []version
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".yaml")
		if !ok {
			continue
		}
		a, b, _ := strings.Cut(name, "-from-")
		n, err := strconv.ParseInt(a, 10, 64)
		if err != nil {
			continue
		}
		f, err := strconv.ParseInt(b, 10, 64)
		if err != nil {
			f = n
		}
		out = append(out, version{n, f, name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].number < out[j].number })
	return out, nil
}

func (m *Manager) readVersion(v version) (y, h []byte, err error) {
	if y, err = os.ReadFile(m.file("settings-history/" + v.name + ".yaml")); err != nil {
		return
	}
	h, err = os.ReadFile(m.file("settings-history/" + v.name + ".md"))
	return
}

var (
	// ErrChanged means the settings changed since the caller read them.
	ErrChanged = errors.New("settings changed since they were read")
	// ErrNoEarlier means there is no earlier version to return to.
	ErrNoEarlier = errors.New("no earlier version")
)

// Undo restores the version before the current one, exactly as it was.
func (m *Manager) Undo() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	history, err := m.history()
	if err != nil || len(history) == 0 {
		return errors.Join(err, ErrNoEarlier)
	}
	target := history[len(history)-1].from
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].number >= target {
			continue
		}
		y, h, err := m.readVersion(history[i])
		if err != nil {
			return err
		}
		return m.save(y, h, history[i].from)
	}
	return ErrNoEarlier
}

// CanUndo reports whether Undo has a version to return to.
func (m *Manager) CanUndo() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	history, err := m.history()
	return err == nil && len(history) > 0 && history[0].number < history[len(history)-1].from
}

func (m *Manager) save(y, h []byte, from int64) error {
	if _, err := Parse(y, os.Environ()); err != nil {
		return err
	}
	if err := errors.Join(writeFile(m.file("cairn.yaml"), y), writeFile(m.file("helper.md"), h)); err != nil {
		return err
	}
	m.seen = hashOf(y, h)
	return m.accept(y, h, from)
}

// Change is an edit made by the page or a command.
type Change struct {
	BasedOn      string         `json:"based_on"` // Hash of the settings the caller saw. Empty skips the check
	Set          map[string]any `json:"set"`
	Remove       []string       `json:"remove"`
	Instructions *string        `json:"instructions"`
}

// Apply edits the file, keeping comments, and refuses the edit if the result
// would be invalid.
func (m *Manager) Apply(c Change) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	y, h, err := m.read()
	if err != nil {
		return err
	}
	if c.BasedOn != "" && c.BasedOn != hashOf(y, h) {
		return ErrChanged
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(y, &doc); err != nil {
		return yamlProblem(err)
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	for _, p := range c.Remove {
		remove(doc.Content[0], strings.Split(p, "."))
	}
	paths := make([]string, 0, len(c.Set))
	for p := range c.Set {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		var v yaml.Node
		if err := v.Encode(c.Set[p]); err != nil {
			return err
		}
		if err := set(doc.Content[0], strings.Split(p, "."), v); err != nil {
			return Problems{{Path: p, Code: "wrong_shape"}}
		}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := errors.Join(enc.Encode(&doc), enc.Close()); err != nil {
		return err
	}
	if c.Instructions != nil {
		h = []byte(*c.Instructions)
	}
	return m.save(buf.Bytes(), h, 0)
}

func set(n *yaml.Node, path []string, v yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errors.New("not a group")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != path[0] {
			continue
		}
		child := n.Content[i+1]
		if len(path) == 1 {
			child.Kind, child.Tag, child.Value, child.Content = v.Kind, v.Tag, v.Value, v.Content
			if v.Kind != yaml.ScalarNode || child.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) == 0 || v.Tag != "!!str" {
				child.Style = v.Style
			}
			return nil
		}
		if child.Tag == "!!null" {
			child.Kind, child.Tag, child.Value = yaml.MappingNode, "!!map", ""
		}
		return set(child, path[1:], v)
	}
	key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: path[0]}
	if len(path) == 1 {
		n.Content = append(n.Content, key, &v)
		return nil
	}
	child := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	n.Content = append(n.Content, key, child)
	return set(child, path[1:], v)
}

func remove(n *yaml.Node, path []string) {
	if n.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != path[0] {
			continue
		}
		if len(path) == 1 {
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
			return
		}
		remove(n.Content[i+1], path[1:])
		return
	}
}

// ---- Checking ----

var yamlLine = regexp.MustCompile(`line (\d+)`)

func yamlProblem(err error) Problems {
	p := Problem{Code: "not_readable"}
	if x := yamlLine.FindStringSubmatch(err.Error()); x != nil {
		p.Line, _ = strconv.Atoi(x[1])
	}
	return Problems{p}
}

func envName(path string) string {
	return "CAIRN_" + strings.ToUpper(strings.ReplaceAll(path, ".", "_"))
}

// Parse reads and checks settings: defaults, then the file, then the environment.
func Parse(file []byte, environ []string) (*Settings, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(file, &doc); err != nil {
		return nil, yamlProblem(err)
	}
	values, sources := map[string]any{}, map[string]string{}
	for _, f := range Fields {
		if f.Default != nil {
			values[f.Path], sources[f.Path] = f.Default, "default"
		}
	}
	var problems Problems
	models := map[string]int{}
	var walk func(n *yaml.Node, path string)
	walk = func(n *yaml.Node, path string) {
		if n.Kind == yaml.AliasNode {
			n = n.Alias
		}
		if n.Kind == yaml.MappingNode {
			seen := map[string]bool{}
			for i := 0; i+1 < len(n.Content); i += 2 {
				k := n.Content[i].Value
				p := strings.TrimPrefix(path+"."+k, ".")
				if seen[k] {
					problems = append(problems, Problem{Path: p, Line: n.Content[i].Line, Code: "twice"})
				}
				seen[k] = true
				if path == "models" {
					models[k] = n.Content[i].Line
					if !nameRule.MatchString(k) {
						problems = append(problems, Problem{Path: p, Line: n.Content[i].Line, Code: "model_name"})
						continue
					}
				}
				if !known(p) {
					problems = append(problems, Problem{Path: p, Line: n.Content[i].Line, Code: "unknown_setting"})
					continue
				}
				walk(n.Content[i+1], p)
			}
			return
		}
		f, ok := Find(path)
		if !ok && n.Kind == yaml.SequenceNode {
			problems = append(problems, Problem{Path: path, Line: n.Line, Code: "wrong_shape"})
			return
		}
		if !ok {
			if n.Tag != "!!null" {
				problems = append(problems, Problem{Path: path, Line: n.Line, Code: "wrong_shape"})
			}
			return
		}
		v, p := f.check(n)
		if p != nil {
			p.Path, p.Line = path, n.Line
			problems = append(problems, *p)
			return
		}
		values[path], sources[path] = v, "file"
	}
	if len(doc.Content) > 0 && doc.Content[0].Tag != "!!null" {
		if doc.Content[0].Kind != yaml.MappingNode {
			return nil, Problems{{Code: "not_readable", Line: 1}}
		}
		walk(doc.Content[0], "")
	}
	for _, e := range environ {
		name, raw, _ := strings.Cut(e, "=")
		for _, f := range Fields {
			if strings.Contains(f.Path, "*") || envName(f.Path) != name {
				continue
			}
			tag := "!!str"
			if f.Kind == "whole" || f.Kind == "money" {
				tag = "!!float"
				if _, err := strconv.ParseInt(raw, 10, 64); err == nil {
					tag = "!!int"
				}
			}
			v, p := f.check(&yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: raw})
			if p != nil {
				p.Path = f.Path
				problems = append(problems, *p)
				continue
			}
			values[f.Path], sources[f.Path] = v, "environment"
		}
	}
	if len(problems) == 0 {
		problems = crossCheck(values, models)
	}
	if len(problems) > 0 {
		return nil, problems
	}
	var tree yaml.Node
	tree = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for p, v := range values {
		var n yaml.Node
		if err := n.Encode(v); err != nil {
			return nil, err
		}
		if err := set(&tree, strings.Split(p, "."), n); err != nil {
			return nil, err
		}
	}
	s := &Settings{Sources: sources, Values: values}
	if err := tree.Decode(s); err != nil {
		return nil, err
	}
	return s, nil
}

// known reports whether a path is a setting or a group that holds one.
func known(path string) bool {
	parts := strings.Split(path, ".")
next:
	for _, f := range Fields {
		want := strings.Split(f.Path, ".")
		if len(want) < len(parts) {
			continue
		}
		for i := range parts {
			if want[i] != "*" && want[i] != parts[i] {
				continue next
			}
		}
		return true
	}
	return false
}

var clockRule = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func (f Field) check(n *yaml.Node) (any, *Problem) {
	if f.Kind == "list" {
		out := []string{}
		if n.Kind == yaml.ScalarNode && n.Tag != "!!null" && n.Value != "" { // from the environment: a,b,c
			for _, x := range strings.Split(n.Value, ",") {
				out = append(out, strings.TrimSpace(x))
			}
			return out, nil
		}
		if n.Kind != yaml.SequenceNode && n.Tag != "!!null" && n.Value != "" {
			return nil, &Problem{Code: "needs_list"}
		}
		for _, x := range n.Content {
			if x.Kind != yaml.ScalarNode || x.Value == "" {
				return nil, &Problem{Code: "needs_list"}
			}
			out = append(out, x.Value)
		}
		return out, nil
	}
	if n.Kind != yaml.ScalarNode {
		return nil, &Problem{Code: "wrong_shape"}
	}
	if n.Tag == "!!null" || n.Value == "" {
		if f.Empty {
			return "", nil
		}
		return nil, &Problem{Code: "needs_value"}
	}
	switch f.Kind {
	case "whole", "money":
		v, err := strconv.ParseFloat(n.Value, 64)
		if err != nil || math.IsNaN(v) || (n.Tag != "!!int" && n.Tag != "!!float") || (f.Kind == "whole" && v != math.Trunc(v)) {
			return nil, &Problem{Code: "needs_number"}
		}
		if v < f.Min || v > f.Max {
			return nil, &Problem{Code: "out_of_range", Args: map[string]any{"min": f.Min, "max": f.Max}}
		}
		if f.Kind == "whole" {
			return int(v), nil
		}
		return v, nil
	case "switch":
		switch strings.ToLower(n.Value) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return nil, &Problem{Code: "needs_switch"}
	case "clock":
		if !clockRule.MatchString(n.Value) {
			return nil, &Problem{Code: "bad_clock"}
		}
	case "key":
		if !nameRule.MatchString(n.Value) {
			return nil, &Problem{Code: "key_name"} // someone may have pasted a key here
		}
	case "choice":
		for _, c := range f.Choices {
			if c == n.Value {
				return c, nil
			}
		}
		return nil, &Problem{Code: "not_a_choice", Args: map[string]any{"choices": strings.Join(f.Choices, ", ")}}
	case "zone":
		if _, err := time.LoadLocation(n.Value); err != nil {
			return nil, &Problem{Code: "bad_zone"}
		}
	case "address":
		host, port, err := net.SplitHostPort(n.Value)
		number, perr := strconv.Atoi(port)
		if err != nil || perr != nil || number < 0 || number > 65535 {
			return nil, &Problem{Code: "bad_address"}
		}
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			return nil, &Problem{Code: "only_this_computer"}
		}
	case "url":
		u, err := url.Parse(n.Value)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, &Problem{Code: "bad_url"}
		}
		if u.Scheme == "http" && !PrivateHost(u.Hostname()) {
			return nil, &Problem{Code: "needs_https"}
		}
	case "file":
		if n.Value != "./helper.md" {
			return nil, &Problem{Code: "fixed_file"}
		}
	}
	if f.Max > 0 && len([]rune(n.Value)) > int(f.Max) {
		return nil, &Problem{Code: "too_long", Args: map[string]any{"max": f.Max}}
	}
	return n.Value, nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || (ip != nil && ip.IsLoopback())
}

// PrivateHost reports whether a host is this computer or on the home network.
func PrivateHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func crossCheck(values map[string]any, models map[string]int) (out Problems) {
	has := func(p string) bool { v, ok := values[p]; return ok && v != "" }
	names := make([]string, 0, len(models))
	for n := range models {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		p := "models." + n + "."
		need := []string{"type", "model"}
		switch values[p+"type"] {
		case "claude":
			need = append(need, "key")
		case "openai-style":
			need = append(need, "url")
		}
		if has(p+"price.input") || has(p+"price.output") || has(p+"price.reused") {
			need = append(need, "price.input", "price.output")
		}
		if u, err := url.Parse(fmt.Sprint(values[p+"url"])); err == nil && u.Scheme == "http" && has(p+"key") && !loopback(u.Hostname()) {
			out = append(out, Problem{Path: p + "url", Line: models[n], Code: "key_needs_https"})
		}
		for _, x := range need {
			if !has(p + x) {
				out = append(out, Problem{Path: p + x, Line: models[n], Code: "model_needs", Args: map[string]any{"model": n}})
			}
		}
	}
	for _, p := range []string{"use.tasks", "use.jobs", "use.short", "use.fallback"} {
		if v := values[p]; v != "" {
			if _, ok := models[v.(string)]; !ok {
				out = append(out, Problem{Path: p, Code: "no_such_model", Args: map[string]any{"model": v}})
			}
		}
	}
	return out
}

func writeFile(path string, b []byte) error {
	tmp := path + ".new"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
