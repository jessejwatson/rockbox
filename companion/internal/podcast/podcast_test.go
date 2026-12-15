// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/podcast/fakepod"
)

const feedXML = `<?xml version="1.0" encoding="ISO-8859-1"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:atom="http://www.w3.org/2005/Atom">
<channel>
  <title>  Caf` + "\xe9" + ` Talk </title>
  <atom:link href="https://example.com/feed" rel="self"/>
  <author>plain@example.com</author>
  <itunes:author>The Caf` + "\xe9" + ` Crew</itunes:author>
  <image><url>https://example.com/small.jpg</url></image>
  <itunes:image href="https://example.com/big.jpg"/>
  <item>
    <title>Second &amp; last</title>
    <guid>ep-2</guid>
    <pubDate>Tue, 07 May 2024 10:00:00 +0000</pubDate>
    <enclosure url="https://cdn.example.com/ep2.m4a?x=1" length="12345678" type="audio/x-m4a"/>
    <itunes:duration>01:02:03</itunes:duration>
  </item>
  <item>
    <title>No audio here</title>
    <guid>post</guid>
  </item>
  <item>
    <title>First</title>
    <pubDate>Mon, 6 May 2024 10:00:00 GMT</pubDate>
    <enclosure url="https://cdn.example.com/ep1" length="0" type="audio/mpeg"/>
    <itunes:duration>754</itunes:duration>
  </item>
</channel>
</rss>`

func TestParse(t *testing.T) {
	f, err := Parse(strings.NewReader(feedXML))
	if err != nil {
		t.Fatal(err)
	}
	if f.Title != "Café Talk" || f.Author != "The Café Crew" || f.Image != "https://example.com/big.jpg" {
		t.Fatalf("%+v", f)
	}
	if len(f.Episodes) != 2 {
		t.Fatalf("episodes %+v", f.Episodes)
	}
	e := f.Episodes[0]
	if e.GUID != "ep-2" || e.Title != "Second & last" || e.Length != 12345678 || e.Ext() != "m4a" ||
		e.Duration != time.Hour+2*time.Minute+3*time.Second || !e.Published.Equal(time.Date(2024, 5, 7, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v", e)
	}
	e = f.Episodes[1]
	if e.GUID != "https://cdn.example.com/ep1" || e.Ext() != "mp3" || e.Duration != 754*time.Second || e.EstSize() != 754*16000 {
		t.Fatalf("%+v %d", e, e.EstSize())
	}
	if n := f.Newest(1); len(n) != 1 || n[0].GUID != "ep-2" {
		t.Fatalf("newest %+v", n)
	}
	if Key("https://x/feed", "a") == Key("https://x/feed", "b") || len(Key("u", "g")) != 12 {
		t.Fatal("keys")
	}
	if _, err := Parse(strings.NewReader("<html><body>nope</body></html>")); !errors.Is(err, ErrNotFeed) {
		t.Fatalf("html: %v", err)
	}
}

func TestParseDuplicatesAndMissingDates(t *testing.T) {
	f, err := Parse(strings.NewReader(`<rss xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"><channel>
<title>Odd</title><itunes:image href=" https://e/a.png "/>
<item><title>Undated</title><guid>u</guid><enclosure url="https://e/u.mp3"/></item>
<item><title>Bad date</title><guid>b</guid><pubDate>sometime</pubDate><enclosure url="https://e/b.mp3"/></item>
<item><title>Dated</title><guid>d</guid><pubDate>Wed, 01 May 2024 08:00:00 -0700</pubDate><enclosure url="https://e/d.mp3"/></item>
<item><title>Dated (repost)</title><guid>d</guid><pubDate>Thu, 02 May 2024 08:00:00 -0700</pubDate><enclosure url="https://e/d2.mp3"/></item>
<item><title>No guid</title><enclosure url="https://e/n.mp3"/></item>
<item><title>No guid again</title><enclosure url="https://e/n.mp3"/></item>
</channel></rss>`))
	if err != nil || f.Image != "https://e/a.png" {
		t.Fatal(f, err)
	}
	var got []string
	for _, e := range f.Episodes {
		got = append(got, e.Title)
	}
	if strings.Join(got, "|") != "Undated|Bad date|Dated|No guid" {
		t.Fatalf("%q", got)
	}
	if !f.Episodes[0].Published.IsZero() || !f.Episodes[1].Published.IsZero() {
		t.Fatalf("%+v", f.Episodes[:2])
	}
	if !f.Episodes[2].Published.Equal(time.Date(2024, 5, 1, 15, 0, 0, 0, time.UTC)) {
		t.Fatal(f.Episodes[2].Published)
	}
	// dated episodes first, the undated ones after in feed order
	if n := f.Newest(2); n[0].Title != "Dated" || n[1].Title != "Undated" {
		t.Fatalf("%+v", n)
	}
}

func TestOPML(t *testing.T) {
	shows, err := ParseOPML(strings.NewReader(`<?xml version="1.0"?><opml version="1.0"><head><title>x</title></head><body>
<outline text="feeds"><outline type="rss" text="One" xmlUrl="https://a/1.xml"/>
<outline type="rss" title="Two" text="ignored" xmlUrl="https://a/2.xml"/></outline>
<outline type="rss" text="One again" xmlUrl="https://a/1.xml"/></body></opml>`))
	if err != nil || len(shows) != 2 || shows[0] != (Show{Title: "One", FeedURL: "https://a/1.xml"}) || shows[1].Title != "Two" {
		t.Fatalf("%+v %v", shows, err)
	}
	if _, err := ParseOPML(strings.NewReader(feedXML)); err == nil {
		t.Fatal("rss read as opml")
	}
}

func TestITunesSearch(t *testing.T) {
	s := fakepod.New()
	defer s.Close()
	s.AddShow("cooking", "Cooking Hour", 1)
	s.AddShow("cars", "Car Talk Again", 1)
	it := &ITunes{BaseURL: s.SearchURL()}
	got, err := it.Search(context.Background(), "cook")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Cooking Hour" || got[0].FeedURL != s.FeedURL("cooking") || got[0].Author != "Cooking Hour Host" {
		t.Fatalf("%+v", got) // the Apple-only show has no feed: left out
	}
	if s.Searches[0] != "cook" {
		t.Fatal(s.Searches)
	}
	bad := &ITunes{BaseURL: s.URL + "/nothing"}
	var he *HostError
	if _, err := bad.Search(context.Background(), "x"); !errors.As(err, &he) || he.Status != 404 {
		t.Fatalf("%v", err)
	}
}

func TestFetchErrors(t *testing.T) {
	s := fakepod.New()
	defer s.Close()
	s.AddShow("a", "A", 2)
	s.FeedStatus["a"] = 503
	var he *HostError
	if _, err := Fetch(context.Background(), nil, s.FeedURL("a")); !errors.As(err, &he) || he.Status != 503 {
		t.Fatalf("%v", err)
	}
	if _, err := Fetch(context.Background(), nil, s.URL+"/art/x.png"); !errors.As(err, &he) || !errors.Is(err, ErrNotFeed) {
		t.Fatalf("not a feed: %v", err)
	}
	if _, err := Fetch(context.Background(), nil, "http://127.0.0.1:1/feed"); !errors.As(err, &he) || he.Status != 0 {
		t.Fatalf("unreachable: %v", err)
	}
}

func TestSubscribeAndImport(t *testing.T) {
	s := fakepod.New()
	defer s.Close()
	s.AddShow("a", "Show A", 2)
	var p config.Podcasts
	ctx := context.Background()
	title, added, err := Subscribe(ctx, nil, &p, " "+s.FeedURL("a")+" ")
	if err != nil || !added || title != "Show A" || p.Subscriptions[0] != (config.Subscription{Title: "Show A", FeedURL: s.FeedURL("a")}) {
		t.Fatal(title, added, err, p)
	}
	hits := s.HitCount("/feeds/a.xml")
	if title, added, err = Subscribe(ctx, nil, &p, s.FeedURL("a")+"/"); err != nil || added || title != "Show A" || s.HitCount("/feeds/a.xml") != hits {
		t.Fatal("again:", title, added, err)
	}
	var he *HostError
	if _, _, err = Subscribe(ctx, nil, &p, s.URL+"/feeds/missing.xml"); !errors.As(err, &he) || he.Status != 404 {
		t.Fatal(err)
	}
	if _, _, err = Subscribe(ctx, nil, &p, "Show B"); err == nil || len(p.Subscriptions) != 1 {
		t.Fatal(err)
	}
	got := Import(&p, []Show{{Title: "Show A", FeedURL: s.FeedURL("a")}, {FeedURL: "https://b/feed"}, {Title: "C", FeedURL: "https://c/feed"}})
	if len(got) != 2 || len(p.Subscriptions) != 3 || p.Subscriptions[1].Title != "https://b/feed" {
		t.Fatalf("%+v %+v", got, p)
	}
}

func TestState(t *testing.T) {
	m := t.TempDir()
	st, err := ReadState(m)
	if err != nil || len(st.Marks) != 0 || st.Played("/Podcasts/A/x.mp3") {
		t.Fatal(st, err)
	}
	os.MkdirAll(filepath.Join(m, ".quaver"), 0o755)
	text := "\uFEFF# a comment\n/Podcasts/A/2024-05-01 One.mp3\t1000\t60000\t0\r\n" +
		"/Podcasts/A/2024-05-02 Two.mp3\t60000\t60000\t1\nsomething else\n/Podcasts/A/bad.mp3\tx\t1\t1\n" +
		"/Podcasts/Café/2024-05-03 Ünï.mp3\t5\t9\t1\n/Podcasts/A/2024-05-01 One.mp3\t2000\t60000\t1\n" +
		"Podcasts/B/2024-05-04 No Slash.mp3\t7\t9\t1\n"
	os.WriteFile(StatePath(m), []byte(text), 0o644)
	before, _ := os.ReadFile(StatePath(m))
	st, err = ReadState(m)
	// the player's form (leading /) and without it, both ways round
	for _, p := range []string{"/Podcasts/A/2024-05-02 Two.mp3", "Podcasts/A/2024-05-02 Two.mp3",
		"/Podcasts/B/2024-05-04 No Slash.mp3", "Podcasts/B/2024-05-04 No Slash.mp3", "/podcasts/b/2024-05-04 no slash.MP3"} {
		if !st.Played(p) {
			t.Errorf("%s: not found", p)
		}
	}
	if m := st.Find("Podcasts/B/2024-05-04 No Slash.mp3"); m == nil || m.Path != "/Podcasts/B/2024-05-04 No Slash.mp3" || m.Position != 7 {
		t.Fatalf("%+v", m)
	}
	if err != nil || len(st.Marks) != 4 || !st.Played("Podcasts/a/2024-05-02 TWO.mp3") || st.Played("/Podcasts/A/bad.mp3") ||
		!st.Played("/Podcasts/Café/2024-05-03 Ünï.mp3") {
		t.Fatalf("%+v %v", st, err)
	}
	// a later line for the same file wins
	if m := st.Find("/Podcasts/A/2024-05-01 One.mp3"); m == nil || m.Position != 2000 || !m.Played {
		t.Fatalf("%+v", m)
	}
	if after, _ := os.ReadFile(StatePath(m)); !bytes.Equal(before, after) {
		t.Fatal("reading changed the file")
	}
}

func TestDownloadTo(t *testing.T) {
	s := fakepod.New()
	defer s.Close()
	s.AddShow("a", "A", 1)
	dst := filepath.Join(t.TempDir(), "x.part")
	f, _ := Fetch(context.Background(), nil, s.FeedURL("a"))
	n, err := DownloadTo(context.Background(), nil, f.Episodes[0].URL, dst)
	if fi, _ := os.Stat(dst); err != nil || n == 0 || fi.Size() != n {
		t.Fatal(n, err)
	}
	s.EpisodeStatus["a"] = 503
	var he *HostError
	if _, err = DownloadTo(context.Background(), nil, f.Episodes[0].URL, dst+"2"); !errors.As(err, &he) || he.Status != 503 {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst + "2"); !os.IsNotExist(err) {
		t.Fatal("left a file")
	}
}

// B1-T45: a <link> in the channel or an item (as nearly every real feed has,
// Huberman Lab's and Rebel News's among them) didn't hide the episodes after
// it: the parser closed <link> as HTML's void element, and its </link> then
// ended the channel.
func TestParseFeedWithLinks(t *testing.T) {
	const feed = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <atom:link href="https://feeds.example.com/show" rel="self" type="application/rss+xml"/>
    <title>Show</title>
    <link>https://www.example.com</link>
    <description>Stray HTML: line<br>break</description>
    <itunes:image href="https://example.com/cover.jpg"/>
    <item>
      <title>One</title>
      <link>https://www.example.com/1</link>
      <description><![CDATA[<p>notes</p>]]></description>
      <guid isPermaLink="false">g1</guid>
      <pubDate>Mon, 14 Dec 2026 09:00:00 -0000</pubDate>
      <enclosure url="https://example.com/1.mp3" length="0" type="audio/mpeg"/>
    </item>
    <item>
      <title>Two</title>
      <link>https://www.example.com/2</link>
      <guid isPermaLink="false">g2</guid>
      <pubDate>Thu, 10 Dec 2026 09:00:00 -0000</pubDate>
      <enclosure url="https://example.com/2.mp3" length="10" type="audio/mpeg"/>
    </item>
  </channel>
</rss>`
	f, err := Parse(strings.NewReader(feed))
	if err != nil {
		t.Fatal(err)
	}
	if f.Title != "Show" || f.Image != "https://example.com/cover.jpg" || len(f.Episodes) != 2 {
		t.Fatalf("%+v", f)
	}
	if n := f.Newest(1); len(n) != 1 || n[0].GUID != "g1" {
		t.Fatalf("%+v", n)
	}
}
