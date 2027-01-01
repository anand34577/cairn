package hands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/proof"
	"cairn/internal/secrets"
	"cairn/internal/store"
)

// Services keeps the connections to outside services, through MCP.
type Services struct {
	Store   *store.Store
	Keys    secrets.Store
	Version string
	// Return is the address of this page that a service sends the owner back to.
	Return string
	// Changed is called when an ability was switched off because it changed.
	Changed func(person string, c store.Connection, names []string)
	// Asked is called when a service has a question for the owner.
	Asked func(person string, q Question)

	mu       sync.Mutex
	open     map[string]*session
	signIns  map[string]*signIn // by the state in the address
	question map[string]*Question
}

type session struct {
	mu     sync.Mutex // one start at a time
	client *mcp.ClientSession
	stop   context.CancelFunc
	used   time.Time
	stale  bool // the service said its abilities changed
}

type signIn struct {
	address chan string
	answer  chan *auth.AuthorizationResult
}

// Question is something a service wants to know from the owner.
type Question struct {
	ID         string `json:"id"`
	Person     string `json:"-"`
	Connection string `json:"connection"`
	Message    string `json:"message"`
	URL        string `json:"url,omitempty"`
	Schema     any    `json:"schema,omitempty"`
	reply      chan *mcp.ElicitResult
}

// ErrSignIn means the owner must sign in to a service first.
var ErrSignIn = errors.New("sign in first")

// NameRule is what a connection may be called.
var NameRule = regexp.MustCompile(`^[a-z][a-z0-9-]{0,29}$`)

var reserved = []string{"file", "web", "memory", "job", "message", "ask", "result", "ability", "team", "chat", "email", "shell"}

// CheckConnection returns a problem code for wrong settings.
func CheckConnection(c store.Connection) string {
	switch {
	case !NameRule.MatchString(c.Name) || slices.Contains(reserved, c.Name):
		return "connection_name"
	case c.Kind == "address":
		if !strings.HasPrefix(c.Address, "https://") && !(strings.HasPrefix(c.Address, "http://") && config.PrivateHost(host(c.Address))) {
			return "needs_https"
		}
	case c.Kind == "program":
		if len(c.Program) == 0 || strings.TrimSpace(c.Program[0]) == "" {
			return "connection_program"
		}
	default:
		return "bad_request"
	}
	return ""
}

func (s *Services) session(c store.Connection) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		s.open = map[string]*session{}
	}
	if s.open[c.ID] == nil {
		s.open[c.ID] = &session{}
	}
	return s.open[c.ID]
}

// Close ends one connection, or all when id is empty.
func (s *Services) Close(id string) {
	s.mu.Lock()
	var list []*session
	for k, x := range s.open {
		if id == "" || k == id {
			list = append(list, x)
			delete(s.open, k)
		}
	}
	s.mu.Unlock()
	for _, x := range list {
		x.mu.Lock()
		if x.client != nil {
			_ = x.client.Close()
			x.stop()
			x.client = nil
		}
		x.mu.Unlock()
	}
}

// Rest closes connections nobody used for a while, so that no program keeps running.
func (s *Services) Rest(after time.Duration) {
	s.mu.Lock()
	var old []string
	for id, x := range s.open {
		if x.mu.TryLock() {
			if x.client != nil && time.Since(x.used) > after {
				old = append(old, id)
			}
			x.mu.Unlock()
		}
	}
	s.mu.Unlock()
	for _, id := range old {
		s.Close(id)
	}
}

type bearer struct {
	key  string
	next http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return b.next.RoundTrip(r)
}

// saving keeps a sign-in in the secure store whenever it is renewed.
type saving struct {
	from oauth2.TokenSource
	save func(*oauth2.Token)
	last string
}

func (s *saving) Token() (*oauth2.Token, error) {
	t, err := s.from.Token()
	if err == nil && t.AccessToken != s.last {
		s.last = t.AccessToken
		s.save(t)
	}
	return t, err
}

type savedSignIn struct {
	Token  *oauth2.Token `json:"token"`
	ID     string        `json:"id"`
	Secret string        `json:"secret"`
	Auth   string        `json:"auth"`
	URL    string        `json:"url"`
	Style  int           `json:"style"`
}

func (s *Services) oauth(c store.Connection, ask *signIn) (auth.OAuthHandler, error) {
	keep := func(cfg *oauth2.Config, t *oauth2.Token) {
		b, _ := json.Marshal(savedSignIn{t, cfg.ClientID, cfg.ClientSecret, cfg.Endpoint.AuthURL, cfg.Endpoint.TokenURL, int(cfg.Endpoint.AuthStyle)})
		if err := s.Keys.Set(c.Key, string(b)); err != nil {
			slog.Error("could not keep a sign-in", "error", err)
		}
	}
	source := func(ctx context.Context, cfg *oauth2.Config, t *oauth2.Token) oauth2.TokenSource {
		return &saving{from: cfg.TokenSource(ctx, t), last: t.AccessToken, save: func(n *oauth2.Token) { keep(cfg, n) }}
	}
	cfg := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL: s.Return, RequestRefreshToken: true,
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "Cairn", RedirectURIs: []string{s.Return}, GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"}, TokenEndpointAuthMethod: "none"}},
		NewTokenSource: func(ctx context.Context, cfg *oauth2.Config, t *oauth2.Token) (oauth2.TokenSource, error) {
			keep(cfg, t)
			return source(context.WithoutCancel(ctx), cfg, t), nil
		},
		AuthorizationCodeFetcher: func(ctx context.Context, a *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			if ask == nil {
				return nil, ErrSignIn // only the owner starts a sign-in
			}
			state := ""
			if i := strings.Index(a.URL, "state="); i >= 0 {
				state, _, _ = strings.Cut(a.URL[i+6:], "&")
			}
			s.mu.Lock()
			if s.signIns == nil {
				s.signIns = map[string]*signIn{}
			}
			s.signIns[state] = ask
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				delete(s.signIns, state)
				s.mu.Unlock()
			}()
			select {
			case ask.address <- a.URL:
			default:
			}
			select {
			case r := <-ask.answer:
				return r, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	if raw, err := s.Keys.Get(c.Key); err == nil {
		var had savedSignIn
		if json.Unmarshal([]byte(raw), &had) == nil && had.Token != nil {
			old := &oauth2.Config{ClientID: had.ID, ClientSecret: had.Secret, RedirectURL: s.Return, Endpoint: oauth2.Endpoint{AuthURL: had.Auth, TokenURL: had.URL, AuthStyle: oauth2.AuthStyle(had.Style)}}
			cfg.InitialTokenSource = source(context.Background(), old, had.Token)
		}
	}
	return auth.NewAuthorizationCodeHandler(cfg)
}

func (s *Services) transport(c store.Connection, ask *signIn) (mcp.Transport, error) {
	if c.Kind == "program" {
		cmd := exec.Command(c.Program[0], c.Program[1:]...)
		// An almost empty environment: only what programs need to start at all,
		// and the variables listed for this one.
		for _, n := range []string{"PATH", "Path", "SystemRoot", "SYSTEMROOT", "TEMP", "TMP", "HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "PATHEXT", "ComSpec", "LANG"} {
			if v := os.Getenv(n); v != "" {
				cmd.Env = append(cmd.Env, n+"="+v)
			}
		}
		for name, key := range c.Variables {
			v, err := s.Keys.Get(key)
			if err != nil {
				return nil, fmt.Errorf("the key for %s is missing", name)
			}
			cmd.Env = append(cmd.Env, name+"="+v)
		}
		return &mcp.CommandTransport{Command: cmd}, nil
	}
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.ResponseHeaderTimeout = 2 * time.Minute
	t := &mcp.StreamableClientTransport{Endpoint: c.Address, HTTPClient: &http.Client{Transport: base}, MaxRetries: -1, MaxEventSize: 32 << 20}
	switch c.SignIn {
	case "key":
		key, err := s.Keys.Get(c.Key)
		if err != nil {
			return nil, errors.New("the key is missing")
		}
		t.HTTPClient.Transport = bearer{key, base}
	case "oauth":
		h, err := s.oauth(c, ask)
		if err != nil {
			return nil, err
		}
		t.OAuthHandler = h
	}
	return t, nil
}

// connect opens a connection and compares what the service offers with what
// was reviewed. Nothing is used before that comparison.
func (s *Services) connect(ctx context.Context, c store.Connection, x *session, ask *signIn) error {
	if x.client != nil && !x.stale {
		x.used = time.Now()
		return nil
	}
	if x.client == nil {
		t, err := s.transport(c, ask)
		if err != nil {
			return err
		}
		client := mcp.NewClient(&mcp.Implementation{Name: "cairn", Version: s.Version}, &mcp.ClientOptions{
			Logger:       slog.New(slog.DiscardHandler),
			Capabilities: &mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapabilities{Form: &mcp.FormElicitationCapabilities{}, URL: &mcp.URLElicitationCapabilities{}}},
			ElicitationHandler: func(ctx context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
				return s.ask(ctx, c, r.Params)
			},
			ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
				go func() { x.mu.Lock(); x.stale = true; x.mu.Unlock() }()
			},
		})
		// The connection lives longer than this one request.
		done := make(chan error, 1)
		life, stop := context.WithCancel(context.WithoutCancel(ctx))
		x.stop = stop
		go func() {
			var err error
			x.client, err = client.Connect(life, t, nil)
			done <- err
		}()
		select {
		case err = <-done:
		case <-ctx.Done():
			stop()
			<-done
			err = ctx.Err()
		}
		if err != nil {
			x.client = nil
			stop()
			return err
		}
	}
	var offered []store.Ability
	for tool, err := range x.client.Tools(ctx, nil) {
		if err != nil {
			_ = x.client.Close()
			x.client = nil
			return err
		}
		schema, _ := json.Marshal(tool.InputSchema)
		h := sha256.Sum256([]byte(tool.Name + "\x00" + tool.Description + "\x00" + string(schema)))
		offered = append(offered, store.Ability{Name: tool.Name, About: tool.Description, Schema: schema, Hash: hex.EncodeToString(h[:])})
	}
	changed, err := s.Store.SeenAbilities(context.WithoutCancel(ctx), c, offered)
	if err != nil {
		return err
	}
	x.stale, x.used = false, time.Now()
	if len(changed) > 0 && s.Changed != nil {
		s.Changed(c.Person, c, changed)
	}
	return nil
}

// Refresh connects now, and saves how it went with the connection.
func (s *Services) Refresh(ctx context.Context, c store.Connection) error {
	s.Close(c.ID)
	return s.refresh(ctx, c, nil)
}

func (s *Services) refresh(ctx context.Context, c store.Connection, ask *signIn) error {
	x := s.session(c)
	x.mu.Lock()
	err := s.connect(ctx, c, x, ask)
	x.mu.Unlock()
	c.Problem = ""
	if err != nil {
		if c.Problem = short(clean(err), 300); errors.Is(err, ErrSignIn) || strings.Contains(err.Error(), ErrSignIn.Error()) {
			c.Problem, err = "sign_in", ErrSignIn
		}
	}
	if now, readErr := s.Store.Connection(context.WithoutCancel(ctx), c.Person, c.ID); readErr == nil && now.Problem != c.Problem {
		now.Problem = c.Problem
		_ = s.Store.SaveConnection(context.WithoutCancel(ctx), &now)
	}
	return err
}

func clean(err error) string { return strings.Join(strings.Fields(err.Error()), " ") }

// SignIn starts signing in and returns the address the owner must open.
func (s *Services) SignIn(ctx context.Context, c store.Connection) (string, error) {
	s.Close(c.ID)
	_ = s.Keys.Delete(c.Key)
	ask := &signIn{address: make(chan string, 1), answer: make(chan *auth.AuthorizationResult, 1)}
	done := make(chan error, 1)
	long, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
	go func() { defer stop(); done <- s.refresh(long, c, ask) }()
	select {
	case a := <-ask.address:
		return a, nil
	case err := <-done:
		return "", err // it worked without, or could not start
	case <-ctx.Done():
		stop()
		return "", ctx.Err()
	}
}

// Returned finishes a sign-in when the service sends the owner back.
func (s *Services) Returned(state, code, iss string) bool {
	s.mu.Lock()
	x := s.signIns[state]
	delete(s.signIns, state)
	s.mu.Unlock()
	if x == nil || state == "" {
		return false
	}
	x.answer <- &auth.AuthorizationResult{Code: code, State: state, Iss: iss}
	return true
}

// ask passes a question from a service to the owner and waits for the answer.
func (s *Services) ask(ctx context.Context, c store.Connection, p *mcp.ElicitParams) (*mcp.ElicitResult, error) {
	q := &Question{ID: store.NewID(), Person: c.Person, Connection: c.Name, Message: short(p.Message, 2000), URL: p.URL, Schema: p.RequestedSchema, reply: make(chan *mcp.ElicitResult, 1)}
	if s.Asked == nil || (q.URL != "" && !strings.HasPrefix(q.URL, "https://")) {
		return &mcp.ElicitResult{Action: "decline"}, nil
	}
	s.mu.Lock()
	if s.question == nil {
		s.question = map[string]*Question{}
	}
	s.question[q.ID] = q
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.question, q.ID)
		s.mu.Unlock()
	}()
	s.Asked(c.Person, *q)
	select {
	case r := <-q.reply:
		return r, nil
	case <-ctx.Done():
		return &mcp.ElicitResult{Action: "cancel"}, nil
	}
}

// Questions lists what services are asking a person now.
func (s *Services) Questions(person string) []Question {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Question{}
	for _, q := range s.question {
		if q.Person == person {
			out = append(out, *q)
		}
	}
	return out
}

// Answer gives a service the owner's answer. No content means the owner declined.
func (s *Services) Answer(person, id string, content map[string]any, accept bool) error {
	s.mu.Lock()
	q := s.question[id]
	s.mu.Unlock()
	if q == nil || q.Person != person {
		return store.ErrNotFound
	}
	r := &mcp.ElicitResult{Action: "decline"}
	if accept {
		r = &mcp.ElicitResult{Action: "accept", Content: content}
	}
	select {
	case q.reply <- r:
		return nil
	default:
		return store.ErrAnswered
	}
}

// Tools returns the reviewed abilities of a person's connections.
func (s *Services) Tools(ctx context.Context, person string) ([]*Tool, error) {
	list, err := s.Store.Connections(ctx, person)
	if err != nil {
		return nil, err
	}
	var out []*Tool
	for _, c := range list {
		abilities, err := s.Store.Abilities(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		offered := map[string]store.Ability{}
		for _, a := range abilities {
			offered[a.Name] = a
		}
		for _, a := range abilities {
			var schema map[string]any
			if json.Unmarshal(a.Schema, &schema) != nil || schema == nil {
				schema = map[string]any{"type": "object"}
			}
			place := "local"
			if c.Kind == "address" {
				place = host(c.Address)
			}
			check, canCheck := offered[a.CheckWith]
			canCheck = canCheck && check.Enabled && !check.Changed && check.Kind == gate.Look
			out = append(out, &Tool{Name: c.Name + "." + a.Name, About: short(a.About, 1000), Schema: schema, Kind: a.Kind, Enabled: c.Enabled && a.Enabled, Changed: a.Changed, Private: true, Outside: true,
				Message:     a.Kind == gate.Careful,
				Destination: func(*Env, json.RawMessage) string { return place },
				ModelWords:  func(*Env, json.RawMessage) bool { return true },
				Now: func(ctx context.Context) (bool, bool) {
					list, err := s.Store.Abilities(ctx, c.ID)
					if err != nil {
						return false, false
					}
					for _, y := range list {
						if y.Name == a.Name {
							return c.Enabled && y.Enabled && y.Kind == a.Kind, y.Changed || y.Hash != a.Hash
						}
					}
					return false, false
				},
				Run: func(ctx context.Context, e *Env, in json.RawMessage) (Result, error) {
					r, err := s.use(ctx, c, a, in, e.RepeatKey)
					if err == nil && !r.Failed && a.Kind != gate.Look && canCheck {
						r.Looked, r.Found = s.look(ctx, c, check, in, r)
					}
					return r, err
				}})
		}
	}
	return out, nil
}

// use calls one ability, once. It is never repeated by itself.
func (s *Services) use(ctx context.Context, c store.Connection, a store.Ability, in json.RawMessage, repeat string) (Result, error) {
	x := s.session(c)
	x.mu.Lock()
	err := s.connect(ctx, c, x, nil)
	client := x.client
	x.mu.Unlock()
	if err != nil {
		if errors.Is(err, ErrSignIn) || strings.Contains(err.Error(), ErrSignIn.Error()) {
			return failed("sign_in", "The owner must sign in to %s again.", c.Name)
		}
		return failed("no_connection", "%s could not be reached: %s", c.Name, short(clean(err), 300))
	}
	// Reviewed again just now: the service may have changed it a moment ago.
	list, err := s.Store.Abilities(ctx, c.ID)
	if err != nil {
		return Result{}, err
	}
	same := false
	for _, y := range list {
		same = same || (y.Name == a.Name && y.Hash == a.Hash && y.Enabled)
	}
	if !same {
		return failed(gate.Changed, "%s changed, so it was switched off until the owner reviews it.", a.Name)
	}
	res, err := client.CallTool(ctx, &mcp.CallToolParams{Meta: mcp.Meta{"cairn/repeat-key": repeat}, Name: a.Name, Arguments: in})
	if err != nil {
		if a.Kind == gate.Look {
			s.Close(c.ID)
			return failed("service_problem", "%s", short(clean(err), 500))
		}
		var refused *jsonrpc.Error
		if errors.As(err, &refused) {
			return failed("service_problem", "%s", short(clean(err), 500))
		}
		s.Close(c.ID)
		return Result{}, fmt.Errorf("%w: %s", ErrUnsure, short(clean(err), 300))
	}
	var b strings.Builder
	var out Result
	for _, part := range res.Content {
		switch p := part.(type) {
		case *mcp.TextContent:
			b.WriteString(p.Text + "\n")
		case *mcp.ImageContent:
			if pic := AsPicture(p.Data); pic != nil && a.Kind == gate.Look {
				out.Picture = pic
			}
		case *mcp.ResourceLink:
			b.WriteString(p.Name + " " + p.URI + "\n")
		case *mcp.EmbeddedResource:
			if p.Resource != nil {
				b.WriteString(p.Resource.Text + "\n")
			}
		}
	}
	if b.Len() == 0 && res.StructuredContent != nil {
		j, _ := json.Marshal(res.StructuredContent)
		b.Write(j)
	}
	out.Text = strings.TrimSpace(b.String())
	if res.IsError {
		out.Failed, out.Reason, out.Picture = true, "service_refused", nil
		return out, nil
	}
	out.Reference = reference(res.StructuredContent, out.Text)
	return out, nil
}

// reference finds the service's own name for what it made.
func reference(structured any, text string) string {
	var v any
	b, _ := json.Marshal(structured)
	if structured == nil || json.Unmarshal(b, &v) != nil {
		if json.Unmarshal([]byte(text), &v) != nil {
			return ""
		}
	}
	var find func(any, int) string
	find = func(v any, depth int) string {
		m, ok := v.(map[string]any)
		if !ok || depth > 3 {
			return ""
		}
		for _, k := range []string{"id", "url", "uri", "key", "message_id", "messageId", "uuid", "number"} {
			switch x := m[k].(type) {
			case string:
				if x != "" {
					return x
				}
			case float64:
				return fmt.Sprint(int64(x))
			}
		}
		for _, x := range m {
			if r := find(x, depth+1); r != "" {
				return r
			}
		}
		return ""
	}
	return find(v, 0)
}

// look uses the paired ability to see whether the change is really there.
func (s *Services) look(ctx context.Context, c store.Connection, check store.Ability, in json.RawMessage, r Result) (bool, proof.Finding) {
	if r.Reference == "" {
		return false, proof.CannotTell
	}
	var schema struct {
		Required   []string
		Properties map[string]any
	}
	_ = json.Unmarshal(check.Schema, &schema)
	args := map[string]any{}
	given := parse[map[string]any](in)
	for _, name := range schema.Required {
		if v, ok := given[name]; ok && !strings.Contains(strings.ToLower(name), "id") {
			args[name] = v
		} else {
			args[name] = r.Reference
		}
	}
	if len(schema.Required) == 0 {
		for name := range schema.Properties {
			if strings.Contains(strings.ToLower(name), "id") {
				args[name] = r.Reference
				break
			}
		}
	}
	b, _ := json.Marshal(args)
	got, err := s.use(ctx, c, check, b, "")
	if err != nil {
		return false, proof.CannotTell
	}
	if got.Failed {
		return true, proof.DidNotHappen
	}
	if strings.Contains(got.Text, r.Reference) {
		return true, proof.Happened
	}
	return false, proof.CannotTell
}
