// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"crypto/md5"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

type bitReader struct {
	b  []byte
	at int // in bits
}

func (r *bitReader) read(n int) (v uint64) {
	for range n {
		v = v<<1 | uint64(r.b[r.at/8]>>(7-r.at%8)&1)
		r.at++
	}
	return v
}

func (r *bitReader) signed(n int) int64 { return int64(r.read(n)<<(64-n)) >> (64 - n) }

// decodeFLAC reads what EncodeFLAC writes, by the format's description and
// not by the encoder's code, and checks every checksum.
func decodeFLAC(t *testing.T, b []byte) (x []int16, comments []string) {
	t.Helper()
	if string(b[:4]) != "fLaC" {
		t.Fatal("no fLaC")
	}
	var sum []byte
	total := 0
	for at, last := 4, false; !last; {
		last = b[at]&0x80 != 0
		typ, n := b[at]&0x7f, int(b[at+1])<<16|int(b[at+2])<<8|int(b[at+3])
		d := b[at+4 : at+4+n]
		switch typ {
		case 0:
			r := &bitReader{b: d, at: 80}
			if rate, ch, bps := r.read(20), r.read(3), r.read(5); rate != 44100 || ch != 0 || bps != 15 {
				t.Fatalf("stream info: %d Hz, %d, %d", rate, ch, bps)
			}
			total, sum = int(r.read(36)), d[18:34]
		case 4:
			str := func() string {
				n := binary.LittleEndian.Uint32(d)
				s := string(d[4 : 4+n])
				d = d[4+n:]
				return s
			}
			str()
			n := binary.LittleEndian.Uint32(d)
			d = d[4:]
			for range n {
				comments = append(comments, str())
			}
		}
		if at += 4 + n; last {
			b = b[at:]
		}
	}
	for frame := 0; len(b) > 0; frame++ {
		r := &bitReader{b: b}
		if r.read(16) != 0xFFF8 {
			t.Fatalf("frame %d: no sync", frame)
		}
		size := r.read(4)
		if r.read(4) != 9 || r.read(4) != 0 || r.read(3) != 4 || r.read(1) != 0 {
			t.Fatalf("frame %d: header", frame)
		}
		num := []rune(string(b[4:min(8, len(b))]))[0]
		if int(num) != frame {
			t.Fatalf("frame %d is numbered %d", frame, num)
		}
		r.at += 8 * len(string(num))
		block := 4096
		if size == 7 {
			block = int(r.read(16)) + 1
		}
		if head := b[:r.at/8]; byte(r.read(8)) != crc8(head) {
			t.Fatalf("frame %d: header checksum", frame)
		}
		r.read(1)
		typ := int(r.read(6))
		r.read(1)
		s := make([]int64, 0, block)
		if typ == 1 {
			for range block {
				s = append(s, r.signed(16))
			}
		} else {
			order := 0
			if typ >= 32 {
				order = typ - 31
			} else if typ != 8 {
				t.Fatalf("frame %d: subframe type %d", frame, typ)
			}
			for range order {
				s = append(s, r.signed(16))
			}
			var coef []int64
			shift := 0
			if order > 0 {
				prec := int(r.read(4)) + 1
				shift = int(r.signed(5))
				for range order {
					coef = append(coef, r.signed(prec))
				}
			}
			if r.read(2) != 1 {
				t.Fatal("coding method")
			}
			part := int(r.read(4))
			for i := range 1 << part {
				n, k := block>>part, int(r.read(5))
				if i == 0 {
					n -= order
				}
				for range n {
					q := uint64(0)
					for r.read(1) == 0 {
						q++
					}
					u := q<<k | r.read(k)
					v := int64(u>>1) ^ -int64(u&1)
					p := int64(0)
					for j, c := range coef {
						p += c * s[len(s)-1-j]
					}
					s = append(s, v+p>>shift)
				}
			}
		}
		r.at = (r.at + 7) / 8 * 8
		if body := b[:r.at/8]; uint16(r.read(16)) != crc16(body) {
			t.Fatalf("frame %d: checksum", frame)
		}
		for _, v := range s {
			x = append(x, int16(v))
		}
		b = b[r.at/8:]
	}
	h := md5.New()
	binary.Write(h, binary.LittleEndian, x)
	if len(x) != total || !slices.Equal(h.Sum(nil), sum) {
		t.Fatalf("%d samples of %d, or the MD5 differs", len(x), total)
	}
	return x, comments
}

func TestFLAC(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	noise := func(n int, level float64) []int16 {
		x := make([]int16, n)
		for i := range x {
			x[i] = int16(max(min(r.NormFloat64()*level, 32767), -32768))
		}
		return x
	}
	sine := make([]int16, 10000)
	for i := range sine {
		sine[i] = int16(32767 * math.Sin(float64(i)/20))
	}
	square := make([]int16, 9001)
	for i := range square {
		square[i] = 32767
		if i/7%2 == 0 {
			square[i] = -32768
		}
	}
	spike := make([]int16, 8192)
	spike[5000], spike[5001] = 32767, -32768
	in := map[string][]int16{"silence": make([]int16, 5000), "quiet": noise(4097, 1), "loud": noise(20000, 30000),
		"sine": sine, "square": square, "spike": spike, "one block": noise(4096, 900), "a short last block": noise(4096+3, 900),
		"over 2048 frames' numbers": noise(130*4096, 100)}
	for _, n := range Noises {
		x, err := n.Samples(5)
		if err != nil {
			t.Fatal(err)
		}
		in[n.ID] = x
	}
	tool, _ := exec.LookPath("flac") // the reference decoder, where there is one
	for name, x := range in {
		b, err := EncodeFLAC(x, Rate, "TITLE="+name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, comments := decodeFLAC(t, b)
		if !slices.Equal(got, x) {
			t.Errorf("%s: the samples differ", name)
		}
		if !slices.Equal(comments, []string{"TITLE=" + name}) {
			t.Errorf("%s: comments %q", name, comments)
		}
		if tool != "" {
			p := filepath.Join(t.TempDir(), "x.flac")
			os.WriteFile(p, b, 0o644)
			if out, err := exec.Command(tool, "-t", "-w", p).CombinedOutput(); err != nil {
				t.Errorf("%s: flac -t: %v\n%s", name, err, out)
			}
		}
		t.Logf("%s: %.0f%% of the samples' size (flac checked: %v)", name, 100*float64(len(b))/float64(2*len(x)), tool != "")
	}
	if _, err := EncodeFLAC(make([]int16, 100), Rate); err == nil {
		t.Error("100 samples were encoded")
	}
}
