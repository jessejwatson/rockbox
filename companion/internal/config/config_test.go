// SPDX-License-Identifier: GPL-2.0-or-later
package config

import (
	"os"
	"path/filepath"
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
