package secrets

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "keys.enc")
	s := &File{Path: p, Passphrase: "correct horse battery"}
	if _, err := s.Get("a"); err != ErrMissing {
		t.Fatal(err)
	}
	if err := s.Set("a", "sk-secret"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Get("a"); v != "sk-secret" || err != nil {
		t.Fatal(v, err)
	}
	if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("secret")) {
		t.Error("the key is readable")
	}
	if _, err := (&File{Path: p, Passphrase: "wrong passphrase"}).Get("a"); err == nil || err == ErrMissing {
		t.Error("a wrong passphrase must say so")
	}
	if err := s.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("a"); err != ErrMissing {
		t.Error("not deleted")
	}
}
