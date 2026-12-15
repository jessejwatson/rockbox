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
// whose version isn't known: no download at all. An unknown version isn't
// even checked, and says why (B1-T24).
func TestAutoSameOlderUnknown(t *testing.T) {
	for _, cardVersion := range []string{"0.3.0", "0.3.1", "0.4.0-beta.2", ""} {
		f := fakefeed.New(t, "v0.3.0")
		mount := card(t, cardVersion)
		up, err := newAuto(t, f, &clock{time.Now()}).Run(context.Background(), mount)
		if err != nil || up.Installed != "" {
			t.Fatalf("card %q: %+v, %v", cardVersion, up, err)
		}
		checks, dl := f.Counts()
		if dl != 0 {
			t.Fatalf("card %q: downloaded %d times", cardVersion, dl)
		}
		if v := device.FirmwareVersion(mount); v != cardVersion {
			t.Fatalf("card %q now says %q", cardVersion, v)
		}
		if cardVersion == "" {
			if checks != 0 || !strings.Contains(up.Skipped, "firmware version is unknown") ||
				!strings.Contains(up.Skipped, "quaver install "+mount) {
				t.Fatalf("unknown: %d checks, skipped %q", checks, up.Skipped)
			}
		} else if up.Skipped != "" || checks != 1 {
			t.Fatalf("card %q: %d checks, skipped %q", cardVersion, checks, up.Skipped)
		}
	}
}

// B1-T24: the feed is asked at every run (every sync), however soon after
// the last one: a release published meanwhile is installed. Before, an
// answer was kept for an hour, and a newer beta waited for it.
func TestAutoAsksEveryRun(t *testing.T) {
	f := fakefeed.New(t, "v0.3.0-beta.1")
	c := &clock{time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)}
	a := newAuto(t, f, c)
	a.Channel = config.ChannelBeta
	ctx := context.Background()
	mount := card(t, "0.3.0-beta.1")
	if up, err := a.Run(ctx, mount); err != nil || up.Installed != "" || up.Latest != "0.3.0-beta.1" {
		t.Fatalf("first: %+v, %v", up, err)
	}
	f.Lock()
	f.Tag = "v0.3.0-beta.2"
	f.Unlock()
	c.t = c.t.Add(time.Minute)
	up, err := a.Run(ctx, mount)
	if err != nil || up.Cached || up.Installed != "0.3.0-beta.2" {
		t.Fatalf("a minute later: %+v, %v", up, err)
	}
	if checks, _ := f.Counts(); checks != 2 {
		t.Fatalf("%d feed checks for 2 runs", checks)
	}
}

// A failed check is an error once; then, for RetryAfter, the feed isn't
// asked again (an offline computer plugging in again and again doesn't
// retry each time), and the update says why it was skipped. After that it
// asks again.
func TestAutoFeedFailure(t *testing.T) {
	for _, offline := range []bool{false, true} {
		f := fakefeed.New(t, "v0.3.0")
		if offline {
			f.Close()
		} else {
			f.Status = http.StatusForbidden
		}
		c := &clock{time.Date(2026, 12, 14, 10, 0, 0, 0, time.Local)}
		a := newAuto(t, f, c)
		mount := card(t, "0.2.0")
		_, err := a.Run(context.Background(), mount)
		var ae *firmware.AutoError
		if !errors.As(err, &ae) || ae.Stage != firmware.StageCheck {
			t.Fatalf("offline %v: err = %v", offline, err)
		}
		var he *firmware.HTTPError
		if !offline && (!errors.As(err, &he) || he.Status != 403) {
			t.Fatalf("err = %v", err)
		}
		f.Lock()
		first := f.Checks
		f.Unlock()
		for i := 0; i < 10; i++ { // plugged in again and again for 4½ minutes
			c.t = c.t.Add(27 * time.Second)
			up, err := a.Run(context.Background(), mount)
			if err != nil || up.Installed != "" || !up.Cached ||
				!strings.Contains(up.Skipped, "the check for new firmware at 10:00 failed") ||
				!strings.Contains(up.Skipped, "asks again at a sync from 10:05") {
				t.Fatalf("offline %v, run %d: %+v, %v", offline, i, up, err)
			}
		}
		if checks, _ := f.Counts(); checks != first {
			t.Fatalf("offline %v: %d more checks while backing off", offline, checks-first)
		}
		c.t = c.t.Add(time.Minute) // 10:05:30
		f.Lock()
		f.Status = 0
		f.Unlock()
		up, err := a.Run(context.Background(), mount)
		if offline {
			if !errors.As(err, &ae) || up.Cached {
				t.Fatalf("offline, after the back-off: %+v, %v", up, err)
			}
		} else if err != nil || up.Cached || up.Installed != "0.3.0" {
			t.Fatalf("after the back-off: %+v, %v", up, err)
		}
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
	if up, err := hook(context.Background(), mount, nil); up != nil || err != nil {
		t.Fatalf("off: %+v, %v", up, err)
	}
	if checks, _ := f.Counts(); checks != 0 {
		t.Fatalf("off asked the feed %d times", checks)
	}
	cfg.AutoUpdateFirmware = true
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	up, err := hook(context.Background(), mount, nil)
	if err != nil || up.Installed != "0.3.0" {
		t.Fatalf("on: %+v, %v", up, err)
	}
	if checked, latest, errText, ok := firmware.LastCheck(); !ok || latest != "0.3.0" || errText != "" || checked.IsZero() {
		t.Fatalf("LastCheck = %v %q %q %v", checked, latest, errText, ok)
	}
}
