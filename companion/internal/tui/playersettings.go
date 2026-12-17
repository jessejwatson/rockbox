// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/devsettings"
	"quaver/internal/known"
)

// playerSettings edits the player's own settings (devsettings): the same
// sections and words as its Settings menu. Changes are queued in the card's
// pending file, which the player applies on its next boot or when USB is
// unplugged; until then a row shows "pending". While the card isn't
// plugged in (B1-T54), they are this computer's copy, and changes are saved
// here and written to the card at its next sync.
type playerSettings struct {
	list
	mount   string
	ps      known.PlayerSettings
	id      string // the card's id
	name    string
	state   *devsettings.State
	applied *devsettings.Applied
	kept    []known.Kept      // changes the last sync dropped: the player's were newer (USA-T12)
	edits   map[string]string // config name -> value, not queued yet
}

func newPlayerSettings(m *Model, mount string) *playerSettings {
	p := &playerSettings{mount: mount, ps: known.OnCard(mount), edits: map[string]string{}, name: filepath.Base(mount)}
	if d, err := config.LoadDevice(mount); err == nil {
		p.id = d.ID
		if d.Name != "" {
			p.name = d.Name
		}
	}
	p.reload(m)
	return p
}

// newCardPlayerSettings is an unplugged card's player settings (B1-T54).
func newCardPlayerSettings(m *Model, c *known.Card) *playerSettings {
	p := &playerSettings{mount: c.Mount, id: c.ID, name: c.Name, edits: map[string]string{},
		ps: known.Unplugged{R: m.env.Cards, ID: c.ID}}
	p.reload(m)
	return p
}

// target switches to this computer's copy when the card was unplugged
// while the screen was open.
func (p *playerSettings) target(m *Model) {
	if p.ps.Unplugged() {
		return
	}
	if _, err := os.Stat(config.DevicePath(p.mount)); err == nil || p.id == "" {
		return
	}
	if c, err := m.env.Cards.Get(p.id); err == nil && c != nil {
		p.ps = known.Unplugged{R: m.env.Cards, ID: p.id}
	}
}

// queued is what the status line says once changes are queued.
func (p *playerSettings) queued() string {
	if p.ps.Unplugged() {
		return "Saved; applied at the next sync of " + p.name + "."
	}
	return "Queued: the player applies it on its next boot, or when you unplug it."
}

func (p *playerSettings) reload(m *Model) {
	s, err := p.ps.Read()
	if err != nil {
		m.fail(err)
		s = &devsettings.State{}
	}
	p.state = s
	a, err := p.ps.Applied()
	if err != nil {
		m.fail(err)
	}
	p.applied = a
	p.kept = nil
	if m.env.Cards != nil && p.id != "" {
		if c, err := m.env.Cards.Get(p.id); err == nil && c != nil {
			p.kept = c.Kept
		}
	}
	p.n = len(p.items())
}

// items are the rows the player's menu would show now (the Scheduled times
// only when Light/Dark is Scheduled, counting unqueued edits).
func (p *playerSettings) items() []devsettings.Item {
	get := func(name string) string {
		it, _ := devsettings.LookupItem(name)
		v, _ := p.value(it)
		return v
	}
	var out []devsettings.Item
	for _, it := range devsettings.Items {
		if it.Visible(get) {
			out = append(out, it)
		}
	}
	return out
}

func (p *playerSettings) title() string { return "Player settings" }
func (p *playerSettings) keys() string {
	return "↑/↓ move · ←/→ change · ctrl+s or w queue for the player · x drop this change · " +
		"s save a copy on this computer · o restore it · r reload"
}

// value is what a row shows: an unqueued edit, else the pending value, else
// what the player has, else its default.
func (p *playerSettings) value(it devsettings.Item) (v, mark string) {
	if e, ok := p.edits[it.Name]; ok {
		return e, "edited"
	}
	v, pending, set := p.state.Value(it.Name)
	switch {
	case pending:
		return v, "pending"
	case !set:
		return it.Default, ""
	}
	return v, ""
}

func (p *playerSettings) update(m *Model, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyMsg)
	items := p.items()
	p.n = len(items)
	if !ok || p.move(km) {
		return nil
	}
	if p.cursor >= len(items) {
		return nil
	}
	it := items[p.cursor]
	p.target(m)
	change := func(d int) {
		v, _ := p.value(it)
		p.edits[it.Name] = it.Next(v, d)
		if cur, _, _ := p.state.Value(it.Name); cur == p.edits[it.Name] {
			delete(p.edits, it.Name) // back where it was
		}
	}
	switch km.String() {
	case "left", "h":
		change(-1)
	case "right", "l", " ", "enter":
		change(1)
	case "ctrl+s", "w":
		if len(p.edits) == 0 {
			return nil
		}
		var f devsettings.File
		for _, i := range devsettings.Items {
			if v, ok := p.edits[i.Name]; ok {
				f = append(f, devsettings.Entry{Name: i.Name, Value: v})
			}
		}
		if err := p.ps.Queue(f); err != nil {
			m.fail(err)
			return nil
		}
		p.edits = map[string]string{}
		p.reload(m)
		m.status = p.queued()
	case "x":
		if _, ok := p.edits[it.Name]; ok {
			delete(p.edits, it.Name)
			return nil
		}
		if err := p.ps.Discard(it.Name); err != nil {
			m.fail(err)
		}
		p.reload(m)
	case "s":
		if p.id == "" {
			m.fail(fmt.Errorf("%s has no device.yaml id", p.mount))
			return nil
		}
		path := devsettings.ProfilePath(p.id)
		n, err := devsettings.WriteExport(p.state.Effective(), path, p.name)
		if err != nil {
			m.fail(err)
			return nil
		}
		m.status = fmt.Sprintf("Saved %d settings to %s.", n, path)
	case "o":
		f, _, err := devsettings.Collect(devsettings.ProfilePath(p.id))
		if err != nil {
			m.fail(fmt.Errorf("no saved settings for %s on this computer (save them first with s)", p.name))
			return nil
		}
		if err := p.ps.Queue(f); err != nil {
			m.fail(err)
			return nil
		}
		p.edits = map[string]string{}
		p.reload(m)
		m.status = fmt.Sprintf("Queued %d saved settings. %s", len(f), p.queued())
	case "r":
		p.reload(m)
	}
	return nil
}

func (p *playerSettings) view(m *Model) string {
	var b strings.Builder
	if p.ps.Unplugged() {
		b.WriteString(sAccent.Render("  ○ "+p.name+" isn't plugged in: changes are saved on this computer and written to it at its next sync.") + "\n")
	}
	if a := p.applied; a != nil {
		b.WriteString(sDim.Render("  "+a.Summary()) + "\n")
		for _, r := range a.Rejected {
			b.WriteString(sErr.Render(fmt.Sprintf("  ✗ %s: %s", r.Name, r.Reason)) + "\n")
		}
	}
	if len(p.kept) > 0 { // USA-T12: the newest change wins
		b.WriteString(sText.Render("  "+known.KeptSummary(p.kept)+": changed on the player after this computer's change, so this computer's was dropped.") + "\n")
	}
	sec := ""
	items := p.items()
	p.n = len(items)
	p.cursor = min(p.cursor, max(p.n-1, 0))
	for i, it := range items {
		if it.Section != sec {
			sec = it.Section
			b.WriteString(sSection.Render(sec) + "\n")
		}
		v, mark := p.value(it)
		line := fmt.Sprintf("%-24s %s", it.Label, it.Show(v))
		switch mark {
		case "pending":
			line += "  " + sAccent.Render("● pending")
		case "edited":
			line += "  " + sAccent.Render("* not queued")
		}
		b.WriteString(row(i == p.cursor, line))
	}
	shown := map[string]bool{}
	for _, it := range devsettings.Items {
		shown[it.Name] = true
	}
	other := 0
	for _, e := range p.state.Effective() {
		if !shown[e.Name] {
			other++
		}
	}
	b.WriteString(sSection.Render("Advanced") + "\n")
	b.WriteString(sDim.Render(fmt.Sprintf("  %d other settings on the card. In a terminal: quaver settings,"+
		" quaver settings set NAME VALUE, export and import.", other)) + "\n")
	if len(p.edits) > 0 {
		b.WriteString("\n" + sAccent.Render("  Changes not queued yet: press ctrl+s or w") + "\n")
	} else if len(p.state.Pending) > 0 && p.ps.Unplugged() {
		b.WriteString("\n" + sDim.Render("  ● pending: written to "+p.name+" at its next sync; the player applies them on its next boot.") + "\n")
	} else if len(p.state.Pending) > 0 {
		b.WriteString("\n" + sDim.Render("  ● pending: the player applies these on its next boot, or when you unplug it.") + "\n")
	}
	return b.String()
}
