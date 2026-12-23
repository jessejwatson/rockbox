// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// inZone reads logs in the zone named until the test ends (BSA-T11).
func inZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	old := Zone
	Zone = func() *time.Location { return loc }
	t.Cleanup(func() { Zone = old })
	return loc
}

// wall is local wall-clock time as the player writes it: unix-style
// seconds of the clock's reading, with no zone.
func wall(y int, mo time.Month, d, h, mi, sec int) string {
	return strconv.FormatInt(time.Date(y, mo, d, h, mi, sec, 0, time.UTC).Unix(), 10)
}

func writeLog(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, LogPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadLogMissingIsEmpty(t *testing.T) {
	l, err := ReadLog(t.TempDir())
	if err != nil || l.Len() != 0 || l.Skipped != 0 || l.Newer {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestReadLogSkipsBadAndUnknownLines(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, LogHeader+"\n"+
		"\n"+
		"# a comment\n"+
		"weather\tsunny\n"+ // a kind nobody knows
		"chapter\n"+ // no fields
		"not a line at all\n")
	l, err := ReadLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != 0 || l.Skipped != 3 {
		t.Errorf("entries %d, skipped %d; want none, 3", l.Len(), l.Skipped)
	}
}

func TestReadLogNewerFormatReadsNothing(t *testing.T) {
	dir := t.TempDir()
	path := writeLog(t, dir, "# quaver briefing log 2\nchapter\tx\n")
	l, err := ReadLog(dir)
	if err != nil || !l.Newer || l.Len() != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	if err := Consume(dir, l, KindChapter); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "# quaver briefing log 2\nchapter\tx\n" {
		t.Errorf("a newer log was emptied: %q", b)
	}
}

func TestConsumeTakesOnlyTheKindsLearned(t *testing.T) {
	dir := t.TempDir()
	clothing := "clothing\t1766520100\t2026-12-23\ttoo-cold\n"
	path := writeLog(t, dir, LogHeader+"\n# a comment\n\n"+trackLine+chapterLine+"track\tbad\n"+"weather\tsunny\n"+clothing+trackLine)
	l, _ := ReadLog(dir)
	if l.Mount != dir {
		t.Errorf("mount %q", l.Mount)
	}
	if err := Consume(dir, l); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), trackLine) {
		t.Error("no kinds given: the log changed")
	}
	if err := Consume(dir, l, KindTrack, KindClothing); err != nil {
		t.Fatal(err)
	}
	// tracks (the bad one too) and clothing go; chapter and the unknown stay
	if b, _ := os.ReadFile(path); string(b) != LogHeader+"\n"+chapterLine+"weather\tsunny\n" {
		t.Errorf("after Consume: %q", b)
	}
	if err := Consume(t.TempDir(), l, KindTrack); err != nil {
		t.Errorf("no log to consume: %v", err)
	}
}

func TestConsumeKeepsWhatCameAfter(t *testing.T) {
	dir := t.TempDir()
	read := LogHeader + "\n" + trackLine
	path := writeLog(t, dir, read+"track\t17664") // a line being written
	l, _ := ReadLog(dir)
	// written after the read: the rest of that line, and another
	later := "track\t1766437999\t/Music/b.flac\t1\t2\tend\n"
	os.WriteFile(path, []byte(read+later+chapterLine), 0o644)
	if err := Consume(dir, l, KindTrack, KindChapter); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != LogHeader+"\n"+later+chapterLine {
		t.Errorf("after Consume: %q", b)
	}
}

// the player's cut leaves no header: Consume puts it back
func TestConsumeAfterACut(t *testing.T) {
	dir := t.TempDir()
	path := writeLog(t, dir, chapterLine+trackLine)
	l, _ := ReadLog(dir)
	if err := Consume(dir, l, KindTrack); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != LogHeader+"\n"+chapterLine {
		t.Errorf("after Consume: %q", b)
	}
}

// BSA-T04's lines, as the player writes them, and bad ones of each kind
func TestReadLogAllKinds(t *testing.T) {
	syd := inZone(t, "Australia/Sydney")
	dir := t.TempDir()
	writeLog(t, dir, LogHeader+"\n"+
		"chapter\t1766436612\t2026-12-23 Daily Briefing.mp3\t4\t2310\t41870\tskip\n"+
		"track\t1766437020\t/Music/Big Thief/Dragon New Warm Mountain/03 Change.flac\t213400\t213900\tend\n"+
		"clothing\t1766520100\t2026-12-23\ttoo-cold\n"+
		"chapter\t1766436700\t2026-12-23 Daily Briefing.mp3\t5\t0\t30000\tback\tlater-field\r\n"+ // CRLF, a field added later
		// bad: each skipped
		"chapter\t1766436612\t2026-12-23 Daily Briefing.mp3\t4\t2310\t41870\n"+ // too few
		"chapter\tyesterday\tx.mp3\t4\t2310\t41870\tskip\n"+ // time
		"chapter\t1766436612\t\t4\t2310\t41870\tskip\n"+ // no episode
		"chapter\t1766436612\tx.mp3\t-1\t2310\t41870\tskip\n"+ // index
		"chapter\t1766436612\tx.mp3\t4\t2.5\t41870\tskip\n"+ // ms
		"chapter\t1766436612\tx.mp3\t4\t2310\t41870\tpause\n"+ // how
		"chapter 1766436612 x.mp3 4 2310 41870 skip\n"+ // spaces, not tabs
		"track\t1766437020\tMusic/x.flac\t1\t2\tend\n"+ // not from the root
		"track\t1766437020\t/Music/x.flac\t1\t2\tback\n"+ // back isn't a track's
		"track\t0\t/Music/x.flac\t1\t2\tend\n"+ // before 2000
		"clothing\t1766520100\t23/12/2026\ttoo-cold\n"+ // date
		"clothing\t1766520100\t2026-12-23\tfreezing\n"+ // answer
		"clothing\t1766520100\t2026-12-23\n") // too few
	l, err := ReadLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	if l.Skipped != 13 || l.Len() != 4 {
		t.Fatalf("read %d, skipped %d; want 4, 13", l.Len(), l.Skipped)
	}
	c := l.Chapters[0]
	// 1766436612 is the clock reading 2025-12-22 20:50:12, in Sydney's summer time
	if !c.Time.Equal(time.Date(2025, 12, 22, 20, 50, 12, 0, syd)) || c.Time.Location() != syd || c.Episode != "2026-12-23 Daily Briefing.mp3" ||
		c.Index != 4 || c.Listened != 2310*time.Millisecond || c.Length != 41870*time.Millisecond || c.How != HowSkip {
		t.Errorf("chapter %+v", c)
	}
	if c := l.Chapters[1]; c.Index != 5 || c.How != HowBack || c.Listened != 0 {
		t.Errorf("second chapter %+v", c)
	}
	tr := l.Tracks[0]
	if tr.Path != "/Music/Big Thief/Dragon New Warm Mountain/03 Change.flac" || tr.Played != 213400*time.Millisecond ||
		tr.Length != 213900*time.Millisecond || tr.How != HowEnd || !tr.Time.Equal(time.Date(2025, 12, 22, 20, 57, 0, 0, syd)) {
		t.Errorf("track %+v", tr)
	}
	if cl := l.Clothing[0]; cl.Day != "2026-12-23" || cl.Answer != TooCold || !cl.Time.Equal(time.Date(2025, 12, 23, 20, 1, 40, 0, syd)) {
		t.Errorf("clothing %+v", cl)
	}
}

// the player drops the oldest half past 64 KiB: the file may then start
// without its header
func TestReadLogAfterACut(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, "track\t1766437020\t/Music/a.flac\t1000\t2000\tskip\n"+
		"clothing\t1766520100\t2026-12-23\tright\n")
	l, err := ReadLog(dir)
	if err != nil || len(l.Tracks) != 1 || len(l.Clothing) != 1 || l.Skipped != 0 {
		t.Fatalf("%+v %v", l, err)
	}
}

// TestReadLogLocalTime: the log's times are the player's clock, local
// wall-clock time with no zone (BSA-T11), read in the computer's zone with
// its offset on the day: either side of both DST changes, and in a zone
// behind UTC.
func TestReadLogLocalTime(t *testing.T) {
	cases := []struct {
		zone string
		at   [6]int // the clock's reading: y, m, d, h, min, s
		utc  string // the instant, RFC 3339 in UTC
	}{
		{"Australia/Sydney", [6]int{2026, 12, 23, 6, 30, 0}, "2026-12-22T19:30:00Z"}, // summer, +11
		{"Australia/Sydney", [6]int{2026, 6, 23, 6, 30, 0}, "2026-06-22T20:30:00Z"},  // winter, +10
		// 2026-10-04: 2am becomes 3am
		{"Australia/Sydney", [6]int{2026, 10, 4, 1, 30, 0}, "2026-10-03T15:30:00Z"}, // before, +10
		{"Australia/Sydney", [6]int{2026, 10, 4, 3, 30, 0}, "2026-10-03T16:30:00Z"}, // after, +11: an hour later, two by the clock
		{"Australia/Sydney", [6]int{2026, 10, 4, 10, 0, 0}, "2026-10-03T23:00:00Z"}, // the morning after, +11 (offset at the seconds read as UTC is +11 too)
		// 2026-04-05: 3am becomes 2am
		{"Australia/Sydney", [6]int{2026, 4, 5, 1, 30, 0}, "2026-04-04T14:30:00Z"}, // before, +11
		{"Australia/Sydney", [6]int{2026, 4, 5, 3, 30, 0}, "2026-04-04T17:30:00Z"}, // after, +10
		{"Australia/Sydney", [6]int{2026, 4, 5, 9, 0, 0}, "2026-04-04T23:00:00Z"},  // +10 (scrobble.Time's offset here would be +10 too)
		{"Australia/Sydney", [6]int{2026, 4, 4, 20, 0, 0}, "2026-04-04T09:00:00Z"}, // the evening before, still +11 (scrobble.Time would say +10)
		// behind UTC, across its own change (2026-03-08: 2am becomes 3am)
		{"America/New_York", [6]int{2026, 3, 7, 22, 0, 0}, "2026-03-08T03:00:00Z"}, // -5
		{"America/New_York", [6]int{2026, 3, 8, 9, 0, 0}, "2026-03-08T13:00:00Z"},  // -4
		{"UTC", [6]int{2026, 12, 23, 6, 30, 0}, "2026-12-23T06:30:00Z"},
	}
	for _, c := range cases {
		loc := inZone(t, c.zone)
		dir := t.TempDir()
		ts := wall(c.at[0], time.Month(c.at[1]), c.at[2], c.at[3], c.at[4], c.at[5])
		writeLog(t, dir, LogHeader+"\nclothing\t"+ts+"\t2026-12-23\tright\n")
		l, err := ReadLog(dir)
		if err != nil || len(l.Clothing) != 1 {
			t.Fatalf("%v %+v", err, l)
		}
		got := l.Clothing[0].Time
		if got.UTC().Format(time.RFC3339) != c.utc || got.Location() != loc {
			t.Errorf("%s %v: %s (%s), want %s", c.zone, c.at, got.UTC().Format(time.RFC3339), got, c.utc)
		}
		// as the clock read
		if got.Hour() != c.at[3] || got.Minute() != c.at[4] || got.Day() != c.at[2] {
			t.Errorf("%s %v: reads %s", c.zone, c.at, got)
		}
	}
}

// TestReadLogUTCHeader: a "#TZ/UTC" line, as in the play log, says the
// times are UTC, wherever it is in the file and in any case.
func TestReadLogUTCHeader(t *testing.T) {
	inZone(t, "Australia/Sydney")
	for _, body := range []string{
		LogHeader + "\n#TZ/UTC\nchapter\t1766436612\tx.mp3\t0\t1\t2\tend\n",
		LogHeader + "\nchapter\t1766436612\tx.mp3\t0\t1\t2\tend\n#tz/utc\r\n",
	} {
		dir := t.TempDir()
		writeLog(t, dir, body)
		l, err := ReadLog(dir)
		if err != nil || len(l.Chapters) != 1 {
			t.Fatalf("%v %+v", err, l)
		}
		if c := l.Chapters[0].Time; !c.Equal(time.Unix(1766436612, 0)) || c.Location() != time.UTC {
			t.Errorf("%q: %s, want UTC", body, c)
		}
	}
}

// Consume keeps "#TZ/UTC" when the lines it keeps need it.
func TestConsumeKeepsUTC(t *testing.T) {
	inZone(t, "Australia/Sydney")
	dir := t.TempDir()
	path := writeLog(t, dir, LogHeader+"\n#TZ/UTC\nchapter\t1766436612\tx.mp3\t0\t1\t2\tend\ntrack\t1766437020\t/Music/a.flac\t1\t2\tend\n")
	l, _ := ReadLog(dir)
	if err := Consume(dir, l, KindChapter); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if want := LogHeader + "\n#TZ/UTC\ntrack\t1766437020\t/Music/a.flac\t1\t2\tend\n"; string(b) != want {
		t.Errorf("%q, want %q", b, want)
	}
	if l, _ := ReadLog(dir); len(l.Tracks) != 1 || l.Tracks[0].Time.Location() != time.UTC {
		t.Errorf("after: %+v", l.Tracks)
	}
}

// BSA-T18: a track line left for other music, and the chose kind.
func TestReadLogLeftAndChose(t *testing.T) {
	inZone(t, "UTC")
	dir := t.TempDir()
	writeLog(t, dir, LogHeader+"\n"+
		"track\t1766437020\t/Music/a.flac\t41000\t213900\tleft\n"+
		"chose\t1766437100\t/Music/NF/S/01.flac\t95000\t240000\tend\textra\n"+
		"chose\t1766437400\t/Music/b.flac\t5000\t240000\tskip\n"+
		// bad: each skipped
		"chose\t1766437400\tMusic/b.flac\t5000\t240000\tskip\n"+ // not from the root
		"chose\t1766437400\t/Music/b.flac\t5000\t240000\tleft\n"+ // left isn't a choice's
		"chose\t1766437400\t/Music/b.flac\t5000\t240000\n") // too few
	l, err := ReadLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != 3 || l.Skipped != 3 || len(l.Chose) != 2 {
		t.Fatalf("read %d (%d chose), skipped %d; want 3 (2), 3", l.Len(), len(l.Chose), l.Skipped)
	}
	if tr := l.Tracks[0]; tr.How != HowLeft || tr.Played != 41*time.Second {
		t.Errorf("track %+v", tr)
	}
	if c := l.Chose[0]; c.Path != "/Music/NF/S/01.flac" || c.Played != 95*time.Second || c.Length != 4*time.Minute ||
		c.How != HowEnd || c.Time.Unix() != 1766437100 {
		t.Errorf("chose %+v", c)
	}
}
