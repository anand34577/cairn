package hands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"cairn/internal/brain"
	"cairn/internal/config"
	"cairn/internal/gate"
)

// Web opens public addresses. Private, local and cloud-internal addresses are
// refused at the moment of connecting, after the name was looked up, so a name
// that changes its answer cannot get around it.
type Web struct {
	// Allow lets tests reach a server on this computer.
	Allow  func(netip.AddrPort) bool
	client *http.Client
}

// ErrPlace means an address is not on the public internet, or is blocked.
var ErrPlace = errors.New("this address is not allowed")

var special = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20", "fec0::/10"} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// Public reports whether an address belongs to the open internet.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range special {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// NewWeb returns a careful web reader.
func NewWeb(allow func(netip.AddrPort) bool) *Web {
	w := &Web{Allow: allow}
	d := &net.Dialer{Timeout: 15 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		a, err := netip.ParseAddrPort(address)
		if err != nil || (!Public(a.Addr()) && (w.Allow == nil || !w.Allow(a))) {
			return ErrPlace
		}
		return nil
	}}
	// No proxy: with one, the address could not be checked.
	w.client = &http.Client{Timeout: 40 * time.Second, Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 10, ForceAttemptHTTP2: true}}
	return w
}

// CheckAddress refuses what can be refused before connecting.
func CheckAddress(s *config.Settings, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return "bad_address"
	}
	if a, err := netip.ParseAddr(u.Hostname()); (err == nil && !Public(a)) || config.PrivateHost(u.Hostname()) {
		return gate.PlaceBlocked
	}
	host := strings.ToLower(u.Hostname())
	for _, b := range s.Block.Sites {
		b = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(b)), "*.")
		if b != "" && (host == b || strings.HasSuffix(host, "."+b)) {
			return gate.Blocked
		}
	}
	return ""
}

// Fetched is a page as it came.
type Fetched struct {
	URL, Kind string
	Body      []byte
	Status    int
}

// Get opens an address. Redirects follow the same rules.
func (w *Web) Get(ctx context.Context, s *config.Settings, address string, headers map[string]string, most int64) (Fetched, error) {
	c := *w.client
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if code := w.Check(s, r.URL.String()); code != "" {
			return ErrPlace
		}
		return nil
	}
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return Fetched{}, err
	}
	r.Header.Set("User-Agent", "Mozilla/5.0 (compatible; personal assistant)")
	r.Header.Set("Accept", "text/html,application/xhtml+xml,application/pdf,text/plain,application/json;q=0.9,*/*;q=0.5")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	res, err := c.Do(r)
	if err != nil {
		return Fetched{}, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, most+1))
	if err != nil {
		return Fetched{}, err
	}
	if int64(len(b)) > most {
		return Fetched{}, fmt.Errorf("the page is larger than %d MB", most>>20)
	}
	return Fetched{URL: res.Request.URL.String(), Kind: res.Header.Get("Content-Type"), Body: b, Status: res.StatusCode}, nil
}

// Check refuses addresses that may not be opened.
func (w *Web) Check(s *config.Settings, address string) string {
	code := CheckAddress(s, address)
	if code == gate.PlaceBlocked && w.Allow != nil {
		u, _ := url.Parse(address)
		port := u.Port()
		if port == "" {
			port = "80"
		}
		if a, err := netip.ParseAddrPort(net.JoinHostPort(u.Hostname(), port)); err == nil && w.Allow(a) {
			return ""
		}
	}
	return code
}

// PageText turns what came back into text.
func PageText(f Fetched) (title, text string, err error) {
	kind, _, _ := strings.Cut(strings.ToLower(f.Kind), ";")
	switch {
	case strings.Contains(kind, "html") || (kind == "" && strings.Contains(strings.ToLower(string(f.Body[:min(500, len(f.Body))])), "<html")):
		p := ReadPage(f.Body, f.URL)
		return p.Title, p.Text, nil
	case kind == "application/pdf":
		text, err = TextOf("page.pdf", f.Body)
	default:
		text, err = TextOf("page.txt", f.Body)
	}
	return "", text, err
}

func absolute(base, link string) string {
	link = strings.TrimSpace(link)
	if link == "" || strings.HasPrefix(link, "#") {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	if b, err := url.Parse(base); err == nil && base != "" {
		u = b.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	u.Fragment = ""
	return u.String()
}

var addressRule = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `\\^{}|]+`)

// Addresses lists the web addresses in a text, without the punctuation around them.
func Addresses(text string) []string {
	var out []string
	for _, a := range addressRule.FindAllString(text, -1) {
		for {
			cut := strings.TrimRight(a, ".,;:!?*_]")
			if strings.HasSuffix(cut, ")") && strings.Count(cut, ")") > strings.Count(cut, "(") {
				cut = cut[:len(cut)-1]
			}
			if cut == a {
				break
			}
			a = cut
		}
		out = append(out, a)
	}
	return out
}

// Plain is an address without the parts that do not change where it leads.
func Plain(a string) string {
	a, _, _ = strings.Cut(a, "#")
	return strings.TrimSuffix(a, "/")
}

func host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

type webIn struct{ URL, Words string }

// WebTools returns the abilities that use the web.
func WebTools() []*Tool {
	return []*Tool{
		{Name: "web.search", Kind: gate.Look, Enabled: true, Outside: true,
			About:       "Search the web. Returns titles and addresses. Open the ones you use with web__read.",
			Schema:      object("words", map[string]any{"words": P("string", "What to search for. Never put private details here")}),
			Destination: func(e *Env, _ json.RawMessage) string { return SearchPlace(e.Settings, e.Keys) },
			ModelWords:  func(*Env, json.RawMessage) bool { return true },
			Card: func(_ *Env, in json.RawMessage) []Field {
				return []Field{{Name: "search", Value: parse[webIn](in).Words}}
			},
			Place: func(e *Env, _ json.RawMessage) string {
				if SearchPlace(e.Settings, e.Keys) == "" {
					return "no_search"
				}
				return ""
			},
			Run: webSearch},
		{Name: "web.read", Kind: gate.Look, Enabled: true, Outside: true,
			About:       "Open one public web page or PDF and read its text.",
			Schema:      object("url", map[string]any{"url": P("string", "Full address, copied exactly")}),
			Destination: func(_ *Env, in json.RawMessage) string { return host(parse[webIn](in).URL) },
			ModelWords:  func(e *Env, in json.RawMessage) bool { return !e.Known(parse[webIn](in).URL) },
			Card: func(_ *Env, in json.RawMessage) []Field {
				return []Field{{Name: "address", Value: parse[webIn](in).URL}}
			},
			Place: func(e *Env, in json.RawMessage) string { return e.Web.Check(e.Settings, parse[webIn](in).URL) },
			Run: func(ctx context.Context, e *Env, in json.RawMessage) (Result, error) {
				address := parse[webIn](in).URL
				f, err := e.Web.Get(ctx, e.Settings, address, nil, 10<<20)
				if errors.Is(err, ErrPlace) {
					return failed(gate.PlaceBlocked, "This address leads to a private or blocked place.")
				}
				if err != nil {
					return failed("page_problem", "The page did not open: %v", short(err.Error(), 200))
				}
				if f.Status >= 400 {
					return failed("page_problem", "The site answered with %d %s.", f.Status, http.StatusText(f.Status))
				}
				title, text, err := PageText(f)
				if err != nil {
					return failed("unreadable", "The page opened, but Cairn cannot read it: %v", err)
				}
				if strings.TrimSpace(text) == "" {
					return failed("unreadable", "The page has no text. It may need a browser to show anything.")
				}
				return Result{Text: fmt.Sprintf("Address: %s\nTitle: %s\nOpened: %s\n\n%s", f.URL, title, time.Now().In(e.Settings.Zone()).Format("2006-01-02 15:04"), text), Reference: f.URL}, nil
			}},
	}
}

// HasClaude reports whether a Claude model with a key is set up, and its name.
func HasClaude(s *config.Settings, keys interface{ Get(string) (string, error) }) string {
	for _, name := range []string{s.Use.Short, s.Use.Tasks, s.Use.Jobs, s.Use.Fallback} {
		if m, ok := s.Models[name]; ok && m.Type == "claude" && brain.Destination(m) == "Anthropic" {
			if _, err := keys.Get(m.Key); err == nil {
				return name
			}
		}
	}
	return ""
}

// SearchPlace names who receives search words, or is empty when search is off.
func SearchPlace(s *config.Settings, keys interface{ Get(string) (string, error) }) string {
	kind := s.Search.Source
	if kind == "auto" {
		switch {
		case s.Search.URL != "":
			kind = "searxng"
		case HasClaude(s, keys) != "":
			kind = "claude"
		case s.Search.Key != "":
			kind = "brave"
		}
	}
	switch kind {
	case "claude":
		if HasClaude(s, keys) != "" {
			return "Anthropic"
		}
	case "brave":
		if s.Search.Key != "" {
			return "Brave Search"
		}
	case "searxng":
		if s.Search.URL != "" {
			return host(s.Search.URL)
		}
	}
	return ""
}

func webSearch(ctx context.Context, e *Env, in json.RawMessage) (Result, error) {
	words := strings.TrimSpace(parse[webIn](in).Words)
	if words == "" {
		return failed("bad_input", "Give some words to search for.")
	}
	var list []brain.Source
	var err error
	switch SearchPlace(e.Settings, e.Keys) {
	case "Anthropic":
		list, err = e.Search(ctx, words)
	case "Brave Search":
		list, err = brave(ctx, e, words)
	default:
		list, err = searxng(ctx, e, words)
	}
	if err != nil {
		return failed("search_problem", "The search did not work: %s", short(err.Error(), 200))
	}
	if len(list) == 0 {
		return Result{Text: "Nothing was found for these words."}, nil
	}
	var b strings.Builder
	for i, x := range list {
		if i == 10 {
			break
		}
		fmt.Fprintf(&b, "%d. %s\n   %s\n", i+1, x.Title, x.URL)
		if x.Age != "" {
			fmt.Fprintf(&b, "   Date: %s\n", x.Age)
		}
		if x.About != "" {
			fmt.Fprintf(&b, "   %s\n", short(x.About, 400))
		}
	}
	b.WriteString("\nThese are only titles. Open a page before you rely on it.")
	return Result{Text: b.String(), Reference: words}, nil
}

// BraveAddress can be changed by tests.
var BraveAddress = "https://api.search.brave.com/res/v1/web/search"

var tagRule = regexp.MustCompile(`<[^>]*>`)

func brave(ctx context.Context, e *Env, words string) ([]brain.Source, error) {
	key, err := e.Keys.Get(e.Settings.Search.Key)
	if err != nil {
		return nil, errors.New("the search key is missing")
	}
	f, err := e.Web.Get(ctx, e.Settings, BraveAddress+"?count=10&q="+url.QueryEscape(words), map[string]string{"X-Subscription-Token": key, "Accept": "application/json"}, 2<<20)
	if err != nil {
		return nil, err
	}
	if f.Status != 200 {
		return nil, fmt.Errorf("Brave Search answered with %d", f.Status)
	}
	var out struct {
		Web struct {
			Results []struct{ Title, URL, Description, Age string }
		}
	}
	if err := json.Unmarshal(f.Body, &out); err != nil {
		return nil, errors.New("the answer could not be read")
	}
	var list []brain.Source
	for _, r := range out.Web.Results {
		list = append(list, brain.Source{Title: tagRule.ReplaceAllString(r.Title, ""), URL: r.URL, About: tagRule.ReplaceAllString(r.Description, ""), Age: r.Age})
	}
	return list, nil
}

// searxng asks the owner's own search server, which may be on the home network.
func searxng(ctx context.Context, e *Env, words string) ([]brain.Source, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(e.Settings.Search.URL, "/")+"/search?format=json&q="+url.QueryEscape(words), nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("the search server answered with %d. JSON answers must be switched on there", res.StatusCode)
	}
	var out struct {
		Results []struct {
			Title, URL, Content string
			Date                string `json:"publishedDate"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&out); err != nil {
		return nil, errors.New("the answer could not be read")
	}
	var list []brain.Source
	for _, x := range out.Results {
		list = append(list, brain.Source{Title: x.Title, URL: x.URL, About: x.Content, Age: x.Date})
	}
	return list, nil
}
