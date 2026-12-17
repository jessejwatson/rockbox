// SPDX-License-Identifier: GPL-2.0-or-later

package after

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/ai"
)

var now = time.Date(2026, 6, 18, 7, 30, 0, 0, time.UTC)

func album(id, artist, name, genre string, n int, played time.Time) []Song {
	var out []Song
	for i := n; i >= 1; i-- { // out of order: Albums sorts by track
		out = append(out, Song{ID: id + "-" + string(rune('0'+i)), AlbumID: id, Artist: artist, Album: name, Genre: genre,
			Track: i, Title: "Song " + string(rune('0'+i)), Path: "/Music/" + artist + "/" + name + "/0" + string(rune('0'+i)) + ".mp3",
			Duration: 4 * time.Minute, Played: played})
	}
	return out
}

func testCandidates() Candidates {
	var c Candidates
	c.Songs = append(c.Songs, album("al1", "Radiohead", "OK Computer", "Rock", 3, now.Add(-2*time.Hour))...)
	c.Songs = append(c.Songs, album("al2", "Bach", "Cello Suites", "Classical", 4, time.Time{})...)
	c.Songs = append(c.Songs, album("al3", "Mariah Carey", "Merry Christmas", "Holiday", 2, time.Time{})...)
	c.Songs = append(c.Songs, album("al4", "Khruangbin", "Mordechai", "Funk", 5, now.Add(-30*24*time.Hour))...)
	c.Episodes = []Episode{
		{Path: "/Podcasts/Daily Briefing/2026-06-18 Daily Briefing.mp3", Show: "Daily Briefing", Title: "Briefing", Published: now},
		{Path: "/Podcasts/Show A/old.mp3", Show: "Show A", Title: "Old", Published: now.Add(-72 * time.Hour), Length: 40 * time.Minute},
		{Path: "/Podcasts/Show B/new.mp3", Show: "Show B", Title: "New", Published: now.Add(-3 * time.Hour), Length: 50 * time.Minute, Position: 10 * time.Minute},
		{Path: "/Podcasts/Show A/done.mp3", Show: "Show A", Title: "Done", Published: now.Add(-1 * time.Hour), Played: true},
	}
	c.Playlists = []Playlist{{Name: "Morning", Paths: []string{"/Music/Bach/Cello Suites/01.mp3", "/Music/Khruangbin/Mordechai/02.mp3"}}}
	return c
}

func TestParseLength(t *testing.T) {
	cases := map[string]Length{
		"":           {Albums: 1},
		"one album":  {Albums: 1},
		"an album":   {Albums: 1},
		"2 albums":   {Albums: 2},
		"12 songs":   {Songs: 12},
		"ten tracks": {Songs: 10},
		"45 minutes": {Minutes: 45},
		"45 min":     {Minutes: 45},
		"an hour":    {Minutes: 60},
		"1h30m":      {Minutes: 90},
	}
	for in, want := range cases {
		got, err := ParseLength(in)
		if err != nil || got != want {
			t.Errorf("%q: %+v %v, want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{"lots", "some songs", "-3 songs"} {
		if _, err := ParseLength(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestLoad(t *testing.T) {
	cfg := &briefing.Config{After: briefing.Settings{"mode": "music", "rules": "upbeat", "length": "3 songs"}}
	s, err := Load(cfg)
	if err != nil || s.Mode != ModeMusic || s.Rules != "upbeat" {
		t.Fatalf("%+v %v", s, err)
	}
	if s, _ := Load(&briefing.Config{}); s.Mode != ModeNone {
		t.Errorf("default mode %q", s.Mode)
	}
	for _, bad := range []briefing.Settings{{"mode": "radio"}, {"mode": "playlist"}, {"length": "lots"}, {"pick": "random"}} {
		if _, err := Load(&briefing.Config{After: bad}); err == nil {
			t.Errorf("%v loaded", bad)
		}
	}
}

func TestAlbumsGroupsAndOrders(t *testing.T) {
	as := testCandidates().Albums()
	if len(as) != 4 || as[0].Artist != "Bach" {
		t.Fatalf("albums %v", as)
	}
	if as[0].Songs[0].Track != 1 || as[0].Duration != 16*time.Minute {
		t.Errorf("Bach: %+v", as[0])
	}
}

func TestRulePickMusic(t *testing.T) {
	c := testCandidates()
	p, _ := RulePick(Settings{Mode: ModeMusic}, c, now, "Daily Briefing")
	// Never played first; Christmas music is out in June.
	if p.Kind != KindMusic || len(p.Paths) != 4 || !strings.Contains(p.Paths[0], "Cello Suites/01") || p.Label != "Cello Suites by Bach" {
		t.Errorf("pick %+v", p)
	}
	dec := time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)
	seen := map[string]bool{}
	for d := 0; d < 10; d++ {
		p, _ := RulePick(Settings{Mode: ModeMusic}, c, dec.AddDate(0, 0, d%7), "")
		seen[p.Label] = true
	}
	if !seen["Merry Christmas by Mariah Carey"] {
		t.Errorf("December never picked the Christmas album: %v", seen)
	}

	p, _ = RulePick(Settings{Mode: ModeMusic, Length: "5 songs"}, c, now, "")
	if len(p.Paths) != 5 {
		t.Errorf("5 songs: %+v", p)
	}
	for _, path := range p.Paths {
		if strings.Contains(path, "OK Computer") {
			t.Errorf("a song played in the last week: %s", path)
		}
	}
	p, _ = RulePick(Settings{Mode: ModeMusic, Length: "30 minutes"}, c, now, "")
	if len(p.Paths) < 7 { // 16 + 20 minutes
		t.Errorf("30 minutes: %+v", p)
	}
	if p, _ := RulePick(Settings{Mode: ModeMusic}, Candidates{}, now, ""); !p.Empty() {
		t.Errorf("an empty card picked %+v", p)
	}
}

func TestRulePickPodcastAndPlaylist(t *testing.T) {
	c := testCandidates()
	p, _ := RulePick(Settings{Mode: ModePodcast}, c, now, "Daily Briefing")
	if p.Kind != KindPodcast || len(p.Paths) != 1 || p.Paths[0] != "/Podcasts/Show B/new.mp3" {
		t.Errorf("newest unplayed: %+v", p)
	}
	p, _ = RulePick(Settings{Mode: ModePodcast, Length: "an hour"}, c, now, "Daily Briefing")
	if len(p.Paths) != 2 {
		t.Errorf("an hour of episodes: %+v", p)
	}
	p, err := RulePick(Settings{Mode: ModePlaylist, Playlist: "morning"}, c, now, "")
	if err != nil || len(p.Paths) != 2 || p.Label != "the playlist Morning" {
		t.Errorf("playlist: %+v %v", p, err)
	}
	if _, err := RulePick(Settings{Mode: ModePlaylist, Playlist: "Evening"}, c, now, ""); err == nil {
		t.Error("a missing playlist picked")
	}
}

type fakeProv struct {
	reply string
	err   error
	req   ai.Request
}

func (f *fakeProv) Name() string { return "fake" }
func (f *fakeProv) Cloud() bool  { return false }
func (f *fakeProv) Generate(ctx context.Context, r ai.Request) (ai.Result, error) {
	f.req = r
	return ai.Result{Text: f.reply}, f.err
}

func ctxIn() Context {
	return Context{Now: now, BriefingShow: "Daily Briefing",
		Profile: briefing.Profile{About: "I like funk in the mornings."},
		Facts: briefing.Facts{Sections: []briefing.Section{
			{Kind: briefing.KindWeather, Items: []briefing.Item{{Text: "Sunny, 24 degrees."}}},
			{Kind: briefing.KindCalendar, Items: []briefing.Item{{Text: "Gym, 07:00 to 08:00."}}},
		}}}
}

func TestChooseAI(t *testing.T) {
	c := testCandidates()
	// The listing is by artist: a1 Bach, a2 Khruangbin, a3 Mariah, a4 Radiohead.
	fp := &fakeProv{reply: `{"ids":["a2","a1"],"reason":"Funk for the gym."}`}
	p, err := Choose(context.Background(), Settings{Mode: ModeMusic, Rules: "upbeat on weekdays"}, c, ctxIn(), fp, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Label != "Mordechai by Khruangbin" || len(p.Paths) != 5 || p.By != "ai:fake" || p.Reason != "Funk for the gym." {
		t.Errorf("pick %+v", p)
	}
	u := fp.req.User
	for _, want := range []string{"upbeat on weekdays", "I like funk", "Sunny, 24 degrees", "Gym, 07:00", "a2 | Khruangbin — Mordechai | Funk | 5 songs, 20 min | last played 4 weeks ago", "never played", "Thursday 18 June"} {
		if !strings.Contains(u, want) {
			t.Errorf("prompt lacks %q:\n%s", want, u)
		}
	}
	if fp.req.Schema == nil {
		t.Error("no schema")
	}
}

func TestChooseAIValidates(t *testing.T) {
	c := testCandidates()
	// Made-up ids are dropped; all made up falls back to the rules.
	fp := &fakeProv{reply: `{"ids":["a99","/Music/evil.mp3"],"reason":"x"}`}
	p, err := Choose(context.Background(), Settings{Mode: ModeMusic}, c, ctxIn(), fp, nil)
	if err != nil || p.By != "rules" || p.Label != "Cello Suites by Bach" {
		t.Errorf("all bad ids: %+v %v", p, err)
	}
	fp.reply = `{"ids":["a99","a2","a2"],"reason":"x"}`
	p, _ = Choose(context.Background(), Settings{Mode: ModeMusic}, c, ctxIn(), fp, nil)
	if p.By != "ai:fake" || p.Label != "Mordechai by Khruangbin" {
		t.Errorf("some bad ids: %+v", p)
	}
	fp.reply = "Sure! I'd pick some funk."
	if p, _ := Choose(context.Background(), Settings{Mode: ModeMusic}, c, ctxIn(), fp, nil); p.By != "rules" {
		t.Errorf("bad JSON: %+v", p)
	}
	fp.err = ai.ErrUnavailable
	if p, _ := Choose(context.Background(), Settings{Mode: ModeMusic}, c, ctxIn(), fp, nil); p.By != "rules" {
		t.Errorf("model down: %+v", p)
	}
	// Every path picked is on the card.
	onCard := map[string]bool{}
	for _, s := range c.Songs {
		onCard[s.Path] = true
	}
	for _, path := range p.Paths {
		if !onCard[path] {
			t.Errorf("%s isn't on the card", path)
		}
	}
}

func TestChooseAIPodcastAndSongs(t *testing.T) {
	c := testCandidates()
	fp := &fakeProv{reply: `{"ids":["e2"],"reason":"x"}`}
	p, _ := Choose(context.Background(), Settings{Mode: ModePodcast}, c, ctxIn(), fp, nil)
	if p.Kind != KindPodcast || len(p.Paths) != 1 || p.Paths[0] != "/Podcasts/Show A/old.mp3" {
		t.Errorf("episode: %+v", p)
	}
	if strings.Contains(fp.req.User, "Daily Briefing —") || strings.Contains(fp.req.User, "Done") {
		t.Errorf("the briefing or a played episode was offered:\n%s", fp.req.User)
	}
	if !strings.Contains(fp.req.User, "50 min, 10 min in") {
		t.Errorf("no position:\n%s", fp.req.User)
	}
	fp.reply = `{"ids":["s1","s2","s3","s4"],"reason":"x"}`
	p, _ = Choose(context.Background(), Settings{Mode: ModeMusic, Length: "3 songs"}, c, ctxIn(), fp, nil)
	if len(p.Paths) != 3 || !strings.HasPrefix(fp.req.User, "Pick 3 songs") {
		t.Errorf("songs: %+v\n%s", p, fp.req.User[:40])
	}
	// The rules setting never asks; nor does a playlist.
	fp.req = ai.Request{}
	Choose(context.Background(), Settings{Mode: ModeMusic, Pick: "rules"}, c, ctxIn(), fp, nil)
	Choose(context.Background(), Settings{Mode: ModePlaylist, Playlist: "Morning"}, c, ctxIn(), fp, nil)
	if fp.req.User != "" {
		t.Error("asked the AI")
	}
	if p, _ := Choose(context.Background(), Settings{Mode: ModeNone}, c, ctxIn(), fp, nil); !p.Empty() {
		t.Errorf("none picked %+v", p)
	}
}

func TestSampleKeepsLeastPlayed(t *testing.T) {
	var c Candidates
	for i := 0; i < 400; i++ {
		played := now.Add(-time.Duration(i) * time.Hour)
		c.Songs = append(c.Songs, Song{ID: string(rune(i)), AlbumID: "x" + string(rune(i)), Artist: "A", Album: "B" + string(rune(i)), Played: played, Path: "/p"})
	}
	l := listAlbums(c, now)
	if len(l.lines) != maxAlbums {
		t.Fatalf("%d lines", len(l.lines))
	}
	found := false
	for _, a := range l.albums {
		if a.Played.Equal(now.Add(-399 * time.Hour)) {
			found = true
		}
	}
	if !found {
		t.Error("the least recently played album was sampled out")
	}
}

func TestWrite(t *testing.T) {
	mount := t.TempDir()
	p := Pick{Kind: KindMusic, Paths: []string{"/Music/A/01.mp3", "Music/A/02 Ünïcode.mp3"}, Label: "A"}
	if err := Write(mount, p); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(mount, ".quaver", "briefing-next.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "#QUAVER-KIND:music\n/Music/A/01.mp3\n/Music/A/02 Ünïcode.mp3\n" {
		t.Errorf("file %q", b)
	}
	if p.NoteLine() != "Up next: A" {
		t.Errorf("note %q", p.NoteLine())
	}
	// Nothing picked: the file goes.
	if err := Write(mount, Pick{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(mount, ".quaver", "briefing-next.m3u8")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat %v", err)
	}
	if err := Write(mount, Pick{}); err != nil {
		t.Errorf("removing a missing file: %v", err)
	}
}
