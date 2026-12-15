// SPDX-License-Identifier: GPL-2.0-or-later

// Package podcast reads podcast feeds (RSS 2.0 with the iTunes tags) and
// OPML subscription lists, searches Apple's podcast directory, and keeps
// the player's per-episode state file and this computer's episode cache
// (B1-T39).
package podcast

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Feed is a parsed show.
type Feed struct {
	Title    string
	Author   string
	Image    string // the show's artwork URL (itunes:image, else image/url)
	Episodes []Episode
}

// Episode is one item with an audio enclosure.
type Episode struct {
	GUID      string
	Title     string
	Published time.Time
	URL       string // the enclosure
	Length    int64  // bytes, as the feed says (often 0 or wrong)
	Type      string // the enclosure's MIME type
	Duration  time.Duration
}

// Key is the episode's stable id: its feed and guid (the enclosure URL
// when it has no guid), hashed.
func Key(feedURL, guid string) string {
	h := sha1.Sum([]byte(strings.TrimSpace(feedURL) + "\x00" + strings.TrimSpace(guid)))
	return hex.EncodeToString(h[:6])
}

// Ext is the episode's file extension: from the enclosure's URL, else its
// type; mp3 when neither says.
func (e *Episode) Ext() string {
	if u, err := url.Parse(e.URL); err == nil {
		switch x := strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), ".")); x {
		case "mp3", "m4a", "aac", "ogg", "oga", "opus", "flac", "wav", "mp4", "m4b":
			if x == "mp4" || x == "m4b" {
				return "m4a"
			}
			return x
		}
	}
	switch t := strings.ToLower(strings.TrimSpace(strings.Split(e.Type, ";")[0])); t {
	case "audio/mp4", "audio/x-m4a", "audio/m4a", "video/mp4", "audio/x-m4b":
		return "m4a"
	case "audio/aac", "audio/aacp":
		return "aac"
	case "audio/ogg", "application/ogg":
		return "ogg"
	case "audio/opus":
		return "opus"
	case "audio/flac", "audio/x-flac":
		return "flac"
	}
	return "mp3"
}

// EstSize is the episode's size for the space check: the enclosure's
// length when it looks real, else 128 kbps for its duration, else 60 MB.
func (e *Episode) EstSize() int64 {
	switch {
	case e.Length > 100_000:
		return e.Length
	case e.Duration > 0:
		return int64(e.Duration.Seconds() * 128_000 / 8)
	}
	return 60 << 20
}

// Newest returns the n newest episodes (by date, then feed order).
func (f *Feed) Newest(n int) []Episode {
	eps := append([]Episode(nil), f.Episodes...)
	sort.SliceStable(eps, func(i, j int) bool { return eps[i].Published.After(eps[j].Published) })
	if n >= 0 && len(eps) > n {
		eps = eps[:n]
	}
	return eps
}

// rss is what Parse keeps of the document (decoded by hand: encoding/xml
// can't put <author> and <itunes:author> in different fields by namespace).
type rss struct {
	Channel struct {
		Title       string
		Author      []nsText
		ITunesImage []string // href
		Image       struct {
			URL string `xml:"url"`
		}
		Items []rssItem
	}
}

type rssItem struct {
	GUID      string `xml:"guid"`
	Title     string `xml:"title"`
	PubDate   string `xml:"pubDate"`
	Enclosure struct {
		URL    string `xml:"url,attr"`
		Length string `xml:"length,attr"`
		Type   string `xml:"type,attr"`
	} `xml:"enclosure"`
	Duration string `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd duration"`
}

// nsText catches <author> and <itunes:author> with their namespace.
type nsText struct {
	XMLName xml.Name
	Text    string `xml:",chardata"`
}

func (n *nsText) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	n.XMLName = start.Name
	return d.DecodeElement(&n.Text, &start)
}

// ErrNotFeed is a document that isn't an RSS feed.
var ErrNotFeed = errors.New("not a podcast feed (no RSS channel)")

// autoClose is HTML's void elements, for stray HTML in a feed, except
// <link>: in RSS it holds the site's address, and closing it at once makes
// its </link> end the channel, so the feed seems to have no episodes
// (B1-T45). Go matches these by local name, so atom:link is covered too
// (it's always empty).
var autoClose = slices.DeleteFunc(slices.Clone(xml.HTMLAutoClose), func(s string) bool { return s == "link" })

// Parse reads an RSS feed. Items without an audio enclosure are left out.
func Parse(r io.Reader) (*Feed, error) {
	var doc rss
	d := xml.NewDecoder(r)
	d.Strict = false
	d.AutoClose = autoClose
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charsetReader
	if err := decodeRSS(d, &doc); err != nil {
		return nil, err
	}
	ch := &doc.Channel
	if strings.TrimSpace(ch.Title) == "" && len(ch.Items) == 0 {
		return nil, ErrNotFeed
	}
	f := &Feed{Title: clean(ch.Title)}
	for _, a := range ch.Author {
		if a.XMLName.Local == "author" && clean(a.Text) != "" {
			if f.Author == "" || a.XMLName.Space == itunesNS {
				f.Author = clean(a.Text)
			}
		}
	}
	for _, href := range ch.ITunesImage {
		if strings.TrimSpace(href) != "" {
			f.Image = strings.TrimSpace(href)
			break
		}
	}
	if f.Image == "" {
		f.Image = strings.TrimSpace(ch.Image.URL)
	}
	seen := map[string]bool{}
	for _, it := range ch.Items {
		u := strings.TrimSpace(it.Enclosure.URL)
		if u == "" {
			continue
		}
		e := Episode{GUID: clean(it.GUID), Title: clean(it.Title), URL: u, Type: strings.TrimSpace(it.Enclosure.Type)}
		if e.GUID == "" {
			e.GUID = u
		}
		// a repeated guid (feeds that re-post an episode) is the same
		// episode: the first one, which feeds list newest first, wins
		if seen[e.GUID] {
			continue
		}
		seen[e.GUID] = true
		if e.Title == "" {
			e.Title = path.Base(u)
		}
		e.Length, _ = strconv.ParseInt(strings.TrimSpace(it.Enclosure.Length), 10, 64)
		e.Published = ParseDate(it.PubDate)
		e.Duration = ParseDuration(it.Duration)
		f.Episodes = append(f.Episodes, e)
	}
	return f, nil
}

const itunesNS = "http://www.itunes.com/dtds/podcast-1.0.dtd"

// decodeRSS finds the channel and decodes it.
func decodeRSS(d *xml.Decoder, doc *rss) error {
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %v", ErrNotFeed, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "rss", "RDF":
			continue
		case "channel":
			if err := decodeChannel(d, se, doc); err != nil {
				return fmt.Errorf("%w: %v", ErrNotFeed, err)
			}
			return nil
		default:
			return ErrNotFeed
		}
	}
}

func decodeChannel(d *xml.Decoder, start xml.StartElement, doc *rss) error {
	ch := &doc.Channel
	for {
		tok, err := d.Token()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == start.Name.Local {
				return nil
			}
		case xml.StartElement:
			switch {
			case t.Name.Local == "title" && t.Name.Space == "":
				if err := d.DecodeElement(&ch.Title, &t); err != nil {
					return err
				}
			case t.Name.Local == "author":
				var a nsText
				if err := d.DecodeElement(&a, &t); err != nil {
					return err
				}
				ch.Author = append(ch.Author, a)
			case t.Name.Local == "image" && t.Name.Space == itunesNS:
				var im struct {
					Href string `xml:"href,attr"`
				}
				if err := d.DecodeElement(&im, &t); err != nil {
					return err
				}
				ch.ITunesImage = append(ch.ITunesImage, im.Href)
			case t.Name.Local == "image" && t.Name.Space == "":
				if err := d.DecodeElement(&ch.Image, &t); err != nil {
					return err
				}
			case t.Name.Local == "item":
				var it rssItem
				if err := d.DecodeElement(&it, &t); err != nil {
					return err
				}
				ch.Items = append(ch.Items, it)
			default:
				if err := d.Skip(); err != nil {
					return err
				}
			}
		}
	}
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// ParseDate reads an RSS pubDate (RFC 822 and its common variants).
// Unreadable dates are zero.
func ParseDate(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{
		time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
		"Mon, _2 Jan 2006 15:04:05 -0700", "2 Jan 2006 15:04:05 -0700", "02 Jan 2006 15:04:05 -0700",
		"Mon, 02 Jan 06 15:04:05 -0700", "Mon, 2 Jan 2006 15:04 -0700", "Mon, 2 Jan 2006", time.RFC3339, "2006-01-02",
		"Mon, 2 January 2006 15:04:05 -0700", "Mon, 02 Jan 2006 15:04:05 Z",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// ParseDuration reads itunes:duration: seconds, MM:SS or HH:MM:SS.
func ParseDuration(s string) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	var total float64
	for _, p := range strings.Split(s, ":") {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || v < 0 {
			return 0
		}
		total = total*60 + v
	}
	return time.Duration(total * float64(time.Second))
}

// charsetReader decodes the feeds' non-UTF-8 encodings that need no tables
// beyond Windows-1252's 32 extra characters (no new modules: B1-T39).
func charsetReader(charset string, in io.Reader) (io.Reader, error) {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return in, nil
	case "iso-8859-1", "latin1", "latin-1", "iso8859-1", "windows-1252", "cp1252":
		b, err := io.ReadAll(in)
		if err != nil {
			return nil, err
		}
		var out bytes.Buffer
		for _, c := range b {
			r := rune(c)
			if c >= 0x80 && c < 0xa0 {
				if w := cp1252[c-0x80]; w != 0 {
					r = w
				}
			}
			out.WriteRune(r)
		}
		return &out, nil
	}
	return nil, fmt.Errorf("unsupported feed encoding %q", charset)
}

var cp1252 = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

// HostError is a feed or episode host that failed: it answered with an
// error, or couldn't be reached. The problem is on the host's side, not
// Quaver's.
type HostError struct {
	URL    string
	Status int // the HTTP status, or 0 for a connection that failed
	Err    error
}

func (e *HostError) Error() string {
	h := e.Host()
	if e.Status != 0 {
		return fmt.Sprintf("%s returned HTTP %d", h, e.Status)
	}
	return fmt.Sprintf("%s: %v", h, e.Err)
}

func (e *HostError) Unwrap() error { return e.Err }

// Host is the host part of the URL.
func (e *HostError) Host() string {
	if u, err := url.Parse(e.URL); err == nil && u.Host != "" {
		return u.Host
	}
	return e.URL
}

// UserAgent is sent with every feed, artwork and episode request.
var UserAgent = "Quaver/1 (podcast sync; +https://github.com/jessejwatson/rockbox)"

// Get fetches a URL, as a HostError when the host fails.
func Get(ctx context.Context, hc *http.Client, u string) (*http.Response, error) {
	if hc == nil {
		hc = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("bad URL %q: %w", u, err)
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &HostError{URL: u, Err: err}
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, &HostError{URL: u, Status: resp.StatusCode, Err: errors.New(resp.Status)}
	}
	return resp, nil
}

// MaxFeed is the largest feed read (some shows publish their whole
// back catalogue in one document).
const MaxFeed = 32 << 20

// Fetch downloads and parses a feed. A feed that isn't one is a HostError
// too: the address or the host is wrong, not Quaver.
func Fetch(ctx context.Context, hc *http.Client, feedURL string) (*Feed, error) {
	resp, err := Get(ctx, hc, feedURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	f, err := Parse(io.LimitReader(resp.Body, MaxFeed))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &HostError{URL: feedURL, Err: err}
	}
	if f.Title == "" {
		f.Title = feedURL
	}
	return f, nil
}

// ValidUTF8 replaces invalid bytes, so a title is safe to show and save.
func ValidUTF8(s string) string { return strings.ToValidUTF8(s, string(utf8.RuneError)) }
