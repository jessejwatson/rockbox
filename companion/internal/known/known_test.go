// SPDX-License-Identifier: GPL-2.0-or-later
package known

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/devsettings"
)

func newCard(t *testing.T, name string) (string, *config.Device) {
	t.Helper()
	mount := filepath.Join(t.TempDir(), name)
	d := config.NewDevice(name)
	if err := d.Save(mount); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(devsettings.ConfigPath(mount)), 0o755)
	os.WriteFile(devsettings.ConfigPath(mount), []byte("backlight timeout: 15\n"), 0o644)
	return mount, d
}

func clock(t0 time.Time) (func() time.Time, *time.Time) {
	now := t0
	return func() time.Time { return now }, &now
}

func TestSeenFindForget(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml")}
	now, set := clock(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	r.Now = now
	mount, d := newCard(t, "Kitchen")
	if _, err := r.Seen(mount); err != nil {
		t.Fatal(err)
	}
	c, err := r.Find("kitchen")
	if err != nil || c.ID != d.ID || c.Mount != mount || c.Device.Name != "Kitchen" {
		t.Fatalf("find: %+v %v", c, err)
	}
	if v, _, _ := c.PlayerState().Value("backlight timeout"); v != "15" {
		t.Fatalf("player copy: %q", v)
	}
	if _, err := r.Find(d.ID[:8]); err != nil {
		t.Fatalf("by id prefix: %v", err)
	}
	// last seen moves only every SeenEvery unless something changed
	*set = set.Add(10 * time.Second)
	r.Seen(mount)
	if c, _ := r.Get(d.ID); !c.LastSeen.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("last seen rewritten: %v", c.LastSeen)
	}
	*set = set.Add(time.Minute)
	r.Seen(mount)
	if c, _ := r.Get(d.ID); !c.LastSeen.Equal(*set) {
		t.Fatalf("last seen not updated: %v", c.LastSeen)
	}
	if err := r.Forget(d.ID); err != nil {
		t.Fatal(err)
	}
	if cs, _ := r.Cards(); len(cs) != 0 {
		t.Fatalf("still known: %v", cs)
	}
	if _, err := os.Stat(config.DevicePath(mount)); err != nil {
		t.Fatal("forget touched the card")
	}
}

func TestPendingAppliedAtNextConnect(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml")}
	mount, d := newCard(t, "Car")
	r.Seen(mount)

	// unplugged: edit device and player settings on this computer
	c, _ := r.Get(d.ID)
	ed := c.PendingDevice()
	ed.Transcode.Format, ed.Podcasts.Keep = "opus", 5
	if err := r.QueueDevice(d.ID, ed); err != nil {
		t.Fatal(err)
	}
	if err := r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "30"}}); err != nil {
		t.Fatal(err)
	}
	c, _ = r.Get(d.ID)
	if got := strings.Join(c.Pending.Fields, ","); got != "podcasts.keep,transcode.format" {
		t.Fatalf("fields: %s", got)
	}
	if v, p, _ := c.PlayerState().Value("backlight timeout"); v != "30" || !p {
		t.Fatalf("player pending: %q %v", v, p)
	}
	if err := r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "nonsense"}}); err == nil {
		t.Fatal("invalid value queued")
	}

	// meanwhile another computer changed other fields (and one we edited)
	other, _ := config.LoadDevice(mount)
	other.Lyrics, other.ArtSize, other.Transcode.Format = false, 320, "mp3"
	other.Save(mount)

	var logs bytes.Buffer
	a, err := r.Apply(mount, slog.New(slog.NewTextHandler(&logs, nil)))
	if note := a.Note; err != nil || !strings.Contains(note, "2 device settings and 1 player setting") {
		t.Fatalf("apply: %q %v", note, err)
	}
	got, _ := config.LoadDevice(mount)
	if got.Transcode.Format != "opus" || got.Podcasts.Keep != 5 || got.Lyrics || got.ArtSize != 320 || got.ID != d.ID {
		t.Fatalf("merged device.yaml: %+v", got)
	}
	if !strings.Contains(logs.String(), "changed on the card") {
		t.Fatalf("no log of the other computer's change:\n%s", logs.String())
	}
	s, _ := devsettings.Read(mount)
	if v, _ := s.Pending.Get("backlight timeout"); v != "30" {
		t.Fatalf("pending-settings.cfg: %v", s.Pending)
	}
	c, _ = r.Get(d.ID)
	if c.HasPending() || c.Device.Transcode.Format != "opus" {
		t.Fatalf("not cleared or copy stale: %+v", c.Pending)
	}
	if a, _ := r.Apply(mount, nil); a.Note != "" {
		t.Fatalf("applied twice: %s", a.Note)
	}
}

func TestEditBackDropsPending(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml")}
	mount, d := newCard(t, "Den")
	r.Seen(mount)
	c, _ := r.Get(d.ID)
	ed := c.PendingDevice()
	ed.Lyrics = !ed.Lyrics
	r.QueueDevice(d.ID, ed)
	ed.Lyrics = !ed.Lyrics
	r.QueueDevice(d.ID, ed)
	r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "15"}}) // what it has
	if c, _ := r.Get(d.ID); c.HasPending() {
		t.Fatalf("pending: %+v", c.Pending)
	}
}

func TestSyncedAndLeft(t *testing.T) {
	now, set := clock(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml"), Now: now}
	mount, d := newCard(t, "Bike")
	if err := r.Synced(mount, d.ID, "added 3", false); err != nil {
		t.Fatal(err)
	}
	*set = set.Add(time.Hour)
	r.Left([]string{d.ID})
	c, _ := r.Get(d.ID)
	if c.LastResult != "added 3" || c.LastFailed || !c.LastSync.Equal(now().Add(-time.Hour)) || !c.LastSeen.Equal(now()) {
		t.Fatalf("%+v", c)
	}
	os.RemoveAll(mount) // gone: still recorded by id
	if err := r.Synced(mount, d.ID, "failed: unplugged", true); err != nil {
		t.Fatal(err)
	}
	if c, _ := r.Get(d.ID); !c.LastFailed || c.LastResult != "failed: unplugged" {
		t.Fatalf("%+v", c)
	}
}

func TestCardWithoutIDKeepsOne(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml")}
	mount := filepath.Join(t.TempDir(), "Old")
	os.MkdirAll(filepath.Dir(config.DevicePath(mount)), 0o755)
	os.WriteFile(config.DevicePath(mount), []byte("name: Old\n"), 0o644)
	r.Seen(mount)
	r.Seen(mount)
	if cs, _ := r.Cards(); len(cs) != 1 {
		t.Fatalf("%d cards", len(cs))
	}
}
