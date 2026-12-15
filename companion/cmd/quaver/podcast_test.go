// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/podcast"
	"quaver/internal/podcast/fakepod"
)

func TestPodcastCommands(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	p := fakepod.New()
	defer p.Close()
	p.AddShow("cook", "Cooking Hour", 3)
	p.AddShow("news", "Daily News", 2)
	p.AddShow("garden", "Garden Talk", 1)
	old := podcastSearcher
	podcastSearcher = &podcast.ITunes{BaseURL: p.SearchURL()}
	defer func() { podcastSearcher = old }()

	run := func(args ...string) string {
		t.Helper()
		var b bytes.Buffer
		if err := podcastCmd(&b, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return b.String()
	}

	out := run("search", "cooking", "hour")
	if !strings.Contains(out, " 1. Cooking Hour — Cooking Hour Host\n    "+p.FeedURL("cook")+"\n") || strings.Contains(out, "Apple Only") ||
		!strings.Contains(out, "Apple") || p.Searches[0] != "cooking hour" {
		t.Fatalf("search:\n%s", out)
	}
	out = run("add", p.FeedURL("cook"))
	if !strings.Contains(out, "Subscribed to Cooking Hour.") {
		t.Fatal(out)
	}
	if out = run("add", p.FeedURL("cook")+"/"); !strings.Contains(out, "Already subscribed") {
		t.Fatal(out)
	}
	if out = run("search", "cooking"); !strings.Contains(out, "(subscribed)") {
		t.Fatal(out)
	}
	opml := filepath.Join(t.TempDir(), "subs.opml")
	os.WriteFile(opml, []byte(`<opml version="2.0"><body><outline text="Daily News" type="rss" xmlUrl="`+p.FeedURL("news")+
		`"/><outline text="Cooking Hour" type="rss" xmlUrl="`+p.FeedURL("cook")+`"/></body></opml>`), 0o644)
	if out = run("import", opml); !strings.Contains(out, "Subscribed to 1 of the 2 shows") {
		t.Fatal(out)
	}
	out = run("list")
	if !strings.Contains(out, "Cooking Hour\n    "+p.FeedURL("cook")) || !strings.Contains(out, "Daily News") || !strings.Contains(out, "podcasts.cache): off") {
		t.Fatal(out)
	}
	if out = run("remove", "daily news"); !strings.Contains(out, "Unsubscribed from Daily News") {
		t.Fatal(out)
	}
	var b bytes.Buffer
	if err := configRun(&b, []string{"set", "podcasts.cache", "true"}); err != nil || !strings.Contains(b.String(), "podcasts.cache: on") {
		t.Fatal(b.String(), err)
	}
	cfg, _ := config.Load()
	if !cfg.Podcasts.Cache || len(cfg.Podcasts.Subscriptions) != 1 || cfg.Podcasts.Subscriptions[0].Title != "Cooking Hour" {
		t.Fatalf("%+v", cfg.Podcasts)
	}
	if err := podcastCmd(&b, []string{"add", "not a url"}); err == nil {
		t.Fatal("bad url accepted")
	}
	if err := podcastCmd(&b, []string{"add", p.URL + "/feeds/missing.xml"}); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("%v", err)
	}
}
