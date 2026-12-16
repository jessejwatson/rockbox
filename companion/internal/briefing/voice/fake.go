// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"context"
	"errors"
	"math"
	"strings"
)

// Fake is an engine for tests: it "says" each word as PerWord seconds of
// a tone (between Lead seconds of silence at each end) at Rate Hz.
type Fake struct {
	ID       string  // its name ("fake" if "")
	PerWord  float64 // seconds a word (0.25 if 0)
	Lead     float64 // seconds of silence before and after
	Rate     int     // the WAV's sample rate (SampleRate if 0)
	NotReady error   // Ready's answer
	Err      error   // Speak's answer, if set
	// Said are the texts spoken, in order.
	Said []string
}

func (f *Fake) Name() string {
	if f.ID == "" {
		return "fake"
	}
	return f.ID
}

func (f *Fake) Ready() error         { return f.NotReady }
func (f *Fake) DefaultVoice() string { return "default" }

func (f *Fake) Voices(context.Context) ([]Info, error) {
	return []Info{{ID: "default", Name: "Default", Installed: true}}, nil
}

// Speak writes a WAV of the words' length.
func (f *Fake) Speak(ctx context.Context, text, voice string, rate float64, wav string) error {
	if f.NotReady != nil {
		return f.NotReady
	}
	if f.Err != nil {
		return f.Err
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("fake: nothing to say")
	}
	f.Said = append(f.Said, text)
	sr := f.Rate
	if sr == 0 {
		sr = SampleRate
	}
	per := f.PerWord
	if per == 0 {
		per = 0.25
	}
	if rate <= 0 {
		rate = 1
	}
	words := len(strings.Fields(text))
	lead := int(f.Lead * float64(sr))
	n := int(float64(words) * per / rate * float64(sr))
	s := make([]int16, lead+n+lead)
	for i := range n {
		s[lead+i] = int16(8000 * math.Sin(2*math.Pi*440*float64(i)/float64(sr)))
	}
	return WriteWAV(wav, PCM{Rate: sr, Samples: s})
}
