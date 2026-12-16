// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"quaver/internal/art"
	"quaver/internal/config"
	"quaver/internal/podcast"
	"quaver/internal/podcast/fakepod"
)

// podEnv is a sync env with a fake podcast world: show A (5 episodes) and
// B (3), both subscribed.
type podEnv struct {
	*env
	pods   *fakepod.Server
	subs   []config.Subscription
	source EpisodeSource
	cache  *podcast.Cache    // podcasts.cache on (B1-T42)
	marks  map[string]string // the player's podcasts.state lines by path
}

func newPodEnv(t *testing.T) *podEnv {
	e := newEnv(t)
	p := fakepod.New()
	t.Cleanup(p.Close)
	p.AddShow("a", "Show A", 5)
	p.AddShow("b", "Show B", 3)
	pe := &podEnv{env: e, pods: p, marks: map[string]string{}, subs: []config.Subscription{{Title: "Show A", FeedURL: p.FeedURL("a")}, {Title: "Show B", FeedURL: p.FeedURL("b")}}}
	return pe
}

// deps reads e.subs at each plan, as PodcastsFromConfig does.
func (e *podEnv) deps() *PodcastDeps {
	return &PodcastDeps{Subscriptions: func() ([]config.Subscription, error) { return e.subs, nil }, Source: e.source,
		Cache: func() *podcast.Cache { return e.cache }}
}

func (e *podEnv) sync(ctx context.Context) (*Session, *Result, error) {
	d := e.env.deps()
	d.Podcasts = e.deps()
	s, err := Open(ctx, e.card, e.srv.Client(), d, false)
	if err != nil {
		return nil, nil, err
	}
	defer s.Close()
	if err := s.Prepare(ctx); err != nil {
		return s, nil, err
	}
	r, err := s.Execute(ctx)
	return s, r, err
}

func (e *podEnv) mustSync() (*Session, *Result) {
	e.t.Helper()
	s, r, err := e.sync(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	return s, r
}

// podFiles lists the files under Podcasts/.
func (e *podEnv) podFiles() []string {
	var out []string
	filepath.Walk(filepath.Join(e.card, "Podcasts"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			r, _ := filepath.Rel(e.card, p)
			out = append(out, filepath.ToSlash(r))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// mark writes the player's line for an episode (as the firmware does).
func (e *podEnv) mark(p string, pos, length int64, played bool) {
	pl := 0
	if played {
		pl = 1
	}
	e.marks[p] = fmt.Sprintf("/%s\t%d\t%d\t%d\n", p, pos, length, pl)
	keys := make([]string, 0, len(e.marks))
	for k := range e.marks {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	text := "# written by the player\n"
	for _, k := range keys {
		text += e.marks[k]
	}
	os.MkdirAll(filepath.Join(e.card, ".quaver"), 0o755)
	if err := os.WriteFile(podcast.StatePath(e.card), []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *podEnv) markPlayed(paths ...string) {
	for _, p := range paths {
		e.mark(p, 3723000, 3723000, true)
	}
}

const (
	pA4 = "Podcasts/Show A/2024-05-04 Episode 4.mp3"
	pA5 = "Podcasts/Show A/2024-05-05 Episode 5.mp3"
	pA3 = "Podcasts/Show A/2024-05-03 Episode 3.mp3"
	pB2 = "Podcasts/Show B/2024-05-02 Episode 2.mp3"
	pB3 = "Podcasts/Show B/2024-05-03 Episode 3.mp3"
	cA  = "Podcasts/Show A/cover.jpg"
	cB  = "Podcasts/Show B/cover.jpg"
	tA  = "Podcasts/Show A/show.txt" // B1-T59
	tB  = "Podcasts/Show B/show.txt"
)

func eq(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }

func TestPodcastsNewestKeepAndCovers(t *testing.T) {
	e := newPodEnv(t)
	// files Quaver didn't put there: never touched
	os.MkdirAll(filepath.Join(e.card, "Podcasts", "Show A"), 0o755)
	os.MkdirAll(filepath.Join(e.card, "Podcasts", "Mine"), 0o755)
	os.WriteFile(filepath.Join(e.card, "Podcasts", "Show A", "notes.txt"), []byte("mine"), 0o644)
	os.WriteFile(filepath.Join(e.card, "Podcasts", "Mine", "x.mp3"), []byte("mine"), 0o644)

	s, r := e.mustSync()
	if r.Episodes != 4 || r.Failed != 0 || r.Tip != CacheTip {
		t.Fatalf("%+v", r)
	}
	want := []string{"Podcasts/Mine/x.mp3", pA4, pA5, cA, "Podcasts/Show A/notes.txt", tA, pB2, pB3, cB, tB}
	if got := e.podFiles(); !eq(got, want) {
		t.Fatalf("files:\n%s", strings.Join(got, "\n"))
	}
	b, _ := os.ReadFile(filepath.Join(e.card, pA5))
	if !strings.HasPrefix(string(b), "a episode 5 audio") {
		t.Fatalf("content %q", b[:20])
	}
	cover, _ := os.ReadFile(filepath.Join(e.card, cA))
	if len(cover) == 0 || art.IsProgressive(cover) {
		t.Fatal("cover.jpg")
	}
	if in := s.Plan.Info(s.RemovePath, nil); in.Episodes != 4 || in.EpisodesAdd != 4 || in.Sources["podcast"] != 4 ||
		!strings.Contains(in.Summary(), "Podcasts: 4 episodes   Add: 4   Remove: 0") {
		t.Fatalf("%+v\n%s", in, in.Summary())
	}
	if !strings.Contains(r.String(), "podcast episodes added 4, removed 0") {
		t.Fatal(r.String())
	}
	st := e.state()
	if len(st.Podcasts) != 4 || st.Podcasts[podcast.Key(e.pods.FeedURL("a"), "a-5")].Path != pA5 || len(st.PodcastArt) != 2 {
		t.Fatalf("%+v", st.Podcasts)
	}

	// nothing new: nothing downloaded, no tip
	hits := e.pods.HitCount("/ep/a/a-5.mp3")
	_, r = e.mustSync()
	if r.Episodes != 0 || r.EpisodesRemoved != 0 || r.Tip != "" || e.pods.HitCount("/ep/a/a-5.mp3") != hits {
		t.Fatalf("%+v", r)
	}

	// a new episode: the oldest of A's two goes
	e.pods.Publish("a")
	_, r = e.mustSync()
	if r.Episodes != 1 || r.EpisodesRemoved != 1 || e.exists(pA4) || !e.exists("Podcasts/Show A/2024-05-06 Episode 6.mp3") {
		t.Fatalf("%+v %v", r, e.podFiles())
	}

	// keep 1
	e.dev.Podcasts.Keep = 1
	e.save()
	_, r = e.mustSync()
	if want := []string{"Podcasts/Mine/x.mp3", "Podcasts/Show A/2024-05-06 Episode 6.mp3", cA, "Podcasts/Show A/notes.txt", tA, pB3, cB, tB}; !eq(e.podFiles(), want) {
		t.Fatalf("keep 1: %v", e.podFiles())
	}

	// selected: B only. A's episodes and cover go; its folder stays (notes.txt)
	e.dev.Podcasts.Shows, e.dev.Podcasts.Selected = "selected", []string{e.pods.FeedURL("b")}
	e.save()
	e.mustSync()
	if want := []string{"Podcasts/Mine/x.mp3", "Podcasts/Show A/notes.txt", pB3, cB, tB}; !eq(e.podFiles(), want) {
		t.Fatalf("selected: %v", e.podFiles())
	}

	// off: every episode Quaver put there goes, and the empty show folder
	e.dev.Podcasts.Enabled = false
	e.save()
	_, r = e.mustSync()
	if want := []string{"Podcasts/Mine/x.mp3", "Podcasts/Show A/notes.txt"}; !eq(e.podFiles(), want) || r.EpisodesRemoved != 1 {
		t.Fatalf("off: %v %+v", e.podFiles(), r)
	}
	if e.exists("Podcasts/Show B") {
		t.Fatal("empty show folder left")
	}
	if len(e.state().Podcasts) != 0 {
		t.Fatal("state")
	}
}

func TestPodcastsRemovePlayed(t *testing.T) {
	e := newPodEnv(t)
	e.mustSync()
	// the player: B's newest played, A's newest part-way
	e.markPlayed(pB3)
	e.mark(pA5, 60000, 3723000, false)
	before, _ := os.ReadFile(podcast.StatePath(e.card))

	_, r := e.mustSync()
	if e.exists(pB3) || !e.exists(pB2) || !e.exists(pA5) || r.EpisodesRemoved != 1 || r.Episodes != 0 {
		t.Fatalf("%+v %v", r, e.podFiles())
	}
	// the companion only reads the player's file
	if after, _ := os.ReadFile(podcast.StatePath(e.card)); string(after) != string(before) {
		t.Fatalf("podcasts.state changed:\n%s", after)
	}
	// and it isn't downloaded again while the feed lists it
	_, r = e.mustSync()
	if e.exists(pB3) || r.Episodes != 0 {
		t.Fatalf("downloaded again: %+v", r)
	}

	// remove_played off: a played episode stays until it's no longer among the newest
	e.dev.Podcasts.RemovePlayed = false
	e.save()
	e.markPlayed(pA5)
	_, r = e.mustSync()
	if !e.exists(pA5) || r.EpisodesRemoved != 0 {
		t.Fatalf("%+v %v", r, e.podFiles())
	}
	e.pods.Publish("a")
	e.pods.Publish("a")
	e.mustSync()
	if e.exists(pA5) {
		t.Fatal("played episode no longer among the newest 2 kept")
	}
}

func TestPodcastFeedAndHostFailures(t *testing.T) {
	e := newPodEnv(t)
	e.mustSync()
	// A's feed fails: a warning, A is skipped (its episodes stay), B carries on
	e.pods.FeedStatus["a"] = 500
	e.pods.Publish("b")
	_, r, err := e.sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Warnings) != 1 || r.Warnings[0].Cause != CauseFeed || !strings.Contains(r.Warnings[0].Summary(), "Podcast host problem: couldn't read the feed of Show A") ||
		!e.exists(pA4) || !e.exists(pA5) || !e.exists("Podcasts/Show B/2024-05-04 Episode 4.mp3") || e.exists(pB2) {
		t.Fatalf("%+v %v", r, e.podFiles())
	}
	t.Log(r.Warnings[0].Summary())

	// B's episode host fails: the episode fails with the host's problem, the sync finishes
	delete(e.pods.FeedStatus, "a")
	e.pods.EpisodeStatus["b"] = 503
	e.pods.Publish("b")
	_, r, err = e.sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := r.Problem()
	if r.Failed != 1 || p == nil || p.Cause != CauseFeed || !strings.Contains(p.Summary(), "returned an error (HTTP 503)") || !strings.Contains(p.Summary(), ". 1 episode failed, first Podcasts/Show B/") {
		t.Fatalf("%+v %+v", r, p)
	}
	t.Log(p.Summary())
}

// countingSource is a computer-side source (as B1-T42's cache will be):
// it copies from the host itself but says it didn't download.
type countingSource struct {
	n     atomic.Int64 // Fetch runs on several workers at once
	inner HostSource
}

func (c *countingSource) Fetch(ctx context.Context, ep EpisodeRef, dst string) (int64, bool, error) {
	c.n.Add(1)
	n, _, err := c.inner.Fetch(ctx, ep, dst)
	return n, false, err
}

func TestPodcastSource(t *testing.T) {
	e := newPodEnv(t)
	src := &countingSource{}
	e.source = src
	_, r := e.mustSync()
	if r.Episodes != 4 || src.n.Load() != 4 || r.Tip != "" {
		t.Fatalf("%+v %d", r, src.n.Load())
	}
}

func TestPodcastResumeAndForeignFiles(t *testing.T) {
	e := newPodEnv(t)
	// a user's own file where an episode would go: never replaced
	os.MkdirAll(filepath.Join(e.card, "Podcasts", "Show B"), 0o755)
	os.WriteFile(filepath.Join(e.card, pB3), []byte("mine"), 0o644)
	// a stopped sync renamed A's newest into place but didn't record it
	f, err := podcast.Fetch(context.Background(), nil, e.pods.FeedURL("a"))
	if err != nil {
		t.Fatal(err)
	}
	ep := f.Newest(1)[0]
	os.MkdirAll(filepath.Join(e.card, "Podcasts", "Show A"), 0o755)
	if _, err := podcast.DownloadTo(context.Background(), nil, ep.URL, filepath.Join(e.card, pA5)); err != nil {
		t.Fatal(err)
	}
	hits := e.pods.HitCount("/ep/a/a-5.mp3")
	_, r := e.mustSync()
	if b, _ := os.ReadFile(filepath.Join(e.card, pB3)); string(b) != "mine" {
		t.Fatal("the user's file was replaced")
	}
	st := e.state()
	b3 := st.Podcasts[podcast.Key(e.pods.FeedURL("b"), "b-3")].Path
	if !strings.HasPrefix(b3, "Podcasts/Show B/2024-05-03 Episode 3 ") || !e.exists(b3) {
		t.Fatalf("%q %v", b3, e.podFiles())
	}
	if st.Podcasts[podcast.Key(e.pods.FeedURL("a"), "a-5")].Path != pA5 || e.pods.HitCount("/ep/a/a-5.mp3") != hits || r.Episodes != 4 {
		t.Fatalf("not adopted: %+v", r)
	}
	// removing B (deselected) leaves the user's file
	e.subs = e.subs[:1]
	e.mustSync()
	if b, _ := os.ReadFile(filepath.Join(e.card, pB3)); string(b) != "mine" || e.exists(b3) {
		t.Fatal(e.podFiles())
	}
}

// An interrupted sync carries on: the episodes done stay recorded, and the
// next sync downloads only the rest.
func TestPodcastInterrupted(t *testing.T) {
	e := newPodEnv(t)
	e.pods.EpisodeStatus["b"] = 503
	_, r := e.mustSync()
	if r.Episodes != 2 || r.Failed != 2 {
		t.Fatalf("%+v", r)
	}
	delete(e.pods.EpisodeStatus, "b")
	hits := e.pods.HitCount("/ep/a/a-5.mp3")
	_, r = e.mustSync()
	if r.Episodes != 2 || e.pods.HitCount("/ep/a/a-5.mp3") != hits || !e.exists(pB3) {
		t.Fatalf("%+v", r)
	}
}

func TestPodcastsSpace(t *testing.T) {
	e := newPodEnv(t)
	d := e.env.deps()
	d.Podcasts = e.deps()
	s, err := Open(context.Background(), e.card, e.srv.Client(), d, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	var songs, eps int64
	for _, it := range s.Plan.Add {
		if it.Episode != nil {
			eps += it.EstSize
		} else {
			songs += it.EstSize
		}
	}
	if eps == 0 || s.Plan.AddBytes != songs+eps {
		t.Fatalf("episodes not in the space check: %d %d %d", s.Plan.AddBytes, songs, eps)
	}
	// room for the songs but not the episodes too
	e.free = uint64(songs) + 1<<20 + 10
	_, _, err = e.sync(context.Background())
	if !errors.Is(err, ErrNoSpace) {
		t.Fatalf("%v", err)
	}
}

// Without podcast deps (an older caller), the card's episodes stay.
func TestPodcastsNoDeps(t *testing.T) {
	e := newPodEnv(t)
	e.mustSync()
	n := len(e.podFiles())
	e.env.mustSync()
	if len(e.podFiles()) != n {
		t.Fatal(e.podFiles())
	}
}

// A dry run lists the podcast adds and removes (quaver sync --dry-run
// prints Plan.Add's paths and RemovePath of Plan.Remove) and changes nothing.
func TestPodcastsDryRun(t *testing.T) {
	e := newPodEnv(t)
	e.mustSync()
	e.pods.Publish("a")
	before := e.podFiles()
	d := e.env.deps()
	d.Podcasts = e.deps()
	s, err := Open(context.Background(), e.card, e.srv.Client(), d, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	var adds, removes []string
	for _, it := range s.Plan.Add {
		adds = append(adds, it.Path)
	}
	for _, id := range s.Plan.Remove {
		removes = append(removes, s.RemovePath(id))
	}
	if !eq(adds, []string{"Podcasts/Show A/2024-05-06 Episode 6.mp3"}) || !eq(removes, []string{pA4}) ||
		!strings.Contains(s.Plan.Summary(), "Podcasts: 4 episodes   Add: 1   Remove: 1") {
		t.Fatalf("%v %v\n%s", adds, removes, s.Plan.Summary())
	}
	if !eq(e.podFiles(), before) {
		t.Fatal("a dry run changed the card")
	}
}

// The player writes paths from the card root with a leading /
// ("/Podcasts/<Show>/<file>", the B1-T43 contract); without it they're
// the same files.
func TestPodcastsStatePathForms(t *testing.T) {
	e := newPodEnv(t)
	e.mustSync()
	os.WriteFile(podcast.StatePath(e.card), []byte("# player\n/"+pA5+"\t3723000\t3723000\t1\n"+pB3+"\t3723000\t3723000\t1\n"), 0o644)
	_, r := e.mustSync()
	if e.exists(pA5) || e.exists(pB3) || !e.exists(pA4) || !e.exists(pB2) || r.EpisodesRemoved != 2 {
		t.Fatalf("%+v %v", r, e.podFiles())
	}
}

// B1-T45: with subscriptions but no episodes planned, the plan summary and
// the sync result say why.
func TestPodcastsWhyNone(t *testing.T) {
	e := newPodEnv(t)
	why := func() string {
		t.Helper()
		s, r := e.mustSync()
		if r.PodcastNote != s.Plan.PodcastNote || (r.PodcastNote != "" && !strings.Contains(s.Plan.Summary(), "Podcasts: none, because "+r.PodcastNote)) {
			t.Fatalf("%q %q\n%s", r.PodcastNote, s.Plan.PodcastNote, s.Plan.Summary())
		}
		if in := s.Plan.Info(s.RemovePath, nil); in.PodcastNote != r.PodcastNote || (r.PodcastNote != "" && !strings.Contains(in.Summary(), r.PodcastNote)) {
			t.Fatalf("%+v", in)
		}
		return r.PodcastNote
	}
	e.dev.Podcasts.Enabled = false
	e.save()
	if w := why(); !strings.Contains(w, "podcasts are off for this card") {
		t.Fatal(w)
	}
	e.dev.Podcasts.Enabled, e.dev.Podcasts.Shows, e.dev.Podcasts.Selected = true, "selected", []string{}
	e.save()
	if w := why(); !strings.Contains(w, "none of your 2 subscriptions is chosen") {
		t.Fatal(w)
	}
	e.dev.Podcasts.Shows = "all"
	e.save()
	e.pods.FeedStatus["a"], e.pods.FeedStatus["b"] = 500, 404
	if w := why(); !strings.Contains(w, "none of the feeds could be read") {
		t.Fatal(w)
	}
	e.pods.FeedStatus = map[string]int{}
	if w := why(); w != "" {
		t.Fatalf("episodes came, but %q", w)
	}
	// no subscriptions at all: nothing to say
	e.subs = nil
	if w := why(); w != "" {
		t.Fatal(w)
	}
}
