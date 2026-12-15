// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/firmware"
	qsync "quaver/internal/sync"
	"quaver/internal/usbstatus"
)

// B1-T53: quaver install shows one bar over its steps on one line, ending
// at 100%, and the player's USB screen ends on the firmware installed.
func TestInstallShowsProgress(t *testing.T) {
	card, out := installEnv(t, "", "")
	os.MkdirAll(filepath.Join(card, ".quaver"), 0o755)
	if err := os.WriteFile(usbstatus.Path(card), make([]byte, usbstatus.FileSize), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	zipName := release(t, dir, "0.3.0")
	if err := installCmd([]string{"--zip", filepath.Join(dir, zipName), card}); err != nil {
		t.Fatal(err)
	}
	o := out.String()
	for _, want := range []string{"Checking the download", "Copying", "Verifying", "100%  Installed 0.3.0+abc1234 (1 files)\n",
		"Installed 0.3.0+abc1234 (1 files). Your settings"} {
		if !strings.Contains(o, want) {
			t.Fatalf("no %q in:\n%q", want, o)
		}
	}
	// one line, rewritten: no line breaks inside the bar's steps
	bar := o[strings.Index(o, "\r"):strings.Index(o, "Installed 0.3.0+abc1234 (1 files)\n")]
	if strings.Contains(bar, "\n") {
		t.Fatalf("the bar isn't one line: %q", bar)
	}
	b, _, _, err := usbstatus.Read(usbstatus.Path(card))
	if err != nil {
		t.Fatal(err)
	}
	if b.State != usbstatus.Done || b.Kind != usbstatus.KindFirmware || b.Percent != 10000 ||
		b.Message != "Reboot when asked (firmware 0.3.0)" {
		t.Fatalf("USB block %+v", b)
	}
}

func TestProgressLine(t *testing.T) {
	for pct, want := range map[int]string{
		0:     "[░░░░░░░░░░░░░░░░░░░░░░░░]   0%  x",
		5000:  "[████████████░░░░░░░░░░░░]  50%  x",
		10000: "[████████████████████████] 100%  x",
		-3:    "[░░░░░░░░░░░░░░░░░░░░░░░░]   0%  x",
	} {
		if got := progressLine(pct, "x"); got != want {
			t.Errorf("%d: %q", pct, got)
		}
	}
}

// B1-T53: quaver sync shows the automatic update's bar, then the sync's.
func TestSyncLineShowsFirmwareProgress(t *testing.T) {
	var b strings.Builder
	printEvent(&b, qsync.Event{Phase: qsync.PhaseFirmware})
	printEvent(&b, qsync.FirmwareEvent(firmware.Progress{Step: firmware.StepCopy, Text: "Copying 3 of 9 files", Fraction: 0.5}))
	if want := "\r\033[Kchecking for new firmware…\r\033[Kfirmware [████████████░░░░░░░░░░░░]  50%  Copying 3 of 9 files"; b.String() != want {
		t.Fatalf("%q", b.String())
	}
}
