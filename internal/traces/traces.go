// Package traces sends finished tasks to a collector in OpenTelemetry format
// (OTLP over HTTP with JSON). It is off by default, and leaves out all text
// unless the owner includes it.
package traces

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"cairn/internal/config"
	"cairn/internal/live"
	"cairn/internal/store"
)

// Sender sends traces when tasks finish.
type Sender struct {
	Store    *store.Store
	Settings func() *config.Settings
	Live     *live.Hub
	stop     context.CancelFunc
	wg       sync.WaitGroup
}

// Start begins listening for finished tasks.
func (s *Sender) Start() {
	ctx, stop := context.WithCancel(context.Background())
	s.stop = stop
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for ctx.Err() == nil {
			_, _, c, done := s.Live.Subscribe(live.All, "")
			for open := true; open; {
				select {
				case <-ctx.Done():
					done()
					return
				case e, ok := <-c:
					open = ok
					cfg := s.Settings()
					if t, is := e.Data.(store.Task); ok && is && t.State == "finished" && e.Type == "task.updated" && cfg.Traces.URL != "" && !cfg.Safety.LocalOnly {
						if err := s.Send(ctx, cfg, t); err != nil && ctx.Err() == nil {
							slog.Warn("could not send a trace", "error", err)
						}
					}
				}
			}
			done()
		}
	}()
}

// Close stops sending.
func (s *Sender) Close() { s.stop(); s.wg.Wait() }

type m = map[string]any

func attr(k string, v any) m {
	switch x := v.(type) {
	case string:
		return m{"key": k, "value": m{"stringValue": x}}
	case bool:
		return m{"key": k, "value": m{"boolValue": x}}
	default:
		return m{"key": k, "value": m{"intValue": fmt.Sprint(x)}}
	}
}

func id(s string, n int) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:n]) }

func nano(ms int64) string { return strconv.FormatInt(ms*1e6, 10) }

// Send sends one task.
func (s *Sender) Send(ctx context.Context, cfg *config.Settings, t store.Task) error {
	steps, err := s.Store.Steps(ctx, t.ID)
	if err != nil {
		return err
	}
	root := t.ID
	if t.Parent != "" {
		root = t.Parent
	}
	status := func(ok bool) m {
		if ok {
			return m{"code": 1}
		}
		return m{"code": 2}
	}
	first := []any{attr("gen_ai.operation.name", "invoke_agent"), attr("gen_ai.agent.id", t.Agent), attr("cairn.outcome", t.Outcome), attr("cairn.cost_micros", t.Cost)}
	if cfg.Traces.Content {
		first = append(first, attr("cairn.title", t.Title))
	}
	span := m{"traceId": id(root, 16), "spanId": id(t.ID, 8), "name": "task", "kind": 1, "startTimeUnixNano": nano(t.CreatedAt), "endTimeUnixNano": nano(max(t.FinishedAt, t.CreatedAt)), "attributes": first, "status": status(t.Outcome == "done")}
	if t.Parent != "" {
		span["parentSpanId"] = id(t.ParentStep, 8)
	}
	spans := []any{span}
	for _, p := range steps {
		if p.StartedAt == 0 {
			continue
		}
		a := []any{attr("cairn.state", p.State), attr("cairn.rule", p.Rule)}
		name := "execute_tool " + p.Name
		if p.Kind == "model" {
			name = "chat " + p.Name
			a = append(a, attr("gen_ai.operation.name", "chat"), attr("gen_ai.request.model", p.Name), attr("gen_ai.provider.name", p.Destination), attr("gen_ai.usage.input_tokens", p.TokensIn),
				attr("gen_ai.usage.output_tokens", p.TokensOut), attr("gen_ai.usage.cache_read.input_tokens", p.TokensReused))
		} else {
			a = append(a, attr("gen_ai.operation.name", "execute_tool"), attr("gen_ai.tool.name", p.Name), attr("cairn.proof", p.Proof), attr("cairn.kind", p.ActionKind))
		}
		if cfg.Traces.Content {
			for key, c := range map[string]string{"cairn.input": p.InputID, "cairn.output": p.OutputID} {
				if b, _, _, _, err := s.Store.Content(ctx, t.Person, c); err == nil {
					a = append(a, attr(key, strings.ToValidUTF8(string(b[:min(len(b), 8000)]), "")))
				}
			}
		}
		spans = append(spans, m{"traceId": id(root, 16), "spanId": id(p.ID, 8), "parentSpanId": id(t.ID, 8), "name": name, "kind": 3, "startTimeUnixNano": nano(p.StartedAt), "endTimeUnixNano": nano(max(p.FinishedAt, p.StartedAt)),
			"attributes": a, "status": status(p.State == "done")})
	}
	b, err := json.Marshal(m{"resourceSpans": []any{m{"resource": m{"attributes": []any{attr("service.name", "cairn")}}, "scopeSpans": []any{m{"scope": m{"name": "cairn"}, "spans": spans}}}}})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	url := strings.TrimRight(cfg.Traces.URL, "/")
	if !strings.HasSuffix(url, "/v1/traces") {
		url += "/v1/traces"
	}
	r, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		return fmt.Errorf("the collector answered with %d", res.StatusCode)
	}
	return nil
}
