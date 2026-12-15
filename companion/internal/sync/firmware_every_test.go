// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"path/filepath"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/firmware"
	"quaver/internal/firmware/fakefeed"
)

// B1-T24: betas come out several times an hour. A sync finds the card up to
// date; ten minutes later the feed has a newer beta, and the next sync (the
// next plug-in) installs it.
func TestFirmwareAutoNewBetaSoonAfterCheck(t *testing.T) {
	e := newEnv(t)
	e.fwCard("0.2.0-beta.117+6fd0cee")
	f := fakefeed.New(t, "v0.2.0-beta.117")
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	a := &firmware.Auto{HTTP: f.Client(), Feed: f.URL(), Channel: config.ChannelBeta,
		Cache: filepath.Join(t.TempDir(), "firmware-check.json"), Now: func() time.Time { return now }}
	if r, err, _, _ := e.fwRun(a.Update); err != nil || r.Firmware != "" {
		t.Fatalf("first sync: %+v, %v", r, err)
	}
	f.Lock()
	f.Tag = "v0.2.0-beta.118"
	f.Unlock()
	now = now.Add(10 * time.Minute)
	r, err, _, note := e.fwRun(a.Update)
	if err != nil || r.Firmware != "0.2.0-beta.118" {
		t.Fatalf("second sync didn't install beta.118: %+v, %v (%q)", r, err, note)
	}
	if v := device.FirmwareVersion(e.card); v != "0.2.0-beta.118" {
		t.Fatalf("card says %q", v)
	}
	if c, _ := f.Counts(); c != 2 {
		t.Fatalf("%d feed checks for 2 syncs", c)
	}
}
