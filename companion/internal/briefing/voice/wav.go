// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

// The engines write WAV files; the episode is made from their samples as
// mono 16-bit PCM at SampleRate.

// SampleRate is the episode's sample rate: Kokoro's own, and an MPEG-2
// Layer III rate the player decodes cheaply (speech has nothing above
// 12 kHz worth the bits).
const SampleRate = 24000

// PCM is mono 16-bit audio.
type PCM struct {
	Rate    int
	Samples []int16
}

// Duration is the audio's length.
func (p PCM) Duration() float64 { return float64(len(p.Samples)) / float64(p.Rate) }

// ReadWAV reads a RIFF WAVE file of PCM (8, 16, 24 or 32 bit) or 32-bit
// float samples, mixing channels down to mono.
func ReadWAV(path string) (PCM, error) {
	f, err := os.Open(path)
	if err != nil {
		return PCM{}, err
	}
	defer f.Close()
	return DecodeWAV(f)
}

const (
	wavePCM        = 1
	waveFloat      = 3
	waveExtensible = 0xFFFE
)

// DecodeWAV is ReadWAV from a reader.
func DecodeWAV(r io.Reader) (PCM, error) {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return PCM{}, fmt.Errorf("wav: %w", err)
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return PCM{}, errors.New("wav: not a RIFF WAVE file")
	}
	var (
		format, channels, bits int
		rate                   int
		haveFmt                bool
	)
	for {
		var ch [8]byte
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			return PCM{}, errors.New("wav: no data chunk")
		}
		id := string(ch[0:4])
		size := int64(binary.LittleEndian.Uint32(ch[4:8]))
		switch id {
		case "fmt ":
			if size < 16 || size > 1<<16 {
				return PCM{}, errors.New("wav: bad fmt chunk")
			}
			b := make([]byte, size+size%2)
			if _, err := io.ReadFull(r, b); err != nil {
				return PCM{}, fmt.Errorf("wav: %w", err)
			}
			format = int(binary.LittleEndian.Uint16(b[0:2]))
			channels = int(binary.LittleEndian.Uint16(b[2:4]))
			rate = int(binary.LittleEndian.Uint32(b[4:8]))
			bits = int(binary.LittleEndian.Uint16(b[14:16]))
			if format == waveExtensible && size >= 26 {
				format = int(binary.LittleEndian.Uint16(b[24:26]))
			}
			haveFmt = true
		case "data":
			if !haveFmt {
				return PCM{}, errors.New("wav: data before fmt")
			}
			if channels < 1 || rate < 1000 || rate > 384000 {
				return PCM{}, fmt.Errorf("wav: unsupported %d channels at %d Hz", channels, rate)
			}
			// a streamed file's sizes may be 0 or 0xFFFFFFFF: to the end
			var data io.Reader = r
			if size != 0 && size != 0xFFFFFFFF {
				data = io.LimitReader(r, size)
			}
			b, err := io.ReadAll(data)
			if err != nil {
				return PCM{}, fmt.Errorf("wav: %w", err)
			}
			s, err := toMono16(b, format, channels, bits)
			if err != nil {
				return PCM{}, err
			}
			return PCM{Rate: rate, Samples: s}, nil
		default:
			if _, err := io.CopyN(io.Discard, r, size+size%2); err != nil {
				return PCM{}, errors.New("wav: no data chunk")
			}
		}
	}
}

func toMono16(b []byte, format, channels, bits int) ([]int16, error) {
	var get func(p []byte) float64 // a sample in [-1, 1]
	switch {
	case format == wavePCM && bits == 8:
		get = func(p []byte) float64 { return (float64(p[0]) - 128) / 128 }
	case format == wavePCM && bits == 16:
		get = func(p []byte) float64 { return float64(int16(binary.LittleEndian.Uint16(p))) / 32768 }
	case format == wavePCM && bits == 24:
		get = func(p []byte) float64 {
			v := int32(uint32(p[0])<<8|uint32(p[1])<<16|uint32(p[2])<<24) >> 8
			return float64(v) / (1 << 23)
		}
	case format == wavePCM && bits == 32:
		get = func(p []byte) float64 { return float64(int32(binary.LittleEndian.Uint32(p))) / (1 << 31) }
	case format == waveFloat && bits == 32:
		get = func(p []byte) float64 { return float64(math.Float32frombits(binary.LittleEndian.Uint32(p))) }
	default:
		return nil, fmt.Errorf("wav: unsupported format %d, %d bits", format, bits)
	}
	width := bits / 8
	frame := width * channels
	n := len(b) / frame
	out := make([]int16, n)
	for i := range n {
		var sum float64
		for c := range channels {
			o := i*frame + c*width
			sum += get(b[o : o+width])
		}
		out[i] = clip16(sum / float64(channels) * 32768)
	}
	return out, nil
}

func clip16(v float64) int16 {
	v = math.Round(v)
	switch {
	case v > math.MaxInt16:
		return math.MaxInt16
	case v < math.MinInt16:
		return math.MinInt16
	}
	return int16(v)
}

// WriteWAV writes p as a 16-bit mono WAV file.
func WriteWAV(path string, p PCM) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := EncodeWAV(f, p); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// EncodeWAV writes p as a 16-bit mono WAV.
func EncodeWAV(w io.Writer, p PCM) error {
	data := uint32(len(p.Samples) * 2)
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], 36+data)
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], wavePCM)
	binary.LittleEndian.PutUint16(h[22:], 1)
	binary.LittleEndian.PutUint32(h[24:], uint32(p.Rate))
	binary.LittleEndian.PutUint32(h[28:], uint32(p.Rate*2))
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], data)
	if _, err := w.Write(h); err != nil {
		return err
	}
	b := make([]byte, len(p.Samples)*2)
	for i, s := range p.Samples {
		binary.LittleEndian.PutUint16(b[i*2:], uint16(s))
	}
	_, err := w.Write(b)
	return err
}

// Resample converts p to rate. Speech engines give 16–48 kHz; a
// windowed-sinc low-pass when going down keeps it free of aliasing, and
// linear interpolation is plenty going up.
func Resample(p PCM, rate int) PCM {
	if p.Rate == rate || len(p.Samples) == 0 {
		return PCM{Rate: rate, Samples: p.Samples}
	}
	src := p.Samples
	in := make([]float64, len(src))
	for i, s := range src {
		in[i] = float64(s)
	}
	if rate < p.Rate {
		in = lowPass(in, 0.45*float64(rate)/float64(p.Rate))
	}
	ratio := float64(p.Rate) / float64(rate)
	n := int(float64(len(in)) / ratio)
	out := make([]int16, n)
	for i := range n {
		x := float64(i) * ratio
		j := int(x)
		f := x - float64(j)
		a := in[j]
		b := a
		if j+1 < len(in) {
			b = in[j+1]
		}
		out[i] = clip16(a + (b-a)*f)
	}
	return PCM{Rate: rate, Samples: out}
}

// lowPass filters x with a Hann-windowed sinc, cutoff as a fraction of the
// sample rate.
func lowPass(x []float64, cutoff float64) []float64 {
	const half = 16
	k := make([]float64, 2*half+1)
	var sum float64
	for i := range k {
		t := float64(i - half)
		v := 2 * cutoff
		if t != 0 {
			v = math.Sin(2*math.Pi*cutoff*t) / (math.Pi * t)
		}
		v *= 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(len(k)-1))
		k[i] = v
		sum += v
	}
	out := make([]float64, len(x))
	for i := range x {
		var acc float64
		for j, kv := range k {
			if p := i + j - half; p >= 0 && p < len(x) {
				acc += x[p] * kv
			}
		}
		out[i] = acc / sum
	}
	return out
}

// TrimSilence drops the near-silent samples at the start and end, keeping
// keep seconds of each (engines pad their output differently).
func TrimSilence(p PCM, keep float64) PCM {
	const quiet = 200 // about -44 dBFS
	s := p.Samples
	first, last := -1, -1
	for i, v := range s {
		if v > quiet || v < -quiet {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return PCM{Rate: p.Rate}
	}
	pad := int(keep * float64(p.Rate))
	first = max(0, first-pad)
	last = min(len(s)-1, last+pad)
	return PCM{Rate: p.Rate, Samples: s[first : last+1]}
}
