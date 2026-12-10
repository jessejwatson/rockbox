// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"fmt"
	"path"
	"strings"
	"unicode/utf8"

	"quaver/internal/subsonic"
)

// MaxPart and MaxPath are FAT32-friendly limits in characters.
const (
	MaxPart = 100
	MaxPath = 240
)

// CleanPart makes one path component safe for FAT32.
func CleanPart(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) || r == utf8.RuneError {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	out = truncRunes(out, MaxPart)
	out = strings.TrimRight(out, ". ")
	if out == "" {
		out = "_"
	}
	return out
}

func truncRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

func or(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

// SongPath builds Music/<AlbumArtist>/<Album> (<Year>)/<Disc>-<Track> <Title>.<ext>,
// keeping the whole path within MaxPath characters.
func SongPath(s subsonic.Song, ext string) string {
	artist := or(s.AlbumArtist, or(s.Artist, "Unknown Artist"))
	album := or(s.Album, "Unknown Album")
	if s.Year > 0 {
		album = fmt.Sprintf("%s (%d)", album, s.Year)
	}
	disc := max(s.DiscNumber, 1)
	file := fmt.Sprintf("%02d-%02d %s", disc, s.Track, or(s.Title, s.ID))
	a, al, f := CleanPart(artist), CleanPart(album), CleanPart(file)
	ext = "." + CleanPart(strings.ToLower(ext))
	for _, part := range []*string{&f, &al, &a} {
		over := utf8.RuneCountInString(path.Join("Music", a, al, f)+ext) - MaxPath
		if over <= 0 {
			break
		}
		keep := max(utf8.RuneCountInString(*part)-over, 8)
		*part = strings.TrimRight(truncRunes(*part, keep), ". ")
	}
	return path.Join("Music", a, al, f) + ext
}

// withSuffix inserts a disambiguator before the extension.
func withSuffix(p, tag string) string {
	ext := path.Ext(p)
	return strings.TrimSuffix(p, ext) + " [" + tag + "]" + ext
}
