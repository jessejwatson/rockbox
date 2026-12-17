// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
	"quaver/internal/keychain"
)

// fakeSay puts a say on the PATH that lists macOS's voices (Lee among
// them) and "speaks" by copying a WAV, writing its arguments to a log.
func fakeSay(t *testing.T) (log string) {
	t.Helper()
	dir := t.TempDir()
	wav := filepath.Join(dir, "said.wav")
	s := make([]int16, 16000)
	for i := range s {
		s[i] = int16((i % 40) * 500)
	}
	if err := voice.WriteWAV(wav, voice.PCM{Rate: 22050, Samples: s}); err != nil {
		t.Fatal(err)
	}
	log = filepath.Join(dir, "say.log")
	script := `#!/bin/sh
if [ "$1" = "-v" ] && [ "$2" = "?" ]; then
cat <<'EOF'
Daniel              en_GB    # Hello! My name is Daniel.
Karen               en_AU    # Hello! My name is Karen.
Lee (Premium)       en_AU    # Hello! My name is Lee.
Samantha            en_US    # Hello! My name is Samantha.
Thomas              fr_FR    # Bonjour, je m’appelle Thomas.
EOF
exit 0
fi
out=""
for a in "$@"; do
  [ "$prev" = "-o" ] && out="$a"
  echo "$a" >> "` + log + `"
  prev="$a"
done
cp "` + wav + `" "$out"
`
	if err := os.WriteFile(filepath.Join(dir, "say"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// fakeAzure is Azure's text-to-speech API, for key: what it was sent.
func fakeAzure(t *testing.T, key string) (*httptest.Server, *[]string) {
	var said []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Ocp-Apim-Subscription-Key") != key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/cognitiveservices/voices/list":
			w.Write([]byte(`[{"ShortName":"en-AU-WilliamNeural","DisplayName":"William","Gender":"Male","Locale":"en-AU","VoiceType":"Neural"}]`))
		case "/cognitiveservices/v1":
			said = append(said, string(b))
			var buf bytes.Buffer
			voice.EncodeWAV(&buf, voice.PCM{Rate: 24000, Samples: bytes2samples(12000)})
			w.Write(buf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &said
}

func bytes2samples(n int) []int16 {
	s := make([]int16, n)
	for i := range s {
		s[i] = int16((i % 30) * 600)
	}
	return s
}

// DB-T13: the real engines' voices, by accent and gender: the British men
// (Kokoro's four, Piper's two) for a server, macOS's Lee and the cloud's
// Australians for en-AU; a sample of any engine's voice by its id.
func TestBriefingVoicesAccent(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	sayLog := fakeSay(t)
	sec := &keychain.Auto{Keyring: &keychain.Memory{}}
	srv, said := fakeAzure(t, "az-key-1")
	real := voice.Engines(t.TempDir()) // kokoro, piper, say, espeak-ng: nothing downloaded
	engines := append(real[:4:4], voice.NewCloud(voice.Azure, sec, srv.URL))
	oldE, oldS, oldIn := voiceEngines, briefingSecrets, briefingIn
	voiceEngines, briefingSecrets = func() []voice.Engine { return engines }, sec
	t.Cleanup(func() { voiceEngines, briefingSecrets, briefingIn = oldE, oldS, oldIn })

	out := runBriefing(t, "voices", "--accent", "en-GB", "--gender", "male")
	for _, id := range []string{"bm_daniel", "bm_fable", "bm_george", "bm_lewis", "en_GB-alan-medium", "en_GB-northern_english_male-medium", "Daniel"} {
		if !regexp.MustCompile(`(?m)^  . ` + regexp.QuoteMeta(id) + `\s+en-GB\s+male\s`).MatchString(out) {
			t.Errorf("%s not listed as a British man", id)
		}
	}
	for _, not := range []string{"bf_emma", "am_adam", "Karen", "Lee", "William", "azure"} {
		if strings.Contains(out, not) {
			t.Errorf("listed %s", not)
		}
	}
	if t.Failed() {
		t.Fatal(out)
	}

	out = runBriefing(t, "voices", "--accent", "en_au")
	if !regexp.MustCompile(`(?m)^  . Lee \(Premium\)\s+en-AU\s+male\s+Lee \(Premium\) \(Australian English, male\)$`).MatchString(out) ||
		!strings.Contains(out, "en-AU-WilliamNeural") || !strings.Contains(out, "azure: the Microsoft Azure voice sends the briefing's text to Microsoft") ||
		strings.Contains(out, "kokoro") || strings.Contains(out, "Daniel") {
		t.Fatal(out)
	}
	if out := runBriefing(t, "voices", "--accent", "en-IE"); !strings.Contains(out, "No en-IE voices here.") {
		t.Fatal(out)
	}

	// a sample of Lee: say's, found by its id, at the rate asked
	dir := t.TempDir()
	runBriefing(t, "voice", "sample", "Lee (Premium)", "--out", filepath.Join(dir, "lee.wav"), "--rate", "1.2")
	args, _ := os.ReadFile(sayLog)
	if !strings.Contains(string(args), "-v\nLee (Premium)\n-o\n") || !strings.Contains(string(args), "-r\n210\n") ||
		!exists(t, filepath.Join(dir, "lee.wav")) {
		t.Fatalf("say %q", args)
	}
	// a cloud voice before it's allowed: why not, and nothing sent
	var b bytes.Buffer
	if err := briefingCmd(&b, []string{"voice", "sample", "en-AU-WilliamNeural", "--out", filepath.Join(dir, "w.wav")}); err == nil ||
		!strings.Contains(err.Error(), "hasn't been agreed") || len(*said) != 0 {
		t.Fatalf("%v %q", err, *said)
	}
}

// voice cloud: agreed to with --yes from a script, the key from the input
// into the keychain (never briefing.yaml); then the voice speaks, and --off
// forgets it.
func TestBriefingVoiceCloud(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	sec := &keychain.Auto{Keyring: &keychain.Memory{}}
	srv, said := fakeAzure(t, "az-key-1")
	kok := &voice.Fake{ID: voice.Kokoro}
	engines := []voice.Engine{kok, &voice.Fake{ID: voice.Espeak}, voice.NewCloud(voice.Azure, sec, srv.URL)}
	oldE, oldS, oldIn := voiceEngines, briefingSecrets, briefingIn
	voiceEngines, briefingSecrets = func() []voice.Engine { return engines }, sec
	t.Cleanup(func() { voiceEngines, briefingSecrets, briefingIn = oldE, oldS, oldIn })
	run := func(in string, args ...string) (string, error) {
		var b bytes.Buffer
		briefingIn = strings.NewReader(in)
		err := briefingCmd(&b, args)
		return b.String(), err
	}

	// not a terminal, no --yes: not agreed
	if out, err := run("az-key-1\n", "voice", "cloud", "azure", "--region", "australiaeast"); err == nil || !strings.Contains(out, "is sent to Microsoft") {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := run("", "voice", "cloud", "azure", "--yes"); err == nil || !strings.Contains(err.Error(), "--region") {
		t.Fatalf("no region: %v", err)
	}
	out, err := run("az-key-1\n", "voice", "cloud", "azure", "--region", "australiaeast", "--yes")
	if err != nil || !strings.Contains(out, "may speak on this computer") || !strings.Contains(out, "quaver briefing voice set azure en-AU-WilliamNeural") {
		t.Fatalf("%s %v", out, err)
	}
	if s, err := sec.Stored(voice.KeyAccount(voice.Azure)); err != nil || s.Value != "az-key-1" {
		t.Fatalf("%+v %v", s, err)
	}
	yaml, _ := os.ReadFile(briefing.Path())
	if strings.Contains(string(yaml), "az-key-1") || !strings.Contains(string(yaml), "cloud_consent: true") || !strings.Contains(string(yaml), "region: australiaeast") {
		t.Fatalf("%s", yaml)
	}

	runBriefing(t, "voice", "set", "azure", "en-AU-WilliamNeural")
	if out := runBriefing(t, "voice"); !strings.Contains(out, "Voice: azure, en-AU-WilliamNeural") || !strings.Contains(out, "Ready.") ||
		!strings.Contains(out, "sent to Microsoft Azure") {
		t.Fatal(out)
	}
	dir := t.TempDir()
	runBriefing(t, "voice", "sample", "--out", filepath.Join(dir, "w.wav"), "--text", "G'day from Newcastle.")
	if len(*said) != 1 || !strings.Contains((*said)[0], `name="en-AU-WilliamNeural"`) || !strings.Contains((*said)[0], "G&#39;day from Newcastle.") {
		t.Fatalf("%q", *said)
	}
	// the briefing itself: Azure's, with the local voice behind it
	cfg, _ := briefing.Load()
	c, _ := voice.ConfigOf(cfg.Voice)
	ch, err := voice.Choose(voiceEngines(), c)
	if err != nil || ch.Engine.Name() != voice.Azure || ch.Fallback == nil || ch.Fallback.Voice != "bm_george" {
		t.Fatalf("%+v %v", ch, err)
	}

	out, err = run("", "voice", "cloud", "azure", "--off")
	if err != nil || !strings.Contains(out, "local voice") {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := sec.Stored(voice.KeyAccount(voice.Azure)); err == nil {
		t.Fatal("the key is kept")
	}
	if out := runBriefing(t, "voice"); !strings.Contains(out, "Not ready") || !strings.Contains(out, "using the kokoro voice instead") {
		t.Fatal(out)
	}
}
