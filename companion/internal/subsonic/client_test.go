// SPDX-License-Identifier: GPL-2.0-or-later
package subsonic_test

import (
	"context"
	"errors"
	"io"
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
