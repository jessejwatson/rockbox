// SPDX-License-Identifier: GPL-2.0-or-later

package usbstatus

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

// logTo is a logger into b, as quaver.log has it (text, Info and up).
func logTo(b *bytes.Buffer) *slog.Logger { return slog.New(slog.NewTextHandler(b, nil)) }

func lines(b *bytes.Buffer, msg string) []string {
	var out []string
	for _, l := range strings.Split(b.String(), "\n") {
		if strings.Contains(l, `msg="`+msg+`"`) {
			out = append(out, l)
		}
	}
	return out
}

// B1-T19: once a sync, the log says whether the block was found, its size,
// and why it was skipped: missing, not a file, the wrong size, an open
// error (with the errno).
func TestOpenLogSkipReasons(t *testing.T) {
	folder := t.TempDir()
	os.MkdirAll(Path(folder), 0o755)
	locked := card(t, FileSize)
	os.Chmod(Path(locked), 0o444) // can't be opened for writing
	cases := []struct {
		name  string
		mount string
		want  error
		found string
		size  string
		why   string
	}{
		{"missing", card(t, -1), ErrMissing, "found=false", "size=-1", "no status file"},
		{"a folder", folder, ErrNotFile, "found=true", "", "not a regular file"},
		{"older firmware", card(t, 512), ErrWrongSize, "found=true", "size=512", "not 4096 bytes"},
		{"empty", card(t, 0), ErrWrongSize, "found=true", "size=0", "not 4096 bytes"},
	}
	if os.Getuid() != 0 { // root opens it anyway
		cases = append(cases, struct {
			name, mount string
			want        error
			found       string
			size        string
			why         string
		}{"open error", locked, nil, "found=true", "size=4096", "can't open it: open " + Path(locked) + ": permission denied (errno 13)"})
	}
	for _, c := range cases {
		var b bytes.Buffer
		w, err := OpenLog(c.mount, logTo(&b))
		if w != nil || err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Fatalf("%s: %v %v", c.name, w, err)
		}
		l := lines(&b, "usb status: block skipped")
		if len(l) != 1 || !strings.Contains(l[0], "path="+Path(c.mount)) || !strings.Contains(l[0], c.found) ||
			!strings.Contains(l[0], c.size) || !strings.Contains(l[0], c.why) {
			t.Fatalf("%s: log:\n%s", c.name, b.String())
		}
		if strings.Count(b.String(), "\n") != 1 {
			t.Fatalf("%s: more than one line:\n%s", c.name, b.String())
		}
	}

	// found: one line, with the seq already on the card
	m := card(t, FileSize)
	os.WriteFile(Path(m), append(Block{State: Done}.Encode(41), make([]byte, FileSize-BlockSize)...), 0o644)
	var b bytes.Buffer
	w, err := OpenLog(m, logTo(&b))
	if w == nil || err != nil {
		t.Fatal(err)
	}
	defer w.Finish(Block{})
	l := lines(&b, "usb status: block found")
	if len(l) != 1 || !strings.Contains(l[0], "found=true") || !strings.Contains(l[0], "size=4096") ||
		!strings.Contains(l[0], "seq=41") || !strings.Contains(l[0], "state_on_card=done") {
		t.Fatalf("log:\n%s", b.String())
	}
}

// Each change of state is logged with its seq and percent; while the
// writes go on, one line a minute, not one a write; and the close.
func TestWriterLogsStatesAndAMinuteLine(t *testing.T) {
	var b bytes.Buffer
	w, _ := OpenLog(card(t, FileSize), logTo(&b))
	c := &clock{t: time.Unix(1000, 0)}
	w.now, w.after = c.now, c.after
	w.beat = 0
	w.Update(Block{State: Planning, Message: "Planning"})
	w.Update(Block{State: Syncing, Percent: 1234, FilesDone: 1, FilesTotal: 10})
	for i := 0; i < 150; i++ { // two and a half minutes of writes, one a second
		c.tick(time.Second)
		w.Update(Block{State: Syncing, Percent: uint16(1300 + i), FilesDone: uint32(2 + i/20), FilesTotal: 10})
	}
	w.Update(Block{State: Paused, Percent: 1500, Message: "Paused"})
	w.Finish(Block{State: Done, Percent: 10000, Message: "Done"})

	states := lines(&b, "usb status: state")
	want := []string{"state=planning seq=1 percent=0 ", "state=syncing seq=2 percent=12.34 files_done=1 files_total=10",
		"state=paused seq=153 percent=15 ", "state=done seq=154 percent=100 "}
	if len(states) != len(want) {
		t.Fatalf("state lines:\n%s", b.String())
	}
	for i, s := range want {
		if !strings.Contains(states[i], s) {
			t.Fatalf("state line %d: %s, want %q", i, states[i], s)
		}
	}
	beats := lines(&b, "usb status: writing")
	if len(beats) != 2 || !strings.Contains(beats[0], "seq=62 ") || !strings.Contains(beats[0], "writes=60") ||
		!strings.Contains(beats[0], "files_done=4 files_total=10") {
		t.Fatalf("minute lines (want 2, at seq 62 and 122):\n%s", strings.Join(beats, "\n"))
	}
	if cl := lines(&b, "usb status: closed"); len(cl) != 1 || !strings.Contains(cl[0], "seq=154") || !strings.Contains(cl[0], "writes=154") {
		t.Fatalf("close line:\n%s", b.String())
	}
}

// A write or flush that fails is logged with the call and the errno, and
// nothing is written after it.
func TestWriterLogsWriteErrors(t *testing.T) {
	var b bytes.Buffer
	m := card(t, FileSize)
	w, _ := OpenLog(m, logTo(&b))
	ro, err := os.Open(Path(m)) // read-only: pwrite fails with EBADF
	if err != nil {
		t.Fatal(err)
	}
	w.f.Close()
	w.f = ro
	w.Update(Block{State: Syncing})
	w.Update(Block{State: Done})
	l := lines(&b, "usb status: write failed, no more writes this sync")
	if len(l) != 1 || !strings.Contains(l[0], "op=pwrite") || !strings.Contains(l[0], "seq=1") ||
		!strings.Contains(l[0], "(errno 9)") {
		t.Fatalf("log:\n%s", b.String())
	}
	if len(lines(&b, "usb status: state")) != 0 {
		t.Fatalf("a failed write logged as a state:\n%s", b.String())
	}
}

// Read decodes the block on a card or in a file of its own (Dwight's
// sample), and says why there's none.
func TestRead(t *testing.T) {
	b, seq, raw, err := Read("testdata/utl-t13-sample.bin")
	if err != nil || seq != 7 || b.State != Syncing || b.Percent != 4000 || b.Title != "Sigur Rós – Hoppípolla" || string(raw[:4]) != "QVUS" {
		t.Fatalf("sample: %+v %d %v", b, seq, err)
	}
	if _, _, _, err := Read(Path(card(t, -1))); !errors.Is(err, ErrMissing) {
		t.Fatalf("missing: %v", err)
	}
	if _, _, _, err := Read(Path(card(t, 100))); !errors.Is(err, ErrWrongSize) {
		t.Fatalf("wrong size: %v", err)
	}
	if _, _, raw, err := Read(Path(card(t, FileSize))); !errors.Is(err, ErrNotBlock) || raw[0] != 0xee {
		t.Fatalf("not a block: %v", err)
	}
	if State(9).String() != "unknown (9)" || Error.String() != "error" {
		t.Fatal("state names")
	}
}
