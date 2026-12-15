// SPDX-License-Identifier: GPL-2.0-or-later
package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeviceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	d := NewDevice("Test H2")
	d.Libraries = []string{"1", "3"}
	if err := d.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDevice(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != d.ID || got.Name != "Test H2" || len(got.Libraries) != 2 || got.ArtSize != 240 {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestDeviceDefaultsFillMissing(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".quaver"), 0o755)
	os.WriteFile(DevicePath(dir), []byte("name: X\nlibraries: [1]\n"), 0o644)
	d, err := LoadDevice(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID == "" || d.Transcode.Format != "original" || d.ReserveMB != 500 || d.Libraries[0] != "1" {
		t.Fatalf("defaults not applied: %+v", d)
	}
	os.WriteFile(DevicePath(dir), []byte("transcode: {format: flac}\n"), 0o644)
	if _, err := LoadDevice(dir); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestConfigLoadSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	c, err := LoadFrom(p)
	if err != nil || !c.Agent.AutoSync {
		t.Fatalf("defaults: %v %+v", err, c)
	}
	c.Servers = append(c.Servers, Server{Name: "Home", URL: "https://m.example/", Username: "j"})
	if err := c.SaveTo(p); err != nil {
		t.Fatal(err)
	}
	c2, _ := LoadFrom(p)
	if c2.FindServer("https://m.example", "j") == nil {
		t.Fatal("server not found")
	}
}

func TestConfigChannel(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	// an existing (pre-channel) config keeps working and gets the build default
	os.WriteFile(p, []byte("update_feed: https://api.github.com/repos/o/r/releases/latest\n"), 0o644)
	c, err := LoadFrom(p)
	if err != nil || c.Channel != "" || c.EffectiveChannel() != ChannelStable {
		t.Fatalf("%+v %v", c, err)
	}
	c.Channel = ChannelBeta
	if err := c.SaveTo(p); err != nil {
		t.Fatal(err)
	}
	if c, _ = LoadFrom(p); c.EffectiveChannel() != ChannelBeta {
		t.Fatalf("channel not saved: %+v", c)
	}
}

func TestNormalizeFeed(t *testing.T) {
	const api = "https://api.github.com/repos/o/r/releases/latest"
	for in, want := range map[string]string{
		api: api,
		"https://api.github.com/repos/o/r/releases":                   api,
		"https://api.github.com/repos/o/r/releases/":                  api,
		"https://api.github.com/repos/o/r/releases/tags/v0.1.0-test1": api,
		"https://api.github.com/repos/o/r/releases/123456":            api, // a draft's API URL
		"https://github.com/o/r/releases":                             api,
		"https://github.com/o/r/releases/latest":                      api,
		"https://github.com/o/r/releases/tag/v0.1.0-test1":            api,
		"http://127.0.0.1:8080/repos/o/r/releases/tags/v1":            "http://127.0.0.1:8080/repos/o/r/releases/latest",
		"https://example.invalid/feed.json":                           "https://example.invalid/feed.json",
		"https://git.example/api/v1/repos/o/r/releases/latest":        "https://git.example/api/v1/repos/o/r/releases/latest",
		"https://gitlab.example/o/r/releases":                         "https://gitlab.example/o/r/releases",
	} {
		if got := NormalizeFeed(in); got != want {
			t.Errorf("NormalizeFeed(%s) = %s, want %s", in, got, want)
		}
	}
}

// A config saved by an older build: its feed (here the 0.1.0 test release's
// tag URL) is rewritten to .../releases/latest so the beta channel works.
func TestOldConfigFeedMigrated(t *testing.T) {
	old := DefaultUpdateFeed
	t.Cleanup(func() { DefaultUpdateFeed = old })
	DefaultUpdateFeed = "https://api.github.com/repos/o/r/releases/latest"
	p := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(p, []byte("servers: []\nupdate_feed: https://api.github.com/repos/o/r/releases/tags/v0.1.0-test1\nagent:\n  auto_sync: true\n"), 0o644)
	c, err := LoadFrom(p)
	if err != nil || c.UpdateFeed != DefaultUpdateFeed || !strings.Contains(c.FeedNote, "migrated from") {
		t.Fatalf("%v %q %q", err, c.UpdateFeed, c.FeedNote)
	}
	// saving drops it (it is now the default)
	if err := c.SaveTo(p); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "update_feed") {
		t.Fatalf("default feed saved:\n%s", b)
	}
}

// Saving must not pin the build's default feed: a later build's default wins.
func TestSaveOmitsDefaultFeed(t *testing.T) {
	old := DefaultUpdateFeed
	t.Cleanup(func() { DefaultUpdateFeed = old })
	DefaultUpdateFeed = "https://api.github.com/repos/old/r/releases/latest"
	p := filepath.Join(t.TempDir(), "config.yaml")
	c, _ := LoadFrom(p)
	c.Servers = []Server{{Name: "Home", URL: "https://m.example", Username: "j"}}
	if err := c.SaveTo(p); err != nil {
		t.Fatal(err)
	}
	DefaultUpdateFeed = "https://api.github.com/repos/new/r/releases/latest"
	if c, _ = LoadFrom(p); c.UpdateFeed != DefaultUpdateFeed || c.FeedNote != "build default" {
		t.Fatalf("feed %q (%s)", c.UpdateFeed, c.FeedNote)
	}
	// a feed the user set by hand is kept
	c.UpdateFeed = "https://git.example/api/v1/repos/o/r/releases/latest"
	c.SaveTo(p)
	if c, _ = LoadFrom(p); c.UpdateFeed != "https://git.example/api/v1/repos/o/r/releases/latest" || c.FeedNote != "config.yaml" {
		t.Fatalf("custom feed %q (%s)", c.UpdateFeed, c.FeedNote)
	}
}

func TestChannelSource(t *testing.T) {
	if s := (&Config{}).ChannelSource(); s != "build default" {
		t.Fatal(s)
	}
	if s := (&Config{Channel: ChannelStable}).ChannelSource(); s != "config.yaml" {
		t.Fatal(s)
	}
}

func TestDevicePodcasts(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".quaver"), 0o755)
	os.WriteFile(DevicePath(dir), []byte("name: X\n"), 0o644)
	d, err := LoadDevice(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := d.Podcasts
	if !p.Enabled || p.Shows != "all" || p.Selected == nil || len(p.Selected) != 0 || p.Keep != 2 || !p.RemovePlayed {
		t.Fatalf("defaults: %+v", p)
	}
	if !p.Wants("https://a/feed") {
		t.Fatal("all")
	}
	// a partial block keeps the other defaults
	os.WriteFile(DevicePath(dir), []byte("podcasts: {shows: selected, selected: [\"https://a/feed/\"], keep: 3}\n"), 0o644)
	if d, err = LoadDevice(dir); err != nil {
		t.Fatal(err)
	}
	p = d.Podcasts
	if !p.Enabled || p.Keep != 3 || !p.RemovePlayed || !p.Wants("HTTPS://a/feed") || p.Wants("https://b/feed") {
		t.Fatalf("%+v", p)
	}
	p.Enabled = false
	if p.Wants("https://a/feed") {
		t.Fatal("disabled")
	}
	d.Podcasts.RemovePlayed = false
	if err := d.Save(dir); err != nil {
		t.Fatal(err)
	}
	if d, _ = LoadDevice(dir); d.Podcasts.RemovePlayed || d.Podcasts.Keep != 3 {
		t.Fatalf("%+v", d.Podcasts)
	}
	for _, bad := range []string{"podcasts: {shows: some}", "podcasts: {keep: 0}", "podcasts: {keep: -2}",
		"podcasts: {keep: 51}", "podcasts: {selected: [\"Show A\"]}", "podcasts: {enabled: maybe}"} {
		os.WriteFile(DevicePath(dir), []byte(bad+"\n"), 0o644)
		if _, err := LoadDevice(dir); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}

func TestPodcastSubscriptions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	c, _ := LoadFrom(p)
	if c.Podcasts.Cache || len(c.Podcasts.Subscriptions) != 0 {
		t.Fatalf("%+v", c.Podcasts)
	}
	if !c.Podcasts.Subscribe(" Show A ", "https://a.example/feed") || c.Podcasts.Subscribe("again", "HTTPS://a.example/feed/") ||
		!c.Podcasts.Subscribe("Show B", "https://b.example/rss") {
		t.Fatal("subscribe")
	}
	c.Podcasts.Cache = true
	if err := c.SaveTo(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "podcasts:\n    subscriptions:\n        - title: Show A\n          feed_url: https://a.example/feed\n") {
		t.Fatalf("%s", b)
	}
	c, _ = LoadFrom(p)
	if !c.Podcasts.Cache || len(c.Podcasts.Subscriptions) != 2 || c.Podcasts.FindSubscription("show b") != 1 ||
		c.Podcasts.FindSubscription("https://a.example/feed/") != 0 || c.Podcasts.FindSubscription("Show C") != -1 {
		t.Fatalf("%+v", c.Podcasts)
	}
	if s, ok := c.Podcasts.Unsubscribe("SHOW A"); !ok || s.FeedURL != "https://a.example/feed" || len(c.Podcasts.Subscriptions) != 1 {
		t.Fatal(s, ok)
	}
	if _, ok := c.Podcasts.Unsubscribe("Show A"); ok {
		t.Fatal("twice")
	}
}
