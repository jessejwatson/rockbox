// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"quaver/internal/podcast"
)

// Section is one part of the briefing to speak: a chapter of the episode.
type Section struct {
	Title string
	Text  string
}

// Pause is the silence between two sections.
const Pause = 900 * time.Millisecond

// lead is the silence kept before and after each section's speech.
const lead = 0.15 // seconds

// Episode is a spoken briefing.
type Episode struct {
	Audio    string // the MP3 written
	Duration time.Duration
	Chapters []podcast.Chapter // one per section spoken, the first at 0
	// ChapterSections are the chapters' sections: each one's index in the
	// sections Render was given (one with no text has no chapter).
	ChapterSections []int
	Engine          string
	Voice           string
	// Warning says the choice's Fallback spoke it, and why ("" if not).
	Warning string
}

// Render speaks the sections with the choice and writes the episode to
// out (an MP3). Work files go in tmp. A section with no text is left out;
// an error from the engine stops it, unless the choice has a Fallback:
// then the fallback speaks all of it again (one voice throughout, the
// chapters its own), with a Warning. progress, if set, is told before
// each section.
func Render(ctx context.Context, ch Choice, sections []Section, tags Tags, tmp, out string, progress func(done, total int)) (*Episode, error) {
	ep, err := render(ctx, ch, sections, tags, tmp, out, progress)
	if err == nil || ch.Fallback == nil || ctx.Err() != nil {
		return ep, err
	}
	fb := *ch.Fallback
	fb.Fallback = nil
	ep, ferr := render(ctx, fb, sections, tags, tmp, out, progress)
	if ferr != nil {
		return nil, fmt.Errorf("%v; and the %s voice: %w", err, fb.Engine.Name(), ferr)
	}
	ep.Warning = fmt.Sprintf("the %s voice failed (%v): the %s voice spoke it instead", ch.Engine.Name(), err, fb.Engine.Name())
	return ep, nil
}

func render(ctx context.Context, ch Choice, sections []Section, tags Tags, tmp, out string, progress func(done, total int)) (*Episode, error) {
	var parts []PCM
	var titles []string
	var from []int
	for i, s := range sections {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		text := strings.TrimSpace(s.Text)
		if text == "" {
			continue
		}
		if progress != nil {
			progress(i, len(sections))
		}
		wav := filepath.Join(tmp, "section-"+strconv.Itoa(i)+".wav")
		if err := ch.Engine.Speak(ctx, text, ch.Voice, ch.Rate, wav); err != nil {
			return nil, fmt.Errorf("speaking %q: %w", s.Title, err)
		}
		p, err := ReadWAV(wav)
		os.Remove(wav)
		if err != nil {
			return nil, fmt.Errorf("speaking %q: %s wrote %w", s.Title, ch.Engine.Name(), err)
		}
		p = TrimSilence(Resample(p, SampleRate), lead)
		if len(p.Samples) == 0 {
			return nil, fmt.Errorf("speaking %q: %s said nothing", s.Title, ch.Engine.Name())
		}
		parts = append(parts, p)
		titles = append(titles, s.Title)
		from = append(from, i)
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("the briefing has nothing to say")
	}
	if progress != nil {
		progress(len(sections), len(sections))
	}
	all, starts := Join(parts, Pause)
	f, err := os.Create(out)
	if err != nil {
		return nil, err
	}
	if err := WriteMP3(f, all, tags); err != nil {
		f.Close()
		os.Remove(out)
		return nil, err
	}
	if err := f.Close(); err != nil {
		os.Remove(out)
		return nil, err
	}
	ep := &Episode{Audio: out, Duration: samplesDuration(len(all.Samples)), Engine: ch.Engine.Name(), Voice: ch.Voice}
	for i, t := range titles {
		ep.Chapters = append(ep.Chapters, podcast.Chapter{Start: starts[i], Title: t})
	}
	ep.ChapterSections = from
	return ep, nil
}

// Join puts the parts one after another with pause between them, and
// says where each starts.
func Join(parts []PCM, pause time.Duration) (PCM, []time.Duration) {
	gap := int(pause.Seconds() * SampleRate)
	n := 0
	for _, p := range parts {
		n += len(p.Samples)
	}
	if len(parts) > 1 {
		n += gap * (len(parts) - 1)
	}
	out := make([]int16, 0, n)
	starts := make([]time.Duration, len(parts))
	for i, p := range parts {
		if i > 0 {
			out = append(out, make([]int16, gap)...)
		}
		starts[i] = samplesDuration(len(out))
		out = append(out, p.Samples...)
	}
	return PCM{Rate: SampleRate, Samples: out}, starts
}

// ChapterStarts are the sections' start times when sections of these
// lengths are joined with pause between them.
func ChapterStarts(lengths []time.Duration, pause time.Duration) []time.Duration {
	starts := make([]time.Duration, len(lengths))
	var t time.Duration
	for i, l := range lengths {
		if i > 0 {
			t += pause
		}
		starts[i] = t
		t += l
	}
	return starts
}

func samplesDuration(n int) time.Duration {
	return time.Duration(int64(n) * int64(time.Second) / SampleRate)
}
