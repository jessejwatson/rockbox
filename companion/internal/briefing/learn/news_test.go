// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var newsNow = time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)

// newsCard is a card with stories sidecars in the briefing's folder, by
// episode file name.
func newsCard(t *testing.T, sidecars map[string][]Story) string {
	t.Helper()
	mount := t.TempDir()
	dir := filepath.Join(mount, BriefingDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for ep, st := range sidecars {
		b, _ := json.Marshal(st)
		if err := os.WriteFile(filepath.Join(dir, SidecarName(ep)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return mount
}

const ep = "2026-12-17 Daily Briefing.mp3"

func story(ch int, feed, title string, cats ...string) Story {
	return Story{Chapter: ch, Section: "news", Feed: feed, Source: "Wire", Title: title, URL: "https://wire/" + fmt.Sprint(ch), Categories: cats}
}

func chapter(i int, listened, length time.Duration, how string) Chapter {
	return Chapter{Time: newsNow.Add(-time.Hour), Episode: ep, Index: i, Listened: listened, Length: length, How: how}
}

func TestChapterDelta(t *testing.T) {
	s := time.Second
	for _, c := range []struct {
		c    Chapter
		want float64
	}{
		{chapter(0, 30*s, 30*s, HowEnd), NewsHeardDelta},
		{chapter(0, 27*s, 30*s, HowSkip), NewsHeardDelta}, // 90%: heard
		{chapter(0, 5*s, 60*s, HowSkip), NewsSkipDelta},   // under 8 s
		{chapter(0, 9*s, 60*s, HowSkip), NewsSkipDelta},   // 15%
		{chapter(0, 30*s, 60*s, HowSkip), 0},              // half way: no opinion
		{chapter(0, 10*s, 30*s, HowBack), NewsReplayDelta},
		{chapter(0, 3*s, 30*s, HowStop), 0}, // just stopped listening
		{chapter(0, 9*s, 0, HowSkip), NewsSkipDelta},
	} {
		if got := ChapterDelta(c.c); got != c.want {
			t.Errorf("%+v: %v, want %v", c.c, got, c.want)
		}
	}
}

func TestNewsKeys(t *testing.T) {
	keys := NewsKeys("https://wire/rss", "Wire", []string{"Crypto", " crypto ", "Business News"}, "Bitcoin's crash: what it means for the markets in 2026")
	var got []string
	for _, k := range keys {
		got = append(got, k.Key+"="+k.Label)
	}
	want := []string{"feed:https://wire/rss=stories from Wire", "cat:crypto=crypto stories", "cat:business news=business news stories",
		"word:bitcoin=stories with “bitcoin” in the headline", "word:crash=stories with “crash” in the headline",
		"word:means=stories with “means” in the headline", "word:markets=stories with “markets” in the headline"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if w := TitleWords("The PM says new rates are up", 0); !slices.Equal(w, []string{"rates"}) {
		t.Errorf("%q", w)
	}
}

// Scoring from the log's chapter lines and the episode's sidecar: each
// story's keys move by how it was heard, with a readable tally.
func TestLearnNewsFromLog(t *testing.T) {
	s := time.Second
	var stories []Story
	var chs []Chapter
	// ten crypto stories: nine skipped at once, one heard
	for i := range 10 {
		stories = append(stories, story(i+1, "https://wire/rss", fmt.Sprintf("Coin %c story", 'A'+i), "Crypto"))
		how, heard := HowSkip, 3*s
		if i == 9 {
			how, heard = HowEnd, 40*s
		}
		chs = append(chs, chapter(i+1, heard, 40*s, how))
	}
	// a garden story heard, then gone back to; one stopped in; the intro
	stories = append(stories, story(11, "https://local/rss", "Garden show opens", "Gardening"), story(12, "https://local/rss", "Library hours", "Council"))
	chs = append(chs, chapter(11, 40*s, 40*s, HowEnd), chapter(11, 20*s, 40*s, HowBack), chapter(12, 2*s, 40*s, HowStop), chapter(0, 1*s, 10*s, HowSkip))
	// an episode whose sidecar is gone
	chs = append(chs, Chapter{Episode: "2026-12-10 Daily Briefing.mp3", Index: 1, Listened: s, Length: 40 * s, How: HowSkip})
	mount := newsCard(t, map[string][]Story{ep: stories})
	p := New()
	p.News.Manual("cat:gardening", -5, newsNow.Add(-48*time.Hour)) // the person's own: never learned over

	if err := LearnNews(&Log{Chapters: chs, Mount: mount}, p, newsNow); err != nil {
		t.Fatal(err)
	}
	if sc := p.News["cat:crypto"]; sc == nil || sc.Value != 9*NewsSkipDelta+NewsHeardDelta || sc.N != 10 || sc.Reason != "skipped 9 of 10 crypto stories" {
		t.Errorf("crypto %+v", sc)
	}
	if sc := p.News["feed:https://local/rss"]; sc == nil || sc.Value != NewsHeardDelta+NewsReplayDelta || sc.Reason != "skipped 0 of 2 stories from Wire, gone back to 1" {
		t.Errorf("local %+v", sc)
	}
	if sc := p.News["cat:gardening"]; !sc.Manual || sc.Value != -5 || sc.N != 0 {
		t.Errorf("manual changed: %+v", sc)
	}
	if _, ok := p.News["cat:council"]; ok {
		t.Error("a stopped story was learned from")
	}
	if sc := p.News["word:coin"]; sc == nil || sc.N != 10 {
		t.Errorf("word %+v", sc)
	}

	// next time, the tally goes on from the reason
	more := []Chapter{chapter(1, 2*s, 40*s, HowSkip)}
	LearnNews(&Log{Chapters: more, Mount: mount}, p, newsNow.Add(time.Hour))
	if sc := p.News["cat:crypto"]; sc.Reason != "skipped 10 of 11 crypto stories" || sc.N != 11 {
		t.Errorf("crypto %+v", sc)
	}

	// every story on the card is recorded as told
	v := p.NewsView(newsNow)
	if !v.Told("https://wire/3", "") || !v.Told("", "GARDEN show opens!") || v.Told("https://elsewhere", "Something else") {
		t.Errorf("told %q", p.SeenStories)
	}
	if v.LastTold() != time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC) {
		t.Error(v.LastTold())
	}
}

// Learning reads the log through Run, as the sync does: the lines as the
// player writes them.
func TestLearnNewsRun(t *testing.T) {
	mount := newsCard(t, map[string][]Story{ep: {story(1, "https://wire/rss", "Rates rise again", "Economy")}})
	ts := newsNow.Add(-time.Hour).Unix()
	log := fmt.Sprintf("%s\nchapter\t%d\t%s\t1\t2000\t30000\tskip\nchapter\t%d\t%s\t0\t5000\t5000\tend\n", LogHeader, ts, ep, ts, ep)
	if err := os.MkdirAll(filepath.Join(mount, ".quaver"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(mount, LogPath), []byte(log), 0o644)
	r, err := Run(mount, newsNow)
	if err != nil || !slices.Contains(r.Learners, "news") {
		t.Fatalf("%v %+v", err, r)
	}
	p, _, err := Load(mount)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := p.News.Get("cat:economy", newsNow); !ok || v != NewsSkipDelta || p.News["cat:economy"].Reason != "skipped 1 of 1 economy stories" {
		t.Errorf("%+v", p.News["cat:economy"])
	}
	if len(p.SeenStories) != 2 { // the link and the title
		t.Errorf("%q", p.SeenStories)
	}
}

// A story's score: its keys' learned values, unknown ones 0; a key the
// person set wins over what's learned.
func TestNewsScore(t *testing.T) {
	p := New()
	p.News.Bump("feed:f", 1, "", newsNow)
	p.News.Bump("cat:sport", -2, "", newsNow)
	p.News.Bump("word:knights", 0.5, "", newsNow)
	v := p.NewsView(newsNow)
	if s, k := v.Score("f", []string{"Sport"}, "Knights win the final"); s != -0.5 || k != 3 {
		t.Errorf("%v %d", s, k)
	}
	if s, k := v.Score("g", nil, "Unknown things happen"); s != 0 || k != 0 {
		t.Errorf("%v %d", s, k)
	}
	p.News.Manual("cat:sport", 3, newsNow)
	if s, _ := p.NewsView(newsNow).Score("f", []string{"Sport"}, "Knights win the final"); s != 3 {
		t.Errorf("manual: %v", s)
	}
	// learned scores fade
	if s, _ := p.NewsView(newsNow.Add(HalfLife)).Score("f", nil, ""); s != 0.5 {
		t.Errorf("faded %v", s)
	}
	if s, k := (*NewsView)(nil).Score("f", nil, "x"); s != 0 || k != 0 {
		t.Error("nil view")
	}
}

// Told stories are kept SeenDays.
func TestToldPrune(t *testing.T) {
	p := New()
	p.MarkTold("https://a", "Story A", newsNow.AddDate(0, 0, -8))
	p.MarkTold("https://b", "Story B", newsNow.AddDate(0, 0, -2))
	p.MarkTold("https://b", "Story B", newsNow) // already there: keeps its day
	p.SeenStories = append(p.SeenStories, "garbage")
	p.PruneTold(newsNow)
	want := []string{"2026-12-16 link:https://b", "2026-12-16 title:story b"}
	if !slices.Equal(p.SeenStories, want) {
		t.Errorf("%q", p.SeenStories)
	}
}

func TestSameStory(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"Bridge reopens after repairs", "Bridge Reopens After Repairs!", true},
		{"Stockton bridge reopens after three months of repairs", "Stockton bridge repairs finished, bridge reopens", true},
		{"Knights win the final", "Knights lose the final", false}, // two words only
		{"Rates held at 3.6%", "Rates rise to 3.85%", false},
		{"Big news 1", "Big news 2", false},
		{"", "", false},
	} {
		if got := SameStory(c.a, c.b); got != c.same {
			t.Errorf("%q / %q: %v", c.a, c.b, got)
		}
	}
}

// This computer's copy of the card's preferences, for a briefing made
// away from the card.
func TestNewsCopy(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	if p := LoadCopy(); len(p.News) != 0 {
		t.Fatal("not empty")
	}
	p := New()
	p.News.Bump("cat:x", 1, "heard", newsNow)
	p.MarkTold("https://a", "A", newsNow)
	if err := p.SaveCopy(); err != nil {
		t.Fatal(err)
	}
	c := LoadCopy()
	if v, _ := c.News.Get("cat:x", newsNow); v != 1 || !c.NewsView(newsNow).Told("https://a", "") {
		t.Errorf("%+v", c)
	}
	os.WriteFile(CopyPath(), []byte("{not json"), 0o600)
	if p := LoadCopy(); len(p.News) != 0 {
		t.Error("a damaged copy read")
	}
	if !strings.HasSuffix(CopyPath(), "briefing-preferences.json") {
		t.Error(CopyPath())
	}
}
