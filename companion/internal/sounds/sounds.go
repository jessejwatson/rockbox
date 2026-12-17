// SPDX-License-Identifier: GPL-2.0-or-later

// Package sounds is Sleep & Focus Sounds on the computer (SFS-T02): the
// sounds there are, and their files, which a sync puts in /Sounds.
//
//   - noise.go: the generated noises; loudness.go: the meter for them
//   - generated.go: their files; flac.go: the encoder
//   - pack.go: the nature pack (SFS-T03)
//   - yours.go: the person's own folder
package sounds

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	// lower case, no spaces ("brown", "rain"). It never changes. One of
	// the person's own is YoursPrefix and its file's name.
	ID    string
	Name  string // for people, and its file's name: "Brown noise"
	Group Group
	Ext   string // of its file, with the dot
	Size  int64  // of its file, in bytes; about, for a noise not made yet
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

	number int // the prefix it's sorted by on the card (List)
}

// Yours is the item that chooses everything in the person's folder, also
// what's put there later; YoursPrefix and a file's name is just that one.
const (
	AllYours    = "yours"
	YoursPrefix = "yours:"
)

// Dir is the sounds' folder on the card.
const Dir = "Sounds"

// CardName is its file's name on the card, without the extension: a
// number to sort by, which the player doesn't show, and its name. The
// numbers don't depend on what's chosen, so no file is ever renamed
// because another came or went: the noises from 01, the nature pack from
// 10, the person's own all 50.
func (s Sound) CardName() string { return fmt.Sprintf("%02d %s", s.number, s.Name) }

// DisplayName is the name the player shows for a file in Dir: without the
// "NN " in front and the extension (SFS-T01).
func DisplayName(file string) string {
	n := strings.TrimSuffix(file, filepath.Ext(file))
	if len(n) > 3 && n[0] >= '0' && n[0] <= '9' && n[1] >= '0' && n[1] <= '9' && n[2] == ' ' {
		return n[3:]
	}
	return n
}

// Audio says a file in Dir is one the player lists, by its name: also the
// kinds Quaver doesn't copy, which someone may have put there.
func Audio(file string) bool {
	ext := strings.ToLower(filepath.Ext(file))
	_, ok := kinds[ext]
	return !strings.HasPrefix(file, ".") && (ok || slices.Contains([]string{".mp2", ".mp1", ".mpa", ".mp4", ".m4b", ".wma", ".wmv",
		".asf", ".ac3", ".a52", ".tta", ".shn", ".spx", ".au", ".snd", ".mp+", ".mpp", ".rm", ".ra", ".mac", ".w64", ".vox", ".wve"}, ext))
}

// List is every sound there is, in the player's order, with the ones in
// the person's folder extraDir ("" for none). Errors are problems with a
// group: the others are still listed.
func List(extraDir string) ([]Sound, []error) {
	var errs []error
	out := generated()
	pack, err := Pack()
	if err != nil {
		errs = append(errs, fmt.Errorf("the nature sounds: %w", err))
	}
	for i := range pack {
		pack[i].number = min(10+i, 49)
	}
	out = append(out, pack...)
	if extraDir != "" {
		own, err := folder(extraDir)
		if err != nil {
			errs = append(errs, fmt.Errorf("your sounds' folder: %w", err))
		}
		out = append(out, own...)
	}
	return out, errs
}

// Default is what's chosen when Sounds is first turned on: the noises, and
// everything in the person's folder.
func Default() []string {
	var ids []string
	for _, n := range Noises {
		ids = append(ids, n.ID)
	}
	return append(ids, AllYours)
}

// Chosen reports whether items choose the sound id.
func Chosen(items []string, id string) bool {
	return slices.Contains(items, id) || strings.HasPrefix(id, YoursPrefix) && slices.Contains(items, AllYours)
}

// Choose is items with the sound id chosen or not. Leaving one of the
// person's own out of "all of them" chooses the others one by one: all are
// the sounds there are.
func Choose(items []string, all []Sound, id string, on bool) []string {
	items = slices.Clone(items)
	if Chosen(items, id) == on {
		return items
	}
	if on {
		return append(items, id)
	}
	if strings.HasPrefix(id, YoursPrefix) && slices.Contains(items, AllYours) {
		for _, s := range all {
			if s.Group == Yours && !slices.Contains(items, s.ID) {
				items = append(items, s.ID)
			}
		}
	}
	return slices.DeleteFunc(items, func(x string) bool {
		return x == id || strings.HasPrefix(id, YoursPrefix) && x == AllYours || id == AllYours && strings.HasPrefix(x, YoursPrefix)
	})
}

// Find is the sound called name: its id, its name or its file's name, in
// any case; or else the only one whose name has it in it.
func Find(all []Sound, name string) (Sound, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	var part []Sound
	for _, s := range all {
		n := strings.ToLower(s.Name)
		if name == strings.ToLower(s.ID) || name == n || name == strings.ToLower(strings.TrimPrefix(s.ID, YoursPrefix)) {
			return s, nil
		}
		if name != "" && strings.Contains(n, name) {
			part = append(part, s)
		}
	}
	switch len(part) {
	case 1:
		return part[0], nil
	case 0:
		return Sound{}, fmt.Errorf("there's no sound called %q (quaver sounds list)", name)
	}
	var names []string
	for _, s := range part {
		names = append(names, s.Name)
	}
	return Sound{}, fmt.Errorf("%q could be %s: give the whole name", name, strings.Join(names, ", "))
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
