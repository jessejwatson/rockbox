// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/devsettings"
	"quaver/internal/known"
	qsync "quaver/internal/sync"
	"quaver/internal/vault"
)

// cardInfo is one card on Home: plugged in (Connected), or one this
// computer has seen before (B1-T54: Known only).
type cardInfo struct {
	device.Card
	Connected bool
	Name      string
	LastSync  time.Time
	Free      uint64
	Pending   int // player settings queued, not applied yet
	Rejected  int // in the player's last settings-applied.json
	// Known is this computer's record of the card (nil for a new card).
	Known *known.Card
}

// cardsMsg is a scan: the cards, what was written to them as they were
// seen (settings saved while unplugged) and the mounts it found.
type cardsMsg struct {
	cards []cardInfo
	notes []string
	sig   string
	hint  string // why there's no card (B1-T70); "" with one
	err   error
}

// homeProbeMsg is a cheap look at the mounts (B1-T54): their signature.
type homeProbeMsg string

type home struct {
	list
	cards   []cardInfo
	sig     string // the mounts as last scanned
	hint    string // why no card is plugged in
	polling bool
	confirm string // the id of a card to remove, asked
}

func newHome(m *Model) *home { return &home{} }

func (h *home) title() string { return "Home" }
func (h *home) keys() string {
	return "↑/↓ move · enter sync or set up · e device settings · p player settings · d remove an unplugged card · " +
		"u updates · v sync to player · s servers · o podcasts · b daily briefing · m Kids Mode · n sounds · r refresh"
}

// signature is the mounted cards, cheaply: what Home shows changes with it.
func signature(cs []device.Card) string {
	var b strings.Builder
	for _, c := range cs {
		fmt.Fprintf(&b, "%s|%v|%s\n", c.Mount, c.Managed, c.Firmware)
	}
	return b.String()
}

// look mounts the cards nothing mounted (env.Mount), and finds them. With
// none, the signature has the disks seen too: what Home says changes with
// them (B1-T70).
func look(env *Env) ([]device.Card, string) {
	env.Mount.Scan(context.Background())
	found := device.Detect(env.Roots())
	sig := signature(found)
	if len(found) == 0 && env.Mount != nil && env.Mount.M != nil {
		ds, _ := env.Mount.M.Disks()
		for _, d := range ds {
			sig += fmt.Sprintf("disk %s|%s|%s\n", d.Dev, d.Mount, d.Why)
		}
	}
	return found, sig
}

// probe looks at the mounts; Home rescans when they changed.
func probe(env *Env) tea.Msg {
	_, sig := look(env)
	return homeProbeMsg(sig)
}

// poll probes again after env.Poll (while Home is on top).
func (h *home) poll(m *Model) tea.Cmd {
	if m.env.Poll < 0 || h.polling {
		return nil
	}
	h.polling = true
	env := m.env
	return tea.Tick(env.Poll, func(time.Time) tea.Msg { return probe(env) })
}

func scanCards(m *Model, was []cardInfo) tea.Cmd {
	env := m.env
	var before []string
	for _, c := range was {
		if c.Connected && c.Known != nil {
			before = append(before, c.Known.ID)
		}
	}
	return func() tea.Msg {
		var out []cardInfo
		found, sig := look(env)
		hint := ""
		if len(found) == 0 {
			hint = env.Mount.NoCards(env.Roots())
		}
		var mounts []string
		for _, c := range found {
			mounts = append(mounts, c.Mount)
		}
		// record them, writing settings saved while they were unplugged
		notes := env.Cards.Observe(mounts, env.logger())
		now := map[string]bool{}
		for _, c := range found {
			ci := cardInfo{Card: c, Connected: true, Name: filepath.Base(c.Mount)}
			if d, err := config.LoadDevice(c.Mount); err == nil {
				if d.Name != "" {
					ci.Name = d.Name
				}
				ci.Known, _ = env.Cards.Get(d.ID)
				now[d.ID] = true
			}
			if st, err := device.LoadState(c.Mount); err == nil {
				ci.LastSync = st.LastSync
			}
			fs := env.Deps.FreeSpace
			if fs == nil {
				fs = device.FreeSpace
			}
			ci.Free, _ = fs(c.Mount)
			if st, err := devsettings.Read(c.Mount); err == nil {
				ci.Pending = len(st.Pending)
			}
			if a, err := devsettings.ReadApplied(c.Mount); err == nil && a != nil {
				ci.Rejected = len(a.Rejected)
			}
			out = append(out, ci)
		}
		var left []string
		for _, id := range before {
			if !now[id] {
				left = append(left, id)
			}
		}
		env.Cards.Left(left) // last seen: now
		all, err := env.Cards.Cards()
		for _, k := range all {
			if now[k.ID] {
				continue
			}
			ci := cardInfo{Card: device.Card{Mount: k.Mount, Managed: true, Firmware: k.Firmware},
				Name: k.Name, LastSync: k.LastSync, Known: k}
			ci.Pending = len(k.PlayerState().Pending)
			out = append(out, ci)
		}
		return cardsMsg{cards: out, notes: notes, sig: sig, hint: hint, err: err}
	}
}

func (h *home) init(m *Model) tea.Cmd { return tea.Batch(scanCards(m, nil), h.poll(m)) }
func (h *home) refresh(m *Model) tea.Cmd {
	return tea.Batch(scanCards(m, h.cards), h.poll(m))
}

// count: the cards, then Servers, Podcasts, Daily Briefing, Kids Mode,
// Sounds, Updates and Sync to player.
func (h *home) count() int { return len(h.cards) + 7 }

// locked is the card plugged in at mount, if its passwords can't be used
// here until the passphrase is entered (SET-T03).
func locked(m *Model, mount string) *pluggedIn {
	for i, c := range m.cards {
		if c.mount == mount && !c.off && c.vault == vault.Locked && !m.notNow[mount] {
			return &m.cards[i]
		}
	}
	return nil
}

// openPlayer is Sync to player, for the card the cursor's on. With a
// locked one the passphrase is asked for at once.
func (h *home) openPlayer(m *Model, card *cardInfo) tea.Cmd {
	mount := ""
	if card != nil && card.Connected {
		mount = card.Mount
	}
	var ask *pluggedIn
	if ask = locked(m, mount); ask == nil {
		for _, c := range h.cards {
			if x := locked(m, c.Mount); x != nil && mount == "" && c.Connected {
				ask, mount = x, c.Mount
				break
			}
		}
	}
	s := newPlayerScreen(m, mount)
	cmd := m.push(s)
	if ask == nil {
		return cmd
	}
	s.p = &playerState{mount: ask.mount, name: ask.name, vault: cardsettings.VaultStatus{State: vault.Locked}}
	s.actions(m)
	return tea.Batch(cmd, m.push(s.unlock()))
}

// playerLine is Home's line for it.
func playerLine(m *Model) string {
	l := "Sync to player"
	for _, c := range m.cards {
		switch {
		case c.off:
			return l + ": off"
		case c.vault == vault.Locked:
			return l + ": passphrase needed for passwords and private links"
		case c.vault == vault.None:
			l += ": everything but passwords and private links"
		case c.vault == vault.Open:
			l += ": everything"
		default:
			return l + ": passwords and private links can't be read"
		}
		return l
	}
	return l
}

func (h *home) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case homeProbeMsg:
		h.polling = false
		if len(m.stack) > 1 { // Home rescans when it's back on top
			return nil
		}
		var scan tea.Cmd
		if string(msg) != h.sig {
			h.sig = string(msg) // one scan per change
			scan = scanCards(m, h.cards)
		}
		return tea.Batch(scan, h.poll(m))
	case cardsMsg:
		var sel string
		if h.cursor < len(h.cards) {
			sel = h.key(h.cards[h.cursor])
		}
		h.cards, h.sig, h.hint = msg.cards, msg.sig, msg.hint
		h.n = h.count()
		// the cursor stays on its card, wherever it moved to
		if i := slices.IndexFunc(h.cards, func(c cardInfo) bool { return h.key(c) == sel }); sel != "" && i >= 0 {
			h.cursor = i
		} else if h.cursor >= h.n {
			h.cursor = 0
		}
		if len(msg.notes) > 0 && len(m.stack) == 1 {
			m.status = strings.Join(msg.notes, " ")
		}
		m.fail(msg.err)
	case tea.KeyMsg:
		if h.confirm != "" {
			id := h.confirm
			h.confirm = ""
			if msg.String() != "y" {
				m.status = "Kept."
				return nil
			}
			if err := m.env.Cards.Forget(id); err != nil {
				m.fail(err)
				return nil
			}
			m.status = "Removed from this computer. The card itself is unchanged."
			return scanCards(m, h.cards)
		}
		h.n = h.count()
		if h.move(msg) {
			return nil
		}
		var card *cardInfo
		if h.cursor < len(h.cards) {
			card = &h.cards[h.cursor]
		}
		unplugged := card != nil && !card.Connected
		switch msg.String() {
		case "r":
			return scanCards(m, h.cards)
		case "v":
			return h.openPlayer(m, card)
		case "x":
			if card != nil && card.Connected && locked(m, card.Mount) != nil {
				if m.notNow == nil {
					m.notNow = map[string]bool{}
				}
				m.notNow[card.Mount] = true
				m.status = "Not now, then. It's in Sync to player (v) when you want it."
			}
		case "s":
			return m.push(newServers(m))
		case "o":
			return m.push(newPodcasts(m))
		case "b":
			return m.push(newBriefing(m))
		case "m":
			return m.push(newKids(m)) // KM-T04
		case "n": // SFS-T02: for the card the cursor's on
			id := ""
			if card != nil && card.Known != nil {
				id = card.Known.ID
			}
			return m.push(newSounds(m, id))
		case "u":
			if card != nil && card.Connected {
				return m.push(newUpdates(m, card.Mount))
			}
			return m.push(newUpdates(m, ""))
		case "e":
			switch {
			case unplugged:
				return m.push(newCardSettings(m, card.Known))
			case card != nil && card.Managed:
				return m.push(newSettings(m, card.Mount))
			}
		case "p":
			switch {
			case unplugged:
				return m.push(newCardPlayerSettings(m, card.Known))
			case card != nil && card.Managed:
				return m.push(newPlayerSettings(m, card.Mount))
			}
		case "d", "delete", "backspace":
			switch {
			case unplugged:
				h.confirm = card.Known.ID
			case card != nil && card.Known != nil:
				m.status = "Unplug " + card.Name + " first: while it's plugged in, Quaver sees it again."
			}
		case "enter":
			switch {
			case unplugged:
				m.status = card.Name + " isn't plugged in. e and p change its settings for its next sync."
			case card != nil && card.Managed:
				return m.push(newSyncScreen(m, card.Mount))
			case card != nil:
				return m.push(newSetup(m, card.Mount))
			case h.cursor == len(h.cards):
				return m.push(newServers(m))
			case h.cursor == len(h.cards)+1:
				return m.push(newPodcasts(m))
			case h.cursor == len(h.cards)+2:
				return m.push(newBriefing(m))
			case h.cursor == len(h.cards)+3:
				return m.push(newKids(m))
			case h.cursor == len(h.cards)+4:
				return m.push(newSounds(m, ""))
			case h.cursor == len(h.cards)+6:
				return h.openPlayer(m, nil)
			default:
				return m.push(newUpdates(m, ""))
			}
		}
	}
	return nil
}

// key identifies a card across scans.
func (h *home) key(c cardInfo) string {
	if c.Known != nil {
		return c.Known.ID
	}
	return c.Mount
}

// ago is a time in words, from now.
func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case t.IsZero():
		return "never"
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d/time.Hour))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d days ago", int(d/(24*time.Hour)))
	}
	return t.Local().Format("2 Jan 2006")
}

func (h *home) cardLine(m *Model, c cardInfo) string {
	if !c.Managed {
		return fmt.Sprintf("%-18s %s · new card, press enter to set up", c.Name, c.Mount)
	}
	last := "never synced"
	if !c.LastSync.IsZero() {
		last = "synced " + c.LastSync.Local().Format("2 Jan 15:04")
	}
	if k := c.Known; k != nil && k.LastResult != "" {
		mark := ""
		if k.LastFailed {
			mark = "✗ "
		}
		last += " (" + mark + k.LastResult + ")"
	}
	var line string
	if c.Connected {
		fw := c.Firmware
		if fw == "" {
			fw = "unknown firmware"
		}
		line = fmt.Sprintf("%-18s ● connected · %s · %s · %s free · %s", c.Name, c.Mount, last, qsync.HumanBytes(int64(c.Free)), fw)
	} else {
		line = fmt.Sprintf("%-18s ○ last seen %s · %s", c.Name, ago(m.env.Now(), c.Known.LastSeen), last)
	}
	if k := c.Known; !c.Connected && k != nil && k.HasPending() {
		n := len(k.Pending.Fields) + len(k.Pending.Player)
		return line + fmt.Sprintf(" · %d change%s saved for its next sync", n, plural(n))
	}
	switch {
	case c.Pending > 0:
		line += fmt.Sprintf(" · %d player setting%s pending", c.Pending, plural(c.Pending))
	case c.Rejected > 0:
		line += fmt.Sprintf(" · player rejected %d setting%s (p)", c.Rejected, plural(c.Rejected))
	}
	return line
}

func (h *home) view(m *Model) string {
	var b strings.Builder
	b.WriteString(sSection.Render("Devices") + "\n")
	if h.hint != "" { // no card plugged in: why (B1-T70)
		for _, l := range strings.Split(h.hint, "\n") {
			b.WriteString(sDim.Render("  "+l) + "\n")
		}
	}
	for i, c := range h.cards {
		b.WriteString(row(h.cursor == i, h.cardLine(m, c)))
		if h.confirm != "" && c.Known != nil && c.Known.ID == h.confirm {
			b.WriteString(sAccent.Render(fmt.Sprintf("    Remove %s from this computer? Its settings saved here go too; "+
				"the card isn't changed. y remove · any other key keep", c.Name)) + "\n")
		}
		if c.Connected && locked(m, c.Mount) != nil {
			b.WriteString(sAccent.Render("    Your passwords and private links are on it, encrypted: v enter the passphrase · x not now") + "\n")
		}
	}
	b.WriteString(sSection.Render("Computer") + "\n")
	var names []string
	for _, s := range m.env.Cfg.Servers {
		names = append(names, s.Name)
	}
	srv := "none yet"
	if len(names) > 0 {
		srv = strings.Join(names, ", ")
	}
	b.WriteString(row(h.cursor == len(h.cards), "Servers: "+srv))
	pod := fmt.Sprintf("Podcasts: %d show%s", len(m.env.Cfg.Podcasts.Subscriptions), plural(len(m.env.Cfg.Podcasts.Subscriptions)))
	if m.env.Cfg.Podcasts.Cache {
		pod += " · pre-downloading on this computer"
	}
	b.WriteString(row(h.cursor == len(h.cards)+1, pod))
	b.WriteString(row(h.cursor == len(h.cards)+2, briefingLine()))
	b.WriteString(row(h.cursor == len(h.cards)+3, kidsLine()))
	upd := "Updates · companion " + m.env.Version
	if m.env.Cfg.AutoUpdateFirmware {
		upd += " · firmware updates automatically"
	}
	b.WriteString(row(h.cursor == len(h.cards)+4, soundsLine(h.cards)))
	b.WriteString(row(h.cursor == len(h.cards)+5, upd))
	b.WriteString(row(h.cursor == len(h.cards)+6, playerLine(m)))
	if m.update != "" { // B1-T22
		b.WriteString(sAccent.Render("  "+m.update) + "\n")
	}
	ag := "not running (brew services start " + control.ServiceName() + ")"
	if goos == "linux" { // B1-T55: a systemd service with lingering, brew or not
		ag = "not running (quaver agent install)"
	}
	if m.env.AgentRunning() {
		ag = "running"
		if !m.env.Cfg.Agent.AutoSync {
			ag += ", auto-sync off"
		}
	}
	b.WriteString(sDim.Render("  Agent: "+ag) + "\n")
	return b.String()
}
