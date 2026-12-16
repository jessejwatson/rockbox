// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/subsonic"
)

type servers struct{ list }

func newServers(m *Model) *servers { return &servers{} }

func (s *servers) title() string { return "Servers" }
func (s *servers) keys() string  { return "↑/↓ move · a add · enter/e edit · d sign out" }

func (s *servers) update(m *Model, msg tea.Msg) tea.Cmd {
	s.n = len(m.env.Cfg.Servers)
	s.cursor = min(s.cursor, max(s.n-1, 0)) // a card may have removed some (DB-T08)
	k, ok := msg.(tea.KeyMsg)
	if !ok || s.move(k) {
		return nil
	}
	switch k.String() {
	case "a":
		return m.push(newServerForm(m, -1))
	case "e", "enter":
		if s.n > 0 {
			return m.push(newServerForm(m, s.cursor))
		}
	case "d":
		if s.n > 0 {
			srv := m.env.Cfg.Servers[s.cursor]
			if err := m.env.Keys.Delete(keychain.Account(srv.Username, srv.URL)); err != nil {
				m.fail(err)
				return nil
			}
			m.env.Cfg.Servers = append(m.env.Cfg.Servers[:s.cursor], m.env.Cfg.Servers[s.cursor+1:]...)
			m.fail(m.env.SaveCfg())
			m.status = "Signed out of " + srv.Name + " and removed its keychain entry."
			if m.env.Cfg.SyncSettingsOn() { // DB-T08
				m.status += " The card removes the server from your other computers too."
			}
			s.cursor = 0
		}
	}
	return nil
}

func (s *servers) view(m *Model) string {
	var b strings.Builder
	if len(m.env.Cfg.Servers) == 0 {
		b.WriteString(sDim.Render("  No servers yet. Press a to add your Navidrome server.") + "\n")
	}
	for i, srv := range m.env.Cfg.Servers {
		state := "signed in"
		if _, err := m.env.Keys.Get(keychain.Account(srv.Username, srv.URL)); err != nil {
			state = "no saved credential"
		}
		b.WriteString(row(i == s.cursor, fmt.Sprintf("%-14s %s · %s · %s", srv.Name, srv.URL, srv.Username, state)))
	}
	return b.String()
}

// ---- add/edit form ----

type testedMsg struct {
	err    error
	apiKey bool
}

type serverForm struct {
	idx     int
	inputs  []textinput.Model
	focus   int
	useKey  bool
	testing bool
	// stored is the server's saved credential when editing; a blank
	// Password/API key field means "keep it".
	stored *keychain.Secret
}

var formLabels = []string{"Name", "URL", "Username", "Password"}

func newServerForm(m *Model, idx int) *serverForm {
	f := &serverForm{idx: idx}
	for i, l := range formLabels {
		ti := textinput.New()
		ti.Cursor.SetMode(cursor.CursorStatic)
		ti.Placeholder = l
		ti.CharLimit = 256
		ti.Width = 48
		if i == 3 {
			ti.EchoMode = textinput.EchoPassword
		}
		f.inputs = append(f.inputs, ti)
	}
	if idx >= 0 {
		srv := m.env.Cfg.Servers[idx]
		f.inputs[0].SetValue(srv.Name)
		f.inputs[1].SetValue(srv.URL)
		f.inputs[2].SetValue(srv.Username)
		if sec, err := m.env.Keys.Get(keychain.Account(srv.Username, srv.URL)); err == nil {
			f.useKey = sec.Kind == keychain.KindAPIKey
			f.stored = &sec
			f.inputs[3].Placeholder = "leave blank to keep current"
		}
	}
	f.inputs[0].Focus()
	return f
}

func (f *serverForm) title() string {
	if f.idx < 0 {
		return "Add server"
	}
	return "Edit server"
}
func (f *serverForm) keys() string {
	return "tab/↓ next · shift+tab/↑ previous · ctrl+k password or API key · enter on the last field: test and save"
}
func (f *serverForm) capturing() bool { return true }

func (f *serverForm) setFocus(i int) {
	f.inputs[f.focus].Blur()
	f.focus = (i + len(f.inputs)) % len(f.inputs)
	f.inputs[f.focus].Focus()
}

func (f *serverForm) values() (name, url, user, secret string) {
	v := func(i int) string { return strings.TrimSpace(f.inputs[i].Value()) }
	return v(0), config.NormURL(v(1)), v(2), f.inputs[3].Value()
}

// secret returns the credential to test and save: the typed one, or the
// stored one when the field is blank while editing and the kind (password
// or API key) wasn't switched with ctrl+k. ok is false if there is none.
func (f *serverForm) secret() (keychain.Secret, bool) {
	kind := keychain.KindPassword
	if f.useKey {
		kind = keychain.KindAPIKey
	}
	if v := f.inputs[3].Value(); v != "" {
		return keychain.Secret{Kind: kind, Value: v}, true
	}
	if f.stored != nil && f.stored.Kind == kind {
		return *f.stored, true
	}
	return keychain.Secret{}, false
}

func (f *serverForm) test(m *Model) tea.Cmd {
	_, url, user, _ := f.values()
	sec, _ := f.secret()
	secret, useKey := sec.Value, sec.Kind == keychain.KindAPIKey
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c := subsonic.New(url, user)
		c.HTTP = m.env.HTTP
		if useKey {
			c.APIKey = secret
		} else {
			c.Password = secret
		}
		if err := c.Ping(ctx); err != nil {
			return testedMsg{err: err}
		}
		ex, err := c.Extensions(ctx)
		if err != nil {
			return testedMsg{err: err}
		}
		return testedMsg{apiKey: ex["apiKeyAuthentication"]}
	}
}

func (f *serverForm) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case testedMsg:
		f.testing = false
		if msg.err != nil {
			m.fail(msg.err)
			return nil
		}
		return f.save(m, true, msg.apiKey)
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			return m.pop()
		case "tab", "down":
			f.setFocus(f.focus + 1)
			return nil
		case "shift+tab", "up":
			f.setFocus(f.focus - 1)
			return nil
		case "ctrl+k":
			f.useKey = !f.useKey
			return nil
		case "enter":
			if f.focus < len(f.inputs)-1 {
				f.setFocus(f.focus + 1)
				return nil
			}
			_, url, user, _ := f.values()
			_, ok := f.secret()
			if url == "" || !ok || (user == "" && !f.useKey) {
				m.err = "URL, username and password (or API key) are required."
				return nil
			}
			m.err = ""
			if f.idx >= 0 && f.inputs[3].Value() == "" {
				if old := m.env.Cfg.Servers[f.idx]; old.URL == url && old.Username == user {
					// Only the name changed: the stored credential is untouched.
					return f.save(m, false, false)
				}
			}
			f.testing = true
			return f.test(m)
		}
	}
	var cmd tea.Cmd
	f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	return cmd
}

// save writes the credential (when writeKey) and the server to the config.
// When the URL or username changed, the credential is stored under the new
// keychain account before the old one is deleted, so it is never lost.
func (f *serverForm) save(m *Model, writeKey, apiKeyHint bool) tea.Cmd {
	name, url, user, _ := f.values()
	if name == "" {
		name = url
	}
	if writeKey {
		sec, _ := f.secret()
		if err := m.env.Keys.Set(keychain.Account(user, url), sec); err != nil {
			m.fail(err)
			return nil
		}
	}
	srv := config.Server{Name: name, URL: url, Username: user}
	oldAcct := ""
	if f.idx >= 0 {
		old := m.env.Cfg.Servers[f.idx]
		oldAcct = keychain.Account(old.Username, old.URL)
		m.env.Cfg.Servers[f.idx] = srv
	} else {
		m.env.Cfg.Servers = append(m.env.Cfg.Servers, srv)
	}
	if err := m.env.SaveCfg(); err != nil {
		m.fail(err)
		return nil
	}
	// Delete the old account only once the new one is stored and the config
	// points at it.
	if writeKey && oldAcct != "" && oldAcct != keychain.Account(user, url) {
		_ = m.env.Keys.Delete(oldAcct)
	}
	cmd := m.pop()
	m.status = "Saved " + name + "."
	if a, ok := m.env.Keys.(*keychain.Auto); ok && writeKey {
		if n := a.TakeNotice(); n != "" { // B1-T55: once, the first time
			m.status += " " + n
		}
	}
	if apiKeyHint && !f.useKey {
		m.status += " This server supports API keys: you can switch to one with ctrl+k when editing."
	}
	return cmd
}

func (f *serverForm) view(m *Model) string {
	var b strings.Builder
	for i, in := range f.inputs {
		label := formLabels[i]
		if i == 3 && f.useKey {
			label = "API key"
		}
		b.WriteString(sDim.Render(fmt.Sprintf("  %-9s", label)) + " " + in.View() + "\n")
	}
	auth := "password (Subsonic token auth)"
	if f.useKey {
		auth = "API key (OpenSubsonic)"
	}
	where := "in the system keychain"
	if goos == "linux" { // B1-T55: no keyring on a server
		where = "in the system keyring (or, without one, a file only you can read)"
	}
	b.WriteString("\n" + sDim.Render("  Sign in with: "+auth+". Credentials are stored "+where+", never on the card.") + "\n")
	if f.testing {
		b.WriteString(sAccent.Render("  Testing the connection…") + "\n")
	}
	return b.String()
}
