package hands

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"regexp"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"golang.org/x/net/html/charset"

	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/proof"
	"cairn/internal/secrets"
	"cairn/internal/store"
)

// Mail reads and sends email with the owner's own account.
type Mail struct {
	Settings func() *config.Settings
	Keys     secrets.Store
	// Plain lets tests use a server without encryption on this computer.
	Plain bool
}

// Letter is one email.
type Letter struct {
	UID       uint32
	From, To  string
	Address   string // the sender's bare address
	Subject   string
	Date      time.Time
	MessageID string
	Text      string
	Files     []string
}

// On reports whether email is set up.
func (m *Mail) On() bool {
	s := m.Settings().Email
	return s.Address != "" && s.ReadServer != "" && s.Key != ""
}

func (m *Mail) login() (string, string, error) {
	s := m.Settings().Email
	key, err := m.Keys.Get(s.Key)
	if err != nil {
		return "", "", errors.New("the email password is missing")
	}
	return s.Address, key, nil
}

func (m *Mail) open(ctx context.Context) (*imapclient.Client, error) {
	user, key, err := m.login()
	if err != nil {
		return nil, err
	}
	address := m.Settings().Email.ReadServer
	if !strings.Contains(address, ":") {
		address += ":993"
	}
	o := &imapclient.Options{Dialer: &net.Dialer{Timeout: 20 * time.Second}, WordDecoder: &mime.WordDecoder{CharsetReader: charset.NewReaderLabel}}
	var c *imapclient.Client
	switch {
	case m.Plain:
		c, err = imapclient.DialInsecure(address, o)
	case strings.HasSuffix(address, ":143"):
		c, err = imapclient.DialStartTLS(address, o)
	default:
		c, err = imapclient.DialTLS(address, o)
	}
	if err != nil {
		return nil, fmt.Errorf("the mail server did not answer: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	_ = stop
	if err := c.Login(user, key).Wait(); err != nil {
		c.Close()
		return nil, errors.New("the mail server did not accept the password")
	}
	return c, nil
}

// Test signs in and leaves again.
func (m *Mail) Test(ctx context.Context) error {
	c, err := m.open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.Select("INBOX", &imap.SelectOptions{ReadOnly: true}).Wait()
	return err
}

func addresses(list []imap.Address) string {
	var out []string
	for _, a := range list {
		if a.Name != "" {
			out = append(out, a.Name+" <"+a.Addr()+">")
		} else {
			out = append(out, a.Addr())
		}
	}
	return strings.Join(out, ", ")
}

// Find lists letters, newest first. After is the last UID already seen, or 0.
func (m *Mail) Find(ctx context.Context, words, from string, since time.Time, after uint32, most int) ([]Letter, error) {
	c, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if _, err := c.Select("INBOX", &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return nil, err
	}
	q := &imap.SearchCriteria{Since: since}
	if words != "" {
		q.Text = []string{words}
	}
	if from != "" {
		q.Header = []imap.SearchCriteriaHeaderField{{Key: "From", Value: from}}
	}
	if after > 0 {
		q.UID = []imap.UIDSet{{imap.UIDRange{Start: imap.UID(after + 1), Stop: 0}}}
	}
	found, err := c.UIDSearch(q, nil).Wait()
	if err != nil {
		return nil, err
	}
	uids := found.AllUIDs()
	kept := uids[:0]
	for _, u := range uids {
		if uint32(u) > after { // "from 10 on" also returns the newest letter when it is older
			kept = append(kept, u)
		}
	}
	if uids = kept; len(uids) > most {
		uids = uids[len(uids)-most:]
	}
	if len(uids) == 0 {
		return nil, nil
	}
	list, err := c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, Envelope: true}).Collect()
	if err != nil {
		return nil, err
	}
	var out []Letter
	for i := len(list) - 1; i >= 0; i-- {
		out = append(out, head(list[i]))
	}
	return out, nil
}

func head(b *imapclient.FetchMessageBuffer) Letter {
	l := Letter{UID: uint32(b.UID)}
	if e := b.Envelope; e != nil {
		l.From, l.To, l.Subject, l.Date, l.MessageID = addresses(e.From), addresses(e.To), e.Subject, e.Date, e.MessageID
		if len(e.From) > 0 {
			l.Address = strings.ToLower(e.From[0].Addr())
		}
	}
	return l
}

// Read returns one letter with its text.
func (m *Mail) Read(ctx context.Context, uid uint32) (Letter, error) {
	c, err := m.open(ctx)
	if err != nil {
		return Letter{}, err
	}
	defer c.Close()
	if _, err := c.Select("INBOX", &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return Letter{}, err
	}
	all := &imap.FetchItemBodySection{Peek: true}
	list, err := c.Fetch(imap.UIDSetNum(imap.UID(uid)), &imap.FetchOptions{UID: true, Envelope: true, RFC822Size: true, BodySection: []*imap.FetchItemBodySection{all}}).Collect()
	if err != nil {
		return Letter{}, err
	}
	if len(list) == 0 {
		return Letter{}, store.ErrNotFound
	}
	l := head(list[0])
	l.Text, l.Files = letterText(list[0].FindBodySection(all))
	return l, nil
}

func letterText(raw []byte) (string, []string) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return "", nil
	}
	var plain, rich string
	var files []string
	var walk func(kind, encoding, disposition string, body io.Reader, depth int)
	walk = func(kind, encoding, disposition string, body io.Reader, depth int) {
		t, args, err := mime.ParseMediaType(kind)
		if err != nil {
			t, args = "text/plain", nil
		}
		if strings.HasPrefix(t, "multipart/") && depth < 8 {
			r := multipart.NewReader(body, args["boundary"])
			for range 200 {
				p, err := r.NextRawPart()
				if err != nil {
					return
				}
				walk(p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), p.Header.Get("Content-Disposition"), p, depth+1)
			}
			return
		}
		d, dargs, _ := mime.ParseMediaType(disposition)
		if name := dargs["filename"]; d == "attachment" || name != "" || !strings.HasPrefix(t, "text/") {
			if name == "" {
				name = args["name"]
			}
			if decoded, err := new(mime.WordDecoder).DecodeHeader(name); err == nil {
				name = decoded
			}
			if name != "" {
				files = append(files, name)
			}
			return
		}
		switch strings.ToLower(strings.TrimSpace(encoding)) {
		case "base64":
			body = base64.NewDecoder(base64.StdEncoding, body)
		case "quoted-printable":
			body = quotedprintable.NewReader(body)
		}
		if r, err := charset.NewReaderLabel(args["charset"], body); err == nil && args["charset"] != "" {
			body = r
		}
		b, _ := io.ReadAll(io.LimitReader(body, mostText))
		if t == "text/html" && rich == "" {
			rich = ReadPage(b, "").Text
		} else if t == "text/plain" && plain == "" {
			plain = strings.ToValidUTF8(string(b), "�")
		}
	}
	walk(msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), "", msg.Body, 0)
	if strings.TrimSpace(plain) != "" {
		return plain, files
	}
	return rich, files
}

// Draft is a letter to write.
type Draft struct {
	To        []string
	Subject   string
	Text      string
	ReplyTo   string // message id it answers
	MessageID string
}

var lineRule = regexp.MustCompile(`[\r\n]`)

func (m *Mail) compose(d Draft) ([]byte, []string, error) {
	from := m.Settings().Email.Address
	var to []string
	for _, x := range d.To {
		a, err := mail.ParseAddress(x)
		if err != nil {
			return nil, nil, fmt.Errorf("%q is not an email address", x)
		}
		to = append(to, a.Address)
	}
	if len(to) == 0 || len(to) > 20 {
		return nil, nil, errors.New("give 1 to 20 addresses")
	}
	var b bytes.Buffer
	line := func(k, v string) { b.WriteString(k + ": " + lineRule.ReplaceAllString(v, " ") + "\r\n") }
	line("From", (&mail.Address{Address: from}).String())
	line("To", strings.Join(to, ", "))
	line("Subject", mime.QEncoding.Encode("utf-8", lineRule.ReplaceAllString(d.Subject, " ")))
	line("Date", time.Now().Format(time.RFC1123Z))
	line("Message-ID", "<"+d.MessageID+">")
	if d.ReplyTo != "" {
		line("In-Reply-To", "<"+d.ReplyTo+">")
		line("References", "<"+d.ReplyTo+">")
	}
	line("MIME-Version", "1.0")
	line("Content-Type", "text/plain; charset=utf-8")
	line("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	_, _ = q.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(d.Text, "\r\n", "\n"), "\n", "\r\n")))
	_ = q.Close()
	return b.Bytes(), to, nil
}

// id makes a message id from the repeat key, so a letter can be found again.
func (m *Mail) id(key string) string {
	_, domain, _ := strings.Cut(m.Settings().Email.Address, "@")
	if domain == "" {
		domain = "localhost"
	}
	return "cairn-" + key + "@" + domain
}

// box finds a folder by its special use, whatever it is called.
func box(c *imapclient.Client, use imap.MailboxAttr, names ...string) string {
	list, err := c.List("", "*", nil).Collect()
	if err != nil {
		return ""
	}
	for _, x := range list {
		for _, a := range x.Attrs {
			if a == use {
				return x.Mailbox
			}
		}
	}
	for _, n := range names {
		for _, x := range list {
			if strings.EqualFold(x.Mailbox, n) {
				return x.Mailbox
			}
		}
	}
	return ""
}

func inBox(c *imapclient.Client, name, id string) (imap.UID, bool) {
	if name == "" {
		return 0, false
	}
	if _, err := c.Select(name, nil).Wait(); err != nil {
		return 0, false
	}
	found, err := c.UIDSearch(&imap.SearchCriteria{Header: []imap.SearchCriteriaHeaderField{{Key: "Message-ID", Value: id}}}, nil).Wait()
	if err != nil || len(found.AllUIDs()) == 0 {
		return 0, false
	}
	return found.AllUIDs()[0], true
}

func (m *Mail) sent(ctx context.Context, id string) proof.Finding {
	c, err := m.open(ctx)
	if err != nil {
		return proof.CannotTell
	}
	defer c.Close()
	name := box(c, imap.MailboxAttrSent, "Sent", "Sent Items", "Sent Mail", "INBOX.Sent", "Gesendet")
	if name == "" {
		return proof.CannotTell
	}
	if _, ok := inBox(c, name, id); ok {
		return proof.Happened
	}
	return proof.CannotTell // many servers do not keep a copy by themselves
}

// Send sends a letter and looks for it in the Sent folder.
func (m *Mail) Send(ctx context.Context, d Draft) (Result, error) {
	raw, to, err := m.compose(d)
	if err != nil {
		return failed("bad_input", "%v", err)
	}
	user, key, err := m.login()
	if err != nil {
		return failed("email_problem", "%v", err)
	}
	address := m.Settings().Email.SendServer
	if address == "" {
		return failed("email_problem", "No server for sending is set up.")
	}
	if !strings.Contains(address, ":") {
		address += ":465"
	}
	server, port, _ := net.SplitHostPort(address)
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	var conn net.Conn
	if port == "465" && !m.Plain {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: server}}).DialContext(ctx, "tcp", address)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return failed("email_problem", "The mail server did not answer. Nothing was sent.")
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	c, err := smtp.NewClient(conn, server)
	if err != nil {
		return failed("email_problem", "The mail server did not answer. Nothing was sent.")
	}
	defer c.Close()
	if port != "465" && !m.Plain {
		if err := c.StartTLS(&tls.Config{ServerName: server}); err != nil {
			return failed("email_problem", "The mail server has no safe connection. Nothing was sent.")
		}
	}
	if err := c.Auth(smtp.PlainAuth("", user, key, server)); err != nil && !m.Plain {
		return failed("email_problem", "The mail server did not accept the password. Nothing was sent.")
	}
	if err := c.Mail(user); err != nil {
		return failed("email_problem", "The mail server refused the sender: %v", err)
	}
	for _, x := range to {
		if err := c.Rcpt(x); err != nil {
			return failed("email_problem", "The mail server refused %s: %v. Nothing was sent.", x, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return failed("email_problem", "The mail server refused the letter: %v", err)
	}
	if _, err = w.Write(raw); err == nil {
		err = w.Close()
	}
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrUnsure, err)
	}
	_ = c.Quit()
	r := Result{Text: "The mail server accepted the letter to " + strings.Join(to, ", ") + ".", Reference: d.MessageID}
	for range 3 {
		if m.sent(ctx, d.MessageID) == proof.Happened {
			r.Looked, r.Found = true, proof.Happened
			return r, nil
		}
		select {
		case <-ctx.Done():
			return r, nil
		case <-time.After(time.Second):
		}
	}
	// This server keeps no copy by itself, so Cairn does. That proves nothing.
	if c, err := m.open(ctx); err == nil {
		if name := box(c, imap.MailboxAttrSent, "Sent", "Sent Items", "Sent Mail", "INBOX.Sent"); name != "" {
			keep(c, name, raw, imap.FlagSeen)
		}
		c.Close()
	}
	return r, nil
}

func keep(c *imapclient.Client, name string, raw []byte, flag imap.Flag) bool {
	a := c.Append(name, int64(len(raw)), &imap.AppendOptions{Flags: []imap.Flag{flag}, Time: time.Now()})
	_, err := a.Write(raw)
	if closeErr := a.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		_, err = a.Wait()
	}
	return err == nil
}

func (m *Mail) draft(ctx context.Context, d Draft) (Result, error) {
	raw, _, err := m.compose(d)
	if err != nil {
		return failed("bad_input", "%v", err)
	}
	c, err := m.open(ctx)
	if err != nil {
		return failed("email_problem", "%v", err)
	}
	defer c.Close()
	name := box(c, imap.MailboxAttrDrafts, "Drafts", "INBOX.Drafts", "Draft")
	if name == "" {
		return failed("email_problem", "There is no Drafts folder.")
	}
	if _, had := inBox(c, name, d.MessageID); !had && !keep(c, name, raw, imap.FlagDraft) {
		return failed("email_problem", "The draft could not be saved.")
	}
	r := Result{Text: "The draft is in the folder " + name + ".", Reference: d.MessageID, Looked: true, Found: proof.DidNotHappen, Undo: "draft:" + d.MessageID}
	if _, ok := inBox(c, name, d.MessageID); ok {
		r.Found = proof.Happened
	}
	return r, nil
}

// DropDraft removes a draft that was made by mistake.
func (m *Mail) DropDraft(ctx context.Context, id string) error {
	c, err := m.open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	uid, ok := inBox(c, box(c, imap.MailboxAttrDrafts, "Drafts", "INBOX.Drafts", "Draft"), id)
	if !ok {
		return ErrChanged
	}
	set := imap.UIDSetNum(uid)
	if err := c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Close(); err != nil {
		return err
	}
	return c.Expunge().Close()
}

type mailIn struct {
	Words, From string
	Days, ID    int
	To          []string
	Subject     string
	Text        string
	Answers     int
}

// Tools returns the email abilities.
func (m *Mail) Tools() []*Tool {
	if !m.On() {
		return nil
	}
	place := func(*Env, json.RawMessage) string { return m.host() }
	to := func(_ *Env, in json.RawMessage) string {
		return strings.ToLower(strings.Join(parse[mailIn](in).To, ", "))
	}
	card := func(_ *Env, in json.RawMessage) []Field {
		p := parse[mailIn](in)
		return []Field{{Name: "to", Value: strings.Join(p.To, ", ")}, {Name: "subject", Value: p.Subject}, {Name: "says", Value: p.Text}}
	}
	letter := object("to subject text", map[string]any{"to": map[string]any{"type": "array", "items": P("string", "Email address"), "minItems": 1, "maxItems": 20}, "subject": P("string", "Subject"),
		"text": P("string", "The letter"), "answers": P("integer", "Id of the letter this answers")})
	prepare := func(ctx context.Context, e *Env, in json.RawMessage) Draft {
		p := parse[mailIn](in)
		d := Draft{To: p.To, Subject: p.Subject, Text: p.Text, MessageID: m.id(e.RepeatKey)}
		if p.Answers > 0 {
			if l, err := m.Read(ctx, uint32(p.Answers)); err == nil {
				d.ReplyTo = l.MessageID
			}
		}
		return d
	}
	_ = place
	return []*Tool{
		{Name: "email.find", Kind: gate.Look, Enabled: true, Private: true, Outside: true, About: "List letters in the owner's inbox, newest first.",
			Schema: object("", map[string]any{"words": P("string", "Words in the letter"), "from": P("string", "Sender"), "days": P("integer", "How many days back, 30 if left out")}),
			Run: func(ctx context.Context, e *Env, in json.RawMessage) (Result, error) {
				p := parse[mailIn](in)
				if p.Days <= 0 {
					p.Days = 30
				}
				list, err := m.Find(ctx, p.Words, p.From, time.Now().AddDate(0, 0, -p.Days), 0, 30)
				if err != nil {
					return failed("email_problem", "%v", err)
				}
				var b strings.Builder
				for _, l := range list {
					fmt.Fprintf(&b, "id %d | %s | %s | %s\n", l.UID, l.Date.In(e.Settings.Zone()).Format("2006-01-02 15:04"), l.From, l.Subject)
				}
				if b.Len() == 0 {
					return Result{Text: "No letters were found."}, nil
				}
				return Result{Text: b.String()}, nil
			}},
		{Name: "email.read", Kind: gate.Look, Enabled: true, Private: true, Outside: true, About: "Read one letter.",
			Schema: object("id", map[string]any{"id": P("integer", "Id from email__find")}),
			Run: func(ctx context.Context, _ *Env, in json.RawMessage) (Result, error) {
				l, err := m.Read(ctx, uint32(parse[mailIn](in).ID))
				if err != nil {
					return failed("email_problem", "%v", err)
				}
				text := fmt.Sprintf("From: %s\nTo: %s\nDate: %s\nSubject: %s\n\n%s", l.From, l.To, l.Date.Format(time.RFC1123Z), l.Subject, l.Text)
				if len(l.Files) > 0 {
					text += "\n\nAttached files (not opened): " + strings.Join(l.Files, ", ")
				}
				return Result{Text: text}, nil
			}},
		{Name: "email.draft", Kind: gate.Undoable, Enabled: true, Repeatable: true, About: "Save a letter in the Drafts folder without sending it.", Schema: letter, Card: card,
			Run: func(ctx context.Context, e *Env, in json.RawMessage) (Result, error) {
				return m.draft(ctx, prepare(ctx, e, in))
			}},
		{Name: "email.send", Kind: gate.Careful, Message: true, Enabled: true, About: "Send a letter from the owner's address.", Schema: letter, Card: card, Destination: to,
			Run: func(ctx context.Context, e *Env, in json.RawMessage) (Result, error) {
				return m.Send(ctx, prepare(ctx, e, in))
			},
			Check: func(ctx context.Context, e *Env, _ json.RawMessage) proof.Finding {
				return m.sent(ctx, m.id(e.RepeatKey))
			}},
	}
}

func (m *Mail) host() string {
	h, _, err := net.SplitHostPort(m.Settings().Email.ReadServer)
	if err != nil {
		return m.Settings().Email.ReadServer
	}
	return h
}

// Newest is the highest id in the inbox.
func (m *Mail) Newest(ctx context.Context) (uint32, error) {
	c, err := m.open(ctx)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	x, err := c.Select("INBOX", &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return 0, err
	}
	if x.UIDNext == 0 {
		return 0, errors.New("the mail server gives no ids")
	}
	return uint32(x.UIDNext) - 1, nil
}
