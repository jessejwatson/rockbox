// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"fmt"
	"path"
	"strings"
	"unicode/utf8"

	"quaver/internal/subsonic"
)

// MaxPart is the most characters in one path component, and MaxPartBytes
// and MaxPath its UTF-8 bytes and a whole card path's (B1-T49: the player
// counts bytes, not characters). Rockbox's FAT reads long names only up to
// 255 bytes (a longer one lists as its 8.3 name), and the firmware opens
// paths under MAX_PATH, 260 bytes with the leading "/" and the NUL
// (apps/quaver_podcasts.c leaves longer episodes out). A component is kept
// under 255 with room for an extension and a withSuffix tag, and a path
// under 259 the same way. For plain ASCII nothing changed: 100 characters
// a part, 240 a path.
const (
	MaxPart      = 100
	MaxPartBytes = 200
	MaxPath      = 240
)

// limits are path limits: in bytes (B1-T49), or in characters as before
// (only to recognise a path made then: see keepOldPath).
type limits struct{ runes bool }

var (
	byBytes = limits{}
	byRunes = limits{runes: true}
)

// size is s's length as the limits count it.
func (l limits) size(s string) int {
	if l.runes {
		return utf8.RuneCountInString(s)
	}
	return len(s)
}

// cut is s within n (as the limits count), at a character boundary.
func (l limits) cut(s string, n int) string {
	if l.runes {
		return truncRunes(s, n)
	}
	return truncBytes(s, n)
}

// part is s within MaxPart characters and, counting bytes, MaxPartBytes.
func (l limits) part(s string) string {
	s = truncRunes(s, MaxPart)
	if !l.runes {
		s = truncBytes(s, MaxPartBytes)
	}
	return s
}

// CleanPart makes one path component safe for FAT32 and the player.
func CleanPart(s string) string { return byBytes.cleanPart(s) }

func (l limits) cleanPart(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) || r == utf8.RuneError {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	out = l.part(out)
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

// truncBytes is s within n bytes, cut before a character, never inside one.
func truncBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:max(n, 0)]
}

func or(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

// SongPath builds Music/<AlbumArtist>/<Album> (<Year>)/<Disc>-<Track> <Title>.<ext>,
// keeping the whole path within MaxPath bytes.
func SongPath(s subsonic.Song, ext string) string { return byBytes.songPath(s, ext) }

func (l limits) songPath(s subsonic.Song, ext string) string {
	artist := or(s.AlbumArtist, or(s.Artist, "Unknown Artist"))
	album := or(s.Album, "Unknown Album")
	if s.Year > 0 {
		album = fmt.Sprintf("%s (%d)", album, s.Year)
	}
	disc := max(s.DiscNumber, 1)
	file := fmt.Sprintf("%02d-%02d %s", disc, s.Track, or(s.Title, s.ID))
	a, al, f := l.cleanPart(artist), l.cleanPart(album), l.cleanPart(file)
	ext = "." + l.cleanPart(strings.ToLower(ext))
	for _, part := range []*string{&f, &al, &a} {
		over := l.size(path.Join("Music", a, al, f)+ext) - MaxPath
		if over <= 0 {
			break
		}
		keep := max(l.size(*part)-over, l.size(truncRunes(*part, 8)))
		*part = strings.TrimRight(l.cut(*part, keep), ". ")
	}
	return path.Join("Music", a, al, f) + ext
}

// oldPath reports whether old, a song's path on the card, is one the
// limits in characters gave it (before B1-T49): the song keeps it, rather
// than being fetched again only because the limits now count bytes.
func oldPath(old, id string, s subsonic.Song, ext string) bool {
	p := byRunes.songPath(s, ext)
	return old == p || old == withSuffix(p, songTag(id))
}

// songTag tells apart two songs whose paths are the same.
func songTag(id string) string { return CleanPart(truncRunes(id, 8)) }

// withSuffix inserts a disambiguator before the extension.
func withSuffix(p, tag string) string {
	ext := path.Ext(p)
	return strings.TrimSuffix(p, ext) + " [" + tag + "]" + ext
}
