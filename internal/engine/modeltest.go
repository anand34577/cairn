package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"time"

	"cairn/internal/brain"
	"cairn/internal/config"
	"cairn/internal/hands"
	"cairn/internal/store"
)

// Abilities is what a test found a model able to do.
type Abilities struct {
	Reply     bool `json:"reply"`
	Streaming bool `json:"streaming"`
	Tools     bool `json:"tools"`
	Images    bool `json:"images"`
	// Thinking is how its thinking is set: effort, budget, or empty when it cannot be.
	Thinking string `json:"thinking,omitempty"`
	// ThinkOff means it can also answer without thinking first.
	ThinkOff bool   `json:"think_off,omitempty"`
	Space    int64  `json:"space"` // tokens it can read, 0 if the service does not say
	Millis   int64  `json:"millis"`
	Problem  string `json:"problem,omitempty"`
	Detail   string `json:"detail,omitempty"`
	TestedAt int64  `json:"tested_at,omitempty"`
}

func redSquare() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			img.Set(x, y, color.RGBA{220, 20, 20, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func nowMillis() int64 { return time.Now().UnixMilli() }

// TestModel finds out what a model can do. The calls are small, but real:
// they pass the Gate and count towards the monthly limit.
func (e *Engine) TestModel(ctx context.Context, person store.Person, name string) (Abilities, error) {
	s := e.Settings()
	m := s.Models[name]
	var a Abilities
	try := func(req brain.Request, onText func(string)) (brain.Reply, error) {
		req.Model = m.Model
		started := nowMillis()
		reply, allowed, refusal, err := e.call(ctx, person, nil, s, name, "", req, 2_200, brain.Hooks{Text: onText})
		if refusal != "" {
			return reply, &brain.Error{Code: refusal}
		}
		if err != nil && allowed.Reserved.SpendingID == "" {
			return reply, err
		}
		if a.Millis == 0 {
			a.Millis = nowMillis() - started
		}
		if _, saveErr := e.Store.FinishModel(context.WithoutCancel(ctx), allowed.Reserved, settle(m, reply, err)); saveErr != nil {
			return reply, saveErr
		}
		return reply, err
	}

	pieces := 0
	reply, err := try(brain.Request{Turns: []brain.Turn{{Role: "owner", Text: "Count from one to ten in words, separated by commas."}}}, func(string) { pieces++ })
	if err != nil {
		var failure *brain.Error
		if !errors.As(err, &failure) {
			return a, err
		}
		a.Problem, a.Detail = failure.Code, failure.Detail
	} else {
		a.Reply = strings.TrimSpace(reply.Text) != ""
		a.Streaming = pieces > 1
		if !a.Reply {
			a.Problem = "empty_answer"
		}
	}
	if a.Reply && m.Type != "practice" {
		if r, err := try(brain.Request{Turns: []brain.Turn{{Role: "owner", Text: "Use the save_number tool to save the number 42."}},
			Tools: []brain.Tool{{Name: "save_number", Description: "Saves one whole number.", Schema: hands.Object("number", map[string]any{"number": hands.P("integer", "The number")})}}}, nil); err == nil {
			for _, c := range r.Calls {
				var in struct{ Number json.Number }
				a.Tools = a.Tools || (c.Name == "save_number" && json.Unmarshal(c.Input, &in) == nil && in.Number == "42")
			}
		}
		if r, err := try(brain.Request{Turns: []brain.Turn{{Role: "owner", Text: "What colour is this picture? Answer with one English word.", Pictures: []brain.Picture{{Type: "image/png", Data: redSquare()}}}}}, nil); err == nil {
			a.Images = strings.Contains(strings.ToLower(r.Text), "red")
		}
		a.Thinking, a.ThinkOff = thinkingOf(m, try)
		if b, err := e.NewBrain(m); err == nil {
			a.Space = b.Space(ctx)
		}
	}
	if ctx.Err() != nil {
		return a, ctx.Err()
	}
	b, err := json.Marshal(a)
	if err != nil {
		return a, err
	}
	a.TestedAt = nowMillis()
	return a, e.Store.SaveModelTest(ctx, store.ModelTest{Model: m.Hash(), Result: string(b)})
}

// thinkingOf finds out how the thinking of a model can be set. A service may
// ignore what it does not know, so another than Claude must show that it thought.
func thinkingOf(m config.Model, try func(brain.Request, func(string)) (brain.Reply, error)) (how string, off bool) {
	ask := func(with, level string) (brain.Reply, error) {
		return try(brain.Request{Think: level, ThinkWith: with, Turns: []brain.Turn{{Role: "owner", Text: "What is 17 times 23? Answer with the number only."}}}, nil)
	}
	if m.Type == "claude" {
		if _, err := ask("effort", "low"); err == nil {
			_, err := ask("effort", "off")
			return "effort", err == nil
		}
		if _, err := ask("budget", "low"); err == nil {
			return "budget", true
		}
		return "", false
	}
	if r, err := ask("effort", "low"); err != nil || (!r.Thought && brain.Destination(m) != "OpenAI") {
		return "", false
	}
	r, err := ask("effort", "off")
	return "effort", err == nil && !r.Thought
}

// Tested returns the saved test of a model, if it was tested as it is set up now.
func (e *Engine) Tested(ctx context.Context, m config.Model) (*Abilities, error) {
	tests, err := e.Store.ModelTests(ctx)
	if err != nil {
		return nil, err
	}
	t, ok := tests[m.Hash()]
	if !ok {
		return nil, nil
	}
	var a Abilities
	if err := json.Unmarshal([]byte(t.Result), &a); err != nil {
		return nil, nil
	}
	a.TestedAt = t.TestedAt
	return &a, nil
}
