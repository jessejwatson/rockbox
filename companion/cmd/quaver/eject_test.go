// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/device"
)

// B1-T72: quaver eject ejects without powering off unless asked; never
// while a sync holds the card.
func TestEjectCommand(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	card := t.TempDir()
	if err := config.NewDevice("Kitchen").Save(card); err != nil {
		t.Fatal(err)
	}
	var got []device.EjectOptions
	var fail error
	old := ejectCard
	ejectCard = func(mount string, o device.EjectOptions) error {
		if mount != card {
			t.Errorf("ejected %s", mount)
		}
		got = append(got, o)
		return fail
	}
	t.Cleanup(func() { ejectCard = old })
	var w bytes.Buffer
	if err := ejectCmd(&w, []string{"--device", card}); err != nil || got[0].PowerOff || !strings.Contains(w.String(), "safe to unplug") {
		t.Fatal(err, got, w.String())
	}
	w.Reset()
	if err := ejectCmd(&w, []string{"--device", card, "--power-off"}); err != nil || !got[1].PowerOff || !strings.Contains(w.String(), "powered off") {
		t.Fatal(err, got, w.String())
	}
	w.Reset()
	fail = device.ErrNotEjected
	if err := ejectCmd(&w, []string{"--device", card}); err != nil || !strings.Contains(w.String(), "Unmounted") {
		t.Fatal(err, w.String())
	}
	// a sync running: not ejected
	unlock, err := device.Lock(card)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	n := len(got)
	if err := ejectCmd(&w, []string{"--device", card}); err == nil || !strings.Contains(err.Error(), "a sync is running") || len(got) != n {
		t.Fatal(err)
	}
}
