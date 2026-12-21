// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// tone is secs of a 220 Hz sine, mono, 44.1 kHz.
func tone(secs float64) []int16 {
	x := make([]int16, int(secs*44100))
	for i := range x {
		x[i] = int16(0.5 * 32767 * math.Sin(2*math.Pi*220*float64(i)/44100))
	}
	return x
}

// wavOf is x as a 16-bit mono WAV, with a LIST chunk before its data.
func wavOf(x []int16) []byte {
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF\x00\x00\x00\x00WAVEfmt ")
	le(uint32(16))
	le(uint16(1))
	le(uint16(1))
	le(uint32(44100))
	le(uint32(88200))
	le(uint16(2))
	le(uint16(16))
	b.WriteString("LIST")
	le(uint32(5))
	b.WriteString("INFOx\x00") // odd: padded
	b.WriteString("data")
	le(uint32(2 * len(x)))
	le(x)
	o := b.Bytes()
	binary.LittleEndian.PutUint32(o[4:], uint32(len(o)-8))
	return o
}

func TestRepeatWAV(t *testing.T) {
	x := tone(1)
	in := wavOf(x)
	out, err := repeatWAV(in, 30)
	if err != nil {
		t.Fatal(err)
	}
	if string(out[:4]) != "RIFF" || int(binary.LittleEndian.Uint32(out[4:])) != len(out)-8 {
		t.Fatal("RIFF size")
	}
	w, ok := wavParse(bytes.NewReader(out), int64(len(out)), true)
	if !ok || w.rate != 44100 || w.blockAlign != 2 || w.dataSize != int64(30*2*len(x)) {
		t.Fatalf("%+v %v", w, ok)
	}
	data := out[w.dataAt : w.dataAt+w.dataSize]
	one := in[len(in)-2*len(x):]
	for i := range 30 {
		if !bytes.Equal(data[i*len(one):(i+1)*len(one)], one) {
			t.Fatalf("copy %d differs", i)
		}
	}
	if len(w.chunks) != 2 || string(w.chunks[1][:4]) != "LIST" || len(w.chunks[1]) != 14 {
		t.Errorf("the other chunks: %d", len(w.chunks))
	}
	p := filepath.Join(t.TempDir(), "r.wav")
	os.WriteFile(p, out, 0o644)
	if s, ok := Duration(p, ".wav"); !ok || s != 30 {
		t.Errorf("duration %v %v", s, ok)
	}
	if _, err := repeatWAV([]byte("RIFFxxxxWAVE"), 2); err == nil {
		t.Error("a WAV with no data repeated")
	}
}

func TestCodedNumber(t *testing.T) {
	for n, want := range map[uint64][]byte{
		0: {0}, 0x7f: {0x7f}, 0x80: {0xc2, 0x80}, 0x7ff: {0xdf, 0xbf}, 0x800: {0xe0, 0xa0, 0x80},
		0xffff: {0xef, 0xbf, 0xbf}, 0x10000: {0xf0, 0x90, 0x80, 0x80},
		1<<36 - 1: {0xfe, 0xbf, 0xbf, 0xbf, 0xbf, 0xbf, 0xbf},
	} {
		if got := codedNumber(n); !bytes.Equal(got, want) {
			t.Errorf("%#x: % x, want % x", n, got, want)
		}
	}
}

// checkRepeatedFLAC checks b is a valid variable block size stream of
// total samples: every frame's header and CRCs, its numbers, the stream
// info's sizes and its MD5 zero.
func checkRepeatedFLAC(t *testing.T, b []byte, total int64) {
	t.Helper()
	rate, got, ok := flacInfo(bytes.NewReader(b))
	if !ok || rate != 44100 || got != total {
		t.Fatalf("stream info: %d Hz, %d samples, want %d", rate, got, total)
	}
	if !bytes.Equal(b[26:42], make([]byte, 16)) {
		t.Error("MD5 not zero")
	}
	at := 4
	for last := false; !last; {
		last = b[at]&0x80 != 0
		if b[at]&0x7f == 3 {
			t.Error("a seek table left in")
		}
		at += 4 + (int(b[at+1])<<16 | int(b[at+2])<<8 | int(b[at+3]))
	}
	frames, err := flacFrames(b, at)
	if err != nil {
		t.Fatal(err)
	}
	minB, maxB := int(binary.BigEndian.Uint16(b[8:])), int(binary.BigEndian.Uint16(b[10:]))
	sample := int64(0)
	for i, f := range frames {
		if b[f.at+1] != 0xf9 {
			t.Fatalf("frame %d: not variable block size", i)
		}
		// the number it holds
		nb := b[f.at+f.numberStart : f.at+f.numberStart+f.numberLen]
		if !bytes.Equal(nb, codedNumber(uint64(sample))) {
			t.Fatalf("frame %d: number % x, want sample %d", i, nb, sample)
		}
		if f.blockSize < minB || f.blockSize > maxB {
			t.Fatalf("frame %d: block %d outside %d..%d", i, f.blockSize, minB, maxB)
		}
		sample += int64(f.blockSize)
	}
	if sample != total {
		t.Errorf("frames hold %d samples, want %d", sample, total)
	}
}

func TestRepeatFLAC(t *testing.T) {
	x := tone(1) // 10 frames of 4096 and a last one of 3140
	in, err := EncodeFLAC(x, 44100, "TITLE=Tone")
	if err != nil {
		t.Fatal(err)
	}
	out, err := repeatFLAC(in, 30)
	if err != nil {
		t.Fatal(err)
	}
	checkRepeatedFLAC(t, out, 30*44100)
	if !bytes.Contains(out, []byte("TITLE=Tone")) {
		t.Error("the tags lost")
	}
	if _, err := repeatFLAC(in[:100], 2); err == nil {
		t.Error("a cut file repeated")
	}
	want := slices.Repeat(x, 30)
	if got, ok := decodeWithTool(t, out, 1); ok && !slices.Equal(got, want) {
		t.Error("the decoded samples aren't the file's, 30 times")
	}
}

// A stereo 24-bit FLAC with a seek table, from the reference tools.
func TestRepeatFLACOthers(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "in.flac")
	cmd := exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=220:sample_rate=44100:duration=1.5",
		"-ac", "2", "-sample_fmt", "s32", "-bits_per_raw_sample", "24", "-c:a", "flac", p)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	in, _ := os.ReadFile(p)
	out, err := repeatFLAC(in, 20)
	if err != nil {
		t.Fatal(err)
	}
	checkRepeatedFLAC(t, out, 20*66150)
	a, ok1 := decodeWithTool(t, in, 2)
	b, ok2 := decodeWithTool(t, out, 2)
	if ok1 && ok2 && !slices.Equal(b, slices.Repeat(a, 20)) {
		t.Error("the decoded samples aren't the file's, 20 times")
	}
}

// decodeWithTool decodes a FLAC to 16-bit samples with ffmpeg, where
// there is one (and checks it decodes without errors).
func decodeWithTool(t *testing.T, b []byte, ch int) ([]int16, bool) {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, false
	}
	p := filepath.Join(t.TempDir(), "d.flac")
	os.WriteFile(p, b, 0o644)
	cmd := exec.Command(ff, "-v", "error", "-xerror", "-i", p, "-f", "s16le", "-ac", string(rune('0'+ch)), "-")
	var errb bytes.Buffer
	cmd.Stderr = &errb
	raw, err := cmd.Output()
	if err != nil || errb.Len() > 0 {
		t.Fatalf("ffmpeg: %v %s", err, errb.String())
	}
	x := make([]int16, len(raw)/2)
	binary.Read(bytes.NewReader(raw), binary.LittleEndian, x)
	return x, true
}

func TestDuration(t *testing.T) {
	dir := t.TempDir()
	fl, _ := EncodeFLAC(tone(1.5), 44100)
	os.WriteFile(filepath.Join(dir, "a.flac"), fl, 0o644)
	os.WriteFile(filepath.Join(dir, "a.wav"), wavOf(tone(2)), 0o644)
	os.WriteFile(filepath.Join(dir, "x.mp3"), []byte("not an mp3"), 0o644)
	for f, want := range map[string]float64{"a.flac": 1.5, "a.wav": 2} {
		if s, ok := Duration(filepath.Join(dir, f), filepath.Ext(f)); !ok || math.Abs(s-want) > 1e-9 {
			t.Errorf("%s: %v %v", f, s, ok)
		}
	}
	if _, ok := Duration(filepath.Join(dir, "x.mp3"), ".mp3"); ok {
		t.Error("a duration for a file that isn't one")
	}
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg for the lossy kinds")
	}
	for _, c := range []struct{ name, codec string }{
		{"b.mp3", "libmp3lame"}, {"b.ogg", "libvorbis"}, {"b.opus", "libopus"}, {"b.m4a", "aac"},
		{"b.aac", "aac"}, {"b.aiff", "pcm_s16be"},
	} {
		p := filepath.Join(dir, c.name)
		cmd := exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=220:duration=2", "-c:a", c.codec, p)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("%s: no encoder here (%s)", c.name, strings.TrimSpace(string(out)))
			continue
		}
		if s, ok := Duration(p, filepath.Ext(p)); !ok || math.Abs(s-2) > 0.1 {
			t.Errorf("%s: %v %v", c.name, s, ok)
		}
	}
}

func TestFolderShort(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("QUAVER_CACHE_DIR", t.TempDir())
	fl, _ := EncodeFLAC(tone(1), 44100)
	os.WriteFile(filepath.Join(dir, "Beep.flac"), fl, 0o644)
	os.WriteFile(filepath.Join(dir, "Blip.wav"), wavOf(tone(0.5)), 0o644)
	long, _ := EncodeFLAC(tone(5), 44100)
	os.WriteFile(filepath.Join(dir, "Long.flac"), long, 0o644)
	if ff, err := exec.LookPath("ffmpeg"); err == nil {
		exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=220:duration=1",
			"-c:a", "libmp3lame", filepath.Join(dir, "Ping.mp3")).Run()
	}
	all, err := folder(dir)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Sound{}
	for _, s := range all {
		by[s.Name] = s
	}
	for name, n := range map[string]int{"Beep": 30, "Blip": 60} {
		s := by[name]
		if !strings.HasSuffix(s.Version, "-x"+strconv.Itoa(n)) || s.Note != "" {
			t.Errorf("%s: version %q note %q", name, s.Version, s.Note)
		}
		p, err := s.File(context.Background(), nil)
		if err != nil || !strings.HasPrefix(p, CacheDir()) {
			t.Fatalf("%s: %q %v", name, p, err)
		}
		secs, ok := Duration(p, s.Ext)
		if !ok || secs < LongLoop || secs > LongLoop+1 {
			t.Errorf("%s: %v s repeated", name, secs)
		}
		if p2, _ := s.File(context.Background(), nil); p2 != p {
			t.Errorf("%s: made again", name)
		}
	}
	if s := by["Long"]; strings.Contains(s.Version, "-x") {
		t.Errorf("a 5 s file repeated: %q", s.Version)
	}
	if s, ok := by["Ping"]; ok && s.Note != noteShort {
		t.Errorf("a 1 s MP3's note: %q", s.Note)
	}
}
