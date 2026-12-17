// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import "math"

// biquad is a second-order filter.
type biquad struct{ b0, b1, b2, a1, a2, z1, z2 float64 }

func (f *biquad) next(x float64) float64 {
	y := f.b0*x + f.z1
	f.z1 = f.b1*x - f.a1*y + f.z2
	f.z2 = f.b2*x - f.a2*y
	return y
}

// kWeighting is ITU-R BS.1770's pair of filters (a shelf for the head, and
// a high-pass), for any sample rate.
func kWeighting(rate float64) (shelf, hp *biquad) {
	const f1, g, q1 = 1681.974450955533, 3.999843853973347, 0.7071752369554196
	k := math.Tan(math.Pi * f1 / rate)
	vh := math.Pow(10, g/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q1 + k*k
	shelf = &biquad{b0: (vh + vb*k/q1 + k*k) / a0, b1: 2 * (k*k - vh) / a0, b2: (vh - vb*k/q1 + k*k) / a0,
		a1: 2 * (k*k - 1) / a0, a2: (1 - k/q1 + k*k) / a0}
	const f2, q2 = 38.13547087602444, 0.5003270373238773
	k = math.Tan(math.Pi * f2 / rate)
	a0 = 1 + k/q2 + k*k
	hp = &biquad{b0: 1, b1: -2, b2: 1, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q2 + k*k) / a0}
	return shelf, hp
}

// Loudness is the integrated loudness of mono samples (full scale 1), in
// LUFS, as ITU-R BS.1770 and EBU R 128 measure it: 400 ms blocks every
// 100 ms, the silent and the much quieter ones left out. -Inf for silence.
func Loudness(x []float32, rate int) float64 {
	shelf, hp := kWeighting(float64(rate))
	step := rate / 10
	var tenths []float64 // each 100 ms's sum of squares
	sum := 0.0
	for i, v := range x {
		y := hp.next(shelf.next(float64(v)))
		sum += y * y
		if (i+1)%step == 0 {
			tenths = append(tenths, sum)
			sum = 0
		}
	}
	lufs := func(ms float64) float64 { return -0.691 + 10*math.Log10(ms) }
	var blocks []float64
	for i := 0; i+4 <= len(tenths); i++ {
		blocks = append(blocks, (tenths[i]+tenths[i+1]+tenths[i+2]+tenths[i+3])/float64(4*step))
	}
	mean := func(above float64) float64 {
		s, n := 0.0, 0
		for _, b := range blocks {
			if b > 0 && lufs(b) > above {
				s += b
				n++
			}
		}
		if n == 0 {
			return 0
		}
		return s / float64(n)
	}
	m := mean(-70)
	if m == 0 {
		return math.Inf(-1)
	}
	return lufs(mean(lufs(m) - 10))
}
