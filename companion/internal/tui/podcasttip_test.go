// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"quaver/internal/podcast/fakepod"
	qsync "quaver/internal/sync"
)

// podcastSyncFixture subscribes the fixture to a fake show (B1-T44), and
// the syncs read the subscriptions as cmd/quaver does.
func podcastSyncFixture(t *testing.T) *fixture {
	f := newFixture(t)
	pod := fakepod.New()
	t.Cleanup(pod.Close)
	pod.AddShow("cooking", "Cooking Hour", 3)
	f.env.Cfg.Podcasts.Subscribe("Cooking Hour", pod.FeedURL("cooking"))
	f.env.Deps.Podcasts = qsync.PodcastsFromConfig(f.env.Cfg)
	return f
}

func TestSyncDoneShowsCacheTip(t *testing.T) {
	f := podcastSyncFixture(t)
	m := New(f.env)
	ss := openSync(t, m)
	if ss.stage != "confirm" {
		t.Fatalf("stage %q %v\n%s", ss.stage, ss.err, m.View())
	}
	press(t, m, "enter")
	if ss.stage != "done" || ss.err != nil || ss.result == nil {
		t.Fatalf("sync: %q %v %+v", ss.stage, ss.err, ss.result)
	}
	if ss.result.Episodes == 0 || ss.result.Tip != qsync.CacheTip {
		t.Fatalf("no episodes downloaded: %+v", ss.result)
	}
	v := m.View()
	if strings.Count(v, "podcasts.cache true") != 1 {
		t.Fatalf("the tip once:\n%s", v)
	}
	// sync again: nothing to download, so no tip (with nothing to do there's
	// no plan to confirm)
	press(t, m, "esc", "enter")
	ss = m.top().(*syncScreen)
	if ss.stage == "confirm" {
		press(t, m, "enter")
	}
	if ss.stage != "done" || ss.result == nil || ss.result.Tip != "" {
		t.Fatalf("second sync: %q %+v", ss.stage, ss.result)
	}
	if v := m.View(); strings.Contains(v, "podcasts.cache") {
		t.Fatalf("tip without downloads:\n%s", v)
	}
}

func TestSyncDoneNoTipWithoutPodcasts(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	openSync(t, m)
	press(t, m, "enter")
	if v := m.View(); !strings.Contains(v, "Done") || strings.Contains(v, "podcasts.cache") {
		t.Fatal(v)
	}
}

func TestWatchedSyncShowsCacheTip(t *testing.T) {
	WatchEvery = 5 * time.Millisecond
	f := podcastSyncFixture(t)
	release := make(chan bool)
	f.srv.OnFile = func(string) bool { return <-release }
	bg, err := qsync.Open(context.Background(), f.card, f.srv.Client(), f.env.Deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := bg.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	done := make(chan *qsync.Result)
	go func() {
		r, err := bg.Execute(context.Background())
		bg.Finish(false, r, err)
		bg.Close()
		done <- r
	}()
	feed := make(chan bool)
	go func() { // the songs' downloads, once the TUI is watching
		<-feed
		for {
			select {
			case release <- true:
			case <-time.After(2 * time.Second):
				return
			}
		}
	}()
	defer func() {
		select {
		case feed <- true:
		default:
		}
	}()
	m := New(f.env)
	ss := openSync(t, m)
	if ss.stage != "watching" {
		t.Fatalf("stage %q, want watching\n%s", ss.stage, m.View())
	}
	feed <- true
	r := <-done
	pollUntil(t, m, ss, func() bool { return ss.stage == "done" })
	if !ss.watched || ss.result == nil || r.Tip != qsync.CacheTip || ss.result.Tip != r.Tip {
		t.Fatalf("watched result %+v (sync's %+v)", ss.result, r)
	}
	if v := m.View(); strings.Count(v, "podcasts.cache true") != 1 {
		t.Fatalf("the tip once:\n%s", v)
	}
}

func TestPreparingShowsPodcastBeingRead(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	ss := newSyncScreen(m, f.card)
	ss.st = qsync.Status{Stage: qsync.StagePreparing,
		Event: qsync.Event{Phase: "podcasts", File: "Cooking Hour", Done: 1, Total: 3}}
	var b strings.Builder
	ss.render(&b, 100)
	if v := b.String(); !strings.Contains(v, "reading podcast feeds: Cooking Hour (2 of 3)") || strings.Contains(v, "(podcasts)") {
		t.Fatal(v)
	}
	// the other phases as before
	ss.st.Event = qsync.Event{Phase: "upload"}
	b.Reset()
	ss.render(&b, 100)
	if !strings.Contains(b.String(), "Preparing (upload)…") {
		t.Fatal(b.String())
	}
}
