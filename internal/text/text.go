// Package text holds every message shown to people, in every language.
package text

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed en.json hi.json
var files embed.FS

var languages = map[string]map[string]string{}

func init() {
	for _, l := range []string{"en", "hi"} {
		b, err := files.ReadFile(l + ".json")
		if err != nil {
			panic(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			panic(l + ".json: " + err.Error())
		}
		languages[l] = m
	}
}

// All returns every message of a language.
func All(lang string) map[string]string { return languages[lang] }

// Get returns a message with its {values} filled in.
func Get(lang, key string, args map[string]any) string {
	s, ok := languages[lang][key]
	if !ok {
		if s, ok = languages["en"][key]; !ok {
			return key
		}
	}
	for k, v := range args {
		s = strings.ReplaceAll(s, "{"+k+"}", fmt.Sprint(v))
	}
	return s
}
