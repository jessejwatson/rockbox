// SPDX-License-Identifier: GPL-2.0-or-later
package subsonic

import (
	"encoding/json"
	"strings"
	"time"
)

// ID accepts string or numeric JSON ids.
type ID string

// UnmarshalJSON accepts "x" or 1.
func (i *ID) UnmarshalJSON(b []byte) error {
	*i = ID(strings.Trim(string(b), `"`))
	return nil
}

// MusicFolder is a library.
type MusicFolder struct {
	ID   ID     `json:"id"`
	Name string `json:"name"`
}

// Song is a Subsonic child entry.
type Song struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Album       string    `json:"album"`
	Artist      string    `json:"artist"`
	AlbumArtist string    `json:"displayAlbumArtist"`
	AlbumID     string    `json:"albumId"`
	CoverArt    string    `json:"coverArt"`
	Track       int       `json:"track"`
	DiscNumber  int       `json:"discNumber"`
	Year        int       `json:"year"`
	Size        int64     `json:"size"`
	Suffix      string    `json:"suffix"`
	ContentType string    `json:"contentType"`
	Duration    int       `json:"duration"`
	BitRate     int       `json:"bitRate"`
	Created     time.Time `json:"created"`
	Starred     string    `json:"starred,omitempty"`
	Genre       string    `json:"genre,omitempty"`
	// PlayCount and Played (last played) are OpenSubsonic's (Navidrome
	// sends them); zero when the server doesn't.
	PlayCount int64     `json:"playCount,omitempty"`
	Played    time.Time `json:"played,omitempty"`
}

// Album is an album with songs (getAlbum) or a list entry (getAlbumList2).
type Album struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Artist    string    `json:"artist"`
	Year      int       `json:"year"`
	Created   time.Time `json:"created"`
	SongCount int       `json:"songCount"`
	Genre     string    `json:"genre,omitempty"`
	Duration  int       `json:"duration,omitempty"`
	PlayCount int64     `json:"playCount,omitempty"`
	Played    time.Time `json:"played,omitempty"` // last played (OpenSubsonic)
	Song      []Song    `json:"song"`
}

// Playlist is a server playlist.
type Playlist struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SongCount int    `json:"songCount"`
	Entry     []Song `json:"entry"`
}

// Extension is an OpenSubsonic extension.
type Extension struct {
	Name     string `json:"name"`
	Versions []int  `json:"versions"`
}

// LyricLine is one structured lyric line.
type LyricLine struct {
	Start *int64 `json:"start"`
	Value string `json:"value"`
}

// StructuredLyrics is one lyrics set.
type StructuredLyrics struct {
	Lang   string      `json:"lang"`
	Synced bool        `json:"synced"`
	Line   []LyricLine `json:"line"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	Status       string    `json:"status"`
	OpenSubsonic bool      `json:"openSubsonic"`
	Type         string    `json:"type"` // OpenSubsonic: the server, e.g. "navidrome"
	Error        *apiError `json:"error"`
	MusicFolders *struct {
		MusicFolder []MusicFolder `json:"musicFolder"`
	} `json:"musicFolders"`
	SearchResult3 *struct {
		Song []Song `json:"song"`
	} `json:"searchResult3"`
	AlbumList2 *struct {
		Album []Album `json:"album"`
	} `json:"albumList2"`
	Album     *Album `json:"album"`
	Playlists *struct {
		Playlist []Playlist `json:"playlist"`
	} `json:"playlists"`
	Playlist *Playlist `json:"playlist"`
	Starred2 *struct {
		Song []Song `json:"song"`
	} `json:"starred2"`
	Extensions []Extension `json:"openSubsonicExtensions"`
	LyricsList *struct {
		StructuredLyrics []StructuredLyrics `json:"structuredLyrics"`
	} `json:"lyricsList"`
}

type envelope struct {
	R response `json:"subsonic-response"`
}

var _ json.Unmarshaler = (*ID)(nil)
