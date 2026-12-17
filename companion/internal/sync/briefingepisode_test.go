// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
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
	ready  func(covers string) (string, bool) // Deps.BriefingReady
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
	d.BriefingReady = b.ready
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
	// quietly in the progress: gathering, writing, then speaking (DB-T15:
	// the stages in order)
	var phases []string
	for _, e := range b.events {
		if e.Phase == PhaseBriefing && (len(phases) == 0 || phases[len(phases)-1] != BriefingLine(e)) {
			phases = append(phases, BriefingLine(e))
		}
	}
	at := func(prefix string) int {
		for i, p := range phases {
			if strings.HasPrefix(p, prefix) {
				return i
			}
		}
		return -1
	}
	if g, w, v := at("Briefing: gathering"), at("Briefing: writing…"), at("Briefing: voice 1 of "); g < 0 || w <= g || v <= w {
		t.Fatalf("%q", phases)
	}

	// the same day again (nothing new on the card now: another script):
	// that day's is replaced in place, with once per day off (DB-T17)
	b.cfg.SetOnce(false)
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
	if err := MakeBriefing(context.Background(), b.card, b.cfg, d, nil, false); err != nil {
		t.Fatal(err)
	}
	st := b.state().Briefing
	if st == nil || st.Covers != "2026-12-18" || !b.exists(st.Path) || b.exists("Podcasts/Daily Briefing/2026-12-17 Daily Briefing.mp3") {
		t.Fatalf("%+v", st)
	}
	writing := false
	for _, e := range events {
		writing = writing || e.File == BriefingWriting
	}
	if len(events) < 2 || !writing {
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
	if err := MakeBriefing(context.Background(), b.card, b.cfg, d, nil, false); !errors.Is(err, device.ErrLocked) {
		t.Fatalf("err %v", err)
	}
}

// prepare speaks a briefing for covers into a new dir with the test's
// engines (briefing.Prepare, as DB-T07's schedule calls it).
func (b *briefingEnv) prepare(covers time.Time, text string) (string, briefing.Prepared) {
	b.t.Helper()
	was := briefingEngines
	briefingEngines = func() []voice.Engine { return []voice.Engine{b.engine, b.fb} }
	defer func() { briefingEngines = was }()
	dir := filepath.Join(b.t.TempDir(), "prepared")
	sc := briefing.Script{Sections: []briefing.ScriptSection{{ID: "intro", Title: "Hello", Text: text},
		{ID: "weather", Title: "Weather", Text: "Sunny all day."}}, Notes: "Sunny."}
	if err := briefing.Prepare(context.Background(), briefing.Facts{Covers: covers}, sc, b.cfg, dir, nil); err != nil {
		b.t.Fatal(err)
	}
	rec, err := briefing.ReadPrepared(dir)
	if err != nil {
		b.t.Fatal(err)
	}
	return dir, rec
}

// DB-T07's two steps: Prepare speaks a briefing off the card; Deliver puts
// it on a card later, as a sync would, under the card's lock.
func TestPrepareThenDeliver(t *testing.T) {
	b := newBriefingEnv(t)
	b.sync() // a card with the 17th's briefing on it
	dir, rec := b.prepare(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC), "Good morning.")
	for _, n := range []string{"briefing.mp3", "briefing.chapters", "briefing.txt", briefing.PreparedFile} {
		if !exists(filepath.Join(dir, n)) {
			t.Fatal(n, "not prepared")
		}
	}
	if rec.Covers != "2026-12-18" || rec.Engine != voice.Kokoro || rec.DurationMS <= 0 || rec.Sum == "" || rec.Made.IsZero() {
		t.Fatalf("%+v", rec)
	}
	said := len(b.engine.Said)

	// a sync holds the card: refused, to be tried again
	unlock, err := device.Lock(b.card)
	if err != nil {
		t.Fatal(err)
	}
	if err := briefing.Deliver(context.Background(), b.card, dir, b.cfg, nil); !errors.Is(err, device.ErrLocked) {
		t.Fatal(err)
	}
	unlock()

	if err := briefing.Deliver(context.Background(), b.card, dir, b.cfg, nil); err != nil {
		t.Fatal(err)
	}
	st := b.state().Briefing
	if st == nil || st.Covers != "2026-12-18" || st.Sum != rec.Sum || st.Engine != rec.Engine || !st.Made.Equal(rec.Made) ||
		!b.exists(st.Path) || !b.exists(st.Notes) || !b.exists(st.Chapters) || !b.exists(st.Cover) {
		t.Fatalf("%+v", st)
	}
	if b.exists("Podcasts/Daily Briefing/2026-12-17 Daily Briefing.mp3") {
		t.Fatal("the one before is still there")
	}
	if !strings.HasPrefix(b.read(st.Chapters), "0\tHello\n") {
		t.Fatal(b.read(st.Chapters))
	}
	if len(b.engine.Said) != said {
		t.Fatal("spoken again to deliver")
	}
	if entries, _ := os.ReadDir(b.card + "/.quaver/tmp"); len(entries) != 0 {
		t.Fatalf("tmp left: %v", entries)
	}
	// the same again: not copied
	fi, _ := os.Stat(b.card + "/" + st.Path)
	time.Sleep(10 * time.Millisecond)
	if err := briefing.Deliver(context.Background(), b.card, dir, b.cfg, nil); err != nil {
		t.Fatal(err)
	}
	if fi2, _ := os.Stat(b.card + "/" + st.Path); !fi2.ModTime().Equal(fi.ModTime()) {
		t.Fatal("copied again")
	}

	// a dir that isn't ready: an error, the card as it was
	if err := briefing.Deliver(context.Background(), b.card, t.TempDir(), b.cfg, nil); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	// prepared again, and the voice fails: the dir isn't ready any more
	b.engine.Err, b.fb.Err = errors.New("no voice"), errors.New("no voice")
	was := briefingEngines
	briefingEngines = func() []voice.Engine { return []voice.Engine{b.engine, b.fb} }
	defer func() { briefingEngines = was }()
	if err := briefing.Prepare(context.Background(), briefing.Facts{Covers: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)},
		briefing.Script{Sections: []briefing.ScriptSection{{ID: "intro", Text: "Hi."}}}, b.cfg, dir, nil); err == nil {
		t.Fatal("prepared without a voice")
	}
	if _, err := briefing.ReadPrepared(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("still ready:", err)
	}
}

// A sync with a briefing prepared for the day it would cover (Deps.
// BriefingReady) delivers that one and doesn't make another; one that
// isn't ready is made at the sync as before.
func TestSyncDeliversPrepared(t *testing.T) {
	b := newBriefingEnv(t)
	dir, rec := b.prepare(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), "Prepared ahead.")
	said := len(b.engine.Said)
	var asked []string
	b.ready = func(covers string) (string, bool) { asked = append(asked, covers); return dir, true }
	b.sync()
	st := b.state().Briefing
	// asked for the day it covers: for the progress's estimate (DB-T15),
	// then at the briefing's step
	if len(asked) == 0 || slices.ContainsFunc(asked, func(c string) bool { return c != "2026-12-17" }) ||
		st == nil || st.Sum != rec.Sum || !b.exists(st.Path) {
		t.Fatalf("asked %v; %+v", asked, st)
	}
	if len(b.engine.Said) != said {
		t.Fatal("made at the sync as well")
	}

	// the next day, the dir it names isn't ready: made at the sync
	b.now = b.now.Add(24 * time.Hour)
	empty := t.TempDir()
	b.ready = func(string) (string, bool) { return empty, true }
	b.sync()
	if st := b.state().Briefing; st == nil || st.Covers != "2026-12-18" || len(b.engine.Said) == said {
		t.Fatalf("not made: %+v", st)
	}
}
