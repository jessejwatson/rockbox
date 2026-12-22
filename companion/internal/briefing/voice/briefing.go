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
//	  engine: kokoro    # kokoro (default), piper, say, espeak-ng, azure, google
//	  id: af_heart      # the engine's voice ("" its default)
//	  rate: 1.0         # 0.5–2
//	  region: australiaeast  # azure's
//	  cloud_consent: true    # azure, google: this computer agreed (in its profile)

// settings are the voice: section's keys besides id.
type settings struct {
	Engine  string  `yaml:"engine,omitempty"`
	Rate    float64 `yaml:"rate,omitempty"`
	Region  string  `yaml:"region,omitempty"`
	Consent bool    `yaml:"cloud_consent,omitempty"`
}

// ConfigOf is the voice the briefing's config chooses.
func ConfigOf(vc briefing.VoiceConfig) (Config, error) {
	var st settings
	if err := vc.Settings.Decode(&st); err != nil {
		return Config{Voice: vc.ID}, fmt.Errorf("briefing.yaml voice: %w", err)
	}
	return Config{Engine: st.Engine, Voice: vc.ID, Rate: st.Rate, Region: st.Region, Consent: st.Consent}, nil
}

// SetConfig writes c into the briefing's voice: section (other keys
// there are kept).
func SetConfig(vc *briefing.VoiceConfig, c Config) error {
	var st settings
	if err := vc.Settings.Decode(&st); err != nil {
		return err
	}
	st.Engine, st.Rate, st.Region, st.Consent = c.Engine, c.Rate, c.Region, c.Consent
	m := briefing.Settings{}
	if err := m.Encode(st); err != nil {
		return err
	}
	if vc.Settings == nil {
		vc.Settings = briefing.Settings{}
	}
	for _, k := range []string{"engine", "rate", "region", "cloud_consent"} {
		delete(vc.Settings, k)
	}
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

// Speak writes text, spoken (made Speakable first), to a WAV file in Dir
// (voiceID "" for the choice's voice).
func (s *Speaker) Speak(ctx context.Context, text, voiceID string) (string, time.Duration, error) {
	if voiceID == "" {
		voiceID = s.Choice.Voice
	}
	f, err := os.CreateTemp(s.Dir, "speak-*.wav")
	if err != nil {
		return "", 0, err
	}
	f.Close()
	if err := s.Choice.Engine.Speak(ctx, strings.TrimSpace(Speakable(text)), voiceID, s.Choice.Rate, f.Name()); err != nil {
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
// writer gave no title), their text made Speakable for every voice, local
// or cloud (the show notes, sc.Notes, are left as written). A news
// section's lead-in is said with its first story, in the story's chapter
// (BSA-T03); one with no story after it is a chapter of its own.
func Sections(s briefing.Script) []Section {
	out, _ := SectionsWithIDs(s)
	return out
}

// SectionsWithIDs are Sections and, beside them, each one's script id
// (a story's briefing.StoryID).
func SectionsWithIDs(s briefing.Script) ([]Section, []string) {
	var out []Section
	var ids []string
	lead := ""
	for i, sec := range s.Sections {
		t := strings.TrimSpace(sec.Title)
		if t == "" {
			t = sec.ID
		}
		if i+1 < len(s.Sections) {
			if sid, _, ok := briefing.ParseStoryID(s.Sections[i+1].ID); ok && sid == sec.ID && strings.TrimSpace(sec.Text) != "" {
				lead = strings.TrimSpace(sec.Text)
				continue
			}
		}
		text := sec.Text
		if lead != "" {
			text = lead + " " + strings.TrimSpace(text)
			lead = ""
		}
		out = append(out, Section{Title: t, Text: Speakable(text)})
		ids = append(ids, sec.ID)
	}
	return out, ids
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
	e := For(engines, c)
	if e == nil {
		return nil, fmt.Errorf("no voice engine %q (%s)", c.Engine, EngineNames)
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

// Choices are every engine's voices to choose from (the TUI's picker),
// each with its engine, accent and gender: the configured engine's
// first, then the rest in order of preference. An engine that can't list
// its voices here (say, off macOS) is left out. A cloud voice's label
// says so; choosing one asks first (CloudNotice).
func Choices(ctx context.Context, engines []Engine, vc briefing.VoiceConfig) ([]briefing.VoiceChoice, error) {
	c, err := ConfigOf(vc)
	if err != nil {
		return nil, err
	}
	first := For(engines, c)
	if first == nil {
		return nil, fmt.Errorf("no voice engine %q (%s)", c.Engine, EngineNames)
	}
	order := []Engine{first}
	for _, e := range engines {
		if e.Name() != first.Name() {
			order = append(order, For(engines, Config{Engine: e.Name(), Region: c.Region, Consent: c.Consent}))
		}
	}
	var out []briefing.VoiceChoice
	var firstErr error
	for _, e := range order {
		vs, err := e.Voices(ctx)
		if err != nil {
			if e == first {
				firstErr = err
			}
			continue
		}
		for _, v := range vs {
			label := v.Name
			if !v.Installed {
				if IsCloud(e.Name()) {
					label += ", not set up"
				} else {
					label += ", not downloaded"
				}
			}
			ch := briefing.VoiceChoice{ID: v.ID, Label: label, Engine: e.Name(), Accent: v.Accent, Gender: v.Gender}
			if IsCloud(e.Name()) {
				ch.Cloud = CloudNotice(e.Name())
			}
			out = append(out, ch)
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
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
