// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// picker opens a tick picker over items; ticked is its owner's choice.
func picker(t *testing.T, items []tickItem, ticked map[string]tickItem) (*Model, *tickPicker) {
	t.Helper()
	m := New(newFixture(t).env)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	var p *tickPicker
	p = newTickPicker("Albums", func(*Model) tea.Cmd { return func() tea.Msg { return tickData{picker: p, items: items, marks: true} } },
		func(id string) bool { _, ok := ticked[id]; return ok },
		func(_ *Model, it tickItem, on bool) {
			if on {
				ticked[it.id] = it
			} else {
				delete(ticked, it.id)
			}
		},
		func() []tickItem {
			var out []tickItem
			for _, it := range ticked {
				it.onCard = false
				out = append(out, it)
			}
			return out
		})
	drive(t, m, m.push(p))
	return m, p
}

func TestTickPicker(t *testing.T) {
	items := []tickItem{
		{id: "3", name: "Zebra Songs", detail: "The Keepers", onCard: true},
		{id: "1", name: "Animal Parade", detail: "Various", onCard: true},
		{id: "2", name: "Bedtime", detail: "The Keepers"},
	}
	ticked := map[string]tickItem{"9": {id: "9", name: "Gone Album"}}
	m, p := picker(t, items, ticked)
	v := plain(m.View())
	// the card's first, then the rest; what's ticked but not found is there
	var at []int
	for _, s := range []string{"Animal Parade", "Zebra Songs", "Bedtime", "Gone Album"} {
		at = append(at, strings.Index(v, s))
	}
	for i := range at {
		if at[i] < 0 || i > 0 && at[i] < at[i-1] {
			t.Fatalf("order %v:\n%s", at, v)
		}
	}
	if !strings.Contains(v, "1 allowed of 4") || strings.Count(v, "(not on the card)") != 2 {
		t.Fatal(v)
	}
	bpress(t, m, "space")
	if _, ok := ticked["1"]; !ok || !strings.Contains(plain(m.View()), "2 allowed of 4") {
		t.Fatalf("not ticked: %v\n%s", ticked, plain(m.View()))
	}
	bpress(t, m, "space")
	if _, ok := ticked["1"]; ok {
		t.Fatal("not unticked")
	}
	// the filter: every word, in the name or the detail; q and ? are text in it
	bpress(t, m, "/")
	typeText(t, m, "keepers bed")
	if sh := p.shown(); len(sh) != 1 || sh[0].id != "2" {
		t.Fatalf("filtered: %v", sh)
	}
	bpress(t, m, "enter", "space")
	if _, ok := ticked["2"]; !ok {
		t.Fatal("the filtered item wasn't ticked")
	}
	bpress(t, m, "/")
	typeText(t, m, "q?")
	if m.top() != screen(p) || !strings.Contains(plain(m.View()), "Nothing matches") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "esc")
	if len(p.shown()) != 4 || m.top() != screen(p) {
		t.Fatal("esc didn't clear the filter")
	}
	// only the ticked: unticking the last one leaves the cursor on a row
	bpress(t, m, "t")
	if len(p.shown()) != 2 {
		t.Fatalf("ticked: %v", p.shown())
	}
	bpress(t, m, "down", "space")
	if sh := p.shown(); len(sh) != 1 || p.cursor != 0 {
		t.Fatalf("after unticking: %v, cursor %d", sh, p.cursor)
	}
}

// A long list scrolls, with the cursor always in it.
func TestTickPickerScrolls(t *testing.T) {
	var items []tickItem
	for i := range 100 {
		items = append(items, tickItem{id: fmt.Sprint(i), name: fmt.Sprintf("Album %03d", i), onCard: true})
	}
	m, p := picker(t, items, map[string]tickItem{})
	for _, k := range []tea.KeyType{tea.KeyPgDown, tea.KeyPgDown, tea.KeyPgUp, tea.KeyEnd, tea.KeyHome} {
		m.Update(tea.KeyMsg{Type: k})
		v := plain(m.View())
		if !strings.Contains(v, fmt.Sprintf("› [ ] Album %03d", p.cursor)) {
			t.Fatalf("the cursor (%d) isn't shown:\n%s", p.cursor, v)
		}
		if n := strings.Count(v, "\n"); n >= 30 {
			t.Fatalf("%d lines on a screen of 30", n)
		}
	}
}

// What couldn't be read is said, and what's ticked stays.
func TestTickPickerLoadError(t *testing.T) {
	m, p := picker(t, nil, map[string]tickItem{"9": {id: "9", name: "Kept"}})
	m.Update(tickData{picker: p, err: errors.New("can't reach the server")})
	if v := plain(m.View()); !strings.Contains(v, "can't reach the server") || !strings.Contains(v, "[x] Kept") {
		t.Fatal(v)
	}
}

func TestPINPrompt(t *testing.T) {
	m := New(newFixture(t).env)
	got := ""
	p := newPINPrompt("Set PIN", "4 digits", func(pin string) error {
		if len(pin) != 4 {
			return errors.New("a PIN is 4 digits")
		}
		return nil
	}, func(pin string) error { got = pin; return nil })
	m.push(p)
	enter := func(s string) string {
		typeText(t, m, s)
		v := plain(m.View())
		if s != "" && (strings.Contains(v, s) || !strings.Contains(v, strings.Repeat("•", len(s)))) {
			t.Fatalf("not masked:\n%s", v)
		}
		bpress(t, m, "enter")
		return plain(m.View())
	}
	if v := enter("12"); !strings.Contains(v, "a PIN is 4 digits") || p.again {
		t.Fatal(v)
	}
	if v := enter("1234"); !strings.Contains(v, "The same PIN again") {
		t.Fatal(v)
	}
	// a mismatch sets nothing, and starts over
	if v := enter("1235"); !strings.Contains(v, "aren't the same") || got != "" || p.again || p.first != "" {
		t.Fatalf("got %q:\n%s", got, v)
	}
	enter("2468")
	enter("2468")
	if got != "2468" || m.top() == screen(p) {
		t.Fatalf("got %q, on %T", got, m.top())
	}
	// esc sets nothing
	got = ""
	m.push(newPINPrompt("Change PIN", "", func(string) error { return nil }, func(pin string) error { got = pin; return nil }))
	typeText(t, m, "1111")
	bpress(t, m, "enter", "esc")
	if got != "" || len(m.stack) != 1 {
		t.Fatalf("esc: %q, %d screens", got, len(m.stack))
	}
}
