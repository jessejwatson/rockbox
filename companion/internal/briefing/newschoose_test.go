// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing/learn"
)

// BSA-T06: which of a news feed's stories are told.

var chooseNow = time.Date(2026, 12, 18, 6, 0, 0, 0, time.UTC)

// newsSec is a news section of stories titled as given, each with the
// category after a "|" if any, in the feed's order, published an hour
// apart (the first oldest).
func newsSec(id, feed string, titles ...string) Section {
	sec := Section{ID: id, Kind: KindNews, Title: id, Mode: ModeHeadlines, Feed: feed}
	for i, t := range titles {
		t, cat, _ := strings.Cut(t, "|")
		it := Item{Text: t, URL: feed + "/" + fmt.Sprint(i), Time: chooseNow.Add(time.Duration(i-len(titles)) * time.Hour),
			Fields: map[string]string{"title": t}}
		if cat != "" {
			it.Categories = []string{cat}
		}
		sec.Items = append(sec.Items, it)
	}
	return sec
}

func titles(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Text)
	}
	return out
}

func chooseEnv(p *learn.Preferences) *Env {
	return &Env{News: p.NewsView(chooseNow), now: chooseNow, gathering: true}
}

func TestVarietyOf(t *testing.T) {
	for max, want := range map[int]int{1: 0, 2: 0, 3: 0, 4: 1, 5: 1, 9: 1, 10: 2, 15: 3} {
		if got := VarietyOf(max); got != want {
			t.Errorf("%d: %d, want %d", max, got, want)
		}
	}
}

// Ranked: max_items, best first, one in five the least known of the rest;
// each with its score as the AI's hint.
func TestChooseNewsRanks(t *testing.T) {
	p := learn.New()
	p.News.Bump("cat:science", 3, "", chooseNow)
	p.News.Bump("cat:crypto", -4, "", chooseNow)
	p.News.Bump("cat:sport", -1, "", chooseNow)
	sec := newsSec("news", "https://wire", "Coin slump|crypto", "Finals tonight|sport", "Comet seen|science", "Mars probe lands|science",
		"Token craze|crypto", "Council meets|", "Derby result|sport", "Telescope opens|science")
	kept := chooseNews(chooseEnv(p), SectionConfig{ID: "news", Kind: KindNews, MaxItems: 5}, &sec, nil)
	// the 4 best (the science stories, then the unknown council one), then
	// the least known of the rest: all are known (sport, crypto), so the
	// best of those
	want := []string{"Comet seen", "Mars probe lands", "Telescope opens", "Council meets", "Finals tonight"}
	if got := titles(kept); !slices.Equal(got, want) || !slices.Equal(titles(sec.Items), want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if sec.Items[0].Interest != 3 || sec.Items[3].Interest != 0 || sec.Items[4].Interest != -1 {
		t.Errorf("interest %v %v %v", sec.Items[0].Interest, sec.Items[3].Interest, sec.Items[4].Interest)
	}

	// the variety pick is the least known: an unknown story beats a known
	// one with a better score
	sec = newsSec("news", "https://wire", "Comet seen|science", "Mars probe lands|science", "Telescope opens|science", "Rocket test|science",
		"Finals tonight|sport", "Quiet day downtown|")
	p.News.Bump("cat:sport", 1.5, "", chooseNow) // sport now +0.5: above the unknown story's 0
	chooseNews(chooseEnv(p), SectionConfig{ID: "news", Kind: KindNews, MaxItems: 5}, &sec, nil)
	if got := titles(sec.Items); !slices.Contains(got, "Quiet day downtown") || slices.Contains(got, "Finals tonight") {
		t.Errorf("no variety: %q", got)
	}

	// nothing learned: the feed's first max_items, in its order
	sec = newsSec("news", "https://wire", "A one", "B two", "C three", "D four", "E five", "F six", "G seven")
	chooseNews(chooseEnv(nil), SectionConfig{ID: "news", Kind: KindNews, MaxItems: 5}, &sec, nil)
	if got := titles(sec.Items); !slices.Equal(got, []string{"A one", "B two", "C three", "D four", "E five"}) {
		t.Errorf("unlearned %q", got)
	}
}

// A key the person set wins over what's learned.
func TestChooseNewsManualWins(t *testing.T) {
	p := learn.New()
	p.News.Bump("cat:sport", -6, "", chooseNow)
	p.News.Bump("word:knights", -6, "", chooseNow)
	sec := newsSec("news", "https://wire", "Council meets|", "Knights win the final|sport", "Library hours|")
	chooseNews(chooseEnv(p), SectionConfig{ID: "news", Kind: KindNews, MaxItems: 1}, &sec, nil)
	if got := titles(sec.Items); !slices.Equal(got, []string{"Council meets"}) {
		t.Fatalf("learned %q", got)
	}
	p.News.Manual("cat:sport", 2, chooseNow) // they like sport, whatever was learned
	sec = newsSec("news", "https://wire", "Council meets|", "Knights win the final|sport", "Library hours|")
	chooseNews(chooseEnv(p), SectionConfig{ID: "news", Kind: KindNews, MaxItems: 1}, &sec, nil)
	if got := titles(sec.Items); !slices.Equal(got, []string{"Knights win the final"}) || sec.Items[0].Interest != 2 {
		t.Fatalf("manual %q", got)
	}
}

// Stories told in an earlier briefing are left out (by link or title), and
// a story that two feeds carry is told once.
func TestChooseNewsToldAndDuplicates(t *testing.T) {
	p := learn.New()
	p.MarkTold("https://wire/0", "", chooseNow.Add(-24*time.Hour))
	p.MarkTold("https://other/9", "Council meets tonight", chooseNow.Add(-24*time.Hour))
	env := chooseEnv(p)
	a := newsSec("news", "https://wire", "Old story", "Council meets tonight", "Stockton bridge reopens after repairs", "Rates held again")
	takenA := chooseNews(env, SectionConfig{ID: "news", Kind: KindNews, MaxItems: 5}, &a, nil)
	if got := titles(a.Items); !slices.Equal(got, []string{"Stockton bridge reopens after repairs", "Rates held again"}) {
		t.Fatalf("told kept: %q", got)
	}
	b := newsSec("news-2", "https://other", "Stockton bridge reopens after months of repairs", "Rates held again!", "Library hours change", "Library hours change")
	chooseNews(env, SectionConfig{ID: "news-2", Kind: KindNews, MaxItems: 5}, &b, takenA)
	if got := titles(b.Items); !slices.Equal(got, []string{"Library hours change"}) {
		t.Fatalf("duplicates kept: %q", got)
	}
}

// news_all_new: every story new since the last briefing, from the feed,
// in published order, no ranking, no max_items, relevant_only off; told
// stories and duplicates still out.
func TestChooseNewsAllNew(t *testing.T) {
	p := learn.New()
	p.News.Bump("cat:crypto", -9, "", chooseNow)                   // learned, but not used
	p.MarkTold("https://wire/1", "", chooseNow.Add(-30*time.Hour)) // told on the 16th
	env := chooseEnv(p)
	env.allNew = true
	sec := newsSec("news", "https://wire", "A coin|crypto", "B told", "C three", "D three again", "E five", "F six", "G seven", "H eight")
	sec.RelevantOnly = true
	sec.Items[0].Time = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC) // before the last briefing's day: not new
	sec.Items[2].Fields["title"], sec.Items[3].Fields["title"] = "Ferry timetable changes from Monday", "Ferry timetable changes from Monday!"
	sec.Items[4].Time = time.Time{}                                             // undated: new, after the dated ones
	sec.Items[5].Time, sec.Items[6].Time = sec.Items[6].Time, sec.Items[5].Time // G before F
	chooseNews(env, SectionConfig{ID: "news", Kind: KindNews, MaxItems: 2}, &sec, nil)
	if got := titles(sec.Items); !slices.Equal(got, []string{"C three", "G seven", "F six", "H eight", "E five"}) || sec.RelevantOnly {
		t.Errorf("all new %q, relevant only %v", got, sec.RelevantOnly)
	}

	// nothing told yet: the last day's
	env = chooseEnv(nil)
	env.allNew = true
	sec = newsSec("news", "https://wire", "A", "B", "C")
	sec.Items[0].Time = chooseNow.Add(-25 * time.Hour)
	chooseNews(env, SectionConfig{ID: "news", Kind: KindNews}, &sec, nil)
	if got := titles(sec.Items); !slices.Equal(got, []string{"B", "C"}) {
		t.Errorf("first %q", got)
	}
}

// In a briefing, news is chosen across feeds once all are in: a story the
// first feed has is the second's next one instead, and articles are read
// for the stories kept only. news_all_new is off by default.
func TestGatherChoosesAcrossFeeds(t *testing.T) {
	w := newWorld(t)
	feed := func(titles ...string) string {
		var b strings.Builder
		b.WriteString(`<rss><channel><title>F</title>`)
		for i, t := range titles {
			fmt.Fprintf(&b, `<item><title>%s</title><link>%s/a/%d-%d</link><description>%s happened today.</description></item>`, t, w.URL, len(t), i, t)
		}
		b.WriteString(`</channel></rss>`)
		return b.String()
	}
	w.feeds["/one.xml"] = feed("Bridge reopens after long repairs", "Rates held at three", "Library hours change")
	w.feeds["/two.xml"] = feed("Bridge reopens after long repairs", "Ferry timetable changes", "Council election called")
	cfg := &Config{Timezone: "UTC", Sections: []SectionConfig{
		{ID: "one", Kind: KindNews, Enabled: true, URL: w.URL + "/one.xml", MaxItems: 2},
		{ID: "two", Kind: KindNews, Enabled: true, URL: w.URL + "/two.xml", MaxItems: 2, Mode: ModeSummary},
	}}
	if cfg.NewsAllNew {
		t.Fatal("news_all_new on by default")
	}
	env := w.env()
	env.News = learn.New().NewsView(chooseNow)
	f, err := Gather(context.Background(), cfg, env, chooseNow)
	if err != nil || len(f.Sections) != 2 || f.AllNew {
		t.Fatalf("%v %+v", err, f)
	}
	if got := titles(f.Sections[0].Items); !slices.Equal(got, []string{"Bridge reopens after long repairs", "Rates held at three"}) {
		t.Errorf("one %q", got)
	}
	if got := titles(f.Sections[1].Items); !slices.Equal(got, []string{"Ferry timetable changes", "Council election called"}) {
		t.Errorf("two %q", got)
	}
	if f.Sections[1].Items[0].Detail == "" || f.Sections[1].Feed != w.URL+"/two.xml" {
		t.Errorf("%+v", f.Sections[1])
	}

	// all new: every story, from both, the duplicate once
	cfg.NewsAllNew = true
	f, _ = Gather(context.Background(), cfg, env, chooseNow)
	if n := len(f.Sections[0].Items) + len(f.Sections[1].Items); n != 5 || !f.AllNew {
		t.Errorf("all new: %d stories", n)
	}
	if env.gathering {
		t.Error("still gathering")
	}
}
