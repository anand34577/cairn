// Package plugins installs packages of agents, recipes, instructions and
// connections. A plugin is described by one file, plugin.yaml, alone or in a
// zip. A plugin never runs code inside Cairn: what it can do, it does through a
// connection, which passes the Gate like every other.
package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v4"

	"cairn/internal/hands"
	"cairn/internal/skills"
	"cairn/internal/store"
)

// Manifest is the content of plugin.yaml.
type Manifest struct {
	Name         string `yaml:"name" json:"name"`
	Version      string `yaml:"version" json:"version"`
	About        string `yaml:"about" json:"about"`
	Author       string `yaml:"author" json:"author,omitempty"`
	Website      string `yaml:"website" json:"website,omitempty"`
	Instructions string `yaml:"instructions" json:"instructions,omitempty"`
	Agents       []struct {
		Name      string   `yaml:"name" json:"name"`
		About     string   `yaml:"about" json:"about"`
		Soul      string   `yaml:"soul" json:"soul"`
		Work      string   `yaml:"work" json:"work"`
		Abilities []string `yaml:"abilities" json:"abilities"`
	} `yaml:"agents" json:"agents,omitempty"`
	Recipes []struct {
		Name string `yaml:"name" json:"name"`
		Ask  string `yaml:"ask" json:"ask"`
	} `yaml:"recipes" json:"recipes,omitempty"`
	Skills []struct {
		Name  string `yaml:"name" json:"name"`
		About string `yaml:"about" json:"about"`
		Text  string `yaml:"text" json:"text"`
		Use   string `yaml:"use" json:"use,omitempty"` // auto or asked
	} `yaml:"skills" json:"skills,omitempty"`
	Connections []struct {
		Name      string            `yaml:"name" json:"name"`
		Address   string            `yaml:"address" json:"address,omitempty"`
		Program   []string          `yaml:"program" json:"program,omitempty"`
		SignIn    string            `yaml:"sign_in" json:"sign_in,omitempty"`
		Variables map[string]string `yaml:"variables" json:"variables,omitempty"`
	} `yaml:"connections" json:"connections,omitempty"`
}

var nameRule = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)

// Read takes a plugin.yaml, or a zip that holds one.
func Read(b []byte) (Manifest, string, error) {
	var m Manifest
	if bytes.HasPrefix(b, []byte("PK")) {
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return m, "", errors.New("the zip file is damaged")
		}
		found := false
		for _, f := range z.File {
			if path.Base(f.Name) == "plugin.yaml" && strings.Count(f.Name, "/") <= 1 {
				r, err := f.Open()
				if err != nil {
					return m, "", err
				}
				b, err = io.ReadAll(io.LimitReader(r, 1<<20))
				r.Close()
				if err != nil {
					return m, "", err
				}
				found = true
				break
			}
		}
		if !found {
			return m, "", errors.New("there is no plugin.yaml in the zip file")
		}
	}
	if len(b) >= 1<<20 {
		return m, "", errors.New("the plugin is too large")
	}
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(&m); err != nil {
		return m, "", fmt.Errorf("plugin.yaml cannot be read: %v", err)
	}
	if !nameRule.MatchString(m.Name) || m.Version == "" || m.About == "" {
		return m, "", errors.New("a plugin needs a name in small letters, a version, and a line about it")
	}
	for _, a := range m.Agents {
		if strings.TrimSpace(a.Name) == "" || len(a.Soul)+len(a.Work) > 20_000 {
			return m, "", errors.New("an agent in the plugin has no name, or is too long")
		}
	}
	for _, r := range m.Recipes {
		if strings.TrimSpace(r.Name) == "" || strings.TrimSpace(r.Ask) == "" {
			return m, "", errors.New("a recipe in the plugin is incomplete")
		}
	}
	for i, k := range m.Skills {
		if !skills.NameRule.MatchString(k.Name) || strings.TrimSpace(k.About) == "" || strings.TrimSpace(k.Text) == "" || len(k.Text) > skills.MostBody {
			return m, "", fmt.Errorf("the skill %q in the plugin is incomplete or too long", k.Name)
		}
		if k.Use != "asked" {
			m.Skills[i].Use = "auto"
		}
	}
	for i := range m.Connections {
		c := connection(m, i)
		if code := hands.CheckConnection(c); code != "" {
			return m, "", fmt.Errorf("the connection %q in the plugin is not usable (%s)", c.Name, code)
		}
	}
	return m, string(b), nil
}

var notInName = regexp.MustCompile(`[^a-z0-9]+`)

// Write turns an agent into a plugin. Its model and team stay behind, because
// they exist only in this Cairn. Its own skills go with it.
func Write(a store.Agent, own []store.Skill) (name string, body []byte, err error) {
	name = strings.Trim(notInName.ReplaceAllString(strings.ToLower(a.Name), "-"), "-")
	if name = strings.TrimRight(name[:min(len(name), 40)], "-"); !nameRule.MatchString(name) {
		name = "agent-" + strings.ToLower(a.ID[max(0, len(a.ID)-8):]) // a name in another script
	}
	about := a.About
	if about == "" {
		about = a.Name
	}
	type agent struct {
		Name      string   `yaml:"name"`
		About     string   `yaml:"about,omitempty"`
		Soul      string   `yaml:"soul,omitempty"`
		Work      string   `yaml:"work,omitempty"`
		Abilities []string `yaml:"abilities,omitempty"`
	}
	type skill struct {
		Name  string `yaml:"name"`
		About string `yaml:"about"`
		Text  string `yaml:"text"`
		Use   string `yaml:"use,omitempty"`
	}
	var with []skill
	for _, k := range own {
		with = append(with, skill{k.Name, k.About, k.Body, k.Use})
	}
	body, err = yaml.Marshal(struct {
		Name    string  `yaml:"name"`
		Version string  `yaml:"version"`
		About   string  `yaml:"about"`
		Agents  []agent `yaml:"agents"`
		Skills  []skill `yaml:"skills,omitempty"`
	}{name, "1.0.0", about, []agent{{a.Name, a.About, a.Soul, a.Work, a.Abilities}}, with})
	if err == nil {
		_, _, err = Read(body)
	}
	return name, body, err
}

// KeyName makes a name for a connection's key. Two people may use the same service.
func KeyName() string { return "connection-" + store.NewID() }

func connection(m Manifest, i int) store.Connection {
	x := m.Connections[i]
	c := store.Connection{Name: x.Name, Kind: "address", Address: x.Address, Program: x.Program, SignIn: x.SignIn, Variables: map[string]string{}, Source: "plugin:" + m.Name, Enabled: true}
	if len(x.Program) > 0 {
		c.Kind = "program"
	}
	if c.SignIn == "" {
		c.SignIn = "none"
	}
	for name := range x.Variables { // the value in the file only explains the variable
		c.Variables[name] = KeyName()
	}
	if c.SignIn != "none" {
		c.Key = KeyName()
	}
	return c
}

// Manager installs plugins and switches them on and off.
type Manager struct {
	Store    *store.Store
	Services *hands.Services
}

// Install saves a plugin. It stays off until the owner has looked at it.
func (g *Manager) Install(ctx context.Context, person string, b []byte) (store.Plugin, Manifest, error) {
	m, body, err := Read(b)
	if err != nil {
		return store.Plugin{}, m, err
	}
	h := sha256.Sum256([]byte(body))
	p := store.Plugin{Person: person, Name: m.Name, Version: m.Version, Manifest: body, Hash: hex.EncodeToString(h[:])}
	list, err := g.Store.Plugins(ctx)
	if err != nil {
		return p, m, err
	}
	for _, old := range list {
		if old.Name == m.Name && old.Hash != p.Hash && old.Enabled {
			if err := g.clear(ctx, person, old); err != nil {
				return p, m, err
			}
		}
	}
	return p, m, g.Store.SavePlugin(ctx, &p)
}

func (g *Manager) find(ctx context.Context, id string) (store.Plugin, error) {
	list, err := g.Store.Plugins(ctx)
	if err != nil {
		return store.Plugin{}, err
	}
	for _, p := range list {
		if p.ID == id {
			return p, nil
		}
	}
	return store.Plugin{}, store.ErrNotFound
}

// clear removes what a plugin added.
func (g *Manager) clear(ctx context.Context, person string, p store.Plugin) error {
	list, err := g.Store.Connections(ctx, p.Person)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.Source == "plugin:"+p.Name {
			g.Services.Close(c.ID)
		}
	}
	return g.Store.ClearPlugin(ctx, person, p)
}

// Enable adds what a plugin brings. The hash proves that the owner saw this version.
func (g *Manager) Enable(ctx context.Context, person, id, hash string, on bool) error {
	p, err := g.find(ctx, id)
	if err != nil {
		return err
	}
	if p.Hash != hash {
		return store.ErrNotFound
	}
	if !on {
		if err := g.Store.EnablePlugin(ctx, person, id, hash, false); err != nil {
			return err
		}
		return g.clear(ctx, person, p)
	}
	if p.Enabled {
		return nil
	}
	m, _, err := Read([]byte(p.Manifest))
	if err != nil {
		return err
	}
	had, err := g.Store.Connections(ctx, p.Person)
	if err != nil {
		return err
	}
	for i := range m.Connections {
		for _, c := range had {
			if c.Name == m.Connections[i].Name {
				return fmt.Errorf("there is already a connection called %s", c.Name)
			}
		}
	}
	mine, err := g.Store.Skills(ctx, p.Person)
	if err != nil {
		return err
	}
	for _, k := range m.Skills {
		for _, x := range mine {
			if x.Name == k.Name && x.Person == p.Person && !strings.HasPrefix(x.Source, "plugin:") {
				return fmt.Errorf("there is already a skill called %s", k.Name)
			}
		}
	}
	source := "plugin:" + p.Name
	for _, a := range m.Agents {
		if len(a.Abilities) == 0 {
			a.Abilities = []string{"*"}
		}
		if err := g.Store.SaveAgent(ctx, person, &store.Agent{Person: p.Person, Name: a.Name, About: a.About, Soul: a.Soul, Work: a.Work, Abilities: a.Abilities, Shared: true, Source: source}); err != nil {
			return err
		}
	}
	for _, r := range m.Recipes {
		if err := g.Store.SaveRecipe(ctx, p.Person, &store.Recipe{Name: r.Name, Ask: r.Ask, Source: source}); err != nil {
			return err
		}
	}
	for _, k := range m.Skills {
		if err := g.Store.SaveSkill(ctx, person, &store.Skill{Person: p.Person, Name: k.Name, About: k.About, Body: k.Text, Use: k.Use, Everyone: true, Shared: true, State: "on", Origin: "outside", Source: source, Needs: []string{}}, 0, 0); err != nil {
			return fmt.Errorf("the skill %s: %w", k.Name, err)
		}
	}
	for i := range m.Connections {
		c := connection(m, i)
		c.Person = p.Person
		if err := g.Store.SaveConnection(ctx, &c); err != nil {
			return err
		}
	}
	return g.Store.EnablePlugin(ctx, person, id, hash, true)
}

// Remove deletes a plugin and what it added.
func (g *Manager) Remove(ctx context.Context, person, id string) error {
	p, err := g.find(ctx, id)
	if err != nil {
		return err
	}
	if err := g.clear(ctx, person, p); err != nil {
		return err
	}
	return g.Store.RemovePlugin(ctx, person, p)
}

// Instructions joins what the enabled plugins tell every agent.
func (g *Manager) Instructions() string {
	list, err := g.Store.Plugins(context.Background())
	if err != nil {
		return ""
	}
	var out []string
	for _, p := range list {
		if !p.Enabled {
			continue
		}
		if m, _, err := Read([]byte(p.Manifest)); err == nil && strings.TrimSpace(m.Instructions) != "" {
			out = append(out, "From the plugin "+p.Name+":\n"+strings.TrimSpace(m.Instructions))
		}
	}
	return strings.Join(out, "\n\n")
}
