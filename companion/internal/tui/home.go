// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/device"
	qsync "quaver/internal/sync"
)

type cardInfo struct {
	device.Card
	Name     string
	LastSync time.Time
	Free     uint64
}

type cardsMsg []cardInfo

type home struct {
	list
	cards []cardInfo
}

func newHome(m *Model) *home { return &home{} }

func (h *home) title() string { return "Home" }
func (h *home) keys() string {
	return "↑/↓ move · enter sync or set up · e device settings · u updates · s servers · r refresh"
}

func scanCards(m *Model) tea.Cmd {
	env := m.env
	return func() tea.Msg {
		var out []cardInfo
		for _, c := range device.Detect(env.Roots()) {
			ci := cardInfo{Card: c, Name: filepath.Base(c.Mount)}
			if d, err := config.LoadDevice(c.Mount); err == nil && d.Name != "" {
				ci.Name = d.Name
			}
			if st, err := device.LoadState(c.Mount); err == nil {
				ci.LastSync = st.LastSync
			}
			fs := env.Deps.FreeSpace
			if fs == nil {
				fs = device.FreeSpace
			}
			ci.Free, _ = fs(c.Mount)
			out = append(out, ci)
		}
		return cardsMsg(out)
	}
}

func (h *home) init(m *Model) tea.Cmd    { return scanCards(m) }
func (h *home) refresh(m *Model) tea.Cmd { return scanCards(m) }

// items: cards, then Servers, Updates
func (h *home) count() int { return len(h.cards) + 2 }

func (h *home) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case cardsMsg:
		h.cards = msg
		h.n = h.count()
		if h.cursor >= h.n {
			h.cursor = 0
		}
	case tea.KeyMsg:
		h.n = h.count()
		if h.move(msg) {
			return nil
		}
		var card *cardInfo
		if h.cursor < len(h.cards) {
			card = &h.cards[h.cursor]
		}
		switch msg.String() {
		case "r":
			return scanCards(m)
		case "s":
			return m.push(newServers(m))
		case "u":
			if card != nil {
				return m.push(newUpdates(m, card.Mount))
			}
			return m.push(newUpdates(m, ""))
		case "e":
			if card != nil && card.Managed {
				return m.push(newSettings(m, card.Mount))
			}
		case "enter":
			switch {
			case card != nil && card.Managed:
				return m.push(newSyncScreen(m, card.Mount))
			case card != nil:
				return m.push(newSetup(m, card.Mount))
			case h.cursor == len(h.cards):
				return m.push(newServers(m))
			default:
				return m.push(newUpdates(m, ""))
			}
		}
	}
	return nil
}

func (h *home) view(m *Model) string {
	var b strings.Builder
	b.WriteString(sSection.Render("Devices") + "\n")
	if len(h.cards) == 0 {
		b.WriteString(sDim.Render("  No cards found. Plug in your player (in USB mode) or add watch_paths to the config.") + "\n")
	}
	for i, c := range h.cards {
		var line string
		if c.Managed {
			last := "never synced"
			if !c.LastSync.IsZero() {
				last = "synced " + c.LastSync.Local().Format("2 Jan 15:04")
			}
			fw := c.Firmware
			if fw == "" {
				fw = "unknown firmware"
			}
			line = fmt.Sprintf("%-18s %s · %s · %s free · %s", c.Name, c.Mount, last, qsync.HumanBytes(int64(c.Free)), fw)
		} else {
			line = fmt.Sprintf("%-18s %s · new card, press enter to set up", c.Name, c.Mount)
		}
		b.WriteString(row(h.cursor == i, line))
	}
	b.WriteString(sSection.Render("Computer") + "\n")
	var names []string
	for _, s := range m.env.Cfg.Servers {
		names = append(names, s.Name)
	}
	srv := "none yet"
	if len(names) > 0 {
		srv = strings.Join(names, ", ")
	}
	b.WriteString(row(h.cursor == len(h.cards), "Servers: "+srv))
	b.WriteString(row(h.cursor == len(h.cards)+1, "Updates · companion "+m.env.Version))
	ag := "not running (brew services start quaver)"
	if m.env.AgentRunning() {
		ag = "running"
		if !m.env.Cfg.Agent.AutoSync {
			ag += ", auto-sync off"
		}
	}
	b.WriteString(sDim.Render("  Agent: "+ag) + "\n")
	return b.String()
}
