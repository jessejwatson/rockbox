// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/vault"
)

// SET-T03: "Sync to player", what of this computer's settings is on the
// player for the user's other computers, and the passphrase that encrypts
// the secret ones. Without a player plugged in it works on this computer's
// copies (cardsettings.Store.Unplugged).

// store is the settings' store, with the UI's keychain.
func (e *Env) store() *cardsettings.Store {
	st := &cardsettings.Store{Log: e.logger()}
	if k, ok := e.Keys.(cardsettings.Keys); ok {
		st.Keys = k
	}
	return st
}

// onPlayer runs fn on the card at mount, or on this computer's copies.
func (e *Env) onPlayer(mount string, fn func(st *cardsettings.Store, mount string) error) error {
	if mount == "" {
		return e.store().Unplugged(fn)
	}
	if _, err := os.Stat(config.DevicePath(mount)); err != nil {
		return errors.New("the player was unplugged: nothing was changed")
	}
	if device.ReadLock(mount) != nil {
		return errors.New("the player is syncing: try again when it's done")
	}
	return fn(e.store(), mount)
}

// pluggedIn is a card that's set up, and its vault as it was last seen.
type pluggedIn struct {
	mount, name string
	off         bool // settings don't travel
	vault       vault.State
	leftOff     int
	others      []string
	busy        bool // a sync has it, or it couldn't be read: not looked at
}

func cardName(mount string) string {
	if d, err := config.LoadDevice(mount); err == nil && d.Name != "" {
		return d.Name
	}
	return filepath.Base(mount)
}

// playerState is what the screens about it need to know.
type playerState struct {
	mount, name string // "": none is plugged in
	more        bool   // another one is too
	off         bool
	syncing     bool
	vault       cardsettings.VaultStatus
	others      []string // the other computers
	profile     string   // the one this computer uses (an open vault's)
	waiting     bool     // and it has changes that wait for an OK here
	err         error
}

// playerMsg is a playerState for a screen, wherever it is in the stack.
type playerMsg struct {
	s screen
	p playerState
}

// loadPlayer looks at the card at prefer, or the first one plugged in.
func loadPlayer(env *Env, s screen, prefer string) tea.Cmd {
	return func() tea.Msg { return playerMsg{s, env.player(prefer)} }
}

func (e *Env) player(prefer string) (p playerState) {
	n := 0
	for _, c := range device.Detect(e.Roots()) {
		if _, err := os.Stat(config.DevicePath(c.Mount)); err != nil {
			continue
		}
		if n++; p.mount == "" || c.Mount == prefer {
			p.mount, p.name = c.Mount, cardName(c.Mount)
		}
	}
	p.more = n > 1
	st := e.store()
	cfg, err := config.Load()
	if err != nil {
		p.err = err
		return p
	}
	p.off = !cfg.SyncSettingsOn()
	look := func(st *cardsettings.Store, mount string) error {
		v, err := st.VaultStatus(mount)
		if err != nil {
			return err
		}
		p.vault = *v
		if v.State != vault.Open {
			return nil
		}
		ps, err := st.Profiles(mount)
		if err != nil {
			return err
		}
		for _, x := range ps.List {
			if x.ID == ps.Enabled {
				p.profile, p.waiting = x.Name, len(ps.Waiting) > 0
			}
		}
		return nil
	}
	switch {
	case p.mount == "" && p.off:
	case p.mount == "":
		p.err = st.Unplugged(look)
	default:
		if p.syncing = device.ReadLock(p.mount) != nil; !p.syncing {
			if _, err := st.Merge(p.mount); err != nil {
				p.err = err
				return p
			}
		}
		p.err = look(st, p.mount)
	}
	if p.err == nil {
		p.others, p.err = st.Computers()
	}
	return p
}

// cantRemove is why a server can't be removed everywhere from here; "" if
// it can.
func (p *playerState) cantRemove() string {
	switch {
	case p.err != nil:
		return inTUI(p.err.Error())
	case p.off:
		return "this computer's settings don't travel on the player"
	case p.syncing:
		return "the player is syncing"
	}
	switch p.vault.State {
	case vault.Open:
		return ""
	case vault.Locked:
		return "the player's passphrase hasn't been entered on this computer"
	case vault.Damaged:
		return "the passwords on the player are damaged"
	case vault.Newer:
		return "the player's passwords are from a newer quaver: upgrade this one"
	}
	return "it needs a passphrase for the player, and there's none yet"
}

// commands are what the packages below say to type. Here it's a key.
var (
	commands = regexp.MustCompile(`quaver vault [a-z-]+`)
	profiles = regexp.MustCompile(`quaver profile [a-z]+( "[^"]*")?`)
)

// inTUI puts the UI's own way in a message made for the command line.
func inTUI(s string) string {
	s = profiles.ReplaceAllString(s, "press v on Home, then Profiles")
	return commands.ReplaceAllString(s, "press v on Home")
}

func names(l []string) string {
	switch len(l) {
	case 0:
		return ""
	case 1:
		return l[0]
	}
	return strings.Join(l[:len(l)-1], ", ") + " and " + l[len(l)-1]
}

// otherComputers are named where something affects them.
func (p *playerState) otherComputers() string {
	if len(p.others) == 0 {
		return "your other computers"
	}
	return names(p.others)
}

func upper(s string) string {
	r := []rune(s)
	if len(r) > 0 && strings.HasPrefix(s, "your ") {
		r[0] = 'Y'
	}
	return string(r)
}

// later says when a change made without the player gets there.
func (p *playerState) later() string {
	if p.mount == "" {
		return " It goes to the player the next time it's plugged in."
	}
	return ""
}

// ---- the screen ----

type playerAction struct {
	label string
	open  func(*Model) tea.Cmd
}

type playerScreen struct {
	list
	prefer string
	p      *playerState // nil: not looked yet
	acts   []playerAction
	busy   bool
}

func newPlayerScreen(_ *Model, mount string) *playerScreen { return &playerScreen{prefer: mount} }

func (s *playerScreen) title() string { return "Sync to player" }
func (s *playerScreen) keys() string  { return "↑/↓ move · enter choose · r look again" }

func (s *playerScreen) init(m *Model) tea.Cmd    { return loadPlayer(m.env, s, s.prefer) }
func (s *playerScreen) refresh(m *Model) tea.Cmd { return s.init(m) }

// shared looks again when a card came, went or changed.
func (s *playerScreen) shared(m *Model) tea.Cmd {
	if s.p == nil || s.busy {
		return nil
	}
	var now *pluggedIn
	for i, c := range m.cards {
		if now == nil || c.mount == s.p.mount {
			now = &m.cards[i]
		}
	}
	if now == nil && s.p.mount == "" || now != nil && now.mount == s.p.mount && now.off == s.p.off &&
		(now.off || now.vault == s.p.vault.State && now.leftOff == len(s.p.vault.LeftOff) && slices.Equal(now.others, s.p.others)) && s.p.more == (len(m.cards) > 1) {
		return nil
	}
	return s.init(m)
}

func (s *playerScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case playerMsg:
		s.p = &msg.p
		s.actions(m)
	case repairedMsg:
		s.busy = false
		if msg.err != nil {
			m.err = inTUI(msg.err.Error())
		} else {
			m.status = "The passwords and private links on the player are written again, from this computer's."
		}
		return s.init(m)
	case tea.KeyMsg:
		if s.move(msg) || s.busy {
			return nil
		}
		switch msg.String() {
		case "r":
			return s.init(m)
		case "enter":
			if s.cursor < len(s.acts) {
				return s.acts[s.cursor].open(m)
			}
		}
	}
	return nil
}

type repairedMsg struct {
	s   *playerScreen
	err error
}

func (s *playerScreen) actions(_ *Model) {
	p := s.p
	s.acts = nil
	add := func(label string, open func(*Model) tea.Cmd) { s.acts = append(s.acts, playerAction{label, open}) }
	defer func() { s.n = len(s.acts); s.cursor = min(s.cursor, max(s.n-1, 0)) }()
	if p.more {
		add("Another player…", func(m *Model) tea.Cmd {
			var l []string
			for _, c := range device.Detect(m.env.Roots()) {
				if _, err := os.Stat(config.DevicePath(c.Mount)); err == nil {
					l = append(l, c.Mount)
				}
			}
			for i, x := range l {
				if x == p.mount {
					s.prefer = l[(i+1)%len(l)]
				}
			}
			return s.init(m)
		})
	}
	if p.err != nil || p.off || p.syncing {
		return
	}
	reset := func(label string) {
		add(label, func(m *Model) tea.Cmd {
			return m.push(&confirm{name: "Start again", text: "This makes a new passphrase, and puts this computer's passwords and private links on the player in place of what's there. " +
				"What only another computer put there is gone from the player.\n" +
				"On " + p.otherComputers() + ": they keep the passwords they have, and share nothing more until the new passphrase is entered on each.\n" +
				"If one of them still shows its passwords as on the player, choose a new passphrase on that one instead: then nothing is lost.",
				yes: func(m *Model) tea.Cmd {
					return m.push(newPassphrase(p, "New passphrase", "A new passphrase is set."+p.later(), func(st *cardsettings.Store, mount, pass string) error {
						_, err := st.ResetVault(mount, pass)
						return err
					}))
				}})
		})
	}
	switch p.vault.State {
	case vault.None:
		done := "Passwords and private links are on the player now, encrypted."
		if p.mount == "" {
			done = "Passwords and private links go to the player, encrypted, the next time it's plugged in."
		}
		done += " On each of your other computers, enter the passphrase once, with the player plugged in."
		add("Create a passphrase…", func(m *Model) tea.Cmd {
			return m.push(newPassphrase(p, "Create a passphrase", done,
				func(st *cardsettings.Store, mount, pass string) error {
					_, err := st.CreateVault(mount, pass)
					return err
				}))
		})
	case vault.Locked:
		add("Enter the passphrase…", func(m *Model) tea.Cmd { return m.push(s.unlock()) })
		reset("Forgotten it? Start again with a new one…")
	case vault.Open:
		l := "Profiles: this computer's own settings…"
		if p.profile != "" {
			l = "Profiles: this computer uses " + p.profile + "…"
		}
		if p.waiting {
			l += " changes wait for your OK"
		}
		add(l, func(m *Model) tea.Cmd { return m.push(newProfiles(p)) })
		add("Change the passphrase…", func(m *Model) tea.Cmd {
			return m.push(&confirm{name: "Change the passphrase", text: "You don't need the old one for this.\n" +
				"On " + p.otherComputers() + ": they go on working with what they have, and share nothing more until the new passphrase is entered on each.\n" +
				"If someone else knew the old passphrase, change the passwords themselves too: they may have a copy of the player's files.",
				yes: func(m *Model) tea.Cmd {
					return m.push(newPassphrase(p, "New passphrase", "The passphrase is changed."+p.later(), func(st *cardsettings.Store, mount, pass string) error {
						_, err := st.ChangeVaultPassphrase(mount, pass)
						return err
					}))
				}})
		})
	case vault.Damaged:
		if p.vault.Here {
			add("Write them again from this computer", func(m *Model) tea.Cmd {
				s.busy = true
				env := m.env
				return func() tea.Msg {
					return repairedMsg{s, env.onPlayer(p.mount, func(st *cardsettings.Store, mount string) error {
						_, err := st.RepairVault(mount)
						return err
					})}
				}
			})
		}
		reset("Start again with a new passphrase…")
	}
}

// unlock asks for the passphrase of the card that's locked.
func (s *playerScreen) unlock() *passphrase {
	p := newPassphrase(s.p, "Enter the passphrase", "This computer has the passwords and private links from the player now. It won't ask again.",
		func(st *cardsettings.Store, mount, pass string) error {
			_, err := st.UnlockVault(mount, pass)
			return err
		})
	p.once = true
	return p
}

func (s *playerScreen) view(m *Model) string {
	if s.p == nil {
		return sDim.Render("  Looking…") + "\n"
	}
	p := s.p
	var b strings.Builder
	para := func(st func(...string) string, t string) { b.WriteString(st(indent(wrap(t, 84), "  ")) + "\n") }
	head := "No player is plugged in: this is this computer's copy. What you change here goes to the player the next time it's plugged in."
	if p.mount != "" {
		head = p.name + " · plugged in"
	}
	para(sDim.Render, head)
	b.WriteString("\n")
	ok, bad := func(t string) { para(sText.Render, "✓ "+t) }, func(t string) { para(sAccent.Render, "! "+t) }
	switch {
	case p.err != nil:
		b.WriteString(sErr.Render(indent(wrap("✗ "+inTUI(p.err.Error()), 84), "  ")) + "\n")
	case p.off:
		bad("This computer's settings stay on this computer. They travel on the player once this is on:")
		para(sText.Render, "quaver config set sync_settings_to_card on")
	default:
		if p.mount != "" {
			ok("Servers, podcasts, the briefing and About me are on the player. Anyone holding it can read those.")
		}
		switch p.vault.State {
		case vault.Open:
			where := "on the player"
			if p.mount == "" {
				where = "in this computer's copy"
			}
			ok(fmt.Sprintf("Passwords and private links are %s too, encrypted (%d of them).", where, len(p.vault.Items)))
			if len(p.others) > 0 {
				para(sDim.Render, "Shared with: "+names(p.others)+".")
			}
		case vault.None:
			bad("Passwords and private links are only on this computer: there's no passphrase to encrypt them with.")
			if p.mount == "" {
				para(sDim.Render, "If your player has one already, from another computer, plug it in and enter that one instead.")
			}
		case vault.Locked:
			switch {
			case p.vault.Changed:
				bad("The passphrase was changed on another computer. Until you enter the new one here, passwords and private links don't go either way.")
			case p.vault.Other:
				bad("This player has another passphrase than this computer's. Enter the player's, and the two are put together.")
			default:
				bad("Passwords and private links from another computer are on the player, encrypted. To use them here, enter the passphrase once.")
			}
		case vault.Damaged:
			bad("The passwords and private links on the player are damaged and can't be read.")
			if !p.vault.Here {
				para(sDim.Render, "If another computer had them, plug the player in there and write them again from that one.")
			}
		case vault.Newer:
			bad("The passwords and private links on the player are from a newer quaver. Upgrade this one to use them.")
		}
		if len(p.vault.LeftOff) > 0 {
			b.WriteString("\n" + sDim.Render("  Not on the player:") + "\n")
			for _, x := range p.vault.LeftOff {
				b.WriteString(sDim.Render("    "+x.Name+": "+x.Why) + "\n")
			}
		}
		if p.syncing {
			b.WriteString("\n")
			para(sDim.Render, "The player is syncing: come back when it's done to change anything here.")
		}
	}
	b.WriteString("\n")
	for i, a := range s.acts {
		b.WriteString(row(i == s.cursor, a.label))
	}
	if s.busy {
		b.WriteString(sAccent.Render("  Working…") + "\n")
	}
	return b.String()
}
