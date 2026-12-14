// SPDX-License-Identifier: GPL-2.0-or-later
package subsonic_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"quaver/internal/fakesub"
	"quaver/internal/subsonic"
)

var ctx = context.Background()

func TestClient(t *testing.T) {
	s := fakesub.New()
	defer s.Close()
	c := s.Client()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	ex, err := c.Extensions(ctx)
	if err != nil || !ex["songLyrics"] {
		t.Fatal("extensions", err)
	}
	f, _ := c.MusicFolders(ctx)
	if len(f) != 2 || f[0].ID != "1" {
		t.Fatalf("%v", f)
	}
	old := subsonic.PageSize
	subsonic.PageSize = 2 // force paging
	defer func() { subsonic.PageSize = old }()
	songs, err := c.LibrarySongs(ctx, "1")
	if err != nil || len(songs) != 3 {
		t.Fatalf("search paging: %d %v", len(songs), err)
	}
	s.NoSearch = true
	songs, err = c.LibrarySongs(ctx, "1")
	if err != nil || len(songs) != 3 {
		t.Fatalf("album fallback: %d %v", len(songs), err)
	}
	pls, _ := c.Playlists(ctx)
	pl, err := c.Playlist(ctx, pls[0].ID)
	if err != nil || len(pl.Entry) != 2 {
		t.Fatal("playlist", err)
	}
	c.Star(ctx, "s1")
	st, _ := c.Starred(ctx)
	if len(st) != 1 || st[0].ID != "s1" {
		t.Fatal("star")
	}
	c.Unstar(ctx, "s1")
	at := time.UnixMilli(1700000000000)
	c.Scrobble(ctx, "s2", at)
	c.Scrobble(ctx, "s3", time.Time{})
	if s.Scrobbles[0].Time != at.UnixMilli() || s.Scrobbles[1].Time != 0 {
		t.Fatalf("%v", s.Scrobbles)
	}
	rc, err := c.Download(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if len(b) != 3000 {
		t.Fatal("download size", len(b))
	}
	if _, err := c.Download(ctx, "nope"); err == nil {
		t.Fatal("expected error for missing song")
	}
	l, err := c.Lyrics(ctx, "s1")
	if err != nil || len(l) != 1 || !l[0].Synced {
		t.Fatal("lyrics", err)
	}
}

func TestAuthAndRetry(t *testing.T) {
	s := fakesub.New()
	defer s.Close()
	c := s.Client()
	c.Password = "wrong"
	if err := c.Ping(ctx); !errors.Is(err, subsonic.ErrAuth) {
		t.Fatalf("want ErrAuth, got %v", err)
	}
	s.APIKey = "k"
	c.APIKey = "k"
	if err := c.Ping(ctx); err != nil {
		t.Fatal("api key", err)
	}
	s.Fail5xx = 2
	if err := c.Ping(ctx); err != nil {
		t.Fatal("retry", err)
	}
	s.Fail5xx = 10
	if err := c.Ping(ctx); err == nil {
		t.Fatal("expected failure after retries")
	}
}

// B1-T12: a 5xx with a Subsonic error body is the server's answer, kept
// whole and not retried; a bare 5xx is retried, then an HTTPError.
func TestServerErrors(t *testing.T) {
	s := fakesub.New()
	defer s.Close()
	s.Type = "navidrome"
	c := s.Client()
	if err := c.Ping(ctx); err != nil || c.ServerName() != "Navidrome" {
		t.Fatalf("server name %q %v", c.ServerName(), err)
	}
	s.FileError = func(id string) (int, int, string) {
		return 500, 0, "Internal Server Error: open /music/a.flac: permission denied"
	}
	_, err := c.Download(ctx, "s1")
	var ae *subsonic.APIError
	if !errors.As(err, &ae) || ae.HTTPStatus != 500 || ae.Message != "Internal Server Error: open /music/a.flac: permission denied" {
		t.Fatalf("got %v", err)
	}
	if n := s.Calls["download"]; n != 1 {
		t.Fatalf("asked %d times", n)
	}
	s.FileError = nil
	s.Fail5xx = 10
	_, err = c.Download(ctx, "s1")
	var he *subsonic.HTTPError
	if !errors.As(err, &he) || he.Status != 503 || s.Calls["download"] != 1+c.Retries+1 {
		t.Fatalf("got %v after %d calls", err, s.Calls["download"])
	}
}

// B1-T13: playlist edits made on the player.
func TestPlaylistEdits(t *testing.T) {
	s := fakesub.New()
	defer s.Close()
	c := s.Client()
	s.Playlists["Gym"] = []string{"s1", "s2", "s3", "s2"}
	// remove first (indexes in the list as it is), then add at the end
	if err := c.UpdatePlaylist(ctx, "pl-Gym", []string{"s5", "s4"}, []int{1, 3}); err != nil {
		t.Fatal(err)
	}
	if got := s.Playlists["Gym"]; strings.Join(got, ",") != "s1,s3,s5,s4" {
		t.Fatalf("after update: %v", got)
	}
	n := s.Calls["updatePlaylist"]
	if err := c.UpdatePlaylist(ctx, "pl-Gym", nil, nil); err != nil || s.Calls["updatePlaylist"] != n {
		t.Fatalf("an empty update was sent: %v", err)
	}
	p, err := c.CreatePlaylist(ctx, "Road Trip", []string{"s2", "s1"})
	if err != nil || p.ID != "pl-Road Trip" || p.Name != "Road Trip" {
		t.Fatalf("create: %+v %v", p, err)
	}
	if got := s.Playlists["Road Trip"]; strings.Join(got, ",") != "s2,s1" {
		t.Fatalf("created: %v", got)
	}
	s.OldCreate = true // the server doesn't return it: found by name
	if p, err = c.CreatePlaylist(ctx, "Older", []string{"s3"}); err != nil || p.ID != "pl-Older" {
		t.Fatalf("create on an older server: %+v %v", p, err)
	}
	s.PlaylistError = func(string) int { return 50 }
	var ae *subsonic.APIError
	if err := c.UpdatePlaylist(ctx, "pl-Gym", []string{"s1"}, nil); !errors.As(err, &ae) || ae.Code != 50 {
		t.Fatalf("not the owner: %v", err)
	}
}
