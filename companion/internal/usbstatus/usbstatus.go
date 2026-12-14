// SPDX-License-Identifier: GPL-2.0-or-later

// Package usbstatus writes a sync's progress to the H2's USB status block
// (B1-T16), so the player's USB screen (UTL-T13) can show it while the card
// is mounted on a computer.
//
// The firmware creates /.quaver/usb-status.bin, exactly 4096 bytes, and
// reads its first sector raw. The companion only ever overwrites the
// 512-byte block at offset 0, in one pwrite, and flushes it to the card:
// it never creates, truncates, resizes or deletes the file. A card without
// the file, or with one of another size (older firmware), is left alone.
//
// Block layout (little-endian):
//
//	0   [4]byte   magic "QVUS"
//	4   u8        version (1)
//	5   u8        state (State)
//	6   u16       percent ×100 (0..10000)
//	8   u32       seq: one more on every write
//	12  u32       files done
//	16  u32       files total
//	20  u64       bytes done
//	28  u64       bytes total
//	36  [120]byte title: the current song, "Artist – Title", UTF-8, NUL-padded
//	156 [120]byte message, UTF-8, NUL-padded
//	276 ...       zero
package usbstatus

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"time"
	"unicode/utf8"
)

// FileSize is the size of the file the firmware creates.
const FileSize = 4096

// BlockSize is the block the companion writes, at offset 0.
const BlockSize = 512

// Version is the layout version.
const Version = 1

// TextMax is the most bytes of a title or message: 119 of the 120, so the
// text always ends in a NUL.
const TextMax = 119

// Field offsets.
const (
	offMagic      = 0
	offVersion    = 4
	offState      = 5
	offPercent    = 6
	offSeq        = 8
	offFilesDone  = 12
	offFilesTotal = 16
	offBytesDone  = 20
	offBytesTotal = 28
	offTitle      = 36
	offMessage    = 156
	textField     = 120
)

var magic = []byte("QVUS")

// State is what the sync is doing.
type State uint8

const (
	None     State = 0 // no sync (one that was stopped or cancelled)
	Planning State = 1
	Syncing  State = 2
	Paused   State = 3
	Done     State = 4
	Error    State = 5
)

// Block is what the screen shows.
type Block struct {
	State      State
	Percent    uint16 // ×100: 0..10000
	FilesDone  uint32
	FilesTotal uint32
	BytesDone  uint64
	BytesTotal uint64
	Title      string // the current song, "Artist – Title"
	Message    string
}

// Encode is the block with seq, byte for byte. Text longer than TextMax
// bytes is cut on a character boundary; a percent over 10000 is 10000.
func (b Block) Encode(seq uint32) []byte {
	out := make([]byte, BlockSize)
	le := binary.LittleEndian
	copy(out[offMagic:], magic)
	out[offVersion] = Version
	out[offState] = byte(b.State)
	le.PutUint16(out[offPercent:], min(b.Percent, 10000))
	le.PutUint32(out[offSeq:], seq)
	le.PutUint32(out[offFilesDone:], b.FilesDone)
	le.PutUint32(out[offFilesTotal:], b.FilesTotal)
	le.PutUint64(out[offBytesDone:], b.BytesDone)
	le.PutUint64(out[offBytesTotal:], b.BytesTotal)
	copy(out[offTitle:offTitle+textField], Text(b.Title))
	copy(out[offMessage:offMessage+textField], Text(b.Message))
	return out
}

// ErrNotBlock is a block without the magic or of another version.
var ErrNotBlock = errors.New("usbstatus: not a status block")

// Decode reads a block (for tests, and the seq already on the card).
func Decode(p []byte) (b Block, seq uint32, err error) {
	if len(p) < BlockSize || !bytes.Equal(p[:4], magic) || p[offVersion] != Version {
		return Block{}, 0, ErrNotBlock
	}
	le := binary.LittleEndian
	text := func(off int) string { return string(bytes.TrimRight(p[off:off+textField], "\x00")) }
	return Block{State: State(p[offState]), Percent: le.Uint16(p[offPercent:]),
		FilesDone: le.Uint32(p[offFilesDone:]), FilesTotal: le.Uint32(p[offFilesTotal:]),
		BytesDone: le.Uint64(p[offBytesDone:]), BytesTotal: le.Uint64(p[offBytesTotal:]),
		Title: text(offTitle), Message: text(offMessage)}, le.Uint32(p[offSeq:]), nil
}

// Text is s as it goes in a text field: valid UTF-8 without NULs, at most
// TextMax bytes, cut on a character boundary.
func Text(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "�")
	if len(s) <= TextMax {
		return s
	}
	i := TextMax
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

// Path is the status file on a card.
func Path(mount string) string { return filepath.Join(mount, ".quaver", "usb-status.bin") }

// Every is the shortest time between two writes of the same state.
var Every = time.Second

// Heartbeat is the longest time between two writes while planning,
// syncing or paused: the block is written again with a new seq even if
// nothing changed, because the firmware takes those states as stale after
// 30 s without a new seq (a long download, a pause). Michael's rule is at
// least every 10 s.
var Heartbeat = 5 * time.Second

// Writer writes a sync's blocks to a card: the latest at most once every
// Every, and every change of state at once. A nil Writer (no file on the
// card) does nothing.
type Writer struct {
	mu      gosync.Mutex
	f       *os.File
	seq     uint32
	last    Block
	lastAt  time.Time
	wrote   bool
	pending *Block
	timer   bool // a trailing write is scheduled
	closed  bool
	every   time.Duration
	beat    time.Duration
	gen     uint64 // writes so far: a heartbeat timer only fires for its own
	now     func() time.Time
	after   func(d time.Duration, f func())
	// OnWrite, if set, gets each block written (for tests).
	OnWrite func(block []byte)
}

// Open opens a card's status file for a sync: nil if there's none, or it
// isn't a 4096-byte file (older firmware).
func Open(mount string) *Writer {
	p := Path(mount)
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() || fi.Size() != FileSize {
		return nil
	}
	f, err := os.OpenFile(p, os.O_RDWR, 0) // never O_CREATE or O_TRUNC
	if err != nil {
		return nil
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() != FileSize {
		f.Close()
		return nil
	}
	w := &Writer{f: f, every: Every, beat: Heartbeat, now: time.Now,
		after: func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }}
	// carry on from the seq on the card, so a new sync never repeats one
	buf := make([]byte, BlockSize)
	if _, err := f.ReadAt(buf, 0); err == nil {
		if _, seq, err := Decode(buf); err == nil {
			w.seq = seq
		}
	}
	return w
}

// Update shows b: now if its state differs from the last written, or the
// last write was Every ago or more; otherwise when that time is up (the
// latest block, not every one). An unchanged block isn't written again.
func (w *Writer) Update(b Block) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	if w.wrote && b == w.last {
		w.pending = nil
		return
	}
	wait := w.every - w.now().Sub(w.lastAt)
	if !w.wrote || b.State != w.last.State || wait <= 0 {
		w.writeLocked(b)
		return
	}
	w.pending = &b
	if !w.timer {
		w.timer = true
		w.after(wait, w.trailing)
	}
}

func (w *Writer) trailing() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.timer = false
	if w.pending != nil && !w.closed {
		w.writeLocked(*w.pending)
	}
}

// writeLocked writes b in one pwrite and flushes it to the card (os.File
// Sync is F_FULLFSYNC on macOS, fsync elsewhere), so the firmware, reading
// the raw sector, sees it. A card that stops taking writes (removed) isn't
// written again.
func (w *Writer) writeLocked(b Block) {
	w.pending = nil
	w.seq++
	block := b.Encode(w.seq)
	if _, err := w.f.WriteAt(block, 0); err != nil {
		w.closeLocked()
		return
	}
	if err := w.f.Sync(); err != nil {
		w.closeLocked()
		return
	}
	w.last, w.lastAt, w.wrote = b, w.now(), true
	w.gen++
	if live(b.State) && w.beat > 0 {
		gen := w.gen
		w.after(w.beat, func() { w.heartbeat(gen) })
	}
	if w.OnWrite != nil {
		w.OnWrite(block)
	}
}

// live reports whether the firmware checks a state for staleness.
func live(s State) bool { return s == Planning || s == Syncing || s == Paused }

// heartbeat writes the last block again (a new seq) if nothing has been
// written since the write gen.
func (w *Writer) heartbeat(gen uint64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.gen != gen || w.pending != nil {
		return // written since, or a trailing write is due sooner
	}
	w.writeLocked(w.last)
}

// Finish writes b at once (the end of a sync) and closes the file.
func (w *Writer) Finish(b Block) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	if !w.wrote || b != w.last {
		w.writeLocked(b)
	}
	w.closeLocked()
}

func (w *Writer) closeLocked() {
	if !w.closed {
		w.closed = true
		w.pending = nil
		w.f.Close()
	}
}
