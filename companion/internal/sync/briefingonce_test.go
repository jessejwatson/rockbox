// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/after"
	"quaver/internal/briefing/voice"
	"quaver/internal/usbstatus"
)

// at syncs at a time and says whether a briefing was spoken.
func (b *briefingEnv) at(now string) bool {
	b.t.Helper()
	b.now = utc(b.t, now)
	b.events = nil
	said := len(b.engine.Said)
	b.sync()
	return len(b.engine.Said) > said
}

func utc(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (b *briefingEnv) make(force bool) error {
	d := b.deps()
	d.Now = func() time.Time { return b.now }
	d.BriefingVoices = func() []voice.Engine { return []voice.Engine{b.engine, b.fb} }
	d.BriefingReady = b.ready
	return MakeBriefing(context.Background(), b.card, b.cfg, d, nil, force)
}

func (b *briefingEnv) audio() []string {
	b.t.Helper()
	es, _ := os.ReadDir(b.card + "/Podcasts/Daily Briefing")
	var out []string
	for _, e := range es {
		if strings.HasSuffix(e.Name(), ".mp3") {
			out = append(out, e.Name())
		}
	}
	return out
}

// DB-T17: one briefing for each day it covers; the evening's is the next
// day's. Off: one at every sync.
func TestBriefingOncePerDay(t *testing.T) {
	b := newBriefingEnv(t)
	for _, c := range []struct {
		at   string
		made bool
	}{
		{"2026-12-17 07:00", true},
		{"2026-12-17 08:00", false},
		{"2026-12-17 17:59", false},
		{"2026-12-17 18:00", true}, // the 18th's
		{"2026-12-17 23:00", false},
		{"2026-12-18 07:00", false},
		{"2026-12-18 18:30", true}, // the 19th's
		{"2026-12-20 07:00", true},
	} {
		if made := b.at(c.at); made != c.made {
			t.Fatalf("%s: made %v", c.at, made)
		}
		for _, e := range b.events {
			if !c.made && e.Phase == PhaseBriefing {
				t.Fatalf("%s: said %+v", c.at, e)
			}
		}
	}
	b.cfg.SetOnce(false)
	b.cfg.Profile.Name = "Sam" // the same script isn't spoken twice
	if !b.at("2026-12-20 08:00") {
		t.Fatal("off: not made again")
	}
	b.cfg.SetOnce(true)
	// whoever syncs the card: its own state says so, not this computer's
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	if b.at("2026-12-20 09:00") {
		t.Fatal("another computer made it again")
	}
}

// Not fooled by a file that's cut short, or gone.
func TestBriefingOnceNeedsTheWholeFile(t *testing.T) {
	b := newBriefingEnv(t)
	b.at("2026-12-17 07:00")
	p := b.card + "/" + b.state().Briefing.Path
	if err := os.Truncate(p, b.state().Briefing.Size/2); err != nil {
		t.Fatal(err)
	}
	b.cfg.Profile.Name = "Sam" // another script, so that it's spoken
	if !b.at("2026-12-17 08:00") {
		t.Fatal("half a file was taken for it")
	}
	os.Remove(p)
	if !b.at("2026-12-17 09:00") || !exists(p) {
		t.Fatal("a missing file was taken for it")
	}
}

// Half a file and the very same script: copied whole again.
func TestBriefingHalfFileSameScript(t *testing.T) {
	b := newBriefingEnv(t)
	b.at("2026-12-17 07:00")
	b.at("2026-12-17 18:00")
	st := b.state().Briefing
	os.Truncate(b.card+"/"+st.Path, 10)
	b.at("2026-12-17 18:00")
	if fi, err := os.Stat(b.card + "/" + st.Path); err != nil || fi.Size() != b.state().Briefing.Size {
		t.Fatalf("still cut short: %v %v", fi.Size(), err)
	}
}

// A kept briefing: the log says which day's, the player nothing, and the
// progress has no share for it.
func TestBriefingKeptQuietly(t *testing.T) {
	b := newBriefingEnv(t)
	b.at("2026-12-17 19:00")
	usb := usbCard(t, b.env, time.Millisecond)
	var log bytes.Buffer
	d := b.deps()
	d.Log = slog.New(slog.NewTextHandler(&log, nil))
	d.Now = func() time.Time { return utc(t, "2026-12-18 07:00") }
	d.Briefing = b.cfg
	d.BriefingVoices = func() []voice.Engine { return []voice.Engine{b.engine, b.fb} }
	s, err := Open(context.Background(), b.card, b.srv.Client(), d, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if est := s.estimate(Timings{}); est.Briefing != 0 || len(s.briefStages) != 0 {
		t.Fatalf("%+v, %v", est, s.briefStages)
	}
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	if err != nil || !strings.Contains(log.String(), "Daily Briefing: already made for Fri 18 Dec") {
		t.Fatalf("%v\n%s", err, log.String())
	}
	blocks, _ := usb.all()
	for _, blk := range blocks {
		if strings.Contains(blk.Message, "Briefing") {
			t.Fatalf("%+v", blk)
		}
	}
	if len(blocks) == 0 || blocks[len(blocks)-1].State != usbstatus.Done {
		t.Fatalf("%v", blocks)
	}
}

// Asked for, a new one is made: in place of the day's, by another name, so
// that the player starts it from the beginning; the syncs then keep it.
func TestBriefingForce(t *testing.T) {
	b := newBriefingEnv(t)
	b.now = utc(t, "2026-12-17 07:00")
	for i, want := range []string{"2026-12-17 Daily Briefing.mp3", "2026-12-17 Daily Briefing 2.mp3", "2026-12-17 Daily Briefing 3.mp3"} {
		said := len(b.engine.Said)
		if err := b.make(true); err != nil || len(b.engine.Said) == said {
			t.Fatalf("%d: %v", i, err)
		}
		st := b.state().Briefing
		if got := b.audio(); len(got) != 1 || got[0] != want || !strings.HasSuffix(st.Path, want) || !b.exists(st.Notes) || !b.exists(st.Chapters) {
			t.Fatalf("%d: %v, %+v", i, got, st)
		}
	}
	if err := b.make(false); !errors.Is(err, briefing.ErrMade) || !strings.Contains(err.Error(), "already made for Thu 17 Dec") {
		t.Fatal(err)
	}
	if b.at("2026-12-17 08:00") {
		t.Fatal("made again at the sync")
	}
	b.cfg.SetOnce(false)
	b.cfg.Profile.Name = "Sam"
	if b.at("2026-12-17 09:00"); len(b.audio()) != 1 {
		t.Fatal(b.audio())
	}
	b.at("2026-12-18 07:00")
	if got := b.audio(); len(got) != 1 || got[0] != "2026-12-18 Daily Briefing.mp3" {
		t.Fatal(got)
	}
}

// A briefing prepared ahead of time is put on the card once. It replaces
// one a sync made the evening before, and no other.
func TestBriefingPreparedOnce(t *testing.T) {
	b := newBriefingEnv(t)
	t.Cleanup(func() { prepareNow = time.Now })
	prepared := func(at, text string) (string, briefing.Prepared) {
		prepareNow = func() time.Time { return utc(t, at) }
		return b.prepare(utc(t, "2026-12-18 00:00"), text)
	}
	if !b.at("2026-12-17 20:00") { // the 18th's
		t.Fatal("not made")
	}
	dir, rec := prepared("2026-12-18 05:30", "Good morning.")
	b.ready = func(c string) (string, bool) { return dir, c == rec.Covers }
	if b.at("2026-12-18 07:00") || b.state().Briefing.Sum != rec.Sum {
		t.Fatalf("the morning's wasn't put on: %+v", b.state().Briefing)
	}
	fi, _ := os.Stat(b.card + "/" + b.state().Briefing.Path)
	b.at("2026-12-18 08:00")
	if fi2, _ := os.Stat(b.card + "/" + b.state().Briefing.Path); !fi2.ModTime().Equal(fi.ModTime()) {
		t.Fatal("put on twice")
	}
	// another computer's schedule made one too: the card's stays, at a
	// sync and at that computer's own delivery
	other, _ := prepared("2026-12-18 05:31", "Good morning from the Mac.")
	b.ready = func(c string) (string, bool) { return other, c == rec.Covers }
	b.at("2026-12-18 09:00")
	if err := briefing.Deliver(context.Background(), b.card, other, b.cfg, nil); !errors.Is(err, briefing.ErrMade) || b.state().Briefing.Sum != rec.Sum {
		t.Fatalf("%v, %+v", err, b.state().Briefing)
	}
	// and so does one asked for
	b.now = utc(t, "2026-12-18 10:00")
	if err := b.make(true); err != nil {
		t.Fatal(err)
	}
	sum := b.state().Briefing.Sum
	if b.at("2026-12-18 11:00"); b.state().Briefing.Sum != sum {
		t.Fatal("the prepared one replaced it")
	}
	// a folder that's gone: what's on the card stays, nothing is made
	if !b.at("2026-12-18 20:00") {
		t.Fatal("the 19th's wasn't made")
	}
}

// A prepared one that can't be copied doesn't have another made, when the
// card has the day's.
func TestBriefingPreparedBrokenKeepsTheCards(t *testing.T) {
	b := newBriefingEnv(t)
	t.Cleanup(func() { prepareNow = time.Now })
	b.at("2026-12-17 20:00")
	sum := b.state().Briefing.Sum
	prepareNow = func() time.Time { return utc(t, "2026-12-18 05:30") }
	dir, _ := b.prepare(utc(t, "2026-12-18 00:00"), "Good morning.")
	os.Remove(dir + "/" + preparedAudio)
	b.ready = func(string) (string, bool) { return dir, true }
	if b.at("2026-12-18 07:00") || b.state().Briefing.Sum != sum {
		t.Fatal("made again")
	}
}

// What plays after a kept briefing follows its settings, and isn't left
// with files that are gone.
func TestBriefingKeptPicksAgain(t *testing.T) {
	b := newBriefingEnv(t)
	b.at("2026-12-17 07:00")
	next := b.card + "/" + after.File
	if exists(next) {
		t.Fatal("a pick with none set")
	}
	b.cfg.After = briefing.Settings{"mode": "music", "pick": "rules"}
	if b.at("2026-12-17 08:00") || !exists(next) {
		t.Fatal("the new setting wasn't used")
	}
	if n := b.read(b.state().Briefing.Notes); !strings.Contains(n, "Up next: ") {
		t.Fatal(n)
	}
	fi, _ := os.Stat(next)
	time.Sleep(10 * time.Millisecond)
	b.at("2026-12-17 09:00")
	if fi2, _ := os.Stat(next); !fi2.ModTime().Equal(fi.ModTime()) {
		t.Fatal("picked again for nothing")
	}
	os.WriteFile(next, []byte("/Music/Gone/Gone/01 Gone.mp3\n"), 0o644)
	b.at("2026-12-17 10:00")
	if data, _ := os.ReadFile(next); strings.Contains(string(data), "Gone") {
		t.Fatalf("%s", data)
	}
}
