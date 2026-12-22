// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/briefing"
	"quaver/internal/briefing/after"
	"quaver/internal/briefing/ai"
	"quaver/internal/briefing/learn"
)

// DB-T05: after the script, the pick is made from what's on the card and
// written to /.quaver/briefing-next.m3u8, with "Up next" in the notes; the
// briefing or the pick off removes the file.
func TestSyncWritesWhatPlaysAfter(t *testing.T) {
	e := newEnv(t)
	var notes []string
	briefing.Produce = func(ctx context.Context, mount string, f briefing.Facts, s briefing.Script, cfg *briefing.Config, log *slog.Logger) error {
		notes = append(notes, s.Notes)
		return nil
	}
	defer func() { briefing.Produce = nil }()
	oldProv := afterProvider
	defer func() { afterProvider = oldProv }()
	afterProvider = func(*briefing.Config) ai.Provider { return nil }

	d := e.deps()
	d.Briefing = &briefing.Config{Enabled: true,
		Sections: []briefing.SectionConfig{{ID: "new-on-card", Kind: briefing.KindNewOnCard, Enabled: true}},
		After:    briefing.Settings{"mode": "music", "length": "2 songs"}}
	sync := func() {
		t.Helper()
		s, err := Open(context.Background(), e.card, e.srv.Client(), d, false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.Prepare(context.Background()); err != nil {
			t.Fatal(err)
		}
		r, err := s.Execute(context.Background())
		s.Finish(false, r, err)
		if err != nil {
			t.Fatal(err)
		}
	}
	next := filepath.Join(e.card, ".quaver", "briefing-next.m3u8")
	sync()
	b, err := os.ReadFile(next)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 3 || lines[0] != "#QUAVER-KIND:music" {
		t.Fatalf("briefing-next.m3u8:\n%s", b)
	}
	for _, l := range lines[1:] {
		if !strings.HasPrefix(l, "/") {
			t.Errorf("not absolute: %q", l)
		}
		if _, err := os.Stat(filepath.Join(e.card, filepath.FromSlash(l[1:]))); err != nil {
			t.Errorf("not on the card: %s", l)
		}
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "Up next: 2 songs") {
		t.Fatalf("notes %q", notes)
	}

	// The pick off: the file goes.
	d.Briefing.After = briefing.Settings{"mode": "none"}
	sync()
	if _, err := os.Stat(next); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("after none: %v", err)
	}
	// The briefing off: no file either.
	d.Briefing.After = briefing.Settings{"mode": "music"}
	sync()
	if _, err := os.Stat(next); err != nil {
		t.Fatal(err)
	}
	d.Briefing.Enabled = false
	sync()
	if _, err := os.Stat(next); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("briefing off: %v", err)
	}
}

// The candidates are only what's on the card.
func TestAfterCandidatesAreOnTheCard(t *testing.T) {
	e := newEnv(t)
	d := e.deps()
	s, err := Open(context.Background(), e.card, e.srv.Client(), d, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	if err != nil {
		t.Fatal(err)
	}
	// A playlist with an entry that isn't on the card.
	os.MkdirAll(filepath.Join(e.card, "Playlists"), 0o755)
	c := s.afterCandidates()
	if len(c.Songs) == 0 {
		t.Fatal("no songs")
	}
	first := c.Songs[0].Path
	os.WriteFile(filepath.Join(e.card, "Playlists", "Mine.m3u8"), []byte("#EXTM3U\n../"+first+"\n../Music/Gone/nowhere.mp3\n"), 0o644)
	c = s.afterCandidates()
	for _, so := range c.Songs {
		if _, err := os.Stat(filepath.Join(e.card, filepath.FromSlash(so.Path))); err != nil {
			t.Errorf("%s isn't on the card", so.Path)
		}
		if so.Duration == 0 {
			t.Errorf("%s has no duration from the plan", so.Path)
		}
	}
	var mine *after.Playlist
	for i := range c.Playlists {
		if c.Playlists[i].Name == "Mine" {
			mine = &c.Playlists[i]
		}
	}
	if mine == nil || len(mine.Paths) != 1 || mine.Paths[0] != first {
		t.Errorf("playlist %+v", mine)
	}
}

// BSA-T08: the sync keeps the pick's tags beside it; the player's track
// lines for that playlist then teach its artist, album and genre at the
// next sync, and the next pick goes by what was learned.
func TestSyncLearnsFromTheMusicAfter(t *testing.T) {
	e := newEnv(t)
	for i := range e.srv.Songs {
		e.srv.Songs[i].Genre = "Rock"
		if e.srv.Songs[i].Artist == "Alpha" {
			e.srv.Songs[i].Genre = "Folk"
		}
	}
	briefing.Produce = func(context.Context, string, briefing.Facts, briefing.Script, *briefing.Config, *slog.Logger) error {
		return nil
	}
	defer func() { briefing.Produce = nil }()
	oldProv := afterProvider
	defer func() { afterProvider = oldProv }()
	afterProvider = func(*briefing.Config) ai.Provider { return nil }

	d := e.deps()
	d.Briefing = &briefing.Config{Enabled: true,
		Sections: []briefing.SectionConfig{{ID: "new-on-card", Kind: briefing.KindNewOnCard, Enabled: true}},
		After:    briefing.Settings{"mode": "music"}}
	sync := func() {
		t.Helper()
		s, err := Open(context.Background(), e.card, e.srv.Client(), d, false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.Prepare(context.Background()); err != nil {
			t.Fatal(err)
		}
		r, err := s.Execute(context.Background())
		s.Finish(false, r, err)
		if err != nil {
			t.Fatal(err)
		}
	}
	picked := func() []string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(e.card, filepath.FromSlash(after.File)))
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if !strings.HasPrefix(l, "#") {
				paths = append(paths, l)
			}
		}
		return paths
	}

	sync()
	first := picked()
	tags, err := learn.ReadTrackTags(e.card)
	if err != nil || len(tags) != len(first) || len(first) == 0 {
		t.Fatalf("tags %v for pick %v: %v", tags, first, err)
	}
	tg := tags[first[0]]
	if tg.Artist == "" || tg.Album == "" || tg.Genre == "" {
		t.Fatalf("tags for %s: %+v", first[0], tg)
	}

	// The player skips every track of it in its first seconds, and logs a
	// briefing chapter too.
	var log strings.Builder
	log.WriteString(learn.LogHeader + "\n")
	chapter := "chapter\t1766436612\t2026-12-23 Daily Briefing.mp3\t4\t2310\t41870\tskip\n"
	log.WriteString(chapter)
	for i, p := range first {
		fmt.Fprintf(&log, "track\t%d\t%s\t2000\t200000\tskip\n", 1766437020+60*i, p)
	}
	if err := os.WriteFile(filepath.Join(e.card, learn.LogPath), []byte(log.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	sync()
	prefs, _, err := learn.Load(e.card)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range learn.MusicKeys(tg.Artist, tg.Album, tg.Genre) {
		sc := prefs.Music[key]
		if sc == nil || sc.Value >= 0 || !strings.HasPrefix(sc.Reason, "skipped ") {
			t.Errorf("%s: %+v, want learned down", key, sc)
		}
	}
	// the track lines are learned from; the chapter waits for news
	if b, _ := os.ReadFile(filepath.Join(e.card, learn.LogPath)); string(b) != learn.LogHeader+"\n"+chapter {
		t.Errorf("log after: %q", b)
	}
	// and the next pick is another album
	next := picked()
	if len(next) == 0 {
		t.Fatal("nothing picked after the learning")
	}
	t.Logf("first %v (%s), then %v", first, tg.Album, next)
	for _, p := range next {
		if tags, _ := learn.ReadTrackTags(e.card); tags[p].Album == tg.Album {
			t.Errorf("picked %s again, from the album skipped", p)
		}
	}
}
