// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"quaver/internal/fakesub"
)

// B1-T17: a like on the player (Now Playing → Like, #40) goes to the
// server. playerAdd writes Favourites.m3u8 as the firmware does.

// unicodeSong adds a song with a non-ASCII artist, album and title.
func (e *env) unicodeSong() string {
	x := e.srv.Songs[0]
	x.Song.ID, x.Song.Title, x.Song.Artist, x.Song.AlbumArtist = "u1", "Hoppípolla", "Sigur Rós", "Sigur Rós"
	x.Song.Album, x.Song.AlbumID, x.Song.Track = "Takk…", "al-takk", 1
	e.srv.Songs = append(e.srv.Songs, fakesub.Song{Folder: x.Folder, Song: x.Song})
	return "u1"
}

func TestLikeOnPlayer(t *testing.T) {
	e := newEnv(t)
	id := e.unicodeSong()
	e.mustSync()
	p := e.state().Songs[id].Path
	e.playerAdd("Favourites.m3u8", p)
	if r := e.mustSync(); r.Starred != 1 || len(r.Warnings) != 0 {
		t.Fatalf("starred %d, warnings %+v", r.Starred, r.Warnings)
	}
	if !e.srv.Stars[id] {
		t.Fatal("not starred on the server")
	}
	if got := e.cardList("Favourites.m3u8"); !slices.Equal(got, []string{p}) {
		t.Fatalf("Favourites.m3u8: %v", got)
	}
	if r := e.mustSync(); r.Starred != 0 || !e.srv.Stars[id] || !slices.Equal(e.cardList("Favourites.m3u8"), []string{p}) {
		t.Fatalf("second sync: starred %d", r.Starred)
	}
}

// The bug: the server answers "ok" to the star but doesn't star the song
// (Navidrome does that for an id it doesn't have). It was counted ("1
// like"), saved into the base, and never noticed. Now it's a server
// warning naming the song, it stays liked on the player and out of the
// base, and each sync tries again until the server stars it.
func TestLikeNotStarred(t *testing.T) {
	e := newEnv(t)
	id := e.unicodeSong()
	e.mustSync()
	p := e.state().Songs[id].Path
	e.playerAdd("Favourites.m3u8", p)
	e.srv.StarIgnored = map[string]bool{id: true}

	r := e.mustSync()
	if r.Starred != 0 {
		t.Fatalf("counted %d stars the server didn't make", r.Starred)
	}
	if len(r.Warnings) != 1 {
		t.Fatalf("warnings: %+v", r.Warnings)
	}
	w := r.Warnings[0]
	if w.Cause != CauseServer || !strings.Contains(w.Message, "didn't star 'Sigur Rós – Hoppípolla'") ||
		!strings.Contains(w.Next, "stays liked on the player") {
		t.Fatalf("warning: %s", w.Summary())
	}
	if got := e.cardList("Favourites.m3u8"); !slices.Equal(got, []string{p}) {
		t.Fatalf("the like was dropped from the card: %v", got)
	}
	if slices.Contains(e.state().FavouritesBase, id) {
		t.Fatal("saved into the base")
	}
	st, _ := ReadStatus(e.dev.ID)
	if !strings.Contains(st.Outcome(), "Warning: Server problem: the server didn't star 'Sigur Rós – Hoppípolla'") {
		t.Fatalf("status:\n%s", st.Outcome())
	}

	// the next sync tries again
	calls := e.srv.Calls["star"]
	if r = e.mustSync(); r.Starred != 0 || len(r.Warnings) != 1 || e.srv.Calls["star"] != calls+1 {
		t.Fatalf("second try: starred %d, warnings %d, star calls %d", r.Starred, len(r.Warnings), e.srv.Calls["star"]-calls)
	}
	// once the server stars it: counted once, then nothing to do
	e.srv.StarIgnored = nil
	if r = e.mustSync(); r.Starred != 1 || len(r.Warnings) != 0 || !e.srv.Stars[id] {
		t.Fatalf("when it works: starred %d, warnings %+v", r.Starred, r.Warnings)
	}
	if !slices.Contains(e.state().FavouritesBase, id) || !slices.Equal(e.cardList("Favourites.m3u8"), []string{p}) {
		t.Fatal("not in the base or the card once starred")
	}
	if r = e.mustSync(); r.Starred != 0 || len(r.Warnings) != 0 {
		t.Fatalf("then: starred %d, warnings %+v", r.Starred, r.Warnings)
	}
}

// A song liked only on the player stays on the card while the server
// hasn't starred it, though nothing else wants it.
func TestLikeNotStarredKeepsSong(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.playerAdd("Favourites.m3u8", pS4) // s4 is on the card for Gym only
	e.srv.Mu.Lock()
	e.srv.Playlists["Gym"] = []string{"s3"} // the server drops it from Gym
	e.srv.Mu.Unlock()
	e.srv.StarIgnored = map[string]bool{"s4": true}
	r := e.mustSync()
	if len(r.Warnings) != 1 || !e.exists(pS4) || !slices.Equal(e.cardList("Favourites.m3u8"), []string{pS4}) {
		t.Fatalf("warnings %d, on the card %v, favourites %v", len(r.Warnings), e.exists(pS4), e.cardList("Favourites.m3u8"))
	}
}

// An unstar the server ignores leaves the song a favourite (the server
// wins) and isn't counted.
func TestUnlikeNotUnstarred(t *testing.T) {
	e := newEnv(t)
	e.srv.Stars["s1"] = true
	e.mustSync()
	e.playerRemove("Favourites.m3u8", pS1)
	e.srv.StarIgnored = map[string]bool{"s1": true}
	if r := e.mustSync(); r.Unstarred != 0 || !e.srv.Stars["s1"] || !slices.Equal(e.cardList("Favourites.m3u8"), []string{pS1}) {
		t.Fatalf("unstarred %d, still starred %v", r.Unstarred, e.srv.Stars["s1"])
	}
}

// A song liked on the player that Quaver didn't sync (copied on by hand)
// can't be starred: a warning, and it stays liked on the player. A liked
// line whose file is gone is dropped. Other likes go through.
func TestLikeNotSynced(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	own := "Music/Mine/Demo/01 Demo.flac"
	os.MkdirAll(filepath.Join(e.card, filepath.Dir(own)), 0o755)
	os.WriteFile(filepath.Join(e.card, own), []byte("flac"), 0o644)
	e.playerAdd("Favourites.m3u8", own)
	e.playerAdd("Favourites.m3u8", "Music/Gone/Away/01 Gone.flac")
	e.playerAdd("Favourites.m3u8", pS2)
	r := e.mustSync()
	if r.Starred != 1 || !e.srv.Stars["s2"] || len(r.Warnings) != 1 {
		t.Fatalf("starred %d, warnings %+v", r.Starred, r.Warnings)
	}
	w := r.Warnings[0]
	if w.Cause != CauseCard || w.Summary() != "Player card problem: 1 song liked on the player isn't one Quaver synced, so it can't be starred (first "+own+
		"). Only songs Quaver put on the card can be starred in the server. They stay liked on the player. If Quaver did put it there, please report it, with the log." {
		t.Fatalf("warning: %s", w.Summary())
	}
	want := []string{pS2, own}
	if got := e.cardList("Favourites.m3u8"); !slices.Equal(got, want) {
		t.Fatalf("Favourites.m3u8: %v, want %v", got, want)
	}
	// the same next time, without the line growing
	r = e.mustSync()
	if r.Starred != 0 || len(r.Warnings) != 1 || !slices.Equal(e.cardList("Favourites.m3u8"), want) {
		t.Fatalf("second sync: starred %d, warnings %d, %v", r.Starred, len(r.Warnings), e.cardList("Favourites.m3u8"))
	}
}
