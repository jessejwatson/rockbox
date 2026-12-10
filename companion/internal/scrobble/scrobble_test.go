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
