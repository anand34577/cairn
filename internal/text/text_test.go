package text

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestBothLanguagesAreComplete(t *testing.T) {
	blank := regexp.MustCompile(`\{\w+\}`)
	en, hi := All("en"), All("hi")
	for k, v := range en {
		h, ok := hi[k]
		if !ok || strings.TrimSpace(h) == "" {
			t.Errorf("%s is missing in Hindi", k)
			continue
		}
		a, b := blank.FindAllString(v, -1), blank.FindAllString(h, -1)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("%s has different values: %v and %v", k, a, b)
		}
	}
	for k := range hi {
		if _, ok := en[k]; !ok {
			t.Errorf("%s is missing in English", k)
		}
	}
}

// Every code the program can answer with has words.
func TestEveryCodeHasWords(t *testing.T) {
	find := map[string]*regexp.Regexp{
		"error":  regexp.MustCompile(`fail\(\d+, "(\w+)"\)|failure\{status: \d+, code: "(\w+)"`),
		"config": regexp.MustCompile(`Code: "(\w+)"`),
	}
	where := map[string]string{"error": "web", "config": "config"}
	for group, re := range find {
		files, _ := filepath.Glob(filepath.Join("..", where[group], "*.go"))
		n := 0
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range re.FindAllStringSubmatch(string(b), -1) {
				code := strings.Join(m[1:], "")
				n++
				if All("en")[group+"."+code] == "" || (group == "error" && All("en")["error."+code+".next"] == "") {
					t.Errorf("%s.%s has no words", group, code)
				}
			}
		}
		if n == 0 {
			t.Errorf("found no codes for %s", group)
		}
	}
	for _, code := range []string{"month_limit", "task_limit", "step_limit", "time_limit", "stopped", "interrupted", "no_model", "model_unavailable", "model_key", "model_missing", "model_credit", "model_request", "model_declined", "empty_answer", "answer_cut", "internal"} {
		if All("en")["reason."+code] == "" {
			t.Errorf("reason.%s has no words", code)
		}
	}
}
