// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/device"
)

// damage cuts state.json short, as fsck left it (B1-T71), and the backup
// too unless keepBackup.
func (e *env) damage(keepBackup bool) {
	p := device.StatePath(e.card)
	b, err := os.ReadFile(p)
	if err != nil {
		e.t.Fatal(err)
	}
	os.WriteFile(p, b[:len(b)/3], 0o644)
	if !keepBackup {
		os.WriteFile(config.BackupPath(p), nil, 0o644)
	}
}

// broken lists the files moved aside in .quaver.
func (e *env) broken() []string {
	ents, _ := os.ReadDir(filepath.Join(e.card, ".quaver"))
	var out []string
	for _, x := range ents {
		if strings.Contains(x.Name(), ".broken-") {
			out = append(out, x.Name())
		}
	}
	return out
}

// A truncated state.json with a good backup: the sync carries on from the
// backup as if nothing happened.
func TestDamagedStateFromBackup(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.mustSync() // state.json.bak is the first sync's
	before := e.state().Songs
	e.damage(true)
	dl := e.srv.Downloads
	r := e.mustSync()
	if r.Added != 0 || r.Replaced != 0 || r.Removed != 0 || e.srv.Downloads != dl || len(r.Warnings) != 0 {
		t.Fatalf("%+v (downloads %d)", r, e.srv.Downloads-dl)
	}
	if b := e.broken(); len(b) != 1 || !strings.HasPrefix(b[0], "state.json.broken-") {
		t.Fatal(b)
	}
	if _, ld, err := device.LoadStateFrom(e.card); err != nil || ld.From != device.StatePath(e.card) || len(e.state().Songs) != len(before) {
		t.Fatal(ld, err)
	}
}

// Both damaged: rebuilt by adopting the card's files, songs (originals
// and transcodes), lyrics and covers. Nothing is downloaded again, no
// playlist or favourite edit is invented, the plays are still sent, and
// the result warns of a card problem, not a Quaver bug.
func TestDamagedStateRebuilt(t *testing.T) {
	e := newEnv(t)
	e.srv.Stars["s5"] = true
	e.dev.Transcode = config.Transcode{Format: "opus", Bitrate: 96, LosslessOnly: true}
	e.save()
	e.mustSync()
	want := e.state()
	files := e.musicFiles()
	gym, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "gym.m3u8"))
	e.damage(false)
	os.WriteFile(filepath.Join(e.card, ".scrobbler.log"), []byte("#AUDIOSCROBBLER/1.1\n#TZ/UTC\nAlpha\tFirst\tSong s1\t1\t200\tL\t1700000000\t\n"), 0o644)
	dl, st, covers := e.srv.Downloads, e.srv.Streams, e.srv.Calls["getCoverArt"]
	stars := len(e.srv.Stars)

	r := e.mustSync()
	if e.srv.Downloads != dl || e.srv.Streams != st || r.Added != 0 || r.Replaced != 0 || r.Removed != 0 {
		t.Fatalf("downloaded again: %d downloads, %d streams\n%+v", e.srv.Downloads-dl, e.srv.Streams-st, r)
	}
	if e.srv.Calls["getCoverArt"] != covers {
		t.Fatalf("covers fetched again: %d", e.srv.Calls["getCoverArt"]-covers)
	}
	got := e.state()
	if len(got.Songs) != len(want.Songs) || len(got.AlbumsArt) != len(want.AlbumsArt) {
		t.Fatalf("songs %d/%d, covers %d/%d", len(got.Songs), len(want.Songs), len(got.AlbumsArt), len(want.AlbumsArt))
	}
	for id, w := range want.Songs {
		g := got.Songs[id]
		if g.Path != w.Path || g.Size != w.Size || g.Profile != w.Profile || g.SrcSize != w.SrcSize || g.Suffix != w.Suffix {
			t.Fatalf("%s: %+v, was %+v", id, g, w)
		}
	}
	if !slices.Equal(e.musicFiles(), files) || len(e.srv.Stars) != stars {
		t.Fatalf("card or stars changed: %v %v", e.musicFiles(), e.srv.Stars)
	}
	if b, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "gym.m3u8")); string(b) != string(gym) {
		t.Fatalf("playlist changed:\n%s\nwas\n%s", b, gym)
	}
	if r.Scrobbles.Submitted != 1 {
		t.Fatalf("plays: %+v", r.Scrobbles)
	}
	if len(r.Warnings) != 1 || r.Warnings[0].Cause != CauseCard || !strings.Contains(r.Warnings[0].Summary(), "Player card problem") ||
		!strings.Contains(r.Warnings[0].Detail, ".quaver/state.json.broken-") {
		t.Fatalf("%+v", r.Warnings)
	}
	if b := e.broken(); len(b) != 2 {
		t.Fatal(b)
	}
	// and the next sync is an ordinary one
	r = e.mustSync()
	if r.Added != 0 || len(r.Warnings) != 0 || e.srv.Downloads != dl || e.srv.Streams != st {
		t.Fatalf("%+v", r)
	}
}

// A file at a song's path that isn't the song (another size) is
// downloaded again; one missing is downloaded.
func TestRebuildChecksSizes(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.damage(false)
	os.WriteFile(filepath.Join(e.card, filepath.FromSlash(pS1)), []byte("not the song"), 0o644)
	os.Remove(filepath.Join(e.card, filepath.FromSlash(pS2)))
	dl := e.srv.Downloads
	r := e.mustSync()
	if e.srv.Downloads-dl != 2 || r.Added != 2 {
		t.Fatalf("%d downloads, %+v", e.srv.Downloads-dl, r)
	}
}

// A dry run plans with the rebuilt state and changes nothing.
func TestRebuildDryRun(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.damage(false)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.Plan.Add) != 0 || len(s.Plan.Replace) != 0 || len(s.Plan.Remove) != 0 || len(e.broken()) != 0 {
		t.Fatalf("add %d replace %d remove %d, moved %v", len(s.Plan.Add), len(s.Plan.Replace), len(s.Plan.Remove), e.broken())
	}
}

// Episodes are adopted by path; the player's podcasts.state brings back
// which were played, those removed included.
func TestRebuildPodcasts(t *testing.T) {
	e := newPodEnv(t)
	e.mustSync()
	e.markPlayed(pB3)
	e.mustSync() // pB3 removed as played
	if e.exists(pB3) {
		t.Fatal("played episode not removed")
	}
	files := e.podFiles()
	e.damage(false)
	hits := func() int {
		n := 0
		for p, c := range e.pods.Hits {
			if strings.HasPrefix(p, "/ep/") {
				n += c
			}
		}
		return n
	}
	before := hits()
	_, r := e.mustSync()
	if hits() != before || r.Episodes != 0 || r.EpisodesRemoved != 0 || e.exists(pB3) {
		t.Fatalf("%d episode downloads, %+v, %v", hits()-before, r, e.podFiles())
	}
	if !slices.Equal(e.podFiles(), files) {
		t.Fatalf("%v\nwas %v", e.podFiles(), files)
	}
	st := e.state()
	mp3 := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".mp3") {
			mp3++
		}
	}
	if len(st.Podcasts) != mp3 || len(st.PodcastsPlayed) != 1 {
		t.Fatalf("%d episodes, played %v", len(st.Podcasts), st.PodcastsPlayed)
	}
	// played on the player, then rebuilt: removed as played
	e.markPlayed(pA5)
	e.damage(false)
	_, r = e.mustSync()
	if e.exists(pA5) || r.EpisodesRemoved != 1 || hits() != before {
		t.Fatalf("%+v %v", r, e.podFiles())
	}
}

// A damaged device.yaml is read from its backup and written back.
func TestDamagedDeviceYAML(t *testing.T) {
	e := newEnv(t)
	e.save() // device.yaml.bak
	os.WriteFile(config.DevicePath(e.card), []byte("name: Te"), 0o644)
	r := e.mustSync()
	if r.Added != 4 || r.Failed != 0 { // s1-s4: the library and the playlist
		t.Fatalf("%+v", r)
	}
	d, from, err := config.LoadDeviceFrom(e.card)
	if err != nil || from != config.DevicePath(e.card) || d.ID != e.dev.ID {
		t.Fatal(d, from, err)
	}
	if b := e.broken(); len(b) != 1 || !strings.HasPrefix(b[0], "device.yaml.broken-") {
		t.Fatal(b)
	}
}

// The card's damaged files are a card problem wherever they surface, not
// a Quaver bug.
func TestDamagedFilesAreCardProblems(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("%w: state.json: unexpected end of JSON input", device.ErrStateDamaged),
		fmt.Errorf("/media/me/QUAVER: %w", config.ErrDamagedDevice),
	} {
		p := Classify(err, Where{Mount: "/media/me/QUAVER"})
		if p == nil || p.Cause != CauseCard || strings.Contains(p.Summary(), "Quaver bug") {
			t.Fatalf("%v: %+v", err, p)
		}
	}
}
