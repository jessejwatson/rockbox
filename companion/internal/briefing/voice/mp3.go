// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"bufio"
	"bytes"
	"errors"
	"io"

	shine "github.com/braheezy/shine-mp3/pkg/mp3"
)

// The episode is an MP3: the codec Rockbox decodes most cheaply on the
// player (libmad, ARM assembly), so it costs the least battery, and every
// seek and resume path handles it. It's encoded in Go (shine, a fixed-point
// encoder, LGPL), so there's no ffmpeg or lame to install and the release
// still cross-compiles without cgo. Constant bitrate, so the player's
// length and seek estimates are exact without a Xing header.

// Bitrate is the episode's bitrate in kbit/s: MPEG-2 Layer III, mono, at
// SampleRate. Shine has no psychoacoustic model, so it's given more bits
// than a tuned encoder would need for speech; 64 kbit/s is about 29 MB an
// hour.
const Bitrate = 64

// mpeg2BitrateIndex is the header's index of each MPEG-2 bitrate shine
// may be set to.
var mpeg2BitrateIndex = map[int]int64{32: 4, 48: 6, 64: 8, 96: 10, 128: 12}

// Tags are the episode's ID3 tag.
type Tags struct {
	Title, Artist, Album, Date, Genre string
}

// WriteMP3 encodes p (mono, SampleRate) to w at Bitrate, after an ID3v2.4
// tag.
func WriteMP3(w io.Writer, p PCM, tags Tags) error {
	if p.Rate != SampleRate {
		return errors.New("mp3: the audio isn't at the episode's sample rate")
	}
	bw := bufio.NewWriter(w)
	if _, err := bw.Write(ID3(tags)); err != nil {
		return err
	}
	enc := shine.NewEncoder(SampleRate, 1)
	setBitrate(enc, Bitrate)
	// whole frames: shine reads a full frame each pass
	frame := 576 // MPEG-2: one granule
	s := p.Samples
	if r := len(s) % frame; r != 0 || len(s) == 0 {
		s = append(append([]int16(nil), s...), make([]int16, frame-r)...)
	}
	for i := 0; i < len(s); i += frame {
		out, n := enc.EncodeBufferInterleaved(s[i : i+frame])
		if _, err := bw.Write(out[:n]); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// setBitrate sets an encoder NewEncoder made (always 128 kbit/s) to kbps,
// as shine_initialise would have.
func setBitrate(enc *shine.Encoder, kbps int) {
	idx, ok := mpeg2BitrateIndex[kbps]
	if !ok || enc.Mpeg.GranulesPerFrame != 1 {
		return
	}
	enc.Mpeg.Bitrate = int64(kbps)
	enc.Mpeg.BitrateIndex = idx
	avg := float64(enc.Mpeg.GranulesPerFrame) * 576 / float64(enc.Wave.SampleRate) * float64(kbps) * 1000 / float64(enc.Mpeg.BitsPerSlot)
	enc.Mpeg.WholeSlotsPerFrame = int64(avg)
	enc.Mpeg.FracSlotsPerFrame = avg - float64(enc.Mpeg.WholeSlotsPerFrame)
	enc.Mpeg.SlotLag = -enc.Mpeg.FracSlotsPerFrame
	if enc.Mpeg.FracSlotsPerFrame == 0 {
		enc.Mpeg.Padding = 0
	}
}

// ID3 is an ID3v2.4 tag (UTF-8 text frames) with the tags that are set.
func ID3(t Tags) []byte {
	var frames bytes.Buffer
	for _, f := range [][2]string{{"TIT2", t.Title}, {"TPE1", t.Artist}, {"TALB", t.Album}, {"TDRC", t.Date}, {"TCON", t.Genre}} {
		if f[1] == "" {
			continue
		}
		body := append([]byte{3}, f[1]...) // 3: UTF-8
		frames.WriteString(f[0])
		frames.Write(synchsafe(len(body)))
		frames.Write([]byte{0, 0})
		frames.Write(body)
	}
	frames.Write(make([]byte, 64)) // padding
	h := append([]byte("ID3"), 4, 0, 0)
	h = append(h, synchsafe(frames.Len())...)
	return append(h, frames.Bytes()...)
}

func synchsafe(n int) []byte {
	return []byte{byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
}
