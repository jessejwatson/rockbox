// SPDX-License-Identifier: GPL-2.0-or-later
package known

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/devsettings"
)

// TestSimCard is the companion's half of tools/quaver-settings-newest-test.sh
// (USA-T12), run against the simulator's card between its steps; skipped
// otherwise. QUAVER_SIM_CARD is the card (simdisk), QUAVER_SIM_CARDS the
// cards.yaml, and QUAVER_SIM_STEP one of:
//
//	queue NAME VALUE  see the card (plugged in), then queue NAME: VALUE as
//	                  if changed here while it's unplugged
//	apply             write what's queued to the card (as a sync does), and
//	                  print the note
func TestSimCard(t *testing.T) {
	mount, step := os.Getenv("QUAVER_SIM_CARD"), strings.Fields(os.Getenv("QUAVER_SIM_STEP"))
	if mount == "" || len(step) == 0 {
		t.Skip("for tools/quaver-settings-newest-test.sh")
	}
	r := &Registry{Path: os.Getenv("QUAVER_SIM_CARDS")}
	if _, err := os.Stat(config.DevicePath(mount)); err != nil {
		if err := config.NewDevice("Sim").Save(mount); err != nil {
			t.Fatal(err)
		}
	}
	d, err := config.LoadDevice(mount)
	if err != nil {
		t.Fatal(err)
	}
	switch step[0] {
	case "queue":
		if _, err := r.Seen(mount); err != nil {
			t.Fatal(err)
		}
		if err := r.QueuePlayer(d.ID, devsettings.File{{Name: step[1], Value: step[2]}}); err != nil {
			t.Fatal(err)
		}
	case "apply":
		a, err := r.Apply(mount, nil)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("NOTE: %s\n", a.Note)
	default:
		t.Fatal("step?", step)
	}
}
