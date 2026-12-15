// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/podcast"
)

// quickRetries makes podcast retries and cache waits instant for a test.
func quickRetries(t *testing.T) {
	w, p := podcast.RetryWait, podcast.BusyPoll
	podcast.RetryWait, podcast.BusyPoll = func(int) time.Duration { return 0 }, 5*time.Millisecond
	t.Cleanup(func() { podcast.RetryWait, podcast.BusyPoll = w, p })
}

// B1-T46: an episode host that drops the connection partway (Megaphone's
// CDN, "unexpected EOF") doesn't fail the episode: the download resumes.
// One that keeps dropping says so, not "can't reach … check your
// internet".
func TestPodcastDroppedConnection(t *testing.T) {
	quickRetries(t)
	e := newPodEnv(t)
	e.pods.Drops["a"] = 2
	_, r := e.mustSync()
	if r.Failed != 0 || r.Episodes != 4 || len(r.Problems) != 0 {
		t.Fatalf("%+v %+v", r, r.Problems)
	}
	// a new show whose host keeps dropping
	e.pods.AddShow("c", "Show C", 1)
	e.pods.Drops["c"] = 1000
	e.subs = append(e.subs, config.Subscription{Title: "Show C", FeedURL: e.pods.FeedURL("c")})
	_, r = e.mustSync()
	if r.Failed != 1 || len(r.Problems) != 1 {
		t.Fatalf("%+v %+v", r, r.Problems)
	}
	p := r.Problems[0]
	if p.Cause != CauseFeed || !strings.Contains(p.Message, "dropped partway") || strings.Contains(p.Message, "can't reach") ||
		strings.Contains(p.Next, "internet connection") || !strings.Contains(p.Detail, "unexpected EOF") {
		t.Fatalf("%+v", p)
	}
}

// B1-T46: with the cache on, a sync wanting an episode the agent is
// downloading just now waits for it and copies it, rather than downloading
// it at the same time (the user's sync and agent did, and the host dropped
// both).
func TestPodcastSyncWaitsForAgentsDownload(t *testing.T) {
	quickRetries(t)
	e := newPodEnv(t)
	e.cache = &podcast.Cache{Dir: t.TempDir()}
	f, err := podcast.Fetch(context.Background(), nil, e.pods.FeedURL("a"))
	if err != nil {
		t.Fatal(err)
	}
	ep := f.Newest(1)[0]
	path := "/ep/a/" + ep.GUID + ".mp3"
	inFlight, release := make(chan bool), make(chan bool)
	var hold gosync.Once // the first download of it (the agent's) waits
	e.pods.OnEpisode = func(p string) {
		if p == path {
			hold.Do(func() { inFlight <- true; <-release })
		}
	}
	agentDone := make(chan error)
	go func() { // the agent's cache check, downloading the newest of a
		_, err := e.cache.Download(context.Background(), nil, e.pods.FeedURL("a"), ep)
		agentDone <- err
	}()
	<-inFlight
	syncDone := make(chan *Result)
	go func() {
		_, r, err := e.sync(context.Background())
		if err != nil {
			t.Error(err)
		}
		syncDone <- r
	}()
	time.Sleep(100 * time.Millisecond) // the sync reaches the episode and waits
	select {
	case r := <-syncDone:
		t.Fatalf("the sync didn't wait for the agent: %+v", r)
	default:
	}
	release <- true
	if err := <-agentDone; err != nil {
		t.Fatal(err)
	}
	r := <-syncDone
	if r == nil || r.Failed != 0 || r.Episodes != 4 {
		t.Fatalf("%+v", r)
	}
	if n := e.pods.HitCount(path); n != 1 {
		t.Fatalf("downloaded %d times", n)
	}
}

// B1-T46: " | " in a title leaves one space in the file name, not two.
func TestEpisodePathCollapsesSpaces(t *testing.T) {
	e := podcast.Episode{Title: "Maximize Health | Dr. Daniel Lieberman", URL: "https://x/1.mp3", Type: "audio/mpeg",
		Published: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)}
	if got := EpisodePath("Huberman Lab", e); got != "Podcasts/Huberman Lab/2026-12-14 Maximize Health Dr. Daniel Lieberman.mp3" {
		t.Fatal(got)
	}
}
