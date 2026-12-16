// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
	"quaver/internal/device"
)

type briefingEnv struct {
	*env
	now    time.Time
	engine *voice.Fake
	fb     *voice.Fake // the system voice
	cfg    *briefing.Config
	events []Event
}

func newBriefingEnv(t *testing.T) *briefingEnv {
	b := &briefingEnv{env: newEnv(t),
		now:    time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC),
		engine: &voice.Fake{ID: voice.Kokoro, PerWord: 0.05},
		fb:     &voice.Fake{ID: voice.Fallback(voice.Engines(t.TempDir())).Name(), PerWord: 0.05},
		cfg: &briefing.Config{Enabled: true, Timezone: "UTC", Sections: []briefing.SectionConfig{
			{ID: "new-on-card", Kind: briefing.KindNewOnCard, Enabled: true},
		}},
	}
	return b
}

func (b *briefingEnv) sync() *Result {
	b.t.Helper()
	d := b.deps()
	d.Now = func() time.Time { return b.now }
	d.Briefing = b.cfg
	d.BriefingVoices = func() []voice.Engine { return []voice.Engine{b.engine, &voice.Fake{ID: voice.Piper}, b.fb} }
	d.Progress = func(e Event) { b.events = append(b.events, e) }
	s, err := Open(context.Background(), b.card, b.srv.Client(), d, false)
	if err != nil {
		b.t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		b.t.Fatal(err)
	}
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	if err != nil {
		b.t.Fatal(err)
	}
	return r
}

func (b *briefingEnv) read(p string) string {
	b.t.Helper()
	data, err := os.ReadFile(b.card + "/" + p)
	if err != nil {
		b.t.Fatal(err)
	}
	return string(data)
}

func (b *briefingEnv) exists(p string) bool { return exists(b.card + "/" + p) }

// DB-T03: a sync with the briefing on puts it in Podcasts/Daily Briefing:
// the audio, a chapter a section, the notes and a cover, recorded in the
// state. The next day's replaces it; the same one again isn't spoken again.
func TestBriefingEpisode(t *testing.T) {
	b := newBriefingEnv(t)
	b.sync()

	dir := "Podcasts/Daily Briefing"
	mp3 := dir + "/2026-12-17 Daily Briefing.mp3"
	st := b.state().Briefing
	if st == nil || st.Path != mp3 || st.Covers != "2026-12-17" || st.Engine != voice.Kokoro || st.Size == 0 {
		t.Fatalf("%+v", st)
	}
	if fi, err := os.Stat(b.card + "/" + mp3); err != nil || fi.Size() != st.Size {
		t.Fatalf("%v", err)
	}
	if st.Chapters != dir+"/2026-12-17 Daily Briefing.chapters" || st.Notes != dir+"/2026-12-17 Daily Briefing.txt" || st.Cover != dir+"/cover.jpg" {
		t.Fatalf("%+v", st)
	}
	// one chapter for each section said, in order, the first at 0
	if len(b.engine.Said) < 2 {
		t.Fatalf("said %q", b.engine.Said)
	}
	chapters := strings.Split(strings.TrimSuffix(b.read(st.Chapters), "\n"), "\n")
	if len(chapters) != len(b.engine.Said) || !strings.HasPrefix(chapters[0], "0\t") {
		t.Fatalf("%q for %d sections", chapters, len(b.engine.Said))
	}
	// the notes: the title, the date and length, a blank line, the script's notes
	notes := strings.Split(b.read(st.Notes), "\n")
	if notes[0] != "Daily Briefing" || !strings.HasPrefix(notes[1], "2026-12-17 · ") || notes[2] != "" || notes[3] == "" {
		t.Fatalf("%q", notes)
	}
	if !b.exists(st.Cover) {
		t.Fatal("no cover")
	}
	// quietly in the progress: writing, then speaking
	var phases []string
	for _, e := range b.events {
		if e.Phase == PhaseBriefing {
			phases = append(phases, BriefingLine(e))
		}
	}
	if len(phases) < 2 || phases[0] != "Briefing: writing…" || !strings.HasPrefix(phases[1], "Briefing: speaking… ") {
		t.Fatalf("%q", phases)
	}

	// the same day again (nothing new on the card now: another script):
	// that day's is replaced in place
	said := len(b.engine.Said)
	b.now = b.now.Add(time.Hour)
	b.sync()
	if again := b.state().Briefing; len(b.engine.Said) == said || again.Path != st.Path || !again.Made.After(st.Made) || !b.exists(again.Path) {
		t.Fatalf("%+v", again)
	}

	// the next day: it replaces yesterday's
	b.now = b.now.Add(24 * time.Hour)
	b.sync()
	nst := b.state().Briefing
	if nst.Covers != "2026-12-18" || nst.Path != dir+"/2026-12-18 Daily Briefing.mp3" || !b.exists(nst.Path) || !b.exists(nst.Notes) || !b.exists(nst.Chapters) {
		t.Fatalf("%+v", nst)
	}
	for _, p := range []string{st.Path, st.Notes, st.Chapters} {
		if b.exists(p) {
			t.Fatalf("yesterday's %s is still there", p)
		}
	}
	if nst.Cover != st.Cover || !b.exists(nst.Cover) {
		t.Fatal("the cover went")
	}
	entries, _ := os.ReadDir(b.card + "/" + dir)
	if len(entries) != 4 {
		t.Fatalf("%d files in the show folder", len(entries))
	}
}

// The configured voice can't speak: the system voice does, with a
// warning. Nothing can: the sync still succeeds, the card as it was.
func TestBriefingFallbackAndFailure(t *testing.T) {
	b := newBriefingEnv(t)
	b.engine.NotReady = errors.New("voice: the Kokoro voice isn't set up (quaver briefing setup)")
	b.sync()
	st := b.state().Briefing
	if st == nil || st.Engine != b.fb.Name() || len(b.fb.Said) == 0 || len(b.engine.Said) != 0 {
		t.Fatalf("%+v", st)
	}

	// the next day nothing can speak: yesterday's stays, the sync is fine
	b.fb.Err = errors.New("espeak-ng crashed")
	b.now = b.now.Add(24 * time.Hour)
	r := b.sync()
	if r == nil || b.state().Briefing.Path != st.Path || !b.exists(st.Path) {
		t.Fatalf("%+v", b.state().Briefing)
	}
	entries, _ := os.ReadDir(b.card + "/" + path.Dir(st.Path))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "2026-12-18") {
			t.Fatalf("a part of the failed briefing is there: %s", e.Name())
		}
	}
}

// A file Quaver didn't write where the briefing goes is left as it is.
func TestBriefingLeavesOthersFiles(t *testing.T) {
	b := newBriefingEnv(t)
	dir := b.card + "/Podcasts/Daily Briefing"
	os.MkdirAll(dir, 0o755)
	os.WriteFile(dir+"/2026-12-17 Daily Briefing.mp3", []byte("mine"), 0o644)
	os.WriteFile(dir+"/cover.jpg", []byte("my cover"), 0o644)
	b.sync()
	if b.state().Briefing != nil || b.read("Podcasts/Daily Briefing/2026-12-17 Daily Briefing.mp3") != "mine" {
		t.Fatal("replaced a file Quaver didn't write")
	}
	b.now = b.now.Add(24 * time.Hour)
	b.sync()
	st := b.state().Briefing
	if st == nil || st.Cover != "" || b.read("Podcasts/Daily Briefing/cover.jpg") != "my cover" {
		t.Fatalf("%+v", st)
	}
}

// The same script for the same day, with the same voice, isn't spoken
// again; another voice is.
func TestBriefingNotSpokenTwice(t *testing.T) {
	b := newBriefingEnv(t)
	b.sync()
	d := b.deps()
	d.Now = func() time.Time { return b.now }
	d.BriefingVoices = func() []voice.Engine { return []voice.Engine{b.engine, b.fb} }
	s, err := Open(context.Background(), b.card, b.srv.Client(), d, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	f := briefing.Facts{Covers: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)}
	sc := briefing.Script{Sections: []briefing.ScriptSection{{ID: "intro", Title: "Hello", Text: "Good morning."},
		{ID: "weather", Text: "Sunny all day."}}, Notes: "Sunny."}
	if err := s.produceBriefing(context.Background(), f, sc, b.cfg); err != nil {
		t.Fatal(err)
	}
	said := len(b.engine.Said)
	if err := s.produceBriefing(context.Background(), f, sc, b.cfg); err != nil || len(b.engine.Said) != said {
		t.Fatalf("spoken again: %v", err)
	}
	// an untitled section's chapter is its id
	if text := b.read(s.State.Briefing.Chapters); !strings.HasPrefix(text, "0\tHello\n") || !strings.Contains(text, "\tweather\n") {
		t.Fatalf("%q", text)
	}
	b.cfg.Voice.Settings = briefing.Settings{"rate": 1.5}
	if err := s.produceBriefing(context.Background(), f, sc, b.cfg); err != nil || len(b.engine.Said) == said {
		t.Fatalf("not spoken at the new rate: %v", err)
	}
}

// MakeBriefing (the schedule's entry point, DB-T07) puts a briefing on a
// card outside a sync, and saves the card's state.
func TestMakeBriefingOutsideSync(t *testing.T) {
	b := newBriefingEnv(t)
	b.sync() // a card that has been synced
	b.now = b.now.Add(24 * time.Hour)
	d := b.deps()
	d.Now = func() time.Time { return b.now }
	d.BriefingVoices = func() []voice.Engine { return []voice.Engine{b.engine, b.fb} }
	var events []Event
	d.Progress = func(e Event) { events = append(events, e) }
	if err := MakeBriefing(context.Background(), b.card, b.cfg, d, nil); err != nil {
		t.Fatal(err)
	}
	st := b.state().Briefing
	if st == nil || st.Covers != "2026-12-18" || !b.exists(st.Path) || b.exists("Podcasts/Daily Briefing/2026-12-17 Daily Briefing.mp3") {
		t.Fatalf("%+v", st)
	}
	if len(events) < 2 || events[0].File != BriefingWriting {
		t.Fatalf("%+v", events)
	}
	if entries, _ := os.ReadDir(b.card + "/.quaver/tmp"); len(entries) != 0 {
		t.Fatalf("tmp left: %v", entries)
	}
	// a card another sync holds: refused
	unlock, err := device.Lock(b.card)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := MakeBriefing(context.Background(), b.card, b.cfg, d, nil); !errors.Is(err, device.ErrLocked) {
		t.Fatalf("err %v", err)
	}
}
