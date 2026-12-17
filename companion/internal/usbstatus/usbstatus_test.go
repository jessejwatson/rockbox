// SPDX-License-Identifier: GPL-2.0-or-later

package usbstatus

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sampleSHA256 is the sha256 of Dwight's UTL-T13 sample block, as he sent it.
const sampleSHA256 = "b292728abf1971bfc6275a3161ec3134960975f4c06ae3cf263f2daf613d1a8a"

// The block is byte for byte the firmware's sample (testdata, from
// UTL-T13): syncing, 40.00%, seq 7, 48 of 120 files, 1234567890 of
// 3086419725 bytes, an accented title with an en dash.
func TestEncodeSample(t *testing.T) {
	want, err := os.ReadFile("testdata/utl-t13-sample.bin")
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(want); hex.EncodeToString(sum[:]) != sampleSHA256 || len(want) != BlockSize {
		t.Fatal("testdata/utl-t13-sample.bin isn't Dwight's sample")
	}
	b := Block{State: Syncing, Percent: 4000, FilesDone: 48, FilesTotal: 120, BytesDone: 1234567890,
		BytesTotal: 3086419725, Title: "Sigur Rós – Hoppípolla", Message: "Syncing 48 of 120"}
	if got := b.Encode(7); !bytes.Equal(got, want) {
		t.Fatalf("encode:\n%s\nwant:\n%s", hex.Dump(got[:288]), hex.Dump(want[:288]))
	}
	back, seq, err := Decode(want)
	if err != nil || seq != 7 || back != b {
		t.Fatalf("decode: %+v %d %v", back, seq, err)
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
	w.beat = 0 // see TestWriterHeartbeat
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

// While planning, syncing or paused, the block is written again every
// Heartbeat with a new seq, though nothing changed, so the firmware never
// takes it as stale (30 s without a new seq). Done, error and none aren't.
func TestWriterHeartbeat(t *testing.T) {
	m := card(t, FileSize)
	w := Open(m)
	c := &clock{t: time.Unix(1000, 0)}
	w.now, w.after = c.now, c.after
	var seqs []uint32
	var states []State
	w.OnWrite = func(p []byte) {
		b, seq, _ := Decode(p)
		seqs, states = append(seqs, seq), append(states, b.State)
	}
	if Heartbeat > 10*time.Second || Heartbeat <= Every {
		t.Fatalf("Heartbeat %s: must be over Every and at most 10 s", Heartbeat)
	}
	w.Update(Block{State: Syncing, Percent: 100})
	c.tick(Heartbeat) // a long download: nothing new
	c.tick(Heartbeat)
	if len(seqs) != 3 || seqs[2] != 3 {
		t.Fatalf("syncing heartbeats: seqs %v", seqs)
	}
	// a write in between restarts it: the old timer does nothing
	c.t = c.t.Add(2 * time.Second)
	w.Update(Block{State: Paused, Percent: 100, Message: "Paused for firmware install"})
	c.tick(Heartbeat) // fires the old timer (written since: nothing) and the paused one's
	if len(seqs) != 5 || states[4] != Paused {
		t.Fatalf("paused heartbeat: seqs %v states %v", seqs, states)
	}
	w.Update(Block{State: Done, Percent: 10000})
	n := len(seqs)
	c.tick(Heartbeat)
	c.tick(Heartbeat)
	if len(seqs) != n {
		t.Fatalf("done was written again: seqs %v", seqs)
	}
	w.Update(Block{State: Planning})
	w.Finish(Block{State: None})
	n = len(seqs)
	c.tick(Heartbeat) // after Finish: nothing
	if len(seqs) != n {
		t.Fatal("a heartbeat after Finish")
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

// B1-T53: the kind at 276; 0 (a sync) is what a companion before it wrote.
func TestEncodeKind(t *testing.T) {
	p := Block{State: Planning, Kind: KindFirmware, Percent: 4213, Title: "Copying 412 of 980 files"}.Encode(9)
	if p[offKind] != 1 {
		t.Fatal(p[offKind])
	}
	b, seq, err := Decode(p)
	if err != nil || seq != 9 || b.Kind != KindFirmware || b.Title != "Copying 412 of 980 files" || b.Percent != 4213 {
		t.Fatalf("%+v %d %v", b, seq, err)
	}
	if q := (Block{State: Syncing}).Encode(1); q[offKind] != 0 || !bytes.Equal(q[offKind:], make([]byte, BlockSize-offKind)) {
		t.Fatal("a sync's block isn't zero from 276")
	}
}

// B1-T53: Yield stops the heartbeat and any trailing write; the next
// Update writes at once, even the same block.
func TestWriterYield(t *testing.T) {
	m := card(t, FileSize)
	w := Open(m)
	c := &clock{t: time.Unix(1000, 0)}
	w.now, w.after = c.now, c.after
	var seqs []uint32
	w.OnWrite = func(p []byte) { _, seq, _ := Decode(p); seqs = append(seqs, seq) }
	paused := Block{State: Paused, Message: "Paused for firmware update"}
	w.Update(paused)
	w.Update(Block{State: Paused, Message: "Paused for firmware update", Percent: 1}) // trailing
	w.Yield()
	c.tick(Heartbeat)
	c.tick(Heartbeat)
	if len(seqs) != 1 {
		t.Fatalf("written after Yield: seqs %v", seqs)
	}
	w.Update(paused) // the same block as the last: written at once all the same
	if len(seqs) != 2 {
		t.Fatalf("not written after Yield: seqs %v", seqs)
	}
	c.tick(Heartbeat) // and the heartbeat is back
	if len(seqs) != 3 {
		t.Fatalf("no heartbeat after the Update: seqs %v", seqs)
	}
	w.Finish(Block{State: None})
	(*Writer)(nil).Yield()
}

// The next briefing (DB-T09): seconds from each write, so the player needs
// no clock.
func TestNextBriefing(t *testing.T) {
	for d, want := range map[time.Duration]uint32{0: 0, NoNext: 0xffffffff, time.Millisecond: 1, 90 * time.Minute: 5400,
		30 * 24 * time.Hour: 2592000, 31 * 24 * time.Hour: 0xffffffff} {
		p := Block{State: Done, Next: d}.Encode(1)
		if got := binary.LittleEndian.Uint32(p[280:]); got != want {
			t.Errorf("%v: %d, want %d", d, got, want)
		}
	}
	if b, _, _ := Decode(Block{Next: NoNext}.Encode(1)); b.Next != NoNext {
		t.Error(b.Next)
	}

	defer func() { NextBriefing = nil }()
	m := card(t, FileSize)
	w := Open(m)
	c := &clock{t: time.Unix(1000, 0)}
	w.now, w.after = c.now, c.after
	var got []time.Duration
	w.OnWrite = func(p []byte) { b, _, _ := Decode(p); got = append(got, b.Next) }
	w.Update(Block{State: Planning}) // no schedule in this version
	at := time.Unix(1000, 0).Add(2 * time.Hour)
	NextBriefing = func(time.Time) time.Time { return at }
	w.Update(Block{State: Syncing})
	c.tick(time.Minute)
	w.Update(Block{State: Paused})
	at = time.Time{} // turned off
	w.Finish(Block{State: Done})
	if len(got) < 4 || got[0] != 0 || got[1] != 2*time.Hour || got[len(got)-2] != 2*time.Hour-time.Minute || got[len(got)-1] != NoNext {
		t.Fatal(got)
	}
}
