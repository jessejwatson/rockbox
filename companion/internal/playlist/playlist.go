// SPDX-License-Identifier: GPL-2.0-or-later

// Package playlist writes and reads .m3u8 files and merges favourites.
package playlist

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"

	"quaver/internal/config"
)

// Dir is the card-relative playlist folder.
const Dir = "Playlists"

// FavouritesFile is the favourites playlist name.
const FavouritesFile = "Favourites.m3u8"

// Entry is a playlist line. Path is card-relative with forward slashes (e.g. Music/A/B/x.flac).
type Entry struct {
	Path     string
	Duration int
	Artist   string
	Title    string
}

// Render produces m3u8 content with paths relative to Playlists/.
func Render(entries []Entry) []byte {
	var b bytes.Buffer
	b.WriteString("#EXTM3U\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "#EXTINF:%d,%s - %s\n", e.Duration, e.Artist, e.Title)
		b.WriteString("../" + e.Path + "\n")
	}
	return b.Bytes()
}

// Write writes an m3u8 atomically.
func Write(file string, entries []Entry) error {
	return config.WriteAtomic(file, Render(entries), 0o644)
}

// Read returns card-relative paths from an m3u8 in Playlists/. It accepts
// relative ("../Music/..."), absolute ("/Music/...") and backslash paths.
func Read(file string) ([]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		l = strings.ReplaceAll(l, `\`, "/")
		var p string
		if strings.HasPrefix(l, "/") {
			p = path.Clean(l)[1:]
		} else {
			p = path.Clean(path.Join(Dir, l))
		}
		if !strings.HasPrefix(p, "../") {
			out = append(out, p)
		}
	}
	return out, sc.Err()
}

// SafeName makes a playlist file name.
func SafeName(name string) string {
	r := strings.NewReplacer("/", "_", `\`, "_", ":", "_", "*", "_", "?", "_", `"`, "_", "<", "_", ">", "_", "|", "_")
	n := strings.TrimRight(strings.TrimSpace(r.Replace(name)), ". ")
	if n == "" {
		n = "Playlist"
	}
	if strings.EqualFold(n+".m3u8", FavouritesFile) {
		n += " (server)"
	}
	return n + ".m3u8"
}

// Merge does the three-way favourites merge.
// base: last synced set; device: current device set (nil if the device file is missing,
// meaning "no device changes"); server: current starred set. Server wins on conflicts.
func Merge(base, device, server []string) (final, star, unstar []string) {
	B, S := set(base), set(server)
	D := B
	if device != nil {
		D = set(device)
	}
	F := map[string]bool{}
	for id := range B {
		F[id] = true
	}
	srvAdd, srvDel := diff(S, B), diff(B, S)
	devAdd, devDel := diff(D, B), diff(B, D)
	for id := range srvAdd {
		F[id] = true
	}
	for id := range srvDel {
		delete(F, id)
	}
	for id := range devAdd {
		if !srvDel[id] {
			F[id] = true
			if !S[id] {
				star = append(star, id)
			}
		}
	}
	for id := range devDel {
		if !srvAdd[id] {
			delete(F, id)
			if S[id] {
				unstar = append(unstar, id)
			}
		}
	}
	return keys(F), sorted(star), sorted(unstar)
}

func set(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func diff(a, b map[string]bool) map[string]bool {
	m := map[string]bool{}
	for k := range a {
		if !b[k] {
			m[k] = true
		}
	}
	return m
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return sorted(out)
}

func sorted(x []string) []string { sort.Strings(x); return x }

// ListMerge is a three-way merge of one playlist (B1-T13), by song id.
// base is the list as last synced, device the list in the player's file
// now, server the server's list now. Final is the server's order with
// what the device removed taken out and what it added at the end; Add and
// Remove are what to send the server for that (updatePlaylist: the songs
// to append, and the indexes in server to remove).
//
// Per song: a song removed on the device is removed on the server, and a
// song the server removed isn't added back unless the device added it
// since the base. A removal on the device wins even if the server removed
// and re-added the same song since the base: without the server's history
// that looks unchanged (B1-T18: an accepted edge case).
type ListMerge struct {
	Final  []string
	Add    []string
	Remove []int
}

// MergeList merges a playlist. A nil base (never synced with a base:
// before B1-T13) takes nothing as removed on the device; it only adds what
// the device has that the server doesn't.
func MergeList(base, device, server []string) ListMerge {
	S := set(server)
	devAdd := device
	var devDel map[string]bool
	if base != nil {
		B, D := set(base), set(device)
		devDel = diff(B, D)
		devAdd = nil
		for _, id := range device {
			if !B[id] {
				devAdd = append(devAdd, id)
			}
		}
	}
	var m ListMerge
	for i, id := range server {
		if devDel[id] {
			m.Remove = append(m.Remove, i)
			continue
		}
		m.Final = append(m.Final, id)
	}
	seen := map[string]bool{}
	for _, id := range devAdd {
		if S[id] || seen[id] {
			continue
		}
		seen[id] = true
		m.Add = append(m.Add, id)
		m.Final = append(m.Final, id)
	}
	return m
}

// Changed reports whether the server needs an update.
func (m ListMerge) Changed() bool { return len(m.Add) > 0 || len(m.Remove) > 0 }
