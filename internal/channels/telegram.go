package channels

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/live"
	"cairn/internal/secrets"
	"cairn/internal/store"
	"cairn/internal/text"
)

// Telegram is the chat app. It asks Telegram for new messages, so the computer
// needs no public address.
type Telegram struct {
	Store    *store.Store
	Settings func() *config.Settings
	Keys     secrets.Store
	Engine   *engine.Engine
	Live     *live.Hub
	// Base is Telegram's address. Tests use their own.
	Base string
	// Every is how often to look for messages to send.
	Every time.Duration

	client *http.Client
	stop   context.CancelFunc
	wg     sync.WaitGroup
	send   chan struct{}

	mu       sync.Mutex
	name     string            // the bot's name, once known
	problem  string            // code of what is wrong now
	change   map[string]string // chat to the approval whose change is being written
	progress map[string]*progress
	wrong    int
	paused   time.Time // no linking until then
}

type progress struct {
	chat    string
	message int64
	shown   string
	at      time.Time
}

type tgError struct {
	Code  int
	Text  string
	After int
}

func (e *tgError) Error() string { return fmt.Sprintf("telegram %d %s", e.Code, e.Text) }

// Start begins receiving and sending.
func (t *Telegram) Start() {
	if t.Base == "" {
		t.Base = "https://api.telegram.org"
	}
	if t.Every == 0 {
		t.Every = 2 * time.Second
	}
	t.client = &http.Client{Timeout: 70 * time.Second}
	t.change, t.progress, t.send = map[string]string{}, map[string]*progress{}, make(chan struct{}, 1)
	ctx, stop := context.WithCancel(context.Background())
	t.stop = stop
	t.wg.Add(3)
	go func() { defer t.wg.Done(); t.receive(ctx) }()
	go func() { defer t.wg.Done(); t.deliver(ctx) }()
	go func() { defer t.wg.Done(); t.watch(ctx) }()
}

// Close stops the connection.
func (t *Telegram) Close() { t.stop(); t.wg.Wait() }

// State returns the bot's name and what is wrong, if anything.
func (t *Telegram) State() (name, problem string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.name, t.problem
}

func (t *Telegram) key() string {
	s := t.Settings()
	if s.Telegram.Key == "" || s.Safety.LocalOnly {
		return ""
	}
	k, err := t.Keys.Get(s.Telegram.Key)
	if err != nil {
		return ""
	}
	return k
}

// call uses one method of Telegram's API. The address holds the key, so errors
// never show it.
func (t *Telegram) call(ctx context.Context, method string, in any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return t.post(ctx, method, "application/json", b, out)
}

func (t *Telegram) post(ctx context.Context, method, kind string, body []byte, out any) error {
	key := t.key()
	if key == "" {
		return errors.New("no key")
	}
	r, err := http.NewRequestWithContext(ctx, "POST", t.Base+"/bot"+key+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("bad request")
	}
	r.Header.Set("Content-Type", kind)
	res, err := t.client.Do(r)
	if err != nil {
		return errors.New("no connection to Telegram")
	}
	defer res.Body.Close()
	var a struct {
		OK          bool
		Result      json.RawMessage
		ErrorCode   int `json:"error_code"`
		Description string
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 20<<20)).Decode(&a); err != nil {
		return errors.New("Telegram's answer could not be read")
	}
	if !a.OK {
		return &tgError{a.ErrorCode, a.Description, a.Parameters.RetryAfter}
	}
	if out != nil {
		return json.Unmarshal(a.Result, out)
	}
	return nil
}

func (t *Telegram) say(problem string) {
	t.mu.Lock()
	t.problem = problem
	t.mu.Unlock()
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// ---- Receiving ----

type tgFile struct {
	ID   string `json:"file_id"`
	Name string `json:"file_name"`
	Size int64  `json:"file_size"`
	MIME string `json:"mime_type"`
}

type tgMessage struct {
	ID   int64 `json:"message_id"`
	From *struct {
		ID   int64
		Name string `json:"first_name"`
	}
	Chat struct {
		ID   int64
		Type string
	}
	Text, Caption string
	Group         string `json:"media_group_id"`
	Photo         []tgFile
	Document      *tgFile
	Voice, Audio  *tgFile
	Forward       json.RawMessage `json:"forward_origin"`
}

type tgUpdate struct {
	ID      int64 `json:"update_id"`
	Message *tgMessage
	Button  *struct {
		ID   string
		From struct{ ID int64 }
		Data string
	} `json:"callback_query"`
}

func (t *Telegram) receive(ctx context.Context) {
	used := ""
	for ctx.Err() == nil {
		key := t.key()
		if key == "" {
			t.mu.Lock()
			t.name, t.problem = "", ""
			t.mu.Unlock()
			sleep(ctx, 3*time.Second)
			continue
		}
		if key != used {
			var me struct{ Username string }
			if err := t.call(ctx, "getMe", struct{}{}, &me); err != nil {
				t.trouble(ctx, err)
				continue
			}
			used = key
			t.mu.Lock()
			t.name, t.problem = me.Username, ""
			t.mu.Unlock()
			t.Live.Publish("", "health.changed", nil)
		}
		mark, err := t.Store.Marked(ctx, "telegram.offset")
		if err != nil {
			sleep(ctx, 5*time.Second)
			continue
		}
		offset, _ := strconv.ParseInt(mark, 10, 64)
		var list []tgUpdate
		if err := t.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 50, "allowed_updates": []string{"message", "callback_query"}}, &list); err != nil {
			t.trouble(ctx, err)
			continue
		}
		t.say("")
		for i := 0; i < len(list); i++ {
			u := list[i]
			var album []tgMessage
			if m := u.Message; m != nil {
				album = append(album, *m)
				for m.Group != "" && i+1 < len(list) && list[i+1].Message != nil && list[i+1].Message.Group == m.Group {
					i++
					album = append(album, *list[i].Message)
				}
			}
			t.handle(ctx, u, album)
			if err := t.Store.Mark(ctx, "telegram.offset", strconv.FormatInt(list[i].ID+1, 10)); err != nil {
				break
			}
		}
	}
}

func (t *Telegram) trouble(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	wait := 5 * time.Second
	var e *tgError
	switch {
	case errors.As(err, &e) && (e.Code == 401 || e.Code == 404):
		t.say("telegram_key")
		wait = 30 * time.Second
	case errors.As(err, &e) && e.Code == 409:
		t.say("telegram_twice") // another program uses the same bot
		wait = 30 * time.Second
	case errors.As(err, &e) && e.After > 0:
		wait = time.Duration(e.After) * time.Second
	default:
		t.say("telegram_offline")
	}
	sleep(ctx, wait)
}

func (t *Telegram) lang(p store.Person) string {
	if p.Language != "" {
		return p.Language
	}
	return t.Settings().Helper.Language
}

func (t *Telegram) tell(ctx context.Context, chat, words string) {
	if err := t.call(ctx, "sendMessage", map[string]any{"chat_id": chat, "text": words}, nil); err != nil && ctx.Err() == nil {
		slog.Warn("could not send a Telegram message", "error", err)
	}
}

func (t *Telegram) handle(ctx context.Context, u tgUpdate, album []tgMessage) {
	if b := u.Button; b != nil {
		t.pressed(ctx, b.ID, strconv.FormatInt(b.From.ID, 10), b.Data)
		return
	}
	if len(album) == 0 {
		return
	}
	m := album[0]
	if m.Chat.Type != "private" || m.From == nil || m.From.ID != m.Chat.ID {
		return // groups are ignored
	}
	chat := strconv.FormatInt(m.Chat.ID, 10)
	p, err := t.Store.WhoIs(ctx, "telegram", chat)
	if errors.Is(err, store.ErrNotFound) {
		t.link(ctx, chat, m)
		return
	}
	if err != nil {
		slog.Error("could not find who is writing", "error", err)
		return
	}
	lang := t.lang(p)
	words := strings.TrimSpace(m.Text + m.Caption)
	if strings.HasPrefix(words, "/") && t.command(ctx, p, chat, words) {
		return
	}
	t.mu.Lock()
	approval := t.change[chat]
	delete(t.change, chat)
	t.mu.Unlock()
	if approval != "" && words != "" {
		if err := t.Engine.Reply(ctx, p.ID, approval, engine.Answer{Say: "change", Change: words, On: "telegram"}); err != nil {
			t.tell(ctx, chat, text.Get(lang, "error.answered", nil))
		}
		return
	}
	keep := t.Settings().Keep.TextDays
	var files []string
	for i, x := range album {
		if i > 0 && x.Caption != "" {
			words = strings.TrimSpace(words + "\n" + x.Caption)
		}
		f := x.Document
		if n := len(x.Photo); n > 0 {
			f = &tgFile{ID: x.Photo[n-1].ID, Name: fmt.Sprintf("photo-%d.jpg", x.ID), Size: x.Photo[n-1].Size}
		}
		voice := x.Voice
		if voice == nil {
			voice = x.Audio
		}
		if voice != nil {
			b, err := t.download(ctx, *voice)
			said := ""
			if err == nil {
				said, err = t.Engine.Listen(ctx, p, "voice.ogg", b)
			}
			if err != nil || said == "" {
				t.tell(ctx, chat, text.Get(lang, "note.no_voice", nil))
				return
			}
			words = strings.TrimSpace(words + "\n" + said)
			continue
		}
		if f == nil {
			continue
		}
		b, err := t.download(ctx, *f)
		if err != nil {
			t.tell(ctx, chat, text.Get(lang, "note.file_too_large", nil))
			return
		}
		name := path.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if name == "." || name == "/" {
			name = "file"
		}
		saved, err := t.Store.SaveFile(ctx, p.ID, name, engine.TypeOf(name, b), "owner", b, keep)
		if err != nil {
			slog.Error("could not keep a file", "error", err)
			return
		}
		files = append(files, saved.ID)
	}
	if len(m.Forward) > 0 && words != "" { // somebody else wrote it
		saved, err := t.Store.SaveFile(ctx, p.ID, "forwarded message.txt", "text/plain", "outside", []byte(words), keep)
		if err != nil {
			return
		}
		files, words = append(files, saved.ID), text.Get(lang, "note.forwarded", nil)
	}
	if words == "" && len(files) == 0 {
		t.tell(ctx, chat, text.Get(lang, "note.cannot_read", nil))
		return
	}
	c, err := t.chat(ctx, p, chat)
	if err != nil {
		slog.Error("could not open a chat", "error", err)
		return
	}
	if _, _, err := t.Engine.Ask(ctx, engine.Ask{Person: p.ID, Chat: c.ID, Text: words, Files: files}); err != nil {
		slog.Error("could not save a request", "error", err)
		t.tell(ctx, chat, text.Get(lang, "error.internal", nil))
		return
	}
	_ = t.call(ctx, "sendChatAction", map[string]any{"chat_id": chat, "action": "typing"}, nil)
}

func (t *Telegram) chat(ctx context.Context, p store.Person, external string) (store.Chat, error) {
	c, err := t.Store.LatestChat(ctx, p.ID, "telegram", external)
	if errors.Is(err, store.ErrNotFound) {
		a, err := t.Store.Agent(ctx, p.ID, "")
		if err != nil {
			return c, err
		}
		return t.Store.CreateChat(ctx, p.ID, a.ID, "telegram", external)
	}
	return c, err
}

// link connects a phone with the code from the page. Everybody else gets silence.
func (t *Telegram) link(ctx context.Context, chat string, m tgMessage) {
	code := strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m.Text), "/start")))
	if len(code) != 8 || strings.ContainsAny(code, " \n") {
		return
	}
	t.mu.Lock()
	blocked := time.Now().Before(t.paused)
	t.mu.Unlock()
	if blocked {
		return
	}
	p, err := t.Store.LinkChat(ctx, "telegram", chat, m.From.Name, code)
	if err != nil {
		t.mu.Lock()
		if t.wrong++; t.wrong >= 5 {
			t.wrong, t.paused = 0, time.Now().Add(time.Hour)
		}
		t.mu.Unlock()
		return
	}
	t.mu.Lock()
	t.wrong = 0
	t.mu.Unlock()
	t.Live.Publish(p.ID, "health.changed", nil)
	t.tell(ctx, chat, text.Get(t.lang(p), "note.linked", map[string]any{"name": t.Settings().Helper.Name}))
	t.menu(ctx, p, chat)
}

func (t *Telegram) download(ctx context.Context, f tgFile) ([]byte, error) {
	if f.Size > 20<<20 {
		return nil, errors.New("too large")
	}
	var x struct {
		Path string `json:"file_path"`
	}
	if err := t.call(ctx, "getFile", map[string]string{"file_id": f.ID}, &x); err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, "GET", t.Base+"/file/bot"+t.key()+"/"+x.Path, nil)
	if err != nil {
		return nil, errors.New("bad address")
	}
	res, err := t.client.Do(r)
	if err != nil {
		return nil, errors.New("no connection to Telegram")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("the file did not arrive")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 20<<20+1))
	if len(b) > 20<<20 {
		return nil, errors.New("too large")
	}
	return b, err
}

// command carries out a command and answers it. It reports false when the words
// are for the agent.
func (t *Telegram) command(ctx context.Context, p store.Person, chat, words string) bool {
	at := engine.Place{Channel: "telegram", External: chat}
	c, err := t.Store.LatestChat(ctx, p.ID, "telegram", chat)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("could not open a chat", "error", err)
		return true
	}
	at.Chat = c
	said, known, err := t.Engine.Do(ctx, p, at, words)
	if !known {
		return false
	}
	if err != nil {
		slog.Error("a command did not work", "error", err)
		said = engine.Said{Text: text.Get(t.lang(p), "error.internal", nil)}
	}
	t.answer(ctx, chat, said)
	if said.Later != nil { // it asks the AI, and messages must not wait for that
		t.wg.Go(func() { t.answer(ctx, chat, said.Later(ctx)) })
	}
	if first := strings.ToLower(strings.Fields(words)[0]); first == "/help" || first == "/start" || first == "/skills" || strings.HasPrefix(first, "/agent") {
		t.menu(ctx, p, chat)
	}
	return true
}

func (t *Telegram) answer(ctx context.Context, chat string, said engine.Said) {
	list := split(said.Text, 4000)
	for i, piece := range list {
		in := map[string]any{"chat_id": chat, "text": piece}
		if i == len(list)-1 && len(said.Choices) > 0 {
			var rows [][]map[string]string
			for _, c := range said.Choices {
				if len(c.Command) <= 62 { // the most Telegram carries in a button
					rows = append(rows, []map[string]string{{"text": c.Text, "callback_data": "x:" + c.Command}})
				}
			}
			in["reply_markup"] = map[string]any{"inline_keyboard": rows}
		}
		if err := t.call(ctx, "sendMessage", in, nil); err != nil && ctx.Err() == nil {
			slog.Warn("could not send a Telegram message", "error", err)
		}
	}
}

// menu fills the list that Telegram shows when somebody types a slash: the
// commands, then the skills of the agent this phone talks to.
func (t *Telegram) menu(ctx context.Context, p store.Person, chat string) {
	type entry struct {
		Command string `json:"command"`
		About   string `json:"description"`
	}
	var list []entry
	for _, c := range engine.Commands(t.lang(p)) {
		list = append(list, entry{c.Name, c.About})
	}
	agent := ""
	if c, err := t.Store.LatestChat(ctx, p.ID, "telegram", chat); err == nil {
		agent = c.Agent
	} else if a, err := t.Store.Agent(ctx, p.ID, ""); err == nil {
		agent = a.ID
	}
	skills, _ := t.Store.SkillsFor(ctx, p.ID, agent)
	for _, k := range skills {
		if name := strings.ReplaceAll(k.Name, "-", "_"); len(name) <= 32 && len(list) < 60 {
			about := []rune(k.About)
			list = append(list, entry{name, string(about[:min(len(about), 200)])})
		}
	}
	if err := t.call(ctx, "setMyCommands", map[string]any{"commands": list, "scope": map[string]string{"type": "chat", "chat_id": chat}}, nil); err != nil && ctx.Err() == nil {
		slog.Warn("could not set the Telegram menu", "error", err)
	}
}

func (t *Telegram) pressed(ctx context.Context, button, from, data string) {
	answer := func(words string) {
		_ = t.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": button, "text": words}, nil)
	}
	p, err := t.Store.WhoIs(ctx, "telegram", from)
	if err != nil {
		return // a stranger, or a phone that was disconnected
	}
	lang := t.lang(p)
	what, id, _ := strings.Cut(data, ":")
	say := map[string]string{"y": "yes", "t": "yes_task", "n": "no"}[what]
	if what == "x" {
		answer("")
		t.command(ctx, p, from, id)
		return
	}
	if what == "c" {
		if a, err := t.Store.Approval(ctx, p.ID, id); err != nil || a.Answer != "" {
			answer(text.Get(lang, "error.answered", nil))
			return
		}
		t.mu.Lock()
		t.change[from] = id
		t.mu.Unlock()
		answer("")
		t.tell(ctx, from, text.Get(lang, "phone.change", nil))
		return
	}
	if say == "" {
		return
	}
	switch err := t.Engine.Reply(ctx, p.ID, id, engine.Answer{Say: say, On: "telegram"}); {
	case errors.Is(err, engine.ErrPhrase):
		answer(text.Get(lang, "phone.phrase", nil))
	case err != nil:
		answer(text.Get(lang, "error.answered", nil))
	default:
		answer(text.Get(lang, "answer."+say, nil))
	}
}

// ---- Sending ----

func (t *Telegram) deliver(ctx context.Context) {
	for ctx.Err() == nil {
		if t.key() != "" {
			list, err := t.Store.TakeOutgoing(ctx, "telegram", 10)
			if err != nil && ctx.Err() == nil {
				slog.Error("could not read messages to send", "error", err)
			}
			for _, o := range list {
				t.one(ctx, o)
			}
			if len(list) == 10 {
				continue
			}
		}
		select {
		case <-ctx.Done():
		case <-t.send:
		case <-time.After(t.Every):
		}
	}
}

func (t *Telegram) one(ctx context.Context, o store.Outgoing) {
	p, err := t.Store.Person(ctx, o.Person)
	if err != nil {
		_ = t.Store.GiveUpSending(ctx, o.ID)
		return
	}
	s := t.Settings().For(p.Language, p.TimeZone)
	lang := s.Helper.Language
	if !o.Urgent {
		if at, wait := holds(ctx, t.Store, s, p.ID, "telegram"); wait {
			_ = t.Store.SendLater(ctx, o.ID, at.UnixMilli(), true)
			return
		}
	}
	words := o.Text
	in := map[string]any{"chat_id": o.Address, "link_preview_options": map[string]bool{"is_disabled": true}}
	var m store.Message
	switch {
	case o.Approval != "":
		a, err := t.Store.Approval(ctx, o.Person, o.Approval)
		if err != nil || a.Answer != "" {
			_ = t.Store.GiveUpSending(ctx, o.ID) // answered somewhere else
			return
		}
		body, card, err := CardText(lang, a.Card)
		if err != nil {
			_ = t.Store.GiveUpSending(ctx, o.ID)
			return
		}
		words = body
		button := func(key, what string) map[string]string {
			return map[string]string{"text": text.Get(lang, key, nil), "callback_data": what + ":" + o.Approval}
		}
		if card.Phrase != "" {
			words += "\n\n" + text.Get(lang, "phone.phrase", nil)
			in["reply_markup"] = map[string]any{"inline_keyboard": [][]map[string]string{{button("button.no", "n")}}}
			break
		}
		yes := "button.yes"
		if _, ok := text.All(lang)["button.yes."+card.Ability]; ok {
			yes += "." + card.Ability
		}
		rows := [][]map[string]string{{button(yes, "y"), button("button.no", "n")}, {button("button.change", "c")}}
		if card.WholeTask {
			rows = append(rows, []map[string]string{button("button.whole_task", "t")})
		}
		in["reply_markup"] = map[string]any{"inline_keyboard": rows}
	case o.Message != "":
		if m, err = t.Store.Message(ctx, o.Person, o.Message); err != nil {
			_ = t.Store.GiveUpSending(ctx, o.ID)
			return
		}
		if o.Task != "" && m.Sender == "helper" {
			if x, err := t.Store.Task(ctx, o.Person, o.Task); err == nil && x.State == "finished" {
				t.finished(ctx, x.ID)
				if line := ResultLine(lang, x); line != "" {
					words += "\n\n" + line
				}
			}
		}
	}
	if o.Again {
		words = text.Get(lang, "phone.again", nil) + "\n" + words
	}
	external := ""
	for i, piece := range split(words, 4000) {
		in["text"] = piece
		var sent struct {
			ID int64 `json:"message_id"`
		}
		if err := t.call(ctx, "sendMessage", in, &sent); err != nil {
			t.failed(ctx, o, err, i > 0)
			return
		}
		external = strconv.FormatInt(sent.ID, 10)
	}
	for _, f := range m.Files {
		if m.Sender == "owner" {
			break
		}
		if err := t.document(ctx, o, f, "sendDocument", "document"); err != nil {
			slog.Warn("could not send a file", "error", err)
			t.tell(ctx, o.Address, text.Get(lang, "note.file_not_sent", map[string]any{"name": f.Name}))
		}
	}
	if err := t.Store.Sent(ctx, o.ID, external); err != nil && ctx.Err() == nil {
		slog.Error("could not record a delivery", "error", err)
	}
	if m.Sender == "helper" && t.Settings().Voice.SpeakModel != "" && o.Task != "" {
		if audio, err := t.Engine.Speak(ctx, p, m.Text); err == nil {
			_ = t.upload(ctx, o.Address, "sendVoice", "voice", "answer.ogg", audio)
		}
	}
}

func (t *Telegram) failed(ctx context.Context, o store.Outgoing, err error, partly bool) {
	var e *tgError
	if errors.As(err, &e) {
		switch {
		case e.Code == 429:
			_ = t.Store.SendLater(ctx, o.ID, time.Now().Add(time.Duration(max(e.After, 1))*time.Second).UnixMilli(), !partly)
			return
		case e.Code == 400 || e.Code == 403: // it can never arrive
			slog.Warn("Telegram refused a message", "error", err)
			_ = t.Store.GiveUpSending(ctx, o.ID)
			return
		case e.Code < 500:
			_ = t.Store.SendLater(ctx, o.ID, time.Now().Add(time.Minute).UnixMilli(), !partly)
			return
		}
	}
	// No answer: it may have arrived. The next try says so.
	wait := min(time.Duration(5<<min(o.Attempts, 8))*time.Second, 30*time.Minute)
	_ = t.Store.SendLater(context.WithoutCancel(ctx), o.ID, time.Now().Add(wait).UnixMilli(), false)
}

func (t *Telegram) document(ctx context.Context, o store.Outgoing, f store.File, method, field string) error {
	b, name, _, _, err := t.Store.Content(ctx, o.Person, f.ID)
	if err != nil {
		return err
	}
	return t.upload(ctx, o.Address, method, field, name, b)
}

func (t *Telegram) upload(ctx context.Context, chat, method, field, name string, b []byte) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", chat)
	f, err := w.CreateFormFile(field, name)
	if err != nil {
		return err
	}
	_, _ = f.Write(b)
	_ = w.Close()
	return t.post(ctx, method, w.FormDataContentType(), body.Bytes(), nil)
}

// ---- Progress and answers given elsewhere ----

func (t *Telegram) watch(ctx context.Context) {
	for ctx.Err() == nil {
		_, _, c, stop := t.Live.Subscribe(live.All, "")
		for open := true; open; {
			select {
			case <-ctx.Done():
				stop()
				return
			case e, ok := <-c:
				if open = ok; ok {
					t.event(ctx, e)
				}
			}
		}
		stop()
	}
}

func (t *Telegram) event(ctx context.Context, e live.Event) {
	data, _ := e.Data.(map[string]string)
	switch e.Type {
	case "message.added", "approval.asked":
		select {
		case t.send <- struct{}{}:
		default:
		}
	case "approval.closed":
		list, err := t.Store.ApprovalMessages(ctx, data["id"])
		if err != nil || len(list) == 0 {
			return
		}
		p, err := t.Store.Person(ctx, e.Person)
		if err != nil {
			return
		}
		lang := t.lang(p)
		a, err := t.Store.Approval(ctx, e.Person, data["id"])
		if err != nil {
			return
		}
		words, _, err := CardText(lang, a.Card)
		if err != nil {
			return
		}
		for _, x := range list {
			id, _ := strconv.ParseInt(x[1], 10, 64)
			_ = t.call(ctx, "editMessageText", map[string]any{"chat_id": x[0], "message_id": id, "text": split(words, 3900)[0] + "\n\n— " + text.Get(lang, "answer."+data["answer"], nil)}, nil)
		}
	case "step.updated":
		t.show(ctx, e.Person, data)
	case "task.updated":
		if x, ok := e.Data.(store.Task); ok && x.State != "working" && x.State != "queued" {
			t.finished(ctx, x.ID)
		}
	}
}

// show keeps one line up to date while a task works.
func (t *Telegram) show(ctx context.Context, person string, data map[string]string) {
	if data["state"] != "starting" || t.key() == "" {
		return
	}
	c, err := t.Store.Chat(ctx, person, data["chat_id"])
	if err != nil || c.Channel != "telegram" {
		return
	}
	p, err := t.Store.Person(ctx, person)
	if err != nil {
		return
	}
	lang := t.lang(p)
	words := text.Get(lang, "phone.thinking", nil)
	if data["name"] != "model" {
		words = AbilityName(lang, data["name"])
		if data["destination"] != "" {
			words += " · " + data["destination"]
		}
	}
	words += " …"
	t.mu.Lock()
	x := t.progress[data["task_id"]]
	if x == nil {
		x = &progress{chat: c.External}
		t.progress[data["task_id"]] = x
	}
	skip := x.shown == words || time.Since(x.at) < 1500*time.Millisecond
	if !skip {
		x.shown, x.at = words, time.Now()
	}
	id := x.message
	t.mu.Unlock()
	if skip {
		return
	}
	if id != 0 {
		_ = t.call(ctx, "editMessageText", map[string]any{"chat_id": c.External, "message_id": id, "text": words}, nil)
		return
	}
	var sent struct {
		ID int64 `json:"message_id"`
	}
	if t.call(ctx, "sendMessage", map[string]any{"chat_id": c.External, "text": words, "disable_notification": true}, &sent) == nil {
		t.mu.Lock()
		x.message = sent.ID
		t.mu.Unlock()
	}
}

// finished removes the progress line.
func (t *Telegram) finished(ctx context.Context, task string) {
	t.mu.Lock()
	x := t.progress[task]
	delete(t.progress, task)
	t.mu.Unlock()
	if x != nil && x.message != 0 {
		_ = t.call(ctx, "deleteMessage", map[string]any{"chat_id": x.chat, "message_id": x.message}, nil)
	}
}
