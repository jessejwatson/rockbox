// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/podcast/fakepod"
)

func TestCacheRefreshWantsAndTrim(t *testing.T) {
	s := fakepod.New()
	defer s.Close()
	s.AddShow("a", "A", 5)
	s.AddShow("b", "B", 3)
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	c := &Cache{Dir: t.TempDir(), Now: func() time.Time { return now }}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	subs := []config.Subscription{{Title: "A", FeedURL: s.FeedURL("a")}, {Title: "B", FeedURL: s.FeedURL("b")}}
	key := func(guid string) string { return Key(s.FeedURL(guid[:1]), guid) }

	// no card known yet: nothing to download
	r, err := c.Refresh(context.Background(), nil, subs, log)
	if err != nil || r.Feeds != 2 || r.Downloaded != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	// a card that takes only A, keeps 3, has a-5 and finished a-4
	dp := config.DevicePodcasts{Enabled: true, Shows: "selected", Selected: []string{s.FeedURL("a")}, Keep: 3, RemovePlayed: true}
	c.RecordCard("card1", CardWants{Podcasts: dp, Have: []string{key("a-5")}, Played: []string{key("a-4")}})
	r, err = c.Refresh(context.Background(), nil, subs, log)
	if err != nil || r.Downloaded != 1 || !c.Has(key("a-3")) || c.Has(key("a-4")) || c.Has(key("b-3")) {
		t.Fatalf("%+v %v", r, err)
	}
	// a second card takes everything, newest 2 (it has nothing)
	c.RecordCard("card2", CardWants{Podcasts: config.DevicePodcasts{Enabled: true, Shows: "all", Keep: 2}})
	if r, _ = c.Refresh(context.Background(), nil, subs, log); r.Downloaded != 4 { // a-5, a-4, b-3, b-2
		t.Fatalf("%+v", r)
	}
	// card2 synced them: only card1's a-3 is still wanted
	c.RecordCard("card2", CardWants{Podcasts: config.DevicePodcasts{Enabled: true, Shows: "all", Keep: 2},
		Have: []string{key("a-5"), key("a-4"), key("b-3"), key("b-2")}})
	if n, err := c.Trim(false); err != nil || n != 4 || !c.Has(key("a-3")) {
		t.Fatal(n, err)
	}
	// a card not seen for CardsFor is forgotten
	now = now.Add(CardsFor + time.Hour)
	c.RecordCard("card2", CardWants{Podcasts: config.DevicePodcasts{Enabled: true, Shows: "all", Keep: 2},
		Have: []string{key("a-5"), key("a-4"), key("b-3"), key("b-2")}})
	if n, _ := c.Trim(false); n != 1 || c.Has(key("a-3")) {
		t.Fatal(n)
	}
	// a host that fails: logged and skipped, no part files left
	s.EpisodeStatus["a"] = 500
	s.Publish("a")
	if r, _ = c.Refresh(context.Background(), nil, subs, log); r.Failed != 1 || r.Downloaded != 0 {
		t.Fatalf("%+v", r)
	}
	if m, _ := filepath.Glob(filepath.Join(c.Dir, "*.part")); len(m) != 0 {
		t.Fatal("part files left", m)
	}
	// all: empties it
	delete(s.EpisodeStatus, "a")
	c.Refresh(context.Background(), nil, subs, log)
	if n, _ := c.Trim(true); n != 1 {
		t.Fatal(n)
	}
	if m, _ := filepath.Glob(filepath.Join(c.Dir, "*.mp3")); len(m) != 0 {
		t.Fatal(m)
	}
}

// The agent never writes or deletes an episode a sync is copying.
func TestCacheLocks(t *testing.T) {
	s := fakepod.New()
	defer s.Close()
	s.AddShow("a", "A", 2)
	c := &Cache{Dir: t.TempDir()}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	subs := []config.Subscription{{Title: "A", FeedURL: s.FeedURL("a")}}
	c.RecordCard("card", CardWants{Podcasts: config.DevicePodcasts{Enabled: true, Shows: "all", Keep: 1}})
	if r, _ := c.Refresh(context.Background(), nil, subs, log); r.Downloaded != 1 {
		t.Fatalf("%+v", r)
	}
	k5 := Key(s.FeedURL("a"), "a-2")
	p, release, ok := c.Open(k5)
	if !ok {
		t.Fatal("not cached")
	}
	before, _ := os.ReadFile(p)
	// while it's being copied: not trimmed, not downloaded again
	c.RecordCard("card", CardWants{Podcasts: config.DevicePodcasts{Enabled: true, Shows: "all", Keep: 1}, Have: []string{k5}})
	if n, _ := c.Trim(false); n != 0 {
		t.Fatal("trimmed while open")
	}
	if _, err := c.Download(context.Background(), nil, s.FeedURL("a"), Episode{GUID: "a-2", URL: s.URL + "/ep/a/a-2.mp3"}); err != errBusy {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Fatal("changed while open")
	}
	// and the agent's download in progress: a sync doesn't open it
	release()
	rel, err := c.lock(k5, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := c.Open(k5); ok {
		t.Fatal("opened while the agent writes it")
	}
	rel()
	if n, _ := c.Trim(false); n != 1 {
		t.Fatal("not trimmed once released")
	}
}
