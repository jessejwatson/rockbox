// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"context"
	"os"
	"path/filepath"

	"quaver/internal/config"
)

// Seconds is how long a noise's loop is: long enough that nobody hears it
// repeat, for 7 to 13 MB. Only tests change it.
var Seconds = 180

// noiseVersion goes up when the noises (or Seconds, or their tags) change, so that the
// caches and the cards get the new ones.
const noiseVersion = "2"

// The noises' artist tag, which the player shows under the name, and
// credit: scrobbling knows them by these. OldArtist was version 1's tag.
const (
	Artist       = "Sounds"
	OldArtist    = "Quaver"
	MadeByQuaver = "Made by Quaver"
)

// noiseSize is about how big each noise's file is, until it's made.
var noiseSize = map[string]int64{"brown": 10_800_000, "pink": 12_600_000, "white": 12_700_000, "fan": 7_100_000}

// generated are the noises as sounds. Each file is made once, when it's
// first asked for, and kept.
func generated() []Sound {
	var out []Sound
	for i, n := range Noises {
		p := filepath.Join(CacheDir(), "generated", n.ID+"-"+noiseVersion+".flac")
		s := Sound{ID: n.ID, Name: n.Name, Group: Generated, Ext: ".flac", Size: noiseSize[n.ID],
			Version: noiseVersion, Credit: MadeByQuaver, number: i + 1}
		if fi, err := os.Stat(p); err == nil {
			s.Size, s.Cached = fi.Size(), true
		}
		s.File = func(ctx context.Context, progress func(done, total int64)) (string, error) {
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
			return p, n.make(ctx, p)
		}
		out = append(out, s)
	}
	return out
}

// make writes the noise's file to p, and removes an older version's.
func (n Noise) make(ctx context.Context, p string) error {
	x, err := n.Samples(Seconds)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	b, err := EncodeFLAC(x, Rate, "TITLE="+n.Name, "ARTIST="+Artist)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(p), n.ID+"-*.flac"))
	if err := config.WriteAtomic(p, b, 0o644); err != nil {
		return err
	}
	for _, o := range old {
		if o != p {
			os.Remove(o)
		}
	}
	return nil
}
