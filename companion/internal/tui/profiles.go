// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/cardsettings"
	"quaver/internal/profile"
)

// SET-T03: the profiles (SET-T02), a computer's own settings, kept in the
// player's vault. This computer uses one; another is never used here until
// the user enables it, after seeing what it changes.

type profilesScreen struct {
	list
	p    *playerState
	ps   *cardsettings.Profiles
	err  error
	ask  *profile.Profile // to delete
	note string           // to say once the prompt is gone
}

func newProfiles(p *playerState) *profilesScreen { return &profilesScreen{p: p} }

func (s *profilesScreen) title() string { return "Profiles" }
func (s *profilesScreen) keys() string {
	return "↑/↓ move · enter see, enable or agree · n new for this computer · c copy · r rename · d delete"
}
func (s *profilesScreen) capturing() bool { return s.ask != nil }

// with runs one of the store's profile calls on the player, or this
// computer's copy, and shows the profiles as it leaves them.
func (s *profilesScreen) with(m *Model, fn func(st *cardsettings.Store, mount string) (*cardsettings.Profiles, error)) error {
	var ps *cardsettings.Profiles
	err := m.env.onPlayer(s.p.mount, func(st *cardsettings.Store, mount string) (err error) {
		ps, err = fn(st, mount)
		return err
	})
	if err != nil {
		return err
	}
	s.ps, s.err = ps, nil
	s.n = len(ps.List)
	s.cursor = min(s.cursor, max(s.n-1, 0))
	_, err = m.env.Cfg.Reload() // a profile enabled here
	return err
}

func (s *profilesScreen) load(m *Model) {
	s.err = s.with(m, func(st *cardsettings.Store, mount string) (*cardsettings.Profiles, error) { return st.Profiles(mount) })
}

func (s *profilesScreen) init(m *Model) tea.Cmd { s.load(m); return nil }
func (s *profilesScreen) refresh(m *Model) tea.Cmd {
	s.load(m)
	m.status, s.note = s.note, ""
	return nil
}

func (s *profilesScreen) selected() *profile.Profile {
	if s.ps == nil || s.cursor >= len(s.ps.List) {
		return nil
	}
	return &s.ps.List[s.cursor]
}

func (s *profilesScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	if p := s.ask; p != nil {
		s.ask = nil
		if k.String() != "y" {
			m.status = "Kept."
			return nil
		}
		if err := s.with(m, func(st *cardsettings.Store, mount string) (*cardsettings.Profiles, error) {
			return st.DeleteProfile(mount, p.ID)
		}); err != nil {
			m.err = inTUI(err.Error())
			return nil
		}
		m.status = "Deleted " + p.Name + "." + s.p.later()
		return nil
	}
	if s.move(k) {
		return nil
	}
	sel := s.selected()
	name := func(label, hint, value string, do func(st *cardsettings.Store, mount, name string) (*cardsettings.Profiles, error), done string) tea.Cmd {
		return m.push(newTextPrompt(label, hint, value, func(v string) error {
			v = strings.TrimSpace(v)
			if err := s.with(m, func(st *cardsettings.Store, mount string) (*cardsettings.Profiles, error) { return do(st, mount, v) }); err != nil {
				return fmt.Errorf("%s", inTUI(err.Error()))
			}
			s.note = fmt.Sprintf(done, v) + s.p.later()
			return nil
		}))
	}
	switch k.String() {
	case "enter":
		if sel != nil {
			return m.push(newOffer(s, *sel))
		}
	case "n":
		return name("New profile", "A name for this computer's settings as they are now. Nothing here changes.", "",
			func(st *cardsettings.Store, mount, v string) (*cardsettings.Profiles, error) {
				return st.NewProfile(mount, v)
			},
			"This computer now uses its own profile, %s. Nothing about how it works changed.")
	case "c":
		if sel != nil {
			id := sel.ID
			return name("Copy "+sel.Name, "The copy's name. It isn't used anywhere until a computer enables it.", "",
				func(st *cardsettings.Store, mount, v string) (*cardsettings.Profiles, error) {
					return st.CopyProfile(mount, id, v)
				},
				"Copied to %s.")
		}
	case "r":
		if sel != nil {
			id := sel.ID
			return name("Rename "+sel.Name, "Its new name, on every computer.", sel.Name,
				func(st *cardsettings.Store, mount, v string) (*cardsettings.Profiles, error) {
					return st.RenameProfile(mount, id, v)
				},
				"Renamed to %s.")
		}
	case "d":
		switch {
		case sel == nil:
		case sel.ID == s.ps.Enabled:
			m.err = "This computer uses " + sel.Name + ": enable another one first, or make one with n."
		default:
			x := *sel
			s.ask = &x
		}
	}
	return nil
}

// usedBy says which computers use p.
func (s *profilesScreen) usedBy(p profile.Profile) string {
	var by []string
	if _, here := p.UsedBy[s.ps.Computer]; here {
		by = append(by, "this computer")
	}
	if by = append(by, p.Others(s.ps.Computer)...); len(by) == 0 {
		return "not used"
	}
	return "used by " + names(by)
}

func (s *profilesScreen) view(m *Model) string {
	var b strings.Builder
	para := func(st func(...string) string, t string) { b.WriteString(st(indent(wrap(t, 84), "  ")) + "\n") }
	para(sDim.Render, "A profile is one computer's own settings: whether it syncs by itself, its folders, its briefing schedule, "+
		"the programs its briefing runs, where its updates come from. Computers that use the same one share it. "+
		"Another computer's is never used here until you enable it.")
	if s.p.mount == "" {
		para(sDim.Render, "No player is plugged in: changes go to it the next time it is.")
	}
	b.WriteString("\n")
	if s.err != nil {
		b.WriteString(sErr.Render(indent(wrap("✗ "+inTUI(s.err.Error()), 84), "  ")) + "\n")
		return b.String()
	}
	if s.ps == nil {
		return b.String()
	}
	dup := map[string]int{}
	for _, p := range s.ps.List {
		dup[strings.ToLower(p.Name)]++
	}
	for i, p := range s.ps.List {
		mark, n := "  ", p.Name
		if p.ID == s.ps.Enabled {
			mark = "● "
		}
		if dup[strings.ToLower(p.Name)] > 1 {
			n += " (" + p.Short() + ")"
		}
		line := fmt.Sprintf("%s%-20s %s · changed %s", mark, n, s.usedBy(p), ago(m.env.Now(), p.Changed))
		if p.ID == s.ps.Enabled && len(s.ps.Waiting) > 0 {
			line += " · waiting for your OK (enter)"
		}
		b.WriteString(row(i == s.cursor, line))
		if s.ask != nil && s.ask.ID == p.ID {
			t := "Delete " + p.Name + " from the player?"
			if o := p.Others(s.ps.Computer); len(o) > 0 {
				t += " " + names(o) + " keep its settings, in a new profile."
			}
			b.WriteString(sAccent.Render(indent(wrap(t+" y delete · any other key keep", 80), "      ")) + "\n")
		}
	}
	b.WriteString("\n" + sDim.Render("  ● this computer's") + "\n")
	return b.String()
}

// ---- one profile ----

// offer is a profile, and what enabling it would change here.
type offer struct {
	parent *profilesScreen
	p      profile.Profile
	o      *cardsettings.Offer
	err    error
}

func newOffer(parent *profilesScreen, p profile.Profile) *offer { return &offer{parent: parent, p: p} }

func (o *offer) title() string { return o.p.Name }
func (o *offer) keys() string {
	if o.o != nil && (!o.o.Current || len(o.o.Changes) > 0) {
		return "y enable · esc back"
	}
	return "esc back"
}

func (o *offer) init(m *Model) tea.Cmd {
	var got *cardsettings.Offer
	o.err = m.env.onPlayer(o.parent.p.mount, func(st *cardsettings.Store, mount string) (err error) {
		got, err = st.Offer(mount, o.p.ID)
		return err
	})
	o.o = got
	return nil
}

func (o *offer) update(m *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyMsg)
	if !ok || o.o == nil || k.String() != "y" || o.o.Current && len(o.o.Changes) == 0 {
		return nil
	}
	of := o.o
	err := o.parent.with(m, func(st *cardsettings.Store, mount string) (*cardsettings.Profiles, error) {
		return st.Enable(mount, of)
	})
	if err != nil {
		m.err = inTUI(err.Error())
		if strings.Contains(err.Error(), "look at it again") {
			o.init(m)
		}
		return nil
	}
	cmd := m.pop()
	if of.Current {
		m.status = "Agreed: this computer has the changes now."
	} else {
		m.status = "This computer now uses " + of.Profile.Name + ". Your settings until now stay in the profile you had."
	}
	m.status += o.parent.p.later()
	return cmd
}

func (o *offer) view(m *Model) string {
	var b strings.Builder
	para := func(st func(...string) string, t string) { b.WriteString(st(indent(wrap(t, 84), "  ")) + "\n") }
	if o.err != nil {
		b.WriteString(sErr.Render(indent(wrap("✗ "+inTUI(o.err.Error()), 84), "  ")) + "\n")
		return b.String()
	}
	if o.o == nil {
		return sDim.Render("  Looking…") + "\n"
	}
	of := o.o
	para(sText.Render, of.Profile.Name+" · "+o.parent.usedBy(of.Profile))
	b.WriteString("\n" + sSection.Render("  In it") + "\n")
	n := 0
	for _, c := range profile.Preview(nil, of.Profile.Values) {
		if c.To != "" {
			para(sText.Render, "  "+c.Label+": "+c.To)
			n++
		}
	}
	if n == 0 {
		para(sDim.Render, "  Nothing: it has the settings a new computer has.")
	}
	b.WriteString("\n")
	switch {
	case len(of.Changes) == 0 && of.Current:
		para(sText.Render, "This computer uses it.")
	case len(of.Changes) == 0:
		para(sText.Render, "Enabling it changes no setting on this computer.")
	case of.Current:
		para(sAccent.Render, "Another computer changed "+of.Profile.Name+". These wait for your OK on this one:")
	default:
		para(sAccent.Render, "Enabling it changes this on this computer:")
	}
	kind := profile.Kind(-1)
	for _, c := range of.Changes {
		if c.Kind != kind {
			kind = c.Kind
			b.WriteString(sSection.Render("  "+kind.String()) + "\n")
		}
		para(sText.Render, "  "+c.String())
	}
	if len(of.Changes) > 0 {
		b.WriteString("\n")
	}
	for _, x := range of.Missing {
		para(sDim.Render, "Note: "+x+". The setting is kept.")
	}
	if len(of.Others) > 0 && !of.Current {
		para(sDim.Render, "Shared with "+names(of.Others)+": a change on one reaches the others.")
		if of.Scheduled {
			para(sDim.Render, "It has a briefing schedule: each of these computers would make the briefing, and the first one that day goes on the player.")
		}
	}
	if !of.Current || len(of.Changes) > 0 {
		verb := "y enable it here"
		if of.Current {
			verb = "y agree"
		}
		b.WriteString("\n" + sAccent.Render("  "+verb+" · esc back") + "\n")
	}
	return b.String()
}
