// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"fmt"
	"math"
	"math/rand/v2"
)

// The generated noises (SFS-T02): made here, so there's nothing to download
// and no licence. Each is a loop: its last sample leads into its first.

// Rate is the noises' sample rate, in Hz.
const Rate = 44100

// TargetLUFS is the noises' loudness (EBU R 128's level), as a meter
// measures the mono file.
const TargetLUFS = -23.0

// maxPeak is the highest sample allowed, as a share of full scale (-1 dBFS):
// a lossy decoder can overshoot a little.
var maxPeak = math.Pow(10, -1.0/20)

// crossfade is how much of the end is mixed into the start, in seconds.
const crossfade = 2.0

// Noise is a generated noise.
type Noise struct {
	ID   string // "brown"
	Name string // "Brown noise"
	seed uint64
	gen  func(r *rand.Rand) func() float64 // the next sample, at any level
	// swell is a slow change of level, by the share of the loop (0 to 1);
	// nil for none. It must be the same at 0 and 1.
	swell func(at, seconds float64) float64
}

// Noises are the generated noises, in the order they're listed.
var Noises = []Noise{
	{ID: "brown", Name: "Brown noise", seed: 1, gen: brown},
	{ID: "pink", Name: "Pink noise", seed: 2, gen: pink},
	{ID: "white", Name: "White noise", seed: 3, gen: white},
	{ID: "fan", Name: "Fan", seed: 4, gen: fan, swell: fanSwell},
}

// Samples makes the noise's loop: mono, 16-bit, at Rate. The same noise
// and length is the same loop every time.
func (n Noise) Samples(seconds int) ([]int16, error) {
	size, fade := seconds*Rate, int(crossfade*Rate)
	if size < 2*fade {
		return nil, fmt.Errorf("a loop of %d s is too short", seconds)
	}
	next := n.gen(rand.New(rand.NewPCG(n.seed, 0x5175617665720001))) // the filters start empty:
	for range 2 * Rate {                                             // let them settle
		next()
	}
	x := make([]float32, size+fade)
	for i := range x {
		x[i] = float32(next())
	}
	x = loop(x, fade)
	if n.swell != nil {
		for i := range x {
			x[i] *= float32(n.swell(float64(i)/float64(size), float64(seconds)))
		}
	}
	l := Loudness(x, Rate)
	gain := math.Pow(10, (TargetLUFS-l)/20)
	peak := 0.0
	for _, v := range x {
		peak = max(peak, math.Abs(float64(v)))
	}
	if peak*gain > maxPeak {
		return nil, fmt.Errorf("%s would clip at %.0f LUFS (peak %.1f dBFS)", n.Name, TargetLUFS, 20*math.Log10(peak*gain))
	}
	out := make([]int16, size)
	for i, v := range x {
		out[i] = int16(math.Round(float64(v) * gain * 32767))
	}
	return out, nil
}

// loop makes x a loop len(x)-fade long: what comes after its end is faded
// into its start. At the loop point the samples are then ones that were
// next to each other. The two are unrelated noise, so it's their power that
// adds up to the same level all through (cos² + sin² = 1).
func loop(x []float32, fade int) []float32 {
	size := len(x) - fade
	for i := range fade {
		a := math.Pi / 2 * float64(i) / float64(fade)
		x[i] = float32(float64(x[i])*math.Sin(a) + float64(x[size+i])*math.Cos(a))
	}
	return x[:size]
}

// onePole is a low-pass filter, 6 dB an octave above hz.
func onePole(hz float64) func(float64) float64 {
	a := 1 - math.Exp(-2*math.Pi*hz/Rate)
	y := 0.0
	return func(x float64) float64 { y += a * (x - y); return y }
}

// highPass takes out what's below hz: rumble no headphone plays, which
// would only use up the headroom.
func highPass(hz float64) func(float64) float64 {
	lp := onePole(hz)
	return func(x float64) float64 { return x - lp(x) }
}

// white has the same power at every frequency.
func white(r *rand.Rand) func() float64 { return r.NormFloat64 }

// pink has the same power in every octave (-3 dB an octave): white noise
// through Paul Kellet's filter, within 0.05 dB of that above 9 Hz.
func pink(r *rand.Rand) func() float64 {
	var b [7]float64
	hp := highPass(20)
	return func() float64 {
		w := r.NormFloat64()
		b[0] = 0.99886*b[0] + w*0.0555179
		b[1] = 0.99332*b[1] + w*0.0750759
		b[2] = 0.96900*b[2] + w*0.1538520
		b[3] = 0.86650*b[3] + w*0.3104856
		b[4] = 0.55000*b[4] + w*0.5329522
		b[5] = -0.7616*b[5] - w*0.0168980
		y := b[0] + b[1] + b[2] + b[3] + b[4] + b[5] + b[6] + w*0.5362
		b[6] = w * 0.115926
		return hp(y)
	}
}

// brown falls by 6 dB an octave.
func brown(r *rand.Rand) func() float64 {
	lp, hp := onePole(20), highPass(20)
	return func() float64 { return hp(lp(r.NormFloat64())) }
}

// fan is the air a fan moves: between pink and brown low down, and little
// above 1 kHz.
func fan(r *rand.Rand) func() float64 {
	p, lo, lo2, hp := pink(r), onePole(350), onePole(1400), highPass(45)
	return func() float64 { return hp(lo2(lo(p()))) }
}

// fanSwell is the fan's slow, slight unevenness: two swells of about 7 and
// 11 s, a whole number of each in the loop.
func fanSwell(at, seconds float64) float64 {
	whole := func(period float64) float64 { return max(math.Round(seconds/period), 1) }
	return 1 + 0.06*math.Sin(2*math.Pi*whole(7)*at) + 0.05*math.Sin(2*math.Pi*whole(11)*at)
}
