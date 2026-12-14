// SPDX-License-Identifier: GPL-2.0-or-later
package firmware_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/firmware"
	"quaver/internal/firmware/fakefeed"
)

// B1-T21: the automatic update before a sync, against a fake feed.

// card is a card with Quaver firmware version (none if "").
func card(t *testing.T, version string) string {
	t.Helper()
	mount := t.TempDir()
	if version != "" {
		p := filepath.Join(mount, ".rockbox", "quaver.version")
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(version+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(mount, ".rockbox", "config.cfg"), []byte("mine"), 0o644)
	}
	return mount
}

// clock is a settable time.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newAuto(t *testing.T, f *fakefeed.Feed, c *clock) *firmware.Auto {
	return &firmware.Auto{HTTP: http.DefaultClient, Feed: f.URL(), Channel: config.ChannelStable,
		Cache: filepath.Join(t.TempDir(), "firmware-check.json"), Now: c.now}
}

func TestAutoInstallsNewer(t *testing.T) {
	f := fakefeed.New(t, "v0.3.0")
	mount := card(t, "0.2.0")
	up, err := newAuto(t, f, &clock{time.Now()}).Run(context.Background(), mount)
	if err != nil {
		t.Fatal(err)
	}
	if up.From != "0.2.0" || up.Latest != "0.3.0" || up.Installed != "0.3.0" {
		t.Fatalf("update %+v", up)
	}
	if v := device.FirmwareVersion(mount); v != "0.3.0" {
		t.Fatalf("card says %q", v)
	}
	if b, _ := os.ReadFile(filepath.Join(mount, ".rockbox", "rockbox.erosq")); string(b) != "firmware 0.3.0" {
		t.Fatalf("rockbox.erosq = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(mount, ".rockbox", "config.cfg")); string(b) != "mine" {
		t.Fatalf("config.cfg replaced: %q", b)
	}
}

// Never the same release again, never an older one, and never onto a card
// whose version isn't known: no download at all.
func TestAutoSameOlderUnknown(t *testing.T) {
	for _, cardVersion := range []string{"0.3.0", "0.3.1", "0.4.0-beta.2", ""} {
		f := fakefeed.New(t, "v0.3.0")
		mount := card(t, cardVersion)
		up, err := newAuto(t, f, &clock{time.Now()}).Run(context.Background(), mount)
		if err != nil || up.Installed != "" {
			t.Fatalf("card %q: %+v, %v", cardVersion, up, err)
		}
		if _, dl := f.Counts(); dl != 0 {
			t.Fatalf("card %q: downloaded %d times", cardVersion, dl)
		}
		if v := device.FirmwareVersion(mount); v != cardVersion {
			t.Fatalf("card %q now says %q", cardVersion, v)
		}
	}
}

// The feed is asked at most once an hour (for the same feed and channel); a
// card plugged in meanwhile uses the last answer, and still updates.
func TestAutoRateLimit(t *testing.T) {
	f := fakefeed.New(t, "v0.3.0")
	c := &clock{time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)}
	a := newAuto(t, f, c)
	ctx := context.Background()

	if _, err := a.Run(ctx, card(t, "0.3.0")); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(59 * time.Minute)
	up, err := a.Run(ctx, card(t, "0.2.0"))
	if err != nil || !up.Cached || up.Installed != "0.3.0" {
		t.Fatalf("cached run: %+v, %v", up, err)
	}
	if checks, _ := f.Counts(); checks != 1 {
		t.Fatalf("%d feed checks within the hour", checks)
	}
	c.t = c.t.Add(2 * time.Minute)
	if up, err := a.Run(ctx, card(t, "0.3.0")); err != nil || up.Cached {
		t.Fatalf("after an hour: %+v, %v", up, err)
	}
	if checks, _ := f.Counts(); checks != 2 {
		t.Fatalf("%d feed checks after an hour", checks)
	}
	// another channel is another question
	a.Channel = config.ChannelBeta
	if up, err := a.Run(ctx, card(t, "0.3.0")); err != nil || up.Cached {
		t.Fatalf("other channel: %+v, %v", up, err)
	}
	if checks, _ := f.Counts(); checks != 3 {
		t.Fatalf("%d feed checks after a channel change", checks)
	}
	// a clock set back doesn't freeze the cache
	c.t = c.t.Add(-24 * time.Hour)
	if up, _ := a.Run(ctx, card(t, "0.3.0")); up.Cached {
		t.Fatal("a check from the future was reused")
	}
}

// A failed check is an error once, then isn't asked again for the hour
// (plugging in again doesn't hammer a feed that's refusing).
func TestAutoFeedFailure(t *testing.T) {
	f := fakefeed.New(t, "v0.3.0")
	f.Status = http.StatusForbidden
	c := &clock{time.Now()}
	a := newAuto(t, f, c)
	mount := card(t, "0.2.0")
	_, err := a.Run(context.Background(), mount)
	var ae *firmware.AutoError
	var he *firmware.HTTPError
	if !errors.As(err, &ae) || ae.Stage != firmware.StageCheck || !errors.As(err, &he) || he.Status != 403 {
		t.Fatalf("err = %v", err)
	}
	up, err := a.Run(context.Background(), mount)
	if err != nil || up.Installed != "" || !up.Cached {
		t.Fatalf("second run: %+v, %v", up, err)
	}
	if checks, _ := f.Counts(); checks != 1 {
		t.Fatalf("%d checks", checks)
	}
}

func TestAutoChecksumFailure(t *testing.T) {
	f := fakefeed.New(t, "v0.3.0")
	f.Corrupt = true
	mount := card(t, "0.2.0")
	_, err := newAuto(t, f, &clock{time.Now()}).Run(context.Background(), mount)
	var ae *firmware.AutoError
	if !errors.As(err, &ae) || ae.Stage != firmware.StageVerify || ae.Version != "0.3.0" ||
		!strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v", err)
	}
	if v := device.FirmwareVersion(mount); v != "0.2.0" {
		t.Fatalf("installed anyway: %q", v)
	}
	if _, err := os.Stat(filepath.Join(mount, ".rockbox", "rockbox.erosq")); err == nil {
		t.Fatal("a file was written")
	}
}

func TestAutoInstallFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to a read-only folder")
	}
	f := fakefeed.New(t, "v0.3.0")
	mount := card(t, "0.2.0")
	rb := filepath.Join(mount, ".rockbox")
	os.Chmod(rb, 0o555)
	t.Cleanup(func() { os.Chmod(rb, 0o755) })
	_, err := newAuto(t, f, &clock{time.Now()}).Run(context.Background(), mount)
	var ae *firmware.AutoError
	if !errors.As(err, &ae) || ae.Stage != firmware.StageInstall {
		t.Fatalf("err = %v", err)
	}
	if v := device.FirmwareVersion(mount); v != "0.2.0" {
		t.Fatalf("card says %q", v)
	}
}

// Hook reads config.yaml at each sync: off asks nothing.
func TestHookOff(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	f := fakefeed.New(t, "v0.3.0")
	cfg := config.Defaults()
	cfg.UpdateFeed = f.URL()
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	hook := firmware.Hook(nil)
	mount := card(t, "0.2.0")
	if up, err := hook(context.Background(), mount); up != nil || err != nil {
		t.Fatalf("off: %+v, %v", up, err)
	}
	if checks, _ := f.Counts(); checks != 0 {
		t.Fatalf("off asked the feed %d times", checks)
	}
	cfg.AutoUpdateFirmware = true
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	up, err := hook(context.Background(), mount)
	if err != nil || up.Installed != "0.3.0" {
		t.Fatalf("on: %+v, %v", up, err)
	}
	if checked, latest, errText, ok := firmware.LastCheck(); !ok || latest != "0.3.0" || errText != "" || checked.IsZero() {
		t.Fatalf("LastCheck = %v %q %q %v", checked, latest, errText, ok)
	}
}
