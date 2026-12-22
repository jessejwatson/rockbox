// SPDX-License-Identifier: GPL-2.0-or-later
package scrobble

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // the zones below, on any computer

	"quaver/internal/device"
	"quaver/internal/fakesub"
)

const sample = "#AUDIOSCROBBLER/1.1\n#TZ/UTC\n#CLIENT/Rockbox erosqnative\n" +
	"Alpha\tFirst\tSong s1\t1\t200\tL\t1700000000\t\n" +
	"Alpha\tFirst\tSong s2\t2\t200\tS\t1700000300\n" +
	"bad line\n" +
	"Beta\tSecond\tSong s3\t1\t200\tL\t5\t\n" + // clock wrong
	"<Untagged>\t\t01-02 Song s2.flac\t-1\t200\tL\t1700000600\t\n" +
	"Nobody\tNothing\tNowhere\t1\t200\tL\t1700000900\t\n" +
	"Gamma\tThird\tSong s4\t1\t200\tL\t1700001200\t\n" // search fallback

func TestParseVariants(t *testing.T) {
	l := Parse(strings.NewReader(sample))
	if !l.TZUTC || len(l.Entries) != 6 || l.Bad != 1 {
		t.Fatalf("%+v", l)
	}
	l = Parse(strings.NewReader("#AUDIOSCROBBLER/1.0\r\n#TZ/UNKNOWN\r\nA\tB\tC\t1\tx\tL\t1\n\n"))
	if l.TZUTC || l.Bad != 1 {
		t.Fatalf("%+v", l)
	}
}

func TestTime(t *testing.T) {
	now := time.Unix(1800000000, 0)
	if _, ok := Time(1700000000, true, now); !ok {
		t.Fatal("valid rejected")
	}
	if _, ok := Time(5, true, now); ok {
		t.Fatal("1970 accepted")
	}
	if _, ok := Time(1900000000, true, now); ok {
		t.Fatal("future accepted")
	}
}

func TestProcess(t *testing.T) {
	s := fakesub.New()
	defer s.Close()
	m := t.TempDir()
	os.WriteFile(filepath.Join(m, LogName), []byte(sample), 0o644)
	st, _ := device.LoadState(m)
	st.Songs["s1"] = device.SongState{Path: "Music/Alpha/First (2019)/01-01 Song s1.flac", Artist: "Alpha", Album: "First", Title: "Song s1"}
	st.Songs["s2"] = device.SongState{Path: "Music/Alpha/First (2019)/01-02 Song s2.flac", Artist: "Alpha", Album: "First", Title: "Song s2"}
	st.Songs["s3"] = device.SongState{Path: "Music/Beta/Second (2020)/01-01 Song s3.mp3", Artist: "Beta", Album: "Second", Title: "Song s3"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Unix(1800000000, 0)
	res, err := Process(context.Background(), m, st, s.Client(), log, now, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Submitted != 4 || res.Skipped != 1 || res.Unmatched != 1 || res.Bad != 1 {
		t.Fatalf("%+v", res)
	}
	want := []fakesub.Scrobble{{ID: "s1", Time: 1700000000000}, {ID: "s3"}, {ID: "s2", Time: 1700000600000}, {ID: "s4", Time: 1700001200000}}
	for i, w := range want {
		if s.Scrobbles[i] != w {
			t.Fatalf("scrobble %d: %+v", i, s.Scrobbles[i])
		}
	}
	if fi, _ := os.Stat(filepath.Join(m, LogName)); fi.Size() != 0 {
		t.Fatal("log not truncated")
	}
	arch, _ := os.ReadDir(filepath.Join(m, ".quaver", "scrobbles", "archive"))
	if len(arch) != 1 {
		t.Fatal("not archived")
	}
}

func TestPlaybackLog(t *testing.T) {
	l := ParsePlayback(strings.NewReader("# Started Ver. x\n1700000000:190000:200000:/Music/A/B: C/01-01 x.flac\n1700000100:1000:200000:/Music/y.flac\ngarbage\n1700000200:10000:20000:/Music/short.flac\n"))
	if len(l.Entries) != 3 || l.Bad != 1 || l.Entries[0].Path != "Music/A/B: C/01-01 x.flac" || l.Entries[0].Rating != "L" || l.Entries[1].Rating != "S" || l.Entries[2].Rating != "S" {
		t.Fatalf("%+v", l)
	}
	if !Listened(240000, 600000) || Listened(239000, 600000) {
		t.Fatal("4 minute rule")
	}

	s := fakesub.New()
	defer s.Close()
	m := t.TempDir()
	os.MkdirAll(filepath.Join(m, ".rockbox"), 0o755)
	os.WriteFile(filepath.Join(m, ".rockbox", "playback_0001.log"), []byte("1700000000:150000:200000:/Music/Alpha/First (2019)/01-01 Song s1.flac\n"), 0o644)
	os.WriteFile(filepath.Join(m, PlaybackLog), []byte("1700000300:150000:200000:/MUSIC/Alpha/First (2019)/01-02 Song s2.flac\n1700000600:150000:200000:/Music/unknown.flac\n"), 0o644)
	st, _ := device.LoadState(m)
	st.Songs["s1"] = device.SongState{Path: "Music/Alpha/First (2019)/01-01 Song s1.flac"}
	st.Songs["s2"] = device.SongState{Path: "Music/Alpha/First (2019)/01-02 Song s2.flac"}
	res, err := Process(context.Background(), m, st, s.Client(), slog.New(slog.NewTextHandler(io.Discard, nil)), time.Unix(1800000000, 0), false)
	if err != nil || res.Submitted != 2 || res.Unmatched != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if s.Scrobbles[0].ID != "s1" || s.Scrobbles[1].ID != "s2" || s.Scrobbles[0].Time == 0 {
		t.Fatalf("%+v", s.Scrobbles)
	}
	if _, err := os.Stat(filepath.Join(m, ".rockbox", "playback_0001.log")); !os.IsNotExist(err) {
		t.Fatal("rotated log not moved")
	}
	if fi, _ := os.Stat(filepath.Join(m, PlaybackLog)); fi.Size() != 0 {
		t.Fatal("live log not truncated")
	}
	arch, _ := os.ReadDir(filepath.Join(m, ".quaver", "scrobbles", "archive"))
	if len(arch) != 2 {
		t.Fatal("archive", len(arch))
	}
}

// B1-T94: a stamp without "#TZ/UTC" is the player's wall clock; it's
// exact on both sides of a daylight-saving change. Each case is a wall
// time and the instant it was, in UTC. Before, the zone's offset was
// taken at the wrong instant: the hours before a change east of UTC
// (Sydney) and after one west of it (New York) were an hour out.
func TestTimeAcrossDST(t *testing.T) {
	syd, err := time.LoadLocation("Australia/Sydney")
	if err != nil {
		t.Fatal(err)
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	wall := func(y int, mo time.Month, d, h, mi int) int64 {
		return time.Date(y, mo, d, h, mi, 0, 0, time.UTC).Unix()
	}
	for _, c := range []struct {
		name string
		loc  *time.Location
		ts   int64
		want time.Time
	}{
		// Sydney: AEST +10, AEDT +11; summer time starts 4 Oct 2026 02:00, ends 5 Apr 2026 03:00
		{"sydney before start", syd, wall(2026, 10, 4, 1, 30), time.Date(2026, 10, 3, 15, 30, 0, 0, time.UTC)},
		{"sydney after start", syd, wall(2026, 10, 4, 3, 30), time.Date(2026, 10, 3, 16, 30, 0, 0, time.UTC)},
		{"sydney before end", syd, wall(2026, 4, 5, 1, 0), time.Date(2026, 4, 4, 14, 0, 0, 0, time.UTC)},
		{"sydney after end", syd, wall(2026, 4, 5, 9, 0), time.Date(2026, 4, 4, 23, 0, 0, 0, time.UTC)},
		{"sydney the evening before start", syd, wall(2026, 10, 3, 20, 0), time.Date(2026, 10, 3, 10, 0, 0, 0, time.UTC)},
		// New York: EST -5, EDT -4; summer time starts 8 Mar 2026 02:00, ends 1 Nov 2026 02:00
		{"new york after start", ny, wall(2026, 3, 8, 3, 30), time.Date(2026, 3, 8, 7, 30, 0, 0, time.UTC)},
		{"new york before start", ny, wall(2026, 3, 8, 1, 30), time.Date(2026, 3, 8, 6, 30, 0, 0, time.UTC)},
		{"new york after end", ny, wall(2026, 11, 1, 2, 30), time.Date(2026, 11, 1, 7, 30, 0, 0, time.UTC)},
		{"new york before end", ny, wall(2026, 10, 31, 23, 0), time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)},
		{"new york in winter", ny, wall(2026, 1, 15, 12, 0), time.Date(2026, 1, 15, 17, 0, 0, 0, time.UTC)},
		{"sydney in winter", syd, wall(2026, 7, 1, 12, 0), time.Date(2026, 7, 1, 2, 0, 0, 0, time.UTC)},
	} {
		got, ok := timeIn(c.ts, false, now, c.loc)
		if !ok || !got.Equal(c.want) {
			t.Errorf("%s: %v %v, want %v", c.name, got.UTC(), ok, c.want)
		}
		if w := got.In(c.loc); w.Format("2006-01-02 15:04") != time.Unix(c.ts, 0).UTC().Format("2006-01-02 15:04") {
			t.Errorf("%s: shows %s on the wall clock", c.name, w)
		}
		// "#TZ/UTC": the stamp is the instant, whatever the zone
		if got, ok := timeIn(c.ts, true, now, c.loc); !ok || got.Unix() != c.ts {
			t.Errorf("%s with #TZ/UTC: %v", c.name, got.UTC())
		}
	}
	// a wall time the change skips (02:30 on 4 Oct) or repeats (02:30 on
	// 5 Apr) is still a time near it
	for _, c := range []struct {
		ts     int64
		lo, hi time.Time
	}{
		{wall(2026, 10, 4, 2, 30), time.Date(2026, 10, 3, 15, 30, 0, 0, time.UTC), time.Date(2026, 10, 3, 16, 30, 0, 0, time.UTC)},
		{wall(2026, 4, 5, 2, 30), time.Date(2026, 4, 4, 15, 30, 0, 0, time.UTC), time.Date(2026, 4, 4, 16, 30, 0, 0, time.UTC)},
	} {
		if got, ok := timeIn(c.ts, false, now, syd); !ok || got.Before(c.lo) || got.After(c.hi) {
			t.Errorf("%v: %v %v, want %v to %v", time.Unix(c.ts, 0).UTC(), got.UTC(), ok, c.lo, c.hi)
		}
	}
}
