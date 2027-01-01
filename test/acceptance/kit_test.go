// Package acceptance holds the tests named AT-xx in docs/6-build-plan.md.
package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"cairn/internal/app"
	"cairn/internal/brain"
	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/hands"
	"cairn/internal/secrets"
	"cairn/internal/store"
	"cairn/internal/testkit"
	"cairn/internal/web"
)

// kit is a complete Cairn with a temporary folder and no real key store.
type kit struct {
	t       testing.TB
	dir     string
	app     *app.App
	db      *store.Store
	cfg     *config.Manager
	engine  *engine.Engine
	keys    *secrets.Memory
	owner   store.Person
	brains  func(config.Model) (brain.Brain, error)
	options app.Options
}

func newKit(t testing.TB, yaml string, change ...func(*app.Options)) *kit {
	t.Helper()
	k := &kit{t: t, dir: t.TempDir(), keys: &secrets.Memory{}}
	k.brains = func(m config.Model) (brain.Brain, error) { return brain.New(m, k.keys) }
	if os.Getenv("CAIRN_TEST_ON") == "postgres" { // the same tests, with the other database
		k.must(k.keys.Set("database", testkit.Postgres(t)))
		yaml += "database: { key: database }\n"
	}
	if yaml != "" {
		k.must(os.WriteFile(filepath.Join(k.dir, "cairn.yaml"), []byte(yaml), 0o600))
	}
	k.options = app.Options{Settings: k.dir, Data: k.dir, Version: "test", Addr: "127.0.0.1:1", Keys: k.keys,
		NewBrain: func(m config.Model) (brain.Brain, error) { return k.brains(m) },
		Web:      hands.NewWeb(func(netip.AddrPort) bool { return true }),
		Waits:    []time.Duration{time.Millisecond, time.Millisecond}, Later: time.Hour, Every: 10 * time.Millisecond, Mail: true}
	for _, c := range change {
		c(&k.options)
	}
	k.open()
	t.Cleanup(k.close)
	return k
}

func (k *kit) must(err error) {
	k.t.Helper()
	if err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) open() {
	k.t.Helper()
	a, err := app.Open(k.options)
	k.must(err)
	k.app, k.db, k.cfg, k.engine, k.owner = a, a.Store, a.Config, a.Engine, a.Owner
	k.must(a.Start())
}

func (k *kit) close() {
	if k.app != nil {
		k.app.Close()
		k.app = nil
	}
}

func (k *kit) chat() string {
	k.t.Helper()
	a, err := k.db.Agent(context.Background(), k.owner.ID, "")
	k.must(err)
	c, err := k.db.CreateChat(context.Background(), k.owner.ID, a.ID, "web", "")
	k.must(err)
	return c.ID
}

func (k *kit) ask(chat, text string, files ...string) store.Task {
	k.t.Helper()
	t, _, err := k.engine.Ask(context.Background(), engine.Ask{Person: k.owner.ID, Chat: chat, Text: text, Files: files})
	k.must(err)
	return t
}

// agent is the main agent's id.
func (k *kit) agent() string {
	k.t.Helper()
	a, err := k.db.Agent(context.Background(), k.owner.ID, "")
	k.must(err)
	return a.ID
}

func (k *kit) task(id string) store.Task {
	k.t.Helper()
	t, err := k.db.Task(context.Background(), k.owner.ID, id)
	k.must(err)
	return t
}

func (k *kit) steps(id string) []store.Step {
	k.t.Helper()
	s, err := k.db.Steps(context.Background(), id)
	k.must(err)
	return s
}

func (k *kit) until(id, state string) store.Task {
	k.t.Helper()
	end := time.Now().Add(60 * time.Second) // long enough for a slow, busy computer
	for time.Now().Before(end) {
		if t := k.task(id); t.State == state {
			return t
		}
		time.Sleep(5 * time.Millisecond)
	}
	k.t.Fatalf("task is %q, not %q", k.task(id).State, state)
	return store.Task{}
}

func (k *kit) month() int64 {
	k.t.Helper()
	n, err := k.db.MonthSpent(context.Background(), "", k.cfg.Current().Month())
	k.must(err)
	return n
}

func (k *kit) script(fn func(ctx context.Context, r brain.Request) (brain.Reply, error)) {
	k.brains = func(config.Model) (brain.Brain, error) { return &brain.Scripted{Script: fn}, nil }
}

// ---- A pretend AI service ----

// service speaks the streaming form of both APIs and records what it received.
type service struct {
	*httptest.Server
	mu     sync.Mutex
	bodies [][]byte
	keys   []string
	fail   func(n int) int // returns a status code, or 0 to answer
	reply  string
	in     int
	out    int
	noUse  bool
}

func newService(t testing.TB, claude bool) *service {
	s := &service{reply: "Tuesday at four works.", in: 1200, out: 30}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"m","type":"model","object":"model","display_name":"M","created_at":"2026-01-01T00:00:00Z","created":1,"owned_by":"x","max_input_tokens":200000,"context_length":32000}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.bodies = append(s.bodies, body)
		key := r.Header.Get("X-Api-Key")
		if key == "" {
			key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		s.keys = append(s.keys, key)
		n := len(s.bodies)
		fail := s.fail
		s.mu.Unlock()
		if fail != nil {
			if code := fail(n); code != 0 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(code)
				fmt.Fprint(w, `{"type":"error","error":{"type":"some_error","message":"no"}}`)
				return
			}
		}
		text := s.reply
		tool := bytes.Contains(body, []byte("save_number"))
		if bytes.Contains(body, []byte("What colour")) {
			text = "Red"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(event string, data any) {
			b, _ := json.Marshal(data)
			if claude {
				fmt.Fprintf(w, "event: %s\n", event)
			}
			fmt.Fprintf(w, "data: %s\n\n", b)
			w.(http.Flusher).Flush()
		}
		type m = map[string]any
		words := strings.SplitAfter(text, " ")
		if claude {
			send("message_start", m{"type": "message_start", "message": m{"id": "msg_1", "type": "message", "role": "assistant", "model": "m", "content": []any{}, "stop_reason": nil, "stop_sequence": nil,
				"usage": m{"input_tokens": s.in - 1000, "cache_read_input_tokens": 1000, "cache_creation_input_tokens": 0, "output_tokens": 1}}})
			stop := "end_turn"
			if tool {
				stop = "tool_use"
				send("content_block_start", m{"type": "content_block_start", "index": 0, "content_block": m{"type": "tool_use", "id": "t1", "name": "save_number", "input": m{}}})
				send("content_block_delta", m{"type": "content_block_delta", "index": 0, "delta": m{"type": "input_json_delta", "partial_json": `{"number": 42}`}})
			} else {
				send("content_block_start", m{"type": "content_block_start", "index": 0, "content_block": m{"type": "text", "text": ""}})
				for _, x := range words {
					send("content_block_delta", m{"type": "content_block_delta", "index": 0, "delta": m{"type": "text_delta", "text": x}})
				}
			}
			send("content_block_stop", m{"type": "content_block_stop", "index": 0})
			send("message_delta", m{"type": "message_delta", "delta": m{"stop_reason": stop, "stop_sequence": nil}, "usage": m{"output_tokens": s.out}})
			send("message_stop", m{"type": "message_stop"})
			return
		}
		chunk := func(delta m, finish any) {
			send("", m{"id": "c", "object": "chat.completion.chunk", "created": 1, "model": "m", "choices": []any{m{"index": 0, "delta": delta, "finish_reason": finish}}})
		}
		if tool {
			chunk(m{"tool_calls": []any{m{"index": 0, "id": "t1", "type": "function", "function": m{"name": "save_number", "arguments": `{"number":`}}}}, nil)
			chunk(m{"tool_calls": []any{m{"index": 0, "function": m{"arguments": `42}`}}}}, nil)
			chunk(m{}, "tool_calls")
		} else {
			for _, x := range words {
				chunk(m{"content": x}, nil)
			}
			chunk(m{}, "stop")
		}
		if !s.noUse {
			send("", m{"id": "c", "object": "chat.completion.chunk", "created": 1, "model": "m", "choices": []any{}, "usage": m{"prompt_tokens": s.in, "completion_tokens": s.out, "total_tokens": s.in + s.out, "prompt_tokens_details": m{"cached_tokens": 1000}}})
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *service) got() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.bodies...)
}

// ---- A browser ----

type browser struct {
	t     testing.TB
	base  string
	http  *http.Client
	token string
}

func (k *kit) serve() (*httptest.Server, string) {
	k.t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	k.app.Addr = srv.Listener.Addr().String()
	quit, stop := context.WithCancel(context.Background())
	srv.Config.Handler = (&web.Server{App: k.app, Quit: quit}).Handler()
	srv.Start()
	k.t.Cleanup(func() { stop(); srv.Close() })
	link, err := k.db.NewSignInLink(context.Background(), k.owner.ID)
	k.must(err)
	return srv, link
}

func (k *kit) browser() *browser {
	k.t.Helper()
	srv, link := k.serve()
	return k.signIn(srv.URL, link)
}

// signIn opens a new browser with a link.
func (k *kit) signIn(base, link string) *browser {
	k.t.Helper()
	jar, _ := cookiejar.New(nil)
	b := &browser{t: k.t, base: base, http: &http.Client{Jar: jar}}
	if code, body := b.call("POST", "/session", map[string]string{"link": link}); code != 200 {
		k.t.Fatalf("sign in: %d %s", code, body)
	}
	_, body := b.call("GET", "/session", nil)
	var s struct{ Token string }
	k.must(json.Unmarshal(body, &s))
	b.token = s.Token
	return b
}

// get reads an answer into a value and expects success.
func (b *browser) get(path string, into any) {
	b.t.Helper()
	code, body := b.call("GET", path, nil)
	if code != 200 {
		b.t.Fatalf("GET %s: %d %s", path, code, body)
	}
	if err := json.Unmarshal(body, into); err != nil {
		b.t.Fatalf("GET %s: %v in %.300s", path, err, body)
	}
}

// do makes a change and expects success.
func (b *browser) do(method, path string, in, into any) {
	b.t.Helper()
	code, body := b.call(method, path, in)
	if code != 200 {
		b.t.Fatalf("%s %s: %d %s", method, path, code, body)
	}
	if into != nil {
		if err := json.Unmarshal(body, into); err != nil {
			b.t.Fatalf("%s %s: %v in %.300s", method, path, err, body)
		}
	}
}

func (b *browser) call(method, path string, in any, header ...string) (int, []byte) {
	b.t.Helper()
	var body io.Reader
	if in != nil {
		x, _ := json.Marshal(in)
		body = bytes.NewReader(x)
	}
	r, err := http.NewRequest(method, b.base+"/api/v1"+path, body)
	if err != nil {
		b.t.Fatal(err)
	}
	r.Header.Set("X-Cairn-Token", b.token)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
		if header[i] == "Host" {
			r.Host = header[i+1]
		}
	}
	res, err := b.http.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

func host(raw string) string { u, _ := url.Parse(raw); return u.Host }

func ask(person, chat, text string) engine.Ask {
	return engine.Ask{Person: person, Chat: chat, Text: text}
}
