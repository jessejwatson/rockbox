// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
)

// CoverSize is the Daily Briefing cover's width and height in pixels.
const CoverSize = 500

// Cover is the Daily Briefing show's cover.jpg: a sun rising over a
// horizon with sound waves above it, drawn here (so there's nothing to
// download, and it's the same on every computer). A baseline JPEG, as the
// player needs.
func Cover() []byte {
	const n = CoverSize
	const ss = 4 // samples per pixel side (anti-aliasing)
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			var r, g, b float64
			for sy := range ss {
				for sx := range ss {
					c := coverAt((float64(x)+(float64(sx)+0.5)/ss)/n, (float64(y)+(float64(sy)+0.5)/ss)/n)
					r, g, b = r+c[0], g+c[1], b+c[2]
				}
			}
			k := float64(ss * ss)
			img.Set(x, y, color.RGBA{uint8(r / k), uint8(g / k), uint8(b / k), 255})
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	return buf.Bytes()
}

type rgb [3]float64

func mix(a, b rgb, t float64) rgb {
	t = math.Max(0, math.Min(1, t))
	return rgb{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

// coverAt is the cover's colour at (u, v), each 0–1 from the top left.
func coverAt(u, v float64) rgb {
	const horizon = 0.68
	var (
		skyTop    = rgb{24, 32, 72}
		skyLow    = rgb{236, 128, 92}
		ground    = rgb{20, 26, 52}
		sun       = rgb{255, 214, 120}
		wave      = rgb{255, 240, 214}
		sunR      = 0.2
		cx, cy    = 0.5, horizon
		waveWidth = 0.018
	)
	if v >= horizon {
		// the ground, the sun's light on it fading down
		return mix(mix(ground, skyLow, 0.35), ground, (v-horizon)/0.2)
	}
	c := mix(skyTop, skyLow, math.Pow(v/horizon, 1.6))
	d := math.Hypot(u-cx, v-cy)
	if d < sunR {
		return sun
	}
	// a glow around the sun
	c = mix(c, sun, 0.35*math.Exp(-(d-sunR)*14))
	// three arcs above the sun: the voice
	for i := 1; i <= 3; i++ {
		r := sunR + 0.07*float64(i)
		ang := math.Atan2(cx-u, cy-v) // 0 straight up
		if math.Abs(ang) < 0.62 && math.Abs(d-r) < waveWidth/2 {
			return mix(c, wave, 0.95-0.18*float64(i-1))
		}
	}
	return c
}
