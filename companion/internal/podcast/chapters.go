// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// B1-T61: an episode's chapters, for the player's chapter navigation
// (B1-T62). The sources, by priority: the item's Podcasting 2.0 JSON
// chapters, the MP3's ID3v2 CHAP frames, and timestamps at the start of the
// show notes' lines. The card's file (<episode>.chapters, a contract with
// the firmware, docs/quaver/DESIGN.md) is ChaptersText's.

// Chapter is a chapter: where it starts, and its title.
type Chapter struct {
	Start time.Duration
	Title string
}

// The file's limits.
const (
	MaxChapters     = 500
	MaxChapterTitle = 200 // bytes
)

// ChaptersText is the .chapters file for chs: "<start_ms>\t<title>\n" a
// chapter, sorted by start, the first at 0 (an added "Start" when the
// source's first is later), at most MaxChapters, titles on one line in at
// most MaxChapterTitle bytes. "" when there are none.
func ChaptersText(chs []Chapter) string {
	chs = normalizeChapters(chs)
	var b strings.Builder
	for _, c := range chs {
		fmt.Fprintf(&b, "%d\t%s\n", c.Start.Milliseconds(), c.Title)
	}
	return b.String()
}

func normalizeChapters(in []Chapter) []Chapter {
	var chs []Chapter
	for _, c := range in {
		if c.Start < 0 {
			continue
		}
		chs = append(chs, Chapter{Start: c.Start.Truncate(time.Millisecond), Title: chapterTitle(c.Title)})
	}
	if len(chs) == 0 {
		return nil
	}
	sort.SliceStable(chs, func(i, j int) bool { return chs[i].Start < chs[j].Start })
	out := chs[:0:0]
	for _, c := range chs {
		if len(out) > 0 && out[len(out)-1].Start == c.Start {
			continue // two at the same time: the first
		}
		out = append(out, c)
	}
	if out[0].Start > 0 {
		out = append([]Chapter{{Start: 0, Title: "Start"}}, out...)
	}
	if len(out) > MaxChapters {
		out = out[:MaxChapters]
	}
	for i := range out {
		if out[i].Title == "" {
			out[i].Title = fmt.Sprintf("Chapter %d", i+1)
		}
	}
	return out
}

// chapterTitle is s on one line (no tabs), in at most MaxChapterTitle bytes.
func chapterTitle(s string) string {
	s = strings.Join(strings.Fields(ValidUTF8(s)), " ")
	if len(s) <= MaxChapterTitle {
		return s
	}
	cut := MaxChapterTitle
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut])
}

// ---- 1. Podcasting 2.0 JSON chapters ----

// ParseJSONChapters reads a JSON chapters file (chapters[].startTime in
// seconds, title; toc: false ones are left out).
func ParseJSONChapters(b []byte) ([]Chapter, error) {
	var doc struct {
		Chapters []struct {
			StartTime any    `json:"startTime"`
			Title     string `json:"title"`
			TOC       *bool  `json:"toc"`
		} `json:"chapters"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("not a chapters file: %w", err)
	}
	var chs []Chapter
	for _, c := range doc.Chapters {
		if c.TOC != nil && !*c.TOC {
			continue
		}
		var sec float64
		switch v := c.StartTime.(type) {
		case float64:
			sec = v
		case string: // some generators quote it
			f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if err != nil {
				continue
			}
			sec = f
		default:
			continue
		}
		if math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 || sec > 100*3600 {
			continue
		}
		chs = append(chs, Chapter{Start: time.Duration(sec * float64(time.Second)), Title: c.Title})
	}
	return chs, nil
}

// MaxChaptersJSON is the most of a chapters file read.
const MaxChaptersJSON = 2 << 20

// FetchChapters downloads and reads an item's JSON chapters, with the
// episodes' client and User-Agent, trying again (as downloads do) when the
// host times out or the connection breaks.
func FetchChapters(ctx context.Context, hc *http.Client, u string) ([]Chapter, error) {
	var last error
	for try := 0; try <= Retries; try++ {
		if try > 0 {
			if err := wait(ctx, RetryWait(try-1)); err != nil {
				return nil, err
			}
		}
		b, err := fetchAll(ctx, hc, u)
		if err == nil {
			return ParseJSONChapters(b)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		last = err
		var he *HostError
		if !errors.As(err, &he) {
			return nil, err
		}
		switch k := he.Kind(); {
		case k == KindCut, k == KindTimeout, k == KindRefused, k == KindConnect,
			he.Status == http.StatusTooManyRequests, he.Status >= 500:
		default:
			return nil, retried(err, try+1) // the host's answer: no point asking again
		}
	}
	return nil, retried(last, Retries+1)
}

func fetchAll(ctx context.Context, hc *http.Client, u string) ([]byte, error) {
	resp, err := Get(ctx, hc, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxChaptersJSON))
	if err != nil {
		return nil, &HostError{URL: u, Err: fmt.Errorf("%w: %v", ErrCut, err)}
	}
	return b, nil
}

// ---- 2. ID3v2 CHAP frames ----

// MaxID3Tag is the largest ID3 tag read (cover art makes them big).
const MaxID3Tag = 32 << 20

// ID3ChaptersFile reads the chapters (ID3v2.3 and 2.4 CHAP frames, with
// their TIT2 titles) at the start of an MP3. None: nil, nil.
func ID3ChaptersFile(p string) ([]Chapter, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ID3Chapters(f)
}

// ID3Chapters reads the chapters of the ID3v2 tag r starts with. When a
// top-level CTOC lists chapters, only those are taken.
func ID3Chapters(r io.Reader) ([]Chapter, error) {
	var h [10]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil, nil // shorter than a tag header: no tag
	}
	if string(h[:3]) != "ID3" {
		return nil, nil
	}
	ver, flags := h[3], h[5]
	if ver != 3 && ver != 4 {
		return nil, nil // v2.2 has no chapters
	}
	size, ok := syncsafe(h[6:10])
	if !ok || size > MaxID3Tag {
		return nil, errors.New("bad ID3 tag size")
	}
	tag := make([]byte, size)
	if _, err := io.ReadFull(r, tag); err != nil {
		return nil, fmt.Errorf("ID3 tag cut short: %w", err)
	}
	if ver == 3 && flags&0x80 != 0 { // the whole tag unsynchronised
		tag = unsync(tag)
	}
	if flags&0x40 != 0 { // an extended header: passed over
		if len(tag) < 4 {
			return nil, nil
		}
		var n int
		if ver == 3 {
			n = int(binary.BigEndian.Uint32(tag)) + 4
		} else {
			s, ok := syncsafe(tag[:4])
			if !ok {
				return nil, nil
			}
			n = s
		}
		if n > len(tag) || n < 4 {
			return nil, nil
		}
		tag = tag[n:]
	}
	var chs []id3Chap
	var toc []string // a top-level CTOC's chapters
	for _, fr := range id3Frames(tag, ver) {
		switch fr.id {
		case "CHAP":
			if c, ok := parseCHAP(fr.data, ver); ok {
				chs = append(chs, c)
			}
		case "CTOC":
			if ids, top := parseCTOC(fr.data); top && toc == nil {
				toc = ids
			}
		}
	}
	keep := map[string]bool{}
	for _, id := range toc {
		keep[id] = true
	}
	var out []Chapter
	for _, c := range chs {
		if len(keep) == 0 || keep[c.id] {
			out = append(out, c.Chapter)
		}
	}
	return out, nil
}

type id3Chap struct {
	Chapter
	id string
}

type id3Frame struct {
	id   string
	data []byte
}

// id3Frames splits b into its frames (up to the padding), each frame's
// data undone of 2.4's per-frame unsynchronisation and data length
// indicator; compressed or encrypted frames are left out.
func id3Frames(b []byte, ver byte) []id3Frame {
	var out []id3Frame
	for len(b) >= 10 && b[0] != 0 {
		id := string(b[:4])
		var size int
		if ver == 4 {
			s, ok := syncsafe(b[4:8])
			if !ok {
				break
			}
			size = s
		} else {
			size = int(binary.BigEndian.Uint32(b[4:8]))
		}
		fl := binary.BigEndian.Uint16(b[8:10])
		if size < 0 || size > len(b)-10 {
			break
		}
		data := b[10 : 10+size]
		b = b[10+size:]
		if ver == 4 {
			if fl&0x000C != 0 { // compressed, encrypted
				continue
			}
			if fl&0x0002 != 0 {
				data = unsync(data)
			}
			if fl&0x0001 != 0 && len(data) >= 4 { // a data length indicator
				data = data[4:]
			}
		} else if fl&0x00C0 != 0 { // 2.3: compressed, encrypted
			continue
		}
		out = append(out, id3Frame{id, data})
	}
	return out
}

// parseCHAP reads a CHAP frame: its element id, start and end (ms), byte
// offsets, then sub-frames (its TIT2 is the title).
func parseCHAP(b []byte, ver byte) (id3Chap, bool) {
	i := bytes.IndexByte(b, 0)
	if i < 0 || len(b) < i+1+16 {
		return id3Chap{}, false
	}
	c := id3Chap{id: string(b[:i])}
	start := binary.BigEndian.Uint32(b[i+1:])
	c.Start = time.Duration(start) * time.Millisecond
	for _, sub := range id3Frames(b[i+1+16:], ver) {
		if sub.id == "TIT2" {
			c.Title = id3Text(sub.data)
			break
		}
	}
	return c, true
}

// parseCTOC reads a CTOC frame: its child element ids, and whether it's
// the top-level one.
func parseCTOC(b []byte) (ids []string, top bool) {
	i := bytes.IndexByte(b, 0)
	if i < 0 || len(b) < i+3 {
		return nil, false
	}
	flags, n := b[i+1], int(b[i+2])
	rest := b[i+3:]
	for k := 0; k < n; k++ {
		j := bytes.IndexByte(rest, 0)
		if j < 0 {
			ids = append(ids, string(rest))
			break
		}
		ids = append(ids, string(rest[:j]))
		rest = rest[j+1:]
	}
	return ids, flags&0x02 != 0
}

// id3Text decodes a text frame: its encoding byte, then the text.
func id3Text(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	enc, b := b[0], b[1:]
	var s string
	switch enc {
	case 0: // ISO-8859-1
		r := make([]rune, 0, len(b))
		for _, c := range b {
			if c == 0 {
				break
			}
			r = append(r, rune(c))
		}
		s = string(r)
	case 1, 2: // UTF-16 with a BOM; UTF-16BE
		be := enc == 2
		if len(b) >= 2 && enc == 1 {
			switch {
			case b[0] == 0xFE && b[1] == 0xFF:
				be, b = true, b[2:]
			case b[0] == 0xFF && b[1] == 0xFE:
				be, b = false, b[2:]
			}
		}
		u := make([]uint16, 0, len(b)/2)
		for k := 0; k+1 < len(b); k += 2 {
			var c uint16
			if be {
				c = uint16(b[k])<<8 | uint16(b[k+1])
			} else {
				c = uint16(b[k+1])<<8 | uint16(b[k])
			}
			if c == 0 {
				break
			}
			u = append(u, c)
		}
		s = string(utf16.Decode(u))
	default: // 3: UTF-8
		if i := bytes.IndexByte(b, 0); i >= 0 {
			b = b[:i]
		}
		s = string(b)
	}
	return s
}

func syncsafe(b []byte) (int, bool) {
	n := 0
	for _, c := range b[:4] {
		if c&0x80 != 0 {
			return 0, false
		}
		n = n<<7 | int(c)
	}
	return n, true
}

// unsync undoes unsynchronisation: FF 00 becomes FF.
func unsync(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		if b[i] == 0xFF && i+1 < len(b) && b[i+1] == 0 {
			i++
		}
	}
	return out
}

// ---- 3. timestamps in the show notes ----

// "00:12:34 Topic", "12:34 – Topic", "(1:02:03) Topic", "[12:34] Topic"
var noteStamp = regexp.MustCompile(`^[(\[]?((?:\d{1,2}:)?\d{1,2}:\d{2})[)\]]?\s*(?:[-–—:|•.]\s*)?(\S.*)$`)

// NotesChapters reads chapters from timestamps at the start of the show
// notes' lines (notes as the feed has them: HTML or text). Only when there
// are at least 3, each later than the last, and (with a duration) all
// within the episode.
func NotesChapters(notes string, duration time.Duration) []Chapter {
	var chs []Chapter
	for _, line := range strings.Split(PlainText(notes), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "•"))
		m := noteStamp.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		at, ok := parseStamp(m[1])
		if !ok {
			continue
		}
		if len(chs) > 0 && at <= chs[len(chs)-1].Start {
			return nil // out of order: not a list of chapters
		}
		if duration > 0 && at >= duration {
			return nil
		}
		chs = append(chs, Chapter{Start: at, Title: m[2]})
	}
	if len(chs) < 3 {
		return nil
	}
	return chs
}

// parseStamp reads "m:ss", "mm:ss" or "h:mm:ss".
func parseStamp(s string) (time.Duration, bool) {
	parts := strings.Split(s, ":")
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return 0, false
		}
		n[i] = v
	}
	var h, m, sec int
	if len(parts) == 3 {
		h, m, sec = n[0], n[1], n[2]
		if m >= 60 {
			return 0, false
		}
	} else {
		m, sec = n[0], n[1]
	}
	if sec >= 60 {
		return 0, false
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(sec)*time.Second, true
}
