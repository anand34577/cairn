package engine

import (
	"context"
	"errors"
	"net/url"

	"cairn/internal/brain"
	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/store"
)

// ErrNoVoice means no speech service is set up.
var ErrNoVoice = errors.New("no_voice")

// voice takes one speech call through the Gate, like every model call. Prices
// of speech services are not known, so the cost is shown as unknown.
func (e *Engine) voice(ctx context.Context, person store.Person, model, fingerprint string, do func(brain.Voice, gate.Pass) error) error {
	s := e.Settings()
	if s.Voice.URL == "" || model == "" {
		return ErrNoVoice
	}
	key := ""
	if s.Voice.Key != "" {
		var err error
		if key, err = e.Keys.Get(s.Voice.Key); err != nil {
			return ErrNoVoice
		}
	}
	u, _ := url.Parse(s.Voice.URL)
	allowed, refusal, err := e.Gate.ModelCall(ctx, gate.Call{Person: person, Limits: s, Model: model, Destination: u.Hostname(), Local: config.PrivateHost(u.Hostname()), Fingerprint: fingerprint})
	if err != nil {
		return err
	}
	if refusal != "" {
		return errors.New(refusal)
	}
	err = do(brain.Voice{URL: s.Voice.URL, Key: key}, allowed.Pass)
	r := store.ModelResult{State: "done", CostKnown: true}
	if err != nil {
		r.State = "failed"
	}
	if _, saveErr := e.Store.FinishModel(context.WithoutCancel(ctx), allowed.Reserved, r); saveErr != nil && err == nil {
		err = saveErr
	}
	return err
}

// Listen writes down a voice message.
func (e *Engine) Listen(ctx context.Context, person store.Person, name string, audio []byte) (words string, err error) {
	model := e.Settings().Voice.ListenModel
	print := gate.Fingerprint("listen "+model, audio)
	err = e.voice(ctx, person, model, print, func(v brain.Voice, p gate.Pass) (err error) {
		words, err = v.Listen(ctx, p, print, model, name, audio)
		return err
	})
	return words, err
}

// Speak reads an answer aloud.
func (e *Engine) Speak(ctx context.Context, person store.Person, words string) (audio []byte, err error) {
	s := e.Settings().Voice
	words = cut(words, 4000)
	print := gate.Fingerprint("speak "+s.SpeakModel, []byte(words))
	err = e.voice(ctx, person, s.SpeakModel, print, func(v brain.Voice, p gate.Pass) (err error) {
		audio, err = v.Speak(ctx, p, print, s.SpeakModel, s.Voice, words)
		return err
	})
	return audio, err
}
