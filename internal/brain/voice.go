package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"cairn/internal/gate"
)

// Voice turns speech into text and back, with an OpenAI-style audio service.
type Voice struct{ URL, Key string }

func (v Voice) send(ctx context.Context, path, kind string, body []byte) ([]byte, string, error) {
	r, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(v.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	r.Header.Set("Content-Type", kind)
	w := &wire{key: v.Key}
	c := w.client()
	c.Timeout = 2 * time.Minute
	res, err := c.Do(r)
	if err != nil {
		return nil, "", &Error{Code: Unavailable, Detail: "no connection"}
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 30<<20))
	if err != nil {
		return nil, "", err
	}
	if res.StatusCode != 200 {
		return nil, "", w.failed(ctx, res.StatusCode, "", errors.New("audio"))
	}
	return b, res.Header.Get("Content-Type"), nil
}

// Listen writes down what was said.
func (v Voice) Listen(ctx context.Context, pass gate.Pass, fingerprint, model, name string, audio []byte) (string, error) {
	if _, err := pass.Use(fingerprint); err != nil {
		return "", err
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("model", model)
	_ = w.WriteField("response_format", "json")
	f, err := w.CreateFormFile("file", name)
	if err != nil {
		return "", err
	}
	_, _ = f.Write(audio)
	_ = w.Close()
	out, _, err := v.send(ctx, "/audio/transcriptions", w.FormDataContentType(), b.Bytes())
	if err != nil {
		return "", err
	}
	var t struct{ Text string }
	if err := json.Unmarshal(out, &t); err != nil {
		return "", &Error{Code: BadRequest, Detail: "the answer could not be read"}
	}
	return strings.TrimSpace(t.Text), nil
}

// Speak reads a text aloud and returns an Opus file.
func (v Voice) Speak(ctx context.Context, pass gate.Pass, fingerprint, model, voice, text string) ([]byte, error) {
	if _, err := pass.Use(fingerprint); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(map[string]string{"model": model, "voice": voice, "input": text, "response_format": "opus"})
	out, _, err := v.send(ctx, "/audio/speech", "application/json", b)
	return out, err
}
