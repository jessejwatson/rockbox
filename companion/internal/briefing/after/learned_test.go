// SPDX-License-Identifier: GPL-2.0-or-later

package after

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing/learn"
)

// a library of n albums by n artists, none played: with nothing learned
// the rules' pick is by day alone
func manyAlbums(n int) Candidates {
	var c Candidates
	for i := range n {
		c.Songs = append(c.Songs, album(fmt.Sprintf("al%02d", i), fmt.Sprintf("Artist %02d", i), fmt.Sprintf("Album %02d", i), "Rock", 2, time.Time{})...)
	}
	return c
}

func pickedAlbum(t *testing.T, c Candidates, day time.Time) string {
	t.Helper()
	p, err := RulePick(Settings{Mode: ModeMusic}, c, day, "")
	if err != nil || p.Empty() {
		t.Fatalf("%+v %v", p, err)
	}
	return p.Label
}

// BSA-T08: the rules pick prefers what was liked after past briefings,
// but about one day in five picks something unscored or low instead.
func TestRulePickPrefersLikedWithVariety(t *testing.T) {
	c := manyAlbums(12)
	c.Music = learn.Scores{}
	c.Music.Bump("artist:Artist 07", 3, "played to the end", now)
	c.Music.Bump("artist:Artist 03", 2, "played to the end", now)
	c.Music.Bump("genre:Rock", 0.2, "", now) // everyone's: changes no order
	c.Music.Bump("artist:Artist 05", -4, "skipped", now)

	liked, other, skipped := 0, 0, 0
	const days = 200
	for d := range days {
		switch label := pickedAlbum(t, c, now.Add(time.Duration(d)*24*time.Hour)); label {
		case "Album 07 by Artist 07":
			liked++
		case "Album 05 by Artist 05":
			skipped++
		case "Album 03 by Artist 03":
			t.Errorf("day %d: the second liked album when the first is there", d)
		default:
			other++
		}
	}
	if skipped != 0 {
		t.Errorf("the album skipped hard was picked %d days of %d", skipped, days)
	}
	// about 1 in 5 days a variety pick: 40 of 200, give or take
	if other < 25 || other > 60 || liked+other != days {
		t.Errorf("liked %d, variety %d of %d days; want about 1 in %d for variety", liked, other, days, VarietyEvery)
	}

	// several albums: the liked ones lead, one place in five for variety
	p, _ := RulePick(Settings{Mode: ModeMusic, Length: "5 albums"}, c, now, "")
	names := strings.Split(strings.ReplaceAll(p.Label, " and ", ", "), ", ")
	if len(names) != 5 {
		t.Fatalf("%q", p.Label)
	}
	n := 0
	for _, name := range names {
		if name == "Album 07 by Artist 07" || name == "Album 03 by Artist 03" {
			n++
		}
	}
	if n != 2 || strings.Contains(p.Label, "Artist 05") {
		t.Errorf("five albums: %s", p.Label)
	}
}

func TestRulePickWithNothingLearnedIsUnchanged(t *testing.T) {
	c := manyAlbums(9)
	for d := range 30 {
		day := now.Add(time.Duration(d) * 24 * time.Hour)
		with := c
		with.Music = learn.Scores{}
		if a, b := pickedAlbum(t, c, day), pickedAlbum(t, with, day); a != b {
			t.Errorf("day %d: %q without scores, %q with none learned", d, a, b)
		}
	}
}

func TestManualMarksWin(t *testing.T) {
	c := manyAlbums(6)
	c.Music = learn.Scores{}
	c.Music.Bump("artist:Artist 01", 50, "", now)
	c.Music.Manual("artist:Artist 02", 0.5, now) // marked liked: above any learned
	c.Music.Manual("album:Album 01", -1, now)    // marked not wanted: never, learned or not
	for d := range 60 {
		day := now.Add(time.Duration(d) * 24 * time.Hour)
		label := pickedAlbum(t, c, day)
		if strings.Contains(label, "Artist 01") {
			t.Fatalf("day %d: picked what's marked not wanted", d)
		}
	}
	c.Music.Unset("album:Album 01")
	first := map[string]int{}
	for d := range 100 {
		first[pickedAlbum(t, c, now.Add(time.Duration(d)*24*time.Hour))]++
	}
	// a manual like leads over a far higher learned one, but for variety days
	if first["Album 02 by Artist 02"] < 70 || first["Album 01 by Artist 01"] != 0 {
		t.Errorf("first picks over 100 days: %v", first)
	}
	var p Pick

	// songs too, and the AI is never shown what's not wanted
	c.Music.Manual("genre:Rock", -1, now)
	c.Songs = append(c.Songs, album("j", "Jazz Band", "Blue", "Jazz", 3, time.Time{})...)
	p, _ = RulePick(Settings{Mode: ModeMusic, Length: "3 songs"}, c, now, "")
	for _, path := range p.Paths {
		if !strings.Contains(path, "Jazz Band") {
			t.Errorf("song pick has %s, marked not wanted", path)
		}
	}
	fp := &fakeProv{reply: `{"ids":["a1"],"reason":"x"}`}
	if _, err := Choose(context.Background(), Settings{Mode: ModeMusic}, c, ctxIn(), fp, nil); err != nil {
		t.Fatal(err)
	}
	if _, list, _ := strings.Cut(fp.req.User, "The list"); strings.Contains(list, "Artist 0") {
		t.Errorf("the model was shown music marked not wanted:\n%s", fp.req.User)
	}
}

func TestAIPromptHasWhatWasLearned(t *testing.T) {
	c := testCandidates()
	c.Music = learn.Scores{}
	c.Music.Bump("artist:Khruangbin", 3, "", now)
	c.Music.Bump("genre:Funk", 1, "", now)
	c.Music.Bump("album:OK Computer", -2, "", now)
	c.Music.Bump("artist:Radiohead", -0.1, "", now) // too faint to name
	c.Music.Manual("artist:Bach", 1, now)
	fp := &fakeProv{reply: `{"ids":["a2"],"reason":"x"}`}
	if _, err := Choose(context.Background(), Settings{Mode: ModeMusic}, c, ctxIn(), fp, nil); err != nil {
		t.Fatal(err)
	}
	u := fp.req.User
	for _, want := range []string{
		"Likes after the briefing: Bach, Khruangbin, Funk (genre)\n",
		"Tends to skip after the briefing: the album OK Computer\n",
		"about one pick in five should be something not named here",
	} {
		if !strings.Contains(u, want) {
			t.Errorf("prompt lacks %q:\n%s", want, u)
		}
	}
	if strings.Contains(u, "Radiohead,") || strings.Contains(u, "skip after the briefing: Radiohead") {
		t.Errorf("a faint score was named:\n%s", u)
	}

	// nothing learned: no summary; podcasts: none either
	fp = &fakeProv{reply: `{"ids":["a2"],"reason":"x"}`}
	Choose(context.Background(), Settings{Mode: ModeMusic}, testCandidates(), ctxIn(), fp, nil)
	if strings.Contains(fp.req.User, "after the briefing:") {
		t.Errorf("a summary with nothing learned:\n%s", fp.req.User)
	}
	fp = &fakeProv{reply: `{"ids":["e1"],"reason":"x"}`}
	Choose(context.Background(), Settings{Mode: ModePodcast}, c, ctxIn(), fp, nil)
	if strings.Contains(fp.req.User, "Likes after the briefing") {
		t.Error("a podcast pick was told the music likes")
	}
}
