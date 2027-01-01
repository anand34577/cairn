package brain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"cairn/internal/brain/prices"
	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/secrets"
)

type claude struct {
	m    config.Model
	keys secrets.Store
}

func (c *claude) options(w *wire) ([]option.RequestOption, error) {
	key, err := c.keys.Get(c.m.Key)
	if err != nil {
		return nil, &Error{Code: BadKey, Detail: "no key saved"}
	}
	base := c.m.URL
	if base == "" {
		base = "https://api.anthropic.com/"
	}
	// Only these options apply: nothing is taken from the environment.
	return []option.RequestOption{option.WithoutEnvironmentDefaults(), option.WithoutOpenTelemetry(), option.WithBaseURL(base),
		option.WithAPIKey(key), option.WithHTTPClient(w.client()), option.WithMaxRetries(0)}, nil
}

func (c *claude) failed(ctx context.Context, w *wire, err error) error {
	var api *anthropic.Error
	if errors.As(err, &api) {
		return w.failed(ctx, api.StatusCode, string(api.Type()), err)
	}
	return w.failed(ctx, 0, "", err)
}

func (c *claude) Reply(ctx context.Context, pass gate.Pass, req Request, hooks Hooks) (Reply, error) {
	most, err := pass.Use(req.Fingerprint())
	if err != nil {
		return Reply{}, err
	}
	w := &wire{sending: hooks.Sending}
	opts, err := c.options(w)
	if err != nil {
		return Reply{}, err
	}
	p := anthropic.MessageNewParams{Model: req.Model, MaxTokens: most, CacheControl: anthropic.NewCacheControlEphemeralParam()}
	c.think(&p, req, most)
	if req.System != "" {
		p.System = []anthropic.TextBlockParam{{Text: req.System}}
	}
	for _, t := range req.Turns {
		switch t.Role {
		case "helper":
			if len(t.Raw) > 0 && t.From == Family(c.m) {
				// Thinking must go back exactly as it came.
				p.Messages = append(p.Messages, param.Override[anthropic.MessageParam](t.Raw))
				continue
			}
			var blocks []anthropic.ContentBlockParamUnion
			if strings.TrimSpace(t.Text) != "" {
				blocks = append(blocks, anthropic.NewTextBlock(t.Text))
			}
			for _, x := range t.Calls {
				blocks = append(blocks, anthropic.NewToolUseBlock(x.ID, x.Input, x.Name))
			}
			p.Messages = append(p.Messages, anthropic.NewAssistantMessage(blocks...))
		case "results":
			var blocks []anthropic.ContentBlockParamUnion
			for _, x := range t.Results {
				blocks = append(blocks, anthropic.NewToolResultBlock(x.ID, x.Text, x.Failed))
			}
			for _, x := range t.Pictures {
				blocks = append(blocks, anthropic.NewImageBlockBase64(x.Type, base64.StdEncoding.EncodeToString(x.Data)))
			}
			if t.Text != "" {
				blocks = append(blocks, anthropic.NewTextBlock(t.Text))
			}
			p.Messages = append(p.Messages, anthropic.NewUserMessage(blocks...))
		default:
			var blocks []anthropic.ContentBlockParamUnion
			for _, x := range t.Pictures {
				blocks = append(blocks, anthropic.NewImageBlockBase64(x.Type, base64.StdEncoding.EncodeToString(x.Data)))
			}
			p.Messages = append(p.Messages, anthropic.NewUserMessage(append(blocks, anthropic.NewTextBlock(t.Text))...))
		}
	}
	for _, t := range req.Tools {
		p.Tools = append(p.Tools, anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{Name: t.Name, Description: anthropic.String(t.Description),
			EagerInputStreaming: anthropic.Bool(true), InputSchema: param.Override[anthropic.ToolInputSchemaParam](t.Schema)}})
	}
	if req.Searches > 0 {
		p.Tools = append(p.Tools, anthropic.ToolUnionParam{OfWebSearchTool20260318: &anthropic.WebSearchTool20260318Param{MaxUses: anthropic.Int(req.Searches), AllowedCallers: []string{"direct"}}})
	}

	service := anthropic.NewMessageService(opts...)
	stream := service.NewStreaming(ctx, p)
	defer stream.Close()
	var msg anthropic.Message
	for stream.Next() {
		event := stream.Current()
		if err := msg.Accumulate(event); err != nil {
			return Reply{}, &Error{Code: Unavailable, Detail: "unreadable answer", Billable: true}
		}
		if d, ok := event.AsAny().(anthropic.ContentBlockDeltaEvent); ok {
			switch x := d.Delta.AsAny().(type) {
			case anthropic.TextDelta:
				if hooks.Text != nil {
					hooks.Text(x.Text)
				}
			case anthropic.ThinkingDelta:
				if hooks.Thinking != nil && x.Thinking != "" {
					hooks.Thinking(x.Thinking)
				}
			}
		}
	}
	if err := stream.Err(); err != nil {
		return Reply{}, c.failed(ctx, w, err)
	}
	if !w.accepted.Load() {
		return Reply{}, errUnseen
	}
	if msg.StopReason == "" {
		return Reply{}, &Error{Code: Unavailable, Detail: "the answer broke off", Billable: true}
	}
	u := msg.Usage
	out := Reply{End: Ended, UsageKnown: true, Usage: prices.Usage{Input: u.InputTokens, Write: u.CacheCreationInputTokens, Reused: u.CacheReadInputTokens, Output: u.OutputTokens}}
	out.Searches = u.ServerToolUse.WebSearchRequests
	if out.Raw, err = json.Marshal(msg.ToParam()); err != nil {
		return Reply{}, &Error{Code: Unavailable, Detail: "unreadable answer", Billable: true}
	}
	var text, thinking strings.Builder
	for _, b := range msg.Content {
		switch v := b.AsAny().(type) {
		case anthropic.TextBlock:
			text.WriteString(v.Text)
		case anthropic.ThinkingBlock:
			out.Thought = true
			thinking.WriteString(v.Thinking + "\n\n")
		case anthropic.ToolUseBlock:
			out.Calls = append(out.Calls, ToolCall{ID: v.ID, Name: v.Name, Input: v.Input})
		case anthropic.WebSearchToolResultBlock:
			for _, x := range v.Content.OfWebSearchResultBlockArray {
				out.Sources = append(out.Sources, Source{Title: x.Title, URL: x.URL, Age: x.PageAge})
			}
		}
	}
	out.Text, out.Thinking = text.String(), strings.TrimSpace(thinking.String())
	if msg.StopReason != anthropic.StopReasonToolUse {
		out.Calls = nil // a request that broke off half way must not run
	}
	switch msg.StopReason {
	case anthropic.StopReasonEndTurn, anthropic.StopReasonStopSequence:
	case anthropic.StopReasonToolUse:
		out.End = UseTool
	case anthropic.StopReasonPauseTurn:
		out.End = Paused
	case anthropic.StopReasonRefusal:
		out.End = Declined
	default:
		out.End = Cut
	}
	return out, nil
}

// think sets how hard the model thinks. Newer models take a level, and older
// ones a number of tokens.
func (c *claude) think(p *anthropic.MessageNewParams, req Request, most int64) {
	switch req.ThinkWith {
	case "effort":
		if req.Think == "off" {
			p.Thinking = anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}}
			return
		}
		p.Thinking = anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{Display: anthropic.ThinkingConfigAdaptiveDisplaySummarized}}
		if req.Think != "" {
			p.OutputConfig.Effort = anthropic.OutputConfigEffort(req.Think)
		}
	case "budget":
		budget := min(map[string]int64{"low": 1024, "medium": 4096, "high": 8192, "max": 12288}[req.Think], most/2)
		if budget >= 1024 {
			p.Thinking = anthropic.ThinkingConfigParamUnion{OfEnabled: &anthropic.ThinkingConfigEnabledParam{BudgetTokens: budget}}
		}
	}
}

func (c *claude) Space(ctx context.Context) int64 {
	opts, err := c.options(&wire{})
	if err != nil {
		return 0
	}
	service := anthropic.NewModelService(opts...)
	info, err := service.Get(ctx, c.m.Model, anthropic.ModelGetParams{})
	if err != nil {
		return 0
	}
	return info.MaxInputTokens
}
