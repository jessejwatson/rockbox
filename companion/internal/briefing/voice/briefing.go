// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"quaver/internal/briefing"
)

// briefing.yaml's voice: section:
//
//	voice:
//	  engine: kokoro    # kokoro (default), piper, say, espeak-ng
//	  id: af_heart      # the engine's voice ("" its default)
//	  rate: 1.0         # 0.5–2

// settings are the voice: section's keys besides id.
type settings struct {
	Engine string  `yaml:"engine,omitempty"`
	Rate   float64 `yaml:"rate,omitempty"`
}

// ConfigOf is the voice the briefing's config chooses.
func ConfigOf(vc briefing.VoiceConfig) (Config, error) {
	var st settings
	if err := vc.Settings.Decode(&st); err != nil {
		return Config{Voice: vc.ID}, fmt.Errorf("briefing.yaml voice: %w", err)
	}
	return Config{Engine: st.Engine, Voice: vc.ID, Rate: st.Rate}, nil
}

// SetConfig writes c into the briefing's voice: section (other keys
// there are kept).
func SetConfig(vc *briefing.VoiceConfig, c Config) error {
	var st settings
	if err := vc.Settings.Decode(&st); err != nil {
		return err
	}
	st.Engine, st.Rate = c.Engine, c.Rate
	m := briefing.Settings{}
	if err := m.Encode(st); err != nil {
		return err
	}
	if vc.Settings == nil {
		vc.Settings = briefing.Settings{}
	}
	delete(vc.Settings, "engine")
	delete(vc.Settings, "rate")
	for k, v := range m {
		vc.Settings[k] = v
	}
	vc.ID = c.Voice
	return nil
}

// Speaker is a briefing.Voice: the chosen engine, speaking into WAV files
// in Dir.
type Speaker struct {
	Choice Choice
	Dir    string
}

var _ briefing.Voice = (*Speaker)(nil)

// Speak writes text, spoken, to a WAV file in Dir (voiceID "" for the
// choice's voice).
func (s *Speaker) Speak(ctx context.Context, text, voiceID string) (string, time.Duration, error) {
	if voiceID == "" {
		voiceID = s.Choice.Voice
	}
	f, err := os.CreateTemp(s.Dir, "speak-*.wav")
	if err != nil {
		return "", 0, err
	}
	f.Close()
	if err := s.Choice.Engine.Speak(ctx, strings.TrimSpace(text), voiceID, s.Choice.Rate, f.Name()); err != nil {
		os.Remove(f.Name())
		return "", 0, err
	}
	p, err := ReadWAV(f.Name())
	if err != nil {
		os.Remove(f.Name())
		return "", 0, err
	}
	return f.Name(), time.Duration(p.Duration() * float64(time.Second)), nil
}

// Sections are the script's parts to speak, each titled (its id if the
// writer gave no title).
func Sections(s briefing.Script) []Section {
	var out []Section
	for _, sec := range s.Sections {
		t := strings.TrimSpace(sec.Title)
		if t == "" {
			t = sec.ID
		}
		out = append(out, Section{Title: t, Text: sec.Text})
	}
	return out
}

// SampleText is what a sample says: the TUI's "Play a sample" and quaver
// briefing voice sample.
const SampleText = briefing.SampleText

// The TUI's voice hooks (DB-T04).
func init() {
	briefing.NewVoice = func(vc briefing.VoiceConfig) (briefing.Voice, error) {
		return NewSpeaker(Engines(TTSDir()), vc)
	}
	briefing.Voices = func(ctx context.Context, vc briefing.VoiceConfig) ([]briefing.VoiceChoice, error) {
		return Choices(ctx, Engines(TTSDir()), vc)
	}
}

// NewSpeaker is the configured voice, speaking into files in the temp
// folder. Not a fallback: an error if it can't speak (a sample is of the
// voice chosen).
func NewSpeaker(engines []Engine, vc briefing.VoiceConfig) (*Speaker, error) {
	c, err := ConfigOf(vc)
	if err != nil {
		return nil, err
	}
	e := Find(engines, c.EngineName())
	if e == nil {
		return nil, fmt.Errorf("no voice engine %q (kokoro, piper, say or espeak-ng)", c.Engine)
	}
	if err := e.Ready(); err != nil {
		return nil, err
	}
	if c.Voice != "" {
		if err := voiceReady(e, c.Voice); err != nil {
			return nil, err
		}
	} else {
		c.Voice = e.DefaultVoice()
	}
	return &Speaker{Choice: Choice{Engine: e, Voice: c.Voice, Rate: c.Speed()}, Dir: os.TempDir()}, nil
}

// Choices are the configured engine's voices to choose from, labelled
// ("Heart (US English, female)", ", not downloaded" when it isn't).
func Choices(ctx context.Context, engines []Engine, vc briefing.VoiceConfig) ([]briefing.VoiceChoice, error) {
	c, err := ConfigOf(vc)
	if err != nil {
		return nil, err
	}
	e := Find(engines, c.EngineName())
	if e == nil {
		return nil, fmt.Errorf("no voice engine %q (kokoro, piper, say or espeak-ng)", c.Engine)
	}
	vs, err := e.Voices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]briefing.VoiceChoice, 0, len(vs))
	for _, v := range vs {
		label := v.Name
		if !v.Installed {
			label += ", not downloaded"
		}
		out = append(out, briefing.VoiceChoice{ID: v.ID, Label: label})
	}
	return out, nil
}

// WorkDir is a new folder for an episode's work files.
func WorkDir() (string, error) { return os.MkdirTemp("", "quaver-briefing-") }

// SampleFile is where a sample of voice is written by default.
func SampleFile(engine, voice string) string {
	name := engine
	if voice != "" {
		name += "-" + voice
	}
	return filepath.Join(".", "quaver-voice-"+strings.Map(func(r rune) rune {
		if r == '/' || r == ' ' || r == os.PathSeparator {
			return '_'
		}
		return r
	}, name)+".mp3")
}
