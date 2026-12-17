// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// pinPrompt asks for a new PIN, twice, and never shows it.
type pinPrompt struct {
	label, hint string
	valid       func(pin string) error // is it a PIN? asked after the first entry
	set         func(pin string) error // both entries matched
	input       textinput.Model
	first       string
	again       bool
	err         string
}

func newPINPrompt(label, hint string, valid, set func(string) error) *pinPrompt {
	p := &pinPrompt{label: label, hint: hint, valid: valid, set: set, input: textinput.New()}
	p.input.Cursor.SetMode(cursor.CursorStatic)
	p.input.Prompt = "› "
	p.input.EchoMode = textinput.EchoPassword
	p.input.EchoCharacter = '•'
	p.input.Focus()
	return p
}

func (p *pinPrompt) title() string   { return p.label }
func (p *pinPrompt) keys() string    { return "enter next · esc cancel" }
func (p *pinPrompt) capturing() bool { return true }

func (p *pinPrompt) update(m *Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "esc":
			return m.pop()
		case "enter":
			return p.enter(m)
		}
		p.err = ""
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	return cmd
}

func (p *pinPrompt) enter(m *Model) tea.Cmd {
	pin := p.input.Value()
	p.input.SetValue("")
	p.err = ""
	if !p.again {
		if err := p.valid(pin); err != nil {
			p.err = err.Error()
			return nil
		}
		p.first, p.again = pin, true
		return nil
	}
	first := p.first
	p.first, p.again = "", false
	if pin != first {
		p.err = "The two PINs aren't the same. Enter the new PIN again."
		return nil
	}
	if err := p.set(pin); err != nil {
		p.err = err.Error()
		return nil
	}
	return m.pop()
}

func (p *pinPrompt) view(m *Model) string {
	var b strings.Builder
	ask := "New PIN"
	if p.again {
		ask = "The same PIN again"
	}
	b.WriteString(sText.Render(ask) + "\n\n" + p.input.View() + "\n")
	if p.hint != "" {
		b.WriteString("\n" + sDim.Render(p.hint) + "\n")
	}
	if p.err != "" {
		b.WriteString("\n" + sErr.Render("✗ "+p.err) + "\n")
	}
	return b.String()
}
