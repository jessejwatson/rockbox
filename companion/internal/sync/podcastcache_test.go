// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	gosync "sync"
	"testing"
	"time"

	"quaver/internal/agent"
	"quaver/internal/config"
	"quaver/internal/podcast"
)

// clock is a fake clock the test moves.
type clock struct {
	mu gosync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// B1-T42: with podcasts.cache on, the agent pre-downloads what the card
// will want (at its start and hourly), the sync copies it without the
// network, and the cache is trimmed; with it off, nothing is cached and
// the tip shows.
func TestPodcastCacheAgentAndSync(t *testing.T) {
	e := newPodEnv(t)
	clk := &clock{t: time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)}
	e.cache = &podcast.Cache{Dir: t.TempDir(), Now: clk.Now}
	cacheOn := true
	var mu gosync.Mutex
	checks := 0
	check := &PodcastCacheCheck{Cache: e.cache, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: func() (*config.Config, error) {
			cfg := config.Defaults()
			cfg.Podcasts = config.Podcasts{Subscriptions: e.subs, Cache: cacheOn}
			return cfg, nil
		}}

	// the first sync with the cache on: nothing cached yet, so it
	// downloads; no tip (the cache is on); the card is recorded
	_, r := e.mustSync()
	if r.Episodes != 4 || r.Tip != "" {
		t.Fatalf("%+v", r)
	}
	if len(e.cache.Wanted()) != 0 {
		t.Fatal(e.cache.Wanted())
	}

	// a new episode; the agent starts and checks at once
	e.pods.Publish("a")
	var seen [][]string
	a := &agent.Agent{Roots: func() []string { return []string{filepath.Dir(e.card)} }, Interval: 5 * time.Millisecond,
		Settle: time.Hour, Now: clk.Now, Sync: func(context.Context, string) bool { return false },
		Podcasts: func(ctx context.Context, mounts []string) {
			check.Run(ctx, mounts)
			mu.Lock()
			checks++
			seen = append(seen, mounts)
			mu.Unlock()
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)
	nChecks := func() int { mu.Lock(); defer mu.Unlock(); return checks }
	waitUntil(t, func() bool { return nChecks() >= 1 })
	k6 := podcast.Key(e.pods.FeedURL("a"), "a-6")
	if !e.cache.Has(k6) || e.pods.HitCount("/ep/a/a-6.mp3") != 1 || len(seen[0]) != 1 || seen[0][0] != e.card {
		t.Fatalf("not pre-downloaded: %v %v", e.cache.Wanted(), seen)
	}
	// not again within the hour
	time.Sleep(50 * time.Millisecond)
	if nChecks() != 1 {
		t.Fatal("checked again within the hour")
	}

	// the sync copies it from the cache, without the network, and the
	// cache is trimmed (the card has it now)
	_, r = e.mustSync()
	if r.Episodes != 1 || r.Tip != "" || e.pods.HitCount("/ep/a/a-6.mp3") != 1 || !e.exists("Podcasts/Show A/2024-05-06 Episode 6.mp3") {
		t.Fatalf("%+v hits %d", r, e.pods.HitCount("/ep/a/a-6.mp3"))
	}
	if e.cache.Has(k6) {
		t.Fatal("not trimmed after the sync")
	}

	// an hour later the agent checks again and fetches the next one
	e.pods.Publish("b")
	clk.add(time.Hour)
	waitUntil(t, func() bool { return nChecks() >= 2 })
	if !e.cache.Has(podcast.Key(e.pods.FeedURL("b"), "b-4")) {
		t.Fatal("hourly check didn't download")
	}

	// cache off: the next check empties it, the sync downloads with the tip
	cacheOn = false
	e.cache = nil
	clk.add(time.Hour)
	waitUntil(t, func() bool { return nChecks() >= 3 })
	if m, _ := filepath.Glob(filepath.Join(check.Cache.Dir, "*.mp3")); len(m) != 0 {
		t.Fatal("cache not emptied", m)
	}
	_, r = e.mustSync()
	if r.Episodes != 1 || r.Tip != CacheTip || e.pods.HitCount("/ep/b/b-4.mp3") != 2 {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(check.Cache.Dir, "index.json")); err != nil {
		t.Fatal(err)
	}
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(2 * time.Millisecond)
	}
}
