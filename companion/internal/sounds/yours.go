// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"quaver/internal/config"
)

// How each kind of file loops on the player, as SFS-T01 measured it (AAC
// and Musepack weren't, but are lossy too). "" is exactly.
const (
	noteLossy = "may tick faintly each time it repeats (FLAC or WAV doesn't)"
	noteOpus  = "clicks each time it repeats on the player: convert it to FLAC"
)

var kinds = map[string]string{
	".flac": "", ".wav": "", ".aif": "", ".aiff": "", ".wv": "", ".ape": "",
	".mp3": noteLossy, ".ogg": noteLossy, ".oga": noteLossy, ".m4a": noteLossy, ".aac": noteLossy, ".mpc": noteLossy,
	".opus": noteOpus,
}

// folder are the audio files in the person's own folder (not in folders
// inside it), copied to the card as they are.
func folder(dir string) ([]Sound, error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Sound
	for _, e := range es {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		note, ok := kinds[ext]
		if !ok || strings.HasPrefix(e.Name(), ".") { // macOS's "._" files too
			continue
		}
		p := filepath.Join(dir, e.Name())
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			continue
		}
		s := Sound{ID: YoursPrefix + e.Name(), Name: strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())),
			Group: Yours, Ext: ext, Size: fi.Size(), Version: fmt.Sprintf("%d-%d", fi.Size(), fi.ModTime().Unix()),
			Credit: "Your own file", Note: note, Cached: true, number: 50,
			File: func(context.Context, func(done, total int64)) (string, error) { return p, nil }}
		// SFS-T13: shorter than ShortLoop it doesn't loop smoothly on the
		// player. FLAC and WAV go to the card repeated to LongLoop; the
		// rest get a note.
		if secs, ok := Duration(p, ext); ok && secs < ShortLoop {
			if ext == ".flac" || ext == ".wav" {
				n := copiesFor(secs)
				s.Version += fmt.Sprintf("-x%d", n) // so a card with the file as it was gets this
				s.Size = fi.Size() * int64(n)
				version := s.Version
				s.File = func(context.Context, func(done, total int64)) (string, error) {
					return repeated(p, ext, version, n), nil
				}
			} else {
				s.Note = noteShort
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// CheckFolder is the folder at path, in full, if it can be the person's
// own: "~" is their home.
func CheckFolder(path string) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~"); ok && (rest == "" || rest[0] == '/') {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = home + rest
	}
	p, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s isn't a folder", p)
	}
	return p, nil
}

// repeated is the path of the file at p repeated n times (repeatFLAC,
// repeatWAV), made once into the cache and kept while version is the
// same; p itself if it can't be made (it plays, just not smoothly at its
// loop).
func repeated(p, ext, version string, n int) string {
	sum := sha256.Sum256([]byte(p))
	key := hex.EncodeToString(sum[:8])
	out := filepath.Join(CacheDir(), "yours", key+"-"+version+ext)
	if _, err := os.Stat(out); err == nil {
		return out
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return p
	}
	if ext == ".flac" {
		b, err = repeatFLAC(b, n)
	} else {
		b, err = repeatWAV(b, n)
	}
	if err != nil {
		return p
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return p
	}
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(out), key+"-*"))
	if err := config.WriteAtomic(out, b, 0o644); err != nil {
		return p
	}
	for _, o := range old {
		if o != out {
			os.Remove(o)
		}
	}
	return out
}
