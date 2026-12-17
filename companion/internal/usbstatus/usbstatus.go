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
//	276 u8        kind (Kind): 0 a sync, 1 a firmware update (B1-T53; firmware
//	              before it reads it as zero, and shows the block as a sync's)
//	277 ...       zero
package usbstatus

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	gosync "sync"
	"syscall"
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
	offKind       = 276
	offNext       = 280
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
	// Held (DB-T07): synced, and unmounted (safe to unplug) but not
	// ejected, for a scheduled briefing that mounts it again (Message:
	// "Synced. Safe to unplug. Briefing at 05:30"). Final, as Done.
	Held State = 6
)

// String is the state's name, as the log and `quaver sync status --usb`
// show it.
func (s State) String() string {
	switch s {
	case None:
		return "none"
	case Planning:
		return "planning"
	case Syncing:
		return "syncing"
	case Paused:
		return "paused"
	case Done:
		return "done"
	case Error:
		return "error"
	case Held:
		return "held"
	}
	return fmt.Sprintf("unknown (%d)", uint8(s))
}

// Kind is what the block's progress is of (B1-T53).
type Kind uint8

const (
	KindSync     Kind = 0
	KindFirmware Kind = 1 // a firmware update: Title is its step
)

// Block is what the screen shows.
type Block struct {
	State      State
	Kind       Kind
	Percent    uint16 // ×100: 0..10000
	FilesDone  uint32
	FilesTotal uint32
	BytesDone  uint64
	BytesTotal uint64
	Title      string // the current song, "Artist – Title"
	Message    string
	// Next is how long after this write the next scheduled briefing is
	// (DB-T09): the player's Battery Care charges to full before it. 0
	// doesn't say (the player keeps what it was last told), NoNext is none.
	Next time.Duration
}

// NoNext is Block.Next when no briefing is scheduled.
const NoNext = time.Duration(-1)

// maxNext is the furthest briefing the player takes (QUAVER_BATTERY_NEXT_MAX);
// one further off is sent as none.
const maxNext = 30 * 24 * time.Hour

// NextBriefing says when the next scheduled briefing is, the zero time for
// none; nil (no schedule in this version): blocks don't say. DB-T07 sets
// it. It's called at each write, and must be quick.
var NextBriefing func(now time.Time) time.Time

// nextField is Next as the block has it: whole seconds, rounded up.
func nextField(d time.Duration) uint32 {
	switch {
	case d == 0:
		return 0
	case d < 0 || d > maxNext:
		return ^uint32(0)
	}
	return uint32((d + time.Second - 1) / time.Second)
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
	out[offKind] = byte(b.Kind)
	le.PutUint32(out[offNext:], nextField(b.Next))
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
	next := time.Duration(le.Uint32(p[offNext:])) * time.Second
	if next > maxNext {
		next = NoNext
	}
	text := func(off int) string { return string(bytes.TrimRight(p[off:off+textField], "\x00")) }
	return Block{State: State(p[offState]), Kind: Kind(p[offKind]), Percent: le.Uint16(p[offPercent:]),
		FilesDone: le.Uint32(p[offFilesDone:]), FilesTotal: le.Uint32(p[offFilesTotal:]),
		BytesDone: le.Uint64(p[offBytesDone:]), BytesTotal: le.Uint64(p[offBytesTotal:]),
		Title: text(offTitle), Message: text(offMessage), Next: next}, le.Uint32(p[offSeq:]), nil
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

// LogEvery is the longest time between two "usb status: writing" lines in
// the log while the block is written (B1-T19): one line a minute, not one
// a write.
var LogEvery = time.Minute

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
	log     *slog.Logger
	logAt   time.Time // the last "usb status" line about writes
	logged  uint64    // gen at that line
	now     func() time.Time
	after   func(d time.Duration, f func())
	// OnWrite, if set, gets each block written (for tests).
	OnWrite func(block []byte)
}

// Why a card's status file isn't used (OpenLog's error).
var (
	ErrMissing   = errors.New("no status file (firmware without the USB status screen)")
	ErrNotFile   = errors.New("not a regular file")
	ErrWrongSize = errors.New("not 4096 bytes (older firmware)")
)

// Open opens a card's status file for a sync: nil if there's none, or it
// isn't a 4096-byte file (older firmware).
func Open(mount string) *Writer {
	w, _ := OpenLog(mount, nil)
	return w
}

// OpenLog is Open that says why: the error is ErrMissing, ErrNotFile,
// ErrWrongSize or the open error, and the Writer nil. With a log, it logs
// one line either way (B1-T19): the path, whether it was found, its size,
// and the seq on the card or why it's skipped. The Writer logs to it too.
func OpenLog(mount string, log *slog.Logger) (*Writer, error) {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	p := Path(mount)
	skip := func(size int64, err error) (*Writer, error) {
		log.Info("usb status: block skipped", "path", p, "found", !errors.Is(err, ErrMissing), "size", size, "why", err.Error())
		return nil, err
	}
	fi, err := os.Lstat(p)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return skip(-1, ErrMissing)
	case err != nil:
		return skip(-1, fmt.Errorf("can't read it: %w", err))
	case !fi.Mode().IsRegular():
		return skip(fi.Size(), ErrNotFile)
	case fi.Size() != FileSize:
		return skip(fi.Size(), ErrWrongSize)
	}
	f, err := os.OpenFile(p, os.O_RDWR, 0) // never O_CREATE or O_TRUNC
	if err != nil {
		return skip(fi.Size(), fmt.Errorf("can't open it: %s", errText(err)))
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() != FileSize {
		f.Close()
		if err != nil {
			return skip(-1, fmt.Errorf("can't read it: %w", err))
		}
		if !fi.Mode().IsRegular() {
			return skip(fi.Size(), ErrNotFile)
		}
		return skip(fi.Size(), ErrWrongSize)
	}
	w := &Writer{f: f, every: Every, beat: Heartbeat, now: time.Now, log: log,
		after: func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }}
	// carry on from the seq on the card, so a new sync never repeats one
	buf := make([]byte, BlockSize)
	onCard := "none"
	if _, err := f.ReadAt(buf, 0); err == nil {
		if b, seq, err := Decode(buf); err == nil {
			w.seq = seq
			onCard = b.State.String()
		}
	}
	log.Info("usb status: block found", "path", p, "found", true, "size", int64(FileSize), "seq", w.seq, "state_on_card", onCard)
	return w, nil
}

// errText is an error with its errno, if it has one: "… (errno 5, EIO)".
func errText(err error) string {
	var no syscall.Errno
	if errors.As(err, &no) {
		return fmt.Sprintf("%v (errno %d)", err, uintptr(no))
	}
	return err.Error()
}

// flushName is what File.Sync does: F_FULLFSYNC on macOS, fsync elsewhere.
func flushName() string {
	if runtime.GOOS == "darwin" {
		return "F_FULLFSYNC"
	}
	return "fsync"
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
	out := b
	if NextBriefing != nil { // from this write, not when the sync began
		out.Next = NoNext
		now := w.now()
		if t := NextBriefing(now); t.After(now) {
			out.Next = t.Sub(now)
		}
	}
	block := out.Encode(w.seq)
	if _, err := w.f.WriteAt(block, 0); err != nil {
		w.log.Warn("usb status: write failed, no more writes this sync", "op", "pwrite", "seq", w.seq, "err", errText(err))
		w.closeLocked()
		return
	}
	if err := w.f.Sync(); err != nil {
		w.log.Warn("usb status: flush failed, no more writes this sync", "op", flushName(), "seq", w.seq, "err", errText(err))
		w.closeLocked()
		return
	}
	changed := !w.wrote || b.State != w.last.State
	w.last, w.lastAt, w.wrote = b, w.now(), true
	w.gen++
	w.logWrite(b, changed)
	if live(b.State) && w.beat > 0 {
		gen := w.gen
		w.after(w.beat, func() { w.heartbeat(gen) })
	}
	if w.OnWrite != nil {
		w.OnWrite(block)
	}
}

// logWrite logs a change of state at once, and otherwise one line a
// LogEvery while the writes go on: the seq, the files and how many writes
// since the last line.
func (w *Writer) logWrite(b Block, changed bool) {
	now := w.now()
	switch {
	case changed:
		w.log.Info("usb status: state", "state", b.State.String(), "seq", w.seq, "percent", float64(b.Percent)/100,
			"files_done", b.FilesDone, "files_total", b.FilesTotal, "message", b.Message)
	case now.Sub(w.logAt) >= LogEvery:
		w.log.Info("usb status: writing", "state", b.State.String(), "seq", w.seq, "percent", float64(b.Percent)/100,
			"files_done", b.FilesDone, "files_total", b.FilesTotal, "writes", w.gen-w.logged)
	default:
		return
	}
	w.logAt, w.logged = now, w.gen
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

// Yield stops writing until the next Update or Finish, which writes at
// once: no trailing write and no heartbeat meanwhile (B1-T53: a sync
// paused for a firmware install leaves the block to the installer).
func (w *Writer) Yield() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = nil
	w.gen++ // the heartbeat due is for an older gen
	w.wrote = false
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
		w.log.Info("usb status: closed", "seq", w.seq, "state", w.last.State.String(), "writes", w.gen)
	}
}

// Read is the block on a card now (or in a file of its own, such as a
// sample): what the player's USB screen reads. The error says why there's
// none (ErrMissing, ErrNotFile, ErrWrongSize for a card's file, or
// ErrNotBlock).
func Read(path string) (b Block, seq uint32, raw []byte, err error) {
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return Block{}, 0, nil, ErrMissing
	case err != nil:
		return Block{}, 0, nil, err
	case !fi.Mode().IsRegular():
		return Block{}, 0, nil, ErrNotFile
	case fi.Size() != FileSize && fi.Size() != BlockSize:
		return Block{}, 0, nil, ErrWrongSize
	}
	f, err := os.Open(path)
	if err != nil {
		return Block{}, 0, nil, err
	}
	defer f.Close()
	raw = make([]byte, BlockSize)
	if _, err := f.ReadAt(raw, 0); err != nil {
		return Block{}, 0, nil, err
	}
	b, seq, err = Decode(raw)
	return b, seq, raw, err
}
