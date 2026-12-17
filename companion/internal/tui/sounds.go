// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/sounds"
	qsync "quaver/internal/sync"
)

// The Sounds screen (SFS-T02): which Sleep & Focus Sounds a card takes, as
// `quaver sounds` sets them. Each change is saved as it's made: to the
// card's device.yaml, or for its next sync if it isn't plugged in.

type soundsScreen struct {
	list
	cards []soundCard
	at    int // the card shown
	all   []sounds.Sound
	errs  []error // what couldn't be listed
	busy  string  // a preview
	stop  context.CancelFunc
}

// soundCard is a card this computer knows, plugged in or not.
type soundCard struct {
	id, mount string // mount "": not plugged in
	dev       *config.Device
	state     map[string]device.SoundState
}

// soundPlayedMsg is a preview, done.
type soundPlayedMsg struct {
	screen *soundsScreen
	name   string
	err    error
}

// newSounds opens the screen on the card with that id, or the first.
func newSounds(m *Model, id string) *soundsScreen {
	s := &soundsScreen{}
	s.reload(m)
	for i, c := range s.cards {
		if c.id == id {
			s.at = i
		}
	}
	return s
}

func (s *soundsScreen) title() string { return "Sounds" }
func (s *soundsScreen) keys() string {
	return "↑/↓ move · space or enter choose · p play 10 seconds · r read again · changes are saved as you make them"
}

func (s *soundsScreen) refresh(m *Model) tea.Cmd { s.reload(m); return nil }

// reload reads the cards and the sounds again.
func (s *soundsScreen) reload(m *Model) {
	was := ""
	if c := s.card(); c != nil {
		was = c.id
	}
	s.cards, s.at = nil, 0
	here := map[string]bool{}
	for _, k := range kidsMounts(m) {
		c := soundCard{id: k.dev.ID, mount: k.mount, dev: k.dev}
		if st, err := device.LoadState(k.mount); err == nil {
			c.state = st.Sounds
		}
		here[c.id] = true
		s.cards = append(s.cards, c)
	}
	known, err := m.env.Cards.Cards()
	if err != nil {
		m.fail(err)
	}
	for _, k := range known {
		if !here[k.ID] {
			s.cards = append(s.cards, soundCard{id: k.ID, dev: k.PendingDevice()})
		}
	}
	for i, c := range s.cards {
		if c.id == was {
			s.at = i
		}
	}
	s.all, s.errs = sounds.List(m.env.Cfg.Sounds.ExtraDir)
}

func (s *soundsScreen) card() *soundCard {
	if s.at < len(s.cards) {
		return &s.cards[s.at]
	}
	return nil
}

// edit makes one change to the card's sounds as they are now.
func (s *soundsScreen) edit(m *Model, fn func(*config.DeviceSounds)) error {
	c := s.card()
	m.err, m.status = "", ""
	d, err := m.env.Cards.EditDevice(c.mount, c.id, func(d *config.Device) error { fn(&d.Sounds); return nil })
	if err != nil {
		return err
	}
	c.dev = d
	m.status = "Saved. The card changes at its next sync."
	if c.mount == "" {
		m.status = "Saved on this computer for the next sync of " + c.dev.Name + "."
	}
	return nil
}

func (s *soundsScreen) entries() []sounds.Entry {
	if c := s.card(); c != nil {
		return sounds.ForCard(c.dev.Sounds, s.all, c.state)
	}
	return sounds.ForCard(config.DeviceSounds{}, s.all, nil)
}

// soundRow is a row of the screen; entry is its sound, if it's one.
type soundRow struct {
	brow
	entry *sounds.Entry
}

func (s *soundsScreen) rows(m *Model) []soundRow {
	var rs []soundRow
	c := s.card()
	if c != nil {
		if len(s.cards) > 1 {
			rs = append(rs, soundRow{brow: brow{group: "Card", label: "Card", value: func() string {
				if c.mount == "" {
					return c.dev.Name + " (not plugged in)"
				}
				return c.dev.Name
			}, change: func(d int) {
				if d == 0 {
					d = 1
				}
				s.at = (s.at + d + len(s.cards)) % len(s.cards)
			}}})
		}
		rs = append(rs, soundRow{brow: brow{group: "Card", label: "Sounds", value: func() string {
			if c.dev.Sounds.Enabled {
				return "on"
			}
			return "off: space turns them on"
		}, change: func(int) {
			m.fail(s.edit(m, func(x *config.DeviceSounds) { sounds.Turn(x, !x.Enabled) }))
		}}})
	}
	rs = append(rs, soundRow{brow: brow{group: "Your own", label: "Folder", value: func() string {
		return orNone(m.env.Cfg.Sounds.ExtraDir, "none: enter to choose one")
	}, open: func(m *Model) tea.Cmd {
		return m.push(newTextPrompt("Your sounds' folder", "A folder on this computer. Its audio files are copied as they are; FLAC and WAV loop without a gap. Empty: none",
			m.env.Cfg.Sounds.ExtraDir, func(v string) error { return s.setFolder(m, v) }))
	}}})
	group := map[sounds.Group]string{sounds.Generated: "Noises, made by Quaver", sounds.Nature: "Nature", sounds.Yours: "Yours"}
	for _, e := range s.entries() {
		r := soundRow{entry: &e, brow: brow{group: group[e.Group], label: e.Name}}
		if c != nil {
			r.change = func(int) {
				m.fail(s.edit(m, func(x *config.DeviceSounds) {
					x.Items = sounds.Choose(x.Items, s.all, e.ID, !e.Chosen)
					x.Enabled = x.Enabled || !e.Chosen // choosing one turns Sounds on, as `quaver sounds add` does
				}))
			}
		}
		rs = append(rs, r)
	}
	return rs
}

func (s *soundsScreen) setFolder(m *Model, v string) error {
	dir := ""
	if v = strings.TrimSpace(v); v != "" {
		var err error
		if dir, err = sounds.CheckFolder(v); err != nil {
			return err
		}
	}
	was := m.env.Cfg.Sounds.ExtraDir
	m.env.Cfg.Sounds.ExtraDir = dir
	if err := m.env.SaveCfg(); err != nil {
		m.env.Cfg.Sounds.ExtraDir = was
		return err
	}
	s.all, s.errs = sounds.List(dir)
	m.status = "Saved."
	if c := s.card(); dir != "" && c != nil && c.dev.Sounds.Enabled {
		return s.edit(m, func(x *config.DeviceSounds) { sounds.AddYours(x) })
	}
	return nil
}

func (s *soundsScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	if p, ok := msg.(soundPlayedMsg); ok {
		if p.screen == s {
			s.busy, s.stop = "", nil
			if p.err != nil && !errors.Is(p.err, context.Canceled) {
				m.fail(p.err)
			}
			s.all, s.errs = sounds.List(m.env.Cfg.Sounds.ExtraDir) // it's cached now
		}
		return nil
	}
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	rs := s.rows(m)
	s.n = len(rs)
	if s.move(k) {
		return nil
	}
	r := rs[min(s.cursor, len(rs)-1)]
	change := func(d int) {
		if r.change != nil {
			r.change(d)
		}
	}
	switch k.String() {
	case "r":
		s.reload(m)
	case "left", "h":
		if r.entry == nil {
			change(-1)
		}
	case "right", "l":
		if r.entry == nil {
			change(1)
		}
	case " ", "enter":
		if r.open != nil {
			return r.open(m)
		}
		change(0)
	case "p":
		if r.entry != nil {
			return s.preview(m, *r.entry)
		}
	}
	return nil
}

// preview plays a sound's start here, or stops the one playing.
func (s *soundsScreen) preview(m *Model, e sounds.Entry) tea.Cmd {
	if s.stop != nil {
		s.stop()
		return nil
	}
	m.err, m.status = "", ""
	if e.File == nil {
		m.fail(fmt.Errorf("%s isn't on this computer, only on the card", e.Name))
		return nil
	}
	s.busy = "Playing 10 seconds of " + e.Name + ". p stops it."
	if !e.Cached {
		s.busy = "Getting " + e.Name + " ready, then playing 10 seconds of it. p stops it."
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	play := m.env.PlaySound
	return func() tea.Msg {
		defer cancel()
		p, err := e.File(ctx, nil)
		if err == nil {
			err = play(ctx, p)
		}
		return soundPlayedMsg{screen: s, name: e.Name, err: err}
	}
}

// soundDetail is what's said of a sound, after its name and size.
func (s *soundsScreen) detail(e sounds.Entry) string {
	var notes []string
	if e.Elsewhere != "" {
		notes = append(notes, "from "+e.Elsewhere)
	}
	if c := s.card(); c != nil && c.mount != "" {
		want := e.Chosen && c.dev.Sounds.Enabled
		switch {
		case e.OnCard && !want:
			notes = append(notes, "on the card until the next sync")
		case e.OnCard:
			notes = append(notes, "on the card")
		case want:
			notes = append(notes, "after the next sync")
		}
	}
	if e.Note != "" {
		notes = append(notes, e.Note)
	}
	return strings.Join(notes, " · ")
}

func (s *soundsScreen) view(m *Model) string {
	var b strings.Builder
	rs := s.rows(m)
	if s.card() == nil {
		b.WriteString(sDim.Render("  No card yet: plug one in to choose its sounds.") + "\n")
	}
	page := 20 // rows shown at once: someone's folder can be long
	if m.height > 0 {
		page = max(m.height-20, 6)
	}
	cur := min(s.cursor, len(rs)-1)
	top := max(min(cur-page/2, len(rs)-page), 0)
	end := min(top+page, len(rs))
	if top > 0 {
		b.WriteString(sDim.Render(fmt.Sprintf("  ↑ %d more", top)) + "\n")
	}
	group := ""
	for i := top; i < end; i++ {
		r := rs[i]
		if r.group != group {
			group = r.group
			b.WriteString(sSection.Render(group) + "\n")
		}
		if r.entry == nil {
			b.WriteString(row(i == cur, fmt.Sprintf("%-10s %s", r.label, r.value())))
			continue
		}
		e := *r.entry
		b.WriteString(row(i == cur, strings.TrimRight(fmt.Sprintf("%s %-28s %9s  %s", check(e.Chosen), clip(e.Name, 28), qsync.HumanBytes(e.Size), s.detail(e)), " ")))
	}
	if end < len(rs) {
		b.WriteString(sDim.Render(fmt.Sprintf("  ↓ %d more", len(rs)-end)) + "\n")
	}
	if n, size := sounds.Total(s.entries()); s.card() != nil {
		b.WriteString("\n" + sText.Render(fmt.Sprintf("  %d chosen · %s", n, qsync.HumanBytes(size))) + "\n")
	}
	for _, err := range s.errs {
		b.WriteString(sErr.Render("  ✗ Couldn't list "+err.Error()) + "\n")
	}
	if s.busy != "" {
		b.WriteString(sAccent.Render("  "+s.busy) + "\n")
	}
	return b.String()
}

// soundsLine is Home's row for Sounds: the cards it's on for.
func soundsLine(cards []cardInfo) string {
	var on []string
	for _, c := range cards {
		if c.Known != nil && c.Known.PendingDevice().Sounds.Enabled {
			on = append(on, c.Name)
		}
	}
	if len(on) == 0 {
		return "Sounds: off (noises for sleep and focus)"
	}
	return "Sounds: on for " + strings.Join(on, ", ")
}
