// SPDX-License-Identifier: GPL-2.0-or-later

package usbstatus

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// golden is a block built by hand from the layout, field by field, not with
// Encode. Compare with Dwight's sample once it's shared (UTL-T13).
func golden(t *testing.T) []byte {
	t.Helper()
	h := strings.Join([]string{
		"51565553",         // 0 magic "QVUS"
		"01",               // 4 version 1
		"02",               // 5 state: syncing
		"9a10",             // 6 percent 42.50% = 4250
		"04030201",         // 8 seq 0x01020304
		"11000000",         // 12 files done 17
		"28000000",         // 16 files total 40
		"8967452301000000", // 20 bytes done 0x0123456789
		"000000000a000000", // 28 bytes total 0x0a00000000
	}, "")
	head, err := hex.DecodeString(h)
	if err != nil {
		t.Fatal(err)
	}
	if len(head) != 36 {
		t.Fatalf("header %d bytes", len(head))
	}
	b := make([]byte, 512)
	copy(b, head)
	// 36 title: "Sigur Rós – Hoppípolla" (ó c3b3, – e28093, í c3ad)
	title, _ := hex.DecodeString("53696775722052c3b373" + "20e2809320" + "486f7070c3ad706f6c6c61")
	copy(b[36:], title)
	copy(b[156:], "Downloading") // 156 message
	return b
}

func TestEncodeGolden(t *testing.T) {
	b := Block{State: Syncing, Percent: 4250, FilesDone: 17, FilesTotal: 40, BytesDone: 0x0123456789,
		BytesTotal: 0x0a00000000, Title: "Sigur Rós – Hoppípolla", Message: "Downloading"}
	got, want := b.Encode(0x01020304), golden(t)
	if !bytes.Equal(got, want) {
		t.Fatalf("encode:\n%s\nwant:\n%s", hex.Dump(got[:288]), hex.Dump(want[:288]))
	}
	back, seq, err := Decode(got)
	if err != nil || seq != 0x01020304 || back != b {
		t.Fatalf("decode: %+v %x %v", back, seq, err)
	}
}

func TestEncodeLimits(t *testing.T) {
	long := strings.Repeat("é", 70) // 140 bytes: cut to 118, not mid-character
	b := Block{State: Done, Percent: 12345, Title: long, Message: strings.Repeat("x", 300) + "\x00"}.Encode(1)
	if p := uint16(b[6]) | uint16(b[7])<<8; p != 10000 {
		t.Fatalf("percent %d", p)
	}
	title := string(bytes.TrimRight(b[36:156], "\x00"))
	if title != strings.Repeat("é", 59) {
		t.Fatalf("title %d bytes: %q", len(title), title)
	}
	if b[36+119] != 0 || b[156+119] != 0 {
		t.Fatal("a text field fills all 120 bytes: no NUL")
	}
	if msg := string(bytes.TrimRight(b[156:276], "\x00")); msg != strings.Repeat("x", 119) {
		t.Fatalf("message %d bytes", len(msg))
	}
	for i, x := range b[276:] {
		if x != 0 {
			t.Fatalf("byte %d isn't zero", 276+i)
		}
	}
	if got := Text("a\x00b\xffc"); got != "ab�c" {
		t.Fatalf("text %q", got)
	}
}

// card makes a card with a status file of size n (filled with 0xee, as if
// the firmware had used the rest); n < 0: none.
func card(t *testing.T, n int) string {
	t.Helper()
	m := t.TempDir()
	if n >= 0 {
		os.MkdirAll(filepath.Join(m, ".quaver"), 0o755)
		if err := os.WriteFile(Path(m), bytes.Repeat([]byte{0xee}, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func TestOpenLeavesOtherFilesAlone(t *testing.T) {
	if Open(card(t, -1)) != nil {
		t.Fatal("opened a missing file")
	}
	if _, err := os.Stat(Path(card(t, -1))); !os.IsNotExist(err) {
		t.Fatal("created the file")
	}
	for _, n := range []int{0, 512, 4095, 4097, 8192} {
		m := card(t, n)
		old := time.Now().Add(-time.Hour)
		os.Chtimes(Path(m), old, old)
		w := Open(m)
		w.Update(Block{State: Syncing})
		w.Finish(Block{State: Done})
		if w != nil {
			t.Fatalf("opened a %d-byte file", n)
		}
		fi, err := os.Stat(Path(m))
		b, _ := os.ReadFile(Path(m))
		if err != nil || fi.Size() != int64(n) || !fi.ModTime().Equal(old) || !bytes.Equal(b, bytes.Repeat([]byte{0xee}, n)) {
			t.Fatalf("a %d-byte file was changed: %v", n, err)
		}
	}
	m := t.TempDir()
	os.MkdirAll(Path(m), 0o755) // a folder of that name
	if Open(m) != nil {
		t.Fatal("opened a folder")
	}
}

// clock drives a Writer's throttle by hand.
type clock struct {
	t     time.Time
	fired []func()
}

func (c *clock) now() time.Time                  { return c.t }
func (c *clock) after(d time.Duration, f func()) { c.fired = append(c.fired, f) }
func (c *clock) tick(d time.Duration) {
	c.t = c.t.Add(d)
	fs := c.fired
	c.fired = nil
	for _, f := range fs {
		f()
	}
}

func TestWriterThrottle(t *testing.T) {
	m := card(t, FileSize)
	w := Open(m)
	if w == nil {
		t.Fatal("not opened")
	}
	c := &clock{t: time.Unix(1000, 0)}
	w.now, w.after = c.now, c.after
	var wrote []Block
	var seqs []uint32
	w.OnWrite = func(p []byte) {
		b, seq, err := Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		wrote, seqs = append(wrote, b), append(seqs, seq)
	}
	w.Update(Block{State: Planning, Message: "Planning"}) // first: at once
	w.Update(Block{State: Syncing, Percent: 100})         // a new state: at once
	w.Update(Block{State: Syncing, Percent: 200})         // under a second: later
	w.Update(Block{State: Syncing, Percent: 300})         // replaces it
	if len(wrote) != 2 || len(c.fired) != 1 {
		t.Fatalf("%d writes, %d timers", len(wrote), len(c.fired))
	}
	c.tick(time.Second) // the latest only
	if len(wrote) != 3 || wrote[2].Percent != 300 {
		t.Fatalf("trailing write: %+v", wrote)
	}
	w.Update(Block{State: Syncing, Percent: 300}) // unchanged: not written
	c.tick(2 * time.Second)
	w.Update(Block{State: Syncing, Percent: 400}) // a second on: at once
	w.Update(Block{State: Paused, Percent: 400, Message: "Paused"})
	w.Finish(Block{State: Done, Percent: 10000})
	w.Update(Block{State: Syncing}) // after Finish: nothing
	c.tick(time.Second)
	want := []uint16{0, 100, 300, 400, 400, 10000}
	if len(wrote) != len(want) {
		t.Fatalf("%d writes: %+v", len(wrote), wrote)
	}
	for i, b := range wrote {
		if b.Percent != want[i] || seqs[i] != uint32(i+1) {
			t.Fatalf("write %d: %+v seq %d", i, b, seqs[i])
		}
	}
	// only the block at 0 changed: the file is 4096 bytes, the rest as it was
	b, _ := os.ReadFile(Path(m))
	if len(b) != FileSize || !bytes.Equal(b[BlockSize:], bytes.Repeat([]byte{0xee}, FileSize-BlockSize)) {
		t.Fatal("bytes past the block changed")
	}
	if got, seq, _ := Decode(b); got.State != Done || seq != 6 {
		t.Fatalf("on the card: %+v seq %d", got, seq)
	}
	// the next sync carries on from seq 6
	w = Open(m)
	w.Finish(Block{State: None})
	if _, seq, _ := Decode(mustRead(t, m)); seq != 7 {
		t.Fatalf("next sync's seq %d", seq)
	}
}

func mustRead(t *testing.T, m string) []byte {
	b, err := os.ReadFile(Path(m))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A removed card (writes fail): no more writes, no panic.
func TestWriterCardGone(t *testing.T) {
	m := card(t, FileSize)
	w := Open(m)
	w.f.Close() // as if the card went
	w.Update(Block{State: Syncing})
	w.Update(Block{State: Done})
	w.Finish(Block{State: Done})
	if !w.closed {
		t.Fatal("still writing after a failed write")
	}
}
