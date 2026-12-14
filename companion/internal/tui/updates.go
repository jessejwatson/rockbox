// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/firmware"
)

type latestMsg struct {
	rel *firmware.Release
	err error
}
type downloadedMsg struct {
	dir, zip string
	err      error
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
}

func newUpdates(m *Model, mount string) *updates {
	u := &updates{mount: mount}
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
	env := m.env
	return func() tea.Msg {
		rel, err := firmware.ForChannel(context.Background(), env.HTTP, env.Cfg.UpdateFeed, env.Cfg.EffectiveChannel())
		return latestMsg{rel, err}
	}
}

// install downloads and verifies first (a running sync keeps going), then
// installs (see apply).
func (u *updates) install(m *Model) tea.Cmd {
	u.busy = "Downloading and verifying " + u.rel.Tag + "…"
	rel, env := u.rel, m.env
	return func() tea.Msg {
		dir, err := os.MkdirTemp("", "quaver-fw")
		if err != nil {
			return downloadedMsg{err: err}
		}
		zp, sp, err := firmware.Download(context.Background(), env.HTTP, rel, dir)
		if err == nil {
			err = firmware.Verify(zp, sp)
		}
		if err != nil {
			os.RemoveAll(dir)
			return downloadedMsg{err: err}
		}
		return downloadedMsg{dir: dir, zip: zp}
	}
}

// apply installs a verified zip. A sync running on the card is paused between
// files for the install, then carries on (sync.HoldForInstall).
func (u *updates) apply(m *Model, dl downloadedMsg) tea.Cmd {
	u.busy = "Installing " + u.rel.Tag + "…"
	if device.ReadLock(u.mount) != nil {
		u.busy = "Pausing the sync, then installing " + u.rel.Tag + "…"
	}
	rel, mount, version := u.rel, u.mount, m.env.Version
	return func() tea.Msg {
		defer os.RemoveAll(dl.dir)
		paused := false
		release, err := control.HoldForInstall(context.Background(), control.SocketPath(), version, mount, func(string) { paused = true })
		if err != nil {
			return installedMsg{err: err}
		}
		defer release()
		n, err := firmware.Install(mount, dl.zip, strings.TrimPrefix(rel.Tag, "v"))
		return installedMsg{n, paused, err}
	}
}

func (u *updates) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case latestMsg:
		u.busy, u.rel, u.err = "", msg.rel, msg.err
	case downloadedMsg:
		if msg.err != nil {
			u.busy, u.err = "", msg.err
			return nil
		}
		return u.apply(m, msg)
	case installedMsg:
		u.busy = ""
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
