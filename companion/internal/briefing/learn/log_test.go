// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
	if !c.Time.Equal(time.Unix(1766436612, 0)) || c.Time.Location() != time.UTC || c.Episode != "2026-12-23 Daily Briefing.mp3" ||
		c.Index != 4 || c.Listened != 2310*time.Millisecond || c.Length != 41870*time.Millisecond || c.How != HowSkip {
		t.Errorf("chapter %+v", c)
	}
	if c := l.Chapters[1]; c.Index != 5 || c.How != HowBack || c.Listened != 0 {
		t.Errorf("second chapter %+v", c)
	}
	tr := l.Tracks[0]
	if tr.Path != "/Music/Big Thief/Dragon New Warm Mountain/03 Change.flac" || tr.Played != 213400*time.Millisecond ||
		tr.Length != 213900*time.Millisecond || tr.How != HowEnd || tr.Time.Unix() != 1766437020 {
		t.Errorf("track %+v", tr)
	}
	if cl := l.Clothing[0]; cl.Day != "2026-12-23" || cl.Answer != TooCold || cl.Time.Unix() != 1766520100 {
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
