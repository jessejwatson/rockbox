// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/firmware"
)

type latestMsg struct {
	rel *firmware.Release
	err error
}
type installedMsg struct {
	n   int
	err error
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
		return "r check again"
	}
	return "enter install or update the firmware on this card · r check again"
}

func (u *updates) init(m *Model) tea.Cmd {
	u.busy = "Checking for the latest release…"
	env := m.env
	return func() tea.Msg {
		rel, err := firmware.ForChannel(context.Background(), env.HTTP, env.Cfg.UpdateFeed, env.Cfg.EffectiveChannel())
		return latestMsg{rel, err}
	}
}

func (u *updates) install(m *Model) tea.Cmd {
	u.busy = "Downloading, verifying and installing " + u.rel.Tag + "…"
	rel, mount, env := u.rel, u.mount, m.env
	return func() tea.Msg {
		dir, err := os.MkdirTemp("", "quaver-fw")
		if err != nil {
			return installedMsg{err: err}
		}
		defer os.RemoveAll(dir)
		zp, sp, err := firmware.Download(context.Background(), env.HTTP, rel, dir)
		if err != nil {
			return installedMsg{err: err}
		}
		if err := firmware.Verify(zp, sp); err != nil {
			return installedMsg{err: err}
		}
		unlock, err := device.Lock(mount)
		if err != nil {
			return installedMsg{err: err}
		}
		defer unlock()
		n, err := firmware.Install(mount, zp, strings.TrimPrefix(rel.Tag, "v"))
		return installedMsg{n, err}
	}
}

func (u *updates) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case latestMsg:
		u.busy, u.rel, u.err = "", msg.rel, msg.err
	case installedMsg:
		u.busy = ""
		if msg.err != nil {
			u.err = msg.err
			return nil
		}
		u.current = device.FirmwareVersion(u.mount)
		u.result = "Installed " + u.current + ". Your settings, database and bookmarks were kept. Eject the card and restart the player."
	case tea.KeyMsg:
		if u.busy != "" {
			return nil
		}
		switch msg.String() {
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
	formula := "quaver"
	if config.BuildChannel() == config.ChannelBeta {
		formula = "quaver-beta"
	}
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
	b.WriteString("\n" + sDim.Render("  Firmware is only changed when you ask; library syncs never touch it.") + "\n")
	return b.String()
}
