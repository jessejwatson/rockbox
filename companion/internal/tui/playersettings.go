// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/devsettings"
)

// playerSettings edits the player's own settings (devsettings): the same
// sections and words as its Settings menu. Changes are queued in the card's
// pending file, which the player applies on its next boot or when USB is
// unplugged; until then a row shows "pending".
type playerSettings struct {
	list
	mount   string
	state   *devsettings.State
	applied *devsettings.Applied
	edits   map[string]string // config name -> value, not queued yet
}

func newPlayerSettings(m *Model, mount string) *playerSettings {
	p := &playerSettings{mount: mount, edits: map[string]string{}}
	p.reload(m)
	return p
}

func (p *playerSettings) reload(m *Model) {
	s, err := devsettings.Read(p.mount)
	if err != nil {
		m.fail(err)
		s = &devsettings.State{}
	}
	p.state = s
	a, err := devsettings.ReadApplied(p.mount)
	if err != nil {
		m.fail(err)
	}
	p.applied = a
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
		if err := devsettings.Queue(p.mount, f); err != nil {
			m.fail(err)
			return nil
		}
		p.edits = map[string]string{}
		p.reload(m)
		m.status = "Queued: the player applies it on its next boot, or when you unplug it."
	case "x":
		if _, ok := p.edits[it.Name]; ok {
			delete(p.edits, it.Name)
			return nil
		}
		if err := devsettings.Discard(p.mount, it.Name); err != nil {
			m.fail(err)
		}
		p.reload(m)
	case "s":
		dev, err := config.LoadDevice(p.mount)
		if err != nil {
			m.fail(err)
			return nil
		}
		path, n, err := devsettings.SaveProfile(p.mount, dev)
		if err != nil {
			m.fail(err)
			return nil
		}
		m.status = fmt.Sprintf("Saved %d settings to %s.", n, path)
	case "o":
		dev, err := config.LoadDevice(p.mount)
		if err != nil {
			m.fail(err)
			return nil
		}
		n, _, err := devsettings.RestoreProfile(p.mount, dev)
		if err != nil {
			m.fail(err)
			return nil
		}
		p.edits = map[string]string{}
		p.reload(m)
		m.status = fmt.Sprintf("Queued %d saved settings.", n)
	case "r":
		p.reload(m)
	}
	return nil
}

func (p *playerSettings) view(m *Model) string {
	var b strings.Builder
	if a := p.applied; a != nil {
		b.WriteString(sDim.Render("  "+a.Summary()) + "\n")
		for _, r := range a.Rejected {
			b.WriteString(sErr.Render(fmt.Sprintf("  ✗ %s: %s", r.Name, r.Reason)) + "\n")
		}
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
	} else if len(p.state.Pending) > 0 {
		b.WriteString("\n" + sDim.Render("  ● pending: the player applies these on its next boot, or when you unplug it.") + "\n")
	}
	return b.String()
}
