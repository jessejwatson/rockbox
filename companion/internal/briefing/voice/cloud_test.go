// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"quaver/internal/briefing"
	"quaver/internal/keychain"
)

// memSecrets is a keychain in memory.
type memSecrets map[string]keychain.Secret

func (m memSecrets) Stored(a string) (keychain.Secret, error) {
	s, ok := m[a]
	if !ok {
		return s, keychain.ErrNotFound
	}
	return s, nil
}
func (m memSecrets) Set(a string, s keychain.Secret) error { m[a] = s; return nil }
func (m memSecrets) Delete(a string) error                 { delete(m, a); return nil }

const testKey = "k-secret-123"

// fakeTTS is Azure's and Google's text-to-speech APIs: each word is a
// tenth of a second of tone, at 24 kHz.
type fakeTTS struct {
	mu     sync.Mutex
	texts  []string // what was sent to be spoken
	fail   int      // the next requests to answer 503
	down   bool     // every request: 500
	bodies []string
}

func (f *fakeTTS) wav(text string) []byte {
	var b bytes.Buffer
	EncodeWAV(&b, tone(24000, 0.1*float64(len(strings.Fields(text)))))
	return b.Bytes()
}

func (f *fakeTTS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		http.Error(w, "down", http.StatusInternalServerError)
		return
	}
	if f.fail > 0 {
		f.fail--
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.bodies = append(f.bodies, string(body))
	switch r.URL.Path {
	case "/cognitiveservices/voices/list":
		if r.Header.Get("Ocp-Apim-Subscription-Key") != testKey {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `[{"ShortName":"en-AU-WilliamNeural","DisplayName":"William","Gender":"Male","Locale":"en-AU","VoiceType":"Neural"},
			{"ShortName":"en-AU-NatashaNeural","DisplayName":"Natasha","Gender":"Female","Locale":"en-AU","VoiceType":"Neural"},
			{"ShortName":"en-GB-RyanNeural","DisplayName":"Ryan","Gender":"Male","Locale":"en-GB","VoiceType":"Neural"},
			{"ShortName":"fr-FR-HenriNeural","DisplayName":"Henri","Gender":"Male","Locale":"fr-FR","VoiceType":"Neural"}]`)
	case "/cognitiveservices/v1":
		if r.Header.Get("Ocp-Apim-Subscription-Key") != testKey {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Microsoft-OutputFormat") != "riff-24khz-16bit-mono-pcm" || r.Header.Get("Content-Type") != "application/ssml+xml" {
			http.Error(w, "format", http.StatusBadRequest)
			return
		}
		var doc struct {
			Voice struct {
				Name    string `xml:"name,attr"`
				Prosody struct {
					Rate string `xml:"rate,attr"`
					Text string `xml:",chardata"`
				} `xml:"prosody"`
			} `xml:"voice"`
		}
		if err := xml.Unmarshal(body, &doc); err != nil || doc.Voice.Name == "" {
			http.Error(w, "ssml", http.StatusBadRequest)
			return
		}
		f.texts = append(f.texts, doc.Voice.Prosody.Text)
		w.Header().Set("Content-Type", "audio/x-wav")
		w.Write(f.wav(doc.Voice.Prosody.Text))
	case "/v1/voices":
		if r.Header.Get("X-Goog-Api-Key") != testKey {
			http.Error(w, "", http.StatusForbidden)
			return
		}
		io.WriteString(w, `{"voices":[{"name":"en-AU-Standard-B","languageCodes":["en-AU"],"ssmlGender":"MALE"},
			{"name":"en-AU-Neural2-B","languageCodes":["en-AU"],"ssmlGender":"MALE"}]}`)
	case "/v1/text:synthesize":
		if r.Header.Get("X-Goog-Api-Key") != testKey {
			http.Error(w, "", http.StatusForbidden)
			return
		}
		var req struct {
			Input       struct{ Text string }
			Voice       struct{ LanguageCode, Name string }
			AudioConfig struct {
				AudioEncoding string
				SpeakingRate  float64
			}
		}
		if err := json.Unmarshal(body, &req); err != nil || req.Voice.LanguageCode != "en-AU" || req.AudioConfig.AudioEncoding != "LINEAR16" {
			http.Error(w, "request", http.StatusBadRequest)
			return
		}
		f.texts = append(f.texts, req.Input.Text)
		json.NewEncoder(w).Encode(map[string]string{"audioContent": base64.StdEncoding.EncodeToString(f.wav(req.Input.Text))})
	default:
		http.NotFound(w, r)
	}
}

func cloudForTest(t *testing.T, provider string) (*cloudEngine, *fakeTTS, memSecrets) {
	t.Helper()
	old := retryWait
	retryWait = time.Millisecond
	t.Cleanup(func() { retryWait = old })
	f := &fakeTTS{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	sec := memSecrets{KeyAccount(provider): {Kind: keychain.KindAPIKey, Value: testKey}}
	e := NewCloud(provider, sec, srv.URL).(*cloudEngine)
	return e.with(Config{Consent: true, Region: "australiaeast"}), f, sec
}

func TestCloudSpeaks(t *testing.T) {
	for _, p := range []string{Azure, Google} {
		t.Run(p, func(t *testing.T) {
			e, f, _ := cloudForTest(t, p)
			if err := e.Ready(); err != nil {
				t.Fatal(err)
			}
			wav := filepath.Join(t.TempDir(), "a.wav")
			text := "G'day & welcome <to> the briefing: one two three four five six seven."
			if err := e.Speak(context.Background(), text, "", 1.2, wav); err != nil {
				t.Fatal(err)
			}
			pcm, err := ReadWAV(wav)
			if err != nil || pcm.Rate != 24000 || pcm.Duration() < 1.1 || pcm.Duration() > 1.3 {
				t.Fatalf("%v %d Hz %.2fs", err, pcm.Rate, pcm.Duration())
			}
			if len(f.texts) != 1 || f.texts[0] != text {
				t.Fatalf("sent %q", f.texts)
			}
			if p == Azure && !strings.Contains(f.bodies[0], `rate="+19%"`) && !strings.Contains(f.bodies[0], `rate="+20%"`) ||
				p == Google && !strings.Contains(f.bodies[0], `"speakingRate":1.2`) {
				t.Fatalf("the rate isn't sent: %s", f.bodies[0])
			}
			// the provider's list, Australian men first, no Standard voices
			vs, err := e.Voices(context.Background())
			if err != nil || len(vs) < 1 || vs[0].Accent != "en-AU" || vs[0].Gender != "male" || !vs[0].Installed {
				t.Fatalf("%+v %v", vs, err)
			}
			for _, v := range vs {
				if strings.Contains(v.ID, "Standard") || strings.HasPrefix(v.ID, "fr-") {
					t.Fatalf("listed %s", v.ID)
				}
			}
		})
	}
}

// Text longer than a request takes is sent in pieces of whole sentences,
// and comes back as one.
func TestCloudChunks(t *testing.T) {
	e, f, _ := cloudForTest(t, Google)
	sentence := strings.Repeat("word ", 99) + "end. "
	text := strings.Repeat(sentence, 20) // 10 kB
	wav := filepath.Join(t.TempDir(), "a.wav")
	if err := e.Speak(context.Background(), text, "en-AU-Neural2-B", 1, wav); err != nil {
		t.Fatal(err)
	}
	if len(f.texts) != 3 {
		t.Fatalf("%d requests", len(f.texts))
	}
	words := 0
	for _, s := range f.texts {
		if len(s) > maxChunk || !strings.HasSuffix(s, "end.") {
			t.Fatalf("a piece of %d bytes ending %q", len(s), s[len(s)-10:])
		}
		words += len(strings.Fields(s))
	}
	pcm, _ := ReadWAV(wav)
	if words != 2000 || pcm.Duration() < 199.9 || pcm.Duration() > 200.1 {
		t.Fatalf("%d words, %.1fs", words, pcm.Duration())
	}
	// no sentence ends: between words, then anywhere (a rune whole)
	for _, c := range chunks(strings.Repeat("ab ", 3000), 100) {
		if len(c) > 100 || strings.HasPrefix(c, " ") {
			t.Fatalf("%q", c)
		}
	}
	for _, c := range chunks(strings.Repeat("é", 300), 101) {
		if len(c) > 101 || !utf8.ValidString(c) {
			t.Fatalf("%q", c)
		}
	}
}

func TestCloudNotReady(t *testing.T) {
	e, _, sec := cloudForTest(t, Azure)
	no := e.with(Config{Region: "australiaeast"})
	if err := no.Ready(); err == nil || !strings.Contains(err.Error(), "hasn't been agreed") {
		t.Fatalf("no consent: %v", err)
	}
	wav := filepath.Join(t.TempDir(), "a.wav")
	if err := no.Speak(context.Background(), "hello", "", 1, wav); err == nil {
		t.Fatal("spoke without consent")
	}
	if err := NewCloud(Azure, sec, "").(*cloudEngine).with(Config{Consent: true}).Ready(); err == nil || !strings.Contains(err.Error(), "region") {
		t.Fatalf("no region: %v", err)
	}
	delete(sec, KeyAccount(Azure))
	if err := e.Ready(); err == nil || !strings.Contains(err.Error(), "no Microsoft Azure key") {
		t.Fatalf("no key: %v", err)
	}
	// without a key, the known voices: not set up
	vs, _ := e.Voices(context.Background())
	if len(vs) == 0 || vs[0].ID != "en-AU-WilliamNeural" || vs[0].Installed {
		t.Fatalf("%+v", vs)
	}
	// a key refused: said, and never shown
	sec[KeyAccount(Azure)] = keychain.Secret{Kind: keychain.KindAPIKey, Value: "wrong-key-456"}
	err := e.Speak(context.Background(), "hello", "", 1, wav)
	if err == nil || !strings.Contains(err.Error(), "refused the key") || strings.Contains(err.Error(), "wrong-key") {
		t.Fatalf("%v", err)
	}
}

// A provider that's busy is asked again once.
func TestCloudRetries(t *testing.T) {
	e, f, _ := cloudForTest(t, Azure)
	f.fail = 1
	wav := filepath.Join(t.TempDir(), "a.wav")
	if err := e.Speak(context.Background(), "one two", "", 1, wav); err != nil {
		t.Fatal(err)
	}
	f.fail = 2
	if err := e.Speak(context.Background(), "one two", "", 1, wav); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("%v", err)
	}
}

// A cloud voice that can't speak: the local voice (a British man for the
// Australian one), with a warning; one that fails as it speaks: the local
// voice speaks all of it again, its chapters in line.
func TestCloudFallback(t *testing.T) {
	e, f, _ := cloudForTest(t, Azure)
	kok := &Fake{ID: Kokoro}
	engines := []Engine{kok, &Fake{ID: Espeak}, e}
	cfg := Config{Engine: Azure, Region: "australiaeast", Consent: true}
	ch, err := Choose(engines, cfg)
	if err != nil || ch.Engine.Name() != Azure || ch.Voice != "en-AU-WilliamNeural" || ch.Warning != "" ||
		ch.Fallback == nil || ch.Fallback.Engine != kok || ch.Fallback.Voice != "bm_george" {
		t.Fatalf("%+v %v", ch, err)
	}
	// not agreed to here: the local voice, saying why
	ch2, err := Choose(engines, Config{Engine: Azure, Region: "australiaeast"})
	if err != nil || ch2.Engine != kok || ch2.Voice != "bm_george" || !strings.Contains(ch2.Warning, "agreed") {
		t.Fatalf("%+v %v", ch2, err)
	}

	sections := []Section{{"Weather", "one two three four"}, {"Calendar", "one two"}, {"News", "one two three four five six"}}
	dir := t.TempDir()
	ep, err := Render(context.Background(), ch, sections, Tags{}, dir, filepath.Join(dir, "a.mp3"), nil)
	if err != nil || ep.Engine != Azure || ep.Warning != "" || len(ep.Chapters) != 3 {
		t.Fatalf("%+v %v", ep, err)
	}
	// per section: each chapter starts where its section's speech does
	// (0.1 s a word from the fake, all of it sound; a pause between)
	want := []time.Duration{0, 400*time.Millisecond + Pause, 0}
	want[2] = want[1] + 200*time.Millisecond + Pause
	for i, c := range ep.Chapters {
		if d := c.Start - want[i]; d < -30*time.Millisecond || d > 30*time.Millisecond {
			t.Fatalf("chapter %d at %v, want %v", i, c.Start, want[i])
		}
	}

	f.down = true
	ep, err = Render(context.Background(), ch, sections, Tags{}, dir, filepath.Join(dir, "b.mp3"), nil)
	if err != nil || ep.Engine != Kokoro || ep.Voice != "bm_george" || !strings.Contains(ep.Warning, "azure voice failed") ||
		len(ep.Chapters) != 3 || len(kok.Said) != 3 {
		t.Fatalf("%+v %v", ep, err)
	}
	// and when the local voice fails too: both said
	kok.Err = errors.New("kokoro broke")
	if _, err := Render(context.Background(), ch, sections, Tags{}, dir, filepath.Join(dir, "c.mp3"), nil); err == nil ||
		!strings.Contains(err.Error(), "kokoro broke") || !strings.Contains(err.Error(), "500") {
		t.Fatalf("%v", err)
	}
}

// The picker's list: the cloud's voices, with what choosing one sends.
func TestCloudChoices(t *testing.T) {
	e, _, _ := cloudForTest(t, Google)
	engines := []Engine{&Fake{ID: Kokoro}, e}
	cs, err := Choices(context.Background(), engines, briefing.VoiceConfig{})
	if err != nil || len(cs) < 2 {
		t.Fatalf("%+v %v", cs, err)
	}
	g := cs[len(cs)-1]
	if g.Engine != Google || g.Accent != "en-AU" || g.Gender != "male" || !strings.Contains(g.Cloud, "sent to Google") ||
		!strings.Contains(g.Label, "not set up") {
		t.Fatalf("%+v", g)
	}
	// agreed to: no longer "not set up"
	cs, _ = Choices(context.Background(), engines, briefing.VoiceConfig{Settings: briefing.Settings{"cloud_consent": true}})
	if g := cs[len(cs)-1]; strings.Contains(g.Label, "not set up") {
		t.Fatalf("%+v", g)
	}
}

func TestAccent(t *testing.T) {
	for in, want := range map[string]string{"en_AU": "en-AU", "EN-gb": "en-GB", "en-gb-x-rp": "en-GB", "en": "en", "": ""} {
		if got := Accent(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if AccentName("en_AU") != "Australian English" {
		t.Error(AccentName("en_AU"))
	}
	// the British men (DB-T13): Kokoro's four and Piper's two
	var men []string
	for _, v := range append(append([]voiceDef{}, kokoroVoices...), piperVoices...) {
		if v.Accent == "en-GB" && v.Gender == "male" {
			men = append(men, v.ID)
		}
	}
	if strings.Join(men, " ") != "bm_daniel bm_fable bm_george bm_lewis en_GB-alan-medium en_GB-northern_english_male-medium" {
		t.Fatal(men)
	}
	for _, v := range piperVoices {
		if _, ok := piperDownload(v.ID); !ok {
			t.Errorf("%s can't be downloaded", v.ID)
		}
	}
}
