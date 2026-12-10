// SPDX-License-Identifier: GPL-2.0-or-later

// Package tags checks for and writes minimal artist/album/title tags in
// transcoded MP3 (ID3v2.4) and Ogg Opus (OpusTags) files.
package tags

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"

	"quaver/internal/config"
)

// Meta is the minimal tag set.
type Meta struct {
	Artist, AlbumArtist, Album, Title string
	Track, Disc, Year                 int
}

// Supported reports whether the format can be checked/written.
func Supported(format string) bool { return format == "mp3" || format == "opus" }

// HasBasic reports whether the file has artist, album and title tags.
func HasBasic(path, format string) (bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	var got map[string]string
	switch format {
	case "mp3":
		got = readID3(b)
	case "opus":
		_, comments, err := readOpus(b)
		if err != nil {
			return false, err
		}
		got = comments
	default:
		return true, nil
	}
	return got["ARTIST"] != "" && got["ALBUM"] != "" && got["TITLE"] != "", nil
}

// Write replaces the file's tags with m.
func Write(path, format string, m Meta) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var out []byte
	switch format {
	case "mp3":
		out = append(buildID3(m), stripID3(b)...)
	case "opus":
		out, err = rewriteOpus(b, m)
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("tags: unsupported format %q", format)
	}
	return config.WriteAtomic(path, out, 0o644)
}

func comments(m Meta) [][2]string {
	c := [][2]string{{"ARTIST", m.Artist}, {"ALBUM", m.Album}, {"TITLE", m.Title}}
	if m.AlbumArtist != "" {
		c = append(c, [2]string{"ALBUMARTIST", m.AlbumArtist})
	}
	if m.Track > 0 {
		c = append(c, [2]string{"TRACKNUMBER", fmt.Sprint(m.Track)})
	}
	if m.Disc > 0 {
		c = append(c, [2]string{"DISCNUMBER", fmt.Sprint(m.Disc)})
	}
	if m.Year > 0 {
		c = append(c, [2]string{"DATE", fmt.Sprint(m.Year)})
	}
	return c
}

// ---- ID3v2 ----

func syncsafe(n int) []byte {
	return []byte{byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
}

func unsyncsafe(b []byte) int {
	return int(b[0])<<21 | int(b[1])<<14 | int(b[2])<<7 | int(b[3])
}

var id3Frames = map[string]string{"ARTIST": "TPE1", "ALBUM": "TALB", "TITLE": "TIT2", "ALBUMARTIST": "TPE2",
	"TRACKNUMBER": "TRCK", "DISCNUMBER": "TPOS", "DATE": "TDRC"}

func buildID3(m Meta) []byte {
	var frames bytes.Buffer
	for _, kv := range comments(m) {
		data := append([]byte{3}, kv[1]...) // UTF-8
		frames.WriteString(id3Frames[kv[0]])
		frames.Write(syncsafe(len(data)))
		frames.Write([]byte{0, 0})
		frames.Write(data)
	}
	h := []byte{'I', 'D', '3', 4, 0, 0}
	h = append(h, syncsafe(frames.Len())...)
	return append(h, frames.Bytes()...)
}

func id3Len(b []byte) int {
	if len(b) < 10 || string(b[:3]) != "ID3" {
		return 0
	}
	n := 10 + unsyncsafe(b[6:10])
	if b[5]&0x10 != 0 {
		n += 10
	}
	if n > len(b) {
		return len(b)
	}
	return n
}

func stripID3(b []byte) []byte { return b[id3Len(b):] }

func readID3(b []byte) map[string]string {
	out := map[string]string{}
	n := id3Len(b)
	if n == 0 {
		return out
	}
	ver := b[3]
	rev := map[string]string{}
	for k, v := range id3Frames {
		rev[v] = k
	}
	rev["TP1"], rev["TAL"], rev["TT2"] = "ARTIST", "ALBUM", "TITLE"
	p := 10
	for {
		hl, idl := 10, 4
		if ver == 2 {
			hl, idl = 6, 3
		}
		if p+hl > n || b[p] == 0 {
			break
		}
		id := string(b[p : p+idl])
		var sz int
		switch ver {
		case 2:
			sz = int(b[p+3])<<16 | int(b[p+4])<<8 | int(b[p+5])
		case 3:
			sz = int(binary.BigEndian.Uint32(b[p+4 : p+8]))
		default:
			sz = unsyncsafe(b[p+4 : p+8])
		}
		p += hl
		if sz < 0 || p+sz > n {
			break
		}
		if k, ok := rev[id]; ok && sz > 1 {
			out[k] = decodeText(b[p], b[p+1:p+sz])
		}
		p += sz
	}
	return out
}

func decodeText(enc byte, b []byte) string {
	if enc == 1 || enc == 2 { // UTF-16: crude ASCII fold is enough for presence checks
		var s strings.Builder
		for i := 0; i+1 < len(b); i += 2 {
			if c := b[i] | b[i+1]; c != 0 && b[i] != 0xff && b[i] != 0xfe {
				s.WriteByte(c)
			}
		}
		return s.String()
	}
	return strings.TrimRight(string(b), "\x00")
}

// ---- Ogg Opus ----

var crcTable = func() (t [256]uint32) {
	for i := range t {
		r := uint32(i) << 24
		for j := 0; j < 8; j++ {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04c11db7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return
}()

func oggCRC(b []byte) uint32 {
	var c uint32
	for _, x := range b {
		c = c<<8 ^ crcTable[byte(c>>24)^x]
	}
	return c
}

type page struct {
	flag    byte
	granule uint64
	serial  uint32
	seq     uint32
	segs    []byte
	data    []byte
}

func (p *page) bytes() []byte {
	h := make([]byte, 27, 27+len(p.segs)+len(p.data))
	copy(h, "OggS")
	h[5] = p.flag
	binary.LittleEndian.PutUint64(h[6:], p.granule)
	binary.LittleEndian.PutUint32(h[14:], p.serial)
	binary.LittleEndian.PutUint32(h[18:], p.seq)
	h[26] = byte(len(p.segs))
	h = append(append(h, p.segs...), p.data...)
	binary.LittleEndian.PutUint32(h[22:], oggCRC(h))
	return h
}

var errOgg = errors.New("tags: not an Ogg Opus file")

func parsePages(b []byte) ([]page, error) {
	var ps []page
	for len(b) > 0 {
		if len(b) < 27 || string(b[:4]) != "OggS" {
			return nil, errOgg
		}
		n := int(b[26])
		if len(b) < 27+n {
			return nil, errOgg
		}
		segs := b[27 : 27+n]
		dl := 0
		for _, s := range segs {
			dl += int(s)
		}
		if len(b) < 27+n+dl {
			return nil, errOgg
		}
		ps = append(ps, page{flag: b[5], granule: binary.LittleEndian.Uint64(b[6:]), serial: binary.LittleEndian.Uint32(b[14:]),
			seq: binary.LittleEndian.Uint32(b[18:]), segs: segs, data: b[27+n : 27+n+dl]})
		b = b[27+n+dl:]
	}
	return ps, nil
}

// headerPackets returns the OpusHead and OpusTags packets and the index of the first audio page.
func headerPackets(ps []page) (head, tagsPkt []byte, audio int, err error) {
	var pkts [][]byte
	var cur []byte
	for i, p := range ps {
		off := 0
		for _, s := range p.segs {
			cur = append(cur, p.data[off:off+int(s)]...)
			off += int(s)
			if s < 255 {
				pkts = append(pkts, cur)
				cur = nil
				if len(pkts) == 2 {
					return pkts[0], pkts[1], i + 1, nil
				}
			}
		}
	}
	return nil, nil, 0, errOgg
}

func readOpus(b []byte) ([]page, map[string]string, error) {
	ps, err := parsePages(b)
	if err != nil {
		return nil, nil, err
	}
	head, t, _, err := headerPackets(ps)
	if err != nil || !bytes.HasPrefix(head, []byte("OpusHead")) || !bytes.HasPrefix(t, []byte("OpusTags")) {
		return nil, nil, errOgg
	}
	out := map[string]string{}
	r := t[8:]
	rd := func() ([]byte, bool) {
		if len(r) < 4 {
			return nil, false
		}
		n := int(binary.LittleEndian.Uint32(r))
		if n < 0 || len(r) < 4+n {
			return nil, false
		}
		v := r[4 : 4+n]
		r = r[4+n:]
		return v, true
	}
	if _, ok := rd(); !ok {
		return ps, out, nil
	}
	if len(r) < 4 {
		return ps, out, nil
	}
	cnt := int(binary.LittleEndian.Uint32(r))
	r = r[4:]
	for i := 0; i < cnt; i++ {
		v, ok := rd()
		if !ok {
			break
		}
		if k, val, ok := strings.Cut(string(v), "="); ok {
			out[strings.ToUpper(k)] = val
		}
	}
	return ps, out, nil
}

// OpusTagsPacket builds an OpusTags packet.
func OpusTagsPacket(kv [][2]string) []byte {
	var b bytes.Buffer
	b.WriteString("OpusTags")
	le := func(n int) { binary.Write(&b, binary.LittleEndian, uint32(n)) }
	le(len("quaver"))
	b.WriteString("quaver")
	le(len(kv))
	for _, c := range kv {
		s := c[0] + "=" + c[1]
		le(len(s))
		b.WriteString(s)
	}
	return b.Bytes()
}

// paginate splits one packet into pages starting at seq.
func paginate(pkt []byte, serial, seq uint32) []page {
	var ps []page
	first := true
	for {
		var segs []byte
		take := 0
		for len(segs) < 255 {
			rem := len(pkt) - take
			if rem >= 255 {
				segs = append(segs, 255)
				take += 255
				continue
			}
			segs = append(segs, byte(rem))
			take += rem
			break
		}
		p := page{serial: serial, seq: seq, segs: segs, data: pkt[:take]}
		if !first {
			p.flag = 1
		}
		ps = append(ps, p)
		pkt = pkt[take:]
		seq++
		first = false
		if segs[len(segs)-1] < 255 {
			return ps
		}
	}
}

func rewriteOpus(b []byte, m Meta) ([]byte, error) {
	ps, _, err := readOpus(b)
	if err != nil {
		return nil, err
	}
	_, _, audio, _ := headerPackets(ps)
	serial := ps[0].serial
	out := []page{ps[0]}
	out = append(out, paginate(OpusTagsPacket(comments(m)), serial, 1)...)
	seq := uint32(len(out))
	for _, p := range ps[audio:] {
		p.seq = seq
		seq++
		out = append(out, p)
	}
	var buf bytes.Buffer
	for i := range out {
		buf.Write(out[i].bytes())
	}
	return buf.Bytes(), nil
}

// BuildOggOpus builds a minimal Ogg Opus stream (header, tags, one audio page).
// It is used by tests and the fake server.
func BuildOggOpus(kv [][2]string, audio []byte) []byte {
	head := append([]byte("OpusHead"), 1, 2, 0x38, 1, 0x80, 0xbb, 0, 0, 0, 0, 0)
	serial := uint32(0x51a7e1)
	ps := []page{{flag: 2, serial: serial, segs: []byte{byte(len(head))}, data: head}}
	ps = append(ps, paginate(OpusTagsPacket(kv), serial, 1)...)
	for _, p := range paginate(audio, serial, uint32(len(ps))) {
		p.granule = 48000
		ps = append(ps, p)
	}
	ps[len(ps)-1].flag |= 4
	var buf bytes.Buffer
	for i := range ps {
		buf.Write(ps[i].bytes())
	}
	return buf.Bytes()
}
