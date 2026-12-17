// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// tickItem is one thing to allow or not: a playlist, an album, an artist,
// a podcast show.
type tickItem struct {
	id     string
	name   string
	detail string // an album's artist, a playlist's length
	onCard bool
	all    bool // stands for all of them: first in the list, and not counted
}

// tickData is a picker's items, loaded.
type tickData struct {
	picker *tickPicker
	items  []tickItem
	note   string // what the list is missing, and why
	err    error
	marks  bool    // say which items aren't on the card: there is one
	more   tea.Cmd // the rest of the list, still to be read
	done   func()  // run as the items are shown (the owner keeps them)
}

// tickPicker ticks items on and off in a list that can be filtered. The
// choice is kept by its owner (has and set), so it's only saved with it.
type tickPicker struct {
	list
	label  string // "Albums"
	load   func(*Model) tea.Cmd
	has    func(id string) bool
	set    func(m *Model, it tickItem, on bool)
	chosen func() []tickItem // what's ticked, for the items the list doesn't have

	items   []tickItem
	loading bool
	loaded  bool // read once already
	marks   bool
	note    string
	loadErr string
	filter  textinput.Model
	only    bool // just the ticked ones
}

func newTickPicker(label string, load func(*Model) tea.Cmd, has func(string) bool, set func(*Model, tickItem, bool), chosen func() []tickItem) *tickPicker {
	f := textinput.New()
	f.Cursor.SetMode(cursor.CursorStatic)
	f.Prompt = "/ "
	f.Placeholder = "filter"
	return &tickPicker{label: label, load: load, has: has, set: set, chosen: chosen, filter: f}
}

func (p *tickPicker) title() string { return p.label }
func (p *tickPicker) keys() string {
	if p.filter.Focused() {
		return "type to filter · enter or ↓ to the list · esc clear"
	}
	return "↑/↓ pgup/pgdn move · space or enter tick · / filter · t only the ticked · r read again"
}
func (p *tickPicker) capturing() bool { return p.filter.Focused() }

func (p *tickPicker) init(m *Model) tea.Cmd {
	p.put(nil)
	if p.load == nil {
		return nil
	}
	p.loading = true
	return p.load(m)
}

// put takes the items found, and adds what's ticked but not among them: it
// must still be possible to see it, and to untick it.
func (p *tickPicker) put(items []tickItem) {
	seen := map[string]bool{}
	p.items = nil
	for _, it := range append(append([]tickItem{}, items...), p.chosen()...) {
		if id := strings.ToLower(it.id); !seen[id] {
			seen[id] = true
			p.items = append(p.items, it)
		}
	}
	sort.SliceStable(p.items, func(i, j int) bool {
		a, b := p.items[i], p.items[j]
		if a.all != b.all {
			return a.all
		}
		if a.onCard != b.onCard {
			return a.onCard
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
}

// shown is the items that match the filter: every word, in the name or the
// detail.
func (p *tickPicker) shown() []tickItem {
	words := strings.Fields(strings.ToLower(p.filter.Value()))
	var out []tickItem
next:
	for _, it := range p.items {
		if p.only && !p.has(it.id) {
			continue
		}
		hay := strings.ToLower(it.name + " " + it.detail)
		for _, w := range words {
			if !strings.Contains(hay, w) {
				continue next
			}
		}
		out = append(out, it)
	}
	return out
}

func (p *tickPicker) count() (n, of int) {
	for _, it := range p.items {
		if it.all {
			continue
		}
		of++
		if p.has(it.id) {
			n++
		}
	}
	return n, of
}

func (p *tickPicker) page(m *Model) int {
	if m.height <= 0 {
		return 20
	}
	return max(m.height-16, 5)
}

func (p *tickPicker) update(m *Model, msg tea.Msg) tea.Cmd {
	clamp := func() {
		p.n = len(p.shown())
		p.cursor = max(min(p.cursor, p.n-1), 0)
	}
	clamp()
	switch msg := msg.(type) {
	case tickData:
		if msg.picker != p {
			return nil
		}
		var at string
		if sh := p.shown(); p.cursor > 0 && p.cursor < len(sh) {
			at = sh[p.cursor].id
		}
		p.loading, p.note, p.loadErr = msg.more != nil, msg.note, ""
		p.marks = msg.marks
		p.loaded = p.loaded || msg.more == nil
		if msg.done != nil {
			msg.done()
		}
		if msg.err != nil {
			p.loadErr = msg.err.Error()
		}
		p.put(msg.items)
		for i, it := range p.shown() { // the cursor stays where the user moved it
			if it.id == at {
				p.cursor = i
			}
		}
		clamp()
		return msg.more
	case tea.KeyMsg:
		k := msg.String()
		if p.filter.Focused() {
			switch k {
			case "enter", "down":
				p.filter.Blur()
				return nil
			case "esc":
				p.filter.SetValue("")
				p.filter.Blur()
				clamp()
				return nil
			}
			var cmd tea.Cmd
			p.filter, cmd = p.filter.Update(msg)
			p.cursor = 0
			clamp()
			return cmd
		}
		if p.move(msg) {
			return nil
		}
		switch k {
		case "pgdown":
			p.cursor += p.page(m)
			clamp()
		case "pgup":
			p.cursor -= p.page(m)
			clamp()
		case "/":
			return p.filter.Focus()
		case "t":
			p.only = !p.only
			p.cursor = 0
			clamp()
		case "r":
			if p.load != nil && !p.loading {
				p.loading = true
				return p.load(m)
			}
		case " ", "enter":
			if sh := p.shown(); p.cursor < len(sh) {
				it := sh[p.cursor]
				p.set(m, it, !p.has(it.id))
				clamp() // unticked under "only the ticked": it's gone
			}
		}
	}
	return nil
}

func (p *tickPicker) view(m *Model) string {
	var b strings.Builder
	n, of := p.count()
	head := fmt.Sprintf("%d allowed of %d", n, of)
	if p.only {
		head += " · only the ticked"
	}
	b.WriteString(sDim.Render(head) + "\n")
	if p.filter.Focused() || p.filter.Value() != "" {
		b.WriteString(p.filter.View() + "\n")
	}
	b.WriteString("\n")
	sh := p.shown()
	page := p.page(m)
	cur := max(min(p.cursor, len(sh)-1), 0)
	top := max(min(cur-page/2, len(sh)-page), 0)
	end := min(top+page, len(sh))
	if top > 0 {
		b.WriteString(sDim.Render(fmt.Sprintf("  ↑ %d more", top)) + "\n")
	}
	for i := top; i < end; i++ {
		it := sh[i]
		s := check(p.has(it.id)) + " " + clip(it.name, 48)
		if it.detail != "" {
			s += "  " + clip(it.detail, 32)
		}
		if p.marks && !it.onCard && !it.all {
			s += "  (not on the card)"
		}
		b.WriteString(row(i == cur && !p.filter.Focused(), s))
	}
	if end < len(sh) {
		b.WriteString(sDim.Render(fmt.Sprintf("  ↓ %d more", len(sh)-end)) + "\n")
	}
	switch {
	case p.loading:
		b.WriteString(sDim.Render("  Reading the list…") + "\n")
	case len(sh) == 0 && len(p.items) > 0:
		b.WriteString(sDim.Render("  Nothing matches.") + "\n")
	case len(sh) == 0 && p.loadErr == "":
		b.WriteString(sDim.Render("  Nothing here yet.") + "\n")
	}
	if p.note != "" {
		b.WriteString("\n" + sDim.Render(p.note) + "\n")
	}
	if p.loadErr != "" {
		b.WriteString("\n" + sErr.Render("✗ "+p.loadErr) + "\n")
	}
	return b.String()
}
