// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
)

func fakeVoices(t *testing.T) (kokoro *voice.Fake) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	kokoro = &voice.Fake{ID: voice.Kokoro}
	engines := []voice.Engine{kokoro, &voice.Fake{ID: voice.Piper, NotReady: errors.New("voice: no Piper voice is set up")},
		&voice.Fake{ID: voice.Say}, &voice.Fake{ID: voice.Espeak}}
	old := voiceEngines
	voiceEngines = func() []voice.Engine { return engines }
	t.Cleanup(func() { voiceEngines = old })
	return kokoro
}

// DB-T03: voices lists the engines and marks the briefing's voice; voice
// set changes it in briefing.yaml (keeping the rest).
func TestBriefingVoiceSet(t *testing.T) {
	fakeVoices(t)
	out := runBriefing(t, "voices")
	if !strings.Contains(out, "kokoro: ready") || !strings.Contains(out, "piper: no Piper voice is set up") || !strings.Contains(out, "* default") {
		t.Fatalf("%s", out)
	}
	runBriefing(t, "enable")
	out = runBriefing(t, "voice", "set", "piper", "en_GB-alan-medium", "--rate", "1.25")
	if !strings.Contains(out, "Voice: piper, en_GB-alan-medium, rate 1.25") || !strings.Contains(out, "Not ready") {
		t.Fatalf("%s", out)
	}
	cfg, err := briefing.Load()
	if err != nil {
		t.Fatal(err)
	}
	c, _ := voice.ConfigOf(cfg.Voice)
	if !cfg.Enabled || c.Engine != voice.Piper || c.Voice != "en_GB-alan-medium" || c.Rate != 1.25 {
		t.Fatalf("%+v %+v", cfg.Voice, c)
	}
	// another engine without a voice: its default; the rate stays
	runBriefing(t, "voice", "set", "kokoro")
	cfg, _ = briefing.Load()
	if c, _ = voice.ConfigOf(cfg.Voice); c.Engine != voice.Kokoro || c.Voice != "" || c.Rate != 1.25 {
		t.Fatalf("%+v", c)
	}
	if out := runBriefing(t, "voice"); !strings.Contains(out, "Voice: kokoro, default, rate 1.25") || !strings.Contains(out, "Ready.") {
		t.Fatalf("%s", out)
	}
	var b strings.Builder
	if err := briefingCmd(&b, []string{"voice", "set", "festival"}); err == nil {
		t.Fatal("set an unknown engine")
	}
	if err := briefingCmd(&b, []string{"voice", "set", "kokoro", "--rate", "3"}); err == nil {
		t.Fatal("set rate 3")
	}
}

// voice sample plays the sample, or writes it to a file (MP3 or WAV).
func TestBriefingVoiceSample(t *testing.T) {
	k := fakeVoices(t)
	played := ""
	old := voicePlay
	voicePlay = func(_ context.Context, wav string) (bool, error) {
		if _, err := os.Stat(wav); err != nil {
			return false, err
		}
		played = wav
		return true, nil
	}
	t.Cleanup(func() { voicePlay = old })
	runBriefing(t, "voice", "sample")
	if played == "" || len(k.Said) != 1 || k.Said[0] != voice.SampleText {
		t.Fatalf("played %q, said %q", played, k.Said)
	}
	dir := t.TempDir()
	for _, name := range []string{"s.mp3", "s.wav"} {
		out := filepath.Join(dir, name)
		runBriefing(t, "voice", "sample", "--out", out, "--text", "Hello there.")
		b, err := os.ReadFile(out)
		if err != nil || len(b) < 100 {
			t.Fatalf("%s: %v", name, err)
		}
		if magic := map[string]string{"s.mp3": "ID3", "s.wav": "RIFF"}[name]; string(b[:len(magic)]) != magic {
			t.Fatalf("%s starts % x", name, b[:4])
		}
	}
	// no player: written to a file in the current folder
	voicePlay = func(context.Context, string) (bool, error) { return false, nil }
	wd, _ := os.Getwd()
	t.Chdir(dir)
	defer t.Chdir(wd)
	out := runBriefing(t, "voice", "sample", "--engine", "say")
	if !strings.Contains(out, "No audio player") || !exists(t, filepath.Join(dir, "quaver-voice-say-default.mp3")) {
		t.Fatalf("%s", out)
	}
	// a voice that isn't ready: an error, no fallback
	var b strings.Builder
	if err := briefingCmd(&b, []string{"voice", "sample", "--engine", "piper"}); err == nil {
		t.Fatal("sampled a voice that isn't set up")
	}
}

func exists(t *testing.T, p string) bool { _, err := os.Stat(p); return err == nil }

// voice setup downloads the configured engine (kokoro unless piper).
func TestBriefingVoiceSetup(t *testing.T) {
	fakeVoices(t)
	var got []string
	old := voiceSetup
	voiceSetup = func(_ context.Context, w io.Writer, engine, id string, force bool) error {
		got = append(got, engine+"/"+id)
		return nil
	}
	t.Cleanup(func() { voiceSetup = old })
	runBriefing(t, "voice", "setup")
	runBriefing(t, "voice", "set", "piper", "en_US-amy-medium")
	runBriefing(t, "voice", "setup")
	out := runBriefing(t, "voice", "setup", "--engine", "kokoro", "--voice", "bf_emma")
	if strings.Join(got, " ") != "kokoro/ piper/en_US-amy-medium kokoro/bf_emma" || !strings.Contains(out, "quaver briefing voice set kokoro") {
		t.Fatalf("%q %s", got, out)
	}
}

// setup runs every registered step, lowest Order first, carries on after
// one fails, and sums up.
func TestBriefingSetupSteps(t *testing.T) {
	fakeVoices(t)
	var ran []string
	oldSteps, oldSetup := briefingSetupSteps, voiceSetup
	t.Cleanup(func() { briefingSetupSteps, voiceSetup = oldSteps, oldSetup })
	voiceSetup = func(_ context.Context, w io.Writer, engine, id string, force bool) error {
		ran = append(ran, "voice:"+engine)
		return nil
	}
	// The real writer step (DB-T02) would look for Ollama: these test the
	// registry with stand-ins.
	var others []briefingSetupStep
	for _, st := range oldSteps {
		if st.Name != "writer" {
			others = append(others, st)
		}
	}
	briefingSetupSteps = append(slices.Clone(others),
		briefingSetupStep{Name: "late", Order: 99, Run: func(context.Context, io.Writer) error { ran = append(ran, "late"); return nil }},
		briefingSetupStep{Name: "writer", Order: 20, Run: func(context.Context, io.Writer) error {
			ran = append(ran, "writer")
			return errors.New("no Ollama")
		}})
	var b strings.Builder
	err := briefingCmd(&b, []string{"setup"})
	if err == nil || strings.Join(ran, " ") != "voice:kokoro writer late" {
		t.Fatalf("%v %q", err, ran)
	}
	out := b.String()
	if !strings.Contains(out, "voice    ready") || !strings.Contains(out, "writer   failed: no Ollama") {
		t.Fatalf("%s", out)
	}
	// say: nothing to download, only checked
	ran = nil
	runBriefing(t, "voice", "set", "say")
	briefingSetupSteps = others
	runBriefing(t, "setup")
	if len(ran) != 0 {
		t.Fatalf("%q", ran)
	}
}
