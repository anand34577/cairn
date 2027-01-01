package brain

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"cairn/internal/brain/prices"
	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/secrets"
)

// openaiStyle speaks the chat form that most AI services and local programs
// understand. It is small enough to need no library.
type openaiStyle struct {
	m    config.Model
	keys secrets.Store
}

func (c *openaiStyle) official() bool { return hostOf(c.m.URL) == "api.openai.com" }

func (c *openaiStyle) do(ctx context.Context, w *wire, method, path string, body []byte) (*http.Response, error) {
	if c.m.Key != "" {
		key, err := c.keys.Get(c.m.Key)
		if err != nil {
			return nil, &Error{Code: BadKey, Detail: "no key saved"}
		}
		w.key = key
	}
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.m.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, &Error{Code: BadRequest, Detail: "the address cannot be used"}
	}
	r.Header.Set("Accept", "text/event-stream, application/json")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	return w.client().Do(r)
}

type oaFunction struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments"`
}

type oaCall struct {
	Index    int64      `json:"-"`
	ID       string     `json:"id"`
	Type     string     `json:"type"`
	Function oaFunction `json:"function"`
}

type oaMessage struct {
	Role      string   `json:"role"`
	Content   any      `json:"content,omitempty"`
	ToolCalls []oaCall `json:"tool_calls,omitempty"`
	For       string   `json:"tool_call_id,omitempty"`
	// Some services want their own thoughts back while a task goes on.
	Reasoning string `json:"reasoning_content,omitempty"`
}

type oaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type oaRequest struct {
	Model         string          `json:"model"`
	Messages      []oaMessage     `json:"messages"`
	Tools         []oaTool        `json:"tools,omitempty"`
	MaxTokens     int64           `json:"max_tokens,omitempty"`
	MaxCompletion int64           `json:"max_completion_tokens,omitempty"`
	Effort        string          `json:"reasoning_effort,omitempty"`
	Stream        bool            `json:"stream"`
	StreamOptions map[string]bool `json:"stream_options"`
}

func (c *openaiStyle) body(req Request, most int64) ([]byte, error) {
	p := oaRequest{Model: req.Model, Stream: true, StreamOptions: map[string]bool{"include_usage": true}}
	if c.official() {
		p.MaxCompletion = most
	} else {
		p.MaxTokens = most // the name every compatible server knows
	}
	switch {
	case req.ThinkWith == "" || req.Think == "":
	case req.Think == "off":
		p.Effort = "none"
	case req.Think == "max":
		p.Effort = "high" // the highest that all of them know
	default:
		p.Effort = req.Think
	}
	add := func(m oaMessage) { p.Messages = append(p.Messages, m) }
	if req.System != "" {
		add(oaMessage{Role: "system", Content: req.System})
	}
	for _, t := range req.Turns {
		switch {
		case t.Role == "helper":
			m := oaMessage{Role: "assistant"}
			if t.Text != "" || len(t.Calls) == 0 {
				m.Content = t.Text
			}
			if t.Echo && t.From == Family(c.m) {
				m.Reasoning = t.Thinking
			}
			for _, x := range t.Calls {
				m.ToolCalls = append(m.ToolCalls, oaCall{ID: x.ID, Type: "function", Function: oaFunction{x.Name, string(x.Input)}})
			}
			add(m)
		case t.Role == "results":
			for _, x := range t.Results {
				add(oaMessage{Role: "tool", Content: x.Text, For: x.ID})
			}
			if len(t.Pictures) > 0 {
				add(withPictures(t))
			} else if t.Text != "" {
				add(oaMessage{Role: "user", Content: t.Text})
			}
		case len(t.Pictures) > 0:
			add(withPictures(t))
		default:
			add(oaMessage{Role: "user", Content: t.Text})
		}
	}
	for _, t := range req.Tools {
		x := oaTool{Type: "function"}
		x.Function.Name, x.Function.Description, x.Function.Parameters = t.Name, t.Description, t.Schema
		p.Tools = append(p.Tools, x)
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(p)
	return bytes.TrimSpace(b.Bytes()), err
}

func withPictures(t Turn) oaMessage {
	type picture struct {
		URL string `json:"url"`
	}
	type part struct {
		Type    string   `json:"type"`
		Text    string   `json:"text,omitempty"`
		Picture *picture `json:"image_url,omitempty"`
	}
	var parts []part
	for _, x := range t.Pictures {
		parts = append(parts, part{Type: "image_url", Picture: &picture{"data:" + x.Type + ";base64," + base64.StdEncoding.EncodeToString(x.Data)}})
	}
	if t.Text != "" {
		parts = append(parts, part{Type: "text", Text: t.Text})
	}
	return oaMessage{Role: "user", Content: parts}
}

type oaError struct {
	Code    any    `json:"code"` // a word or a number
	Type    string `json:"type"`
	Message string `json:"message"`
}

func (e *oaError) name() string {
	if s, ok := e.Code.(string); ok && s != "" {
		return s
	}
	return e.Type
}

// oaChunk is a piece of a streamed answer, or a whole one.
type oaChunk struct {
	Choices []struct {
		Delta, Message oaDelta
		Finish         string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		In     int64 `json:"prompt_tokens"`
		Out    int64 `json:"completion_tokens"`
		Reused struct {
			Cached int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		Details struct {
			Thinking int64 `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	Error *oaError `json:"error"`
}

type oaDelta struct {
	Content   string `json:"content"`
	Refusal   string `json:"refusal"`
	Thought   string `json:"reasoning_content"` // DeepSeek, vLLM and others
	Reasoning string `json:"reasoning"`         // OpenRouter, Ollama
	ToolCalls []struct {
		Index    int64  `json:"index"`
		ID       string `json:"id"`
		Function oaFunction
	} `json:"tool_calls"`
}

const mostLine = 32 << 20

// pieces reads the events of a stream, or one whole answer from a service that
// does not stream.
func pieces(res *http.Response, each func(oaChunk) error) error {
	if strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		b, err := io.ReadAll(io.LimitReader(res.Body, mostLine))
		if err != nil {
			return err
		}
		var c oaChunk
		if err := json.Unmarshal(b, &c); err != nil {
			return &Error{Code: Unavailable, Detail: "unreadable answer", Billable: true}
		}
		return each(c)
	}
	in := bufio.NewReaderSize(res.Body, 64<<10)
	for {
		line, err := in.ReadSlice('\n')
		for errors.Is(err, bufio.ErrBufferFull) { // a very long line
			long := bytes.Clone(line)
			var more []byte
			for errors.Is(err, bufio.ErrBufferFull) && len(long) < mostLine {
				more, err = in.ReadSlice('\n')
				long = append(long, more...)
			}
			if line = long; errors.Is(err, bufio.ErrBufferFull) {
				return &Error{Code: Unavailable, Detail: "unreadable answer", Billable: true}
			}
		}
		if data, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:")); ok {
			data = bytes.TrimSpace(data)
			if string(data) == "[DONE]" {
				return nil
			}
			var c oaChunk
			if json.Unmarshal(data, &c) != nil {
				return &Error{Code: Unavailable, Detail: "unreadable answer", Billable: true}
			}
			if err := each(c); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (c *openaiStyle) Reply(ctx context.Context, pass gate.Pass, req Request, hooks Hooks) (Reply, error) {
	most, err := pass.Use(req.Fingerprint())
	if err != nil {
		return Reply{}, err
	}
	body, err := c.body(req, most)
	if err != nil {
		return Reply{}, err
	}
	w := &wire{sending: hooks.Sending}
	res, err := c.do(ctx, w, "POST", "/chat/completions", body)
	if err != nil {
		var own *Error
		if errors.As(err, &own) {
			return Reply{}, own
		}
		return Reply{}, w.failed(ctx, 0, "", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		var x oaChunk
		kind := ""
		if json.Unmarshal(b, &x) == nil && x.Error != nil {
			kind = x.Error.name()
		}
		return Reply{}, w.failed(ctx, res.StatusCode, kind, errors.New(string(b)))
	}
	var out Reply
	var text, thinking strings.Builder
	finish := ""
	calls := map[int64]*ToolCall{}
	say := func(s string) {
		text.WriteString(s)
		if hooks.Text != nil {
			hooks.Text(s)
		}
	}
	think := func(s string) {
		if s == "" {
			return
		}
		thinking.WriteString(s)
		if hooks.Thinking != nil {
			hooks.Thinking(s)
		}
	}
	split := thoughts{say: say, think: think}
	err = pieces(res, func(chunk oaChunk) error {
		if chunk.Error != nil {
			return &Error{Code: Unavailable, Detail: chunk.Error.name(), Billable: true}
		}
		if u := chunk.Usage; u != nil && u.In+u.Out > 0 {
			out.UsageKnown = true
			out.Usage = prices.Usage{Input: u.In - u.Reused.Cached, Reused: u.Reused.Cached, Output: u.Out}
			out.Thought = out.Thought || u.Details.Thinking > 0
		}
		for _, choice := range chunk.Choices {
			d := choice.Delta
			if d.Content == "" && len(d.ToolCalls) == 0 && d.Thought == "" && d.Reasoning == "" {
				d = choice.Message // a whole answer
			}
			if d.Thought != "" {
				out.Echo = true
				think(d.Thought)
			} else {
				think(d.Reasoning)
			}
			if d.Content != "" {
				split.add(d.Content)
			}
			if d.Refusal != "" {
				finish = "content_filter"
			}
			for i, t := range d.ToolCalls {
				at := t.Index
				if at == 0 && choice.Message.ToolCalls != nil {
					at = int64(i)
				}
				if calls[at] == nil {
					calls[at] = &ToolCall{}
				}
				calls[at].ID += t.ID
				calls[at].Name += t.Function.Name
				calls[at].Input = append(calls[at].Input, t.Function.Arguments...)
			}
			if choice.Finish != "" && finish != "content_filter" {
				finish = choice.Finish
			}
		}
		return nil
	})
	if err != nil {
		var own *Error
		if errors.As(err, &own) && ctx.Err() == nil {
			return Reply{}, own
		}
		return Reply{}, w.failed(ctx, 0, "", err)
	}
	split.end()
	if finish == "" {
		return Reply{}, &Error{Code: Unavailable, Detail: "the answer broke off", Billable: true}
	}
	order := make([]int64, 0, len(calls))
	for i := range calls {
		order = append(order, i)
	}
	sort.Slice(order, func(a, b int) bool { return order[a] < order[b] })
	for _, i := range order {
		x := *calls[i]
		if x.ID == "" { // some local servers leave it out
			x.ID = "call_" + strconv.FormatInt(i, 10)
		}
		if len(x.Input) == 0 {
			x.Input = json.RawMessage("{}")
		}
		out.Calls = append(out.Calls, x)
	}
	out.Text, out.Thinking, out.End = text.String(), strings.TrimSpace(thinking.String()), Ended
	out.Thought = out.Thought || out.Thinking != ""
	switch {
	case finish == "length":
		out.End, out.Calls = Cut, nil // a request that broke off half way must not run
	case len(out.Calls) > 0:
		out.End = UseTool
	case finish == "content_filter":
		out.End = Declined
	}
	return out, nil
}

// thoughts takes the thinking out of an answer. Many local models write it in
// front of the answer, between <think> and </think>.
type thoughts struct {
	say, think func(string)
	held       string
	state      int // 0 before the first letter, 1 inside, 2 after
}

const (
	thinkStart = "<think>"
	thinkEnd   = "</think>"
)

func (t *thoughts) add(s string) {
	if t.state == 2 {
		t.say(s)
		return
	}
	t.held += s
	if t.state == 0 {
		start := strings.TrimLeft(t.held, " \n\r\t")
		if start == "" || (len(start) < len(thinkStart) && strings.HasPrefix(thinkStart, start)) {
			return // not enough to know
		}
		if !strings.HasPrefix(start, thinkStart) {
			t.state = 2
			t.say(t.held)
			t.held = ""
			return
		}
		t.state, t.held = 1, start[len(thinkStart):]
	}
	if inside, after, ok := strings.Cut(t.held, thinkEnd); ok {
		t.think(inside)
		t.state, t.held = 2, ""
		if after = strings.TrimLeft(after, "\n"); after != "" {
			t.say(after)
		}
		return
	}
	// The end mark may be cut in two.
	keep := 0
	for n := min(len(thinkEnd)-1, len(t.held)); n > 0; n-- {
		if strings.HasSuffix(t.held, thinkEnd[:n]) {
			keep = n
			break
		}
	}
	if show := t.held[:len(t.held)-keep]; show != "" {
		t.think(show)
		t.held = t.held[len(show):]
	}
}

func (t *thoughts) end() {
	if t.state == 1 {
		t.think(t.held)
	} else if t.held != "" {
		t.say(t.held)
	}
	t.held = ""
}

// Space reads the size from the service's model list, under the names that
// common servers use for it.
func (c *openaiStyle) Space(ctx context.Context) int64 {
	res, err := c.do(ctx, &wire{}, "GET", "/models/"+url.PathEscape(c.m.Model), nil)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	var fields map[string]any
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&fields) != nil {
		return 0
	}
	for _, name := range []string{"context_length", "context_window", "max_model_len", "max_context_length"} {
		if n, ok := fields[name].(float64); ok && n > 0 {
			return int64(n)
		}
	}
	return 0
}

// Server is a model server found on this computer.
type Server struct {
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Models []string `json:"models"`
}

var localServers = []Server{
	{Name: "Ollama", URL: "http://127.0.0.1:11434/v1"},
	{Name: "LM Studio", URL: "http://127.0.0.1:1234/v1"},
	{Name: "llama.cpp", URL: "http://127.0.0.1:8080/v1"},
}

// FindLocal looks for model servers on this computer. Nothing leaves it.
func FindLocal(ctx context.Context) []Server {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	found := make([]*Server, len(localServers))
	done := make(chan struct{})
	for i, s := range localServers {
		go func() {
			defer func() { done <- struct{}{} }()
			r, err := http.NewRequestWithContext(ctx, "GET", s.URL+"/models", nil)
			if err != nil {
				return
			}
			res, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(r)
			if err != nil {
				return
			}
			defer res.Body.Close()
			var list struct{ Data []struct{ ID string } }
			if res.StatusCode != 200 || json.NewDecoder(http.MaxBytesReader(nil, res.Body, 1<<20)).Decode(&list) != nil || len(list.Data) == 0 {
				return
			}
			for _, m := range list.Data {
				s.Models = append(s.Models, m.ID)
			}
			found[i] = &s
		}()
	}
	for range localServers {
		<-done
	}
	out := []Server{}
	for _, s := range found {
		if s != nil {
			out = append(out, *s)
		}
	}
	return out
}
