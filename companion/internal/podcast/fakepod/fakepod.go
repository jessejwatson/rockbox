// SPDX-License-Identifier: GPL-2.0-or-later

// Package fakepod is a fake podcast world for tests (B1-T39): RSS feeds,
// their episodes and artwork, and Apple's search API.
package fakepod

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	gosync "sync"
	"time"
)

// Show is one fake show.
type Show struct {
	Slug     string
	Title    string
	Author   string
	Episodes []Episode // oldest first
	NoImage  bool
	// Description is the channel's <description> (HTML, escaped into the
	// feed), "" for none (B1-T59)
	Description string
}

// Episode is one fake episode.
type Episode struct {
	GUID      string
	Title     string
	Published time.Time
	Data      []byte
	// Notes are the item's content:encoded (HTML, in CDATA), "" for none
	// (B1-T59)
	Notes string
	// Chapters is a Podcasting 2.0 JSON chapters file, served and linked
	// with <podcast:chapters>, "" for none (B1-T61)
	Chapters string
}

// Server serves the shows.
type Server struct {
	*httptest.Server
	mu    gosync.Mutex
	shows map[string]*Show
	// FeedStatus and EpisodeStatus make a feed or a show's episodes fail
	// with that HTTP status
	FeedStatus    map[string]int
	EpisodeStatus map[string]int
	// Drops makes a show's next n episode answers drop the connection
	// halfway through the body, as Megaphone's CDN did (B1-T46)
	Drops map[string]int
	// OnEpisode, if set, runs before an episode is served (without the
	// server's lock), e.g. to hold a download in flight
	OnEpisode func(path string)
	// ChaptersStatus makes a show's chapters files fail with that status
	ChaptersStatus map[string]int
	// Hits counts requests by path
	Hits map[string]int
	// Searches are the search terms asked for
	Searches []string
}

// New starts a server with no shows.
func New() *Server {
	s := &Server{shows: map[string]*Show{}, FeedStatus: map[string]int{}, EpisodeStatus: map[string]int{}, ChaptersStatus: map[string]int{}, Drops: map[string]int{}, Hits: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Base is the day the first episode of every show is published.
var Base = time.Date(2024, 5, 1, 9, 0, 0, 0, time.UTC)

// AddShow adds a show with n episodes, one a day from Base (episode i is
// "Episode <i>", i from 1, the newest last).
func (s *Server) AddShow(slug, title string, n int) *Show {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh := &Show{Slug: slug, Title: title, Author: title + " Host"}
	for i := 1; i <= n; i++ {
		sh.Episodes = append(sh.Episodes, Episode{GUID: fmt.Sprintf("%s-%d", slug, i), Title: fmt.Sprintf("Episode %d", i),
			Published: Base.AddDate(0, 0, i-1), Data: []byte(strings.Repeat(fmt.Sprintf("%s episode %d audio ", slug, i), 50))})
	}
	s.shows[slug] = sh
	return sh
}

// Publish adds a newer episode to a show.
func (s *Server) Publish(slug string) Episode {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh := s.shows[slug]
	i := len(sh.Episodes) + 1
	e := Episode{GUID: fmt.Sprintf("%s-%d", slug, i), Title: fmt.Sprintf("Episode %d", i), Published: Base.AddDate(0, 0, i-1),
		Data: []byte(strings.Repeat(fmt.Sprintf("%s episode %d audio ", slug, i), 50))}
	sh.Episodes = append(sh.Episodes, e)
	return e
}

// Describe sets a show's description and its episodes' notes (by GUID).
func (s *Server) Describe(slug, desc string, notes map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh := s.shows[slug]
	sh.Description = desc
	for i := range sh.Episodes {
		if n, ok := notes[sh.Episodes[i].GUID]; ok {
			sh.Episodes[i].Notes = n
		}
	}
}

// Edit changes a show's episode (by GUID), e.g. its audio or chapters.
func (s *Server) Edit(slug, guid string, f func(*Episode)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, e := range s.shows[slug].Episodes {
		if e.GUID == guid {
			f(&s.shows[slug].Episodes[i])
		}
	}
}

// ChaptersPath is the path an episode's chapters file is served at.
func ChaptersPath(slug, guid string) string { return "/chapters/" + slug + "/" + guid + ".json" }

// FeedURL is a show's feed address.
func (s *Server) FeedURL(slug string) string { return s.URL + "/feeds/" + slug + ".xml" }

// SearchURL is the fake iTunes Search API.
func (s *Server) SearchURL() string { return s.URL + "/search" }

// HitCount is how many times a path was asked for.
func (s *Server) HitCount(p string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Hits[p]
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if s.OnEpisode != nil && strings.HasPrefix(r.URL.Path, "/ep/") {
		s.OnEpisode(r.URL.Path)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Hits[r.URL.Path]++
	p := r.URL.Path
	switch {
	case p == "/search":
		s.Searches = append(s.Searches, r.URL.Query().Get("term"))
		s.search(w, r)
	case strings.HasPrefix(p, "/feeds/"):
		slug := strings.TrimSuffix(strings.TrimPrefix(p, "/feeds/"), ".xml")
		sh := s.shows[slug]
		if code := s.FeedStatus[slug]; code != 0 {
			http.Error(w, "feed broken", code)
			return
		}
		if sh == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write(s.feed(sh))
	case strings.HasPrefix(p, "/ep/"):
		parts := strings.Split(strings.TrimPrefix(p, "/ep/"), "/")
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		if code := s.EpisodeStatus[parts[0]]; code != 0 {
			http.Error(w, "episode broken", code)
			return
		}
		sh := s.shows[parts[0]]
		if sh == nil {
			http.NotFound(w, r)
			return
		}
		for _, e := range sh.Episodes {
			if e.GUID+".mp3" == parts[1] {
				if s.Drops[parts[0]] > 0 {
					s.Drops[parts[0]]--
					dropHalfway(w, e.Data)
					return
				}
				w.Header().Set("Content-Type", "audio/mpeg")
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(e.Data)) // with Range, as CDNs do
				return
			}
		}
		http.NotFound(w, r)
	case strings.HasPrefix(p, "/chapters/"):
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(p, "/chapters/"), ".json"), "/")
		if len(parts) != 2 || s.shows[parts[0]] == nil {
			http.NotFound(w, r)
			return
		}
		if code := s.ChaptersStatus[parts[0]]; code != 0 {
			http.Error(w, "chapters broken", code)
			return
		}
		for _, e := range s.shows[parts[0]].Episodes {
			if e.GUID == parts[1] && e.Chapters != "" {
				w.Header().Set("Content-Type", "application/json+chapters")
				w.Write([]byte(e.Chapters))
				return
			}
		}
		http.NotFound(w, r)
	case strings.HasPrefix(p, "/art/"):
		img := image.NewRGBA(image.Rect(0, 0, 64, 64))
		for y := 0; y < 64; y++ {
			for x := 0; x < 64; x++ {
				img.Set(x, y, color.RGBA{uint8(x * 4), 100, uint8(y * 4), 255})
			}
		}
		var b bytes.Buffer
		png.Encode(&b, img)
		w.Header().Set("Content-Type", "image/png")
		w.Write(b.Bytes())
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) feed(sh *Show) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:atom="http://www.w3.org/2005/Atom" ` +
		`xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:podcast="https://podcastindex.org/namespace/1.0"><channel>` + "\n")
	// <link>s before the items, as real feeds have them (B1-T45)
	fmt.Fprintf(&b, "<atom:link href=\"%s/feed/%s\" rel=\"self\" type=\"application/rss+xml\"/>\n", s.URL, sh.Slug)
	fmt.Fprintf(&b, "<title>%s</title>\n<link>%s/</link>\n<itunes:author>%s</itunes:author>\n", html.EscapeString(sh.Title), s.URL, html.EscapeString(sh.Author))
	if sh.Description != "" {
		fmt.Fprintf(&b, "<description>%s</description>\n", html.EscapeString(sh.Description))
	}
	if !sh.NoImage {
		fmt.Fprintf(&b, "<itunes:image href=\"%s/art/%s.png\"/>\n", s.URL, sh.Slug)
	}
	for i := len(sh.Episodes) - 1; i >= 0; i-- { // newest first, as feeds are
		e := sh.Episodes[i]
		fmt.Fprintf(&b, "<item><title>%s</title><link>%s/</link><guid isPermaLink=\"false\">%s</guid><pubDate>%s</pubDate>"+
			"<enclosure url=\"%s/ep/%s/%s.mp3\" length=\"%d\" type=\"audio/mpeg\"/><itunes:duration>1:02:03</itunes:duration>",
			html.EscapeString(e.Title), s.URL, e.GUID, e.Published.Format(time.RFC1123Z), s.URL, sh.Slug, e.GUID, len(e.Data))
		if e.Notes != "" {
			fmt.Fprintf(&b, "<content:encoded><![CDATA[%s]]></content:encoded>", e.Notes)
		}
		if e.Chapters != "" {
			fmt.Fprintf(&b, "<podcast:chapters url=\"%s%s\" type=\"application/json+chapters\"/>", s.URL, ChaptersPath(sh.Slug, e.GUID))
		}
		b.WriteString("</item>\n")
	}
	b.WriteString("</channel></rss>\n")
	return b.Bytes()
}

// dropHalfway answers with all of data's length but half its bytes, then
// closes the connection: the client sees "unexpected EOF".
func dropHalfway(w http.ResponseWriter, data []byte) {
	conn, buf, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nContent-Type: audio/mpeg\r\nContent-Length: %d\r\nAccept-Ranges: bytes\r\nConnection: close\r\n\r\n", len(data))
	buf.Write(data[:len(data)/2])
	buf.Flush()
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(r.URL.Query().Get("term"))
	type result struct {
		CollectionName string `json:"collectionName"`
		ArtistName     string `json:"artistName"`
		FeedURL        string `json:"feedUrl,omitempty"`
		ArtworkURL600  string `json:"artworkUrl600"`
	}
	out := struct {
		ResultCount int      `json:"resultCount"`
		Results     []result `json:"results"`
	}{}
	if r.URL.Query().Get("media") != "podcast" || r.URL.Query().Get("entity") != "podcast" {
		http.Error(w, "bad query", 400)
		return
	}
	for _, slug := range sortedKeys(s.shows) {
		sh := s.shows[slug]
		if strings.Contains(strings.ToLower(sh.Title), q) {
			out.Results = append(out.Results, result{sh.Title, sh.Author, s.FeedURL(slug), s.URL + "/art/" + slug + ".png"})
		}
	}
	// an Apple-only show, without a public feed: left out by the search
	out.Results = append(out.Results, result{CollectionName: "Apple Only " + q, ArtistName: "Apple"})
	out.ResultCount = len(out.Results)
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	json.NewEncoder(w).Encode(out)
}

func sortedKeys(m map[string]*Show) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	for i := 1; i < len(ks); i++ {
		for j := i; j > 0 && ks[j] < ks[j-1]; j-- {
			ks[j], ks[j-1] = ks[j-1], ks[j]
		}
	}
	return ks
}
