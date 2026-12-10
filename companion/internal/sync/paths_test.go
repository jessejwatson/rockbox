// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"strings"
	"testing"
	"unicode/utf8"

	"quaver/internal/subsonic"
)

func TestCleanPart(t *testing.T) {
	cases := map[string]string{
		`AC/DC: "Live" <1991>?`: "ACDC Live 1991",
		"Sigur Rós…":            "Sigur Rós…",
		"trailing dots...  ":    "trailing dots",
		"\x01\x7f":              "_",
		"日本語のアルバム":              "日本語のアルバム",
		"a|b*c\\d":              "abcd",
	}
	for in, want := range cases {
		if got := CleanPart(in); got != want {
			t.Errorf("CleanPart(%q) = %q want %q", in, got, want)
		}
	}
	long := strings.Repeat("é", 150)
	if n := utf8.RuneCountInString(CleanPart(long)); n != MaxPart {
		t.Fatal(n)
	}
}

func TestSongPath(t *testing.T) {
	s := subsonic.Song{ID: "x", Title: "Title?", Artist: "Art", AlbumArtist: "Various", Album: "Album", Year: 2019, Track: 2, DiscNumber: 1}
	if p := SongPath(s, "FLAC"); p != "Music/Various/Album (2019)/01-02 Title.flac" {
		t.Fatal(p)
	}
	s.AlbumArtist, s.Year, s.DiscNumber = "", 0, 0
	if p := SongPath(s, "mp3"); p != "Music/Art/Album/01-02 Title.mp3" {
		t.Fatal(p)
	}
	s.AlbumArtist = strings.Repeat("A", 120)
	s.Album = strings.Repeat("B", 120)
	s.Title = strings.Repeat("C", 120)
	p := SongPath(s, "flac")
	if utf8.RuneCountInString(p) > MaxPath {
		t.Fatal(len(p), p)
	}
	for _, part := range strings.Split(p, "/") {
		if utf8.RuneCountInString(part) > MaxPart+5 {
			t.Fatal("part too long", part)
		}
	}
	if withSuffix("Music/a/b.flac", "id") != "Music/a/b [id].flac" {
		t.Fatal("suffix")
	}
}
