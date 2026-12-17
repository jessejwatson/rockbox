// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"fmt"
	"strings"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/keychain"
)

// The providers (Settings.Provider).
const (
	ProviderLocal     = "local" // Ollama, the default
	ProviderOpenAI    = "openai-compatible"
	ProviderAnthropic = "anthropic"
)

// DefaultAnthropicURL is the Messages API's base URL (for the key's
// keychain account).
const DefaultAnthropicURL = "https://api.anthropic.com"

// Settings are the AI writer's part of briefing.yaml's writer: map:
//
//	writer:
//	  kind: ai
//	  provider: local          # local | openai-compatible | anthropic
//	  model: phi4-mini
//	  url: http://localhost:11434
//
// API keys are never in the file: they're in the keychain (or the 0600
// credentials file), under the account briefing@<url>.
type Settings struct {
	Provider string `yaml:"provider,omitempty"`
	// URL is Ollama's address (local), or the API's base URL
	// (openai-compatible, e.g. https://api.openai.com/v1).
	URL   string `yaml:"url,omitempty"`
	Model string `yaml:"model,omitempty"`
	// Timeout bounds a whole briefing, article summaries included ("5m"
	// local, "90s" cloud by default).
	Timeout string `yaml:"timeout,omitempty"`
	// MaxWords is the script's hard cap (450 by default); a script over it
	// is sent back once to be shortened, then cut at a sentence.
	MaxWords int `yaml:"max_words,omitempty"`
	// MaxArticles caps the article summaries per briefing (one model call
	// each): 3 local, 8 cloud by default. The rest are read as their
	// first sentences.
	MaxArticles int `yaml:"max_articles,omitempty"`
	// CloudConsent records that the user saw that a cloud provider is sent
	// the facts and About me (`quaver briefing writer cloud …`). Without
	// it a cloud provider isn't used.
	CloudConsent bool `yaml:"cloud_consent,omitempty"`
}

// Load reads the AI writer's settings from the writer config.
func Load(wc briefing.WriterConfig) (Settings, error) {
	var s Settings
	if wc.Settings != nil {
		if err := wc.Settings.Decode(&s); err != nil {
			return s, fmt.Errorf("briefing.yaml writer: %w", err)
		}
	}
	if s.Provider == "" {
		s.Provider = ProviderLocal
	}
	switch s.Provider {
	case ProviderLocal, ProviderOpenAI, ProviderAnthropic:
	default:
		return s, fmt.Errorf("briefing.yaml writer: unknown provider %q (local, openai-compatible or anthropic)", s.Provider)
	}
	if s.Timeout != "" {
		if _, err := time.ParseDuration(s.Timeout); err != nil {
			return s, fmt.Errorf("briefing.yaml writer: timeout %q: %w", s.Timeout, err)
		}
	}
	return s, nil
}

// Cloud reports whether the configured provider sends data off this
// computer.
func (s Settings) Cloud() bool {
	switch s.Provider {
	case ProviderAnthropic:
		return true
	case ProviderOpenAI:
		return !isLoopback(s.URL)
	}
	return false
}

// timeout is the whole briefing's time limit.
func (s Settings) timeout() time.Duration {
	if d, err := time.ParseDuration(s.Timeout); err == nil && d > 0 {
		return d
	}
	if s.Provider == ProviderLocal {
		return 5 * time.Minute // a cold model load on a small server is 1–4 minutes (DESIGN.md)
	}
	return 90 * time.Second
}

func (s Settings) maxWords() int {
	if s.MaxWords > 0 {
		return s.MaxWords
	}
	return 450
}

func (s Settings) maxArticles() int {
	if s.MaxArticles > 0 {
		return s.MaxArticles
	}
	if s.Provider == ProviderLocal {
		return 3
	}
	return 8
}

// KeyAccount is the keychain account holding the provider's API key.
func (s Settings) KeyAccount() string {
	u := s.URL
	if s.Provider == ProviderAnthropic && u == "" {
		u = DefaultAnthropicURL
	}
	return keychain.Account("briefing", strings.TrimRight(u, "/"))
}

// NewProvider makes the configured provider, reading its key from keys.
func (s Settings) NewProvider(keys keychain.Store) (Provider, error) {
	key := func() string {
		if keys == nil {
			return ""
		}
		sec, err := keys.Get(s.KeyAccount())
		if err != nil {
			return ""
		}
		return sec.Value
	}
	if s.Cloud() && !s.CloudConsent {
		return nil, unavailable("%s is a cloud provider, and sending it your briefing hasn't been agreed to (run `quaver briefing writer cloud %s`)", s.Provider, s.Provider)
	}
	switch s.Provider {
	case ProviderOpenAI:
		return &OpenAICompatible{BaseURL: s.URL, Model: s.Model, Key: key()}, nil
	case ProviderAnthropic:
		return &Anthropic{Model: s.Model, Key: key(), BaseURL: s.URL}, nil
	}
	return &Ollama{URL: s.URL, Model: s.Model}, nil
}

// Where is where a cloud provider sends the briefing, as PrivacyNotice
// and the consent questions name it.
func (s Settings) Where() string {
	if s.Provider == ProviderAnthropic && s.URL == "" {
		return "Anthropic (api.anthropic.com)"
	}
	return s.URL
}

// PrivacyNotice is what the CLI and the TUI say before a cloud provider is
// used.
func PrivacyNotice(provider, where string) string {
	return fmt.Sprintf("With the %s writer, each briefing's facts (your weather, calendar events, news and the rest) and your About me are sent to %s to be written up. They're sent when a briefing is made, and nothing else is. The local writer keeps them on this computer.", provider, where)
}
