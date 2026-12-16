// SPDX-License-Identifier: GPL-2.0-or-later
package device

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/device/fakeudisks"
)

func TestBlocks(t *testing.T) {
	f := fakeudisks.New(t)
	f.Player()
	f.Stick()
	bs, err := Sys{Root: f.Root}.Blocks()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]BlockDev{}
	for _, b := range bs {
		got[b.Name] = b
	}
	if len(bs) != 3 || got["sdb"].Name != "" || got["nvme0n1"].Name != "" {
		t.Fatalf("%+v", bs)
	}
	p := got["sdb1"]
	if p.Dev != "/dev/sdb1" || p.Disk != "sdb" || p.USBID != PlayerUSBID || !p.Removable || p.FSType != "vfat" ||
		p.Label != "QUAVER" || p.UUID != "1234-ABCD" || p.Mount != "" || !p.Player() || !p.mountable() {
		t.Fatalf("player %+v", p)
	}
	s := got["sdc1"]
	if s.USBID != "0781:5581" || s.Player() || !s.mountable() {
		t.Fatalf("stick %+v", s)
	}
	n := got["nvme0n1p1"]
	if n.USBID != "" || n.Mount != "/" || n.mountable() {
		t.Fatalf("nvme %+v", n)
	}
}

// B1-T55: the player is mounted when it's plugged in, once; a stick
// without a card is mounted to look and unmounted; a card already mounted
// (a desktop's) is left alone; unplugged, it's mounted again next time.
func TestMounterMountsThePlayer(t *testing.T) {
	f := fakeudisks.New(t)
	u := &fakeudisks.Udisks{Sys: f, Card: map[string]bool{}}
	var log bytes.Buffer
	m := &Mounter{Sys: Sys{Root: f.Root}, Run: u.Run, Log: slog.New(slog.NewTextHandler(&log, nil))}
	ctx := context.Background()
	if mps := m.Scan(ctx); len(mps) != 0 || len(u.Calls()) != 0 {
		t.Fatalf("nothing plugged in: %v %v", mps, u.Calls())
	}
	f.Player()
	f.Stick()
	mps := m.Scan(ctx)
	want := filepath.Join(f.Media, "sdb1")
	if len(mps) != 1 || mps[0] != want {
		t.Fatalf("mounts %v, calls %v\n%s", mps, u.Calls(), log.String())
	}
	if r := m.Roots(); len(r) != 1 || r[0] != f.Media {
		t.Fatal(r)
	}
	wantCalls := []string{
		"udisksctl mount -b /dev/sdb1 --no-user-interaction",
		"udisksctl mount -b /dev/sdc1 --no-user-interaction",
		"udisksctl unmount -b /dev/sdc1 --no-user-interaction",
	}
	if strings.Join(u.Calls(), "|") != strings.Join(wantCalls, "|") {
		t.Fatalf("calls %q", u.Calls())
	}
	// the next polls: nothing more
	m.Scan(ctx)
	m.Scan(ctx)
	if len(u.Calls()) != 3 {
		t.Fatalf("mounted again: %q", u.Calls())
	}
	// ejected (unmounted) but still there: not mounted again
	u.Run(ctx, "udisksctl", "unmount", "-b", "/dev/sdb1")
	n := len(u.Calls())
	if mps := m.Scan(ctx); len(mps) != 0 || len(u.Calls()) != n {
		t.Fatalf("mounted an ejected card again: %v %q", mps, u.Calls()[n:])
	}
	// unplugged and plugged in again between two looks (a new diskseq):
	// mounted again
	f.Unplug("sdb", "sdb1")
	f.Player()
	if mps := m.Scan(ctx); len(mps) != 1 || len(u.Calls()) != n+1 {
		t.Fatalf("replugged between two looks: %v %q", mps, u.Calls()[n:])
	}
	u.Run(ctx, "udisksctl", "unmount", "-b", "/dev/sdb1")
	m.Scan(ctx)
	// unplugged: forgotten; plugged in again: mounted again
	f.Unplug("sdb", "sdb1", "sdc", "sdc1")
	if mps := m.Scan(ctx); len(mps) != 0 {
		t.Fatal(mps)
	}
	f.Player()
	if mps := m.Scan(ctx); len(mps) != 1 {
		t.Fatalf("plugged in again: %v %q", mps, u.Calls())
	}
	// a card the desktop mounted is left alone (/proc/mounts may name it
	// by a link)
	f2 := fakeudisks.New(t)
	f2.Player()
	f2.Write("proc/mounts", "/dev/disk/by-uuid/1234-ABCD /media/me/QUAVER vfat rw 0 0\n")
	u2 := &fakeudisks.Udisks{Sys: f2}
	m2 := &Mounter{Sys: Sys{Root: f2.Root}, Run: u2.Run}
	if mps := m2.Scan(ctx); len(mps) != 0 || len(u2.Calls()) != 0 {
		t.Fatalf("mounted an already mounted card: %v %v", mps, u2.Calls())
	}
}

// udisks refusing (no polkit rule for a session that isn't a desktop's):
// said once, with what to do, and not tried at every poll.
func TestMounterNotAuthorized(t *testing.T) {
	f := fakeudisks.New(t)
	f.Player()
	u := &fakeudisks.Udisks{Sys: f, Deny: true}
	var log bytes.Buffer
	m := &Mounter{Sys: Sys{Root: f.Root}, Run: u.Run, Log: slog.New(slog.NewTextHandler(&log, nil))}
	for range 3 {
		if mps := m.Scan(context.Background()); len(mps) != 0 {
			t.Fatal(mps)
		}
	}
	if len(u.Calls()) != 1 || strings.Count(log.String(), "refused") != 1 || !strings.Contains(log.String(), "50-quaver.rules") {
		t.Fatalf("calls %q\n%s", u.Calls(), log.String())
	}
}

// No udisks: said once, with the install command and the alternative.
func TestMounterNoUdisks(t *testing.T) {
	f := fakeudisks.New(t)
	f.Player()
	var log bytes.Buffer
	calls := 0
	m := &Mounter{Sys: Sys{Root: f.Root}, Log: slog.New(slog.NewTextHandler(&log, nil)),
		Run: func(context.Context, string, ...string) ([]byte, error) { calls++; return nil, ErrNoUdisks }}
	m.Scan(context.Background())
	m.Scan(context.Background())
	if calls != 1 || !strings.Contains(log.String(), "apt install udisks2") {
		t.Fatalf("%d\n%s", calls, log.String())
	}
}

// Without a udev database (a minimal system), the player is still known by
// its USB id; another disk of unknown filesystem isn't touched.
func TestBlocksWithoutUdev(t *testing.T) {
	f := fakeudisks.New(t)
	f.Player()
	f.Stick()
	os.RemoveAll(filepath.Join(f.Root, "run/udev"))
	bs, _ := Sys{Root: f.Root}.Blocks()
	for _, b := range bs {
		switch b.Name {
		case "sdb1":
			if !b.mountable() || b.FSType != "" {
				t.Fatalf("%+v", b)
			}
		case "sdc1":
			if b.mountable() {
				t.Fatalf("%+v", b)
			}
		}
	}
}

func TestHasDesktop(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	yes := func(string) bool { return true }
	no := func(string) bool { return false }
	for _, c := range []struct {
		env    map[string]string
		exists func(string) bool
		want   bool
	}{
		{map[string]string{}, yes, false},                                    // ssh to a server
		{map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}, yes, false}, // a lingering user service
		{map[string]string{"DISPLAY": ":0", "DBUS_SESSION_BUS_ADDRESS": "unix:x"}, no, true},
		{map[string]string{"WAYLAND_DISPLAY": "wayland-0", "XDG_RUNTIME_DIR": "/run/user/1000"}, yes, true},
		{map[string]string{"DISPLAY": ":0"}, no, false},
	} {
		if got := HasDesktop(env(c.env), c.exists); got != c.want {
			t.Errorf("%v: %v", c.env, got)
		}
	}
}
