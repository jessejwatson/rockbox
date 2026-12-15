// SPDX-License-Identifier: GPL-2.0-or-later

// Package podcast reads podcast feeds (RSS 2.0 with the iTunes tags, and Atom) and
// OPML subscription lists, searches Apple's podcast directory, and keeps
// the player's per-episode state file and this computer's episode cache
// (B1-T39).
package podcast

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// Feed is a parsed show.
type Feed struct {
	Title    string
	Author   string
	Image    string // the show's artwork URL (itunes:image, else image/url)
	Episodes []Episode

	Link       string // the show's web page (the channel's <link>)
	NewFeedURL string // itunes:new-feed-url: the address the show says it has moved to
	// Warnings are the problems the parse got past: a feed that breaks off
	// part way, items that couldn't be read, guids that mean nothing.
	Warnings []string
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
		case "mp3", "m4a", "aac", "ogg", "oga", "opus", "flac", "wav", "mp4", "m4b", "m4v":
			if x == "mp4" || x == "m4b" || x == "m4v" {
				return "m4a"
			}
			return x
		}
	}
	switch t := strings.ToLower(strings.TrimSpace(strings.Split(e.Type, ";")[0])); t {
	case "audio/mp4", "audio/x-m4a", "audio/m4a", "video/mp4", "audio/x-m4b", "video/x-m4v":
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

// The feed is walked by hand, on encoding/xml's raw tokens (B1-T47). Real
// feeds put raw HTML in their items (<p>, <br>, <img>, stray </p> and
// </div>), and the decoder's own element matching, given an end tag that
// doesn't match, closes every open element up to the root: one stray tag in
// one description ended the channel, and the feed seemed to have no episodes
// (the <link> of B1-T45 was one case of it). The walker instead knows the
// shape of a feed: an item is wherever an <item> (or Atom <entry>) starts,
// a field is read up to its own end tag but never past the item's, and the
// HTML in between is passed over.

const (
	itunesNS  = "http://www.itunes.com/dtds/podcast-1.0.dtd"
	atomNS    = "http://www.w3.org/2005/Atom"
	mediaNS   = "http://search.yahoo.com/mrss"
	contentNS = "http://purl.org/rss/1.0/modules/content"
	dcNS      = "http://purl.org/dc/elements/1.1"
)

// conventional is the namespace of each prefix as feeds use it, for the
// feeds that forget to declare one.
var conventional = map[string]string{"itunes": itunesNS, "atom": atomNS, "media": mediaNS, "content": contentNS, "dc": dcNS}

// nsKey is a namespace for comparing: feeds spell Apple's in more than one
// case, and some end Media RSS's with a / and some don't.
func nsKey(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	u = strings.Replace(u, "https://", "http://", 1)
	return strings.TrimRight(u, "/")
}

// ErrNotFeed is a document that isn't a podcast feed.
var ErrNotFeed = errors.New("not a podcast feed (no RSS channel or Atom feed)")

// NoEpisodesError is a feed with items of which Parse kept none: never an
// empty feed without a word (B1-T47). It is an ErrNotFeed: as far as Quaver
// can tell, it isn't a podcast.
type NoEpisodesError struct {
	Items    int    // the items read
	Tags     int    // the <item>s (or <entry>s) in the document's text
	NoMedia  int    // items without an enclosure
	NotAudio int    // items whose enclosures are all something else (images, pages)
	NoURL    int    // items whose enclosure's address can't be used
	Type     string // an enclosure type that wasn't audio
	URL      string // an enclosure address that couldn't be used
	Broken   error  // the XML error the parse stopped at, if any
}

func (e *NoEpisodesError) Error() string {
	if e.Items == 0 {
		s := fmt.Sprintf("the feed has %d %s but none could be read", e.Tags, plural(e.Tags, "item"))
		if e.Broken != nil {
			s += ": " + e.Broken.Error()
		}
		return s
	}
	var why []string
	if e.NoMedia > 0 {
		why = append(why, fmt.Sprintf("%d %s no enclosure", e.NoMedia, has(e.NoMedia)))
	}
	if e.NotAudio > 0 {
		why = append(why, fmt.Sprintf("%d %s only enclosures that aren't audio (%s)", e.NotAudio, has(e.NotAudio), e.Type))
	}
	if e.NoURL > 0 {
		why = append(why, fmt.Sprintf("%d %s an enclosure address that can't be used (%q)", e.NoURL, has(e.NoURL), e.URL))
	}
	s := fmt.Sprintf("none of the feed's %d %s has audio: %s", e.Items, plural(e.Items, "item"), strings.Join(why, ", "))
	if e.Broken != nil {
		s += "; and the feed breaks off: " + e.Broken.Error()
	}
	return s
}

// Is makes it an ErrNotFeed.
func (e *NoEpisodesError) Is(target error) bool { return target == ErrNotFeed }

func plural(n int, s string) string {
	if n == 1 {
		return s
	}
	return s + "s"
}

func has(n int) string {
	if n == 1 {
		return "has"
	}
	return "have"
}

// Parse reads an RSS (or Atom) feed. Items without audio are left out. An
// enclosure's relative address is read against the feed's own (its
// atom:link rel="self"), else the show's page: ParseFeed when the feed's
// address is known.
func Parse(r io.Reader) (*Feed, error) { return ParseFeed(r, "") }

// ParseFeed reads a feed fetched from feedURL.
func ParseFeed(r io.Reader, feedURL string) (*Feed, error) {
	tc := &tagCounter{r: r}
	d := xml.NewDecoder(tc)
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charsetReader
	p := &parser{d: d, ns: map[string]string{}, f: &Feed{}}
	if err := p.walk(); err != nil {
		return nil, err
	}
	if p.err != nil {
		// count the items the break hid
		_, _ = io.Copy(io.Discard, tc)
	}
	tags := tc.items
	if p.atom {
		tags = tc.entries
	}
	return p.feed(feedURL, tags)
}

type parser struct {
	d      *xml.Decoder
	back   xml.Token         // a token read too far, given back
	ns     map[string]string // prefix → namespace, from every xmlns seen
	done   bool
	err    error // the XML error the walk stopped at (the end isn't one)
	atom   bool
	root   xml.Name
	closed bool // the root's end tag was read

	f                 *Feed
	author, itAuthor  string
	itImage, rssImage string
	logo, icon, self  string
	items             []item
}

type item struct {
	title, itTitle, guid, date, altDate, duration string
	encs, media                                   []enclosure
}

// or fills it's empty fields from d's.
func (it *item) or(d item) {
	for _, f := range []struct {
		dst *string
		src string
	}{{&it.title, d.title}, {&it.itTitle, d.itTitle},
		{&it.guid, d.guid}, {&it.date, d.date}, {&it.altDate, d.altDate}, {&it.duration, d.duration}} {
		if *f.dst == "" {
			*f.dst = f.src
		}
	}
	if len(it.encs) == 0 {
		it.encs = d.encs
	}
	it.media = append(it.media, d.media...)
}

type enclosure struct{ url, typ, length string }

// next is the next token (a copy), or false at the end or an XML error.
func (p *parser) next() (xml.Token, bool) {
	if p.back != nil {
		t := p.back
		p.back = nil
		return t, true
	}
	if p.done {
		return nil, false
	}
	t, err := p.d.RawToken()
	if err != nil {
		p.done = true
		if err != io.EOF {
			p.err = err
		}
		return nil, false
	}
	t = xml.CopyToken(t)
	if se, ok := t.(xml.StartElement); ok {
		for _, a := range se.Attr {
			switch {
			case a.Name.Space == "xmlns":
				p.ns[a.Name.Local] = a.Value
			case a.Name.Space == "" && a.Name.Local == "xmlns":
				p.ns[""] = a.Value
			}
		}
	}
	return t, true
}

// is reports whether n is local in namespace ns.
func (p *parser) is(n xml.Name, ns, local string) bool {
	if !strings.EqualFold(n.Local, local) || n.Space == "" {
		return false
	}
	u, ok := p.ns[n.Space]
	if !ok {
		u = conventional[strings.ToLower(n.Space)]
	}
	return nsKey(u) == nsKey(ns)
}

// plain reports whether n is the feed's own local: RSS's unprefixed
// elements, or Atom's.
func (p *parser) plain(n xml.Name, local string) bool {
	if !strings.EqualFold(n.Local, local) {
		return false
	}
	return n.Space == "" || p.atom && p.is(n, atomNS, local)
}

func (p *parser) isItem(n xml.Name) bool {
	if p.atom {
		return p.plain(n, "entry")
	}
	return p.plain(n, "item")
}

// isOuter is the root or the channel.
func (p *parser) isOuter(n xml.Name) bool {
	if p.atom {
		return p.plain(n, "feed")
	}
	return strings.EqualFold(n.Local, "rss") || strings.EqualFold(n.Local, "RDF") || p.plain(n, "channel")
}

// attrOnly is an element read for its attributes and never treated as
// open: feeds leave some unclosed, HTML style.
func (p *parser) attrOnly(n xml.Name) bool {
	return p.plain(n, "enclosure") || p.atom && p.plain(n, "link") || p.is(n, itunesNS, "image") ||
		p.is(n, itunesNS, "category") || p.is(n, atomNS, "link") || p.is(n, mediaNS, "content") ||
		p.is(n, mediaNS, "thumbnail")
}

func attr(se xml.StartElement, local string) string {
	for _, a := range se.Attr {
		if strings.EqualFold(a.Name.Local, local) && a.Name.Space == "" {
			return strings.TrimSpace(a.Value)
		}
	}
	return ""
}

// walk finds the root and reads the document.
func (p *parser) walk() error {
	for {
		t, ok := p.next()
		if !ok {
			if p.err != nil {
				return fmt.Errorf("%w: %v", ErrNotFeed, p.err)
			}
			return ErrNotFeed
		}
		se, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch strings.ToLower(se.Name.Local) {
		case "rss", "rdf", "channel":
		case "feed":
			p.atom = true
		default:
			return ErrNotFeed
		}
		p.root = se.Name
		p.body()
		if p.err == nil && !p.closed {
			// encoding/xml, not strict, ends a document cut short without
			// an error
			p.err = fmt.Errorf("the document ends before its </%s>", p.root.Local)
		}
		return nil
	}
}

// body reads the show's fields and its items. Elements that aren't fields
// are kept open on a stack, matched by name, so their contents (an image's
// title, an itunes:owner's name, a podcast:liveItem) aren't taken for the
// show's; an item is read wherever it starts.
func (p *parser) body() {
	var open []xml.Name
	for {
		t, ok := p.next()
		if !ok {
			return
		}
		switch t := t.(type) {
		case xml.StartElement:
			switch {
			case p.isItem(t.Name):
				open = open[:0] // what's still open was left unclosed
				p.item(t)
			case p.isOuter(t.Name):
			case len(open) == 0 && p.showField(t):
			case p.attrOnly(t.Name):
			default:
				open = append(open, t.Name)
			}
		case xml.EndElement:
			if t.Name == p.root {
				p.closed = true
			}
			if p.isOuter(t.Name) {
				open = open[:0]
				continue
			}
			for i := len(open) - 1; i >= 0; i-- {
				if open[i] == t.Name {
					open = open[:i]
					break
				}
			}
		}
	}
}

// showField reads one of the show's fields, if se is one.
func (p *parser) showField(se xml.StartElement) bool {
	n := se.Name
	switch {
	case p.plain(n, "title"):
		if s := cleanText(p.text(se)); p.f.Title == "" {
			p.f.Title = s
		}
	case p.atom && p.plain(n, "link"), p.is(n, atomNS, "link"):
		switch rel := strings.ToLower(attr(se, "rel")); {
		case rel == "self" && p.self == "":
			p.self = attr(se, "href")
		case p.atom && (rel == "" || rel == "alternate") && p.f.Link == "":
			p.f.Link = attr(se, "href")
		}
	case p.plain(n, "link"):
		if s := strings.TrimSpace(p.text(se)); p.f.Link == "" {
			p.f.Link = s
		}
	case p.is(n, itunesNS, "new-feed-url"):
		p.f.NewFeedURL = strings.TrimSpace(p.text(se))
	case p.is(n, itunesNS, "author"):
		p.itAuthor = cleanText(p.text(se))
	case p.plain(n, "author"):
		if p.atom {
			p.author = cleanText(p.child(se, "name"))
		} else {
			p.author = cleanText(p.text(se))
		}
	case p.is(n, itunesNS, "image"):
		if h := attr(se, "href"); p.itImage == "" {
			p.itImage = h
		}
	case !p.atom && p.plain(n, "image"):
		p.rssImage = strings.TrimSpace(p.child(se, "url"))
	case p.atom && p.plain(n, "logo"):
		p.logo = strings.TrimSpace(p.text(se))
	case p.atom && p.plain(n, "icon"):
		p.icon = strings.TrimSpace(p.text(se))
	default:
		return false
	}
	return true
}

// item reads an item, up to its end or the next item's start (an item
// left unclosed). A channel's or feed's end tag inside an item is stray
// HTML: an item ends only at an item's tag. Elements that aren't fields
// are kept open on a stack, as in body: the item's own fields win over the
// ones nested in them, which are used only for fields the item lacks (in
// case what looked open was an empty element left unclosed).
func (p *parser) item(start xml.StartElement) {
	var it, deep item
	var open []xml.Name
	defer func() {
		it.or(deep)
		p.items = append(p.items, it)
	}()
	for {
		t, ok := p.next()
		if !ok {
			return
		}
		switch t := t.(type) {
		case xml.StartElement:
			if p.isItem(t.Name) || p.isOuter(t.Name) {
				p.back = t
				return
			}
			dst := &it
			if len(open) > 0 {
				dst = &deep
			}
			if !p.itemField(dst, t) && !p.attrOnly(t.Name) {
				open = append(open, t.Name)
			}
		case xml.EndElement:
			if p.isItem(t.Name) {
				return
			}
			for i := len(open) - 1; i >= 0; i-- {
				if open[i] == t.Name {
					open = open[:i]
					break
				}
			}
		}
	}
}

// itemField reads one of an item's fields, if se is one (false if not).
func (p *parser) itemField(it *item, se xml.StartElement) bool {
	n := se.Name
	first := func(dst *string) {
		if s := p.text(se); *dst == "" {
			*dst = s
		}
	}
	switch {
	case p.plain(n, "title"):
		first(&it.title)
	case p.is(n, itunesNS, "title"):
		first(&it.itTitle)
	case !p.atom && p.plain(n, "guid"), p.atom && p.plain(n, "id"):
		first(&it.guid)
	case !p.atom && p.plain(n, "pubDate"), p.atom && p.plain(n, "published"):
		first(&it.date)
	case p.atom && p.plain(n, "updated"), p.is(n, dcNS, "date"):
		first(&it.altDate)
	case p.is(n, itunesNS, "duration"):
		first(&it.duration)
	case !p.atom && p.plain(n, "enclosure"):
		it.encs = append(it.encs, enclosure{attr(se, "url"), attr(se, "type"), attr(se, "length")})
	case p.atom && p.plain(n, "link"):
		if strings.EqualFold(attr(se, "rel"), "enclosure") {
			it.encs = append(it.encs, enclosure{attr(se, "href"), attr(se, "type"), attr(se, "length")})
		}
	case p.is(n, mediaNS, "content"):
		it.media = append(it.media, enclosure{attr(se, "url"), attr(se, "type"), attr(se, "fileSize")})
	case p.plain(n, "description"), p.plain(n, "summary"), p.plain(n, "content"), p.is(n, contentNS, "encoded"),
		p.is(n, itunesNS, "summary"), p.is(n, itunesNS, "subtitle"), p.is(n, mediaNS, "description"):
		p.text(se) // HTML: passed over whole, whatever its tags
	default:
		return false // gone into by the caller
	}
	return true
}

// text reads an element's text, its children's included, up to its end
// tag; or up to an item's start or end, left in place for the caller (a
// field left unclosed).
func (p *parser) text(start xml.StartElement) string {
	var b strings.Builder
	for {
		t, ok := p.next()
		if !ok {
			return b.String()
		}
		switch t := t.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.StartElement:
			if p.isItem(t.Name) || p.isOuter(t.Name) {
				p.back = t
				return b.String()
			}
		case xml.EndElement:
			if t.Name == start.Name {
				return b.String()
			}
			if p.isItem(t.Name) {
				p.back = t
				return b.String()
			}
		}
	}
}

// child is the text of start's first child named local (an RSS image's
// url, an Atom author's name), read to start's end.
func (p *parser) child(start xml.StartElement, local string) string {
	var s string
	for {
		t, ok := p.next()
		if !ok {
			return s
		}
		switch t := t.(type) {
		case xml.StartElement:
			if p.isItem(t.Name) || p.isOuter(t.Name) {
				p.back = t
				return s
			}
			if p.plain(t.Name, local) && s == "" {
				s = p.text(t)
			}
		case xml.EndElement:
			if t.Name == start.Name {
				return s
			}
			if p.isItem(t.Name) {
				p.back = t
				return s
			}
		}
	}
}

// feed builds the Feed from what the walk read.
func (p *parser) feed(feedURL string, tags int) (*Feed, error) {
	f := p.f
	if len(p.items) == 0 && tags == 0 {
		if p.err != nil {
			return nil, fmt.Errorf("%w: %v", ErrNotFeed, p.err)
		}
		if f.Title == "" {
			return nil, ErrNotFeed
		}
	}
	f.Author = firstOf(p.itAuthor, p.author)
	f.Image = firstOf(p.itImage, p.rssImage, p.logo, p.icon)
	base := baseURL(feedURL, p.self, f.Link)
	if f.NewFeedURL != "" {
		f.NewFeedURL = resolve(base, f.NewFeedURL)
	}

	noEps := &NoEpisodesError{Items: len(p.items), Tags: tags, Broken: p.err}
	type cand struct {
		e     Episode
		guid  string // the feed's own, or ""
		title string
	}
	var cands []cand
	for _, it := range p.items {
		enc, why, bad := pick(it, base)
		switch why {
		case "none":
			noEps.NoMedia++
			continue
		case "type":
			noEps.NotAudio++
			if noEps.Type == "" {
				noEps.Type = bad
			}
			continue
		case "url":
			noEps.NoURL++
			if noEps.URL == "" {
				noEps.URL = bad
			}
			continue
		}
		e := Episode{GUID: clean(it.guid), Title: firstOf(cleanText(it.title), cleanText(it.itTitle)), URL: enc.url,
			Type: strings.TrimSpace(enc.typ)}
		if e.Title == "" {
			e.Title = path.Base(e.URL)
			if u, err := url.Parse(e.URL); err == nil && u.Path != "" {
				e.Title = path.Base(u.Path)
			}
		}
		e.Length, _ = strconv.ParseInt(strings.TrimSpace(enc.length), 10, 64)
		e.Published = ParseDate(it.date)
		if e.Published.IsZero() {
			e.Published = ParseDate(it.altDate)
		}
		e.Duration = ParseDuration(it.duration)
		cands = append(cands, cand{e: e, guid: e.GUID, title: e.Title})
	}

	// guids: an item's own, else its enclosure's address. A guid seen
	// before is the same episode posted again: the first, which feeds list
	// newest first, wins. Unless most items share their guids: then the
	// feed's guids mean nothing (a host that gives every item the show's
	// address) and the addresses are the ids.
	byURL := false
	if distinct := countDistinct(cands, func(c cand) string { return firstOf(c.guid, c.e.URL) }); len(cands)-distinct >= 2 &&
		2*(len(cands)-distinct) > len(cands) {
		byURL = true
		f.Warnings = append(f.Warnings, fmt.Sprintf("the feed's %d episodes have only %d different guids: they're told apart by their addresses",
			len(cands), distinct))
	}
	seen := map[string]bool{}
	for _, c := range cands {
		e := c.e
		if e.GUID == "" || byURL {
			e.GUID = e.URL
		}
		if seen[e.GUID] {
			continue
		}
		seen[e.GUID] = true
		f.Episodes = append(f.Episodes, e)
	}

	if len(f.Episodes) == 0 && (len(p.items) > 0 || tags > 0) {
		return nil, noEps
	}
	if p.err != nil {
		f.Warnings = append(f.Warnings, fmt.Sprintf("the feed breaks off (%v): kept the %d %s before it",
			p.err, len(f.Episodes), plural(len(f.Episodes), "episode")))
	} else if tags > len(p.items) {
		f.Warnings = append(f.Warnings, fmt.Sprintf("only %d of the feed's %d items could be read", len(p.items), tags))
	}
	return f, nil
}

func countDistinct[T any](xs []T, key func(T) string) int {
	m := map[string]bool{}
	for _, x := range xs {
		m[key(x)] = true
	}
	return len(m)
}

func firstOf(s ...string) string {
	for _, x := range s {
		if x = strings.TrimSpace(x); x != "" {
			return x
		}
	}
	return ""
}

// pick is the item's enclosure to download: its best by type (audio, then
// what may be audio, then video), first among equals, with an address
// that can be used; its media:content when it has no enclosure. why is ""
// when there is one, else "none", "type" or "url", with the type or address
// in bad.
func pick(it item, base string) (enc enclosure, why, bad string) {
	encs := it.encs
	if len(encs) == 0 {
		encs = it.media
	}
	if len(encs) == 0 {
		return enc, "none", ""
	}
	ranked := slices.Clone(encs)
	slices.SortStableFunc(ranked, func(a, b enclosure) int { return mediaRank(b) - mediaRank(a) })
	why = "type"
	bad = firstOf(ranked[0].typ, ranked[0].url)
	for _, e := range ranked {
		if mediaRank(e) == 0 {
			break
		}
		if u := resolve(base, e.url); isHTTP(u) {
			e.url = u
			return e, "", ""
		}
		if why == "type" {
			why, bad = "url", e.url
		}
	}
	return enclosure{}, why, bad
}

var (
	audioExt  = []string{"mp3", "m4a", "aac", "ogg", "oga", "opus", "flac", "wav", "m4b", "mpga", "mp2"}
	videoExt  = []string{"mp4", "m4v", "mov"}
	otherExt  = []string{"jpg", "jpeg", "png", "gif", "webp", "pdf", "txt", "html", "htm", "srt", "vtt", "json", "m3u8"}
	unknownTy = []string{"", "application/octet-stream", "binary/octet-stream", "application/binary", "application/x-unknown"}
)

// mediaRank: 3 audio, 2 maybe audio (nothing says), 1 video, 0 not media.
func mediaRank(e enclosure) int {
	t := strings.ToLower(strings.TrimSpace(strings.Split(e.typ, ";")[0]))
	switch {
	case strings.HasPrefix(t, "audio/"), t == "application/ogg":
		return 3
	case strings.HasPrefix(t, "video/"):
		return 1
	case !slices.Contains(unknownTy, t):
		return 0
	}
	ext := ""
	if u, err := url.Parse(strings.TrimSpace(e.url)); err == nil {
		ext = strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), "."))
	}
	switch {
	case slices.Contains(audioExt, ext):
		return 3
	case slices.Contains(videoExt, ext):
		return 1
	case slices.Contains(otherExt, ext):
		return 0
	}
	return 2
}

// baseURL is what relative addresses are read against: the feed's address,
// else its self link, else the show's page.
func baseURL(c ...string) string {
	for _, s := range c {
		if isHTTP(strings.TrimSpace(s)) {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func isHTTP(s string) bool {
	l := strings.ToLower(s)
	return (strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")) && len(s) > len("https://")
}

// resolve reads ref against base: an address without its scheme
// (//host/…) takes base's, or https; a relative one needs a base.
func resolve(base, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || isHTTP(ref) {
		return ref
	}
	if strings.HasPrefix(ref, "//") {
		scheme := "https"
		if b, err := url.Parse(base); err == nil && b.Scheme != "" {
			scheme = b.Scheme
		}
		return scheme + ":" + ref
	}
	if base == "" {
		return ref
	}
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil || (r.Scheme != "" && r.Scheme != "http" && r.Scheme != "https") {
		return ref
	}
	return b.ResolveReference(r).String()
}

// tagCounter counts the <item>s and <entry>s in the document's text as it
// is read: the walk's tally checked against the text's, so that a walk
// that loses items can't go unnoticed. Tags inside CDATA sections and
// comments (show notes that quote "<item>") aren't counted.
type tagCounter struct {
	r              io.Reader
	pending        []byte // the end of the last read, not yet decided
	in             string // "", or the end of the CDATA section or comment the text is in
	items, entries int
}

func (c *tagCounter) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	if n > 0 || err != nil {
		c.pending = c.scan(append(c.pending, b[:n]...), err != nil)
	}
	return n, err
}

// scan counts the tags in buf, and returns what's left to decide when the
// next bytes come (all of it decided at the end).
func (c *tagCounter) scan(buf []byte, end bool) []byte {
	const longest = len("<![CDATA[")
	i := 0
	for i < len(buf) {
		if c.in != "" {
			j := bytes.Index(buf[i:], []byte(c.in))
			if j < 0 {
				if end {
					return nil
				}
				return slices.Clone(buf[max(i, len(buf)-len(c.in)+1):])
			}
			i += j + len(c.in)
			c.in = ""
			continue
		}
		j := bytes.IndexByte(buf[i:], '<')
		if j < 0 {
			return nil
		}
		i += j
		rest := buf[i:]
		if len(rest) < longest && !end {
			return slices.Clone(rest)
		}
		switch {
		case bytes.HasPrefix(rest, []byte("<![CDATA[")):
			c.in, i = "]]>", i+len("<![CDATA[")
		case bytes.HasPrefix(rest, []byte("<!--")):
			c.in, i = "-->", i+len("<!--")
		case isTag(rest, "<item"):
			c.items++
			i += len("<item")
		case isTag(rest, "<entry"):
			c.entries++
			i += len("<entry")
		default:
			i++
		}
	}
	return nil
}

// isTag reports whether b starts with tag and a space, > or /.
func isTag(b []byte, tag string) bool {
	if len(b) <= len(tag) || !bytes.HasPrefix(b, []byte(tag)) {
		return false
	}
	switch b[len(tag)] {
	case ' ', '\t', '\r', '\n', '>', '/':
		return true
	}
	return false
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// cleanText is a title or name: HTML's entities are undone once more, for
// Atom's type="html" and the feeds that escape twice ("Rock &amp;amp; Roll").
func cleanText(s string) string { return clean(html.UnescapeString(s)) }

// ParseDate reads a pubDate: RFC 822 as feeds write it (with or without
// the weekday, the seconds or the zone; two-digit years; numeric zones with
// or without a colon; zone names), or ISO 8601. The feed's zone is kept.
// Unreadable dates are zero.
func ParseDate(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04Z07:00",
		"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02 15:04:05 -0700", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\r' || r == '\n' })
	if len(f) > 0 && isWeekday(f[0]) {
		f = f[1:]
	}
	if len(f) >= 2 && month(f[0]) > 0 && !(month(f[1]) > 0) { // Dec 07 2026
		f[0], f[1] = f[1], f[0]
	}
	if len(f) < 3 {
		return time.Time{}
	}
	day, err1 := strconv.Atoi(f[0])
	mon := month(f[1])
	year, err2 := strconv.Atoi(f[2])
	if err1 != nil || err2 != nil || mon == 0 || day < 1 || day > 31 || year < 0 {
		return time.Time{}
	}
	if len(f[2]) <= 2 {
		year += 2000
		if year >= 2070 {
			year -= 100
		}
	}
	var hh, mm, ss int
	rest := f[3:]
	if len(rest) > 0 && strings.Contains(rest[0], ":") {
		parts := strings.Split(rest[0], ":")
		if len(parts) > 3 {
			return time.Time{}
		}
		vals := make([]int, 3)
		for i, p := range parts {
			if i == 2 {
				p, _, _ = strings.Cut(p, ".")
			}
			v, err := strconv.Atoi(p)
			if err != nil {
				return time.Time{}
			}
			vals[i] = v
		}
		hh, mm, ss = vals[0], vals[1], vals[2]
		rest = rest[1:]
		if len(rest) > 0 && (strings.EqualFold(rest[0], "AM") || strings.EqualFold(rest[0], "PM")) {
			if strings.EqualFold(rest[0], "PM") && hh < 12 {
				hh += 12
			} else if strings.EqualFold(rest[0], "AM") && hh == 12 {
				hh = 0
			}
			rest = rest[1:]
		}
	}
	if hh > 23 || mm > 59 || ss > 60 {
		return time.Time{}
	}
	loc := time.UTC
	if len(rest) > 0 {
		loc = zone(rest[0])
	}
	t := time.Date(year, time.Month(mon), day, hh, mm, ss, 0, loc)
	if t.Day() != day { // 31 Nov
		return time.Time{}
	}
	return t
}

func isWeekday(s string) bool {
	if len(s) < 3 || !isAlpha(s) {
		return false
	}
	switch strings.ToLower(s[:3]) {
	case "mon", "tue", "wed", "thu", "fri", "sat", "sun":
		return true
	}
	return false
}

func month(s string) int {
	if len(s) < 3 || !isAlpha(s) {
		return 0
	}
	i := strings.Index("janfebmaraprmayjunjulaugsepoctnovdec", strings.ToLower(s[:3]))
	if i < 0 || i%3 != 0 {
		return 0
	}
	return i/3 + 1
}

func isAlpha(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

// zoneNames are RFC 822's zones and the others feeds use.
var zoneNames = map[string]int{
	"UT": 0, "UTC": 0, "GMT": 0, "Z": 0, "EST": -5, "EDT": -4, "CST": -6, "CDT": -5, "MST": -7, "MDT": -6,
	"PST": -8, "PDT": -7, "AKST": -9, "AKDT": -8, "HST": -10, "BST": 1, "CET": 1, "CEST": 2, "EET": 2, "EEST": 3,
	"AEST": 10, "AEDT": 11, "ACST": 9, "AWST": 8, "NZST": 12, "NZDT": 13, "JST": 9,
}

// zone reads +0000, -05:00, +05, GMT+10, or a zone's name; UTC when it
// can't.
func zone(s string) *time.Location {
	u := strings.ToUpper(strings.Trim(s, "()"))
	if h, ok := zoneNames[u]; ok {
		if h == 0 {
			return time.UTC
		}
		return time.FixedZone(u, h*3600)
	}
	for _, p := range []string{"GMT", "UTC", "UT"} {
		if strings.HasPrefix(u, p) && len(u) > len(p) {
			u = u[len(p):]
			break
		}
	}
	if len(u) < 2 || (u[0] != '+' && u[0] != '-') {
		return time.UTC
	}
	digits := strings.ReplaceAll(u[1:], ":", "")
	var h, m int
	var err error
	switch len(digits) {
	case 1, 2:
		h, err = strconv.Atoi(digits)
	case 3, 4:
		h, err = strconv.Atoi(digits[:len(digits)-2])
		if err == nil {
			m, err = strconv.Atoi(digits[len(digits)-2:])
		}
	default:
		return time.UTC
	}
	if err != nil || h > 14 || m > 59 {
		return time.UTC
	}
	off := h*3600 + m*60
	if u[0] == '-' {
		off = -off
	}
	if off == 0 {
		return time.UTC
	}
	return time.FixedZone("", off)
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
	URL string
	// Final is the address the failure happened at, when redirects led
	// elsewhere (B1-T46: episode links go through tracking redirects to a
	// CDN); "" when it's URL.
	Final  string
	Status int // the HTTP status, or 0 for a connection that failed
	Err    error
}

func (e *HostError) Error() string {
	h := e.Host()
	if f := e.FailedHost(); f != h {
		h += " (redirected to " + f + ")"
	}
	if e.Status != 0 {
		return fmt.Sprintf("%s returned HTTP %d", h, e.Status)
	}
	return fmt.Sprintf("%s: %v", h, e.Err)
}

func (e *HostError) Unwrap() error { return e.Err }

// Host is the host part of the URL.
func (e *HostError) Host() string { return hostOf(e.URL) }

// FailedHost is the host the failure happened at: Final's, or URL's.
func (e *HostError) FailedHost() string {
	if e.Final != "" {
		return hostOf(e.Final)
	}
	return e.Host()
}

func hostOf(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

// Kinds of HostError (B1-T46), so a message can say what happened rather
// than "can't reach" for everything without an HTTP status.
const (
	KindStatus  = "status"   // answered with an HTTP error
	KindNotFeed = "not-feed" // answered, but not with a feed
	KindTimeout = "timeout"  // didn't answer (or send) in time
	KindRefused = "refused"  // refused the connection
	KindDNS     = "dns"      // the name isn't known
	KindTLS     = "tls"      // its certificate isn't trusted, or no HTTPS
	KindCut     = "cut"      // the connection broke off partway
	KindConnect = "connect"  // any other connection failure
)

// Kind says what kind of failure it was.
func (e *HostError) Kind() string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var unk x509.UnknownAuthorityError
	var hn x509.HostnameError
	var inv x509.CertificateInvalidError
	var rec tls.RecordHeaderError
	var ne net.Error
	switch {
	case e.Status != 0:
		return KindStatus
	case errors.Is(e.Err, ErrNotFeed):
		return KindNotFeed
	case errors.As(e.Err, &dns):
		return KindDNS
	case errors.As(e.Err, &cert), errors.As(e.Err, &unk), errors.As(e.Err, &hn), errors.As(e.Err, &inv), errors.As(e.Err, &rec):
		return KindTLS
	case errors.Is(e.Err, syscall.ECONNREFUSED):
		return KindRefused
	case errors.Is(e.Err, context.DeadlineExceeded), errors.Is(e.Err, os.ErrDeadlineExceeded), errors.As(e.Err, &ne) && ne.Timeout():
		return KindTimeout
	case errors.Is(e.Err, ErrCut), errors.Is(e.Err, io.ErrUnexpectedEOF), errors.Is(e.Err, syscall.ECONNRESET),
		errors.Is(e.Err, syscall.EPIPE), errors.Is(e.Err, io.EOF):
		return KindCut
	}
	return KindConnect
}

// ErrCut is a download whose body ended before the length its host gave.
var ErrCut = errors.New("the download stopped partway")

// UserAgent is sent with every feed, artwork and episode request. B1-T46:
// a podcast client's, as podcast apps send (hosts and their CDNs filter
// on it); the sync package gives it the version.
var UserAgent = func() string { return "Quaver/dev (podcast client)" }

// Get fetches a URL, as a HostError when the host fails. The error says
// where the redirects led (Final).
func Get(ctx context.Context, hc *http.Client, u string) (*http.Response, error) {
	return get(ctx, hc, u, nil)
}

func get(ctx context.Context, hc *http.Client, u string, mod func(*http.Request)) (*http.Response, error) {
	if hc == nil {
		hc = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("bad URL %q: %w", u, err)
	}
	req.Header.Set("User-Agent", UserAgent())
	req.Header.Set("Accept", "*/*")
	if mod != nil {
		mod(req)
	}
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		he := &HostError{URL: u, Err: err}
		var ue *url.Error
		if errors.As(err, &ue) && ue.URL != u {
			he.Final = ue.URL
		}
		return nil, he
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, &HostError{URL: u, Final: finalURL(resp, u), Status: resp.StatusCode, Err: errors.New(resp.Status)}
	}
	return resp, nil
}

// finalURL is where resp came from, when redirects led away from u.
func finalURL(resp *http.Response, u string) string {
	if resp.Request != nil && resp.Request.URL != nil {
		if f := resp.Request.URL.String(); f != u {
			return f
		}
	}
	return ""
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
	base := feedURL
	if resp.Request != nil && resp.Request.URL != nil {
		base = resp.Request.URL.String() // where the redirects ended
	}
	f, err := ParseFeed(io.LimitReader(resp.Body, MaxFeed), base)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &HostError{URL: feedURL, Final: finalURL(resp, feedURL), Err: err}
	}
	if f.Title == "" {
		f.Title = feedURL
	}
	return f, nil
}

// ValidUTF8 replaces invalid bytes, so a title is safe to show and save.
func ValidUTF8(s string) string { return strings.ToValidUTF8(s, string(utf8.RuneError)) }
