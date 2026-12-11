// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/device"
)

// setup prepares a card with .rockbox/ but no .quaver/.
type setup struct {
	list
	mount string
	card  device.Card
	name  textinput.Model
}

func newSetup(m *Model, mount string) *setup {
	s := &setup{mount: mount, card: device.Inspect(mount)}
	s.name = textinput.New()
	s.name.Cursor.SetMode(cursor.CursorStatic)
	s.name.Placeholder = "My H2"
	s.name.SetValue(filepath.Base(mount))
	s.name.Width = 30
	s.n = 3
	return s
}

func (s *setup) title() string { return "Set up card" }
func (s *setup) keys() string  { return "↑/↓ move · enter choose · type to edit the name" }
func (s *setup) capturing() bool {
	return s.cursor == 0
}

func (s *setup) update(m *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	if k.String() == "esc" {
		return m.pop()
	}
	if k.Type == tea.KeyUp || k.Type == tea.KeyDown || k.Type == tea.KeyTab {
		if k.Type == tea.KeyTab {
			k = tea.KeyMsg{Type: tea.KeyDown}
		}
		s.move(k)
		if s.cursor == 0 {
			s.name.Focus()
		} else {
			s.name.Blur()
		}
		return nil
	}
	if s.cursor == 0 {
		if k.Type == tea.KeyEnter {
			s.cursor = 2
			s.name.Blur()
			return nil
		}
		var cmd tea.Cmd
		s.name, cmd = s.name.Update(msg)
		return cmd
	}
	if k.Type != tea.KeyEnter {
		return nil
	}
	switch s.cursor {
	case 1:
		return m.push(newUpdates(m, s.mount))
	case 2:
		if !s.card.HasRockbox {
			m.err = "Install the firmware first (the card has no .rockbox folder)."
			return nil
		}
		name := strings.TrimSpace(s.name.Value())
		d := config.NewDevice(name)
		if len(m.env.Cfg.Servers) > 0 {
			d.Server, d.Username = m.env.Cfg.Servers[0].URL, m.env.Cfg.Servers[0].Username
		}
		if err := d.Save(s.mount); err != nil {
			m.fail(err)
			return nil
		}
		for _, dir := range []string{"Music", "Playlists"} {
			_ = os.MkdirAll(filepath.Join(s.mount, dir), 0o755)
		}
		m.stack = m.stack[:len(m.stack)-1]
		cmd := m.push(newSettings(m, s.mount))
		m.status = "Created .quaver/device.yaml. Choose what to sync, then save."
		return cmd
	}
	return nil
}

func (s *setup) view(m *Model) string {
	var b strings.Builder
	b.WriteString(sText.Render("  Card: "+s.mount) + "\n")
	fs := s.card.FSType
	if fs == "" {
		fs = "unknown"
	}
	b.WriteString(sDim.Render("  Filesystem: "+fs) + "\n")
	if w := device.FSWarning(s.card.FSType); w != "" {
		b.WriteString(sErr.Render("  "+strings.ReplaceAll(w, "\n", "\n  ")) + "\n")
	}
	fw := s.card.Firmware
	if fw == "" {
		fw = "not Quaver (or unknown)"
	}
	b.WriteString(sDim.Render("  Firmware: "+fw) + "\n\n")
	b.WriteString(row(s.cursor == 0, "Name: "+s.name.View()))
	b.WriteString(row(s.cursor == 1, "Install or update the Quaver firmware…"))
	b.WriteString(row(s.cursor == 2, "Create the Quaver sync settings on this card"))
	return b.String()
}
