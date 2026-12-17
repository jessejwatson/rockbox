// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"quaver/internal/briefing"
	"quaver/internal/keychain"
)

// The cloud voices (DB-T13): a provider's neural voice, for a computer
// with no good local voice of the accent wanted (an Australian man, on a
// Linux server: no local model has one). Opt-in, twice over:
//
//   - the briefing's script is sent to the provider to be spoken, so the
//     engine isn't ready until it's been agreed to on this computer
//     (voice: cloud_consent, which never goes on the card: cardsettings);
//   - its key is in the keychain (KeyAccount), never in briefing.yaml.
//
// When it can't speak (no key, no network, the provider refuses), the
// briefing is spoken by the local voice, with a warning (Choose, Render).
//
//	voice:
//	  engine: azure                # or google
//	  id: en-AU-WilliamNeural
//	  region: australiaeast        # Azure's Speech resource's region
//	  cloud_consent: true          # this computer's: the text may be sent

// The cloud engines.
const (
	Azure  = "azure"
	Google = "google"
)

// CloudNotice is what the user agrees to before a cloud voice speaks.
func CloudNotice(provider string) string {
	return "The " + ProviderName(provider) + " voice speaks in " + ProviderName(provider) + "'s cloud: each briefing's script " +
		"(your calendar, the news, what you've told the writer about you) is sent to " + providerOwner(provider) +
		" to be spoken, and is subject to their terms. The key is kept in this computer's keychain. " +
		"If it can't be reached, the local voice speaks instead."
}

// ProviderName is "Microsoft Azure" for azure.
func ProviderName(p string) string {
	switch p {
	case Azure:
		return "Microsoft Azure"
	case Google:
		return "Google Cloud"
	}
	return p
}

func providerOwner(p string) string {
	switch p {
	case Azure:
		return "Microsoft"
	case Google:
		return "Google"
	}
	return p
}

// IsCloud says the engine sends the text away.
func IsCloud(engine string) bool { return engine == Azure || engine == Google }

// KeyAccount is the keychain account of a cloud engine's key.
func KeyAccount(provider string) string { return "briefing:voice:" + provider }

// cloudEngine speaks with a provider's text-to-speech API.
type cloudEngine struct {
	provider string
	secrets  briefing.SecretStore // nil: keychain.Default
	endpoint string               // the API's base URL ("": the provider's): tests' fake server
	client   *http.Client         // nil: one with a minute's timeout
	region   string               // Azure's
	consent  bool
}

// NewCloud is the engine for provider (Azure or Google), its key in
// secrets (nil: the keychain), its API at endpoint ("": the provider's).
func NewCloud(provider string, secrets briefing.SecretStore, endpoint string) Engine {
	return &cloudEngine{provider: provider, secrets: secrets, endpoint: strings.TrimRight(endpoint, "/")}
}

func (c *cloudEngine) Name() string { return c.provider }

// with is the engine set up as c says (its region, the consent).
func (c *cloudEngine) with(cfg Config) *cloudEngine {
	n := *c
	n.region, n.consent = strings.TrimSpace(cfg.Region), cfg.Consent
	return &n
}

func (c *cloudEngine) store() briefing.SecretStore {
	if c.secrets == nil {
		return keychain.Default
	}
	return c.secrets
}

func (c *cloudEngine) key() (string, error) {
	s, err := c.store().Stored(KeyAccount(c.provider))
	if errors.Is(err, keychain.ErrNotFound) || err == nil && strings.TrimSpace(s.Value) == "" {
		return "", fmt.Errorf("voice: no %s key (quaver briefing voice cloud %s)", ProviderName(c.provider), c.provider)
	}
	if err != nil {
		return "", fmt.Errorf("voice: the %s key: %w", ProviderName(c.provider), err)
	}
	return strings.TrimSpace(s.Value), nil
}

func (c *cloudEngine) Ready() error {
	if !c.consent {
		return fmt.Errorf("voice: the %s voice sends the briefing's text to %s, which hasn't been agreed to on this computer (quaver briefing voice cloud %s)",
			ProviderName(c.provider), providerOwner(c.provider), c.provider)
	}
	if c.provider == Azure && c.region == "" && c.endpoint == "" {
		return errors.New("voice: the Azure voice needs its Speech resource's region (quaver briefing voice cloud azure --region REGION)")
	}
	_, err := c.key()
	return err
}

func (c *cloudEngine) DefaultVoice() string {
	if c.provider == Google {
		return "en-AU-Neural2-B"
	}
	return "en-AU-WilliamNeural"
}

// cloudVoices are listed when the provider's own list can't be read (no
// key yet): their Australian voices, men first.
var cloudVoices = map[string][]voiceDef{
	Azure: {
		{"en-AU-WilliamNeural", "William (Australian English, male)", "en-AU", "male"},
		{"en-AU-DarrenNeural", "Darren (Australian English, male)", "en-AU", "male"},
		{"en-AU-DuncanNeural", "Duncan (Australian English, male)", "en-AU", "male"},
		{"en-AU-KenNeural", "Ken (Australian English, male)", "en-AU", "male"},
		{"en-AU-NeilNeural", "Neil (Australian English, male)", "en-AU", "male"},
		{"en-AU-TimNeural", "Tim (Australian English, male)", "en-AU", "male"},
		{"en-AU-NatashaNeural", "Natasha (Australian English, female)", "en-AU", "female"},
	},
	Google: {
		{"en-AU-Neural2-B", "Neural2 B (Australian English, male)", "en-AU", "male"},
		{"en-AU-Neural2-D", "Neural2 D (Australian English, male)", "en-AU", "male"},
		{"en-AU-Wavenet-B", "WaveNet B (Australian English, male)", "en-AU", "male"},
		{"en-AU-Wavenet-D", "WaveNet D (Australian English, male)", "en-AU", "male"},
		{"en-AU-Neural2-A", "Neural2 A (Australian English, female)", "en-AU", "female"},
		{"en-AU-Neural2-C", "Neural2 C (Australian English, female)", "en-AU", "female"},
	},
}

// Voices are the provider's English neural voices (its list, read with
// the key: no script is sent), or the known Australian ones without one.
// Installed means it can speak here (agreed to, and a key).
func (c *cloudEngine) Voices(ctx context.Context) ([]Info, error) {
	ok := c.Ready() == nil
	if key, err := c.key(); err == nil && (c.region != "" || c.endpoint != "" || c.provider == Google) {
		if vs, err := c.list(ctx, key); err == nil && len(vs) > 0 {
			for i := range vs {
				vs[i].Installed = ok
			}
			return vs, nil
		}
	}
	var out []Info
	for _, v := range cloudVoices[c.provider] {
		out = append(out, v.info(ok))
	}
	return out, nil
}

func (c *cloudEngine) httpClient() *http.Client {
	if c.client != nil {
		return c.client
	}
	return &http.Client{Timeout: time.Minute}
}

func (c *cloudEngine) base() string {
	if c.endpoint != "" {
		return c.endpoint
	}
	if c.provider == Google {
		return "https://texttospeech.googleapis.com"
	}
	return "https://" + url.PathEscape(c.region) + ".tts.speech.microsoft.com"
}

// do sends req with the key, and reads the answer (an error for any
// status but 200, which never has the key in it).
func (c *cloudEngine) do(req *http.Request, key string) ([]byte, error) {
	if c.provider == Google {
		req.Header.Set("X-Goog-Api-Key", key)
	} else {
		req.Header.Set("Ocp-Apim-Subscription-Key", key)
	}
	req.Header.Set("User-Agent", "quaver")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // not the address
		}
		return nil, fmt.Errorf("%s: %w", ProviderName(c.provider), err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ProviderName(c.provider), err)
	}
	switch {
	case resp.StatusCode == http.StatusOK:
		return b, nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("%s refused the key (HTTP %d): quaver briefing voice cloud %s --key",
			ProviderName(c.provider), resp.StatusCode, c.provider)
	}
	msg := strings.Join(strings.Fields(string(b)), " ")
	if len(msg) > 200 {
		msg = msg[:200] + "…"
	}
	return nil, &httpError{status: resp.StatusCode, msg: fmt.Sprintf("%s: HTTP %d %s", ProviderName(c.provider), resp.StatusCode, msg)}
}

type httpError struct {
	status int
	msg    string
}

func (e *httpError) Error() string { return e.msg }

// transient: worth one more try.
func transient(err error) bool {
	var h *httpError
	if errors.As(err, &h) {
		return h.status == http.StatusTooManyRequests || h.status >= 500
	}
	return err != nil && !strings.Contains(err.Error(), "refused the key")
}

func (c *cloudEngine) list(ctx context.Context, key string) ([]Info, error) {
	u := c.base() + "/cognitiveservices/voices/list"
	if c.provider == Google {
		u = c.base() + "/v1/voices?languageCode=en"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	b, err := c.do(req, key)
	if err != nil {
		return nil, err
	}
	var out []Info
	if c.provider == Google {
		var r struct {
			Voices []struct {
				Name          string   `json:"name"`
				LanguageCodes []string `json:"languageCodes"`
				SsmlGender    string   `json:"ssmlGender"`
			} `json:"voices"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		for _, v := range r.Voices {
			if len(v.LanguageCodes) == 0 || !strings.HasPrefix(v.LanguageCodes[0], "en-") || isStandard(v.Name) {
				continue
			}
			out = append(out, cloudInfo(v.Name, strings.TrimPrefix(v.Name, v.LanguageCodes[0]+"-"), v.LanguageCodes[0], v.SsmlGender))
		}
	} else {
		var r []struct {
			ShortName, DisplayName, Gender, Locale, VoiceType string
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		for _, v := range r {
			if !strings.HasPrefix(v.Locale, "en-") || v.VoiceType != "" && v.VoiceType != "Neural" {
				continue
			}
			out = append(out, cloudInfo(v.ShortName, v.DisplayName, v.Locale, v.Gender))
		}
	}
	// Australian men first, as the engine is chosen for them
	sortInfos(out)
	return out, nil
}

// isStandard: Google's Standard voices aren't neural (the ones worth the
// trip are).
func isStandard(name string) bool { return strings.Contains(name, "-Standard-") }

func cloudInfo(id, name, locale, gender string) Info {
	acc := Accent(locale)
	g := strings.ToLower(gender)
	if g != "male" && g != "female" {
		g = ""
	}
	label := name + " (" + AccentName(acc)
	if g != "" {
		label += ", " + g
	}
	return Info{ID: id, Name: label + ")", Accent: acc, Gender: g}
}

func sortInfos(vs []Info) {
	rank := func(v Info) int {
		r := 4
		if v.Accent == "en-AU" {
			r = 0
		} else if v.Accent == "en-GB" {
			r = 2
		}
		if v.Gender != "male" {
			r++
		}
		return r
	}
	for i := 1; i < len(vs); i++ { // stable insertion sort: the provider's order within a rank
		for j := i; j > 0 && rank(vs[j]) < rank(vs[j-1]); j-- {
			vs[j], vs[j-1] = vs[j-1], vs[j]
		}
	}
}

// retryWait is the wait before asking a busy provider again.
var retryWait = 2 * time.Second

// maxChunk is the most text sent at once (Google takes 5000 bytes).
const maxChunk = 4000

// Speak sends the text, in pieces of whole sentences, and writes what
// comes back as one WAV.
func (c *cloudEngine) Speak(ctx context.Context, text, voice string, rate float64, wav string) error {
	if err := c.Ready(); err != nil {
		return err
	}
	key, err := c.key()
	if err != nil {
		return err
	}
	if voice == "" {
		voice = c.DefaultVoice()
	}
	if rate <= 0 {
		rate = 1
	}
	var all PCM
	for _, piece := range chunks(oneParagraph(text), maxChunk) {
		var p PCM
		for try := 0; ; try++ {
			p, err = c.speak(ctx, piece, voice, rate, key)
			if err == nil || try == 1 || !transient(err) || ctx.Err() != nil {
				break
			}
			select {
			case <-time.After(retryWait):
			case <-ctx.Done():
			}
		}
		if err != nil {
			return err
		}
		if all.Rate == 0 {
			all.Rate = p.Rate
		} else if p.Rate != all.Rate {
			p = Resample(p, all.Rate)
		}
		all.Samples = append(all.Samples, p.Samples...)
	}
	if len(all.Samples) == 0 {
		return fmt.Errorf("%s said nothing", ProviderName(c.provider))
	}
	return WriteWAV(wav, all)
}

func (c *cloudEngine) speak(ctx context.Context, text, voice string, rate float64, key string) (PCM, error) {
	var req *http.Request
	var err error
	if c.provider == Google {
		lang := voice
		if parts := strings.SplitN(voice, "-", 3); len(parts) >= 2 {
			lang = parts[0] + "-" + parts[1]
		}
		body, _ := json.Marshal(map[string]any{
			"input":       map[string]string{"text": text},
			"voice":       map[string]string{"languageCode": lang, "name": voice},
			"audioConfig": map[string]any{"audioEncoding": "LINEAR16", "sampleRateHertz": SampleRate, "speakingRate": rate},
		})
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/v1/text:synthesize", bytes.NewReader(body))
		if err != nil {
			return PCM{}, err
		}
		req.Header.Set("Content-Type", "application/json")
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/cognitiveservices/v1", strings.NewReader(ssml(text, voice, rate)))
		if err != nil {
			return PCM{}, err
		}
		req.Header.Set("Content-Type", "application/ssml+xml")
		req.Header.Set("X-Microsoft-OutputFormat", "riff-24khz-16bit-mono-pcm")
	}
	b, err := c.do(req, key)
	if err != nil {
		return PCM{}, err
	}
	if c.provider == Google {
		var r struct {
			AudioContent string `json:"audioContent"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return PCM{}, fmt.Errorf("Google Cloud: %w", err)
		}
		if b, err = base64.StdEncoding.DecodeString(r.AudioContent); err != nil {
			return PCM{}, fmt.Errorf("Google Cloud: %w", err)
		}
	}
	p, err := DecodeWAV(bytes.NewReader(b))
	if err != nil {
		return PCM{}, fmt.Errorf("%s sent %w", ProviderName(c.provider), err)
	}
	return p, nil
}

// ssml is Azure's request: the text in the voice, at the rate.
func ssml(text, voice string, rate float64) string {
	lang := "en-AU"
	if parts := strings.SplitN(voice, "-", 3); len(parts) >= 2 {
		lang = parts[0] + "-" + parts[1]
	}
	var b strings.Builder
	b.WriteString(`<speak version="1.0" xmlns="http://www.w3.org/2001/10/synthesis" xml:lang="`)
	xml.EscapeText(&b, []byte(lang))
	b.WriteString(`"><voice name="`)
	xml.EscapeText(&b, []byte(voice))
	b.WriteString(`"><prosody rate="`)
	pct := int((rate - 1) * 100)
	if pct >= 0 {
		b.WriteString("+")
	}
	b.WriteString(strconv.Itoa(pct) + `%">`)
	xml.EscapeText(&b, []byte(text))
	b.WriteString(`</prosody></voice></speak>`)
	return b.String()
}

// chunks splits text into pieces of at most max bytes, between sentences
// where it can (between words, else anywhere, where it can't).
func chunks(text string, max int) []string {
	var out []string
	for len(text) > max {
		cut := -1
		for _, sep := range []string{". ", "! ", "? ", "; ", ", ", " "} {
			if i := strings.LastIndex(text[:max], sep); i > 0 {
				cut = i + len(sep)
				break
			}
		}
		if cut <= 0 {
			cut = max
			for cut > 0 && !utf8.RuneStart(text[cut]) {
				cut--
			}
		}
		out = append(out, strings.TrimSpace(text[:cut]))
		text = strings.TrimSpace(text[cut:])
	}
	if text != "" {
		out = append(out, text)
	}
	return out
}
