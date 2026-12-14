// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
)

// B1-T21: quaver config sets the companion's options; sync status shows
// the firmware auto-update.
func TestConfigAutoUpdateFirmware(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	var out bytes.Buffer
	run := func(args ...string) string {
		t.Helper()
		out.Reset()
		if err := configRun(&out, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out.String()
	}
	if got := run("get", "auto_update_firmware"); got != "off\n" {
		t.Fatalf("default %q", got)
	}
	var status bytes.Buffer
	cfg, _ := config.Load()
	printFirmwareAuto(&status, cfg, time.Now())
	if !strings.Contains(status.String(), "Firmware auto-update: off") {
		t.Fatalf("status %q", status.String())
	}
	if got := run("set", "auto_update_firmware", "on"); !strings.HasPrefix(got, "auto_update_firmware: on\n") {
		t.Fatalf("set %q", got)
	}
	cfg, err := config.Load()
	if err != nil || !cfg.AutoUpdateFirmware {
		t.Fatalf("saved %+v, %v", cfg, err)
	}
	status.Reset()
	printFirmwareAuto(&status, cfg, time.Now())
	if !strings.Contains(status.String(), "Firmware auto-update: on, stable channel") {
		t.Fatalf("status %q", status.String())
	}
	if got := run("list"); !strings.Contains(got, "auto_update_firmware  on") {
		t.Fatalf("list %q", got)
	}
	if err := configRun(&out, []string{"set", "auto_update_firmware", "maybe"}); err == nil {
		t.Fatal("maybe accepted")
	}
	if err := configRun(&out, []string{"set", "nope", "on"}); err == nil {
		t.Fatal("unknown option accepted")
	}
	run("set", "auto_update_firmware", "off")
	if cfg, _ := config.Load(); cfg.AutoUpdateFirmware {
		t.Fatal("still on")
	}
}
