// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"os"
	"path/filepath"
	"slices"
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

func chose(path string, played time.Duration, how string, at time.Time) Chose {
	return Chose{Time: at, Path: path, Played: played, Length: 4 * time.Minute, How: how}
}

// BSA-T18: leaving the AI's pick for other music counts against it: in
// its first minute as an early skip, later a little.
func TestLeavingThePickCountsAgainstIt(t *testing.T) {
	s := Scores{}
	if err := LearnMusic([]Track{track("/Music/BT/D/01.flac", 20*time.Second, HowLeft, t0)}, tags(lib), s, t0); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"artist:Big Thief", "album:Dragon", "genre:Folk"} {
		if v, _ := s.Get(key, t0); v != LeftEarlyDelta {
			t.Errorf("left early, %s: %v, want %v", key, v, LeftEarlyDelta)
		}
	}
	if LeftEarlyDelta != EarlySkipDelta {
		t.Errorf("left early %v isn't an early skip's %v", LeftEarlyDelta, EarlySkipDelta)
	}

	s = Scores{}
	LearnMusic([]Track{track("/Music/NF/S/01.flac", 90*time.Second, HowLeft, t0)}, tags(lib), s, t0)
	if v, _ := s.Get("artist:Nils Frahm", t0); v != LeftLateDelta || v >= 0 || v <= EarlySkipDelta {
		t.Errorf("left late: %v, want a small minus %v", v, LeftLateDelta)
	}

	// three of four picks left, one played to the end
	s = Scores{}
	LearnMusic([]Track{
		track("/Music/BT/D/01.flac", 10*time.Second, HowLeft, t0),
		track("/Music/BT/D/02.flac", 4*time.Minute, HowEnd, t0.Add(time.Minute)),
		track("/Music/BT/D/03.flac", 70*time.Second, HowLeft, t0.Add(2*time.Minute)),
		track("/Music/BT/D/04.flac", 5*time.Second, HowLeft, t0.Add(3*time.Minute)),
	}, tags(lib), s, t0.Add(time.Hour))
	if r := s["artist:Big Thief"].Reason; r != "left 3 of 4 after-briefing picks by Big Thief" {
		t.Errorf("reason %q", r)
	}
}

// BSA-T18: the first music chosen after the briefing counts for it when
// it played 30 s or to its end; a quick skip of the user's own choice
// counts nothing.
func TestChosenAfterTheBriefingCountsForIt(t *testing.T) {
	s := Scores{}
	err := LearnChose([]Chose{
		chose("/Music/NF/S/01.flac", 4*time.Minute, HowEnd, t0),
		chose("/Music/NF/S/02.flac", ChoseMin, HowStop, t0.Add(24*time.Hour)),       // 30 s, then stopped: counts
		chose("/Music/BT/D/01.flac", 8*time.Second, HowSkip, t0.Add(48*time.Hour)),  // quick skip: nothing
		chose("/Music/BT/D/02.flac", 29*time.Second, HowStop, t0.Add(72*time.Hour)), // quick stop: nothing
	}, tags(lib), s, t0.Add(72*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get("artist:Nils Frahm", t0.Add(24*time.Hour)); v < 1.9 || v > 2 {
		t.Errorf("chosen twice: %v, want about 2 (+%v each, faded a day)", v, ChoseDelta)
	}
	if r := s["album:Spaces"].Reason; r != "chosen after the briefing twice" {
		t.Errorf("reason %q", r)
	}
	for _, key := range []string{"artist:Big Thief", "album:Dragon", "genre:Folk"} {
		if sc, ok := s[key]; ok {
			t.Errorf("a quick skip or stop counted, %s: %+v", key, sc)
		}
	}

	// with after-briefing tracks of the same artist, in one log: one reason
	s = Scores{}
	learnMusic([]Track{track("/Music/BT/D/01.flac", 4*time.Minute, HowEnd, t0)},
		[]Chose{chose("/Music/BT/D/02.flac", time.Minute, HowSkip, t0.Add(time.Hour)),
			chose("/Music/BT/D/03.flac", 4*time.Minute, HowEnd, t0.Add(25*time.Hour)),
			chose("/Music/BT/D/04.flac", 4*time.Minute, HowEnd, t0.Add(49*time.Hour))}, tags(lib), s, t0.Add(50*time.Hour))
	if r := s["artist:Big Thief"].Reason; r != "played 1 of 1 after-briefing tracks by Big Thief to the end; chosen after the briefing 3 times" {
		t.Errorf("reason %q", r)
	}
}

// BSA-T18, through Run with the card's files: a chosen song's tags come
// from state.json (artist, album), its genre from the sync's library;
// the chose lines leave the log with the track lines.
func TestChoseOnTheCard(t *testing.T) {
	if !slices.Contains(learners["music"].kinds, KindChose) {
		t.Fatalf("the music learner doesn't read %q lines: %v", KindChose, learners["music"].kinds)
	}
	music := learners["music"]
	onlyLearners(t, map[string]Learner{})
	Register("music", music.fn, music.kinds...)
	run := func(library ...Lookup) *Preferences {
		t.Helper()
		dir := t.TempDir()
		st := &device.State{Version: 1, Songs: map[string]device.SongState{
			"s1": {Path: "Music/NF/S/01.flac", Artist: "Nils", AlbumArtist: "Nils Frahm", Album: "Spaces"},
		}}
		if err := st.Save(dir); err != nil {
			t.Fatal(err)
		}
		writeLog(t, dir, LogHeader+"\n"+
			"chose\t1766437100\t/Music/NF/S/01.flac\t95000\t240000\tend\n"+
			"clothing\t1766520100\t2026-12-23\ttoo-cold\n")
		r, err := Run(dir, time.Unix(1766440000, 0), library...)
		if err != nil || len(r.Failed) != 0 {
			t.Fatalf("%+v %v", r, err)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, LogPath)); string(b) != LogHeader+"\n"+"clothing\t1766520100\t2026-12-23\ttoo-cold\n" {
			t.Errorf("log after: %q; want the chose line gone, the clothing line kept", b)
		}
		p, _, _ := Load(dir)
		return p
	}

	p := run() // no library: state.json's artist and album
	if len(p.Music) != 2 || p.Music["artist:Nils Frahm"] == nil || p.Music["album:Spaces"] == nil {
		t.Errorf("from state.json: %v", p.Music)
	}
	p = run(func(path string) (TrackTags, bool) {
		if path != "/Music/NF/S/01.flac" {
			return TrackTags{}, false
		}
		return TrackTags{Path: path, Artist: "Nils Frahm", Album: "Spaces", Genre: "Ambient"}, true
	})
	if sc := p.Music["genre:Ambient"]; sc == nil || sc.Value <= 0 || sc.Reason != "chosen after the briefing once" {
		t.Errorf("the library's genre: %+v (all %v)", sc, p.Music)
	}
}

// BSA-T20: only the first chose line of a local day counts. A reboot can
// make the player write a second for the same briefing; it's passed over.
func TestChoseCountsOncePerLocalDay(t *testing.T) {
	syd := inZone(t, "Australia/Sydney")
	at := func(d, h, mi int) time.Time { return time.Date(2026, 12, d, h, mi, 0, 0, syd) }

	// the same local day: the first counts, the second (after a reboot) not,
	// though it played longer
	s := Scores{}
	if err := LearnChose([]Chose{
		chose("/Music/BT/D/02.flac", 4*time.Minute, HowEnd, at(3, 7, 40)), // the reboot's: later, listed first
		chose("/Music/NF/S/01.flac", time.Minute, HowStop, at(3, 7, 10)),
	}, tags(lib), s, at(3, 9, 0)); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get("artist:Nils Frahm", at(3, 7, 10)); v != ChoseDelta {
		t.Errorf("the day's first: %v, want %v", v, ChoseDelta)
	}
	if sc, ok := s["artist:Big Thief"]; ok {
		t.Errorf("the day's second counted: %+v", sc)
	}

	// a quick skip first: the day counts nothing
	s = Scores{}
	LearnChose([]Chose{
		chose("/Music/BT/D/01.flac", 5*time.Second, HowSkip, at(3, 7, 10)),
		chose("/Music/NF/S/01.flac", 4*time.Minute, HowEnd, at(3, 7, 20)),
	}, tags(lib), s, at(3, 9, 0))
	if len(s) != 0 {
		t.Errorf("after a quick skip, the day's second counted: %v", s)
	}

	// different local days count twice: 23:30 and 00:30 in Sydney are one
	// day in UTC
	s = Scores{}
	LearnChose([]Chose{
		chose("/Music/NF/S/01.flac", 4*time.Minute, HowEnd, at(3, 23, 30)),
		chose("/Music/NF/S/02.flac", 4*time.Minute, HowEnd, at(4, 0, 30)),
	}, tags(lib), s, at(4, 1, 0))
	if at(3, 23, 30).UTC().YearDay() != at(4, 0, 30).UTC().YearDay() {
		t.Fatal("the test's times should share a UTC day")
	}
	if sc := s["album:Spaces"]; sc == nil || sc.Value < 1.9 || sc.Reason != "chosen after the briefing twice" {
		t.Errorf("two local days: %+v, want about 2, twice", sc)
	}
}

// BSA-T20, through Run: the day's second chose line leaves the log too.
func TestChoseSecondOfTheDayIsConsumed(t *testing.T) {
	inZone(t, "UTC")
	music := learners["music"]
	onlyLearners(t, map[string]Learner{})
	Register("music", music.fn, music.kinds...)
	dir := t.TempDir()
	WriteTrackTags(dir, []TrackTags{lib["/Music/NF/S/01.flac"], lib["/Music/BT/D/01.flac"]})
	writeLog(t, dir, LogHeader+"\n"+
		"chose\t"+wall(2026, 12, 23, 7, 10, 0)+"\t/Music/NF/S/01.flac\t95000\t240000\tend\n"+
		"chose\t"+wall(2026, 12, 23, 7, 40, 0)+"\t/Music/BT/D/01.flac\t95000\t240000\tend\n")
	if r, err := Run(dir, time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)); err != nil || len(r.Failed) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	p, _, _ := Load(dir)
	if p.Music["artist:Nils Frahm"] == nil || p.Music["artist:Big Thief"] != nil {
		t.Errorf("scores %v: want the first only", p.Music)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, LogPath)); string(b) != LogHeader+"\n" {
		t.Errorf("log after: %q; want both chose lines gone", b)
	}
}
