// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/cardsettings"
	"quaver/internal/vault"
)

// confirm asks before something that other computers notice.
type confirm struct {
	name, text string
	yes        func(*Model) tea.Cmd // once this screen is gone
}

func (c *confirm) title() string   { return c.name }
func (c *confirm) keys() string    { return "y go on · any other key back" }
func (c *confirm) capturing() bool { return true }

func (c *confirm) update(m *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	cmd := m.pop()
	if k.String() != "y" {
		return cmd
	}
	return tea.Batch(cmd, c.yes(m))
}

func (c *confirm) view(*Model) string {
	var b strings.Builder
	for _, p := range strings.Split(c.text, "\n") {
		b.WriteString(sText.Render(indent(wrap(p, 84), "  ")) + "\n\n")
	}
	return b.String() + sAccent.Render("  y go on · any other key back") + "\n"
}

// passphrase asks for the player's passphrase: a new one, typed twice or
// made here, or (once) the one it has. What's typed is never shown. One
// that's made is, until it's accepted.
type passphrase struct {
	name, done string
	p          *playerState
	once       bool
	do         func(st *cardsettings.Store, mount, pass string) error
	input      textinput.Model
	first      string
	again      bool
	made       string
	busy       bool
	err        string
}

// passphraseMsg is do's end. It never has the passphrase.
type passphraseMsg struct {
	s   *passphrase
	err error
}

func newPassphrase(p *playerState, name, done string, do func(*cardsettings.Store, string, string) error) *passphrase {
	s := &passphrase{p: p, name: name, done: done, do: do, input: textinput.New()}
	s.input.Cursor.SetMode(cursor.CursorStatic)
	s.input.Prompt = "  › "
	s.input.EchoMode = textinput.EchoPassword
	s.input.EchoCharacter = '•'
	s.input.Focus()
	return s
}

func (s *passphrase) title() string   { return s.name }
func (s *passphrase) capturing() bool { return true }
func (s *passphrase) keys() string {
	if s.once {
		return "enter done · esc not now"
	}
	return "enter next · ctrl+g make one for me · esc cancel"
}

func (s *passphrase) forget() {
	s.input.SetValue("")
	s.first, s.again, s.made = "", false, ""
}

func (s *passphrase) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case passphraseMsg:
		s.busy = false
		if msg.err != nil {
			s.err = s.why(msg.err)
			return nil
		}
		_, err := m.env.Cfg.Reload() // what came from the player
		cmd := m.pop()
		m.status = s.done
		m.fail(err)
		return cmd
	case tea.KeyMsg:
		if s.busy {
			return nil
		}
		s.err = ""
		switch msg.String() {
		case "esc":
			s.forget()
			return m.pop()
		case "ctrl+g":
			if !s.once {
				s.forget()
				s.made = vault.Generate()
			}
			return nil
		case "enter":
			return s.enter(m)
		}
		if s.made != "" {
			return nil // it's taken as it is, or not
		}
	}
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(msg)
	return cmd
}

func (s *passphrase) enter(m *Model) tea.Cmd {
	pass, first := s.input.Value(), s.first
	again, made := s.again, s.made
	s.forget()
	switch {
	case made != "":
		pass = made
	case s.once:
		if pass == "" {
			return nil
		}
	case !again:
		if err := vault.CheckPassphrase(pass); err != nil {
			s.err = err.Error()
			return nil
		}
		s.first, s.again = pass, true
		return nil
	case pass != first:
		s.err = "The two weren't the same. Type the new passphrase again."
		return nil
	}
	s.busy = true
	env, mount, do := m.env, s.p.mount, s.do
	return func() tea.Msg { // making a key from it takes a moment
		return passphraseMsg{s, env.onPlayer(mount, func(st *cardsettings.Store, mount string) error { return do(st, mount, pass) })}
	}
}

func (s *passphrase) why(err error) string {
	switch {
	case errors.Is(err, vault.ErrPassphrase):
		return "That isn't this player's passphrase. Nothing was changed."
	case errors.Is(err, cardsettings.ErrVaultExists), errors.Is(err, cardsettings.ErrVaultHere):
		return "There's a passphrase already. Press esc to see."
	}
	return inTUI(err.Error())
}

func (s *passphrase) view(*Model) string {
	var b strings.Builder
	dim := func(t string) { b.WriteString(sDim.Render(indent(wrap(t, 84), "  ")) + "\n\n") }
	switch {
	case s.busy:
		b.WriteString(sAccent.Render("  Working…") + "\n")
		return b.String()
	case s.made != "":
		b.WriteString(sText.Render("  Your passphrase:") + "\n\n" + sAccent.Render("    "+s.made) + "\n\n")
		dim("Write it down or put it in a password manager now: it isn't shown again, and quaver doesn't keep it.")
		b.WriteString(sText.Render("  enter use it · ctrl+g another one · esc cancel") + "\n")
		return b.String()
	case s.once:
		b.WriteString(sText.Render("  The passphrase of "+s.p.name) + "\n\n" + s.input.View() + "\n\n")
		dim("You type it once on this computer. It isn't kept, only the key made from it, in this computer's keychain.")
	case s.again:
		b.WriteString(sText.Render("  The same again") + "\n\n" + s.input.View() + "\n\n")
	default:
		b.WriteString(sText.Render(fmt.Sprintf("  A passphrase of at least %d characters, or ctrl+g to have one made", vault.MinPassphrase)) + "\n\n" + s.input.View() + "\n\n")
		dim("It encrypts your passwords and private links on the player. You type it once on each computer.")
		dim("If you forget it, a computer that's already set up can choose a new one. Quaver itself can't tell you what it was.")
	}
	if s.err != "" {
		b.WriteString(sErr.Render(indent(wrap("✗ "+s.err, 84), "  ")) + "\n")
	}
	return b.String()
}
