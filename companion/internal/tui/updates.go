// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/firmware"
	qsync "quaver/internal/sync"
)

type latestMsg struct {
	rel *firmware.Release
	err error
}
type downloadedMsg struct {
	run      *installRun
	dir, zip string
	err      error
}

// fwProgressMsg is an install's progress (B1-T53).
type fwProgressMsg struct {
	run *installRun
	p   firmware.Progress
}

// installRun is one install from the Updates screen: its job, the latest
// progress for the screen (the newest wins), each step's result, and the
// player's USB screen. Its steps run in their own goroutine; the screen
// waits with next for progress or the step's result, whichever comes.
type installRun struct {
	job   *firmware.Job
	box   chan firmware.Progress
	fin   chan tea.Msg // downloadedMsg, then installedMsg
	usb   *qsync.InstallUSB
	mount string
}

func newInstallRun(mount string) *installRun {
	r := &installRun{box: make(chan firmware.Progress, 1), fin: make(chan tea.Msg, 1), mount: mount}
	r.job = firmware.NewJob(func(p firmware.Progress) {
		select { // the newest wins: drop the one not read yet
		case <-r.box:
		default:
		}
		r.box <- p
		r.usb.Progress(p)
	})
	return r
}

// start runs step in its own goroutine and waits for its progress or its
// result.
func (r *installRun) start(step func() tea.Msg) tea.Cmd {
	go func() { r.fin <- step() }()
	return r.next()
}

// next waits for the run's next progress, or its step's result.
func (r *installRun) next() tea.Cmd {
	return func() tea.Msg {
		select { // a result first: the progress before it is old news
		case m := <-r.fin:
			return m
		default:
		}
		select {
		case p := <-r.box:
			return fwProgressMsg{r, p}
		case m := <-r.fin:
			return m
		}
	}
}

// showOnPlayer shows the install on the player's USB screen from now on,
// unless a sync uses the card (it shows its own, until it pauses).
func (r *installRun) showOnPlayer(evenIfSyncing bool) {
	if r.usb == nil && (evenIfSyncing || device.ReadLock(r.mount) == nil) {
		r.usb = qsync.OpenInstallUSB(r.mount, nil)
	}
}

// done shows on the player's screen how the install went.
func (r *installRun) done(err error) {
	r.usb.Finish(device.FirmwareVersion(r.mount), err)
}

type installedMsg struct {
	n      int
	paused bool // a running sync paused for the install
	err    error
}

type updates struct {
	mount   string
	rel     *firmware.Release
	err     error
	busy    string
	result  string
	current string
	run     *installRun       // the install going on, or nil
	prog    firmware.Progress // its progress (B1-T53)
	bar     progress.Model
}

func newUpdates(m *Model, mount string) *updates {
	u := &updates{mount: mount, bar: newFirmwareBar()}
	if mount != "" {
		u.current = device.FirmwareVersion(mount)
	}
	return u
}

func (u *updates) title() string { return "Updates" }
func (u *updates) keys() string {
	if u.mount == "" {
		return "a automatic updates on/off · r check again"
	}
	return "enter install or update the firmware on this card · a automatic updates on/off · r check again"
}

func (u *updates) init(m *Model) tea.Cmd {
	u.busy = "Checking for the latest release…"
	hc, feed, channel := m.env.HTTP, m.env.Cfg.UpdateFeed, m.env.Cfg.EffectiveChannel()
	return func() tea.Msg {
		rel, err := firmware.ForChannel(context.Background(), hc, feed, channel)
		return latestMsg{rel, err}
	}
}

// install downloads and verifies first (a running sync keeps going), then
// installs (see apply).
func (u *updates) install(m *Model) tea.Cmd {
	u.busy = "Downloading and verifying " + u.rel.Tag + "…"
	rel, env := u.rel, m.env
	run := newInstallRun(u.mount)
	u.run, u.prog = run, firmware.Progress{}
	return run.start(func() tea.Msg {
		run.showOnPlayer(false)
		dir, err := os.MkdirTemp("", "quaver-fw")
		if err != nil {
			run.done(err)
			return downloadedMsg{run: run, err: err}
		}
		zp, sp, err := run.job.Download(context.Background(), env.HTTP, rel, dir)
		if err == nil {
			err = run.job.Verify(zp, sp)
		}
		if err != nil {
			os.RemoveAll(dir)
			run.done(err)
			return downloadedMsg{run: run, err: err}
		}
		return downloadedMsg{run: run, dir: dir, zip: zp}
	})
}

// apply installs a verified zip. A sync running on the card is paused between
// files for the install, then carries on (sync.HoldForInstall).
func (u *updates) apply(m *Model, dl downloadedMsg) tea.Cmd {
	u.busy = qsync.FirmwareUpdating + " to " + u.rel.Tag + "…" // B1-T56: as every surface says it
	if device.ReadLock(u.mount) != nil {
		u.busy = "Pausing the sync, then updating firmware to " + u.rel.Tag + "…"
	}
	rel, mount, version, run := u.rel, u.mount, m.env.Version, dl.run
	return run.start(func() tea.Msg {
		defer os.RemoveAll(dl.dir)
		paused := false
		release, err := control.HoldForInstall(context.Background(), control.SocketPath(), version, mount, func(string) { paused = true })
		if err != nil {
			run.done(err)
			return installedMsg{err: err}
		}
		run.showOnPlayer(true) // the card is the install's now
		n, err := run.job.Install(mount, dl.zip, strings.TrimPrefix(rel.Tag, "v"))
		run.done(err) // before a paused sync carries on and shows its own
		release()
		return installedMsg{n, paused, err}
	})
}

func (u *updates) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case latestMsg:
		u.busy, u.rel, u.err = "", msg.rel, msg.err
	case fwProgressMsg:
		if msg.run != u.run {
			return nil // an install before this one
		}
		u.prog = msg.p
		return msg.run.next()
	case downloadedMsg:
		if msg.err != nil {
			u.busy, u.err, u.run = "", msg.err, nil
			return nil
		}
		return u.apply(m, msg)
	case installedMsg:
		u.busy, u.run = "", nil
		if msg.err != nil {
			u.err = msg.err
			return nil
		}
		u.current = device.FirmwareVersion(u.mount)
		u.result = "Installed " + u.current + ". Your settings, database and bookmarks were kept."
		if msg.paused {
			u.result += " The sync carries on; eject the card and restart the player when it's done."
		} else {
			u.result += " Eject the card and restart the player."
		}
	case tea.KeyMsg:
		if u.busy != "" {
			return nil
		}
		switch msg.String() {
		case "a": // B1-T21: saved at once; the agent reads it at each sync
			cfg := m.env.Cfg
			cfg.AutoUpdateFirmware = !cfg.AutoUpdateFirmware
			if err := cfg.Save(); err != nil {
				cfg.AutoUpdateFirmware = !cfg.AutoUpdateFirmware
				u.err = err
			}
			return nil
		case "r":
			u.err, u.result = nil, ""
			return u.init(m)
		case "enter":
			if u.mount != "" && u.rel != nil {
				u.err, u.result = nil, ""
				return u.install(m)
			}
		}
	}
	return nil
}

func (u *updates) view(m *Model) string {
	var b strings.Builder
	ch := m.env.Cfg.EffectiveChannel()
	formula := control.ServiceName()
	b.WriteString(sText.Render("  Companion: "+m.env.Version) + sDim.Render("  (update with: brew upgrade "+formula+")") + "\n")
	b.WriteString(sText.Render("  Channel: "+ch) + sDim.Render("  (set channel: stable|beta in ~/.config/quaver/config.yaml)") + "\n")
	if u.mount != "" {
		cur := u.current
		if cur == "" {
			cur = "not installed or unknown"
		}
		b.WriteString(sText.Render("  Installed firmware ("+filepath.Base(u.mount)+"): "+cur) + "\n")
	}
	if u.rel != nil {
		line := "  Available firmware: " + strings.TrimPrefix(u.rel.Tag, "v")
		if u.mount != "" {
			switch {
			case u.current == "":
				line += " · press enter to install"
			case firmware.Compare(u.current, u.rel.Tag) < 0:
				line += " · update available, press enter to install"
			default:
				line += " · up to date (enter reinstalls)"
			}
		}
		b.WriteString(sAccent.Render(line) + "\n")
	}
	if u.busy != "" {
		b.WriteString("\n" + sDim.Render("  "+u.busy) + "\n")
		if u.run != nil && u.prog.Step != "" {
			firmwareProgress(&b, &u.bar, m.width, u.prog.Percent(), u.prog.Text)
		}
	}
	if u.err != nil {
		b.WriteString("\n" + sErr.Render("  "+u.err.Error()) + "\n")
		b.WriteString(sDim.Render("  Update feed: "+m.env.Cfg.UpdateFeed+" ("+m.env.Cfg.FeedNote+"), channel from "+m.env.Cfg.ChannelSource()) + "\n")
	}
	if u.result != "" {
		b.WriteString("\n" + sAccent.Render("  ✓ "+u.result) + "\n")
	}
	if m.env.Cfg.AutoUpdateFirmware {
		b.WriteString(sText.Render("  Automatic updates: on") + sDim.Render("  (a turns off)") + "\n")
		b.WriteString("\n" + sDim.Render("  Each sync first installs a newer "+ch+" firmware, if there's one (the feed is checked at most once an hour).") + "\n")
		b.WriteString(sDim.Render("  If that fails, the sync goes ahead on the firmware the player has, with a warning.") + "\n")
	} else {
		b.WriteString(sText.Render("  Automatic updates: off") + sDim.Render("  (a turns on: each sync first installs a newer firmware)") + "\n")
		b.WriteString("\n" + sDim.Render("  Firmware is only changed when you ask; library syncs never touch it.") + "\n")
	}
	b.WriteString(sDim.Render("  Installing while a sync runs pauses the sync between files; it carries on afterwards.") + "\n")
	return b.String()
}

// newFirmwareBar is a firmware install's bar: the sync screen's.
func newFirmwareBar() progress.Model {
	return progress.New(progress.WithSolidFill(string(cAccent.Dark)), progress.WithoutPercentage())
}

// firmwareProgress renders a firmware install's bar, its percent and its
// step (B1-T53): on Updates, and on the sync screen while the automatic
// update installs. pct is ×100 (0..10000).
func firmwareProgress(b *strings.Builder, bar *progress.Model, width, pct int, step string) {
	bar.Width = 50
	if width > 20 {
		bar.Width = min(width-12, 70)
	}
	pct = min(max(pct, 0), 10000)
	b.WriteString("  " + bar.ViewAs(float64(pct)/10000) + "\n")
	b.WriteString(sText.Render(fmt.Sprintf("  %d%%  %s", pct/100, step)) + "\n")
}
