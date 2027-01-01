package acceptance

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Only the named packages may open connections, start programs or use SQL.
func TestOnlyTheRightPartsReachOut(t *testing.T) {
	allowed := map[string][]string{
		"net/http":     {"internal/brain", "internal/web", "internal/hands", "internal/channels", "internal/traces", "internal/update", "cmd/cairn"},
		"net/smtp":     {"internal/hands"},
		"os/exec":      {"internal/hands", "internal/update", "cmd/cairn"},
		"database/sql": {"internal/store", "internal/testkit"},
	}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() && (rel == "web" || rel == "test" || rel == "docs" || rel == "cmd/release") { // cmd/release is not part of the program
			return fs.SkipDir
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
	next:
		for _, i := range f.Imports {
			name, _ := strconv.Unquote(i.Path.Value)
			places, limited := allowed[name]
			for _, a := range places {
				if strings.HasPrefix(rel, a+"/") {
					continue next
				}
			}
			if limited {
				t.Errorf("%s must not use %s", rel, name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
