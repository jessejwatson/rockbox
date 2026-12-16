// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/zalando/go-keyring"

	"quaver/internal/config"
	"quaver/internal/fakesub"
	"quaver/internal/keychain"
	"quaver/internal/podcast/fakepod"
)

// B1-T45: an existing card (device.yaml from before podcasts), the agent's
// owner config, subscriptions added with quaver podcast add.
func TestPodcastsReachExistingCardViaOwner(t *testing.T) {
	keyring.MockInit()
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	t.Setenv("QUAVER_CACHE_DIR", t.TempDir())
	srv := fakesub.New()
	defer srv.Close()
	pods := fakepod.New()
	defer pods.Close()
	pods.AddShow("a", "Show A", 3)
	pods.AddShow("b", "Show B", 3)

	cfg := config.Defaults()
	cfg.Servers = []config.Server{{Name: "Home", URL: srv.URL, Username: srv.User}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	keychain.OS{}.Set(keychain.Account(srv.User, srv.URL), keychain.Secret{Kind: keychain.KindPassword, Value: srv.Password})

	card := t.TempDir()
	os.MkdirAll(filepath.Join(card, ".quaver"), 0o755)
	os.MkdirAll(filepath.Join(card, ".rockbox"), 0o755)
	// a device.yaml written before podcasts
	old := "id: 0123456789abcdef\nname: Old H2\nserver: " + srv.URL + "\nusername: " + srv.User +
		"\nlibraries:\n    - \"1\"\nplaylists:\n    mode: all\n    include: []\nfavourites: true\ntranscode:\n    format: original\n    bitrate: 0\n    lossless_only: false\n" +
		"fill:\n    enabled: false\n    source: recent\n    max_gb: 0\nart_size: 240\nlyrics: true\nreserve_mb: 1\neject_when_done: false\n"
	os.WriteFile(config.DevicePath(card), []byte(old), 0o644)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	syncOnceOwner := func() {
		t.Helper()
		c, _ := config.Load()
		s, err := ownerConfig(c, log).Open(context.Background(), card)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.Prepare(context.Background()); err != nil {
			t.Fatal(err)
		}
		r, err := s.Execute(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		t.Log(r.String(), r.Tip)
	}
	syncOnceOwner() // music only, as before the update

	var b bytes.Buffer
	for _, sh := range []string{"a", "b"} {
		if err := podcastCmd(&b, []string{"add", pods.FeedURL(sh)}); err != nil {
			t.Fatal(err)
		}
	}
	syncOnceOwner()
	var got []string
	filepath.Walk(filepath.Join(card, "Podcasts"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			got = append(got, p)
		}
		return nil
	})
	if len(got) != 8 { // 4 episodes, 2 covers, 2 show.txt (B1-T59)
		t.Fatalf("podcast files on the card: %v", got)
	}
}
