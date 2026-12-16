// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultAnthropicModel is Claude Opus 5.5. A briefing is a few thousand
// tokens in and a few hundred out, so even Opus costs well under a cent a
// day; `--model claude-haiku-5-5` is the cheaper choice.
const DefaultAnthropicModel = "claude-opus-5-5"

// Anthropic talks to Claude through the Messages API.
type Anthropic struct {
	Model   string // DefaultAnthropicModel when empty
	Key     string
	BaseURL string       // tests point this at a fake server
	HTTP    *http.Client // tests
}

func (a *Anthropic) model() string {
	if a.Model == "" {
		return DefaultAnthropicModel
	}
	return a.Model
}

// Name implements Provider.
func (a *Anthropic) Name() string { return "anthropic " + a.model() }

// Cloud implements Provider.
func (a *Anthropic) Cloud() bool { return true }

// Generate implements Provider.
func (a *Anthropic) Generate(ctx context.Context, r Request) (Result, error) {
	if a.Key == "" {
		return Result{}, unavailable("no Anthropic API key (set it with `quaver briefing writer cloud anthropic --key`)")
	}
	opts := []option.RequestOption{option.WithAPIKey(a.Key), option.WithMaxRetries(1)}
	if a.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(a.BaseURL))
	}
	if a.HTTP != nil {
		opts = append(opts, option.WithHTTPClient(a.HTTP))
	}
	client := anthropic.NewClient(opts...)

	maxTokens := r.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 4000
	}
	params := anthropic.BetaMessageNewParams{
		Model:     a.model(),
		MaxTokens: int64(maxTokens),
		Messages: []anthropic.BetaMessageParam{
			anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(r.User)),
		},
		// A briefing is a short, well-specified writing job: low effort
		// keeps it quick and cheap without hurting it.
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow},
		// If a safety classifier declines, let the API re-serve the request
		// on its default fallback model rather than losing the briefing.
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
	}
	if r.System != "" {
		params.System = []anthropic.BetaTextBlockParam{{Text: r.System}}
	}
	if r.Schema != nil {
		params.OutputConfig.Format = anthropic.BetaJSONOutputFormatParam{Schema: r.Schema}
	}

	start := time.Now()
	msg, err := client.Beta.Messages.New(ctx, params)
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden) {
			return Result{}, unavailable("Anthropic refused the API key (HTTP %d)", apiErr.StatusCode)
		}
		return Result{}, fmt.Errorf("anthropic: %w", err)
	}
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return Result{}, errors.New("anthropic: the model declined to write the briefing")
	}
	var text strings.Builder
	for _, block := range msg.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	return Result{Text: text.String(), Elapsed: time.Since(start), Tokens: int(msg.Usage.OutputTokens)}, nil
}
