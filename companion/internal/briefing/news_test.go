// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"context"
	"strings"
	"testing"
)

const rssFeed = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/">
<channel><title>Hunter News</title>
<item><title>Bridge reopens after repairs</title><link>{{URL}}/a/bridge</link>
<description><![CDATA[<p>The Stockton bridge reopened on Thursday. Traffic is expected to be heavy.</p>]]></description>
<pubDate>Thu, 17 Dec 2026 06:00:00 +1100</pubDate></item>
<item><title>Knights win the final</title><link>{{URL}}/a/knights</link><description>A sport story. Rugby league.</description></item>
<item><title>Rates held at 3.6%</title><link>{{URL}}/a/rates</link><description>The Reserve Bank held rates. Dr. Smith said so.</description></item>
<item><title>Beach &amp; harbour clean-up</title><link>{{URL}}/missing</link><description>Volunteers cleared 2 tonnes of rubbish. More next week.</description></item>
<item><title>Library hours change</title><link>{{URL}}/a/lib</link><description>Libraries open later.</description></item>
</channel></rss>`

const atomFeed = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title>Reading list</title>
<entry><title>How to sleep better</title><link rel="alternate" href="{{URL}}/a/sleep"/><summary type="html">&lt;b&gt;Sleep&lt;/b&gt; matters. A lot.</summary><updated>2026-12-16T10:00:00Z</updated></entry>
</feed>`

const article = `<html><head><script>var x = "<p>not this, it's in a script, oh no.</p>";</script><style>p{}</style></head>
<body><nav><p>Home. News. Sport. Weather and more links here.</p></nav>
<article><h1>Bridge reopens</h1><p class="byline">By Kim</p>
<figure><p>A photo caption that is long enough to count as text.</p></figure>
<p>The Stockton bridge reopened on Thursday after three months of repairs costing $12 million.</p>
<p>Council said the new deck would last fifty years, and cyclists get a wider lane.</p>
<!-- <p>A commented-out paragraph should never appear in the text.</p> -->
<p>Traffic was heavy in the morning but cleared by nine. Buses return to the route on Monday.</p>
<aside><p>Read more: other stories you might like to read today.</p></aside></article>
<footer><p>Copyright 2026 Hunter News. All rights reserved worldwide.</p></footer></body></html>`

func TestNewsModes(t *testing.T) {
	w := newWorld(t)
	w.feeds["/news.xml"] = strings.ReplaceAll(rssFeed, "{{URL}}", w.URL)
	w.pages["/a/bridge"] = article
	sc := SectionConfig{ID: "news", Kind: KindNews, URL: w.URL + "/news.xml", MaxItems: 3, Skip: []string{"Rugby League"}}

	// headlines: the sport story skipped, three items
	sec, err := News{}.Fetch(context.Background(), sc, w.env(), covers)
	if err != nil {
		t.Fatal(err)
	}
	if sec.Title != "Hunter News" || sec.Mode != ModeHeadlines || len(sec.Items) != 3 || sec.Items[0].Text != "Bridge reopens after repairs" ||
		sec.Items[1].Text != "Rates held at 3.6%" || sec.Items[2].Text != "Beach & harbour clean-up" {
		t.Fatalf("%+v", sec)
	}
	if f := sec.Items[0].Fields; f["source"] != "Hunter News" || f["published"] != "2026-12-17T06:00:00+11:00" || sec.Items[0].URL != w.URL+"/a/bridge" {
		t.Fatal(f)
	}

	// one sentence
	sc.Mode = ModeOneSentence
	sec, _ = News{}.Fetch(context.Background(), sc, w.env(), covers)
	if sec.Items[0].Text != "Bridge reopens after repairs. The Stockton bridge reopened on Thursday." ||
		sec.Items[1].Fields["sentence"] != "The Reserve Bank held rates." || sec.Items[0].Detail != "" {
		t.Fatalf("%+v", sec.Items)
	}

	// summary: the article's text; the description when the page can't be read
	sc.Mode = ModeSummary
	sec, _ = News{}.Fetch(context.Background(), sc, w.env(), covers)
	d := sec.Items[0].Detail
	if !strings.HasPrefix(d, "The Stockton bridge reopened on Thursday after three months") || !strings.Contains(d, "Buses return to the route on Monday.") ||
		strings.Contains(d, "script") || strings.Contains(d, "caption") || strings.Contains(d, "commented") || strings.Contains(d, "Read more") ||
		strings.Contains(d, "Copyright") || strings.Contains(d, "By Kim") {
		t.Fatalf("%q", d)
	}
	if sec.Items[2].Detail != "Volunteers cleared 2 tonnes of rubbish. More next week." {
		t.Fatalf("%q", sec.Items[2].Detail)
	}
}

func TestInstapaperAtom(t *testing.T) {
	w := newWorld(t)
	w.feeds["/ip.xml"] = strings.ReplaceAll(atomFeed, "{{URL}}", w.URL)
	sec, err := News{}.Fetch(context.Background(), SectionConfig{ID: "instapaper", Kind: KindInstapaper, URL: w.URL + "/ip.xml"}, w.env(), covers)
	if err != nil {
		t.Fatal(err)
	}
	// Instapaper defaults to one sentence, and keeps its own title
	if sec.Title != "From your reading list" || sec.Mode != ModeOneSentence || len(sec.Items) != 1 ||
		sec.Items[0].Text != "How to sleep better. Sleep matters." || sec.Items[0].URL != w.URL+"/a/sleep" {
		t.Fatalf("%+v", sec)
	}
	// not a feed, no URL: errors
	w.pages["/page"] = "<html><body>hi</body></html>"
	if _, err := (News{}).Fetch(context.Background(), SectionConfig{ID: "x", Kind: KindNews, URL: w.URL + "/page"}, w.env(), covers); err == nil {
		t.Fatal("no error")
	}
	if _, err := (News{}).Fetch(context.Background(), SectionConfig{ID: "x", Kind: KindNews}, w.env(), covers); err == nil {
		t.Fatal("no error")
	}
}

func TestFirstSentence(t *testing.T) {
	for in, want := range map[string]string{
		"Dr. Smith spoke. Then left.":          "Dr. Smith spoke.",
		"The U.S. economy grew. More later.":   "The U.S. economy grew.",
		"What now? Nobody knows.":              "What now?",
		"No stop at all":                       "No stop at all",
		"Rates rose 0.25 points. Banks moved.": "Rates rose 0.25 points.",
	} {
		if got := FirstSentence(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// BSA-T03: a news item's categories (RSS, Dublin Core, Atom), cleaned and
// without repeats; a news section's feed URL (not Instapaper's).
func TestFeedCategories(t *testing.T) {
	f, err := ParseFeed([]byte(`<?xml version="1.0"?><rss version="2.0" xmlns:dc="http://purl.org/dc/elements/1.1/"><channel><title>T</title>
<item><title>A</title><category>Sport</category><category domain="x"><![CDATA[<b>Rugby</b> league]]></category><category>sport</category><category> </category><dc:subject>Local</dc:subject></item>
<item><title>B</title></item></channel></rss>`))
	if err != nil || len(f.Items) != 2 || strings.Join(f.Items[0].Categories, "|") != "Sport|Rugby league|Local" || f.Items[1].Categories != nil {
		t.Fatalf("%v %+v", err, f)
	}
	f, _ = ParseFeed([]byte(`<feed xmlns="http://www.w3.org/2005/Atom"><title>T</title><entry><title>A</title><category term="tech" label="Technology"/><category label="Only a label"/></entry></feed>`))
	if strings.Join(f.Items[0].Categories, "|") != "tech|Only a label" {
		t.Fatalf("%+v", f.Items)
	}
	w := newWorld(t)
	w.feeds["/news.xml"] = strings.ReplaceAll(rssFeed, "{{URL}}", w.URL)
	w.feeds["/ip.xml"] = strings.ReplaceAll(atomFeed, "{{URL}}", w.URL)
	sec, _ := News{}.Fetch(context.Background(), SectionConfig{ID: "news", Kind: KindNews, URL: w.URL + "/news.xml"}, w.env(), covers)
	ip, _ := News{}.Fetch(context.Background(), SectionConfig{ID: "ip", Kind: KindInstapaper, URL: w.URL + "/ip.xml"}, w.env(), covers)
	if sec.Feed != w.URL+"/news.xml" || ip.Feed != "" || !HasStories(sec) || HasStories(ip) {
		t.Errorf("feeds %q %q", sec.Feed, ip.Feed)
	}
}
