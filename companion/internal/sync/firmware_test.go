// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/firmware"
	"quaver/internal/firmware/fakefeed"
	"quaver/internal/usbstatus"
)

// B1-T21: with auto_update_firmware on, a sync first installs a newer
// firmware; a failure is a warning and the sync still runs.

// fwRun is a sync (Prepare, Execute, Finish) with update as
// Deps.UpdateFirmware (nil: the option is off). It returns the phases in
// order and the notification.
func (e *env) fwRun(update firmware.UpdateFunc) (r *Result, err error, phases []string, note string) {
	e.t.Helper()
	d := e.deps()
	d.UpdateFirmware = update
	d.Progress = func(ev Event) {
		if n := len(phases); n == 0 || phases[n-1] != ev.Phase {
			phases = append(phases, ev.Phase)
		}
	}
	d.Notify = func(title, msg string) { note = title + " | " + msg }
	ctx := context.Background()
	s, err := Open(ctx, e.card, e.srv.Client(), d, false)
	if err != nil {
		e.t.Fatal(err)
	}
	defer s.Close()
	if err = s.Prepare(ctx); err == nil {
		r, err = s.Execute(ctx)
	}
	s.Finish(true, r, err)
	return r, err, phases, note
}

// fwCard gives the card Quaver firmware version.
func (e *env) fwCard(version string) {
	p := filepath.Join(e.card, firmware.VersionFile)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(version+"\n"), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) auto(f *fakefeed.Feed) *firmware.Auto {
	return &firmware.Auto{HTTP: http.DefaultClient, Feed: f.URL(), Channel: config.ChannelStable,
		Cache: filepath.Join(e.t.TempDir(), "firmware-check.json"), Now: time.Now}
}

func TestFirmwareAutoOff(t *testing.T) {
	e := newEnv(t)
	e.fwCard("0.2.0")
	f := fakefeed.New(t, "v0.3.0")
	r, err, phases, _ := e.fwRun(nil)
	if err != nil || r.Added == 0 || r.Firmware != "" {
		t.Fatalf("%+v, %v", r, err)
	}
	if slices.Contains(phases, PhaseFirmware) {
		t.Fatalf("phases %v", phases)
	}
	if c, d := f.Counts(); c+d != 0 || device.FirmwareVersion(e.card) != "0.2.0" {
		t.Fatalf("feed asked %d, %d", c, d)
	}
}

func TestFirmwareAutoNewer(t *testing.T) {
	e := newEnv(t)
	e.fwCard("0.2.0")
	f := fakefeed.New(t, "v0.3.0")
	a := e.auto(f)
	var musicAtUpdate int
	r, err, phases, note := e.fwRun(func(ctx context.Context, mount string, _ func(firmware.Progress)) (*firmware.Update, error) {
		musicAtUpdate = len(e.musicFiles())
		return a.Run(ctx, mount)
	})
	if err != nil || r.Firmware != "0.3.0" || len(r.Warnings) != 0 {
		t.Fatalf("%+v, %v", r, err)
	}
	// before the plan, then the sync
	if len(phases) < 3 || phases[0] != PhaseFirmware || !slices.Contains(phases, "plan") || musicAtUpdate != 0 {
		t.Fatalf("phases %v, %d songs before the update", phases, musicAtUpdate)
	}
	if r.Added == 0 || len(e.musicFiles()) < r.Added { // with art
		t.Fatalf("synced %d, %d files", r.Added, len(e.musicFiles()))
	}
	if v := device.FirmwareVersion(e.card); v != "0.3.0" {
		t.Fatalf("card says %q", v)
	}
	if !strings.HasPrefix(note, "Quaver sync done, firmware updated | ") || !strings.Contains(note, "Updated firmware 0.2.0 → 0.3.0.") ||
		!strings.Contains(note, "Reboot now?") {
		t.Fatalf("notification %q", note)
	}
	// the next sync: same firmware, nothing installed
	r, err, _, note = e.fwRun(a.Update)
	if err != nil || r.Firmware != "" || strings.Contains(note, "irmware") {
		t.Fatalf("second: %+v, %v, %q", r, err, note)
	}
	if _, d := f.Counts(); d != 1 {
		t.Fatalf("%d downloads", d)
	}
}

func TestFirmwareAutoSameOrOlder(t *testing.T) {
	for _, v := range []string{"0.3.0", "0.4.0"} {
		e := newEnv(t)
		e.fwCard(v)
		f := fakefeed.New(t, "v0.3.0")
		r, err, phases, _ := e.fwRun(e.auto(f).Update)
		if err != nil || r.Firmware != "" || len(r.Warnings) != 0 || r.Added == 0 || phases[0] != PhaseFirmware {
			t.Fatalf("card %s: %+v, %v, %v", v, r, err, phases)
		}
		if _, d := f.Counts(); d != 0 || device.FirmwareVersion(e.card) != v {
			t.Fatalf("card %s: %d downloads, now %q", v, d, device.FirmwareVersion(e.card))
		}
	}
}

// A failure is a warning with a cause; the sync runs on the old firmware.
func TestFirmwareAutoFailure(t *testing.T) {
	cases := []struct {
		name  string
		setup func(f *fakefeed.Feed)
		hook  func(a *firmware.Auto) firmware.UpdateFunc
		cause Cause
		want  string
	}{
		{name: "feed refuses", setup: func(f *fakefeed.Feed) { f.Status = 403 }, cause: CauseServer, want: "couldn't check for new firmware"},
		{name: "offline", setup: func(f *fakefeed.Feed) { f.Close() }, cause: CauseConnect, want: "couldn't check for new firmware"},
		{name: "checksum", setup: func(f *fakefeed.Feed) { f.Corrupt = true }, cause: CauseServer, want: "didn't match its checksum"},
		{name: "card full", hook: func(a *firmware.Auto) firmware.UpdateFunc {
			return func(ctx context.Context, mount string, _ func(firmware.Progress)) (*firmware.Update, error) {
				return &firmware.Update{From: "0.2.0"}, &firmware.AutoError{Stage: firmware.StageInstall, Version: "0.3.0",
					Err: &os.PathError{Op: "write", Path: filepath.Join(mount, ".rockbox", "rockbox.erosq"), Err: syscall.ENOSPC}}
			}
		}, cause: CauseCard, want: "couldn't install firmware 0.3.0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.fwCard("0.2.0")
			f := fakefeed.New(t, "v0.3.0")
			if c.setup != nil {
				c.setup(f)
			}
			a := e.auto(f)
			hook := firmware.UpdateFunc(a.Update)
			if c.hook != nil {
				hook = c.hook(a)
			}
			r, err, _, note := e.fwRun(hook)
			if err != nil || r.Added == 0 || r.Firmware != "" {
				t.Fatalf("the sync didn't run: %+v, %v", r, err)
			}
			if len(r.Warnings) != 1 {
				t.Fatalf("warnings %+v", r.Warnings)
			}
			w := r.Warnings[0]
			if w.Cause != c.cause || !strings.Contains(w.Message, c.want) ||
				!strings.Contains(w.Next, "The sync went ahead on its current firmware (0.2.0)") {
				t.Fatalf("warning %+v", w)
			}
			if !strings.HasPrefix(note, "Quaver sync done, with a warning") {
				t.Fatalf("notification %q", note)
			}
			if v := device.FirmwareVersion(e.card); v != "0.2.0" {
				t.Fatalf("card says %q", v)
			}
		})
	}
}

// B1-T24: offline, the first sync warns that the check failed; the syncs
// in the next RetryAfter don't ask the feed again (no retry storm), and
// their notification and status say why the firmware wasn't updated.
func TestFirmwareAutoOfflineBackOff(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	e.fwCard("0.2.0")
	f := fakefeed.New(t, "v0.3.0")
	f.Close()
	a := e.auto(f)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	a.Now = func() time.Time { return now }
	r, err, _, note := e.fwRun(a.Update)
	if err != nil || len(r.Warnings) != 1 || r.Warnings[0].Cause != CauseConnect ||
		!strings.Contains(r.Warnings[0].Next, "after 5 minutes") || !strings.HasPrefix(note, "Quaver sync done, with a warning") {
		t.Fatalf("first: %+v, %v, %q", r, err, note)
	}
	for i := 0; i < 3; i++ {
		now = now.Add(time.Minute)
		r, err, _, note = e.fwRun(a.Update)
		want := "Firmware not updated: the check for new firmware at 10:00 failed ("
		if err != nil || len(r.Warnings) != 0 || !strings.Contains(note, want) ||
			!strings.Contains(note, "asks again at a sync from 10:05.") {
			t.Fatalf("sync %d: %+v, %v, %q", i, r, err, note)
		}
		st, err := ReadStatus(e.dev.ID)
		if err != nil || !strings.Contains(st.Outcome(), want) {
			t.Fatalf("status: %v %q", err, st.Outcome())
		}
	}
}

// B1-T24: a card whose firmware version is unknown isn't updated, and the
// notification and status say why (they said nothing before).
func TestFirmwareAutoUnknownVersion(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	f := fakefeed.New(t, "v0.3.0")
	r, err, _, note := e.fwRun(e.auto(f).Update)
	want := "Firmware not updated: the card's firmware version is unknown"
	if err != nil || r.Firmware != "" || !strings.HasPrefix(note, "Quaver sync done | ") || !strings.Contains(note, want) ||
		!strings.Contains(note, "quaver install "+e.card) {
		t.Fatalf("%+v, %v, %q", r, err, note)
	}
	if c, d := f.Counts(); c+d != 0 {
		t.Fatalf("feed asked %d, %d", c, d)
	}
	st, err := ReadStatus(e.dev.ID)
	if err != nil || !strings.Contains(st.Outcome(), want) {
		t.Fatalf("status: %v %q", err, st.Outcome())
	}
}

// A dry run never installs.
func TestFirmwareAutoDryRun(t *testing.T) {
	e := newEnv(t)
	e.fwCard("0.2.0")
	called := false
	d := e.deps()
	d.UpdateFirmware = func(context.Context, string, func(firmware.Progress)) (*firmware.Update, error) {
		called = true
		return nil, nil
	}
	s, err := Open(context.Background(), e.card, e.srv.Client(), d, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil || called {
		t.Fatalf("%v, called %v", err, called)
	}
}

// The USB status block says "Updating firmware" meanwhile, and the done
// block tells to reboot; the status file keeps the update.
func TestFirmwareAutoUSBStatus(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	oldEvery := StatusEvery
	StatusEvery = 0 // every event a block
	t.Cleanup(func() { StatusEvery = oldEvery })
	e := newEnv(t)
	e.fwCard("0.2.0")
	l := usbCard(t, e, 0)
	f := fakefeed.New(t, "v0.3.0")
	if _, err, _, _ := e.fwRun(e.auto(f).Update); err != nil {
		t.Fatal(err)
	}
	bs, _ := l.all()
	if !slices.ContainsFunc(bs, func(b usbstatus.Block) bool {
		return b.State == usbstatus.Planning && b.Message == "Checking for new firmware"
	}) {
		t.Fatalf("blocks %+v", bs)
	}
	// B1-T53: then the install's bar, with its steps, up to 100%
	var fw []usbstatus.Block
	for _, b := range bs {
		if b.Kind == usbstatus.KindFirmware {
			fw = append(fw, b)
		}
	}
	if len(fw) < 3 || fw[len(fw)-1].Percent != 10000 || !strings.HasPrefix(fw[len(fw)-1].Title, "Updating firmware: Installed 0.3.0") {
		t.Fatalf("firmware blocks %+v", fw)
	}
	for i, b := range fw {
		// B1-T56: the title says it too, for firmware that heads every
		// block "Syncing" (from before B1-T53, the one running now)
		if b.State != usbstatus.Planning || b.Message != "Updating firmware" || !strings.HasPrefix(b.Title, "Updating firmware: ") ||
			len(b.Title) <= len("Updating firmware: ") || i > 0 && b.Percent < fw[i-1].Percent {
			t.Fatalf("firmware block %d: %+v", i, fw)
		}
	}
	// B1-T56: the check before is a sync's block ("Syncing" on the
	// player), and so is everything after the install: the sync proper
	first, last := -1, -1
	for i, b := range bs {
		if b.Kind == usbstatus.KindFirmware {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 1 || last >= len(bs)-1 {
		t.Fatalf("no sync block before or after the install (firmware %d..%d of %d): %+v", first, last, len(bs), bs)
	}
	for i, b := range bs {
		if (i < first || i > last) && b.Kind != usbstatus.KindSync {
			t.Fatalf("block %d of %d (firmware %d..%d) isn't a sync's: %+v", i, len(bs), first, last, b)
		}
	}
	end, _ := e.onCard()
	if end.State != usbstatus.Done || !strings.Contains(end.Message, "Firmware 0.3.0") {
		t.Fatalf("done block %+v", end)
	}
	st, err := ReadStatus(e.dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Firmware != "0.3.0" || st.FirmwareFrom != "0.2.0" || !strings.Contains(st.Outcome(), "Updated firmware 0.2.0 → 0.3.0") {
		t.Fatalf("status %+v: %q", st, st.Outcome())
	}
}

func TestFirmwareProblemCauses(t *testing.T) {
	ctxErr := &firmware.AutoError{Stage: firmware.StageDownload, Version: "0.3.0", Err: errors.New("unexpected EOF")}
	p := firmwareProblem(ctxErr, nil, "/Volumes/H2")
	if p.Cause != CauseServer || !strings.Contains(p.Next, "the firmware the player has") || p.key != "firmware|download" {
		t.Fatalf("%+v", p)
	}
}
