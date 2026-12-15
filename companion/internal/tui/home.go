// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/devsettings"
	qsync "quaver/internal/sync"
)

type cardInfo struct {
	device.Card
	Name     string
	LastSync time.Time
	Free     uint64
	Pending  int // player settings queued, not applied yet
	Rejected int // in the player's last settings-applied.json
}

type cardsMsg []cardInfo

type home struct {
	list
	cards []cardInfo
}

func newHome(m *Model) *home { return &home{} }

func (h *home) title() string { return "Home" }
func (h *home) keys() string {
	return "↑/↓ move · enter sync or set up · e device settings · p player settings · u updates · s servers · o podcasts · r refresh"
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
			if st, err := devsettings.Read(c.Mount); err == nil {
				ci.Pending = len(st.Pending)
			}
			if a, err := devsettings.ReadApplied(c.Mount); err == nil && a != nil {
				ci.Rejected = len(a.Rejected)
			}
			out = append(out, ci)
		}
		return cardsMsg(out)
	}
}

func (h *home) init(m *Model) tea.Cmd    { return scanCards(m) }
func (h *home) refresh(m *Model) tea.Cmd { return scanCards(m) }

// items: cards, then Servers, Updates
// count: the cards, then Servers, Podcasts and Updates.
func (h *home) count() int { return len(h.cards) + 3 }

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
		case "o":
			return m.push(newPodcasts(m))
		case "u":
			if card != nil {
				return m.push(newUpdates(m, card.Mount))
			}
			return m.push(newUpdates(m, ""))
		case "e":
			if card != nil && card.Managed {
				return m.push(newSettings(m, card.Mount))
			}
		case "p":
			if card != nil && card.Managed {
				return m.push(newPlayerSettings(m, card.Mount))
			}
		case "enter":
			switch {
			case card != nil && card.Managed:
				return m.push(newSyncScreen(m, card.Mount))
			case card != nil:
				return m.push(newSetup(m, card.Mount))
			case h.cursor == len(h.cards):
				return m.push(newServers(m))
			case h.cursor == len(h.cards)+1:
				return m.push(newPodcasts(m))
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
			switch {
			case c.Pending > 0:
				line += fmt.Sprintf(" · %d player setting%s pending", c.Pending, map[bool]string{true: "", false: "s"}[c.Pending == 1])
			case c.Rejected > 0:
				line += fmt.Sprintf(" · player rejected %d setting%s (p)", c.Rejected, map[bool]string{true: "", false: "s"}[c.Rejected == 1])
			}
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
	pod := fmt.Sprintf("Podcasts: %d show%s", len(m.env.Cfg.Podcasts.Subscriptions), plural(len(m.env.Cfg.Podcasts.Subscriptions)))
	if m.env.Cfg.Podcasts.Cache {
		pod += " · pre-downloading on this computer"
	}
	b.WriteString(row(h.cursor == len(h.cards)+1, pod))
	upd := "Updates · companion " + m.env.Version
	if m.env.Cfg.AutoUpdateFirmware {
		upd += " · firmware updates automatically"
	}
	b.WriteString(row(h.cursor == len(h.cards)+2, upd))
	if m.update != "" { // B1-T22
		b.WriteString(sAccent.Render("  "+m.update) + "\n")
	}
	ag := "not running (brew services start " + control.ServiceName() + ")"
	if m.env.AgentRunning() {
		ag = "running"
		if !m.env.Cfg.Agent.AutoSync {
			ag += ", auto-sync off"
		}
	}
	b.WriteString(sDim.Render("  Agent: "+ag) + "\n")
	return b.String()
}
