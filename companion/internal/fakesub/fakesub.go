// SPDX-License-Identifier: GPL-2.0-or-later

// Package fakesub is an in-process fake Subsonic/OpenSubsonic server for tests.
package fakesub

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"quaver/internal/subsonic"
	"quaver/internal/tags"
)

// Song is a song in a folder.
type Song struct {
	subsonic.Song
	Folder string
}

// Scrobble is a captured scrobble call.
type Scrobble struct {
	ID   string
	Time int64 // ms, 0 if absent
}

// Server is the fake.
type Server struct {
	*httptest.Server
	Mu         sync.Mutex
	User       string
	Password   string
	APIKey     string
	Folders    []subsonic.MusicFolder
	Songs      []Song
	Playlists  map[string][]string // name -> song ids
	Stars      map[string]bool
	Scrobbles  []Scrobble
	Lyrics     map[string]subsonic.StructuredLyrics
	Extensions []string
	NoSearch   bool // search3 fails (forces album fallback)
	StreamTags bool // transcoded output keeps tags
	Fail5xx    int  // fail the next N requests with 503
	// OnFile is called before serving download/stream; returning false aborts with 500.
	OnFile func(id string) bool
	// FileError, if it returns a status, answers download/stream with that
	// HTTP status and a Subsonic error body: Navidrome's answer for a file
	// it can't read is 500 and "Internal Server Error: open /music/...:
	// permission denied" (B1-T12).
	FileError func(id string) (status, code int, msg string)
	// StarIgnored: star and unstar of these ids answer ok and do nothing
	// (a server that drops a star, B1-T17).
	StarIgnored map[string]bool
	// PlaylistError, if it returns a code, fails updatePlaylist and
	// createPlaylist of the named playlist with that Subsonic error code;
	// 50 is Navidrome's for a playlist the user doesn't own (B1-T13).
	PlaylistError func(name string) int
	// OldCreate: createPlaylist doesn't return the playlist (Subsonic
	// before 1.14).
	OldCreate bool
	// Type is the OpenSubsonic server type in every response ("navidrome").
	Type      string
	Downloads int
	Streams   int
	Calls     map[string]int
	Cover     []byte
}

// New starts a fake server with a small default catalogue.
func New() *Server {
	s := &Server{User: "jesse", Password: "secret", Stars: map[string]bool{}, Playlists: map[string][]string{},
		Lyrics: map[string]subsonic.StructuredLyrics{}, Calls: map[string]int{},
		Extensions: []string{"songLyrics"}}
	s.Folders = []subsonic.MusicFolder{{ID: "1", Name: "Music"}, {ID: "2", Name: "Audiobooks"}}
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(folder, id, artist, album string, year, track int, size int64, suffix string, created time.Time) {
		s.Songs = append(s.Songs, Song{Folder: folder, Song: subsonic.Song{ID: id, Title: "Song " + id, Artist: artist,
			AlbumArtist: artist, Album: album, AlbumID: "al-" + album, CoverArt: "al-" + album, Track: track, DiscNumber: 1,
			Year: year, Size: size, Suffix: suffix, Duration: 200, BitRate: 900, Created: created}})
	}
	add("1", "s1", "Alpha", "First", 2019, 1, 3000, "flac", base)
	add("1", "s2", "Alpha", "First", 2019, 2, 4000, "flac", base)
	add("1", "s3", "Beta", "Second", 2020, 1, 5000, "mp3", base.Add(24*time.Hour))
	add("2", "s4", "Gamma", "Third", 0, 1, 6000, "flac", base.Add(48*time.Hour))
	add("2", "s5", "Delta", "Fourth", 2021, 1, 7000, "flac", base.Add(72*time.Hour))
	s.Playlists["Gym"] = []string{"s3", "s4"}
	s.Lyrics["s1"] = subsonic.StructuredLyrics{Synced: true, Line: []subsonic.LyricLine{{Start: ptr(1500), Value: "Hello"}, {Start: ptr(62250), Value: "World"}}}
	s.Cover = Progressive()
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

func (s *Server) playlistCode(name string) int {
	if s.PlaylistError == nil {
		return 0
	}
	return s.PlaylistError(name)
}

func ptr(n int64) *int64 { return &n }

// Progressive returns the progressive JPEG fixture.
func Progressive() []byte {
	_, file, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "testdata", "progressive.jpg"))
	if err != nil {
		panic(err)
	}
	return b
}

// Client returns a client authenticated against the fake.
func (s *Server) Client() *subsonic.Client {
	c := subsonic.New(s.URL, s.User)
	c.Password = s.Password
	c.Backoff = time.Millisecond
	return c
}

// FileBytes is the deterministic content of a song download.
func FileBytes(id string, size int64) []byte {
	return bytes.Repeat([]byte(id[:1]), int(size))
}

// SongByID returns a song pointer.
func (s *Server) SongByID(id string) *Song {
	for i := range s.Songs {
		if s.Songs[i].ID == id {
			return &s.Songs[i]
		}
	}
	return nil
}

func (s *Server) ok(w http.ResponseWriter, body map[string]any) {
	r := map[string]any{"status": "ok", "version": "1.16.1", "openSubsonic": true}
	if s.Type != "" {
		r["type"] = s.Type
	}
	for k, v := range body {
		r[k] = v
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"subsonic-response": r})
}

func (s *Server) fail(w http.ResponseWriter, code int, msg string) {
	s.failStatus(w, http.StatusOK, code, msg)
}

// failStatus is a Subsonic error with an HTTP status.
func (s *Server) failStatus(w http.ResponseWriter, status, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"subsonic-response": map[string]any{"status": "failed", "error": map[string]any{"code": code, "message": msg}}})
}

func (s *Server) authOK(q map[string][]string) bool {
	g := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	if k := g("apiKey"); k != "" {
		return s.APIKey != "" && k == s.APIKey
	}
	sum := md5.Sum([]byte(s.Password + g("s")))
	return g("u") == s.User && g("t") == hex.EncodeToString(sum[:])
}

func (s *Server) songs(filter func(Song) bool) []subsonic.Song {
	var out []subsonic.Song
	for _, x := range s.Songs {
		if filter == nil || filter(x) {
			y := x.Song
			if s.Stars[y.ID] {
				y.Starred = "2025-01-01T00:00:00Z"
			}
			out = append(out, y)
		}
	}
	return out
}

func (s *Server) albums(folder string) []subsonic.Album {
	m := map[string]*subsonic.Album{}
	var order []string
	for _, x := range s.Songs {
		if folder != "" && x.Folder != folder {
			continue
		}
		a := m[x.AlbumID]
		if a == nil {
			a = &subsonic.Album{ID: x.AlbumID, Name: x.Album, Artist: x.AlbumArtist, Year: x.Year, Created: x.Created}
			m[x.AlbumID] = a
			order = append(order, x.AlbumID)
		}
		a.SongCount++
		a.Song = append(a.Song, x.Song)
	}
	out := make([]subsonic.Album, 0, len(order))
	for _, id := range order {
		out = append(out, *m[id])
	}
	return out
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	ep := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/rest/"), ".view")
	s.Calls[ep]++
	if s.Fail5xx > 0 {
		s.Fail5xx--
		w.WriteHeader(503)
		return
	}
	q := r.URL.Query()
	if !s.authOK(q) {
		if q.Get("apiKey") != "" {
			s.fail(w, 44, "invalid api key")
		} else {
			s.fail(w, 40, "wrong username or password")
		}
		return
	}
	id := q.Get("id")
	atoi := func(k string, d int) int {
		if v, err := strconv.Atoi(q.Get(k)); err == nil {
			return v
		}
		return d
	}
	switch ep {
	case "ping":
		s.ok(w, nil)
	case "getOpenSubsonicExtensions":
		var ex []map[string]any
		for _, e := range s.Extensions {
			ex = append(ex, map[string]any{"name": e, "versions": []int{1}})
		}
		s.ok(w, map[string]any{"openSubsonicExtensions": ex})
	case "getMusicFolders":
		s.ok(w, map[string]any{"musicFolders": map[string]any{"musicFolder": s.Folders}})
	case "search3":
		if s.NoSearch {
			s.fail(w, 0, "search disabled")
			return
		}
		folder, query := q.Get("musicFolderId"), strings.ToLower(q.Get("query"))
		all := s.songs(func(x Song) bool {
			if folder != "" && x.Folder != folder {
				return false
			}
			if query == "" {
				return true
			}
			for _, w := range strings.Fields(query) {
				if !strings.Contains(strings.ToLower(x.Artist+" "+x.Album+" "+x.Title), w) {
					return false
				}
			}
			return true
		})
		off, n := atoi("songOffset", 0), atoi("songCount", 20)
		if off > len(all) {
			off = len(all)
		}
		end := min(off+n, len(all))
		s.ok(w, map[string]any{"searchResult3": map[string]any{"song": all[off:end]}})
	case "getAlbumList2":
		al := s.albums(q.Get("musicFolderId"))
		switch q.Get("type") {
		case "newest":
			sort.SliceStable(al, func(i, j int) bool { return al[i].Created.After(al[j].Created) })
		case "random":
			rand.Shuffle(len(al), func(i, j int) { al[i], al[j] = al[j], al[i] })
		default:
			sort.SliceStable(al, func(i, j int) bool { return al[i].Name < al[j].Name })
		}
		off, n := atoi("offset", 0), atoi("size", 10)
		if off > len(al) {
			off = len(al)
		}
		al = al[off:min(off+n, len(al))]
		for i := range al {
			al[i].Song = nil
		}
		s.ok(w, map[string]any{"albumList2": map[string]any{"album": al}})
	case "getAlbum":
		for _, a := range s.albums("") {
			if a.ID == id {
				s.ok(w, map[string]any{"album": a})
				return
			}
		}
		s.fail(w, 70, "not found")
	case "getPlaylists":
		var pls []map[string]any
		names := make([]string, 0, len(s.Playlists))
		for n := range s.Playlists {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			pls = append(pls, map[string]any{"id": "pl-" + n, "name": n, "songCount": len(s.Playlists[n])})
		}
		s.ok(w, map[string]any{"playlists": map[string]any{"playlist": pls}})
	case "getPlaylist":
		name := strings.TrimPrefix(id, "pl-")
		ids, ok := s.Playlists[name]
		if !ok {
			s.fail(w, 70, "not found")
			return
		}
		var entries []subsonic.Song
		for _, sid := range ids {
			if x := s.SongByID(sid); x != nil {
				entries = append(entries, x.Song)
			}
		}
		s.ok(w, map[string]any{"playlist": map[string]any{"id": id, "name": name, "entry": entries}})
	case "createPlaylist":
		name := q.Get("name")
		if code := s.playlistCode(name); code != 0 {
			s.fail(w, code, "playlist error")
			return
		}
		s.Playlists[name] = append([]string(nil), q["songId"]...)
		if s.OldCreate {
			s.ok(w, nil)
			return
		}
		s.ok(w, map[string]any{"playlist": map[string]any{"id": "pl-" + name, "name": name, "songCount": len(q["songId"])}})
	case "updatePlaylist":
		name := strings.TrimPrefix(q.Get("playlistId"), "pl-")
		if code := s.playlistCode(name); code != 0 {
			s.fail(w, code, "playlist error")
			return
		}
		ids, ok := s.Playlists[name]
		if !ok {
			s.fail(w, 70, "not found")
			return
		}
		drop := map[int]bool{}
		for _, v := range q["songIndexToRemove"] {
			i, err := strconv.Atoi(v)
			if err != nil || i < 0 || i >= len(ids) {
				s.fail(w, 0, "bad index "+v)
				return
			}
			drop[i] = true
		}
		var out []string
		for i, x := range ids { // Navidrome: remove first, then add
			if !drop[i] {
				out = append(out, x)
			}
		}
		s.Playlists[name] = append(out, q["songIdToAdd"]...)
		s.ok(w, nil)
	case "getStarred2":
		s.ok(w, map[string]any{"starred2": map[string]any{"song": s.songs(func(x Song) bool { return s.Stars[x.ID] })}})
	case "star", "unstar":
		// as Navidrome (0.65, checked against it for B1-T17): any number
		// of ids, and an id it doesn't have is "ok" and does nothing (a
		// star of it never shows in getStarred2). Without an id: error 10.
		ids := q["id"]
		if len(ids) == 0 {
			s.fail(w, 10, "Required id parameter is missing")
			return
		}
		for _, x := range ids {
			if s.SongByID(x) == nil || s.StarIgnored[x] {
				continue
			}
			if ep == "star" {
				s.Stars[x] = true
			} else {
				delete(s.Stars, x)
			}
		}
		s.ok(w, nil)
	case "scrobble":
		t, _ := strconv.ParseInt(q.Get("time"), 10, 64)
		s.Scrobbles = append(s.Scrobbles, Scrobble{ID: id, Time: t})
		s.ok(w, nil)
	case "getLyricsBySongId":
		var list []subsonic.StructuredLyrics
		if l, ok := s.Lyrics[id]; ok {
			list = append(list, l)
		}
		s.ok(w, map[string]any{"lyricsList": map[string]any{"structuredLyrics": list}})
	case "getCoverArt":
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(s.Cover)
	case "download", "stream":
		x := s.SongByID(id)
		if x == nil {
			s.fail(w, 70, "not found")
			return
		}
		if s.OnFile != nil && !s.OnFile(id) {
			w.WriteHeader(500)
			return
		}
		if s.FileError != nil {
			if status, code, msg := s.FileError(id); status != 0 {
				s.failStatus(w, status, code, msg)
				return
			}
		}
		w.Header().Set("Content-Type", "audio/octet-stream")
		if ep == "download" || q.Get("format") == "" || q.Get("format") == "raw" {
			s.Downloads++
			w.Write(FileBytes(id, x.Size))
			return
		}
		s.Streams++
		size := int64(atoi("maxBitRate", 128)) * int64(x.Duration) * 1000 / 8 / 100 // scaled down for tests
		audio := FileBytes(id, size)
		var kv [][2]string
		if s.StreamTags {
			kv = [][2]string{{"ARTIST", x.Artist}, {"ALBUM", x.Album}, {"TITLE", x.Title}}
		}
		switch q.Get("format") {
		case "opus":
			w.Write(tags.BuildOggOpus(kv, audio))
		default:
			w.Write(audio)
		}
	default:
		s.fail(w, 0, fmt.Sprintf("unknown endpoint %s", ep))
	}
}
