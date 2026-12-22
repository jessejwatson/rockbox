// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/device"
)

func tags(m map[string]TrackTags) func(string) (TrackTags, bool) {
	return func(p string) (TrackTags, bool) { t, ok := m[p]; return t, ok }
}

var lib = map[string]TrackTags{
	"/Music/BT/D/01.flac": {Path: "/Music/BT/D/01.flac", Artist: "Big Thief", Album: "Dragon", Genre: "Folk"},
	"/Music/BT/D/02.flac": {Path: "/Music/BT/D/02.flac", Artist: "Big Thief", Album: "Dragon", Genre: "Folk"},
	"/Music/BT/D/03.flac": {Path: "/Music/BT/D/03.flac", Artist: "Big Thief", Album: "Dragon", Genre: "Folk"},
	"/Music/BT/D/04.flac": {Path: "/Music/BT/D/04.flac", Artist: "Big Thief", Album: "Dragon", Genre: "Folk"},
	"/Music/BT/D/05.flac": {Path: "/Music/BT/D/05.flac", Artist: "Big Thief", Album: "Dragon", Genre: "Folk"},
	"/Music/NF/S/01.flac": {Path: "/Music/NF/S/01.flac", Artist: "Nils Frahm", Album: "Spaces", Genre: ""},
	"/Music/NF/S/02.flac": {Path: "/Music/NF/S/02.flac", Artist: "Nils Frahm", Album: "Spaces"},
}

func track(path string, played time.Duration, how string, at time.Time) Track {
	return Track{Time: at, Path: path, Played: played, Length: 4 * time.Minute, How: how}
}

func TestMusicKeys(t *testing.T) {
	got := strings.Join(MusicKeys(" Big Thief ", "Dragon", ""), "|")
	if got != "artist:Big Thief|album:Dragon" {
		t.Errorf("%q", got)
	}
}

func TestLearnMusicScoresByHowATrackWasLeft(t *testing.T) {
	s := Scores{}
	err := LearnMusic([]Track{
		track("/Music/NF/S/01.flac", 4*time.Minute, HowEnd, t0),
		track("/Music/NF/S/02.flac", 10*time.Second, HowStop, t0.Add(time.Minute)), // neutral
	}, tags(lib), s, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get("artist:Nils Frahm", t0); v != EndDelta {
		t.Errorf("played to the end: %v, want %v", v, EndDelta)
	}
	if _, ok := s["genre:"]; ok {
		t.Error("an empty genre was scored")
	}
	if r := s["album:Spaces"].Reason; r != "played 1 of 2 after-briefing tracks from Spaces to the end" {
		t.Errorf("reason %q", r)
	}

	// 4 of 5 skipped (3 of them early), one played to the end
	s = Scores{}
	LearnMusic([]Track{
		track("/Music/BT/D/01.flac", 5*time.Second, HowSkip, t0),
		track("/Music/BT/D/02.flac", 29*time.Second, HowSkip, t0.Add(1*time.Minute)),
		track("/Music/BT/D/03.flac", 2*time.Minute, HowSkip, t0.Add(2*time.Minute)), // late: a little
		track("/Music/BT/D/04.flac", 0, HowSkip, t0.Add(3*time.Minute)),
		track("/Music/BT/D/05.flac", 4*time.Minute, HowEnd, t0.Add(8*time.Minute)),
	}, tags(lib), s, t0.Add(time.Hour))
	want := 3*EarlySkipDelta + LateSkipDelta + EndDelta
	if v, _ := s.Get("artist:Big Thief", t0.Add(8*time.Minute)); v > want+0.01 || v < want-0.01 {
		t.Errorf("artist: %v, want about %v", v, want)
	}
	if v, _ := s.Get("genre:Folk", t0.Add(8*time.Minute)); v >= 0 {
		t.Errorf("genre %v, want down", v)
	}
	sc := s["artist:Big Thief"]
	if sc.Reason != "skipped 4 of 5 after-briefing tracks by Big Thief" || sc.N != 5 {
		t.Errorf("%+v", *sc)
	}
	if !sc.Updated.Equal(t0.Add(8 * time.Minute)) {
		t.Errorf("updated %v: should be the last track's time", sc.Updated)
	}
	if !strings.Contains(s["genre:Folk"].Reason, "tracks of Folk") {
		t.Errorf("genre reason %q", s["genre:Folk"].Reason)
	}
}

func TestEarlySkipIsStrongerThanAnEnd(t *testing.T) {
	s := Scores{}
	LearnMusic([]Track{
		track("/Music/NF/S/01.flac", 4*time.Minute, HowEnd, t0),
		track("/Music/NF/S/02.flac", 3*time.Second, HowSkip, t0.Add(time.Minute)),
	}, tags(lib), s, t0.Add(time.Hour))
	if v, _ := s.Get("artist:Nils Frahm", t0.Add(time.Minute)); v >= 0 {
		t.Errorf("an end and an early skip: %v, want below zero", v)
	}
}

func TestLearnMusicLeavesManualAndUnknown(t *testing.T) {
	s := Scores{}
	s.Manual("artist:Big Thief", 5, t0)
	err := LearnMusic([]Track{
		track("/Music/BT/D/01.flac", time.Second, HowSkip, t0.Add(time.Hour)),
		track("/Music/elsewhere.flac", time.Second, HowSkip, t0.Add(time.Hour)),
	}, tags(lib), s, t0.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if sc := s["artist:Big Thief"]; sc.Value != 5 || !sc.Manual || sc.Reason != "set by you" || sc.N != 0 {
		t.Errorf("manual changed: %+v", *sc)
	}
	if v, _ := s.Get("album:Dragon", t0.Add(time.Hour)); v != EarlySkipDelta {
		t.Errorf("album still learned: %v", v)
	}
	if len(s) != 3 {
		t.Errorf("a track with unknown tags was scored: %v", s)
	}
	if LearnMusic([]Track{track("/x.flac", 0, HowEnd, t0)}, tags(lib), Scores{}, t0) == nil {
		t.Error("no tags known for any track: want an error in the sync log")
	}
}

func TestTrackTagsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	in := []TrackTags{
		{Path: "Music/A/x.flac", Artist: "A\tB", Album: "X", Genre: "Jazz"},
		{Path: "/Music/A/y.flac", Artist: "A", Album: "", Genre: ""},
	}
	if err := WriteTrackTags(dir, in); err != nil {
		t.Fatal(err)
	}
	got, err := ReadTrackTags(dir)
	if err != nil || len(got) != 2 || got["/Music/A/x.flac"].Artist != "A B" || got["/Music/A/y.flac"].Album != "" ||
		got["/Music/A/x.flac"].Genre != "Jazz" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := WriteTrackTags(dir, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, TagsPath)); !os.IsNotExist(err) {
		t.Error("no tags: the file should go")
	}
}

// The registered learner, through Run, with the card's files: tags from
// briefing-next.tags, else state.json; only track lines; the player's
// play history is never read.
func TestMusicLearnerOnTheCard(t *testing.T) {
	onlyLearners(t, map[string]Learner{})
	Register("music", musicLearner, KindTrack)
	dir := t.TempDir()
	WriteTrackTags(dir, []TrackTags{{Path: "/Music/BT/D/01.flac", Artist: "Big Thief", Album: "Dragon", Genre: "Folk"}})
	st := &device.State{Version: 1, Songs: map[string]device.SongState{
		"s2": {Path: "Music/NF/S/01.flac", Artist: "Nils", AlbumArtist: "Nils Frahm", Album: "Spaces"},
	}}
	if err := st.Save(dir); err != nil {
		t.Fatal(err)
	}
	play := filepath.Join(dir, ".rockbox", "playback.log")
	os.MkdirAll(filepath.Dir(play), 0o755)
	os.WriteFile(play, []byte("1:2:3:/Music/BT/D/01.flac\n"), 0o644)
	os.Chmod(play, 0) // reading it would fail the learner
	writeLog(t, dir, LogHeader+"\n"+
		"track\t1766437020\t/Music/BT/D/01.flac\t213400\t213900\tend\n"+
		"track\t1766437300\t/Music/NF/S/01.flac\t3000\t213900\tskip\n"+
		"chapter\t1766436612\t2026-12-23 Daily Briefing.mp3\t4\t2310\t41870\tskip\n")
	r, err := Run(dir, time.Unix(1766440000, 0))
	if err != nil || len(r.Failed) != 0 || !r.Saved {
		t.Fatalf("%+v %v", r, err)
	}
	p, _, _ := Load(dir)
	for key, up := range map[string]bool{"artist:Big Thief": true, "album:Dragon": true, "genre:Folk": true,
		"artist:Nils Frahm": false, "album:Spaces": false} {
		sc := p.Music[key]
		if sc == nil || (sc.Value > 0) != up {
			t.Errorf("%s: %+v, want up %v", key, sc, up)
		}
	}
	if len(p.Music) != 5 || len(p.News) != 0 {
		t.Errorf("music %v, news %v: only the track lines count", p.Music, p.News)
	}
	// the track lines are learned from; the chapter line waits for news
	if b, _ := os.ReadFile(filepath.Join(dir, LogPath)); string(b) != LogHeader+"\n"+
		"chapter\t1766436612\t2026-12-23 Daily Briefing.mp3\t4\t2310\t41870\tskip\n" {
		t.Errorf("log after: %q", b)
	}
}

// Nothing in the music learning reads the player's play history.
func TestNothingReadsPlaybackLog(t *testing.T) {
	for _, dir := range []string{".", "../after"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, _ := os.ReadFile(f)
			if strings.Contains(string(b), "scrobble") || strings.Contains(string(b), "playback.log") {
				t.Errorf("%s mentions the play history", f)
			}
		}
	}
}
