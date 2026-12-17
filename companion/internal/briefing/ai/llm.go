// SPDX-License-Identifier: GPL-2.0-or-later

// Package ai is the Daily Briefing's AI writer (DB-T02): it turns the
// gathered Facts and the user's About me into a spoken script with a
// language model, checks every number, time and name against the facts,
// and falls back to the template writer when the model is missing, slow,
// or makes something up.
//
// Three providers: a local Ollama server (the default, nothing leaves the
// computer), any OpenAI-compatible endpoint, and Anthropic's Messages API.
package ai

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Request is one generation.
type Request struct {
	System string
	User   string
	// Schema, when set, is the JSON schema the reply must match. Providers
	// that can enforce it do; the others are told to reply with JSON.
	Schema    map[string]any
	MaxTokens int
}

// Result is a generation's text and how long it took.
type Result struct {
	Text    string
	Elapsed time.Duration
	// Tokens generated, when the provider reports it (0 otherwise).
	Tokens int
}

// Provider generates text with one model.
type Provider interface {
	// Name says which provider and model, for logs and the CLI.
	Name() string
	// Cloud is true when a request leaves this computer.
	Cloud() bool
	Generate(ctx context.Context, r Request) (Result, error)
}

// ErrUnavailable means the model can't be used at all right now (the
// server isn't running, the model isn't installed, no key): the writer
// falls back to the template with a one-line warning instead of an error.
var ErrUnavailable = errors.New("AI writer unavailable")

// unavailable wraps ErrUnavailable with the reason a person should read.
func unavailable(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrUnavailable, fmt.Sprintf(format, a...))
}
