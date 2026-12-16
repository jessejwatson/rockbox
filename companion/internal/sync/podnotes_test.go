// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/podcast"
)

// B1-T59: show.txt and the episodes' notes sidecars.

const (
	nA5 = "Podcasts/Show A/2024-05-05 Episode 5.txt"
	nA4 = "Podcasts/Show A/2024-05-04 Episode 4.txt"
	nA6 = "Podcasts/Show A/2024-05-06 Episode 6.txt"
)

func (e *podEnv) read(p string) string {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.card, p))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

// age makes a file look written an hour ago, so a rewrite shows.
func (e *podEnv) age(p string) time.Time {
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(filepath.Join(e.card, p), old, old)
	return old
}

func (e *podEnv) mtime(p string) time.Time {
	fi, err := os.Stat(filepath.Join(e.card, p))
	if err != nil {
		e.t.Fatal(err)
	}
	return fi.ModTime().Truncate(time.Second)
}

func TestPodcastTextFiles(t *testing.T) {
	e := newPodEnv(t)
	e.pods.Describe("a", "<p>About <b>A</b>.</p><p>Weekly.</p>", map[string]string{
		"a-5": "<p>Five's notes &amp; links:</p><ul><li><a href=\"https://x.example\">One</a></li><li>Two</li></ul><p>12:34 A topic</p>",
	})
	_, r := e.mustSync()
	if r.Episodes != 4 {
		t.Fatalf("%+v", r)
	}
	if got, want := e.read(tA), "Show A\nShow A Host\n\nAbout A.\n\nWeekly.\n"; got != want {
		t.Fatalf("show.txt %q, want %q", got, want)
	}
	if got, want := e.read(tB), "Show B\nShow B Host\n"; got != want { // no description
		t.Fatalf("show.txt without a description %q, want %q", got, want)
	}
	if got, want := e.read(nA5), "Episode 5\n2024-05-05 · 1 h 2 min\n\nFive's notes & links:\n\n• One\n• Two\n\n12:34 A topic\n"; got != want {
		t.Fatalf("notes %q, want %q", got, want)
	}
	if e.exists(nA4) { // no notes: no file
		t.Fatal("notes written for an episode without any")
	}
	st := e.state()
	k5 := podcast.Key(e.pods.FeedURL("a"), "a-5")
	if st.Podcasts[k5].Notes != nA5 || st.Podcasts[k5].NotesSum == "" || st.PodcastText["Podcasts/Show A"].Path != tA ||
		len(st.PodcastText) != 2 {
		t.Fatalf("state: %+v %+v", st.Podcasts[k5], st.PodcastText)
	}

	// unchanged: not rewritten
	tOld, nOld := e.age(tA), e.age(nA5)
	e.mustSync()
	if !e.mtime(tA).Equal(tOld) || !e.mtime(nA5).Equal(nOld) {
		t.Fatal("unchanged text files rewritten")
	}

	// changed: rewritten; deleted from the card: written again
	e.pods.Describe("a", "<p>About A, now daily.</p>", map[string]string{"a-5": "<p>Corrected.</p>"})
	os.Remove(filepath.Join(e.card, tB))
	e.mustSync()
	if got := e.read(tA); !strings.HasSuffix(got, "\n\nAbout A, now daily.\n") {
		t.Fatalf("show.txt not updated: %q", got)
	}
	if got := e.read(nA5); !strings.HasSuffix(got, "\n\nCorrected.\n") {
		t.Fatalf("notes not updated: %q", got)
	}
	if !e.exists(tB) {
		t.Fatal("a show.txt deleted from the card wasn't written again")
	}

	// the notes gone from the feed: the file goes
	e.pods.Describe("a", "<p>About A, now daily.</p>", map[string]string{"a-5": ""})
	e.mustSync()
	if e.exists(nA5) || e.state().Podcasts[k5].Notes != "" {
		t.Fatal("notes the feed dropped are still on the card")
	}

	// a file Quaver didn't write is never replaced
	os.WriteFile(filepath.Join(e.card, nA4), []byte("mine"), 0o644)
	e.pods.Describe("a", "<p>About A, now daily.</p>", map[string]string{"a-4": "<p>Four.</p>", "a-5": "<p>Five.</p>"})
	e.mustSync()
	if got := e.read(nA4); got != "mine" {
		t.Fatalf("the user's file was replaced: %q", got)
	}
	if !e.exists(nA5) {
		t.Fatal("notes not written again")
	}

	// removed with their episode: a new one pushes 5 out after 4
	e.pods.Publish("a")
	e.pods.Publish("a")
	e.pods.Describe("a", "<p>About A, now daily.</p>", map[string]string{"a-6": "<p>Six.</p>"})
	e.mustSync()
	if e.exists(nA5) || !e.exists(nA6) {
		t.Fatalf("notes not removed with their episode: %v", e.podFiles())
	}
	if got := e.read(nA4); got != "mine" { // not Quaver's: stays
		t.Fatalf("the user's file: %q", got)
	}

	// removed with their show
	e.dev.Podcasts.Enabled = false
	e.save()
	e.mustSync()
	if e.exists(tA) || e.exists(tB) || e.exists(nA6) || e.exists("Podcasts/Show B") {
		t.Fatalf("text files left after their show: %v", e.podFiles())
	}
	if st := e.state(); len(st.PodcastText) != 0 {
		t.Fatalf("state: %+v", st.PodcastText)
	}
}

// A feed that fails this time: its show's files stay as they are.
func TestPodcastTextFeedFails(t *testing.T) {
	e := newPodEnv(t)
	e.pods.Describe("a", "<p>About A.</p>", map[string]string{"a-5": "<p>Five.</p>"})
	e.mustSync()
	e.pods.FeedStatus["a"] = 500
	e.mustSync()
	if !e.exists(tA) || !e.exists(nA5) {
		t.Fatalf("a failed feed's text files went: %v", e.podFiles())
	}
}

// A long episode name (B1-T49's byte limits): the sidecar has the
// episode's name, and fits too.
func TestPodcastNotesLongName(t *testing.T) {
	e := newPodEnv(t)
	sh := e.pods.AddShow("c", strings.Repeat("Ünïcödé Show ", 6), 1)
	sh.Episodes[0].Title = strings.Repeat("A very long episode title with ümlauts ", 12)
	e.pods.Describe("c", "", map[string]string{"c-1": "<p>Notes.</p>"})
	e.subs = append(e.subs, config.Subscription{Title: sh.Title, FeedURL: e.pods.FeedURL("c")})
	e.mustSync()
	var ep, notes string
	for _, st := range e.state().Podcasts {
		if strings.Contains(st.FeedURL, "/c.xml") {
			ep, notes = st.Path, st.Notes
		}
	}
	if ep == "" || notes == "" {
		t.Fatalf("episode %q notes %q", ep, notes)
	}
	if notes != strings.TrimSuffix(ep, path.Ext(ep))+".txt" || len(notes) > MaxPath || !e.exists(notes) {
		t.Fatalf("notes %q (%d bytes, max %d) for %q", notes, len(notes), MaxPath, ep)
	}
}

func TestNotesPath(t *testing.T) {
	if got := NotesPath("Podcasts/S/2024-05-05 Ep.m4a"); got != "Podcasts/S/2024-05-05 Ep.txt" {
		t.Fatal(got)
	}
	if got := NotesPath("Podcasts/S/" + strings.Repeat("x", MaxPath) + ".mp3"); got != "" {
		t.Fatal("a sidecar over MaxPath")
	}
}
