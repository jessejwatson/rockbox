// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/firmware"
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

// B1-T24: sync status shows the last firmware check: the newest release
// found, or the failure and when a sync asks again.
func TestSyncStatusLastFirmwareCheck(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	cfg := config.Defaults()
	cfg.AutoUpdateFirmware = true
	checked := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	write := func(doc string) {
		t.Helper()
		if err := config.WriteAtomic(firmware.CachePath(), []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := checked.UTC().Format(time.RFC3339)
	write(`{"checked":"` + at + `","feed":"f","channel":"beta","release":{"Tag":"v0.2.0-beta.118"}}`)
	var b bytes.Buffer
	printFirmwareAuto(&b, cfg, checked.Add(time.Minute))
	if s := b.String(); !strings.Contains(s, "newest 0.2.0-beta.118 (checked 15 Dec 10:00); checked at every sync") {
		t.Fatalf("ok check: %q", s)
	}
	write(`{"checked":"` + at + `","feed":"f","channel":"beta","error":"dial tcp: no route to host"}`)
	b.Reset()
	printFirmwareAuto(&b, cfg, checked.Add(time.Minute))
	if s := b.String(); !strings.Contains(s, "the last check (15 Dec 10:00) failed: dial tcp: no route to host; asks again at a sync from 10:05") {
		t.Fatalf("failed check: %q", s)
	}
	b.Reset()
	printFirmwareAuto(&b, cfg, checked.Add(10*time.Minute))
	if s := b.String(); strings.Contains(s, "asks again") {
		t.Fatalf("after the back-off: %q", s)
	}
}
