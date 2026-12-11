// SPDX-License-Identifier: GPL-2.0-or-later

// Package art fetches cover art and re-encodes it as a baseline JPEG,
// because Rockbox cannot decode progressive JPEGs.
package art

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // decoder
	"io"

	_ "image/gif" // decoder

	"quaver/internal/config"
	"quaver/internal/subsonic"
)

// Baseline decodes any supported image, scales it to fit size×size and
// encodes a baseline JPEG.
func Baseline(r io.Reader, size int) ([]byte, error) {
	img, _, err := image.Decode(r)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	if size > 0 && (b.Dx() > size || b.Dy() > size) {
		w, h := size, size
		if b.Dx() > b.Dy() {
			h = b.Dy() * size / b.Dx()
		} else {
			w = b.Dx() * size / b.Dy()
		}
		img = scale(img, max(w, 1), max(h, 1))
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// scale is an area-averaging downscaler.
func scale(src image.Image, w, h int) image.Image {
	sb := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := sb.Min.Y+y*sb.Dy()/h, sb.Min.Y+(y+1)*sb.Dy()/h
		y1 = max(y1, y0+1)
		for x := 0; x < w; x++ {
			x0, x1 := sb.Min.X+x*sb.Dx()/w, sb.Min.X+(x+1)*sb.Dx()/w
			x1 = max(x1, x0+1)
			var r, g, bl, n uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, _ := src.At(xx, yy).RGBA()
					r, g, bl, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), n+1
				}
			}
			dst.Set(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), 255})
		}
	}
	return dst
}

// Fetch downloads cover art and writes a baseline JPEG to dest.
func Fetch(ctx context.Context, c *subsonic.Client, coverID string, size int, dest string) error {
	rc, err := c.CoverArt(ctx, coverID, size)
	if err != nil {
		return err
	}
	defer rc.Close()
	b, err := Baseline(rc, size)
	if err != nil {
		return err
	}
	return config.WriteAtomic(dest, b, 0o644)
}

// IsProgressive reports whether JPEG data uses a progressive (SOF2) frame.
func IsProgressive(b []byte) bool {
	for i := 2; i+3 < len(b); {
		if b[i] != 0xff {
			return false
		}
		m := b[i+1]
		if m == 0xc2 {
			return true
		}
		if m == 0xc0 || m == 0xc1 || m == 0xda {
			return false
		}
		i += 2 + int(b[i+2])<<8 + int(b[i+3])
	}
	return false
}
