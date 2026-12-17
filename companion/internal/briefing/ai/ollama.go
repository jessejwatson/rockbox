// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// DefaultOllamaURL is where Ollama listens unless configured otherwise.
const DefaultOllamaURL = "http://localhost:11434"

// DefaultLocalModel is the model `quaver briefing writer setup` pulls. See
// DESIGN.md "Companion: Daily Briefing AI writer (DB-T02)", "Choosing the
// default model", for the comparison behind it.
const DefaultLocalModel = "phi4-mini"

// Ollama talks to a local Ollama server (https://ollama.com).
type Ollama struct {
	URL   string // DefaultOllamaURL when empty
	Model string // DefaultLocalModel when empty
	HTTP  *http.Client
	// KeepAlive keeps the model loaded between calls ("5m" when empty), so
	// the per-article summaries don't reload it each time.
	KeepAlive string
	// Threads is the CPU threads Ollama uses (num_thread); 0 is its own
	// choice, every core. TestRealOllama sets it to time a smaller server.
	Threads int
}

func (o *Ollama) url() string {
	if o.URL == "" {
		return DefaultOllamaURL
	}
	return strings.TrimRight(o.URL, "/")
}

func (o *Ollama) model() string {
	if o.Model == "" {
		return DefaultLocalModel
	}
	return o.Model
}

func (o *Ollama) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return http.DefaultClient
}

// Name implements Provider.
func (o *Ollama) Name() string { return "ollama " + o.model() }

// Cloud implements Provider: Ollama runs on this computer (or one the user
// chose with URL).
func (o *Ollama) Cloud() bool { return false }

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaChat struct {
	Model     string          `json:"model"`
	Messages  []ollamaMessage `json:"messages"`
	Stream    bool            `json:"stream"`
	Format    any             `json:"format,omitempty"`
	KeepAlive string          `json:"keep_alive,omitempty"`
	Options   map[string]any  `json:"options,omitempty"`
}

type ollamaReply struct {
	Message   ollamaMessage `json:"message"`
	EvalCount int           `json:"eval_count"`
	Error     string        `json:"error"`
}

// Generate implements Provider.
func (o *Ollama) Generate(ctx context.Context, r Request) (Result, error) {
	body := ollamaChat{
		Model:     o.model(),
		Stream:    false,
		KeepAlive: o.KeepAlive,
		Options: map[string]any{
			"temperature": 0.3,
			// Room for the facts, About me and the instructions.
			"num_ctx": 8192,
		},
	}
	if body.KeepAlive == "" {
		body.KeepAlive = "5m"
	}
	if o.Threads > 0 {
		body.Options["num_thread"] = o.Threads
	}
	if r.MaxTokens > 0 {
		body.Options["num_predict"] = r.MaxTokens
	}
	if r.Schema != nil {
		body.Format = r.Schema // Ollama ≥ 0.5 constrains the reply to it
	}
	if r.System != "" {
		body.Messages = append(body.Messages, ollamaMessage{"system", r.System})
	}
	body.Messages = append(body.Messages, ollamaMessage{"user", r.User})

	start := time.Now()
	var rep ollamaReply
	if err := o.post(ctx, "/api/chat", body, &rep); err != nil {
		return Result{}, err
	}
	return Result{Text: rep.Message.Content, Elapsed: time.Since(start), Tokens: rep.EvalCount}, nil
}

func (o *Ollama) post(ctx context.Context, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.url()+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.client().Do(req)
	if err != nil {
		return o.connErr(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return o.statusErr(resp.StatusCode, data)
	}
	return json.Unmarshal(data, out)
}

// connErr turns "nothing is listening" into ErrUnavailable; a timeout or a
// cancelled context stays what it is.
func (o *Ollama) connErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return unavailable("Ollama isn't running at %s (start it, or run `quaver briefing writer setup`)", o.url())
	}
	return fmt.Errorf("ollama: %w", err)
}

func (o *Ollama) statusErr(code int, body []byte) error {
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	if code == http.StatusNotFound && strings.Contains(e.Error, "not found") {
		return unavailable("the model %s isn't installed (run `quaver briefing writer setup`, or `ollama pull %s`)", o.model(), o.model())
	}
	if e.Error == "" {
		e.Error = strings.TrimSpace(string(body))
	}
	return fmt.Errorf("ollama: HTTP %d: %s", code, e.Error)
}

// Version reports the server's version, or ErrUnavailable when nothing is
// listening.
func (o *Ollama) Version(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.url()+"/api/version", nil)
	if err != nil {
		return "", err
	}
	resp, err := o.client().Do(req)
	if err != nil {
		return "", o.connErr(err)
	}
	defer resp.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return "", fmt.Errorf("ollama: %s doesn't look like Ollama: %w", o.url(), err)
	}
	return v.Version, nil
}

// Installed reports whether the model has been pulled.
func (o *Ollama) Installed(ctx context.Context) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.url()+"/api/tags", nil)
	if err != nil {
		return false, err
	}
	resp, err := o.client().Do(req)
	if err != nil {
		return false, o.connErr(err)
	}
	defer resp.Body.Close()
	var tags struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		return false, err
	}
	want := o.model()
	if !strings.Contains(want, ":") {
		want += ":latest"
	}
	for _, m := range tags.Models {
		if m.Name == want || m.Model == want {
			return true, nil
		}
	}
	return false, nil
}

// PullProgress is one status line from a pull.
type PullProgress struct {
	Status    string `json:"status"`
	Total     int64  `json:"total"`
	Completed int64  `json:"completed"`
	Error     string `json:"error"`
}

// Pull downloads the model, calling progress for each status line.
func (o *Ollama) Pull(ctx context.Context, progress func(PullProgress)) error {
	b, _ := json.Marshal(map[string]any{"model": o.model(), "stream": true})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.url()+"/api/pull", bytes.NewReader(b))
	if err != nil {
		return err
	}
	resp, err := o.client().Do(req)
	if err != nil {
		return o.connErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return o.statusErr(resp.StatusCode, data)
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		var p PullProgress
		if json.Unmarshal(sc.Bytes(), &p) != nil {
			continue
		}
		if p.Error != "" {
			return fmt.Errorf("ollama pull %s: %s", o.model(), p.Error)
		}
		if progress != nil {
			progress(p)
		}
	}
	return sc.Err()
}
