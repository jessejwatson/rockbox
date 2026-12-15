// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

// B1-T47: the feed parser against the feeds real hosts publish, and the
// shapes that made it lose episodes without a word (B1-T45's <link>, stray
// HTML end tags). The fixtures in testdata/feeds are written after each
// host's format; none was fetched.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

type wantEp struct{ title, date, guid, url string } // date: "2006-01-02 15:04:05 -0700", "" for none

type wantFeed struct {
	file                                string
	title, author, image, link, newFeed string
	eps                                 []wantEp
	warn                                string // a warning the parse must give, "" for none
}

var hostFeeds = []wantFeed{
	{file: "acast.xml", title: "History Hour", author: "Example Network", image: "https://assets.pippa.io/shows/6380f3e2d1c0b0a099887766/show-cover.jpg", link: "https://shows.acast.com/history-hour", newFeed: "https://feeds.acast.com/public/shows/history-hour", eps: []wantEp{
		{"The Fall of Constantinople", "2026-12-14 00:00:00 +0000", "6575a0b1c2d3e4f5a6b7c8d9", "https://sphinx.acast.com/p/open/s/6380f3e2d1c0b0a099887766/e/6575a0b1c2d3e4f5a6b7c8d9/media.mp3"},
		{"Bonus: Listener Questions", "2026-12-10 00:00:00 +0000", "6575a0b1c2d3e4f5a6b7c8d8", "https://sphinx.acast.com/p/open/s/6380f3e2d1c0b0a099887766/e/6575a0b1c2d3e4f5a6b7c8d8/media.mp3"},
	}},
	{file: "anchor.xml", title: "Two Friends Talk Films", author: "Sam and Alex", image: "https://d3t3ozftmdmh3i.cloudfront.net/staging/podcast_uploaded_nologo/123/123-1700000000000-abc.jpg", link: "https://podcasters.spotify.com/pod/show/twofriends", newFeed: "", eps: []wantEp{
		{"Ep 48: The Long Goodbye", "2026-12-12 15:30:00 +0000", "9f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4048", "https://anchor.fm/s/1a2b3c4d/podcast/play/98765432/https%3A%2F%2Fd3ctxlq1ktw2nl.cloudfront.net%2Fstaging%2F2026-11-12%2F3f2e1d0c.m4a"},
		{"Ep 47: Heat", "2026-12-05 15:30:00 +0000", "9f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4047", "https://anchor.fm/s/1a2b3c4d/podcast/play/98765431/https%3A%2F%2Fd3ctxlq1ktw2nl.cloudfront.net%2Fstaging%2F2026-11-5%2Fa1b2c3d4.mp3"},
	}},
	{file: "art19.xml", title: "Deep Dive Science", author: "Example Media", image: "https://content.production.cdn.art19.com/images/aa/bb/cc/dd/aabbccdd/cover.jpeg", link: "https://www.deepdive.example", newFeed: "https://rss.art19.com/deep-dive-science", eps: []wantEp{
		{"Black Holes Are Weird", "2026-12-10 08:00:00 +0000", "gid://art19-episode-locator/V0/AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abc", "https://rss.art19.com/episodes/0f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4a5b.mp3?rss_browser=BAhJIglnbyEGOgZFVA%3D%3D--6c4e1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f"},
		{"Why the Sky Is Blue", "2026-12-03 08:00:00 +0000", "gid://art19-episode-locator/V0/ZyXwVuTsRqPoNmLkJiHgFeDcBa9876543210-_zyx", "https://rss.art19.com/episodes/9a8b7c6d-5e4f-3a2b-1c0d-e9f8a7b6c5d4.mp3?rss_browser=BAhJIglnbyEGOgZFVA%3D%3D--1a2b"},
	}},
	{file: "atom.xml", title: "Atom Radio", author: "Ada Atom", image: "https://atom.example/logo.png", link: "https://atom.example/", newFeed: "", eps: []wantEp{
		{"Episode 2 <Live>", "2026-12-14 10:00:00 +1100", "tag:atom.example,2026:2", "https://atom.example/media/2.mp3"},
		{"Episode 1", "2026-12-07 10:00:00 +0000", "tag:atom.example,2026:1", "https://atom.example/media/1.m4a"},
	}},
	{file: "buzzsprout.xml", title: "Small Business Hour", author: "Robin Small", image: "https://storage.buzzsprout.com/variants/abc/3000x3000.jpg", link: "https://smallbiz.example", newFeed: "", eps: []wantEp{
		{"12. Pricing Without Fear", "2026-12-10 06:00:00 -0500", "Buzzsprout-16000012", "https://www.buzzsprout.com/1234567/episodes/16000012-12-pricing-without-fear.mp3"},
		{"11. Your First Hire", "2026-12-03 06:00:00 -0500", "Buzzsprout-16000011", "https://www.buzzsprout.com/1234567/episodes/16000011-11-your-first-hire.mp3"},
	}},
	{file: "enclosures.xml", title: "Mixed Media", author: "", image: "", link: "https://www.mixed.example/show/", newFeed: "", eps: []wantEp{
		{"Root-relative", "2026-12-14 10:00:00 +0000", "e1", "https://feeds.mixed.example/audio/e1.mp3"},
		{"Protocol-less", "2026-12-13 10:00:00 +0000", "e2", "https://cdn.mixed.example/e2.mp3"},
		{"Relative", "2026-12-12 10:00:00 +0000", "e3", "https://feeds.mixed.example/podcast/media/e3.m4a"},
		{"Video first, then audio", "2026-12-11 10:00:00 +0000", "e4", "https://cdn.mixed.example/e4.mp3"},
		{"Audio, then video", "2026-12-10 10:00:00 +0000", "e5", "https://cdn.mixed.example/e5.m4a"},
		{"Video only", "2026-12-09 10:00:00 +0000", "e6", "https://cdn.mixed.example/e6.m4v"},
		{"Two audio files", "2026-12-08 10:00:00 +0000", "e7", "https://cdn.mixed.example/e7-part1.mp3"},
		{"Cover art first", "2026-12-07 10:00:00 +0000", "e8", "https://cdn.mixed.example/e8.mp3"},
		{"No type", "2026-12-06 10:00:00 +0000", "e9", "https://cdn.mixed.example/e9.ogg"},
		{"media:content only", "2026-12-05 10:00:00 +0000", "e10", "https://cdn.mixed.example/e10.mp3"},
		{"Unclosed enclosure", "2026-12-01 10:00:00 +0000", "e14", "https://cdn.mixed.example/e14.mp3"},
	}},
	{file: "fireside.xml", title: "Linux After Dark", author: "Linux After Dark", image: "https://media24.fireside.fm/file/fireside-images-2024/podcasts/images/a/abcd1234/cover.jpg?v=3", link: "https://linuxafterdark.example", newFeed: "", eps: []wantEp{
		{"Episode 99: Kernel Panic at the Disco", "2026-12-15 03:00:00 -0600", "a9b8c7d6-e5f4-4321-9abc-def012345678", "https://aphid.fireside.fm/d/1437767933/abcd1234-0000-4000-8000-000000000000/a9b8c7d6-e5f4-4321-9abc-def012345678.mp3"},
		{"Episode 98: Tiling", "2026-12-08 03:00:00 -0600", "a9b8c7d6-e5f4-4321-9abc-def012345677", "https://aphid.fireside.fm/d/1437767933/abcd1234-0000-4000-8000-000000000000/a9b8c7d6-e5f4-4321-9abc-def012345677.mp3"},
	}},
	{file: "guids.xml", title: "Odd Dates", author: "", image: "", link: "", newFeed: "", eps: []wantEp{
		{"Numeric zone, one-digit hour", "2026-12-07 09:05:00 +1100", "d1", "https://d.example/1.mp3"},
		{"Two-digit year", "2026-12-08 10:00:00 +0000", "d2", "https://d.example/2.mp3"},
		{"No weekday, no seconds, EST", "2026-12-08 10:00:00 -0500", "d3", "https://d.example/3.mp3"},
		{"Long names, PST", "2026-12-09 10:00:00 -0800", "d4", "https://d.example/4.mp3"},
		{"Zone with a colon", "2026-12-10 10:00:00 +1000", "d5", "https://d.example/5.mp3"},
		{"ISO 8601", "2026-12-11 10:00:00 +0200", "d6", "https://d.example/6.mp3"},
		{"No zone", "2026-12-12 10:00:00 +0000", "d7", "https://d.example/7.mp3"},
		{"Wrong weekday", "2026-12-15 10:00:00 +0000", "d8", "https://d.example/8.mp3"},
		{"Lower case, extra spaces", "2026-12-16 10:00:00 -0500", "d9", "https://d.example/9.mp3"},
		{"dc:date only", "2026-12-17 10:00:00 +0000", "d10", "https://d.example/10.mp3"},
		{"Nonsense date", "", "d11", "https://d.example/11.mp3"},
		{"No date, no guid", "", "https://d.example/12.mp3", "https://d.example/12.mp3"},
		{"Empty guid", "2026-12-18 10:00:00 +0000", "https://d.example/13.mp3", "https://d.example/13.mp3"},
	}},
	{file: "libsyn.xml", title: "Garden Hour", author: "Pat Green", image: "https://ssl-static.libsyn.com/p/assets/a/b/c/d/abcd/GH_cover.jpg", link: "https://gardenhour.libsyn.com", newFeed: "", eps: []wantEp{
		{"Ep. 212 - Winter Pruning", "2026-12-13 20:00:00 +0000", "7c1d2e3f-aaaa-4bbb-8ccc-000000000212", "https://traffic.libsyn.com/secure/gardenhour/GH_212.mp3?dest-id=123456"},
		{"Ep. 211 - Bulbs & Beds", "2026-12-06 20:00:00 +0000", "7c1d2e3f-aaaa-4bbb-8ccc-000000000211", "https://traffic.libsyn.com/secure/gardenhour/GH_211.mp3?dest-id=123456"},
		{"Ep. 210 - Compost", "2026-11-29 20:00:00 +0000", "7c1d2e3f-aaaa-4bbb-8ccc-000000000210", "https://traffic.libsyn.com/secure/gardenhour/GH_210.m4a?dest-id=123456"},
	}},
	{file: "links.xml", title: "Moved Show", author: "", image: "https://new-host.example/cover.png", link: "https://www.moved.example", newFeed: "https://new-host.example/feed.rss", eps: []wantEp{
		{"Three", "2026-12-14 09:00:00 +0000", "moved-3", "https://new-host.example/3.mp3"},
		{"Two", "2026-12-07 09:00:00 +0000", "moved-2", "https://new-host.example/2.mp3"},
		{"One", "2026-11-30 09:00:00 +0000", "moved-1", "https://new-host.example/1.mp3"},
	}},
	{file: "megaphone.xml", title: "The Daily Signal", author: "Example Network", image: "https://megaphone.imgix.net/podcasts/abc/image/cover.jpg?ixlib=rails-4.3.1&max-w=3000", link: "https://www.example-network.com/daily-signal", newFeed: "", eps: []wantEp{
		{"Tuesday, Dec. 15: The Vote", "2026-12-15 10:00:00 +0000", "1a2b3c4d-0000-11ee-8000-000000000003", "https://www.podtrac.com/pts/redirect.mp3/pdst.fm/e/chrt.fm/track/ABC/traffic.megaphone.fm/QUAV1234567893.mp3?updated=1765792800"},
		{"Monday, Dec. 14: The Deal", "2026-12-14 10:00:00 +0000", "1a2b3c4d-0000-11ee-8000-000000000002", "https://www.podtrac.com/pts/redirect.mp3/traffic.megaphone.fm/QUAV1234567892.mp3?updated=1765706400"},
		{"Trailer: Welcome", "2026-12-11 09:00:00 +0000", "1a2b3c4d-0000-11ee-8000-000000000001", "https://traffic.megaphone.fm/QUAV1234567891.mp3?updated=1765443600"},
	}},
	{file: "oddns.xml", title: "Smart Quotes", author: "The Café Crew", image: "https://quotes.example/cover.jpg", link: "", newFeed: "", eps: []wantEp{
		{"“Quoted” title", "2026-12-14 10:00:00 +0000", "q1", "https://quotes.example/q1.mp3"},
	}},
	{file: "omny.xml", title: "Morning Radio Best Of", author: "Example Radio", image: "https://www.omnycontent.com/d/playlist/aaaa-bbbb/cccc-dddd/eeee-ffff/image.jpg?t=1700000000&size=Large", link: "https://omny.fm/shows/morning-radio-best-of", newFeed: "", eps: []wantEp{
		{"Wednesday Best Bits", "2026-12-09 23:00:00 +0000", "11112222-3333-4444-5555-666677778888", "https://traffic.omny.fm/d/clips/aaaa-bbbb/cccc-dddd/11112222-3333-4444-5555-666677778888/audio.mp3?utm_source=Podcast&in_playlist=eeee-ffff"},
		{"Tuesday Best Bits", "2026-12-08 23:00:00 +0000", "99990000-3333-4444-5555-666677778888", "https://traffic.omny.fm/d/clips/aaaa-bbbb/cccc-dddd/99990000-3333-4444-5555-666677778888/audio.mp3?utm_source=Podcast&in_playlist=eeee-ffff"},
	}},
	{file: "podbean.xml", title: "Faith and Field", author: "Faith and Field", image: "https://pbcdn1.podbean.com/imglogo/image-logo/1234567/cover.jpg", link: "https://faithandfield.podbean.com", newFeed: "", eps: []wantEp{
		{"Harvest Thanks", "2026-12-13 12:00:00 -0800", "faithandfield.podbean.com/harvest-thanks-1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d", "https://mcdn.podbean.com/mf/web/abc123/Harvest_Thanks6xyz.mp3"},
		{"Winter Feed", "2026-12-06 12:00:00 -0800", "faithandfield.podbean.com/winter-feed-0f9e8d7c6b5a49382716051f2e3d4c5b", "https://mcdn.podbean.com/mf/web/def456/Winter_Feed7abc.m4a"},
	}},
	{file: "podcastns.xml", title: "Value for Value", author: "", image: "", link: "https://v4v.example", newFeed: "", eps: []wantEp{
		{"Episode 2: Boosts", "2026-12-11 12:00:00 +0000", "v4v-2", "https://v4v.example/2.mp3"},
		{"Episode 1: Hello", "2026-12-04 12:00:00 +0000", "v4v-1", "https://v4v.example/1.mp3"},
	}},
	{file: "rawhtml.xml", title: "Hand Made Radio", author: "Hand Made", image: "", link: "https://handmade.example", newFeed: "", eps: []wantEp{
		{"Episode 3 – Rain & Wind", "2026-12-12 18:00:00 +0100", "hm-3", "https://handmade.example/audio/3.mp3"},
		{"Episode 2", "2026-12-05 18:00:00 +0100", "hm-2", "https://handmade.example/audio/2.mp3"},
		{"Episode 1", "2026-11-28 18:00:00 +0100", "hm-1", "https://handmade.example/audio/1.mp3"},
	}},
	{file: "rss1.xml", title: "RDF Hour", author: "", image: "", link: "https://rdf.example/", newFeed: "", eps: []wantEp{
		{"Second", "2026-12-08 10:00:00 +0000", "https://rdf.example/2.mp3", "https://rdf.example/2.mp3"},
		{"First", "2026-12-01 10:00:00 +0000", "https://rdf.example/1.mp3", "https://rdf.example/1.mp3"},
	}},
	{file: "sameguid.xml", title: "One Guid", author: "", image: "", link: "", newFeed: "", eps: []wantEp{
		{"C", "2026-12-09 10:00:00 +0000", "https://oneguid.example/c.mp3", "https://oneguid.example/c.mp3"},
		{"B", "2026-12-02 10:00:00 +0000", "https://oneguid.example/b.mp3", "https://oneguid.example/b.mp3"},
		{"A", "2026-11-25 10:00:00 +0000", "https://oneguid.example/a.mp3", "https://oneguid.example/a.mp3"},
	}, warn: "the feed's 3 episodes have only 1 different guids"},
	{file: "simplecast.xml", title: "Code & Coffee", author: "Code & Coffee", image: "https://image.simplecastcdn.com/images/aa/bb/cover_3000x3000.jpg", link: "https://code-and-coffee.simplecast.com", newFeed: "https://feeds.simplecast.com/AbCdEfGh", eps: []wantEp{
		{"Rust in Production, with Dana", "2026-12-11 08:00:00 +0000", "4f3e2d1c-0b0a-4999-8888-777766665555", "https://injector.simplecastaudio.com/11111111-2222-3333-4444-555555555555/episodes/4f3e2d1c-0b0a-4999-8888-777766665555/audio/128/default.mp3?aid=rss_feed&awCollectionId=11111111-2222-3333-4444-555555555555&awEpisodeId=4f3e2d1c-0b0a-4999-8888-777766665555&feed=AbCdEfGh"},
		{"Tests That Help", "2026-12-04 08:00:00 +0000", "4f3e2d1c-0b0a-4999-8888-777766665554", "https://injector.simplecastaudio.com/11111111-2222-3333-4444-555555555555/episodes/4f3e2d1c-0b0a-4999-8888-777766665554/audio/128/default.mp3?aid=rss_feed&feed=AbCdEfGh"},
	}},
	{file: "transistor.xml", title: "The Indie Founder", author: "Jordan Lee", image: "https://img.transistor.fm/abc123.jpg", link: "", newFeed: "https://feeds.transistor.fm/the-indie-founder", eps: []wantEp{
		{"Ep 30: Pricing Pages", "2026-12-14 05:00:00 -0500", "c0ffee00-1111-4222-8333-444455556666", "https://media.transistor.fm/ab12cd34/ef56gh78.mp3"},
		{"Ep 29: Saying No", "2026-12-07 05:00:00 -0500", "c0ffee00-1111-4222-8333-444455556665", "https://media.transistor.fm/ff99ee88/aa11bb22.mp3"},
	}},
}

func parseFile(t testing.TB, name string) (*Feed, error) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "feeds", name))
	if err != nil {
		t.Fatal(err)
	}
	return Parse(bytes.NewReader(b))
}

func TestParseHostFeeds(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "feeds", "*.xml"))
	covered := map[string]bool{"noaudio.xml": true} // TestParseNoAudioIsAnError
	for _, w := range hostFeeds {
		covered[w.file] = true
		t.Run(strings.TrimSuffix(w.file, ".xml"), func(t *testing.T) {
			f, err := parseFile(t, w.file)
			if err != nil {
				t.Fatal(err)
			}
			if f.Title != w.title || f.Author != w.author || f.Image != w.image || f.Link != w.link || f.NewFeedURL != w.newFeed {
				t.Errorf("show: %q %q %q %q %q", f.Title, f.Author, f.Image, f.Link, f.NewFeedURL)
			}
			if len(f.Episodes) != len(w.eps) {
				t.Fatalf("%d episodes, want %d: %+v", len(f.Episodes), len(w.eps), f.Episodes)
			}
			for i, e := range f.Episodes {
				d := ""
				if !e.Published.IsZero() {
					d = e.Published.Format("2006-01-02 15:04:05 -0700")
				}
				if got := (wantEp{e.Title, d, e.GUID, e.URL}); got != w.eps[i] {
					t.Errorf("episode %d:\n got %q\nwant %q", i, got, w.eps[i])
				}
			}
			switch {
			case w.warn == "" && len(f.Warnings) > 0:
				t.Errorf("warnings %q", f.Warnings)
			case w.warn != "" && !strings.Contains(strings.Join(f.Warnings, "\n"), w.warn):
				t.Errorf("warnings %q, want %q", f.Warnings, w.warn)
			}
		})
	}
	for _, p := range files {
		if !covered[filepath.Base(p)] {
			t.Errorf("%s has no expectations", p)
		}
	}
}

// The details the table doesn't hold, from a few of the hosts.
func TestParseHostDetails(t *testing.T) {
	f, _ := parseFile(t, "libsyn.xml")
	if e := f.Episodes[0]; e.Length != 52345678 || e.Duration != time.Hour+2*time.Minute+13*time.Second || e.Ext() != "mp3" {
		t.Errorf("libsyn %+v", e)
	}
	if e := f.Episodes[2]; e.Ext() != "m4a" || e.Duration != 49*time.Minute+59*time.Second {
		t.Errorf("libsyn m4a %+v", e)
	}
	f, _ = parseFile(t, "anchor.xml")
	if e := f.Episodes[0]; e.Ext() != "m4a" || e.Type != "audio/x-m4a" || e.Duration != time.Hour+3*time.Minute+44*time.Second {
		t.Errorf("anchor %+v", e)
	}
	f, _ = parseFile(t, "fireside.xml") // a one-digit hour
	if e := f.Episodes[0]; e.Duration != time.Hour+2*time.Minute+3*time.Second {
		t.Errorf("fireside %+v", e)
	}
	f, _ = parseFile(t, "megaphone.xml") // length 0: sized by duration
	if e := f.Episodes[0]; e.Length != 0 || e.EstSize() != 1625*16000 {
		t.Errorf("megaphone %+v", e)
	}
	f, _ = parseFile(t, "enclosures.xml")
	ext := map[string]string{}
	for _, e := range f.Episodes {
		ext[e.GUID] = e.Ext()
	}
	if ext["e6"] != "m4a" || ext["e9"] != "ogg" || ext["e5"] != "m4a" {
		t.Errorf("exts %v", ext)
	}
	f, _ = parseFile(t, "oddns.xml")
	if e := f.Episodes[0]; e.Duration != 10*time.Minute || e.Length != 1000 {
		t.Errorf("oddns %+v", e)
	}
}

// The invariant: a feed with items, of which Parse kept none, is an error
// that says why; never an empty feed.
func TestParseNoAudioIsAnError(t *testing.T) {
	_, err := parseFile(t, "noaudio.xml")
	var ne *NoEpisodesError
	if !errors.As(err, &ne) || !errors.Is(err, ErrNotFeed) || ne.Items != 3 || ne.NoMedia != 2 || ne.NotAudio != 1 {
		t.Fatalf("%#v", err)
	}
	if want := "none of the feed's 3 items has audio: 2 have no enclosure, 1 has only enclosures that aren't audio (image/jpeg)"; err.Error() != want {
		t.Fatalf("%q", err)
	}

	for name, tc := range map[string]struct{ feed, want string }{
		"unusable addresses": {`<rss><channel><title>T</title>
			<item><enclosure url="ftp://x.example/1.mp3" type="audio/mpeg"/></item>
			<item><enclosure url="relative/2.mp3" type="audio/mpeg"/></item></channel></rss>`,
			`none of the feed's 2 items has audio: 2 have an enclosure address that can't be used ("ftp://x.example/1.mp3")`},
		"broken before its items": {`<rss><channel><title>T</title><< oops
			<item><enclosure url="https://x.example/1.mp3" type="audio/mpeg"/></item></channel></rss>`,
			"the feed has 1 item but none could be read: XML syntax error"},
		"cut off in the first item": {`<rss><channel><title>T</title><item><title>One</title><enclos`,
			"none of the feed's 1 item has audio: 1 has no enclosure; and the feed breaks off: XML syntax error"},
	} {
		f, err := Parse(strings.NewReader(tc.feed))
		if !errors.As(err, &ne) || !errors.Is(err, ErrNotFeed) || !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("%s: %v %v", name, f, err)
		}
	}

	// a show with no episodes yet is a feed, not an error
	if f, err := Parse(strings.NewReader(`<rss><channel><title>Coming soon</title></channel></rss>`)); err != nil || len(f.Episodes) != 0 {
		t.Fatal(f, err)
	}
	// and Fetch's error says the host didn't send a podcast (sync's wording)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := os.ReadFile(filepath.Join("testdata", "feeds", "noaudio.xml"))
		w.Write(b)
	}))
	defer srv.Close()
	_, err = Fetch(t.Context(), srv.Client(), srv.URL+"/feed")
	var he *HostError
	if !errors.As(err, &he) || !errors.Is(he.Err, ErrNotFeed) || !strings.Contains(err.Error(), "none of the feed's 3 items has audio") {
		t.Fatalf("%v", err)
	}
}

// What made the parser lose every episode: an end tag the HTML in a
// description leaves over closed, in encoding/xml's matching, the item,
// the channel and the feed (B1-T45's </link> was one). Each mutation puts
// stray HTML between two tags of every fixture; the episodes must all
// still be there, or (if it breaks the document) the parse must say so.
func TestParseSurvivesStrayHTML(t *testing.T) {
	junk := []string{"</p>", "</div></span>", "<link>", "</link>", "<br>", "<img src=x>", "<p>", "</a></a>",
		"<link rel=\"stylesheet\" href=\"x.css\">", "</channel>", "</rss>", "<itunes:image href=\"x\">", "<div><p>unclosed"}
	files, _ := filepath.Glob(filepath.Join("testdata", "feeds", "*.xml"))
	rng := rand.New(rand.NewSource(47))
	tries := 0
	for _, p := range files {
		orig, _ := os.ReadFile(p)
		base, err := Parse(bytes.NewReader(orig))
		if err != nil {
			continue
		}
		// the places inside a description or content:encoded, where HTML goes
		var spots []int
		for _, tag := range []string{"<description>", "<content:encoded>", "<description><![CDATA["} {
			for i := 0; ; {
				j := bytes.Index(orig[i:], []byte(tag))
				if j < 0 {
					break
				}
				spots = append(spots, i+j+len(tag))
				i += j + 1
			}
		}
		for range 40 {
			if len(spots) == 0 {
				break
			}
			at := spots[rng.Intn(len(spots))]
			j := junk[rng.Intn(len(junk))]
			b := append(append(append([]byte{}, orig[:at]...), j...), orig[at:]...)
			tries++
			f, err := Parse(bytes.NewReader(b))
			if err != nil {
				t.Errorf("%s with %q at %d: %v", filepath.Base(p), j, at, err)
				continue
			}
			if len(f.Episodes) != len(base.Episodes) {
				t.Errorf("%s with %q at %d: %d episodes, want %d", filepath.Base(p), j, at, len(f.Episodes), len(base.Episodes))
			}
		}
	}
	if tries < 200 {
		t.Fatalf("only %d tries", tries)
	}
}

// FuzzParse: whatever the document, Parse never answers a feed with items
// with no episodes and no error.
func FuzzParse(f *testing.F) {
	files, _ := filepath.Glob(filepath.Join("testdata", "feeds", "*.xml"))
	for _, p := range files {
		b, _ := os.ReadFile(p)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		feed, err := Parse(bytes.NewReader(b))
		if err == nil && len(feed.Episodes) == 0 && (bytes.Contains(b, []byte("<item>")) || bytes.Contains(b, []byte("<item "))) {
			t.Fatalf("items, but no episodes and no error")
		}
	})
}

func hugeFeed(n int) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:atom="http://www.w3.org/2005/Atom">
<channel><atom:link href="https://huge.example/feed" rel="self"/><title>Every Day Since 2010</title><link>https://huge.example</link>
`)
	start := time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC)
	for i := range n {
		num := n - i
		fmt.Fprintf(&b, `<item><title>Day %d</title><link>https://huge.example/%d</link>
<description><p>Notes for day %d.<br>With <a href="https://huge.example/%d?a=1&b=2">links</a></p></div></description>
<content:encoded><![CDATA[<p>Day %d</p>]]></content:encoded>
<guid isPermaLink="false">day-%d</guid><pubDate>%s</pubDate>
<enclosure url="https://cdn.huge.example/%d.mp3" length="%d" type="audio/mpeg"/><itunes:duration>%d</itunes:duration></item>
`, num, num, num, num, num, num, start.AddDate(0, 0, -i).Format(time.RFC1123Z), num, 1_000_000+num, 600+num)
	}
	b.WriteString("</channel></rss>\n")
	return b.Bytes()
}

// Some shows publish their whole back catalogue in one document.
func TestParseHugeFeed(t *testing.T) {
	const n = 5000
	b := hugeFeed(n)
	t0 := time.Now()
	f, err := Parse(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d items, %d KB, in %v", n, len(b)>>10, time.Since(t0))
	if len(f.Episodes) != n || len(f.Warnings) != 0 {
		t.Fatalf("%d episodes, warnings %q", len(f.Episodes), f.Warnings)
	}
	first, last := f.Episodes[0], f.Episodes[n-1]
	if first.Title != "Day 5000" || first.URL != "https://cdn.huge.example/5000.mp3" || !first.Published.Equal(time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC)) ||
		last.Title != "Day 1" || last.GUID != "day-1" || !last.Published.Equal(time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC).AddDate(0, 0, -(n-1))) {
		t.Fatalf("%+v %+v", first, last)
	}
	if nw := f.Newest(3); nw[0].Title != "Day 5000" || nw[2].Title != "Day 4998" {
		t.Fatalf("%+v", nw)
	}
}

// A feed cut short (a dropped connection, or past MaxFeed) keeps the
// episodes before the cut, and says it lost the rest.
func TestParseTruncatedFeed(t *testing.T) {
	b := hugeFeed(300)
	cut := bytes.Index(b, []byte("<title>Day 100</title>")) + 10
	f, err := Parse(bytes.NewReader(b[:cut]))
	if err != nil {
		t.Fatal(err)
	}
	// Day 300 down to Day 101 whole; Day 100 has no enclosure yet
	if len(f.Episodes) != 200 || f.Episodes[199].Title != "Day 101" || len(f.Warnings) != 1 ||
		!strings.Contains(f.Warnings[0], "the feed breaks off") || !strings.Contains(f.Warnings[0], "kept the 200 episodes") {
		t.Fatalf("%d episodes, warnings %q", len(f.Episodes), f.Warnings)
	}
}

// The count of <item>s in the text is right however the text arrives.
func TestTagCounterAcrossReads(t *testing.T) {
	b := hugeFeed(50)
	for name, r := range map[string]io.Reader{
		"whole":       bytes.NewReader(b),
		"byte a time": iotest.OneByteReader(bytes.NewReader(b)),
		"half":        iotest.HalfReader(bytes.NewReader(b)),
	} {
		tc := &tagCounter{r: r}
		if _, err := io.Copy(io.Discard, tc); err != nil || tc.items != 50 || tc.entries != 0 {
			t.Errorf("%s: %d items, %v", name, tc.items, err)
		}
	}
	tc := &tagCounter{r: strings.NewReader("<items> <item/> <itemx> <item\n> <entry> <entry id=1> <entryx>")}
	io.Copy(io.Discard, tc)
	if tc.items != 2 || tc.entries != 2 {
		t.Fatalf("%d %d", tc.items, tc.entries)
	}
}

// Show notes that quote "<item>" in CDATA or a comment aren't items the
// walk missed (Jim's review of #94).
func TestTagCounterSkipsCDATAAndComments(t *testing.T) {
	const feed = `<rss><channel><title>T</title>
<!-- old: <item><title>gone</title></item> -->
<item><title>One</title><guid>1</guid><enclosure url="https://x.example/1.mp3" type="audio/mpeg"/>
<description><![CDATA[In RSS each episode is an <item> or <item id="x">, and ]] isn't the end; <!-- this neither]]></description>
<content:encoded><![CDATA[<entry> too]]></content:encoded></item>
<!----><![CDATA[]]><item><title>Two</title><guid>2</guid><enclosure url="https://x.example/2.mp3" type="audio/mpeg"/></item>
</channel></rss>`
	for name, r := range map[string]io.Reader{"whole": strings.NewReader(feed), "byte a time": iotest.OneByteReader(strings.NewReader(feed))} {
		f, err := Parse(r)
		if err != nil || len(f.Episodes) != 2 || len(f.Warnings) != 0 {
			t.Errorf("%s: %+v %v", name, f, err)
		}
		tc := &tagCounter{r: strings.NewReader(feed)}
		io.Copy(io.Discard, tc)
		if tc.items != 2 || tc.entries != 0 {
			t.Errorf("%s: %d items, %d entries", name, tc.items, tc.entries)
		}
	}
}

// An item's own fields win over ones nested in its other elements,
// whatever the order; nested ones fill only what the item lacks (Jim's
// review of #94).
func TestParseItemFieldsNesting(t *testing.T) {
	f, err := Parse(strings.NewReader(`<rss xmlns:media="http://search.yahoo.com/mrss/"><channel><title>T</title>
<item>
  <image><title>Cover art</title><url>https://x.example/a.jpg</url></image>
  <source url="https://x.example/other.rss"><guid>not-this</guid></source>
  <x:chapters xmlns:x="urn:x"><x:chapter><pubDate>Mon, 01 Jan 2001 00:00:00 GMT</pubDate><enclosure url="https://x.example/ch.mp3" type="audio/mpeg"/></x:chapter></x:chapters>
  <title>The episode</title><guid>own</guid><pubDate>Mon, 14 Dec 2026 10:00:00 GMT</pubDate>
  <enclosure url="https://x.example/own.mp3" type="audio/mpeg"/>
</item>
<item>
  <podcast:transcript url="https://x.example/2.vtt" type="text/vtt">
  <title>Unclosed before me</title><guid>two</guid><enclosure url="https://x.example/2.mp3" type="audio/mpeg"/>
</item>
<item><title>Media group</title><guid>three</guid>
  <media:group><media:content url="https://x.example/3.mp3" type="audio/mpeg"/></media:group></item>
</channel></rss>`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range f.Episodes {
		got = append(got, e.Title+"|"+e.GUID+"|"+e.Published.Format("2006-01-02")+"|"+e.URL)
	}
	want := []string{
		"The episode|own|2026-12-14|https://x.example/own.mp3",
		"Unclosed before me|two|0001-01-01|https://x.example/2.mp3", // taken from inside the unclosed element
		"Media group|three|0001-01-01|https://x.example/3.mp3",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%q", got)
	}
}

func TestParseDates(t *testing.T) {
	for in, want := range map[string]string{
		"Mon, 14 Dec 2026 10:00:00 +0000":         "2026-12-14 10:00:00 +0000",
		"Mon, 14 Dec 2026 10:00:00 -0000":         "2026-12-14 10:00:00 +0000",
		"Mon, 14 Dec 2026 10:00:00 GMT":           "2026-12-14 10:00:00 +0000",
		"Mon, 14 Dec 2026 10:00:00 UT":            "2026-12-14 10:00:00 +0000",
		"Mon, 14 Dec 2026 10:00:00 Z":             "2026-12-14 10:00:00 +0000",
		"Mon, 14 Dec 2026 10:00:00 EDT":           "2026-12-14 10:00:00 -0400",
		"Mon, 14 Dec 2026 10:00:00 AEDT":          "2026-12-14 10:00:00 +1100",
		"Mon, 14 Dec 2026 10:00:00 GMT+10":        "2026-12-14 10:00:00 +1000",
		"Mon, 14 Dec 2026 10:00:00 +0530":         "2026-12-14 10:00:00 +0530",
		"Mon, 14 Dec 2026 10:00:00 -05":           "2026-12-14 10:00:00 -0500",
		"Mon, 14 Dec 2026 10:00:00 +0000 (UTC)":   "2026-12-14 10:00:00 +0000",
		"Mon, 14 Dec 2026 10:00:00 XYZ":           "2026-12-14 10:00:00 +0000",
		"Mon, 14 Dec 2026 10:00 +0000":            "2026-12-14 10:00:00 +0000",
		"Mon, 14 Dec 2026":                        "2026-12-14 00:00:00 +0000",
		"14 Dec 2026 10:00:00 +0000":              "2026-12-14 10:00:00 +0000",
		"Mon 14 Dec 2026 10:00:00 +0000":          "2026-12-14 10:00:00 +0000",
		"Monday, 14 December 2026 10:00:00 +0000": "2026-12-14 10:00:00 +0000",
		"Mon, 14 Sept 2026 10:00:00 +0000":        "2026-09-14 10:00:00 +0000",
		"Mon, 4 Dec 26 10:00:00 +0000":            "2026-12-04 10:00:00 +0000",
		"Mon, 4 Dec 99 10:00:00 +0000":            "1999-12-04 10:00:00 +0000",
		"Dec 14, 2026 10:00:00 +0000":             "2026-12-14 10:00:00 +0000",
		"Mon, 14 Dec 2026 9:05:07 pm +0000":       "2026-12-14 21:05:07 +0000",
		"Mon, 14 Dec 2026 12:30:00 AM +0000":      "2026-12-14 00:30:00 +0000",
		"Mon, 14 Dec 2026 10:00:00.123 +0000":     "2026-12-14 10:00:00 +0000",
		"MON, 14 DEC 2026 10:00:00 +0000":         "2026-12-14 10:00:00 +0000",
		"2026-12-14T10:00:00Z":                    "2026-12-14 10:00:00 +0000",
		"2026-12-14T10:00:00+1100":                "2026-12-14 10:00:00 +1100",
		"2026-12-14T10:00:00":                     "2026-12-14 10:00:00 +0000",
		"2026-12-14 10:00:00":                     "2026-12-14 10:00:00 +0000",
		"2026-12-14":                              "2026-12-14 00:00:00 +0000",
		"":                                        "",
		"soon":                                    "",
		"Mon, 31 Nov 2026 10:00:00 +0000":         "",
		"Mon, 14 Foo 2026 10:00:00 +0000":         "",
		"Mon, 14 Dec 2026 25:00:00 +0000":         "",
		"Mon, 14 Dec":                             "",
	} {
		got := ""
		if d := ParseDate(in); !d.IsZero() {
			got = d.Format("2006-01-02 15:04:05 -0700")
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Fetch reads relative enclosure addresses against where the feed was
// fetched from, after redirects.
func TestFetchResolvesRelativeEnclosures(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/shows/rel/feed.xml", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/shows/rel/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<rss><channel><title>Rel</title>
<item><guid>a</guid><enclosure url="media/a.mp3" type="audio/mpeg"/></item>
<item><guid>b</guid><enclosure url="/b.mp3" type="audio/mpeg"/></item>
<item><guid>c</guid><enclosure url="//cdn.example/c.mp3" type="audio/mpeg"/></item>
</channel></rss>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	f, err := Fetch(t.Context(), srv.Client(), srv.URL+"/old")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range f.Episodes {
		got = append(got, e.URL)
	}
	if want := []string{srv.URL + "/shows/rel/media/a.mp3", srv.URL + "/b.mp3", "http://cdn.example/c.mp3"}; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("%q", got)
	}
}
