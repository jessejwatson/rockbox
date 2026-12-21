// SPDX-License-Identifier: GPL-2.0-or-later
package known

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/devsettings"
)

// USA-T12: a player setting queued on a computer while the card was
// unplugged is written at the next sync only if the player didn't change
// it since that computer last saw it. No clock is used: the computer's here
// is decades off, and the player's isn't read at all.

// onPlayer sets the card's config.cfg, as the player saves it.
func onPlayer(t *testing.T, mount, cfg string) {
	t.Helper()
	if err := os.WriteFile(devsettings.ConfigPath(mount), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

func queued(t *testing.T, mount string) devsettings.File {
	t.Helper()
	s, err := devsettings.Read(mount)
	if err != nil {
		t.Fatal(err)
	}
	return s.Pending
}

func offClock() func() time.Time {
	now, _ := clock(time.Date(1971, 2, 3, 4, 5, 6, 0, time.UTC))
	return now
}

// The player changed the setting after this computer queued its change:
// the player's is kept, and said.
func TestNewestPlayerWins(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml"), Now: offClock()}
	mount, d := newCard(t, "Car") // backlight timeout: 15
	r.Seen(mount)
	if err := r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "30"}, {Name: "appearance theme", Value: "orbit"}}); err != nil {
		t.Fatal(err)
	}
	// unplugged, the player changes the timeout (to 60) and leaves the theme
	onPlayer(t, mount, "backlight timeout: 60\n")
	a, err := r.Apply(mount, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Kept) != 1 || a.Kept[0].Name != "backlight timeout" || a.Kept[0].Player != "60" || a.Kept[0].Computer != "30" {
		t.Fatalf("kept: %+v", a.Kept)
	}
	if !strings.Contains(a.Note, "1 player setting") || !strings.Contains(a.Note, "Kept the player's newer Screen › Timeout") {
		t.Fatalf("note: %q", a.Note)
	}
	q := queued(t, mount)
	if _, ok := q.Get("backlight timeout"); ok {
		t.Fatalf("the older change was queued: %v", q)
	}
	if v, _ := q.Get("appearance theme"); v != "orbit" {
		t.Fatalf("the theme, unchanged on the player, wasn't queued: %v", q)
	}
	c, _ := r.Get(d.ID)
	if c.HasPending() || len(c.Kept) != 1 {
		t.Fatalf("%+v %+v", c.Pending, c.Kept)
	}
	// a new change on this computer clears what was said
	r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "30"}})
	if c, _ := r.Get(d.ID); len(c.Kept) != 0 {
		t.Fatalf("still said: %+v", c.Kept)
	}
}

// The reverse: the player changed it first, this computer saw that (a
// sync), and then changed it: this computer's is newer, and is queued.
func TestNewestComputerWins(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml"), Now: offClock()}
	mount, d := newCard(t, "Car")
	onPlayer(t, mount, "backlight timeout: 60\n") // the player's change
	r.Seen(mount)                                 // seen at a sync
	r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "30"}})
	a, err := r.Apply(mount, nil)
	if err != nil || len(a.Kept) != 0 {
		t.Fatal(a, err)
	}
	if v, _ := queued(t, mount).Get("backlight timeout"); v != "30" {
		t.Fatalf("not queued: %v", queued(t, mount))
	}
}

// A setting at its default isn't in config.cfg: setting it on the player
// is a change too, and so is putting it back to the default.
func TestNewestDefaults(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml"), Now: offClock()}
	mount, d := newCard(t, "Car") // no theme line: the default
	r.Seen(mount)
	r.QueuePlayer(d.ID, devsettings.File{{Name: "appearance theme", Value: "orbit"}, {Name: "backlight timeout", Value: "30"}})
	onPlayer(t, mount, "appearance theme: line\n") // theme set; the timeout back to its default
	a, _ := r.Apply(mount, nil)
	if len(a.Kept) != 2 {
		t.Fatalf("kept: %+v", a.Kept)
	}
	if got := KeptSummary(a.Kept); got != "Kept the player's newer Theme (Line) and Screen › Timeout (its default)" {
		t.Fatal(got)
	}
	if q := queued(t, mount); len(q) != 0 {
		t.Fatalf("queued: %v", q)
	}
}

// The player changed it to the value queued here: nothing to do, nothing said.
func TestNewestSameValue(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml"), Now: offClock()}
	mount, d := newCard(t, "Car")
	r.Seen(mount)
	r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "30"}})
	onPlayer(t, mount, "backlight timeout: 30\n")
	a, _ := r.Apply(mount, nil)
	if len(a.Kept) != 0 || len(queued(t, mount)) != 0 {
		t.Fatalf("%+v %v", a, queued(t, mount))
	}
}

// Between computers: B changes the setting and syncs; A had queued an
// older change from what it saw before. At A's sync, B's (now the
// player's) is kept, whether the player has applied B's pending file yet
// or not.
func TestNewestTwoComputers(t *testing.T) {
	for _, applied := range []bool{true, false} {
		ra := &Registry{Path: filepath.Join(t.TempDir(), "a.yaml"), Now: offClock()}
		rb := &Registry{Path: filepath.Join(t.TempDir(), "b.yaml"), Now: offClock()}
		mount, d := newCard(t, "Car")
		ra.Seen(mount)
		rb.Seen(mount)
		ra.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "30"}})
		rb.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "60"}})
		if _, err := rb.Apply(mount, nil); err != nil {
			t.Fatal(err)
		}
		if applied { // the player applied B's file, and saved
			os.Remove(devsettings.PendingPath(mount))
			onPlayer(t, mount, "backlight timeout: 60\n")
		}
		a, err := ra.Apply(mount, nil)
		if err != nil || len(a.Kept) != 1 || a.Kept[0].Player != "60" {
			t.Fatalf("applied %v: %+v %v", applied, a, err)
		}
		if v, _ := queued(t, mount).Get("backlight timeout"); !applied && v != "60" {
			t.Fatalf("B's pending change was overwritten: %v", queued(t, mount))
		}
	}
}

// A→B→A on the player can't be seen: the change queued here applies. The
// documented limit.
func TestNewestChangedBack(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml"), Now: offClock()}
	mount, d := newCard(t, "Car")
	r.Seen(mount)
	r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "30"}})
	onPlayer(t, mount, "backlight timeout: 60\n")
	onPlayer(t, mount, "backlight timeout: 15\n")
	a, _ := r.Apply(mount, nil)
	if v, _ := queued(t, mount).Get("backlight timeout"); len(a.Kept) != 0 || v != "30" {
		t.Fatalf("%+v %v", a, queued(t, mount))
	}
}

// A change queued before USA-T12 (no seen value in cards.yaml) applies as
// it did; editing or discarding a queued change keeps what was seen.
func TestNewestOldQueueAndEdits(t *testing.T) {
	r := &Registry{Path: filepath.Join(t.TempDir(), "cards.yaml"), Now: offClock()}
	mount, d := newCard(t, "Car")
	r.Seen(mount)
	r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "30"}, {Name: "brightness", Value: "100"}})
	r.QueuePlayer(d.ID, devsettings.File{{Name: "backlight timeout", Value: "45"}}) // edited again
	r.DiscardPlayer(d.ID, "brightness")
	c, _ := r.Get(d.ID)
	if len(c.Pending.Player) != 1 || c.Pending.Player[0].Value != "45" || c.Pending.Player[0].Seen == nil ||
		*c.Pending.Player[0].Seen != (Seen{Value: "15", Set: true}) {
		t.Fatalf("%+v", c.Pending.Player)
	}
	// as an older companion left it
	r.update(func(f *file) (bool, error) {
		f.find(d.ID).Pending.Player[0].Seen = nil
		return true, nil
	})
	onPlayer(t, mount, "backlight timeout: 60\n")
	a, _ := r.Apply(mount, nil)
	if v, _ := queued(t, mount).Get("backlight timeout"); len(a.Kept) != 0 || v != "45" {
		t.Fatalf("%+v %v", a, queued(t, mount))
	}
}
