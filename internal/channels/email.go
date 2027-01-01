package channels

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/hands"
	"cairn/internal/store"
	"cairn/internal/text"
)

// Email takes requests from linked addresses and answers them.
type Email struct {
	Store    *store.Store
	Settings func() *config.Settings
	Mail     *hands.Mail
	Engine   *engine.Engine
	Every    time.Duration

	stop context.CancelFunc
	wg   sync.WaitGroup
}

// Start begins looking for letters.
func (m *Email) Start() {
	if m.Every == 0 {
		m.Every = 2 * time.Minute
	}
	ctx, stop := context.WithCancel(context.Background())
	m.stop = stop
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		for ctx.Err() == nil {
			if m.Mail.On() && !m.Settings().Safety.LocalOnly {
				if linked, err := m.Store.MailLinked(ctx); err == nil && linked {
					if err := m.receive(ctx); err != nil && ctx.Err() == nil {
						slog.Warn("could not read email", "error", err)
					}
				}
				m.deliver(ctx)
			}
			sleep(ctx, m.Every)
		}
	}()
}

// Close stops looking.
func (m *Email) Close() { m.stop(); m.wg.Wait() }

func (m *Email) receive(ctx context.Context) error {
	mark, err := m.Store.Marked(ctx, "email.last")
	if err != nil {
		return err
	}
	if mark == "" { // old letters are not requests
		n, err := m.Mail.Newest(ctx)
		if err != nil {
			return err
		}
		return m.Store.Mark(ctx, "email.last", strconv.FormatUint(uint64(n), 10))
	}
	last, _ := strconv.ParseUint(mark, 10, 32)
	list, err := m.Mail.Find(ctx, "", "", time.Now().AddDate(0, 0, -7), uint32(last), 50)
	if err != nil {
		return err
	}
	for i := len(list) - 1; i >= 0; i-- { // oldest first
		l := list[i]
		if err := m.one(ctx, l); err != nil {
			return err
		}
		if err := m.Store.Mark(ctx, "email.last", strconv.FormatUint(uint64(l.UID), 10)); err != nil {
			return err
		}
	}
	return nil
}

func (m *Email) one(ctx context.Context, l hands.Letter) error {
	if _, err := m.Store.WhoIs(ctx, "email", l.Address); err != nil {
		return nil // not a linked address
	}
	// The secret word stands alone in the subject.
	var p store.Person
	word, err := "", error(store.ErrNotFound)
	for _, w := range strings.Fields(l.Subject) {
		if p, err = m.Store.WhoWrites(ctx, l.Address, strings.ToUpper(w)); err == nil {
			word = w
			break
		}
	}
	if err != nil {
		return nil // anyone can write a false sender
	}
	full, err := m.Mail.Read(ctx, l.UID)
	if err != nil {
		return err
	}
	var kept []string
	for _, line := range strings.Split(strings.ReplaceAll(full.Text, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, ">") {
			break // the letter it answers
		}
		kept = append(kept, line)
	}
	words := strings.TrimSpace(strings.Join(kept, "\n"))
	subject := strings.TrimSpace(strings.Join(strings.Fields(strings.Replace(l.Subject, word, "", 1)), " "))
	if subject != "" && !strings.HasPrefix(strings.ToLower(subject), "re:") {
		words = strings.TrimSpace(subject + "\n" + words)
	}
	if words == "" {
		return nil
	}
	c, err := m.Store.LatestChat(ctx, p.ID, "email", l.Address)
	if errors.Is(err, store.ErrNotFound) {
		var a store.Agent
		if a, err = m.Store.Agent(ctx, p.ID, ""); err == nil {
			c, err = m.Store.CreateChat(ctx, p.ID, a.ID, "email", l.Address)
		}
	}
	if err != nil {
		return err
	}
	_, _, err = m.Engine.Ask(ctx, engine.Ask{Person: p.ID, Chat: c.ID, Text: words})
	return err
}

func (m *Email) deliver(ctx context.Context) {
	list, err := m.Store.TakeOutgoing(ctx, "email", 10)
	if err != nil {
		return
	}
	for _, o := range list {
		p, err := m.Store.Person(ctx, o.Person)
		if err != nil || o.Approval != "" {
			_ = m.Store.GiveUpSending(ctx, o.ID)
			continue
		}
		s := m.Settings().For(p.Language, p.TimeZone)
		words, subject := o.Text, s.Helper.Name
		if x, err := m.Store.Task(ctx, o.Person, o.Task); err == nil {
			subject = "Re: " + x.Title
			if line := ResultLine(s.Helper.Language, x); x.State == "finished" && line != "" {
				words += "\n\n" + line
			}
		}
		if o.Again {
			words = text.Get(s.Helper.Language, "phone.again", nil) + "\n" + words
		}
		r, err := m.Mail.Send(ctx, hands.Draft{To: []string{o.Address}, Subject: subject, Text: words, MessageID: "cairn-" + o.ID + "@cairn"})
		switch {
		case err != nil:
			_ = m.Store.SendLater(ctx, o.ID, time.Now().Add(5*time.Minute).UnixMilli(), false)
		case r.Failed && o.Attempts >= 20:
			_ = m.Store.GiveUpSending(ctx, o.ID)
		case r.Failed:
			_ = m.Store.SendLater(ctx, o.ID, time.Now().Add(5*time.Minute).UnixMilli(), true)
		default:
			_ = m.Store.Sent(ctx, o.ID, r.Reference)
		}
	}
}
