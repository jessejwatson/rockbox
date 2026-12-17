// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"context"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/devsettings"
	"quaver/internal/kids"
	"quaver/internal/playlist"
	"quaver/internal/subsonic"
	qsync "quaver/internal/sync"
)

// The Kids Mode screen (KM-T04): what a child may play, the PIN and the
// limits, in kids.yaml (internal/kids), as `quaver kids` sets them. Each
// edit is saved as it's made, with kids.Update: it changes the file as it
// is now, so a sync's or a terminal's changes meanwhile aren't undone.

// What the limits are turned on with.
const (
	kidsVolume  = -20 // dB
	kidsMinutes = 60
	kidsStep    = 15 // minutes, for ←/→
)

type kidsScreen struct {
	list
	set   *kids.Settings
	bad   error // kids.yaml can't be read: nothing is changed
	cards []kidsCard
	lib   *kidsLibrary // the library as last read, for all the pickers
	// the limits as they were before they were turned off here, for on again
	offVolume  int
	offMinutes int
	offBedtime kids.Bedtime
}

// kidsCard is the player's side, on a card plugged in.
type kidsCard struct {
	name  string
	state *kids.State // nil: Kids Mode was never on
	edits bool        // changes made on the player, not merged yet
	err   error
}

// kidsLibrary is what the servers have, by the card paths a sync gives it.
type kidsLibrary struct {
	items []kids.Item
	note  string
	err   error
}

func newKids(m *Model) *kidsScreen {
	s := &kidsScreen{offVolume: kidsVolume, offMinutes: kidsMinutes, offBedtime: kids.Bedtime{From: "19:30", To: "06:30"}}
	s.reload(m)
	return s
}

func (s *kidsScreen) title() string { return "Kids Mode" }
func (s *kidsScreen) keys() string {
	return "↑/↓ move · enter open or type · space on/off · ←/→ change · r read the card again · changes are saved as you make them"
}

func (s *kidsScreen) refresh(m *Model) tea.Cmd { s.reload(m); return nil }

// reload reads kids.yaml and the cards again.
func (s *kidsScreen) reload(m *Model) {
	k, err := kids.Load()
	s.bad = err
	if err == nil {
		s.set = k
	} else if s.set == nil {
		s.set = &kids.Settings{}
	}
	s.cards = nil
	for _, c := range kidsMounts(m) {
		kc := kidsCard{name: c.name}
		kc.state, kc.err = kids.ReadState(c.mount)
		_, err := os.Stat(kids.EditsPath(c.mount))
		kc.edits = err == nil
		s.cards = append(s.cards, kc)
	}
}

// kidsMount is a card plugged in and set up.
type kidsMount struct {
	mount, name string
	dev         *config.Device
}

func kidsMounts(m *Model) []kidsMount {
	if m.env.Roots == nil {
		return nil
	}
	var out []kidsMount
	for _, c := range device.Detect(m.env.Roots()) {
		if !c.Managed {
			continue
		}
		d, err := config.LoadDevice(c.Mount)
		if err != nil {
			continue
		}
		out = append(out, kidsMount{mount: c.Mount, name: or(d.Name, path.Base(c.Mount)), dev: d})
	}
	return out
}

// edit makes one change to kids.yaml as it is now, and shows the result.
func (s *kidsScreen) edit(m *Model, fn func(*kids.Settings) error) error {
	m.err = ""
	if err := kids.Update(fn); err != nil {
		m.status = ""
		return err
	}
	s.reload(m)
	m.status = "Saved. The player gets it at the next sync."
	return nil
}

// volumeScale is the player's volume range, in dB.
func volumeScale() (lo, hi, step int) {
	if sp, ok := devsettings.LookupItem("volume-limit"); ok && sp.Step > 0 && sp.Max > sp.Min {
		return sp.Min, sp.Max, sp.Step
	}
	return kids.MinVolume, kids.MaxVolume, 1
}

// volumeLine says a cap in plain terms: how far up the player's volume
// goes, which is what's seen on its screen.
func volumeLine(v *int) string {
	if v == nil {
		return "off: as loud as the player goes"
	}
	lo, hi, _ := volumeScale()
	pc := min(max((*v-lo)*100/(hi-lo), 0), 100)
	return fmt.Sprintf("stops at %d%% of the player's volume range (%d dB)", pc, *v)
}

func minutesText(n int) string {
	h, mm := n/60, n%60
	switch {
	case h == 0:
		return fmt.Sprintf("%d min", mm)
	case mm == 0:
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d h %d min", h, mm)
}

// shiftClock moves HH:MM by d minutes, around midnight.
func shiftClock(s string, d int) string {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return s
	}
	n := ((t.Hour()*60+t.Minute()+d)%1440 + 1440) % 1440
	return fmt.Sprintf("%02d:%02d", n/60, n%60)
}

func (s *kidsScreen) rows(m *Model) []brow {
	var rs []brow
	k := s.set
	// change makes a row's change through edit
	change := func(fn func(k *kids.Settings, d int)) func(int) {
		return func(d int) {
			m.fail(s.edit(m, func(k *kids.Settings) error { fn(k, d); return nil }))
		}
	}
	typed := func(label, hint, now string, set func(string) error) func(*Model) tea.Cmd {
		return func(m *Model) tea.Cmd { return m.push(newTextPrompt(label, hint, now, set)) }
	}

	count := func(kind kids.Kind) int {
		n := 0
		for _, it := range k.Allowed {
			if it.Kind == kind {
				n++
			}
		}
		return n
	}
	for _, g := range []struct {
		group, label string
		kind         kids.Kind
	}{
		{"Allowed music", "Playlists", kids.Playlist},
		{"Allowed music", "Albums", kids.Album},
		{"Allowed music", "Artists", kids.Artist},
		{"Allowed podcasts", "Shows", kids.Podcast},
	} {
		rs = append(rs, brow{group: g.group, label: g.label, value: func() string {
			if n := count(g.kind); n > 0 {
				return fmt.Sprintf("%d allowed", n)
			}
			return sDim.Render("none allowed: enter to choose")
		}, open: func(m *Model) tea.Cmd { return m.push(s.picker(g.label, g.kind)) }})
	}

	pin, title := "PIN set", "Change PIN"
	if k.PIN == nil {
		pin, title = "No PIN: Kids Mode can't be turned on", "Set PIN"
	}
	rs = append(rs, brow{group: "PIN", label: title, value: func() string { return pin }, open: func(m *Model) tea.Cmd {
		return m.push(newPINPrompt(title, "4 to 8 digits. It turns Kids Mode on and off on the player. Forgotten it? Set a new one here.",
			kids.CheckPIN, func(p string) error {
				return s.edit(m, func(k *kids.Settings) error { return k.SetPIN(p) })
			}))
	}})

	lo, hi, step := volumeScale()
	vol := "off"
	if k.VolumeMax != nil {
		vol = fmt.Sprint(*k.VolumeMax)
	}
	rs = append(rs, brow{group: "Limits", label: "Loudest volume", value: func() string { return volumeLine(k.VolumeMax) },
		change: change(func(k *kids.Settings, d int) {
			switch {
			case d == 0 && k.VolumeMax != nil:
				s.offVolume, k.VolumeMax = *k.VolumeMax, nil
			case d == 0:
				v := s.offVolume
				k.VolumeMax = &v
			case k.VolumeMax == nil && d < 0: // off is above the loudest
				v := hi - step
				k.VolumeMax = &v
			case k.VolumeMax != nil:
				if v := max(*k.VolumeMax+d*step, lo); v < hi {
					k.VolumeMax = &v
				} else {
					k.VolumeMax = nil
				}
			}
		}),
		open: typed("Loudest volume", fmt.Sprintf("In dB, as the player shows it (%d is silent, %d the loudest), or off", lo, hi), vol, func(v string) error {
			n, err := kids.ParseVolume(v)
			if err != nil {
				return err
			}
			return s.edit(m, func(k *kids.Settings) error { k.VolumeMax = n; return nil })
		})})

	day := "off"
	if k.DailyMinutes > 0 {
		day = fmt.Sprint(k.DailyMinutes)
	}
	rs = append(rs, brow{group: "Limits", label: "Listening a day", value: func() string {
		if k.DailyMinutes == 0 {
			return "off: no limit"
		}
		return minutesText(k.DailyMinutes)
	}, change: change(func(k *kids.Settings, d int) {
		switch {
		case d == 0 && k.DailyMinutes > 0:
			s.offMinutes, k.DailyMinutes = k.DailyMinutes, 0
		case d == 0:
			k.DailyMinutes = s.offMinutes
		default:
			k.DailyMinutes = min(max(k.DailyMinutes+d*kidsStep, 0), kids.MaxMinutes)
		}
	}), open: typed("Listening a day", "Minutes (60) or hours and minutes (1h30m), or off", day, func(v string) error {
		n, err := kids.ParseMinutes(v)
		if err != nil {
			return err
		}
		return s.edit(m, func(k *kids.Settings) error { k.DailyMinutes = n; return nil })
	})})

	bed := "off"
	if k.Bedtime != nil {
		bed = k.Bedtime.From + " " + k.Bedtime.To
	}
	typeBed := typed("Bedtime", "From and to (19:30 06:30), or off", bed, func(v string) error {
		b, err := kids.ParseBedtime(v)
		if err != nil {
			return err
		}
		return s.edit(m, func(k *kids.Settings) error { k.Bedtime = b; return nil })
	})
	rs = append(rs, brow{group: "Limits", label: "Bedtime", value: func() string {
		if k.Bedtime == nil {
			return "off"
		}
		return fmt.Sprintf("nothing plays from %s to %s", k.Bedtime.From, k.Bedtime.To)
	}, change: change(func(k *kids.Settings, _ int) {
		if k.Bedtime != nil {
			s.offBedtime, k.Bedtime = *k.Bedtime, nil
		} else {
			b := s.offBedtime
			k.Bedtime = &b
		}
	}), open: typeBed})
	if k.Bedtime != nil {
		clock := func(label string, v func(*kids.Bedtime) *string) brow {
			return brow{group: "Limits", label: label, value: func() string { return *v(k.Bedtime) },
				change: change(func(k *kids.Settings, d int) {
					if k.Bedtime == nil || d == 0 { // turned off meanwhile; space is for on and off
						return
					}
					p := v(k.Bedtime)
					*p = shiftClock(*p, d*kidsStep)
					if k.Bedtime.From == k.Bedtime.To { // not allowed: over it
						*p = shiftClock(*p, d*kidsStep)
					}
				}), open: typeBed}
		}
		rs = append(rs, clock("  from", func(b *kids.Bedtime) *string { return &b.From }),
			clock("  to", func(b *kids.Bedtime) *string { return &b.To }))
	}
	return rs
}

func (s *kidsScreen) update(m *Model, msg tea.Msg) tea.Cmd {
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
	switch k.String() {
	case "r":
		s.reload(m)
	case "left", "h":
		if r.change != nil {
			r.change(-1)
		}
	case "right", "l":
		if r.change != nil {
			r.change(1)
		}
	case " ":
		if r.change != nil {
			r.change(0)
		} else if r.open != nil {
			return r.open(m)
		}
	case "enter":
		if r.open != nil {
			return r.open(m)
		}
	}
	return nil
}

// cardLines are the player's status on a card plugged in.
func (s *kidsScreen) cardLines(m *Model, c kidsCard) []string {
	if c.err != nil {
		return []string{fmt.Sprintf("%s: can't read the player's state (%v)", c.name, c.err)}
	}
	if c.state == nil {
		return []string{c.name + ": Kids Mode hasn't been used on the player yet"}
	}
	on := "off"
	if c.state.On {
		on = "on"
	}
	used := 0
	if c.state.Day == m.env.Now().Format("2006-01-02") { // another day's time isn't today's
		used = int(c.state.Used / time.Minute)
	}
	line := fmt.Sprintf("%s: Kids Mode is %s · %s used today", c.name, on, minutesText(used))
	if n := s.set.DailyMinutes; n > 0 {
		line += " of " + minutesText(n)
	}
	out := []string{line}
	if c.edits {
		out = append(out, "  The player has changes to what's allowed, not synced yet.")
	}
	return out
}

func (s *kidsScreen) view(m *Model) string {
	var b strings.Builder
	if s.bad != nil {
		b.WriteString(sErr.Render("  ✗ "+s.bad.Error()) + "\n" + sDim.Render("  Nothing can be changed here until it's fixed: "+kids.Path()) + "\n")
	}
	group := ""
	for i, r := range s.rows(m) {
		if r.group != group {
			group = r.group
			b.WriteString(sSection.Render(group) + "\n")
		}
		b.WriteString(row(i == s.cursor, fmt.Sprintf("%-18s %s", r.label, r.value())))
	}
	b.WriteString(sSection.Render("On the player") + "\n")
	if len(s.cards) == 0 {
		b.WriteString(sDim.Render("  No card is plugged in.") + "\n")
	}
	for _, c := range s.cards {
		for _, l := range s.cardLines(m, c) {
			b.WriteString(sText.Render("  "+l) + "\n")
		}
	}
	b.WriteString(sDim.Render("  What's added or removed on the player arrives here by the next sync.") + "\n")
	return b.String()
}

// tick is an item for the pickers: its name, and whose album it is.
func kidsTick(it kids.Item, onCard bool) tickItem {
	t := tickItem{id: it.Path, name: it.Name(), onCard: onCard}
	if it.Kind == kids.Album {
		t.name, t.detail = path.Base(it.Path), path.Base(path.Dir(it.Path))
	}
	return t
}

// picker ticks one kind of item: what's on the cards plugged in, then what
// the servers (or, for podcasts, the subscriptions) have.
func (s *kidsScreen) picker(label string, kind kids.Kind) *tickPicker {
	var p *tickPicker
	load := func(m *Model) tea.Cmd {
		env, again := m.env, p.loaded
		cards := kidsMounts(m)
		subs := append([]config.Subscription(nil), m.env.Cfg.Podcasts.Subscriptions...)
		if again { // r: the library may have changed too
			s.lib = nil
		}
		lib := s.lib
		return func() tea.Msg {
			var on []tickItem
			var firstErr error
			dirs := map[string]string{} // a feed's folder on a card
			for _, c := range cards {
				its, err := kids.Available(c.mount)
				if err != nil && firstErr == nil {
					firstErr = err
				}
				for _, it := range its {
					if it.Kind == kind {
						on = append(on, kidsTick(it, true))
					}
				}
				if st, err := device.LoadState(c.mount); err == nil && kind == kids.Podcast {
					for _, e := range st.Podcasts {
						dirs[e.FeedURL] = path.Base(path.Dir(e.Path))
					}
				}
			}
			d := tickData{picker: p, items: on, err: firstErr, marks: len(cards) > 0}
			if len(cards) == 0 {
				d.note = "No card is plugged in, so this list can't say what's on it."
			}
			note := d.note
			if kind == kids.Podcast {
				d.items = append(d.items, subscribedShows(subs, dirs, on)...)
				return d
			}
			d.more = func() tea.Msg { // the card's are shown while the servers are asked
				l := lib
				if l == nil {
					l = readKidsLibrary(env, cards)
				}
				d := tickData{picker: p, items: on, note: strings.TrimSpace(note + "\n" + l.note), err: firstErr, marks: len(cards) > 0}
				if l.err != nil {
					d.note = strings.TrimSpace(d.note + "\nCouldn't read all of the library: " + l.err.Error() + " (r tries again)")
				} else {
					d.done = func() { s.lib = l }
				}
				have := lowerIDs(on)
				for _, it := range l.items {
					if it.Kind == kind && !have[strings.ToLower(it.Path)] {
						d.items = append(d.items, kidsTick(it, false))
					}
				}
				return d
			}
			return d
		}
	}
	p = newTickPicker(label, load,
		func(id string) bool { return s.set.Allows(kind, id) },
		func(m *Model, it tickItem, on bool) {
			m.fail(s.edit(m, func(k *kids.Settings) error {
				if on {
					return k.Allow(kind, it.id)
				}
				return k.Remove(kind, it.id)
			}))
		},
		func() []tickItem {
			var out []tickItem
			for _, it := range s.set.Allowed {
				if it.Kind == kind {
					out = append(out, kidsTick(it, false))
				}
			}
			return out
		})
	return p
}

// lowerIDs are the items' ids in lower case: names on a card's FAT32 are
// the same in any case.
func lowerIDs(its []tickItem) map[string]bool {
	m := map[string]bool{}
	for _, it := range its {
		m[strings.ToLower(it.id)] = true
	}
	return m
}

// subscribedShows are the subscriptions whose folder isn't on a card yet,
// by the folder a sync will make.
func subscribedShows(subs []config.Subscription, dirs map[string]string, on []tickItem) []tickItem {
	have := lowerIDs(on)
	var out []tickItem
next:
	for _, sub := range subs {
		dir := qsync.CleanPart(sub.Title)
		for feed, d := range dirs {
			if config.SameFeed(feed, sub.FeedURL) {
				dir = d
			}
		}
		it := kids.Item{Kind: kids.Podcast, Path: "/" + qsync.PodcastDir + "/" + dir}
		if have[strings.ToLower(it.Path)] || !it.Valid() {
			continue next
		}
		have[strings.ToLower(it.Path)] = true
		out = append(out, kidsTick(it, false))
	}
	return out
}

// readKidsLibrary lists the playlists, albums and artists of the servers
// the cards sync from: the cards plugged in, else those this computer knows.
func readKidsLibrary(env *Env, cards []kidsMount) *kidsLibrary {
	l := &kidsLibrary{}
	var devs []*config.Device
	for _, c := range cards {
		devs = append(devs, c.dev)
	}
	if len(devs) == 0 && env.Cards != nil {
		all, err := env.Cards.Cards()
		if err != nil {
			l.err = err
		}
		for _, c := range all {
			if c.Device != nil {
				devs = append(devs, c.PendingDevice())
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	asked, seen := map[string]bool{}, map[string]bool{}
	add := func(it kids.Item) {
		if key := strings.ToLower(it.Key()); it.Valid() && !seen[key] {
			seen[key] = true
			l.items = append(l.items, it)
		}
	}
	for _, d := range devs {
		srv := d.Server + "\n" + d.Username
		if d.Server == "" || asked[srv] {
			continue
		}
		asked[srv] = true
		if err := serverItems(ctx, env, d, add); err != nil && l.err == nil {
			l.err = err
		}
	}
	if len(asked) == 0 && l.err == nil {
		l.note = "Set up a card with a server to choose from your library too."
	}
	return l
}

func serverItems(ctx context.Context, env *Env, d *config.Device, add func(kids.Item)) error {
	c, err := env.ClientFor(d)
	if err != nil {
		return err
	}
	pls, err := c.Playlists(ctx)
	if err != nil {
		return err
	}
	for _, p := range pls {
		add(kids.Item{Kind: kids.Playlist, Path: "/" + playlist.Dir + "/" + playlist.SafeName(p.Name)})
	}
	var songs []subsonic.Song
	if songs, err = c.LibrarySongs(ctx, ""); err != nil {
		return err
	}
	for _, x := range songs {
		album := path.Dir("/" + qsync.SongPath(x, x.Suffix))
		add(kids.Item{Kind: kids.Album, Path: album})
		add(kids.Item{Kind: kids.Artist, Path: path.Dir(album)})
	}
	return nil
}

// kidsLine is Home's row for Kids Mode.
func kidsLine() string {
	if !kids.There() {
		return "Kids Mode: not set up"
	}
	k, err := kids.Load()
	if err != nil {
		return "Kids Mode: kids.yaml can't be read"
	}
	pin := "PIN set"
	if k.PIN == nil {
		pin = "no PIN"
	}
	return fmt.Sprintf("Kids Mode: %d allowed · %s", len(k.Allowed), pin)
}
