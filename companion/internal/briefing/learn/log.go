// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"quaver/internal/config"
)

// LogPath is the briefing log the player writes (BSA-T04): one line for
// each thing heard in the Daily Briefing and after it, appended until the
// companion reads it. UTF-8, one event a line, its fields separated by a
// tab; durations are whole milliseconds. Times are the player's clock in
// unix-style seconds: local wall-clock time, as in the core play log,
// because the player's clock has no time zone (BSA-T11). ReadLog reads
// them in the computer's zone (Zone), DST and all; a "#TZ/UTC" line, as in
// the play log, says they're UTC instead. The player keeps it under about
// 64 KiB by dropping its oldest half, so after a cut it may start without
// its header.
const LogPath = ".quaver/briefing-log.txt"

// LogHeader starts the file; its last word is the format's version.
const LogHeader = "# quaver briefing log 1"

// LogUTC is the line that says the log's times are UTC, not local
// wall-clock time (the play log's "#TZ/UTC"; the player doesn't write it
// yet).
const LogUTC = "#TZ/UTC"

// Zone is the time zone the log's local wall-clock times are read in: the
// computer's, which is the player's when it was last set from it.
var Zone = func() *time.Location { return time.Local }

// LogVersion is the newest log format this companion reads.
const LogVersion = 1

// The kinds of line.
const (
	KindChapter  = "chapter"
	KindTrack    = "track"
	KindClothing = "clothing"
	KindChose    = "chose" // BSA-T18
)

// A Chapter: one chapter of a Daily Briefing episode, left.
//
//	chapter <ts> <episode file name> <index> <listened ms> <length ms> <how>
type Chapter struct {
	Time     time.Time
	Episode  string // its file name in /Podcasts/Daily Briefing/, no folder
	Index    int    // from 0
	Listened time.Duration
	Length   time.Duration
	How      string // HowEnd, HowSkip, HowBack or HowStop
}

// A Track: one played from the after-briefing playlist
// (/.quaver/briefing-next.m3u8), left.
//
//	track <ts> <card path> <played ms> <length ms> <how>
type Track struct {
	Time   time.Time
	Path   string // from the card's root: "/Music/..."
	Played time.Duration
	Length time.Duration
	How    string // HowEnd, HowSkip, HowStop or HowLeft
}

// A Chose: the first music the user started right after the briefing
// (BSA-T18), left. Their own choice, not the after-briefing playlist.
//
//	chose <ts> <card path> <played ms> <length ms> <how>
type Chose struct {
	Time   time.Time
	Path   string // from the card's root: "/Music/..."
	Played time.Duration
	Length time.Duration
	How    string // HowEnd, HowSkip or HowStop
}

// A Clothing answer to the briefing's question (BSA-T07).
//
//	clothing <ts> <YYYY-MM-DD the advice was for> <answer>
type Clothing struct {
	Time   time.Time
	Day    string // YYYY-MM-DD, the day the advice was for
	Answer string // TooWarm, Right or TooCold
}

// How a chapter or track was left, and the clothing answers.
const (
	HowEnd  = "end"  // played to its end
	HowSkip = "skip" // skipped forward
	HowBack = "back" // went back to an earlier chapter
	HowStop = "stop" // playback stopped
	HowLeft = "left" // a track: the user left the after-briefing playlist for other music (BSA-T18)

	TooWarm = "too-warm"
	Right   = "right"
	TooCold = "too-cold"
)

// Log is the briefing log as read, each kind in the order written.
type Log struct {
	Chapters []Chapter
	Tracks   []Track
	Clothing []Clothing
	Chose    []Chose
	Skipped  int            // lines skipped: bad, or a kind this companion doesn't know
	Newer    bool           // the file's format is newer than LogVersion: nothing read
	Mount    string         // the card it was read from, for a learner's own lookups
	Library  Lookup         // the sync's songs on the card, with their genres (Run's; may be nil)
	size     int            // the bytes read (Consume keeps anything after them)
	loc      *time.Location // what its times are in: Zone's, or UTC ("#TZ/UTC")
	utc      bool           // it said "#TZ/UTC"
}

// Len is how many events were read.
func (l *Log) Len() int { return len(l.Chapters) + len(l.Tracks) + len(l.Clothing) + len(l.Chose) }

// ReadLog reads the card's briefing log. No file is an empty log. Blank
// lines and comments ("#") are passed over; a line of a kind not known
// here, or one its kind can't parse, is skipped and counted. A header
// with a newer version: nothing is read (Newer), and Consume leaves it.
func ReadLog(mount string) (*Log, error) {
	b, err := os.ReadFile(filepath.Join(mount, LogPath))
	if errors.Is(err, os.ErrNotExist) {
		return &Log{Mount: mount}, nil
	}
	if err != nil {
		return nil, err
	}
	l := parseLog(b, Zone())
	l.Mount = mount
	return l, nil
}

// parseLog reads a log whose local wall-clock times are in loc.
func parseLog(b []byte, loc *time.Location) *Log {
	l := &Log{size: len(b), loc: loc}
	// only whole lines: one the player was cut off writing waits
	if i := bytes.LastIndexByte(b, '\n'); i < 0 {
		l.size = 0
		b = nil
	} else {
		l.size = i + 1
		b = b[:i+1]
	}
	for line := range bytes.Lines(b) { // the whole log's times are UTC, whichever line says so
		if strings.EqualFold(strings.TrimSpace(string(line)), LogUTC) {
			l.loc, l.utc = time.UTC, true
		}
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if v, ok := headerVersion(line); ok && v > LogVersion {
				return &Log{Newer: true, loc: loc}
			}
			continue
		}
		f := strings.Split(line, "\t")
		if !l.add(f[0], f[1:]) {
			l.Skipped++
		}
	}
	return l
}

// add parses one line's fields by its kind: false if it's not one known
// here, or its fields don't parse. Fields after the ones known are passed
// over, so a later player can add some without an older companion
// skipping the line.
func (l *Log) add(kind string, f []string) bool {
	switch kind {
	case KindChapter:
		if len(f) < 6 {
			return false
		}
		ts, ok1 := l.time(f[0])
		idx, ok2 := count(f[2])
		heard, ok3 := ms(f[3])
		length, ok4 := ms(f[4])
		if !ok1 || !ok2 || !ok3 || !ok4 || f[1] == "" || !oneOf(f[5], HowEnd, HowSkip, HowBack, HowStop) {
			return false
		}
		l.Chapters = append(l.Chapters, Chapter{ts, f[1], idx, heard, length, f[5]})
	case KindTrack:
		if len(f) < 5 {
			return false
		}
		ts, ok1 := l.time(f[0])
		played, ok2 := ms(f[2])
		length, ok3 := ms(f[3])
		if !ok1 || !ok2 || !ok3 || !strings.HasPrefix(f[1], "/") || !oneOf(f[4], HowEnd, HowSkip, HowStop, HowLeft) {
			return false
		}
		l.Tracks = append(l.Tracks, Track{ts, f[1], played, length, f[4]})
	case KindChose:
		if len(f) < 5 {
			return false
		}
		ts, ok1 := l.time(f[0])
		played, ok2 := ms(f[2])
		length, ok3 := ms(f[3])
		if !ok1 || !ok2 || !ok3 || !strings.HasPrefix(f[1], "/") || !oneOf(f[4], HowEnd, HowSkip, HowStop) {
			return false
		}
		l.Chose = append(l.Chose, Chose{ts, f[1], played, length, f[4]})
	case KindClothing:
		if len(f) < 3 {
			return false
		}
		ts, ok := l.time(f[0])
		if _, err := time.Parse("2006-01-02", f[1]); !ok || err != nil || !oneOf(f[2], TooWarm, Right, TooCold) {
			return false
		}
		l.Clothing = append(l.Clothing, Clothing{ts, f[1], f[2]})
	default:
		return false
	}
	return true
}

// time reads a time: unix-style seconds, a decimal integer after 2000,
// counting local wall-clock time in l.loc (BSA-T11). The wall clock is
// read as such and placed in the zone, so the zone's offset on that day
// counts, DST included (a time a DST change skips or repeats is one of
// its readings). Unlike the play log reader's conversion, which takes
// the offset at the seconds read as UTC, it's right in the hours either
// side of a change.
func (l *Log) time(s string) (time.Time, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 946684800 {
		return time.Time{}, false
	}
	w := time.Unix(n, 0).UTC()
	if l.loc == nil || l.loc == time.UTC {
		return w, true
	}
	return time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), 0, l.loc), true
}

// ms reads a duration in whole milliseconds
func ms(s string) (time.Duration, bool) {
	n, ok := count(s)
	return time.Duration(n) * time.Millisecond, ok
}

// count reads a decimal integer, 0 or more
func count(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

func oneOf(s string, of ...string) bool {
	for _, o := range of {
		if s == o {
			return true
		}
	}
	return false
}

// headerVersion is the version of a "# quaver briefing log N" line
func headerVersion(line string) (int, bool) {
	pre := strings.TrimSuffix(LogHeader, "1")
	if !strings.HasPrefix(line, pre) {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(line[len(pre):]))
	return v, err == nil
}

// Consume takes out of the log the lines of kinds, once what l read has
// been learned and saved: the kinds the registered learners read. Their
// lines go, bad ones too, with blank lines and comments; every other line
// read stays for a learner still to come (a kind none reads yet, or one a
// later player added), as does anything written after l was read (the
// player doesn't write while the card is mounted, but nothing is lost if
// it did). The header is put back first, and "#TZ/UTC" after it if the
// log had it. Written safely, as
// preferences.json is. A log of a newer format is left alone, and no
// kinds changes nothing.
func Consume(mount string, l *Log, kinds ...string) error {
	if l == nil || l.Newer || len(kinds) == 0 {
		return nil
	}
	path := filepath.Join(mount, LogPath)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	read, rest := b, []byte{}
	if len(b) >= l.size {
		read, rest = b[:l.size], b[l.size:]
	}
	drop := map[string]bool{}
	for _, k := range kinds {
		drop[k] = true
	}
	out := []byte(LogHeader + "\n")
	if l.utc { // the lines kept are still UTC
		out = append(out, LogUTC+"\n"...)
	}
	for line := range bytes.Lines(read) {
		t := strings.TrimRight(string(line), "\r\n")
		kind, _, _ := strings.Cut(t, "\t")
		if strings.TrimSpace(t) == "" || strings.HasPrefix(t, "#") || drop[kind] {
			continue
		}
		out = append(out, line...)
	}
	out = append(out, rest...)
	if bytes.Equal(out, b) {
		return nil
	}
	return config.WriteAtomic(path, out, 0o644)
}
