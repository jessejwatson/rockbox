// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"math"
	"slices"
	"testing"
)

func floats(x []int16) []float32 {
	out := make([]float32, len(x))
	for i, v := range x {
		out[i] = float32(v) / 32768
	}
	return out
}

// BS.1770's own check: a 997 Hz sine at full scale in one channel is
// -3.01 LUFS.
func TestLoudnessMeter(t *testing.T) {
	for _, rate := range []int{44100, 48000} {
		for _, db := range []float64{0, -20} {
			x := make([]float32, 10*rate)
			for i := range x {
				x[i] = float32(math.Pow(10, db/20) * math.Sin(2*math.Pi*997*float64(i)/float64(rate)))
			}
			if l := Loudness(x, rate); math.Abs(l-(-3.01+db)) > 0.05 {
				t.Errorf("%d Hz, %g dBFS: %.2f LUFS", rate, db, l)
			}
		}
	}
	if l := Loudness(make([]float32, 44100), 44100); !math.IsInf(l, -1) {
		t.Errorf("silence: %v", l)
	}
}

// band is the power of x around hz, by many short Goertzel transforms.
func band(x []float32, hz float64) float64 {
	const n = 8192
	c := 2 * math.Cos(2*math.Pi*math.Round(hz*n/Rate)/n)
	sum, k := 0.0, 0
	for at := 0; at+n <= len(x); at += n {
		s1, s2 := 0.0, 0.0
		for i, v := range x[at : at+n] {
			w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/n)
			s1, s2 = float64(v)*w+c*s1-s2, s1
		}
		sum += s1*s1 + s2*s2 - c*s1*s2
		k++
	}
	return 10 * math.Log10(sum/float64(k))
}

func TestNoises(t *testing.T) {
	const seconds = 60
	// the fall from 200 Hz to 3200 Hz, four octaves: white 0, pink -3 dB
	// each, brown -6 dB each; the fan steeper than pink
	fall := map[string][2]float64{"white": {-1.5, 1.5}, "pink": {-13.5, -10.5}, "brown": {-25.5, -22.5}, "fan": {-60, -25}}
	for _, n := range Noises {
		x, err := n.Samples(seconds)
		if err != nil {
			t.Fatal(err)
		}
		if len(x) != seconds*Rate {
			t.Fatalf("%s: %d samples", n.ID, len(x))
		}
		f := floats(x)
		peak, sum, dc := 0.0, 0.0, 0.0
		var steps []float64 // between each sample and the next
		for i, v := range f {
			peak = max(peak, math.Abs(float64(v)))
			sum += float64(v) * float64(v)
			dc += float64(v)
			if i > 0 {
				steps = append(steps, math.Abs(float64(v-f[i-1])))
			}
		}
		l := Loudness(f, Rate)
		if math.Abs(l-TargetLUFS) > 0.1 {
			t.Errorf("%s: %.2f LUFS", n.ID, l)
		}
		if peak > maxPeak {
			t.Errorf("%s: peak %.2f dBFS", n.ID, 20*math.Log10(peak))
		}
		if m := dc / float64(len(f)); math.Abs(m) > 0.002 {
			t.Errorf("%s: DC %.4f", n.ID, m)
		}
		// the loop point: the step over it is one of the noise's own (a
		// click is far outside them), and so is the change of slope
		slices.Sort(steps)
		most := steps[len(steps)*999/1000]
		seam := math.Abs(float64(f[0] - f[len(f)-1]))
		if seam > most {
			t.Errorf("%s: a step of %.5f over the loop point; 99.9%% of the steps are under %.5f", n.ID, seam, most)
		}
		// no dip or bump in level through the crossfade
		rms := func(x []float32) float64 {
			s := 0.0
			for _, v := range x {
				s += float64(v) * float64(v)
			}
			return 10 * math.Log10(s/float64(len(x)))
		}
		around := rms(append(slices.Clone(f[len(f)-Rate:]), f[:3*Rate]...)) - rms(f)
		if math.Abs(around) > 1.5 {
			t.Errorf("%s: %.2f dB louder around the loop point", n.ID, around)
		}
		d := band(f, 3200) - band(f, 200)
		if w := fall[n.ID]; d < w[0] || d > w[1] {
			t.Errorf("%s: %.1f dB from 200 to 3200 Hz, want %v", n.ID, d, w)
		}
		t.Logf("%-5s %.2f LUFS, peak %.1f dBFS, RMS %.1f dBFS, loop step %.5f (median %.5f, 99.9%% %.5f), level at the loop %+.2f dB, 200→3200 Hz %.1f dB",
			n.ID, l, 20*math.Log10(peak), 10*math.Log10(sum/float64(len(f))), seam, steps[len(steps)/2], most, around, d)
	}
}

// The check above sees a click: a loop cut without the crossfade has one,
// for the noises whose samples follow on from each other.
func TestLoopPointCheckSeesAClick(t *testing.T) {
	const fade = 1000
	x := make([]float32, 50000+fade)
	for i := range x { // a slow wave, not a whole number of them in the loop
		x[i] = float32(math.Sin(2 * math.Pi * float64(i) / 1333))
	}
	most := 2 * math.Pi / 1333
	cut := math.Abs(float64(x[0] - x[len(x)-fade-1]))
	l := loop(slices.Clone(x), fade)
	if cut < 10*most {
		t.Fatalf("this wave loops by itself (%.4f)", cut)
	}
	if s := math.Abs(float64(l[0] - l[len(l)-1])); s > 1.01*most {
		t.Errorf("a step of %.4f after the crossfade", s)
	}
}

func TestNoiseIsTheSameEveryTime(t *testing.T) {
	a, _ := Noises[0].Samples(5)
	b, _ := Noises[0].Samples(5)
	if !slices.Equal(a, b) {
		t.Error("two makes differ")
	}
	if _, err := Noises[0].Samples(1); err == nil {
		t.Error("a 1 s loop was made")
	}
}
