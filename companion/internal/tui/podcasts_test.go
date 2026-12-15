// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	gosync "sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/podcast"
	"quaver/internal/podcast/fakepod"
)

// fakeSearcher answers every search with shows, or err (B1-T41).
type fakeSearcher struct {
	mu    gosync.Mutex
	shows []podcast.Show
	err   error
	terms []string
	// gate, if set, holds a search until it's closed
	gate chan struct{}
}

func (f *fakeSearcher) Search(ctx context.Context, terms string) ([]podcast.Show, error) {
	f.mu.Lock()
	f.terms = append(f.terms, terms)
	f.mu.Unlock()
	if f.gate != nil {
		<-f.gate
	}
	return f.shows, f.err
}

var historyShows = []podcast.Show{
	{Title: "Hardcore History", Author: "Dan Carlin", FeedURL: "https://feeds.example.com/hh.xml"},
	{Title: "The Rest Is History", Author: "Goalhanger", FeedURL: "https://feeds.example.com/rih.xml"},
}

// podcastFixture is the TUI fixture with a fake searcher and a counted,
// working config save.
func podcastFixture(t *testing.T, fs *fakeSearcher) (*fixture, *Model, *int) {
	f := newFixture(t)
	saves := 0
	f.env.SaveCfg = func() error { saves++; return nil }
	f.env.Searcher = fs
	m := New(f.env)
	drive(t, m, m.Init())
	return f, m, &saves
}

func typeText(t *testing.T, m *Model, s string) {
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	drive(t, m, cmd)
}

func TestPodcastSearchAndSubscribe(t *testing.T) {
	fs := &fakeSearcher{shows: historyShows, gate: make(chan struct{})}
	f, m, saves := podcastFixture(t, fs)
	press(t, m, "o")
	if _, ok := m.top().(*podcasts); !ok {
		t.Fatalf("o on Home: %T", m.top())
	}
	if !strings.Contains(m.View(), "No podcasts yet") {
		t.Fatal(m.View())
	}
	press(t, m, "/")
	s, ok := m.top().(*podcastSearch)
	if !ok {
		t.Fatalf("/ on Podcasts: %T", m.top())
	}
	typeText(t, m, "history") // q, ? and the like are text in the box
	// enter starts the search in the background: the spinner shows while
	// it runs (the fake holds it until the gate opens)
	_, cmd := m.Update(key("enter"))
	if !s.searching || !strings.Contains(m.View(), "Searching for “history”") {
		t.Fatalf("no spinner while searching:\n%s", m.View())
	}
	close(fs.gate)
	drive(t, m, cmd)
	v := m.View()
	if s.searching || !strings.Contains(v, "Hardcore History") || !strings.Contains(v, "Dan Carlin") ||
		!strings.Contains(v, "The Rest Is History") || !strings.Contains(v, "sent to Apple") {
		t.Fatalf("results:\n%s", v)
	}
	if len(fs.terms) != 1 || fs.terms[0] != "history" {
		t.Fatalf("searched for %q", fs.terms)
	}
	// ↓ into the results, the second one, enter subscribes
	press(t, m, "down", "down", "enter")
	subs := f.env.Cfg.Podcasts.Subscriptions
	if len(subs) != 1 || subs[0].Title != "The Rest Is History" || subs[0].FeedURL != historyShows[1].FeedURL || *saves != 1 {
		t.Fatalf("subscriptions %+v, %d saves", subs, *saves)
	}
	if !strings.Contains(m.View(), "subscribed") || !strings.Contains(m.status, "Subscribed to The Rest Is History") {
		t.Fatalf("not marked subscribed:\n%s", m.View())
	}
	// again: already subscribed, nothing saved
	press(t, m, "enter")
	if len(f.env.Cfg.Podcasts.Subscriptions) != 1 || *saves != 1 || !strings.Contains(m.status, "Already") {
		t.Fatalf("subscribed twice: %+v", f.env.Cfg.Podcasts.Subscriptions)
	}
	// back on Podcasts, it's listed with its feed
	press(t, m, "esc")
	if v := m.View(); !strings.Contains(v, "The Rest Is History") || !strings.Contains(v, historyShows[1].FeedURL) {
		t.Fatalf("list:\n%s", v)
	}
}

func TestPodcastSearchErrorAndStaleResults(t *testing.T) {
	fs := &fakeSearcher{err: &podcast.HostError{URL: "https://itunes.apple.com/search", Status: 503}}
	_, m, _ := podcastFixture(t, fs)
	press(t, m, "o", "/")
	s := m.top().(*podcastSearch)
	typeText(t, m, "news")
	press(t, m, "enter")
	if v := m.View(); !strings.Contains(v, "Search failed") || !strings.Contains(v, "itunes.apple.com") || m.err != "" {
		t.Fatalf("error not inline:\n%s", v)
	}
	// a slow answer to an earlier search doesn't replace the latest
	fs.err, fs.shows = nil, historyShows
	press(t, m, "enter")
	if len(s.shows) != 2 {
		t.Fatalf("retry: %+v", s.shows)
	}
	m.Update(searchMsg{seq: s.seq - 1, err: errors.New("old")})
	if s.err != nil || len(s.shows) != 2 {
		t.Fatalf("stale answer used: %v %+v", s.err, s.shows)
	}
	// no results
	fs.shows = nil
	press(t, m, "enter")
	if !strings.Contains(m.View(), "No shows with a public feed") {
		t.Fatal(m.View())
	}
}

func TestPodcastAddByURL(t *testing.T) {
	pod := fakepod.New()
	t.Cleanup(pod.Close)
	pod.AddShow("cooking", "Cooking Hour", 3)
	f, m, saves := podcastFixture(t, &fakeSearcher{})
	press(t, m, "o", "a")
	if _, ok := m.top().(*podcastForm); !ok {
		t.Fatalf("a on Podcasts: %T", m.top())
	}
	typeText(t, m, "ftp://nope")
	press(t, m, "enter")
	if v := m.View(); !strings.Contains(v, "isn't a feed address") || len(f.env.Cfg.Podcasts.Subscriptions) != 0 {
		t.Fatalf("bad URL:\n%s", v)
	}
	m.top().(*podcastForm).input.SetValue(pod.FeedURL("cooking"))
	press(t, m, "enter")
	subs := f.env.Cfg.Podcasts.Subscriptions
	if len(subs) != 1 || subs[0].Title != "Cooking Hour" || subs[0].FeedURL != pod.FeedURL("cooking") || *saves != 1 {
		t.Fatalf("subscriptions %+v (%d saves) %s", subs, *saves, m.View())
	}
	if _, ok := m.top().(*podcasts); !ok || !strings.Contains(m.status, "Subscribed to Cooking Hour") {
		t.Fatalf("after adding: %T %q", m.top(), m.status)
	}
	// a feed that doesn't answer: inline error, nothing added
	press(t, m, "a")
	typeText(t, m, pod.URL+"/feeds/missing.xml")
	press(t, m, "enter")
	if v := m.View(); !strings.Contains(v, "couldn't read the feed") || len(f.env.Cfg.Podcasts.Subscriptions) != 1 {
		t.Fatalf("missing feed:\n%s", v)
	}
}

const testOPML = `<?xml version="1.0"?>
<opml version="2.0"><head><title>My shows</title></head><body>
<outline text="Cooking Hour" type="rss" xmlUrl="https://feeds.example.com/cooking.xml"/>
<outline text="Hardcore History" type="rss" xmlUrl="https://feeds.example.com/hh.xml"/>
</body></opml>`

func TestPodcastImportOPMLAndUnsubscribe(t *testing.T) {
	f, m, saves := podcastFixture(t, &fakeSearcher{})
	f.env.Cfg.Podcasts.Subscribe("Hardcore History", "https://feeds.example.com/hh.xml")
	dir := t.TempDir()
	opml := filepath.Join(dir, "shows.opml")
	os.WriteFile(opml, []byte(testOPML), 0o644)
	notOPML := filepath.Join(dir, "notes.txt")
	os.WriteFile(notOPML, []byte("hello"), 0o644)

	press(t, m, "o", "i")
	typeText(t, m, notOPML)
	press(t, m, "enter")
	if v := m.View(); !strings.Contains(v, "isn't an OPML") || *saves != 0 {
		t.Fatalf("not OPML:\n%s", v)
	}
	m.top().(*podcastForm).input.SetValue(opml)
	press(t, m, "enter")
	subs := f.env.Cfg.Podcasts.Subscriptions
	if len(subs) != 2 || *saves != 1 || !strings.Contains(m.status, "Imported 1 show") || !strings.Contains(m.status, "1 already subscribed") {
		t.Fatalf("import: %+v, %d saves, %q", subs, *saves, m.status)
	}
	// unsubscribe asks first: n keeps it, y removes it
	p := m.top().(*podcasts)
	press(t, m, "down", "d") // row 1: Hardcore History
	if !strings.Contains(m.View(), "Unsubscribe from Hardcore History?") {
		t.Fatal(m.View())
	}
	press(t, m, "n")
	if len(f.env.Cfg.Podcasts.Subscriptions) != 2 || *saves != 1 || p.confirm != -1 {
		t.Fatalf("n unsubscribed: %+v", f.env.Cfg.Podcasts.Subscriptions)
	}
	press(t, m, "d", "y")
	subs = f.env.Cfg.Podcasts.Subscriptions
	if len(subs) != 1 || subs[0].Title != "Cooking Hour" || *saves != 2 || !strings.Contains(m.status, "Unsubscribed from Hardcore History") {
		t.Fatalf("y: %+v %d %q", subs, *saves, m.status)
	}
}

func TestPodcastCacheTogglePersists(t *testing.T) {
	f := newFixture(t)
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	f.env.SaveCfg = func() error { return f.env.Cfg.SaveTo(cfgPath) }
	f.env.Searcher = &fakeSearcher{}
	m := New(f.env)
	drive(t, m, m.Init())
	press(t, m, "o", " ") // row 0 is the toggle
	if !f.env.Cfg.Podcasts.Cache {
		t.Fatal("cache not on")
	}
	got, err := config.LoadFrom(cfgPath)
	if err != nil || !got.Podcasts.Cache {
		t.Fatalf("not saved: %v %+v", err, got)
	}
	press(t, m, " ")
	if got, _ := config.LoadFrom(cfgPath); got.Podcasts.Cache {
		t.Fatal("off not saved")
	}
	press(t, m, "esc")
	if !strings.Contains(m.View(), "Podcasts: 0 shows") {
		t.Fatal(m.View())
	}
}

// settingsRow moves the Device settings cursor to the row with label (or,
// for a checklist row, whose value contains label).
func settingsRow(t *testing.T, m *Model, s *settings, label string) {
	t.Helper()
	for i, r := range s.rows(m) {
		if r.label == label || (r.label == "" && strings.Contains(r.value(), label)) {
			s.cursor = i
			return
		}
	}
	t.Fatalf("no row %q", label)
}

func TestDeviceSettingsPodcasts(t *testing.T) {
	f, m, _ := podcastFixture(t, &fakeSearcher{})
	f.env.Cfg.Podcasts.Subscribe("Cooking Hour", "https://feeds.example.com/cooking.xml")
	f.env.Cfg.Podcasts.Subscribe("Hardcore History", "https://feeds.example.com/hh.xml")
	press(t, m, "e")
	s, ok := m.top().(*settings)
	if !ok {
		t.Fatalf("e on Home: %T", m.top())
	}
	v := m.View()
	for _, want := range []string{"Podcasts", "every show", "Episodes to keep per show", "Remove played at sync"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q:\n%s", want, v)
		}
	}
	// chosen shows: the checklist of this computer's subscriptions
	settingsRow(t, m, s, "Shows")
	press(t, m, " ")
	if v := m.View(); !strings.Contains(v, "chosen shows") || !strings.Contains(v, "[ ] Hardcore History") {
		t.Fatalf("checklist:\n%s", v)
	}
	settingsRow(t, m, s, "Hardcore History")
	press(t, m, " ")
	// keep: 2 by default, ←/→ in steps of 1, 1 to 20
	settingsRow(t, m, s, "Episodes to keep per show")
	press(t, m, "l", "l", "l")
	settingsRow(t, m, s, "Remove played at sync")
	press(t, m, " ", "w")
	d, err := config.LoadDevice(f.card)
	if err != nil {
		t.Fatal(err)
	}
	p := d.Podcasts
	if !p.Enabled || p.Shows != "selected" || !slices.Equal(p.Selected, []string{"https://feeds.example.com/hh.xml"}) || p.Keep != 5 || p.RemovePlayed {
		t.Fatalf("device.yaml podcasts: %+v (%s)", p, m.err)
	}
	// limits
	settingsRow(t, m, s, "Episodes to keep per show")
	for range 30 {
		press(t, m, "l")
	}
	if s.dev.Podcasts.Keep != podcastMaxKeep {
		t.Fatalf("keep above the limit: %d", s.dev.Podcasts.Keep)
	}
	for range 30 {
		press(t, m, "h")
	}
	if s.dev.Podcasts.Keep != 1 {
		t.Fatalf("keep below 1: %d", s.dev.Podcasts.Keep)
	}
	// off hides the rest, and is saved
	settingsRow(t, m, s, "Podcasts")
	press(t, m, " ", "w")
	if strings.Contains(m.View(), "Episodes to keep") {
		t.Fatal("rows shown with podcasts off")
	}
	if d, _ := config.LoadDevice(f.card); d.Podcasts.Enabled || d.Podcasts.Keep != 1 {
		t.Fatalf("off not saved: %+v", d.Podcasts)
	}
}
