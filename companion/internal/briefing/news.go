// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"sort"
	"strings"
	gosync "sync"
	"time"
	"unicode"

	"quaver/internal/briefing/learn"
)

// News is the news source, and Instapaper's (an Instapaper account's
// unread list is an RSS feed): a feed's newest items, without those about
// the Skip topics, at most MaxItems. By Mode: the headline, the headline
// and the first sentence of the feed's description, or (ModeSummary) the
// article's text, fetched and extracted, in Item.Detail for the writer to
// summarise (the description when the page can't be read).
//
// Fields: title, source (the feed's title), published (RFC 3339, "" if the
// feed doesn't say), sentence (ModeOneSentence). A news section's Feed is
// its URL, and each item's Categories its <category> values (BSA-T03).
type News struct{}

func (News) Fetch(ctx context.Context, sc SectionConfig, env *Env, covers time.Time) (Section, error) {
	sec := Section{ID: sc.ID, Kind: sc.Kind, Title: sc.TitleOr()}
	if sc.URL == "" {
		return sec, errors.New("no feed: set its URL (quaver briefing set " + sc.ID + " url URL)")
	}
	b, err := get(ctx, env, sc.URL, 8<<20)
	if err != nil {
		return sec, err
	}
	return FeedSection(ctx, sc, env, b)
}

// FeedSection is a news-like section from a fetched feed's bytes (RSS or
// Atom): sc's Mode (default headlines; one sentence for Instapaper), Skip
// and MaxItems applied, and in ModeSummary each article fetched and its
// text extracted into Detail. Other sources that read feeds use it.
func FeedSection(ctx context.Context, sc SectionConfig, env *Env, b []byte) (Section, error) {
	mode := sc.Mode
	if mode == "" {
		mode = ModeHeadlines
		if sc.Kind == KindInstapaper {
			mode = ModeOneSentence
		}
	}
	sec := Section{ID: sc.ID, Kind: sc.Kind, Title: sc.TitleOr(), Instruction: sc.Instruction, RelevantOnly: sc.RelevantOnly, Mode: mode}
	if sc.Kind == KindNews {
		sec.Feed = sc.URL
	}
	feed, err := ParseFeed(b)
	if err != nil {
		return sec, err
	}
	max := sc.MaxItems
	if max <= 0 {
		max = DefaultMaxItems
	}
	var items []FeedItem
	for _, it := range feed.Items {
		if skipped(it, sc.Skip) {
			continue
		}
		items = append(items, it)
		if len(items) == max && sc.Kind != KindNews { // news: chosen from all of them (BSA-T06)
			break
		}
	}
	sec.Items = make([]Item, len(items))
	for i, it := range items {
		f := map[string]string{"title": it.Title, "source": feed.Title}
		if !it.Published.IsZero() {
			f["published"] = it.Published.Format(time.RFC3339)
		}
		item := Item{Text: it.Title, URL: it.Link, Time: it.Published, Fields: f, Categories: it.Categories}
		switch mode {
		case ModeOneSentence:
			if s := FirstSentence(it.Description); s != "" && !strings.EqualFold(s, it.Title) {
				f["sentence"] = s
				item.Text = it.Title + ". " + s
			}
		case ModeSummary:
			item.Detail = it.Description
		}
		sec.Items[i] = item
	}
	if sc.Kind == KindNews && !env.gathering {
		// alone (not in a briefing's Gather, which chooses across feeds)
		chooseNews(env, sc, &sec, nil)
	}
	if sc.Kind != KindNews || !env.gathering {
		fetchArticles(ctx, env, &sec)
	}
	if sc.Kind != KindInstapaper && feed.Title != "" && sc.Title == "" {
		sec.Title = feed.Title
	}
	return sec, nil
}

// fetchArticles reads each item's article into its Detail, in
// ModeSummary (the feed's description stays when the page can't be read).
func fetchArticles(ctx context.Context, env *Env, sec *Section) {
	if sec.Mode != ModeSummary {
		return
	}
	var wg gosync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, it := range sec.Items {
		if it.URL == "" {
			continue
		}
		wg.Add(1)
		go func(i int, link string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			page, err := get(ctx, env, link, 4<<20)
			if err != nil {
				if env.Log != nil {
					env.Log.Info("briefing: article not read; its description is used", "url", link, "err", err)
				}
				return
			}
			if t := ExtractText(string(page)); len(t) > len(sec.Items[i].Detail) {
				sec.Items[i].Detail = t
			}
		}(i, it.URL)
	}
	wg.Wait()
}

// BSA-T06: which of a news feed's stories are told.

// chooseNews chooses a news section's stories from all its feed's
// (sec.Items, in the feed's order). Stories told in an earlier briefing
// are left out (seen_stories), and one that's the same story as one
// before it, in this feed or in taken (the stories kept from the
// briefing's earlier news sections). Then:
//   - news_all_new (env.allNew): every story new since the last briefing
//     (published since the day a story was last told, or the last day if
//     none is remembered; undated ones too), in published order, with no
//     max_items and no ranking; relevant_only is off for it;
//   - else the section's max_items, best first by the stories' learned
//     scores (learn.NewsView.Score), but about 1 in 5 of them (at least 1
//     of 4 or more) the least known of the rest, so what's told doesn't
//     narrow to what's been liked.
//
// Each story kept has its score as an interest hint for the AI writer.
// It returns the stories kept, for the next section's taken.
func chooseNews(env *Env, sc SectionConfig, sec *Section, taken []Item) []Item {
	v := env.newsView()
	now := env.newsNow()
	var cand []Item
	for _, it := range sec.Items {
		title := or(it.Fields["title"], it.Text)
		if v.Told(it.URL, title) || sameStory(title, taken) || sameStory(title, cand) {
			continue
		}
		cand = append(cand, it)
	}
	scores := make(map[*Item]float64, len(cand))
	known := make(map[*Item]int, len(cand))
	ptrs := make([]*Item, len(cand))
	for i := range cand {
		it := &cand[i]
		ptrs[i] = it
		scores[it], known[it] = v.Score(sec.Feed, it.Categories, or(it.Fields["title"], it.Text))
	}
	var kept []*Item
	if env.allNew {
		since := v.LastTold()
		if since.IsZero() {
			since = now.Add(-24 * time.Hour)
		}
		for _, it := range ptrs {
			if it.Time.IsZero() || !it.Time.Before(since) {
				kept = append(kept, it)
			}
		}
		sort.SliceStable(kept, func(i, j int) bool { // published order; undated after, as the feed has them
			a, b := kept[i].Time, kept[j].Time
			return !a.IsZero() && (b.IsZero() || a.Before(b))
		})
		sec.RelevantOnly = false
	} else {
		max := sc.MaxItems
		if max <= 0 {
			max = DefaultMaxItems
		}
		byScore := append([]*Item(nil), ptrs...)
		sort.SliceStable(byScore, func(i, j int) bool { return scores[byScore[i]] > scores[byScore[j]] })
		if len(byScore) <= max {
			kept = byScore
		} else {
			vary := VarietyOf(max)
			kept = append(kept, byScore[:max-vary]...)
			rest := append([]*Item(nil), byScore[max-vary:]...)
			sort.SliceStable(rest, func(i, j int) bool { return known[rest[i]] < known[rest[j]] })
			kept = append(kept, rest[:vary]...)
			sort.SliceStable(kept, func(i, j int) bool { return scores[kept[i]] > scores[kept[j]] })
		}
	}
	sec.Items = make([]Item, len(kept))
	for i, it := range kept {
		sec.Items[i] = *it
		setInterest(&sec.Items[i], scores[it])
	}
	return sec.Items
}

// VarietyOf is how many of max stories come from the lower-scored ones:
// 1 in 5 (rounded down), at least 1 when max is 4 or more.
func VarietyOf(max int) int {
	if max >= 4 {
		return maxInt(max/5, 1)
	}
	return 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func sameStory(title string, in []Item) bool {
	for _, it := range in {
		if learn.SameStory(title, or(it.Fields["title"], it.Text)) {
			return true
		}
	}
	return false
}

// skipped reports whether an item is about one of the topics: any of them
// as a word or phrase in its title or description (case aside).
func skipped(it FeedItem, topics []string) bool {
	text := " " + strings.ToLower(wordsOnly(it.Title+" "+it.Description)) + " "
	for _, t := range topics {
		if t = strings.ToLower(wordsOnly(t)); t != "" && strings.Contains(text, " "+t+" ") {
			return true
		}
	}
	return false
}

// wordsOnly is s with everything but letters and digits as single spaces.
func wordsOnly(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// Feed is an RSS or Atom feed.
type Feed struct {
	Title string
	Items []FeedItem
}

// FeedItem is one entry: its description is plain text (HTML taken out).
type FeedItem struct {
	Title, Link, Description string
	Published                time.Time
	// Categories are RSS <category> values (Atom: the term, else the
	// label), cleaned, without repeats.
	Categories []string
}

// ParseFeed reads RSS 2.0, RSS 1.0 (RDF) or Atom.
func ParseFeed(b []byte) (*Feed, error) {
	var doc struct {
		XMLName xml.Name
		// RSS 2.0
		Channel struct {
			Title string    `xml:"title"`
			Items []rssItem `xml:"item"`
		} `xml:"channel"`
		// RSS 1.0: the items beside the channel
		Items []rssItem `xml:"item"`
		// Atom
		Title   string `xml:"title"`
		Entries []struct {
			Title string `xml:"title"`
			Links []struct {
				Href string `xml:"href,attr"`
				Rel  string `xml:"rel,attr"`
			} `xml:"link"`
			Categories []struct {
				Term  string `xml:"term,attr"`
				Label string `xml:"label,attr"`
			} `xml:"category"`
			Summary   string `xml:"summary"`
			Content   string `xml:"content"`
			Published string `xml:"published"`
			Updated   string `xml:"updated"`
		} `xml:"entry"`
	}
	d := xml.NewDecoder(strings.NewReader(string(b)))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charsetReader
	if err := d.Decode(&doc); err != nil {
		return nil, fmt.Errorf("not a feed: %w", err)
	}
	f := &Feed{}
	switch strings.ToLower(doc.XMLName.Local) {
	case "rss", "rdf":
		f.Title = clean(doc.Channel.Title)
		for _, it := range append(doc.Channel.Items, doc.Items...) {
			fi := FeedItem{Title: clean(it.Title), Link: strings.TrimSpace(it.Link), Description: clean(or(it.Description, it.Encoded))}
			fi.Published = feedTime(or(it.PubDate, it.Date))
			fi.Categories = categories(append(it.Categories, it.Subjects...))
			f.Items = append(f.Items, fi)
		}
	case "feed":
		f.Title = clean(doc.Title)
		for _, e := range doc.Entries {
			fi := FeedItem{Title: clean(e.Title), Description: clean(or(e.Summary, e.Content)), Published: feedTime(or(e.Published, e.Updated))}
			var cs []string
			for _, c := range e.Categories {
				cs = append(cs, or(c.Term, c.Label))
			}
			fi.Categories = categories(cs)
			for _, l := range e.Links {
				if l.Rel == "" || l.Rel == "alternate" {
					fi.Link = l.Href
					break
				}
			}
			f.Items = append(f.Items, fi)
		}
	default:
		return nil, fmt.Errorf("not a feed (<%s>)", doc.XMLName.Local)
	}
	var kept []FeedItem
	for _, it := range f.Items {
		if it.Title != "" {
			kept = append(kept, it)
		}
	}
	f.Items = kept
	return f, nil
}

// charsetReader reads a feed's declared charset: Latin-1 and Windows-1252
// as such (byte by byte; 1252's extra punctuation as Latin-1's), anything
// else as UTF-8.
func charsetReader(label string, r io.Reader) (io.Reader, error) {
	switch strings.ToLower(label) {
	case "iso-8859-1", "latin1", "windows-1252", "cp1252", "iso-8859-15":
		b, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		rs := make([]rune, len(b))
		for i, c := range b {
			rs[i] = rune(c)
		}
		return strings.NewReader(string(rs)), nil
	}
	return r, nil
}

type rssItem struct {
	Title       string   `xml:"title"`
	Link        string   `xml:"link"`
	Description string   `xml:"description"`
	Encoded     string   `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	PubDate     string   `xml:"pubDate"`
	Date        string   `xml:"http://purl.org/dc/elements/1.1/ date"`
	Categories  []string `xml:"category"`
	Subjects    []string `xml:"http://purl.org/dc/elements/1.1/ subject"`
}

// categories are a feed item's categories cleaned: HTML out, blanks and
// repeats (case aside) dropped, in order.
func categories(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range in {
		c = clean(c)
		if k := strings.ToLower(c); c != "" && !seen[k] {
			seen[k] = true
			out = append(out, c)
		}
	}
	return out
}

func feedTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, l := range []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
		"2 Jan 2006 15:04:05 -0700", time.RFC3339, "2006-01-02T15:04:05Z07:00", "2006-01-02"} {
		if t, err := time.Parse(l, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

var (
	reTags   = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpaces = regexp.MustCompile(`\s+`)
)

// clean is HTML as plain text: tags out, entities decoded, spaces single.
func clean(s string) string {
	s = reTags.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
}

// FirstSentence is the first sentence of a text (up to 300 bytes).
func FirstSentence(s string) string {
	s = strings.TrimSpace(s)
	for i := 0; i < len(s); i++ {
		if (s[i] == '.' || s[i] == '!' || s[i] == '?') && (i+1 == len(s) || s[i+1] == ' ') {
			// not "Mr." or "U.S." : a short word before the stop
			w := s[strings.LastIndexByte(s[:i], ' ')+1 : i]
			if strings.Contains(w, ".") || len(w) <= 2 && i+1 < len(s) && strings.ToUpper(w) == w && w != "" {
				continue
			}
			if w == "Mr" || w == "Mrs" || w == "Dr" || w == "St" || w == "Ms" {
				continue
			}
			return s[:i+1]
		}
	}
	if len(s) > 300 {
		cut := strings.LastIndexByte(s[:300], ' ')
		if cut < 0 {
			cut = 300
		}
		return s[:cut] + "…"
	}
	return s
}

var (
	reDrop    = regexp.MustCompile(`(?is)<(script|style|noscript|nav|header|footer|aside|form|figure|svg|iframe|button)\b[^>]*>.*?</(script|style|noscript|nav|header|footer|aside|form|figure|svg|iframe|button)\s*>`)
	reArticle = regexp.MustCompile(`(?is)<article\b[^>]*>(.*)</article\s*>`)
	reMain    = regexp.MustCompile(`(?is)<main\b[^>]*>(.*)</main\s*>`)
	reParas   = regexp.MustCompile(`(?is)<p\b[^>]*>(.*?)</p\s*>`)
	reComment = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// ExtractText is a web page's article text, readability-style without a
// parser: scripts, navigation and the like out; the <article> (else
// <main>, else the page); its paragraphs, each of a sentence or more.
// At most 12000 bytes.
func ExtractText(page string) string {
	page = reComment.ReplaceAllString(page, "")
	page = reDrop.ReplaceAllString(page, " ")
	body := page
	if m := reArticle.FindStringSubmatch(page); m != nil {
		body = m[1]
	} else if m := reMain.FindStringSubmatch(page); m != nil {
		body = m[1]
	}
	var paras []string
	n := 0
	for _, m := range reParas.FindAllStringSubmatch(body, -1) {
		p := clean(m[1])
		if len(p) < 40 || !strings.ContainsAny(p, ".!?") {
			continue // a caption, a byline, a button
		}
		paras = append(paras, p)
		if n += len(p); n > 12000 {
			break
		}
	}
	t := strings.Join(paras, "\n\n")
	if len(t) > 12000 {
		t = t[:strings.LastIndexByte(t[:12000], ' ')] + "…"
	}
	return t
}
