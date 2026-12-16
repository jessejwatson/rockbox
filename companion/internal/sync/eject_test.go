// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"os"
	"testing"
	"time"

	"quaver/internal/device"
	"quaver/internal/usbstatus"
)

// B1-T72: when the sync ejects the card, the USB status block on it
// already says the sync is done (written and flushed), and the lock is
// gone: the player shows "Sync complete" and, once ejected, "Safe to
// unplug".
func TestEjectAfterTheDoneBlock(t *testing.T) {
	e := newEnv(t)
	e.dev.EjectWhenDone = true
	e.save()
	usbCard(t, e, time.Millisecond)
	var at []string
	d := e.deps()
	d.Eject = func(mount string) error {
		b, _, _, err := usbstatus.Read(usbstatus.Path(mount))
		if err != nil {
			t.Error(err)
		}
		at = append(at, b.State.String())
		if _, err := os.Stat(device.LockPath(mount)); err == nil {
			t.Error("still locked at the eject")
		}
		return nil
	}
	s, err := Open(context.Background(), e.card, e.srv.Client(), d, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	if err != nil || len(at) != 1 || at[0] != usbstatus.Done.String() {
		t.Fatalf("%v: ejected %d times, the block saying %v", err, len(at), at)
	}
	// a failed eject (not ejected) doesn't fail the sync
	d.Eject = func(string) error { return device.ErrNotEjected }
	s, err = Open(context.Background(), e.card, e.srv.Client(), d, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Prepare(context.Background())
	r, err = s.Execute(context.Background())
	s.Finish(false, r, err)
	if err != nil {
		t.Fatal(err)
	}
}
