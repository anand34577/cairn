// Package brain talks to AI models through one interface.
package brain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"cairn/internal/brain/prices"
	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/secrets"
)

// Picture is an image the owner sent.
type Picture struct {
	Type string `json:"type"` // image/png, image/jpeg, image/gif, image/webp
	Data []byte `json:"data"`
}

// Turn is one part of the conversation.
type Turn struct {
	Role     string       `json:"role"` // owner, helper or results
	Text     string       `json:"text,omitempty"`
	Pictures []Picture    `json:"pictures,omitempty"`
	Calls    []ToolCall   `json:"calls,omitempty"`   // helper: what it asked for
	Results  []ToolResult `json:"results,omitempty"` // results: one for each call before
	// Raw is the reply exactly as the model sent it, and From the model that
	// can read it. Another model gets Text and Calls instead.
	Raw  json.RawMessage `json:"raw,omitempty"`
	From string          `json:"from,omitempty"`
	// Thinking is what a model showed of its thoughts. Echo means the service
	// wants them back while the task goes on.
	Thinking string `json:"thinking,omitempty"`
	Echo     bool   `json:"echo,omitempty"`
}

// ToolResult answers one call.
type ToolResult struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Text   string `json:"text"`
	Failed bool   `json:"failed,omitempty"`
}

// Said is a finished reply as it is saved with its step.
type Said struct {
	Turn
	End     string   `json:"end"`
	Sources []Source `json:"sources,omitempty"`
}

// Tool is an ability offered to the model.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"schema"`
}

// Request is what Cairn wants to ask a model.
type Request struct {
	Model  string `json:"model"`
	System string `json:"system"`
	Turns  []Turn `json:"turns"`
	Tools  []Tool `json:"tools,omitempty"`
	// Think is how hard to think: off, low, medium, high or max. Empty leaves it
	// to the model. ThinkWith is how this model takes it, as its test found out.
	Think     string `json:"think,omitempty"`
	ThinkWith string `json:"think_with,omitempty"`
	// Searches lets Claude use its own web search this many times.
	Searches int64 `json:"searches,omitempty"`
	// Known is how many tokens the service counted for the first KnownSize bytes.
	Known     int64 `json:"-"`
	KnownSize int   `json:"-"`
}

// Fingerprint identifies this exact request.
func (r Request) Fingerprint() string {
	b, _ := json.Marshal(r)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

const pictureTokens = 6_000 // more than any service counts for one picture

// Size is the number of bytes the model has to read.
func (r Request) Size() int {
	n := len(r.System)
	for _, t := range r.Turns {
		n += len(t.Text) + 8 + pictureTokens*len(t.Pictures)
		if len(t.Raw) > 0 {
			n += len(t.Raw) - len(t.Text)
		} else {
			if t.Echo {
				n += len(t.Thinking)
			}
			for _, c := range t.Calls {
				n += len(c.Name) + len(c.Input) + 60
			}
		}
		for _, x := range t.Results {
			n += len(x.Text) + 60
		}
	}
	for _, t := range r.Tools {
		b, _ := json.Marshal(t)
		n += len(b)
	}
	return n
}

// MostTokens is the most the model could have to read. A token is never
// shorter than one byte, and the part already counted by the service is known.
func (r Request) MostTokens() int64 {
	n := int64(r.Size())
	if r.Known > 0 && r.KnownSize <= int(n) {
		n = min(n, r.Known+n-int64(r.KnownSize))
	}
	return n + r.Searches*searchTokens
}

// searchTokens is room for the pages one search brings back.
const searchTokens = 40_000

// How a reply ended.
const (
	Ended    = "ended"
	Cut      = "cut"      // reached the longest allowed reply
	Declined = "declined" // the AI company refused to answer
	UseTool  = "tool"
	Paused   = "paused" // the service wants to be asked to go on
)

// ToolCall is an ability the model wants to use.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// Source is a page a search found.
type Source struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	About string `json:"about,omitempty"`
	Age   string `json:"age,omitempty"`
}

// Reply is a finished answer.
type Reply struct {
	Text       string
	Thinking   string // what the model showed of its thoughts
	Thought    bool   // it did think, shown or not
	Echo       bool
	Calls      []ToolCall
	End        string
	Sources    []Source
	Raw        json.RawMessage // the whole reply in the service's own form
	Searches   int64
	Usage      prices.Usage
	UsageKnown bool
}

// Hooks let the caller watch a call.
type Hooks struct {
	Sending  func(body []byte) error // the exact bytes, before they leave
	Text     func(string)            // each new piece of the answer
	Thinking func(string)            // each new piece of its thoughts
}

// Brain is one model.
type Brain interface {
	Reply(ctx context.Context, pass gate.Pass, req Request, hooks Hooks) (Reply, error)
	// Space asks the service how many tokens the model can read, or returns 0
	// if it does not say. It sends nothing of the owner's.
	Space(ctx context.Context) int64
}

// Error codes.
const (
	Unavailable = "model_unavailable" // worth trying again
	BadKey      = "model_key"
	NoModel     = "model_missing"
	NoCredit    = "model_credit"
	BadRequest  = "model_request"
)

// Error is a failed model call.
type Error struct {
	Code   string
	Detail string // short and technical, never contains a key
	// Billable means the service may have charged for the call.
	Billable bool
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// New returns the adapter for a model.
func New(m config.Model, keys secrets.Store) (Brain, error) {
	switch m.Type {
	case "claude":
		return &claude{m, keys}, nil
	case "openai-style":
		return &openaiStyle{m, keys}, nil
	case "practice":
		return &Scripted{Pause: 25 * time.Millisecond, Script: practice}, nil
	}
	return nil, errors.New("unknown model type " + m.Type)
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// Local servers can pass some models on to a cloud service.
func passesOn(model string) bool {
	return strings.HasSuffix(model, "-cloud") || strings.HasSuffix(model, ":cloud")
}

// OnOwnComputer reports whether a model runs on the owner's own machines.
func OnOwnComputer(m config.Model) bool {
	return m.Type == "practice" || (m.Type == "openai-style" && config.PrivateHost(hostOf(m.URL)) && !passesOn(m.Model))
}

// Destination names who receives the text. "local" means this computer or home network.
func Destination(m config.Model) string {
	host := hostOf(m.URL)
	switch {
	case OnOwnComputer(m):
		return "local"
	case m.Type == "claude" && (host == "" || host == "api.anthropic.com"):
		return "Anthropic"
	case host == "api.openai.com":
		return "OpenAI"
	case config.PrivateHost(host):
		return "ollama.com"
	}
	return host
}

// PriceOf returns the price of a model, and whether it is known.
func PriceOf(m config.Model) (prices.Price, bool) {
	switch {
	case m.Price != nil:
		return prices.Custom(m.Price.Input, m.Price.Reused, m.Price.Output), true
	case OnOwnComputer(m):
		return prices.Free, true
	case m.Type == "claude":
		return prices.Claude(m.Model)
	}
	return prices.Price{}, false
}

// ---- Shared by the network adapters ----

// wire carries one request. It shows the exact bytes to the caller before they
// leave, and remembers how far the request got.
type wire struct {
	sending           func([]byte) error
	written, accepted atomic.Bool
	refused           error
	key               string // added as the last thing before sending
}

var transport = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 5 * time.Minute, // a local model may have to load first
	IdleConnTimeout:       90 * time.Second,
	ForceAttemptHTTP2:     true,
}

func (w *wire) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(r.Body); err != nil {
			return nil, err
		}
		r.Body.Close()
	}
	if w.sending != nil {
		if err := w.sending(body); err != nil {
			w.refused = err
			return nil, err
		}
	}
	trace := &httptrace.ClientTrace{WroteHeaders: func() { w.written.Store(true) }}
	r = r.Clone(httptrace.WithClientTrace(r.Context(), trace))
	if w.key != "" {
		r.Header.Set("Authorization", "Bearer "+w.key)
	}
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	res, err := transport.RoundTrip(r)
	if err == nil && res.StatusCode < 300 {
		w.accepted.Store(true)
	}
	return res, err
}

func (w *wire) client() *http.Client {
	return &http.Client{Transport: w, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // a redirect would take the key and the text elsewhere
	}}
}

// errUnseen means a library answered without using our connection, so nobody
// knows what was sent. It must never happen.
var errUnseen = errors.New("the request was not recorded")

// failed turns a library error into one of Cairn's codes.
func (w *wire) failed(ctx context.Context, status int, kind string, err error) error {
	if w.refused != nil {
		return w.refused
	}
	if ctx.Err() != nil {
		return &Error{Code: Unavailable, Detail: "stopped", Billable: w.written.Load()}
	}
	e := &Error{Code: Unavailable, Detail: kind, Billable: w.accepted.Load() || (status == 0 && w.written.Load())}
	if status > 0 {
		e.Detail = strings.TrimSpace("HTTP " + http.StatusText(status) + " " + kind)
	}
	switch {
	case kind == "billing_error" || kind == "insufficient_quota" || status == 402 || strings.Contains(err.Error(), "credit balance is too low"):
		e.Code = NoCredit
	case w.accepted.Load():
	case status == 401 || status == 403:
		e.Code = BadKey
	case status == 404:
		e.Code = NoModel
	case status == 408 || status == 409 || status == 429 || status >= 500 || status == 0:
	default:
		e.Code = BadRequest
	}
	if e.Detail == "" {
		e.Detail = "no connection"
	}
	return e
}
