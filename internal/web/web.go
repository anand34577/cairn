// Package web serves the page and its API.
package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"cairn/internal/app"
	"cairn/internal/backup"
	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/hands"
	"cairn/internal/store"
	"cairn/internal/text"
)

//go:embed all:page
var pageFiles embed.FS

// Server answers the page.
type Server struct {
	*app.App
	Quit context.Context
	// Restart starts the program again after an update. Nil where that is not possible.
	Restart func()

	sent repeats
}

const (
	cookieName = "cairn_session"
	tokenName  = "X-Cairn-Token"
	mostBody   = 1 << 20
)

type route struct {
	Method, Path, Summary string
	open                  bool   // works without signing in
	need                  string // owner or admin. Empty is anyone who is signed in
	most                  int64  // largest body, 1 MB if left out
	run                   func(s *Server, r *http.Request, who store.Session) (any, error)
	raw                   func(s *Server, w http.ResponseWriter, r *http.Request, who store.Session)
}

// failure is an error the owner can read.
type failure struct {
	status  int
	code    string
	args    map[string]any
	details string
}

func (f *failure) Error() string { return f.code + " " + f.details }

func fail(status int, code string) *failure { return &failure{status: status, code: code} }

// Handler returns everything the server answers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, x := range routes() {
		mux.HandleFunc(x.Method+" /api/v1"+x.Path, s.api(x))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { s.answerError(w, fail(404, "not_found")) })
	mux.Handle("/", page())
	return s.guard(mux)
}

// guard refuses requests that did not come from this page on this computer.
func (s *Server) guard(next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(s.Addr)
	hosts := map[string]bool{s.Addr: true, "127.0.0.1:" + port: true, "localhost:" + port: true, "[::1]:" + port: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		if !hosts[r.Host] {
			s.answerError(w, fail(403, "wrong_address"))
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			s.answerError(w, fail(403, "wrong_address"))
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); r.URL.Path != returnPath && strings.HasPrefix(r.URL.Path, "/api/") && site != "" && site != "same-origin" && site != "none" {
			s.answerError(w, fail(403, "wrong_address"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// changeToken proves that a change came from the signed-in page.
func changeToken(secret string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("change token"))
	return hex.EncodeToString(m.Sum(nil))
}

// sessionSecret comes from a program's access key, or from the browser's cookie.
func sessionSecret(r *http.Request) string {
	if key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return key
	}
	if c, err := r.Cookie(cookieName); err == nil {
		return c.Value
	}
	return ""
}

func (s *Server) api(x route) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		most := x.most
		if most == 0 {
			most = mostBody
		}
		r.Body = http.MaxBytesReader(w, r.Body, most)
		var who store.Session
		_, program := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		secret := sessionSecret(r)
		err := error(store.ErrNotFound)
		if secret != "" {
			who, err = s.Store.FindSession(r.Context(), secret)
		}
		if err != nil && !x.open {
			s.answerError(w, fail(401, "sign_in"))
			return
		}
		// A browser sends the cookie by itself, so a change also needs the token.
		// Another website cannot send an Authorization header.
		if x.Method != "GET" && !x.open && !program && !hmac.Equal([]byte(r.Header.Get(tokenName)), []byte(changeToken(secret))) {
			s.answerError(w, fail(403, "wrong_token"))
			return
		}
		role := who.Person.Role
		if (x.need == "owner" && role != "owner") || (x.need == "admin" && role != "owner" && role != "admin") {
			s.answerError(w, fail(403, "not_allowed"))
			return
		}
		if x.raw != nil {
			x.raw(s, w, r, who)
			return
		}
		run := func() (int, []byte) {
			out, err := x.run(s, r, who)
			if err != nil {
				return s.errorBody(err)
			}
			if out == nil {
				out = map[string]bool{"ok": true}
			}
			b, err := json.Marshal(out)
			if err != nil {
				return s.errorBody(err)
			}
			return 200, b
		}
		var status int
		var body []byte
		if key := r.Header.Get("Idempotency-Key"); key != "" && x.Method == "POST" && !x.open {
			status, body = s.sent.once(who.ID+" "+r.URL.Path+" "+key, run)
		} else {
			status, body = run()
		}
		writeJSON(w, status, body)
	}
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (s *Server) lang() string { return s.Config.Current().Helper.Language }

// speaks returns the language of one person.
func (s *Server) speaks(p store.Person) string { return s.settingsOf(p).Helper.Language }

func (s *Server) settingsOf(p store.Person) *config.Settings {
	return s.Config.Current().For(p.Language, p.TimeZone)
}

func (s *Server) errorBody(err error) (int, []byte) {
	var f *failure
	var problems config.Problems
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &f):
	case errors.As(err, &problems):
		b, _ := json.Marshal(map[string]any{"code": "settings_invalid", "message": problems[0].Say(s.lang()), "next": text.Get(s.lang(), "error.settings_invalid.next", nil), "path": problems[0].Path})
		return 422, b
	case errors.Is(err, config.ErrChanged):
		f = fail(409, "settings_changed")
	case errors.Is(err, config.ErrNoEarlier):
		f = fail(409, "no_earlier")
	case errors.Is(err, hands.ErrChanged):
		f = fail(409, "undo_changed")
	case errors.Is(err, hands.ErrTaken):
		f = fail(409, "undo_taken")
	case errors.Is(err, engine.ErrPhrase):
		f = fail(422, "wrong_phrase")
	case errors.Is(err, engine.ErrNoVoice):
		f = fail(409, "no_voice")
	case errors.Is(err, hands.ErrSignIn):
		f = fail(409, "service_sign_in")
	case errors.Is(err, backup.ErrNotCopy):
		f = fail(422, "not_a_copy")
	case errors.Is(err, store.ErrAnswered):
		f = fail(409, "answered")
	case errors.Is(err, store.ErrTaken):
		f = fail(409, "name_taken")
	case errors.Is(err, store.ErrNotFound):
		f = fail(404, "not_found")
	case errors.As(err, &big):
		f = fail(413, "too_large")
	case errors.Is(err, context.Canceled):
		f = fail(499, "internal")
	default:
		slog.Error("request failed", "error", err)
		f = fail(500, "internal")
	}
	b, _ := json.Marshal(map[string]any{"code": f.code, "message": text.Get(s.lang(), "error."+f.code, f.args),
		"next": text.Get(s.lang(), "error."+f.code+".next", f.args), "details": f.details})
	return f.status, b
}

func (s *Server) answerError(w http.ResponseWriter, err error) {
	status, body := s.errorBody(err)
	writeJSON(w, status, body)
}

func read(r *http.Request, into any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return err
		}
		return fail(400, "bad_request")
	}
	return nil
}

// repeats makes a request that arrives twice have one effect.
// It remembers answers for ten minutes, while the program runs.
type repeats struct {
	mu sync.Mutex
	m  map[string]*repeat
}

type repeat struct {
	once   sync.Once
	at     time.Time
	status int
	body   []byte
}

func (c *repeats) once(key string, run func() (int, []byte)) (int, []byte) {
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]*repeat{}
	}
	for k, v := range c.m {
		if time.Since(v.at) > 10*time.Minute {
			delete(c.m, k)
		}
	}
	x := c.m[key]
	if x == nil {
		x = &repeat{at: time.Now()}
		c.m[key] = x
	}
	c.mu.Unlock()
	x.once.Do(func() { x.status, x.body = run() })
	return x.status, x.body
}

// ---- The page ----

type file struct {
	body, small []byte
	kind        string
	tag         string
}

func page() http.Handler {
	files := map[string]file{}
	root, err := fs.Sub(pageFiles, "page")
	if err != nil {
		panic(err)
	}
	err = fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		f := file{body: b, kind: mime.TypeByExtension(path.Ext(name))}
		switch path.Ext(name) { // Windows can have its own ideas about types
		case ".js":
			f.kind = "text/javascript; charset=utf-8"
		case ".css":
			f.kind = "text/css; charset=utf-8"
		case ".svg":
			f.kind = "image/svg+xml"
		}
		h := sha256.Sum256(b)
		f.tag = `"` + hex.EncodeToString(h[:8]) + `"`
		var z bytes.Buffer
		g, _ := gzip.NewWriterLevel(&z, gzip.BestCompression)
		_, _ = g.Write(b)
		_ = g.Close()
		if z.Len() < len(b) {
			f.small = z.Bytes()
		}
		files[name] = f
		return nil
	})
	if err != nil {
		panic(err)
	}
	if _, ok := files["index.html"]; !ok {
		files["index.html"] = file{kind: "text/plain; charset=utf-8", tag: `"none"`, body: []byte("The page is not part of this build. Run: npm --prefix web run build")}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		f, ok := files[name]
		if !ok {
			if strings.HasPrefix(name, "assets/") {
				http.NotFound(w, r)
				return
			}
			name = "index.html"
			f = files[name]
		}
		h := w.Header()
		h.Set("Content-Type", f.kind)
		h.Set("ETag", f.tag)
		h.Set("Vary", "Accept-Encoding")
		if strings.HasPrefix(name, "assets/") {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "no-cache")
		}
		if r.Header.Get("If-None-Match") == f.tag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		body := f.body
		if f.small != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			h.Set("Content-Encoding", "gzip")
			body = f.small
		}
		h.Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = w.Write(body)
	})
}
