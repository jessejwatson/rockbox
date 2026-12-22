// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"strings"
	"testing"
)

func TestFeelingAndName(t *testing.T) {
	for v, want := range map[float64]string{2: Liked, 0.5: Liked, 0.49: Neutral, 0: Neutral, -0.5: Skipped, -3: Skipped} {
		if got := FeelingOf(v); got != want {
			t.Errorf("FeelingOf(%v) = %s, want %s", v, got, want)
		}
	}
	v := View{FeedNames: map[string]string{"https://www.abc.net.au/news/feed/51120/rss.xml": "ABC News"}}
	for key, want := range map[string]string{
		"artist:Big Thief": "Big Thief (artist)", "genre:Folk": "Folk (genre)",
		"feed:https://www.abc.net.au/news/feed/51120/rss.xml": "stories from ABC News",
		"feed:https://www.theguardian.com/au/rss":             "stories from theguardian.com",
		"feed:not a url": "stories from not a url",
		"cat:crypto":     "crypto stories",
		"word:budget":    "stories with “budget” in the headline",
		"other:a:b":      "a:b (other)", "crypto": "crypto", "cat:": "cat:",
	} {
		if got := v.Name(key); got != want {
			t.Errorf("Name(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestLines(t *testing.T) {
	p := New()
	p.News.Bump("cat:crypto", -4, "skipped 9 of 10 crypto stories", t0)
	p.News.Bump("feed:https://abc.example/rss", 2, "", t0)
	p.News.Manual("word:budget", ManualDislike, t0)
	p.Comfort.Set("jacket_below_c", 15, "too cold at 16", t0)
	p.Comfort.Manual("uv_high_at", 4, t0)
	p.Comfort.Set("later_key", 3, "", t0) // a key a later companion added

	var got []string
	for _, l := range p.Lines(SectionNews, t0.Add(HalfLife), View{}) {
		got = append(got, l.Name+"="+l.Text())
	}
	if strings.Join(got, "|") != "stories from abc.example=liked|crypto stories=skipped|stories with “budget” in the headline=disliked (set by you)" {
		t.Errorf("news %q", got)
	}
	if l := p.Lines(SectionNews, t0.Add(HalfLife), View{})[1]; l.Value != -2 || l.Reason != "skipped 9 of 10 crypto stories" {
		t.Errorf("faded %+v", l)
	}

	got = nil
	for _, l := range p.Lines(SectionComfort, t0, View{ComfortDefaults: map[string]float64{"layers_swing_c": 10, "rain_pct": 40}}) {
		got = append(got, l.Name+"="+l.Text())
	}
	// hot_at_c: no default given, not learned: left out
	want := "A jacket below=15 °C|Layers when the day swings by=10 °C (the default)|Sunscreen from UV index=4 (set by you)|" +
		"Rain counts as likely from=40% (the default)|later_key=3"
	if strings.Join(got, "|") != want {
		t.Errorf("comfort\n%q\nwant\n%q", strings.Join(got, "|"), want)
	}
	if len(p.Lines(SectionMusic, t0, View{})) != 0 || p.Lines("weather", t0, View{}) != nil {
		t.Error("music should be empty, weather nothing")
	}
}

func TestSectionOf(t *testing.T) {
	for in, want := range map[string]string{"news": SectionNews, "Clothing": SectionComfort, "comfort": SectionComfort,
		"music": SectionMusic, "all": SectionAll, "seen": SectionSeen} {
		if got, err := SectionOf(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if _, err := SectionOf("weather"); err == nil {
		t.Error("weather")
	}
}

// BSA-T14: the learned screen's news names are NewsKeys' own labels.
func TestNewsKeyLabelIsNewsKeys(t *testing.T) {
	for _, k := range NewsKeys("https://abc.example/rss", "ABC News", []string{"Crypto", "World News"}, "Budget surplus surprises Treasury") {
		got, ok := NewsKeyLabel(k.Key, "ABC News")
		if !ok || got != k.Label {
			t.Errorf("NewsKeyLabel(%q) = %q, %v; want %q", k.Key, got, ok, k.Label)
		}
	}
	for _, key := range []string{"artist:Big Thief", "feed:", "plain"} {
		if got, ok := NewsKeyLabel(key, ""); ok {
			t.Errorf("NewsKeyLabel(%q) = %q, true; want not a news key", key, got)
		}
	}
	if got, _ := NewsKeyLabel("word:the", ""); got != "word:the" {
		t.Errorf("a word NewsKeys drops: %q, want the key", got)
	}
}
