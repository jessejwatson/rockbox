// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/briefing"
	"quaver/internal/briefing/learn"
)

const (
	abcFeed      = "https://www.abc.net.au/news/feed/51120/rss.xml" // titled in briefing.yaml
	guardianFeed = "https://www.theguardian.com/au/rss"             // not: shown by its host
)

// learnedPrefs puts what the learners would have learned on the card, with
// BSA-T06's news keys, BSA-T07's comfort and BSA-T08's music; and gives
// the briefing a news feed with a title, by which its key is named.
func learnedPrefs(t *testing.T, m *Model, card string) {
	t.Helper()
	if s, ok := m.top().(*briefingScreen); ok {
		s.cfg.Sections = append(s.cfg.Sections, briefing.SectionConfig{ID: "abc", Kind: briefing.KindNews, Enabled: true,
			Title: "ABC News", URL: abcFeed})
	}
	now := m.env.Now()
	p := learn.New()
	p.News.Bump("cat:crypto", -4, "skipped 9 of 10 crypto stories", now)
	p.News.Bump("feed:"+abcFeed, 2, "listened to 7 of 8 stories from ABC News", now)
	p.News.Bump("feed:"+guardianFeed, 1, "listened to 3 of 4 stories from The Guardian", now)
	p.News.Bump("word:budget", 0.2, "", now) // neutral: not listed on the screen
	p.Comfort.Set("jacket_below_c", 15, "too cold at 16", now)
	p.Music.Bump("artist:Big Thief", 3, "played 3 of 3 after-briefing tracks by Big Thief to the end", now)
	p.Music.Manual("genre:Christmas", learn.ManualDislike, now)
	if err := p.Save(card); err != nil {
		t.Fatal(err)
	}
}

func cardPrefs(t *testing.T, card string) *learn.Preferences {
	t.Helper()
	p, rec, err := learn.Load(card)
	if err != nil || rec != nil {
		t.Fatal(err, rec)
	}
	return p
}

// openLearned goes from the Briefing screen to What Quaver has learned.
func openLearned(t *testing.T, m *Model) *learnedScreen {
	t.Helper()
	toRow(t, m, "What Quaver has learned")
	bpress(t, m, "enter")
	s, ok := m.top().(*learnedScreen)
	if !ok {
		t.Fatalf("opened %T", m.top())
	}
	return s
}

// toLine puts the cursor on the learned screen's row containing text.
func toLine(t *testing.T, m *Model, s *learnedScreen, text string) {
	t.Helper()
	rs := s.rows(m)
	s.n = len(rs)
	for i, r := range rs {
		label := r.text
		switch r.kind {
		case "line":
			label = r.line.Name
		case "reset":
			label = "Reset " + r.group
		case "all":
			label = "Reset all"
		}
		if strings.Contains(label, text) {
			s.cursor = i
			return
		}
	}
	t.Fatalf("no row %q", text)
}

func TestLearnedLists(t *testing.T) {
	m, f := newBriefingModel(t)
	learnedPrefs(t, m, f.card)
	openLearned(t, m)
	v := plain(m.View())
	for _, want := range []string{
		"What Quaver has learned",
		"learns only from the Daily Briefing, the music played after it and the first music you choose after it",
		"News", "stories from ABC News", "liked  listened to 7 of 8 stories from ABC News",
		"stories from theguardian.com",
		"crypto stories", "skipped  skipped 9 of 10 crypto stories",
		"… and 1 more, nearer neutral",
		"Clothing", "A jacket below", "15 °C  too cold at 16", "Layers when the day swings by", "10 °C (the default)", "40% (the default)",
		"After-the-briefing music", "Big Thief (artist)", "liked  played 3 of 3 after-briefing tracks by Big Thief to the end",
		"Christmas (genre)", "disliked (set by you)",
		"Reset News", "Reset Clothing", "Reset After-the-briefing music", "Reset all",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "budget") {
		t.Errorf("a neutral learned line is listed:\n%s", v)
	}
	// liked first, then skipped
	if strings.Index(v, "ABC News") > strings.Index(v, "crypto") {
		t.Errorf("order:\n%s", v)
	}
}

func TestLearnedListsTheTopAndBottomFew(t *testing.T) {
	m, f := newBriefingModel(t)
	p := learn.New()
	for i := range 12 {
		p.News.Bump(fmt.Sprintf("cat:liked%02d", i), float64(1+i), "", m.env.Now())
		p.News.Bump(fmt.Sprintf("cat:skipped%02d", i), -float64(1+i), "", m.env.Now())
	}
	p.News.Manual("word:mine", learn.ManualNeutral, m.env.Now())
	p.Save(f.card)
	openLearned(t, m)
	v := plain(m.View())
	for _, want := range []string{"liked11", "liked04", "skipped11", "skipped04", "stories with “mine” in the headline", "neutral (set by you)", "… and 8 more"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	for _, not := range []string{"liked03", "skipped03"} {
		if strings.Contains(v, not) {
			t.Errorf("%q listed:\n%s", not, v)
		}
	}
	if strings.Index(v, "skipped11") > strings.Index(v, "skipped04") {
		t.Error("the most skipped should come first")
	}
}

func TestLearnedNoCard(t *testing.T) {
	m, _ := newBriefingModel(t)
	m.env.Roots = func() []string { return nil }
	openLearned(t, m)
	v := plain(m.View())
	if !strings.Contains(v, "plug in a card: what Quaver has learned is kept on it") {
		t.Fatal(v)
	}
	bpress(t, m, "l", "R", "y") // nothing to change
}

// l, n, d set a line as the person's own; c clears it. Each is saved to
// the card at once, as manual: learning never overwrites it.
func TestLearnedManualSetAndClear(t *testing.T) {
	m, f := newBriefingModel(t)
	learnedPrefs(t, m, f.card)
	s := openLearned(t, m)

	toLine(t, m, s, "crypto")
	bpress(t, m, "l")
	sc := cardPrefs(t, f.card).News["cat:crypto"]
	if sc == nil || !sc.Manual || sc.Value != learn.ManualLike {
		t.Fatalf("liked: %+v", sc)
	}
	if !strings.Contains(plain(m.View()), "crypto stories: liked, yours") {
		t.Error(plain(m.View()))
	}
	// learning leaves it
	p := cardPrefs(t, f.card)
	if p.News.Bump("cat:crypto", -9, "skipped", m.env.Now()) {
		t.Error("learning changed a line set on the screen")
	}

	toLine(t, m, s, "crypto")
	bpress(t, m, "d")
	if sc := cardPrefs(t, f.card).News["cat:crypto"]; sc.Value != learn.ManualDislike || !sc.Manual {
		t.Fatalf("disliked: %+v", sc)
	}
	toLine(t, m, s, "crypto")
	bpress(t, m, "n")
	if sc := cardPrefs(t, f.card).News["cat:crypto"]; sc.Value != learn.ManualNeutral || !sc.Manual {
		t.Fatalf("neutral: %+v", sc)
	}
	if !strings.Contains(plain(m.View()), "neutral (set by you)") {
		t.Error("a neutral of your own should be listed")
	}
	toLine(t, m, s, "crypto")
	bpress(t, m, "c")
	if _, ok := cardPrefs(t, f.card).News["cat:crypto"]; ok {
		t.Fatal("cleared, but still there")
	}

	// a learned line: nothing of yours to clear
	toLine(t, m, s, "ABC News")
	bpress(t, m, "c")
	if cardPrefs(t, f.card).News["feed:"+abcFeed] == nil || !strings.Contains(plain(m.View()), "isn't set by you") {
		t.Error("clearing a learned line")
	}
	// music the same way
	toLine(t, m, s, "Big Thief")
	bpress(t, m, "d")
	if sc := cardPrefs(t, f.card).Music["artist:Big Thief"]; sc.Value != learn.ManualDislike || !sc.Manual {
		t.Fatalf("music: %+v", sc)
	}
}

func TestLearnedComfortEdit(t *testing.T) {
	m, f := newBriefingModel(t)
	learnedPrefs(t, m, f.card)
	s := openLearned(t, m)

	toLine(t, m, s, "A jacket below")
	bpress(t, m, "enter")
	clearText(m)
	bpress(t, m, "1", "3", "enter")
	sc := cardPrefs(t, f.card).Comfort["jacket_below_c"]
	if sc == nil || sc.Value != 13 || !sc.Manual {
		t.Fatalf("typed: %+v", sc)
	}
	if !strings.Contains(plain(m.View()), "13 °C (set by you)") {
		t.Error(plain(m.View()))
	}
	toLine(t, m, s, "A jacket below")
	bpress(t, m, "right", "right", "left")
	if sc := cardPrefs(t, f.card).Comfort["jacket_below_c"]; sc.Value != 14 || !sc.Manual {
		t.Fatalf("←/→: %+v", sc)
	}
	// a default, set by hand
	toLine(t, m, s, "Rain counts")
	bpress(t, m, "enter")
	clearText(m)
	bpress(t, m, "x", "enter")
	if !strings.Contains(plain(m.View()), "a number") {
		t.Error("not a number was taken")
	}
	clearText(m)
	bpress(t, m, "5", "0", "%", "enter")
	if sc := cardPrefs(t, f.card).Comfort["rain_pct"]; sc == nil || sc.Value != 50 || !sc.Manual {
		t.Fatalf("rain: %+v", sc)
	}
	// cleared: the default again until something's learned
	toLine(t, m, s, "A jacket below")
	bpress(t, m, "c")
	if _, ok := cardPrefs(t, f.card).Comfort["jacket_below_c"]; ok {
		t.Fatal("not cleared")
	}
	if !strings.Contains(plain(m.View()), "18 °C (the default)") {
		t.Error(plain(m.View()))
	}
}

func TestLearnedResetsAsk(t *testing.T) {
	m, f := newBriefingModel(t)
	learnedPrefs(t, m, f.card)
	s := openLearned(t, m)

	// r on a line: its group, after a y
	toLine(t, m, s, "crypto")
	bpress(t, m, "r")
	if !strings.Contains(plain(m.View()), "Reset News? y to reset, any other key keeps it.") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "n")
	if p := cardPrefs(t, f.card); len(p.News) != 4 || !strings.Contains(plain(m.View()), "Nothing reset.") {
		t.Fatalf("no reset asked for: %v", p.News)
	}
	toLine(t, m, s, "crypto")
	bpress(t, m, "r", "y")
	p := cardPrefs(t, f.card)
	if len(p.News) != 0 || len(p.Music) != 2 || len(p.Comfort) != 1 {
		t.Fatalf("news reset: %+v", p)
	}
	// enter on a group's reset row
	toLine(t, m, s, "Reset After-the-briefing music")
	bpress(t, m, "enter", "y")
	if p := cardPrefs(t, f.card); len(p.Music) != 0 || len(p.Comfort) != 1 {
		t.Fatalf("music reset: %+v", p)
	}
	// R: everything, after a y
	bpress(t, m, "R")
	if !strings.Contains(plain(m.View()), "Reset everything? y to reset") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "esc") // esc: kept (and back to the Briefing screen)
	if len(cardPrefs(t, f.card).Comfort) != 1 {
		t.Fatal("esc reset")
	}
	s = openLearned(t, m)
	toLine(t, m, s, "Reset all")
	bpress(t, m, "enter", "y")
	if p := cardPrefs(t, f.card); len(p.Comfort)+len(p.News)+len(p.Music) != 0 {
		t.Fatalf("all: %+v", p)
	}
	v := plain(m.View())
	if strings.Count(v, "Nothing learned yet.") != 2 || !strings.Contains(v, "18 °C (the default)") {
		t.Errorf("after reset all:\n%s", v)
	}
}

func TestLearnedNewerFileIsLeft(t *testing.T) {
	m, f := newBriefingModel(t)
	path := filepath.Join(f.card, learn.PrefsPath)
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"version": 9}`), 0o644)
	openLearned(t, m)
	if !strings.Contains(plain(m.View()), "from a newer Quaver") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "R", "y", "l")
	if b, _ := os.ReadFile(path); string(b) != `{"version": 9}` {
		t.Error("a newer file was changed")
	}
}

// longWordPrefs: a headline word's label is long (BSA-T14's NewsKey.Label),
// and so is its reason.
const longWord = "stories with “infrastructure” in the headline"
const longReason = "listened to 5 of 6 stories with “infrastructure” in the headline"

func longWordPrefs(t *testing.T, m *Model, card, reason string) {
	t.Helper()
	p := learn.New()
	p.News.Bump("word:infrastructure", 2, reason, m.env.Now())
	p.News.Bump("cat:crypto", -4, "skipped 9 of 10 crypto stories", m.env.Now())
	if err := p.Save(card); err != nil {
		t.Fatal(err)
	}
}

// learnedRow is the view's line holding text.
func learnedRow(t *testing.T, v, text string) string {
	t.Helper()
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	t.Fatalf("no line with %q:\n%s", text, v)
	return ""
}

// BSA-T14: the name column is as wide as the longest name (34 to 48), so a
// long label is whole and the feelings line up.
func TestLearnedNameColumnFitsTheLongest(t *testing.T) {
	m, f := newBriefingModel(t) // 110 columns
	longWordPrefs(t, m, f.card, "listened to 5 of 6 of them")
	openLearned(t, m)
	v := plain(m.View())
	long, crypto := learnedRow(t, v, longWord), learnedRow(t, v, "crypto stories")
	at := func(l, s string) int { return len([]rune(l[:strings.Index(l, s)])) }
	if at(long, "liked") != at(crypto, "skipped") {
		t.Errorf("the feelings don't line up:\n%s\n%s", long, crypto)
	}
	if !strings.Contains(long, "liked  listened to 5 of 6 of them") {
		t.Errorf("the reason is cut at 110 columns:\n%s", long)
	}
	if strings.Contains(v, longWord+": ") {
		t.Errorf("the full name shown though nothing is cut:\n%s", v)
	}
}

// BSA-T14: at 80 columns a row fits, the name giving way first; what's liked
// or skipped is whole, and the line under the list shows the cut row whole.
func TestLearnedAt80Columns(t *testing.T) {
	m, f := newBriefingModel(t)
	longWordPrefs(t, m, f.card, longReason)
	s := openLearned(t, m)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	toLine(t, m, s, "infrastructure")
	v := plain(m.View())
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "stories") && len([]rune(strings.TrimRight(l, " "))) > 80 {
			t.Errorf("a row is wider than 80 columns (%d):\n%s", len([]rune(l)), l)
		}
	}
	row := learnedRow(t, v, "› stories with")
	if strings.Contains(row, longWord) || !strings.Contains(row, "… liked") {
		t.Errorf("the name isn't the part cut, or liked is:\n%s", row)
	}
	if !strings.Contains(learnedRow(t, v, "crypto"), "skipped  skipped 9 of 10 crypto stories") {
		t.Errorf("a short row lost its reason:\n%s", v)
	}
	if !strings.Contains(strings.Join(strings.Fields(v), " "), longWord+": liked ("+longReason+")") {
		t.Errorf("the cut row isn't shown whole under the list:\n%s", v)
	}
	if !strings.Contains(v, "Sunscreen from UV index ") {
		t.Errorf("a short name is cut for a reason:\n%s", v)
	}

	// narrower still: below 34, what's liked or skipped is still whole
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 40})
	v = plain(m.View())
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "stories") && !strings.Contains(l, longWord) && len([]rune(strings.TrimRight(l, " "))) > 50 {
			t.Errorf("a row is wider than 50 columns (%d):\n%s", len([]rune(l)), l)
		}
	}
	if !strings.Contains(learnedRow(t, v, "crypto"), " skipped") || !strings.Contains(learnedRow(t, v, "› stories"), " liked") {
		t.Errorf("liked or skipped cut at 50 columns:\n%s", v)
	}
}
