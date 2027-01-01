package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestMistakesAreExplained(t *testing.T) {
	model := "models:\n  main: { type: %s }\n"
	for file, want := range map[string]string{
		"limits:\n  month: lots":           "must be a number",
		"limits:\n  month: \"5\"":          "must be a number",
		"limits:\n  steps: 2.5":            "must be a number",
		"limits:\n  steps: 0":              "between 1 and 500",
		"limits: 5":                        "wrong form",
		"limits:\n  month: 1\n  month: 2":  "",
		"colour: red":                      `no setting called "colour"`,
		"a: [":                             "cannot be read",
		"- a":                              "cannot be read",
		"helper: { language: fr }":         "one of: en, hi",
		"helper: { time_zone: Mars/Base }": "time zone",
		"channels: { web: { listen: '0.0.0.0:8787' } }":                              "only be on this computer",
		"channels: { web: { listen: 'nowhere' } }":                                   "must look like",
		"use: { tasks: ghost }":                                                      `"ghost", which is not set up`,
		"models: { Bad Name: { type: practice, model: x } }":                         "small letters",
		fmt.Sprintf(model, "claude, model: x"):                                       "needs: Key name",
		fmt.Sprintf(model, "openai-style, model: x"):                                 "needs: Address",
		fmt.Sprintf(model, "openai-style, model: x, url: 'http://ai.example.com'"):   "https",
		fmt.Sprintf(model, "openai-style, model: x, url: 'https://a:b@example.com'"): "web address",
		fmt.Sprintf(model, "practice, model: x, price: { input: 1 }"):                "needs: Price for writing",
	} {
		_, err := Parse([]byte(file), nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gave %v, want %q", file, err, want)
		}
	}
	for _, file := range []string{"", "# only a comment\n", "limits:\n", fmt.Sprintf(model, "openai-style, model: x, url: 'http://192.168.1.5:11434/v1'")} {
		if _, err := Parse([]byte(file), nil); err != nil {
			t.Errorf("%q was refused: %v", file, err)
		}
	}
}

func TestLayers(t *testing.T) {
	s, err := Parse([]byte("limits: { month: 5 }"), []string{"CAIRN_LIMITS_TASK=0.75", "CAIRN_HOME=x"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Limits.Month != 5 || s.Limits.Task != 0.75 || s.Limits.Steps != 40 || s.Sources["limits.month"] != "file" || s.Sources["limits.task"] != "environment" || s.Sources["limits.steps"] != "default" {
		t.Errorf("%+v %v", s.Limits, s.Sources)
	}
}

func TestUndoTwice(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []float64{1, 2, 3} {
		if err := m.Apply(Change{Set: map[string]any{"limits.month": v}}); err != nil {
			t.Fatal(err)
		}
	}
	last := m.Current().Version
	for _, want := range []float64{2, 1, 10} {
		if err := m.Undo(); err != nil || m.Current().Limits.Month != want {
			t.Fatalf("%v: %v, want %v", err, m.Current().Limits.Month, want)
		}
		if m.Current().Version <= last {
			t.Error("the version must always grow")
		}
		last = m.Current().Version
	}
	if m.CanUndo() || m.Undo() != ErrNoEarlier {
		t.Error("undo went past the start")
	}
}

func TestEverySettingIsExplained(t *testing.T) {
	for _, f := range Fields {
		for _, lang := range []string{"en", "hi"} {
			if strings.HasPrefix(f.Title(lang), "setting.") || strings.HasPrefix(f.Help(lang), "setting.") {
				t.Errorf("%s has no words in %s", f.Path, lang)
			}
		}
	}
}
