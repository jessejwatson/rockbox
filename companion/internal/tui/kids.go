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
	"quaver/internal/kids"
	"quaver/internal/playlist"
	"quaver/internal/sounds"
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
	kidsVolStep = 2  // dB, for ←/→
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

// kidsLibrary is what the servers have, named as on the card.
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

// volumeLine says a cap in plain terms: how far up the player's volume
// goes, which is what's seen on its screen.
func volumeLine(v *int) string {
	if v == nil {
		return "off: as loud as the player goes"
	}
	pc := (*v - kids.MinVolume) * 100 / (kids.MaxVolume - kids.MinVolume)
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
		{"Allowed sounds", "Sounds", kids.Sound},
		{"Allowed sounds", "Mixes", kids.Mix}, // SM-T10: saved on the player
	} {
		rs = append(rs, brow{group: g.group, label: g.label, value: func() string {
			if g.kind == kids.Sound && k.AllowsSound(kids.AllSounds) {
				return "all sounds, also those added later"
			}
			if g.kind == kids.Mix && k.AllowsMix(kids.AllMixes) {
				return "all mixes, also those saved later"
			}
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
		return m.push(newPINPrompt(title, "4 digits. The player asks for it to leave Kids Mode. Forgotten it? Set a new one here, and sync.",
			kids.CheckPIN, func(p string) error {
				return s.edit(m, func(k *kids.Settings) error { return k.SetPIN(p) })
			}))
	}})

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
				v := kids.MaxVolume - kidsVolStep
				k.VolumeMax = &v
			case k.VolumeMax != nil:
				if v := max(*k.VolumeMax+d*kidsVolStep, kids.MinVolume); v < kids.MaxVolume {
					k.VolumeMax = &v
				} else {
					k.VolumeMax = nil
				}
			}
		}),
		open: typed("Loudest volume", fmt.Sprintf("In dB, as the player shows it (%d to %d, the loudest), or off", kids.MinVolume, kids.MaxVolume), vol, func(v string) error {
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
	today := c.state.Day == m.env.Now().Format("2006-01-02")
	if today { // another day's time isn't today's
		used = int(c.state.Used / time.Minute)
	}
	line := fmt.Sprintf("%s: Kids Mode is %s · %s used today", c.name, on, minutesText(used))
	if n := s.set.DailyMinutes; n > 0 {
		line += " of " + minutesText(n)
	}
	if today && c.state.Extra > 0 {
		line += fmt.Sprintf(" (and %s added with the PIN)", minutesText(c.state.Extra))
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
	t := tickItem{id: it.Name, name: it.Label(), onCard: onCard}
	if it.Kind == kids.Album {
		t.detail, t.name = kids.SplitAlbum(it.Name)
	}
	return t
}

// picker ticks one kind of item: what's on the cards plugged in, then what
// the servers (or, for podcasts, the subscriptions) have.
func (s *kidsScreen) picker(label string, kind kids.Kind) *tickPicker {
	switch kind {
	case kids.Sound:
		return s.soundPicker(label)
	case kids.Mix:
		return s.mixPicker(label)
	}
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
					if it.Kind == kind && !have[strings.ToLower(it.Name)] {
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

// soundPicker picks the sounds (SFS-T04): those on the cards, those this
// computer could put there, and all of them at once.
func (s *kidsScreen) soundPicker(label string) *tickPicker {
	all := tickItem{id: kids.AllSounds, name: "All sounds", detail: "also those added later", all: true}
	return s.allPicker(label, kids.Sound, all, func(m *Model) func() ([]tickItem, []error) {
		dir := m.env.Cfg.Sounds.ExtraDir
		return func() ([]tickItem, []error) {
			var out []tickItem
			there, errs := sounds.List(dir)
			for _, x := range there { // put leaves out those on a card
				if it, ok := (kids.Item{Kind: kids.Sound, Name: qsync.SoundName(x)}).Clean(); ok {
					out = append(out, kidsTick(it, false))
				}
			}
			return out, errs
		}
	})
}

// mixPicker picks the Sound Mixes (SM-T10): those saved on the cards (they
// are made on the player: this computer has none of its own), and all of
// them at once.
func (s *kidsScreen) mixPicker(label string) *tickPicker {
	all := tickItem{id: kids.AllMixes, name: "All mixes", detail: "also those saved later", all: true}
	return s.allPicker(label, kids.Mix, all, nil)
}

// allPicker picks a kind that can be allowed all at once (sounds, mixes):
// the "all" tick, those on the cards, then what local adds. With all
// allowed each is ticked; unticking one then allows the others by name
// instead.
func (s *kidsScreen) allPicker(label string, kind kids.Kind, all tickItem,
	local func(m *Model) func() ([]tickItem, []error)) *tickPicker {
	var p *tickPicker
	load := func(m *Model) tea.Cmd {
		cards := kidsMounts(m)
		var more func() ([]tickItem, []error)
		if local != nil {
			more = local(m)
		}
		return func() tea.Msg {
			d := tickData{picker: p, items: []tickItem{all}, marks: len(cards) > 0}
			if len(cards) == 0 {
				d.note = "No card is plugged in, so this list can't say what's on it."
			}
			for _, c := range cards {
				its, err := kids.Available(c.mount)
				if err != nil && d.err == nil {
					d.err = err
				}
				for _, it := range its {
					if it.Kind == kind {
						d.items = append(d.items, kidsTick(it, true))
					}
				}
			}
			if more != nil {
				its, errs := more()
				d.items = append(d.items, its...)
				for _, err := range errs {
					d.note = strings.TrimSpace(d.note + "\nCouldn't list " + err.Error())
				}
			}
			return d
		}
	}
	p = newTickPicker(label, load,
		func(id string) bool { return s.set.AllowsAll(kind, id) },
		func(m *Model, it tickItem, on bool) {
			m.fail(s.edit(m, func(k *kids.Settings) error {
				if on {
					return k.Allow(kind, it.id)
				}
				if !it.all && k.Allows(kind, all.id) {
					if err := k.Remove(kind, all.id); err != nil {
						return err
					}
					for _, x := range p.items {
						if x.all || x.id == it.id {
							continue
						}
						if err := k.Allow(kind, x.id); err != nil {
							return err
						}
					}
				}
				return k.Remove(kind, it.id)
			}))
		},
		func() []tickItem {
			out := []tickItem{all}
			for _, it := range s.set.Allowed {
				if it.Kind == kind && !it.All() {
					out = append(out, kidsTick(it, false))
				}
			}
			return out
		})
	return p
}

// lowerIDs are the items' ids in lower case: the player compares them so.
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
	for _, sub := range subs {
		dir := qsync.CleanPart(sub.Title)
		for feed, d := range dirs {
			if config.SameFeed(feed, sub.FeedURL) {
				dir = d
			}
		}
		it, ok := kids.Item{Kind: kids.Podcast, Name: dir}.Clean()
		if !ok || have[strings.ToLower(it.Name)] {
			continue
		}
		have[strings.ToLower(it.Name)] = true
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
	add := func(kind kids.Kind, name string) {
		if it, ok := (kids.Item{Kind: kind, Name: name}).Clean(); ok && !seen[it.Key()] {
			seen[it.Key()] = true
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

func serverItems(ctx context.Context, env *Env, d *config.Device, add func(kids.Kind, string)) error {
	c, err := env.ClientFor(d)
	if err != nil {
		return err
	}
	pls, err := c.Playlists(ctx)
	if err != nil {
		return err
	}
	for _, p := range pls {
		add(kids.Playlist, "/"+playlist.Dir+"/"+playlist.SafeName(p.Name))
	}
	var songs []subsonic.Song
	if songs, err = c.LibrarySongs(ctx, ""); err != nil {
		return err
	}
	for _, x := range songs {
		// as kids.Available names them, so that an album is the same item
		// before and after a sync puts it on the card
		add(kids.Album, kids.AlbumName(or(x.AlbumArtist, x.Artist), x.Album))
		add(kids.Artist, x.Artist)
		add(kids.Artist, x.AlbumArtist)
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
