// Package secrets keeps keys in the computer's own secure store.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/zalando/go-keyring"
)

// ErrMissing means there is no key with that name.
var ErrMissing = errors.New("no key with this name")

// Store saves and reads keys by name.
type Store interface {
	Get(name string) (string, error)
	Set(name, value string) error
	Delete(name string) error
}

// System uses Windows Credential Manager, macOS Keychain or the Linux Secret
// Service. Scope keeps separate Cairn folders apart.
type System struct{ Scope string }

func (s System) service() string {
	if s.Scope == "" {
		return "Cairn"
	}
	return "Cairn " + s.Scope
}

func (s System) Get(name string) (string, error) {
	v, err := keyring.Get(s.service(), name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrMissing
	}
	return v, err
}

func (s System) Set(name, value string) error { return keyring.Set(s.service(), name, value) }

func (s System) Delete(name string) error {
	if err := keyring.Delete(s.service(), name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

// Memory keeps keys only while the program runs. Used by tests.
type Memory struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *Memory) Get(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.m[name]; ok {
		return v, nil
	}
	return "", ErrMissing
}

func (s *Memory) Set(name, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.m[name] = value
	return nil
}

func (s *Memory) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, name)
	return nil
}

// File keeps keys in one encrypted file, for servers without a secure store.
type File struct {
	Path, Passphrase string
	mu               sync.Mutex
}

type sealed struct{ Salt, Nonce, Data []byte }

func (s *File) seal(salt []byte) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, s.Passphrase, salt, 600_000, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *File) load() (map[string]string, error) {
	out := map[string]string{}
	b, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var f sealed
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	a, err := s.seal(f.Salt)
	if err != nil {
		return nil, err
	}
	if len(f.Nonce) != a.NonceSize() {
		return nil, errors.New("the key file is damaged")
	}
	plain, err := a.Open(nil, f.Nonce, f.Data, nil)
	if err != nil {
		return nil, errors.New("the passphrase does not open the key file")
	}
	return out, json.Unmarshal(plain, &out)
}

func (s *File) save(m map[string]string) error {
	plain, err := json.Marshal(m)
	if err != nil {
		return err
	}
	f := sealed{Salt: make([]byte, 16)}
	if _, err := rand.Read(f.Salt); err != nil {
		return err
	}
	a, err := s.seal(f.Salt)
	if err != nil {
		return err
	}
	f.Nonce = make([]byte, a.NonceSize())
	if _, err := rand.Read(f.Nonce); err != nil {
		return err
	}
	f.Data = a.Seal(nil, f.Nonce, plain, nil)
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.WriteFile(s.Path+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(s.Path+".new", s.Path)
}

func (s *File) Get(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.load()
	if err != nil {
		return "", err
	}
	if v, ok := m[name]; ok {
		return v, nil
	}
	return "", ErrMissing
}

func (s *File) change(fn func(map[string]string)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.load()
	if err != nil {
		return err
	}
	fn(m)
	return s.save(m)
}

func (s *File) Set(name, value string) error {
	return s.change(func(m map[string]string) { m[name] = value })
}
func (s *File) Delete(name string) error {
	return s.change(func(m map[string]string) { delete(m, name) })
}

// Open chooses the store. CAIRN_KEY_PASSPHRASE selects the encrypted file.
func Open(folder, scope string) (Store, error) {
	if p := os.Getenv("CAIRN_KEY_PASSPHRASE"); p != "" {
		if len(p) < 12 {
			return nil, fmt.Errorf("CAIRN_KEY_PASSPHRASE needs at least 12 characters")
		}
		return &File{Path: filepath.Join(folder, "keys.enc"), Passphrase: p}, nil
	}
	return System{Scope: scope}, nil
}
