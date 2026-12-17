// SPDX-License-Identifier: GPL-2.0-or-later

// Package sounds is Sleep & Focus Sounds on the computer (SFS-T02): the
// sounds there are, and their files, which a sync puts in /Sounds.
//
//   - noise.go: the generated noises; loudness.go: the meter for them
//   - pack.go: the nature pack (SFS-T03)
package sounds

import (
	"context"
	"os"
	"path/filepath"
)

// Group is where a sound comes from. The player lists them in this order.
type Group int

const (
	Generated Group = iota // made here: the noises
	Nature                 // the nature pack
	Yours                  // from the person's own folder
)

// Sound is one that can be put on the card. Listing sounds is quick and
// needs no network: a file is made or downloaded only when File asks.
type Sound struct {
	// ID names it in the card's settings and for `quaver sounds add`:
	// lower case, no spaces ("brown", "rain"). It never changes.
	ID    string
	Name  string // for people, and its file's name: "Brown noise"
	Group Group
	Ext   string // of its file, with the dot
	Size  int64  // of its file, in bytes; known before it's there
	// Version changes when the file does: a sync then replaces the card's.
	Version string
	// Credit is its line in credits.txt: who made it, and the licence.
	Credit string
	// Note is something to know about it ("won't loop without a gap"), or "".
	Note string
	// Cached says its file is on this computer already.
	Cached bool
	// File makes or downloads the file if it isn't cached, checks it, and
	// returns its path. progress (may be nil) is told bytes done and in all.
	// A cancelled ctx stops it, and leaves nothing half-made in the cache.
	File func(ctx context.Context, progress func(done, total int64)) (string, error)
}

// CacheDir is where the sounds' files are kept on this computer, beside
// the podcasts': <user cache folder>/quaver/sounds. Each group has a folder
// in it (generated, nature). QUAVER_CACHE_DIR overrides the user cache
// folder, as for podcasts.
func CacheDir() string {
	if d := os.Getenv("QUAVER_CACHE_DIR"); d != "" {
		return filepath.Join(d, "sounds")
	}
	d, err := os.UserCacheDir()
	if err != nil {
		d = filepath.Join(os.TempDir(), "quaver-cache")
	}
	return filepath.Join(d, "quaver", "sounds")
}
