// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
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

// OpenAICompatible talks to any server with an OpenAI-style
// /chat/completions endpoint (OpenAI itself, OpenRouter, Groq, LM Studio,
// llama.cpp's server, vLLM, …).
type OpenAICompatible struct {
	BaseURL string // e.g. https://api.openai.com/v1
	Model   string
	Key     string // may be empty for a local server
	HTTP    *http.Client
}

func (o *OpenAICompatible) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return http.DefaultClient
}

// Name implements Provider.
func (o *OpenAICompatible) Name() string { return "openai-compatible " + o.Model + " at " + o.BaseURL }

// Cloud implements Provider. A loopback base URL (LM Studio, llama.cpp)
// stays on this computer; anything else is treated as cloud.
func (o *OpenAICompatible) Cloud() bool { return !isLoopback(o.BaseURL) }

type oaiMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type oaiRequest struct {
	Model          string         `json:"model"`
	Messages       []oaiMessage   `json:"messages"`
	MaxTokens      int            `json:"max_tokens,omitempty"`
	ResponseFormat map[string]any `json:"response_format,omitempty"`
}

type oaiResponse struct {
	Choices []struct {
		Message      oaiMessage `json:"message"`
		FinishReason string     `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Generate implements Provider.
func (o *OpenAICompatible) Generate(ctx context.Context, r Request) (Result, error) {
	if o.BaseURL == "" || o.Model == "" {
		return Result{}, unavailable("the openai-compatible writer needs a base URL and a model (`quaver briefing writer cloud openai-compatible …`)")
	}
	body := oaiRequest{Model: o.Model, MaxTokens: r.MaxTokens}
	if r.System != "" {
		body.Messages = append(body.Messages, oaiMessage{"system", r.System})
	}
	body.Messages = append(body.Messages, oaiMessage{"user", r.User})
	if r.Schema != nil {
		// json_object is the mode every compatible server understands; the
		// prompt describes the shape.
		body.ResponseFormat = map[string]any{"type": "json_object"}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return Result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(o.BaseURL, "/")+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.Key != "" {
		req.Header.Set("Authorization", "Bearer "+o.Key)
	}
	start := time.Now()
	resp, err := o.client().Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return Result{}, err
		}
		var op *net.OpError
		if errors.As(err, &op) {
			return Result{}, unavailable("can't reach %s", o.BaseURL)
		}
		return Result{}, fmt.Errorf("openai-compatible: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var out oaiResponse
	_ = json.Unmarshal(data, &out)
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return Result{}, unavailable("%s refused the API key (HTTP %d); set it with `quaver briefing writer cloud openai-compatible --key`", o.BaseURL, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		msg := strings.TrimSpace(string(data))
		if out.Error != nil {
			msg = out.Error.Message
		}
		return Result{}, fmt.Errorf("openai-compatible: HTTP %d: %s", resp.StatusCode, msg)
	case len(out.Choices) == 0:
		return Result{}, errors.New("openai-compatible: the reply had no choices")
	}
	return Result{Text: out.Choices[0].Message.Content, Elapsed: time.Since(start), Tokens: out.Usage.CompletionTokens}, nil
}

// isLoopback reports whether a URL's host is this computer.
func isLoopback(raw string) bool {
	s := raw
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	host := s
	if h, _, err := net.SplitHostPort(s); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
