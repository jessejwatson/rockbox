// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

// A short sound doesn't loop smoothly on the player (SFS-T13). The player
// loops a sound as a playlist of copies of its file and adds a copy as
// each one starts, which flushes and reloads the tracks after the one
// playing. Its PCM buffer holds 3 s of audio, so the decoder is already
// into the next copy of a file shorter than that, and the flush makes it
// start that copy again: a chunk (2048 samples) of the copy's start is
// heard twice at every loop. So a person's own FLAC or WAV shorter than
// ShortLoop is written to the card repeated, whole copies, to at least
// LongLoop, sample for sample the same loop. Other kinds that short get
// noteShort.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
)

const (
	ShortLoop = 4  // seconds: shorter than this is repeated (or noted)
	LongLoop  = 30 // seconds: at least this long once repeated

	noteShort = "too short to loop smoothly on the player: convert it to FLAC or WAV, or make it at least 4 s"
)

// --- how long a file plays -------------------------------------------------

// Duration is how long the file at path plays, in seconds, read from its
// headers; ok is false when it can't tell (a kind it doesn't read, or a
// file it doesn't understand).
func Duration(path, ext string) (secs float64, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0, false
	}
	switch ext {
	case ".flac":
		rate, total, ok := flacInfo(f)
		return float64(total) / float64(rate), ok && total > 0
	case ".wav":
		w, ok := wavParse(f, fi.Size(), false)
		if !ok {
			return 0, false
		}
		return float64(w.dataSize/int64(w.blockAlign)) / float64(w.rate), true
	case ".aif", ".aiff":
		return aiffDuration(f)
	case ".ogg", ".oga", ".opus":
		return oggDuration(f, fi.Size())
	case ".mp3":
		return mp3Duration(f, fi.Size())
	case ".m4a":
		return mp4Duration(f, fi.Size())
	case ".aac":
		return adtsDuration(f, fi.Size())
	}
	return 0, false
}

// flacInfo is the stream's sample rate and total samples (0: unknown).
func flacInfo(r io.ReaderAt) (rate int, total int64, ok bool) {
	var b [42]byte
	if _, err := r.ReadAt(b[:], 0); err != nil || string(b[:4]) != "fLaC" || b[4]&0x7f != 0 {
		return 0, 0, false
	}
	si := b[8:]
	rate = int(si[10])<<12 | int(si[11])<<4 | int(si[12])>>4
	total = int64(si[13]&0x0f)<<32 | int64(binary.BigEndian.Uint32(si[14:18]))
	return rate, total, rate > 0
}

type wavInfo struct {
	rate, blockAlign int
	dataAt, dataSize int64
	chunks           [][]byte // the other chunks, whole (id, size, data, pad), in order
	dataIndex        int      // where the data chunk was among them
}

// wavParse reads a RIFF WAVE's format and where its data is; with keep, the
// other chunks too.
func wavParse(r io.ReaderAt, size int64, keep bool) (w wavInfo, ok bool) {
	var h [12]byte
	if _, err := r.ReadAt(h[:], 0); err != nil || string(h[:4]) != "RIFF" || string(h[8:]) != "WAVE" {
		return w, false
	}
	gotFmt, gotData := false, false
	for at := int64(12); at+8 <= size; {
		var ch [8]byte
		if _, err := r.ReadAt(ch[:], at); err != nil {
			break
		}
		n := int64(binary.LittleEndian.Uint32(ch[4:]))
		body := at + 8
		next := body + n + n&1
		switch string(ch[:4]) {
		case "fmt ":
			var f [16]byte
			if n < 16 {
				return w, false
			}
			if _, err := r.ReadAt(f[:], body); err != nil {
				return w, false
			}
			w.rate = int(binary.LittleEndian.Uint32(f[4:]))
			w.blockAlign = int(binary.LittleEndian.Uint16(f[12:]))
			gotFmt = true
		case "data":
			w.dataAt, w.dataSize = body, min(n, size-body)
			w.dataIndex = len(w.chunks)
			gotData = true
			at = next
			continue
		}
		if keep {
			c := make([]byte, min(next, size)-at)
			if _, err := r.ReadAt(c, at); err != nil {
				return w, false
			}
			w.chunks = append(w.chunks, c)
		}
		at = next
	}
	return w, gotFmt && gotData && w.rate > 0 && w.blockAlign > 0
}

func aiffDuration(r io.ReaderAt) (float64, bool) {
	var h [12]byte
	if _, err := r.ReadAt(h[:], 0); err != nil || string(h[:4]) != "FORM" ||
		(string(h[8:]) != "AIFF" && string(h[8:]) != "AIFC") {
		return 0, false
	}
	for at := int64(12); ; {
		var ch [8]byte
		if _, err := r.ReadAt(ch[:], at); err != nil {
			return 0, false
		}
		n := int64(binary.BigEndian.Uint32(ch[4:]))
		if string(ch[:4]) == "COMM" {
			var c [18]byte
			if _, err := r.ReadAt(c[:], at+8); err != nil {
				return 0, false
			}
			frames := float64(binary.BigEndian.Uint32(c[2:]))
			// the rate, an 80-bit extended float
			exp := int(binary.BigEndian.Uint16(c[8:])&0x7fff) - 16383 - 63
			rate := math.Ldexp(float64(binary.BigEndian.Uint64(c[10:])), exp)
			return frames / rate, rate > 0
		}
		at += 8 + n + n&1
	}
}

// oggDuration: the last page's granule position over the rate (Vorbis's
// from its header; Opus is 48 kHz, less its pre-skip).
func oggDuration(r io.ReaderAt, size int64) (float64, bool) {
	head := make([]byte, 512)
	n, _ := r.ReadAt(head, 0)
	head = head[:n]
	if n < 28 || string(head[:4]) != "OggS" || 27+int(head[26])+20 > n {
		return 0, false
	}
	pkt := head[27+int(head[26]):]
	var rate float64
	skip := int64(0)
	switch {
	case bytes.HasPrefix(pkt, []byte("\x01vorbis")):
		rate = float64(binary.LittleEndian.Uint32(pkt[12:]))
	case bytes.HasPrefix(pkt, []byte("OpusHead")):
		rate, skip = 48000, int64(binary.LittleEndian.Uint16(pkt[10:]))
	default:
		return 0, false
	}
	tail := make([]byte, min(size, 65536))
	if _, err := r.ReadAt(tail, size-int64(len(tail))); err != nil && err != io.EOF {
		return 0, false
	}
	i := bytes.LastIndex(tail, []byte("OggS"))
	if i < 0 || i+14 > len(tail) {
		return 0, false
	}
	g := int64(binary.LittleEndian.Uint64(tail[i+6:]))
	return float64(g-skip) / rate, rate > 0 && g > 0
}

// mp3Duration: a Xing/Info header's frame count, else the first frame's
// bit rate over the file's size (constant bit rate).
func mp3Duration(r io.ReaderAt, size int64) (float64, bool) {
	at := int64(0)
	var id [10]byte
	if _, err := r.ReadAt(id[:], 0); err == nil && string(id[:3]) == "ID3" {
		at = 10 + int64(id[6])<<21 | int64(id[7])<<14 | int64(id[8])<<7 | int64(id[9])
	}
	buf := make([]byte, 4096)
	n, _ := r.ReadAt(buf, at)
	buf = buf[:n]
	for i := 0; i+4 <= len(buf); i++ {
		if buf[i] != 0xff || buf[i+1]&0xe0 != 0xe0 {
			continue
		}
		ver, layer := buf[i+1]>>3&3, buf[i+1]>>1&3
		bi, ri := buf[i+2]>>4, buf[i+2]>>2&3
		if ver == 1 || layer != 1 || bi == 0 || bi == 15 || ri == 3 { // layer III only
			continue
		}
		rates := map[byte][3]float64{3: {44100, 48000, 32000}, 2: {22050, 24000, 16000}, 0: {11025, 12000, 8000}}
		kbps1 := [15]float64{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
		kbps2 := [15]float64{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
		rate := rates[ver][ri]
		spf, kbps := 1152.0, kbps1[bi]
		if ver != 3 {
			spf, kbps = 576, kbps2[bi]
		}
		head := buf[i:min(len(buf), i+64)]
		for _, tag := range []string{"Xing", "Info"} {
			if x := bytes.Index(head, []byte(tag)); x >= 0 {
				return xingFrames(buf[i+x:], spf, rate)
			}
		}
		return float64(size-at-int64(i)) * 8 / (kbps * 1000), true
	}
	return 0, false
}

func xingFrames(x []byte, spf, rate float64) (float64, bool) {
	if len(x) < 12 || x[7]&1 == 0 {
		return 0, false
	}
	return float64(binary.BigEndian.Uint32(x[8:])) * spf / rate, true
}

// mp4Duration: the movie header's duration over its time scale.
func mp4Duration(r io.ReaderAt, size int64) (float64, bool) {
	var find func(from, to int64, path ...string) (int64, int64, bool)
	find = func(from, to int64, path ...string) (int64, int64, bool) {
		for at := from; at+8 <= to; {
			var h [8]byte
			if _, err := r.ReadAt(h[:], at); err != nil {
				return 0, 0, false
			}
			n := int64(binary.BigEndian.Uint32(h[:]))
			if n < 8 {
				return 0, 0, false
			}
			if string(h[4:]) == path[0] {
				if len(path) == 1 {
					return at + 8, at + n, true
				}
				return find(at+8, at+n, path[1:]...)
			}
			at += n
		}
		return 0, 0, false
	}
	at, _, ok := find(0, size, "moov", "mvhd")
	if !ok {
		return 0, false
	}
	var m [32]byte
	if _, err := r.ReadAt(m[:], at); err != nil {
		return 0, false
	}
	if m[0] == 1 {
		ts := float64(binary.BigEndian.Uint32(m[20:]))
		return float64(binary.BigEndian.Uint64(m[24:])) / ts, ts > 0
	}
	ts := float64(binary.BigEndian.Uint32(m[12:]))
	return float64(binary.BigEndian.Uint32(m[16:])) / ts, ts > 0
}

// adtsDuration: raw AAC, 1024 samples a frame, the frames counted.
func adtsDuration(r io.ReaderAt, size int64) (float64, bool) {
	rates := []float64{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
	frames, rate := 0, 0.0
	for at := int64(0); at+7 <= size; {
		var h [7]byte
		if _, err := r.ReadAt(h[:], at); err != nil || h[0] != 0xff || h[1]&0xf0 != 0xf0 {
			break
		}
		if ri := int(h[2] >> 2 & 15); ri < len(rates) {
			rate = rates[ri]
		}
		n := int64(h[3]&3)<<11 | int64(h[4])<<3 | int64(h[5]>>5)
		if n < 7 {
			break
		}
		frames++
		at += n
	}
	return float64(frames) * 1024 / rate, frames > 0 && rate > 0
}

// --- repeated --------------------------------------------------------------

// copiesFor is how many whole copies of a loop secs long make LongLoop.
func copiesFor(secs float64) int {
	return int(math.Ceil(LongLoop / secs))
}

// repeatWAV is the WAV b (its chunks as they are) with its data n times.
func repeatWAV(b []byte, n int) ([]byte, error) {
	w, ok := wavParse(bytes.NewReader(b), int64(len(b)), true)
	if !ok || w.dataSize%int64(w.blockAlign) != 0 {
		return nil, errors.New("wav: not a WAVE file with whole frames")
	}
	data := b[w.dataAt : w.dataAt+w.dataSize]
	total := int64(n) * w.dataSize
	if total > math.MaxUint32-1024 {
		return nil, errors.New("wav: too long repeated")
	}
	var out bytes.Buffer
	out.WriteString("RIFF\x00\x00\x00\x00WAVE")
	for i, c := range w.chunks {
		if i == w.dataIndex {
			writeData(&out, data, n, total)
		}
		out.Write(c)
	}
	if w.dataIndex == len(w.chunks) {
		writeData(&out, data, n, total)
	}
	o := out.Bytes()
	binary.LittleEndian.PutUint32(o[4:], uint32(len(o)-8))
	return o, nil
}

func writeData(out *bytes.Buffer, data []byte, n int, total int64) {
	out.WriteString("data")
	binary.Write(out, binary.LittleEndian, uint32(total))
	for range n {
		out.Write(data)
	}
	if total&1 != 0 {
		out.WriteByte(0)
	}
}

// flacFrameHdr is a frame of a stream: where it is, its length (to the
// next frame's sync, or the end, where its CRC-16 checks) and its header's
// parts.
type flacFrameHdr struct {
	at, size    int
	blockSize   int
	numberStart int // the coded number's offset in the frame
	numberLen   int
	headerLen   int // up to and including the CRC-8
}

var errFLAC = errors.New("flac: can't read its frames")

func parseFrameHeader(b []byte, at int) (h flacFrameHdr, ok bool) {
	if at+6 > len(b) || b[at] != 0xff || b[at+1]&0xfe != 0xf8 {
		return h, false
	}
	p := at + 4
	// the coded number: like UTF-8, up to 7 bytes
	c := b[p]
	n := 1
	switch {
	case c < 0x80:
	case c&0xe0 == 0xc0:
		n = 2
	case c&0xf0 == 0xe0:
		n = 3
	case c&0xf8 == 0xf0:
		n = 4
	case c&0xfc == 0xf8:
		n = 5
	case c&0xfe == 0xfc:
		n = 6
	case c == 0xfe:
		n = 7
	default:
		return h, false
	}
	h.numberStart, h.numberLen = p-at, n
	p += n
	bs := int(b[at+2] >> 4)
	switch {
	case bs == 0:
		return h, false
	case bs == 1:
		h.blockSize = 192
	case bs <= 5:
		h.blockSize = 576 << (bs - 2)
	case bs == 6:
		if p+1 > len(b) {
			return h, false
		}
		h.blockSize = int(b[p]) + 1
		p++
	case bs == 7:
		if p+2 > len(b) {
			return h, false
		}
		h.blockSize = int(binary.BigEndian.Uint16(b[p:])) + 1
		p += 2
	default:
		h.blockSize = 256 << (bs - 8)
	}
	switch b[at+2] & 15 {
	case 12:
		p++
	case 13, 14:
		p += 2
	case 15:
		return h, false
	}
	if p >= len(b) || crc8(b[at:p]) != b[p] {
		return h, false
	}
	h.at, h.headerLen = at, p+1-at
	return h, true
}

// flacFrames are the frames of the stream b from at to its end.
func flacFrames(b []byte, at int) ([]flacFrameHdr, error) {
	end := len(b)
	if end-at > 128 && string(b[end-128:end-125]) == "TAG" { // an ID3v1 tag at the end
		end -= 128
	}
	var out []flacFrameHdr
	for at < end {
		h, ok := parseFrameHeader(b, at)
		if !ok {
			return nil, errFLAC
		}
		next := -1
		for p := at + h.headerLen + 2; p+2 <= end; p++ {
			if b[p] != 0xff || b[p+1]&0xfe != 0xf8 {
				continue
			}
			if _, ok := parseFrameHeader(b, p); ok && crc16(b[at:p]) == 0 {
				next = p
				break
			}
		}
		if next < 0 {
			if crc16(b[at:end]) != 0 {
				return nil, errFLAC
			}
			next = end
		}
		h.size = next - at
		out = append(out, h)
		at = next
	}
	if len(out) == 0 {
		return nil, errFLAC
	}
	return out, nil
}

// codedNumber is n as FLAC's frame headers write a number (like UTF-8).
func codedNumber(n uint64) []byte {
	if n < 0x80 {
		return []byte{byte(n)}
	}
	bytesFor := []struct {
		limit uint64
		lead  byte
		cont  int
	}{{0x800, 0xc0, 1}, {0x10000, 0xe0, 2}, {0x200000, 0xf0, 3}, {0x4000000, 0xf8, 4}, {0x80000000, 0xfc, 5}, {1 << 36, 0xfe, 6}}
	for _, f := range bytesFor {
		if n < f.limit {
			out := make([]byte, f.cont+1)
			for i := f.cont; i > 0; i-- {
				out[i] = 0x80 | byte(n&0x3f)
				n >>= 6
			}
			out[0] = f.lead | byte(n)
			return out
		}
	}
	return nil
}

// repeatFLAC is the FLAC b, n times over, as one stream: its frames copied
// in order n times into a variable block size stream (each frame's header
// numbering its first sample, its CRCs computed again), its metadata as it
// was but the seek table (which no longer fits), and the stream info's
// total, frame and block sizes for the whole, its MD5 zero (unknown). The
// audio is the same samples, not decoded or encoded again.
func repeatFLAC(b []byte, n int) ([]byte, error) {
	if len(b) < 42 || string(b[:4]) != "fLaC" || b[4]&0x7f != 0 {
		return nil, errFLAC
	}
	type block struct {
		typ  byte
		data []byte
	}
	var meta []block
	at := 4
	for last := false; !last; {
		if at+4 > len(b) {
			return nil, errFLAC
		}
		last = b[at]&0x80 != 0
		typ, size := b[at]&0x7f, int(b[at+1])<<16|int(b[at+2])<<8|int(b[at+3])
		if at+4+size > len(b) {
			return nil, errFLAC
		}
		if typ != 3 && typ != 1 { // not the seek table or padding
			meta = append(meta, block{typ, b[at+4 : at+4+size]})
		}
		at += 4 + size
	}
	frames, err := flacFrames(b, at)
	if err != nil {
		return nil, err
	}

	var body bytes.Buffer
	sample := uint64(0)
	minBlock, maxBlock := math.MaxInt, 0
	minFrame, maxFrame := math.MaxInt, 0
	for range n {
		for _, f := range frames {
			src := b[f.at : f.at+f.size]
			hdr := append([]byte{0xff, 0xf9}, src[2:f.numberStart]...)
			hdr = append(hdr, codedNumber(sample)...)
			hdr = append(hdr, src[f.numberStart+f.numberLen:f.headerLen-1]...)
			hdr = append(hdr, crc8(hdr))
			fr := append(hdr, src[f.headerLen:f.size-2]...)
			c := crc16(fr)
			fr = append(fr, byte(c>>8), byte(c))
			body.Write(fr)
			sample += uint64(f.blockSize)
			minBlock, maxBlock = min(minBlock, f.blockSize), max(maxBlock, f.blockSize)
			minFrame, maxFrame = min(minFrame, len(fr)), max(maxFrame, len(fr))
		}
	}
	if sample >= 1<<36 {
		return nil, errors.New("flac: too long repeated")
	}

	var out bytes.Buffer
	out.WriteString("fLaC")
	for i, m := range meta {
		d := m.data
		if m.typ == 0 {
			d = append([]byte(nil), d...)
			binary.BigEndian.PutUint16(d[0:], uint16(minBlock))
			binary.BigEndian.PutUint16(d[2:], uint16(maxBlock))
			put24 := func(p []byte, v int) { p[0], p[1], p[2] = byte(v>>16), byte(v>>8), byte(v) }
			put24(d[4:], minFrame)
			put24(d[7:], maxFrame)
			d[13] = d[13]&0xf0 | byte(sample>>32)
			binary.BigEndian.PutUint32(d[14:], uint32(sample))
			clear(d[18:34])
		}
		h := m.typ
		if i == len(meta)-1 {
			h |= 0x80
		}
		out.Write([]byte{h, byte(len(d) >> 16), byte(len(d) >> 8), byte(len(d))})
		out.Write(d)
	}
	out.Write(body.Bytes())
	return out.Bytes(), nil
}
