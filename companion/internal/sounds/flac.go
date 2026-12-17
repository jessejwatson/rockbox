// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"math"
	"math/bits"
	"runtime"
	"sync"
)

// A FLAC encoder for the generated noises: mono, 16-bit, in pure Go. FLAC
// is what the player loops exactly (SFS-T01): no padding, and every sample
// comes back as it was. Frames of flacBlock samples, each predicted by the
// best of linear predictors up to flacOrder, the rest Rice-coded.

const (
	flacBlock   = 4096
	flacOrder   = 8
	flacPrec    = 14 // bits of a predictor's coefficient
	flacMaxPart = 6  // Rice partitions: up to 2^6 a frame
)

// bitWriter writes bits, the highest first.
type bitWriter struct {
	b   []byte
	acc uint64
	n   uint // bits in acc, under 8 between writes
}

func (w *bitWriter) write(v uint64, n uint) { // n up to 56
	w.acc = w.acc<<n | v&(1<<n-1)
	for w.n += n; w.n >= 8; w.n -= 8 {
		w.b = append(w.b, byte(w.acc>>(w.n-8)))
	}
}

func (w *bitWriter) signed(v int64, n uint) { w.write(uint64(v), n) }

func (w *bitWriter) align() {
	if w.n > 0 {
		w.write(0, 8-w.n)
	}
}

func (w *bitWriter) rice(v int32, k uint) {
	u := uint32(v<<1) ^ uint32(v>>31)
	q := u >> k
	for ; q >= 32; q -= 32 {
		w.write(0, 32)
	}
	w.write(1, uint(q)+1)
	w.write(uint64(u), k)
}

func crc8(b []byte) byte {
	c := byte(0)
	for _, x := range b {
		c ^= x
		for range 8 {
			if c&0x80 != 0 {
				c = c<<1 ^ 0x07
			} else {
				c <<= 1
			}
		}
	}
	return c
}

var crc16Table = func() (t [256]uint16) {
	for i := range t {
		c := uint16(i) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x8005
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return t
}()

func crc16(b []byte) uint16 {
	c := uint16(0)
	for _, x := range b {
		c = c<<8 ^ crc16Table[byte(c>>8)^x]
	}
	return c
}

// EncodeFLAC is mono samples as a FLAC file, with Vorbis comments
// ("TITLE=Brown noise").
func EncodeFLAC(x []int16, rate int, comments ...string) ([]byte, error) {
	if len(x) < flacBlock || rate != 44100 { // the first frame's header says the block size; one rate is all the noises need
		return nil, errors.New("flac: at least 4096 samples, at 44.1 kHz")
	}
	le := make([]byte, 2*len(x))
	for i, v := range x {
		binary.LittleEndian.PutUint16(le[2*i:], uint16(v))
	}
	sum := md5.Sum(le)

	done := make([][]byte, (len(x)+flacBlock-1)/flacBlock) // the frames don't depend on each other
	var wg sync.WaitGroup
	workers := runtime.GOMAXPROCS(0)
	for w := range workers {
		wg.Go(func() {
			for n := w; n < len(done); n += workers {
				done[n] = flacFrame(x[n*flacBlock:min((n+1)*flacBlock, len(x))], n)
			}
		})
	}
	wg.Wait()
	var frames []byte
	smallest, largest := math.MaxInt, 0
	for _, f := range done {
		smallest, largest = min(smallest, len(f)), max(largest, len(f))
		frames = append(frames, f...)
	}

	w := &bitWriter{b: []byte("fLaC")}
	w.write(0, 8) // STREAMINFO
	w.write(34, 24)
	w.write(flacBlock, 16)
	w.write(flacBlock, 16)
	w.write(uint64(smallest), 24)
	w.write(uint64(largest), 24)
	w.write(uint64(rate), 20)
	w.write(0, 3)  // channels - 1
	w.write(15, 5) // bits - 1
	w.write(uint64(len(x)), 36)
	w.b = append(w.b, sum[:]...)

	var vc bytes.Buffer
	str := func(s string) { binary.Write(&vc, binary.LittleEndian, uint32(len(s))); vc.WriteString(s) }
	str("Quaver")
	binary.Write(&vc, binary.LittleEndian, uint32(len(comments)))
	for _, c := range comments {
		str(c)
	}
	w.write(0x80|4, 8) // VORBIS_COMMENT, the last block
	w.write(uint64(vc.Len()), 24)
	return append(append(w.b, vc.Bytes()...), frames...), nil
}

// flacFrame is one frame: frame number n, of the samples x.
func flacFrame(x []int16, n int) []byte {
	w := &bitWriter{}
	w.write(0xFFF8, 16) // sync, fixed block size
	if len(x) == flacBlock {
		w.write(12, 4) // 4096
	} else {
		w.write(7, 4) // 16 bits, below
	}
	w.write(9, 4) // 44.1 kHz
	w.write(0, 4) // mono
	w.write(4, 3) // 16-bit
	w.write(0, 1)
	// the frame's number, as UTF-8 writes a code point
	w.b = append(w.b, string(rune(n))...)
	if len(x) != flacBlock {
		w.write(uint64(len(x)-1), 16)
	}
	w.write(uint64(crc8(w.b)), 8)

	s := make([]int32, len(x))
	for i, v := range x {
		s[i] = int32(v)
	}
	best := func() *bitWriter { // as they are
		v := &bitWriter{}
		v.write(1<<1, 8)
		for _, y := range s {
			v.signed(int64(y), 16)
		}
		return v
	}()
	bits := func(v *bitWriter) int { return 8*len(v.b) + int(v.n) }
	for _, p := range predictors(s) {
		if v := p.subframe(s); v != nil && bits(v) < bits(best) {
			best = v
		}
	}
	for _, b := range best.b {
		w.write(uint64(b), 8)
	}
	if best.n > 0 {
		w.write(best.acc&(1<<best.n-1), best.n)
	}
	w.align()
	w.write(uint64(crc16(w.b)), 16)
	return w.b
}

// predictor guesses a sample from the ones before: the sum of
// coef[j]·x[i-1-j], shifted right.
type predictor struct {
	coef  []int32
	shift uint
}

// predictors are linear predictors fitted to x, of orders 1, 2, 4 and
// flacOrder (Levinson-Durbin on the windowed samples), and none at all.
func predictors(x []int32) []predictor {
	out := []predictor{{}}
	n := len(x)
	if n <= flacOrder {
		return out
	}
	win := make([]float64, n)
	for i, v := range x { // a Welch window
		t := (float64(i) - float64(n-1)/2) / (float64(n+1) / 2)
		win[i] = float64(v) * (1 - t*t)
	}
	var r [flacOrder + 1]float64
	for lag := range r {
		for i := lag; i < n; i++ {
			r[lag] += win[i] * win[i-lag]
		}
	}
	if r[0] == 0 {
		return out
	}
	e := r[0]
	var a [flacOrder]float64
	for i := range flacOrder {
		k := r[i+1]
		for j := range i {
			k -= a[j] * r[i-j]
		}
		k /= e
		prev := a
		a[i] = k
		for j := range i {
			a[j] = prev[j] - k*prev[i-1-j]
		}
		if e *= 1 - k*k; e <= 0 {
			break
		}
		if (i+1)&i != 0 { // the orders between make hardly any difference
			continue
		}
		if p, ok := quantize(a[:i+1]); ok {
			out = append(out, p)
		}
	}
	return out
}

// quantize makes coefficients whole numbers of flacPrec bits.
func quantize(a []float64) (predictor, bool) {
	most := 0.0
	for _, c := range a {
		most = max(most, math.Abs(c))
	}
	if most == 0 {
		return predictor{}, false
	}
	_, exp := math.Frexp(most) // most < 2^exp
	shift := min(flacPrec-1-exp, 15)
	if shift < 0 {
		return predictor{}, false
	}
	p := predictor{shift: uint(shift)}
	const lim = 1<<(flacPrec-1) - 1
	carry := 0.0 // each one's rounding is made up for in the next
	for _, c := range a {
		v := c*float64(int(1)<<shift) + carry
		q := min(max(math.Round(v), -lim), lim)
		carry = v - q
		p.coef = append(p.coef, int32(q))
	}
	return p, true
}

// subframe is x coded with the predictor; nil if it can't be.
func (p predictor) subframe(x []int32) *bitWriter {
	order := len(p.coef)
	res := make([]int32, len(x)-order)
	for i := order; i < len(x); i++ {
		sum := int64(0)
		for j, c := range p.coef {
			sum += int64(c) * int64(x[i-1-j])
		}
		res[i-order] = x[i] - int32(sum>>p.shift)
	}
	w := &bitWriter{}
	if order == 0 {
		w.write(8<<1, 8) // FIXED, order 0: what's left is the samples
	} else {
		w.write(uint64(32|(order-1))<<1, 8)
		for _, v := range x[:order] {
			w.signed(int64(v), 16)
		}
		w.write(flacPrec-1, 4)
		w.signed(int64(p.shift), 5)
		for _, c := range p.coef {
			w.signed(int64(c), flacPrec)
		}
	}
	if !writeResidual(w, res, len(x), order) {
		return nil
	}
	return w
}

// writeResidual Rice-codes what the predictor missed, in as many partitions
// as makes it smallest.
func writeResidual(w *bitWriter, res []int32, block, order int) bool {
	best, bestPart := math.MaxInt, -1
	var ks [1 << flacMaxPart]uint
	for part := 0; part <= flacMaxPart; part++ {
		if block%(1<<part) != 0 || block>>part <= order {
			break
		}
		total := 0
		var k [1 << flacMaxPart]uint
		at := 0
		for i := range 1 << part {
			n := block >> part
			if i == 0 {
				n -= order
			}
			var bitsN int
			k[i], bitsN = riceParam(res[at : at+n])
			total += 5 + bitsN
			at += n
		}
		if total < best {
			best, bestPart, ks = total, part, k
		}
	}
	if bestPart < 0 {
		return false
	}
	w.write(1, 2) // 5-bit parameters
	w.write(uint64(bestPart), 4)
	at := 0
	for i := range 1 << bestPart {
		n := block >> bestPart
		if i == 0 {
			n -= order
		}
		w.write(uint64(ks[i]), 5)
		for _, v := range res[at : at+n] {
			w.rice(v, ks[i])
		}
		at += n
	}
	return true
}

// riceParam is the parameter that codes res in the fewest bits, and how many.
func riceParam(res []int32) (uint, int) {
	sum := uint64(0)
	for _, v := range res {
		sum += uint64(uint32(v<<1) ^ uint32(v>>31))
	}
	guess := 0
	if len(res) > 0 {
		guess = bits.Len64(sum / uint64(len(res)))
	}
	best, at := math.MaxInt, uint(0)
	for k := max(guess-2, 0); k <= min(guess+1, 30); k++ {
		n := len(res) * (k + 1)
		for _, v := range res {
			n += int((uint32(v<<1) ^ uint32(v>>31)) >> k)
		}
		if n < best {
			best, at = n, uint(k)
		}
	}
	return at, best
}
