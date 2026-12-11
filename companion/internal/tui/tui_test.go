// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"quaver/internal/config"
	"quaver/internal/fakesub"
	"quaver/internal/keychain"
	"quaver/internal/subsonic"
	qsync "quaver/internal/sync"
)

type fixture struct {
	srv   *fakesub.Server
	env   *Env
	root  string
	card  string
	fresh string
}

func newFixture(t *testing.T) *fixture {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	s := fakesub.New()
	t.Cleanup(s.Close)
	root := t.TempDir()
	card, fresh := filepath.Join(root, "H2"), filepath.Join(root, "NEW")
	d := config.NewDevice("Test H2")
	d.Server, d.Username, d.Libraries, d.EjectWhenDone, d.ReserveMB = s.URL, s.User, []string{"1"}, false, 1
	d.Save(card)
	os.MkdirAll(filepath.Join(fresh, ".rockbox"), 0o755)
	cfg := config.Defaults()
	cfg.Agent.Notify = false
	cfg.Servers = []config.Server{{Name: "Home", URL: s.URL, Username: s.User}}
	keys := &keychain.Memory{}
	keys.Set(keychain.Account(s.User, s.URL), keychain.Secret{Kind: keychain.KindPassword, Value: s.Password})
	env := &Env{Cfg: cfg, SaveCfg: func() error { return nil }, Keys: keys, Version: "test",
		Roots:        func() []string { return []string{root} },
		AgentRunning: func() bool { return false },
		Deps: qsync.Deps{FreeSpace: func(string) (uint64, error) { return 1 << 40, nil },
			Notify: func(string, string) {}, Eject: func(string) error { return nil }},
		ClientFor: func(*config.Device) (*subsonic.Client, error) { return s.Client(), nil },
	}
	return &fixture{srv: s, env: env, root: root, card: card, fresh: fresh}
}

// drive runs a command chain synchronously (bounded) and feeds messages back.
func drive(t *testing.T, m *Model, cmd tea.Cmd) {
	for i := 0; cmd != nil && i < 200; i++ {
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("command timed out")
		}
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				drive(t, m, c)
			}
			return
		}
		if msg == nil {
			return
		}
		_, cmd = m.Update(msg)
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(t *testing.T, m *Model, keys ...string) {
	for _, k := range keys {
		_, cmd := m.Update(key(k))
		drive(t, m, cmd)
	}
}

func TestScreensRenderLightAndDark(t *testing.T) {
	for _, dark := range []bool{false, true} {
		lipgloss.SetHasDarkBackground(dark)
		f := newFixture(t)
		m := New(f.env)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
		drive(t, m, m.Init())
		v := m.View()
		if !strings.Contains(v, "Test H2") || !strings.Contains(v, "new card") {
			t.Fatalf("home view:\n%s", v)
		}
		screens := []screen{newServers(m), newServerForm(m, -1), newServerForm(m, 0), newSettings(m, f.card),
			newSetup(m, f.fresh), newSyncScreen(m, f.card), newUpdates(m, f.card)}
		for _, s := range screens {
			m.stack = []screen{m.stack[0], s}
			if out := m.View(); !strings.Contains(out, s.title()) {
				t.Fatalf("%s did not render", s.title())
			}
			m.help = !m.help
			_ = m.View()
		}
	}
}

func TestSettingsAndSyncFlow(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	drive(t, m, m.Init())
	// open device settings for the managed card (first row)
	press(t, m, "e")
	st, ok := m.top().(*settings)
	if !ok {
		t.Fatalf("expected settings, got %T", m.top())
	}
	if len(st.folders) != 2 || !strings.Contains(m.View(), "Audiobooks") {
		t.Fatalf("folders not loaded: %v %v", st.folders, m.err)
	}
	// toggle library 2 (row index: Name, Server, lib1, lib2)
	press(t, m, "down", "down", "down", " ", "w")
	d, _ := config.LoadDevice(f.card)
	if len(d.Libraries) != 2 {
		t.Fatalf("libraries not saved: %v (%s)", d.Libraries, m.err)
	}
	press(t, m, "esc", "enter")
	ss, ok := m.top().(*syncScreen)
	if !ok || ss.stage != "confirm" {
		t.Fatalf("sync not at confirm: %T %+v %v", m.top(), ss, m.err)
	}
	if !strings.Contains(m.View(), "Add: 5") {
		t.Fatal(m.View())
	}
	press(t, m, "enter")
	if ss.stage != "done" || ss.err != nil || ss.result.Added != 5 {
		t.Fatalf("sync result: %+v %v", ss.result, ss.err)
	}
	if !strings.Contains(m.View(), "Done") {
		t.Fatal(m.View())
	}
}

func TestSetupNewCard(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	drive(t, m, m.Init())
	press(t, m, "down", "enter") // second card: NEW
	if _, ok := m.top().(*setup); !ok {
		t.Fatalf("expected setup, got %T", m.top())
	}
	press(t, m, "enter", "enter") // leave name field, create
	if _, ok := m.top().(*settings); !ok {
		t.Fatalf("expected settings after setup, got %T (%s)", m.top(), m.err)
	}
	if _, err := config.LoadDevice(f.fresh); err != nil {
		t.Fatal(err)
	}
}

func TestAddServer(t *testing.T) {
	f := newFixture(t)
	f.env.Cfg.Servers = nil
	m := New(f.env)
	drive(t, m, m.Init())
	press(t, m, "s", "a")
	for _, v := range []string{"Home", f.srv.URL, "jesse", "secret"} {
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(v)})
		drive(t, m, cmd)
		press(t, m, "enter")
	}
	if len(f.env.Cfg.Servers) != 1 || f.env.Cfg.Servers[0].Name != "Home" {
		t.Fatalf("server not added: %+v (%s)", f.env.Cfg.Servers, m.err)
	}
	if sec, err := f.env.Keys.Get(keychain.Account("jesse", f.srv.URL)); err != nil || sec.Value != "secret" {
		t.Fatal("credential not stored")
	}
}

// editServer opens Edit server for the first server, applies edits to the
// Name/URL/Username fields (nil = leave as is), leaves Password blank and
// presses enter through to the end.
func editServer(t *testing.T, m *Model, fields ...*string) {
	t.Helper()
	press(t, m, "s", "enter")
	form, ok := m.top().(*serverForm)
	if !ok {
		t.Fatalf("Edit server not open: %T", m.top())
	}
	for i, v := range fields {
		if v != nil {
			form.inputs[i].SetValue(*v)
		}
	}
	press(t, m, "enter", "enter", "enter", "enter")
}

func TestEditServerRenameKeepsCredential(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	drive(t, m, m.Init())
	f.srv.Close() // a rename must not need the server or a password
	name := "Living room"
	editServer(t, m, &name)
	if got := f.env.Cfg.Servers[0].Name; got != name {
		t.Fatalf("name = %q, err %q", got, m.err)
	}
	sec, err := f.env.Keys.Get(keychain.Account(f.srv.User, f.srv.URL))
	if err != nil || sec.Value != f.srv.Password || sec.Kind != keychain.KindPassword {
		t.Fatalf("credential changed: %+v %v", sec, err)
	}
}

func TestEditServerURLBlankPasswordMovesCredential(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	drive(t, m, m.Init())
	newURL := strings.Replace(f.srv.URL, "127.0.0.1", "localhost", 1)
	editServer(t, m, nil, &newURL)
	if got := f.env.Cfg.Servers[0].URL; got != newURL {
		t.Fatalf("url = %q, err %q", got, m.err)
	}
	sec, err := f.env.Keys.Get(keychain.Account(f.srv.User, newURL))
	if err != nil || sec.Value != f.srv.Password {
		t.Fatalf("credential not moved: %+v %v", sec, err)
	}
	if _, err := f.env.Keys.Get(keychain.Account(f.srv.User, f.srv.URL)); err == nil {
		t.Fatal("old keychain entry left behind")
	}
}

func TestEditServerBlankPasswordWithoutStoredRejected(t *testing.T) {
	f := newFixture(t)
	f.env.Keys.Delete(keychain.Account(f.srv.User, f.srv.URL))
	m := New(f.env)
	drive(t, m, m.Init())
	name := "Living room"
	editServer(t, m, &name)
	if !strings.Contains(m.err, "required") {
		t.Fatalf("blank password accepted: err %q", m.err)
	}
	if f.env.Cfg.Servers[0].Name != "Home" {
		t.Fatal("server saved without a credential")
	}
}
