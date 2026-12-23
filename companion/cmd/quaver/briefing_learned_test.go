// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/learn"
	"quaver/internal/config"
)

// BSA-T09: quaver briefing learned lists the card's preferences.json, and
// learned reset forgets a group (all only with --yes).
func TestBriefingLearnedCmd(t *testing.T) {
	for _, v := range []string{"QUAVER_CONFIG_DIR", "QUAVER_LOG_DIR", "QUAVER_CACHE_DIR"} {
		t.Setenv(v, t.TempDir())
	}
	cfg, _ := fakeBriefing(t)
	const abc = "https://www.abc.net.au/news/feed/51120/rss.xml"
	cfg.Sections = append(cfg.Sections, briefing.SectionConfig{ID: "abc", Kind: briefing.KindNews, Enabled: true, Title: "ABC News", URL: abc})
	now := time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)
	old := briefingNow
	t.Cleanup(func() { briefingNow = old })
	briefingNow = func() time.Time { return now }

	card := t.TempDir()
	if err := config.NewDevice("Player").Save(card); err != nil {
		t.Fatal(err)
	}
	p := learn.New()
	p.News.Bump("cat:crypto", -4, "skipped 9 of 10 crypto stories", now)
	p.News.Bump("feed:"+abc, 2, "listened to 7 of 8 stories from ABC News", now)
	p.News.Bump("feed:https://www.theguardian.com/au/rss", 0.2, "", now)
	p.Comfort.Set("jacket_below_c", 15, "too cold at 16", now)
	p.Music.Manual("genre:Christmas", learn.ManualDislike, now)
	if err := p.Save(card); err != nil {
		t.Fatal(err)
	}

	out := runBriefing(t, "learned", "--device", card)
	for _, want := range []string{
		"What Quaver has learned, from the card at " + card,
		"stories from ABC News              liked  (listened to 7 of 8 stories from ABC News)",
		"stories from theguardian.com       neutral",
		"crypto stories                     skipped  (skipped 9 of 10 crypto stories)",
		"A jacket below                     15 °C  (too cold at 16)",
		"Layers when the day swings by      10 °C (the default)",
		"Christmas (genre)                  disliked (set by you)",
		"Learned only from the Daily Briefing, the music played after it and the first music you choose after it.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}

	// a group, the words and flags in any order
	if out := runBriefing(t, "learned", "--device", card, "reset", "clothing"); !strings.Contains(out, "Reset Clothing") {
		t.Fatal(out)
	}
	if q, _, _ := learn.Load(card); len(q.Comfort) != 0 || len(q.News) != 3 || len(q.Music) != 1 {
		t.Fatalf("after reset clothing: %+v", q)
	}
	runBriefing(t, "learned", "reset", "news", "--device", card)
	if q, _, _ := learn.Load(card); len(q.News) != 0 || len(q.Music) != 1 {
		t.Fatalf("after reset news: %+v", q)
	}

	// all asks for --yes
	var b strings.Builder
	if err := briefingCmd(&b, []string{"learned", "reset", "all", "--device", card}); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("reset all without --yes: %v", err)
	}
	if q, _, _ := learn.Load(card); len(q.Music) != 1 {
		t.Fatal("reset all without --yes reset")
	}
	if out := runBriefing(t, "learned", "reset", "all", "--yes", "--device", card); !strings.Contains(out, "everything the briefing learned is forgotten") {
		t.Fatal(out)
	}
	if q, _, _ := learn.Load(card); len(q.Music)+len(q.News)+len(q.Comfort) != 0 {
		t.Fatalf("after reset all: %+v", q)
	}
	if out := runBriefing(t, "learned", "--device", card); strings.Count(out, "nothing learned yet") != 2 {
		t.Errorf("after reset all:\n%s", out)
	}

	for _, bad := range [][]string{{"learned", "reset", "weather", "--device", card}, {"learned", "reset", "seen", "--device", card},
		{"learned", "reset"}, {"learned", "forget", "news"}, {"learned", "--device", filepath.Join(card, "nope")}} {
		if err := briefingCmd(&b, bad); err == nil {
			t.Errorf("%v worked", bad)
		}
	}
	if out := runBriefing(t, "learned", "help"); !strings.Contains(out, "Usage: quaver briefing learned") {
		t.Error(out)
	}

	// a newer preferences.json is left alone
	path := filepath.Join(card, learn.PrefsPath)
	os.WriteFile(path, []byte(`{"version": 9}`), 0o644)
	if err := briefingCmd(&b, []string{"learned", "reset", "news", "--device", card}); err == nil || !strings.Contains(err.Error(), "newer Quaver") {
		t.Errorf("newer: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != `{"version": 9}` {
		t.Error("a newer file was changed")
	}
}

// BSA-T14: the name column is as wide as the longest name, 34 to 48, so
// NewsKey.Label's longer names line up; a longer one still runs on whole.
func TestBriefingLearnedNameColumn(t *testing.T) {
	now := time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)
	old := briefingNow
	t.Cleanup(func() { briefingNow = old })
	briefingNow = func() time.Time { return now }
	p := learn.New()
	p.News.Bump("word:infrastructure", 2, "", now)
	p.News.Bump("cat:crypto", -4, "", now)
	var b bytes.Buffer
	showLearned(&b, p, "/card", learnedView(nil))
	out := b.String()
	const long = "stories with “infrastructure” in the headline" // 45
	for _, want := range []string{long + " liked", "crypto stories" + strings.Repeat(" ", 45-14) + " skipped",
		"A jacket below" + strings.Repeat(" ", 45-14) + " 18 °C"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}

	p.News.Bump("cat:regional infrastructure and transport planning", 2, "", now)
	b.Reset()
	showLearned(&b, p, "/card", learnedView(nil))
	out = b.String()
	for _, want := range []string{"regional infrastructure and transport planning stories liked",
		"crypto stories" + strings.Repeat(" ", 48-14) + " skipped"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
}
