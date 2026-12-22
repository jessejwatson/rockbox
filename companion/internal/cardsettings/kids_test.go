// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/kids"
)

// kids changes kids.yaml as the CLI or the TUI does, an hour later.
func (c *computer) kids(fn func(*kids.Settings) error) {
	c.t.Helper()
	s := c.store()
	clock = clock.Add(time.Hour)
	save, saveNow := config.OnSave, kids.Now
	defer func() { config.OnSave, kids.Now = save, saveNow }()
	kids.Now = c.now
	config.OnSave = func() {
		c.touch(kids.Path())
		if err := s.record(); err != nil {
			c.t.Error(err)
		}
	}
	if err := kids.Update(fn); err != nil {
		c.t.Fatal(err)
	}
}

func (c *computer) kidsSettings() *kids.Settings {
	c.store()
	s, err := kids.Load()
	if err != nil {
		c.t.Fatal(err)
	}
	return s
}

func (c *computer) allowed() []string {
	var out []string
	for _, it := range c.kidsSettings().Allowed {
		out = append(out, string(it.Kind)+" "+it.Name)
	}
	slices.Sort(out)
	return out
}

// playerEdit appends a line to the card's kids-edits.txt, as the player
// does: on the kids.cfg it has, its clock years off.
func playerEdit(t *testing.T, card, line string) {
	t.Helper()
	gen := 0
	if b, err := os.ReadFile(kids.CfgPath(card)); err == nil {
		for l := range strings.Lines(string(b)) {
			if n, ok := strings.CutPrefix(strings.TrimSpace(l), "generation "); ok {
				gen, _ = strconv.Atoi(n)
			}
		}
	}
	p := kids.EditsPath(card)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "%d %d %s\n", 1000+rand.Intn(1000), gen, line) // 1970
}

// sync is a sync's Kids Mode step on the computer: the player's edits,
// the card's settings, kids.cfg (everything counts as on the card).
func (c *computer) sync(card string) {
	c.t.Helper()
	s := c.store()
	clock = clock.Add(time.Minute)
	save, saveNow := config.OnSave, kids.Now
	defer func() { config.OnSave, kids.Now = save, saveNow }()
	kids.Now = c.now
	config.OnSave = func() {
		c.touch(kids.Path())
		if err := s.record(); err != nil {
			c.t.Error(err)
		}
	}
	st, _ := kids.Load()
	all := append(slices.Clone(st.Allowed), st.Removed...)
	if err := kids.Sync(card, all, func() error { _, err := s.Merge(card); return err }, nil); err != nil {
		c.t.Fatal(err)
	}
}

const (
	abbey  = "The Beatles\tAbbey Road"
	potato = "The Wiggles\tHot Potato"
	story  = "Story Time"
	car    = "/Playlists/Car songs.m3u8"
)

// KM-T03: Kids Mode's settings travel, items added on two computers and
// the player all stay, and the later change of each wins.
func TestKidsTravel(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.kids(func(s *kids.Settings) error {
		s.DailyMinutes = 60
		if err := s.SetPIN("2468"); err != nil {
			return err
		}
		return s.Allow(kids.Album, abbey)
	})
	a.merge(card)
	r := b.merge(card)
	want(t, "B's items", b.allowed(), []string{"album " + abbey})
	if bs, as := b.kidsSettings(), a.kidsSettings(); bs.DailyMinutes != 60 || *bs.PIN != *as.PIN {
		t.Errorf("B's settings %+v", bs)
	}
	want(t, "received", r.Received, []string{"Kids Mode PIN", "Kids Mode album Abbey Road, The Beatles", "Kids Mode daily limit"})

	// each adds one, apart
	a.kids(func(s *kids.Settings) error { return s.Allow(kids.Podcast, story) })
	b.kids(func(s *kids.Settings) error { return s.Allow(kids.Playlist, car) })
	a.merge(card)
	b.merge(card)
	a.merge(card)
	all := []string{"album " + abbey, "playlist " + car, "podcast " + story}
	want(t, "A's items", a.allowed(), all)
	want(t, "B's items", b.allowed(), all)

	// the player, on the kids.cfg A's sync wrote, removes one and adds
	// one; A's next sync merges them and they're on the card at once, for B
	b.kids(func(s *kids.Settings) error { return s.Allow(kids.Album, potato) })
	b.merge(card)
	a.sync(card)
	clock = clock.Add(time.Hour)
	playerEdit(t, card, "- allow album "+abbey)
	playerEdit(t, card, "- allow album "+potato)
	playerEdit(t, card, "+ allow album "+potato)
	a.sync(card)
	if _, err := os.Stat(kids.EditsPath(card)); err == nil {
		t.Error("the edits are still on the card")
	}
	b.merge(card)
	all = []string{"album " + potato, "playlist " + car, "podcast " + story}
	want(t, "A's items after the player's edits", a.allowed(), all)
	want(t, "B's items after the player's edits", b.allowed(), all)

	// B adds it back; the player, on the older kids.cfg, takes it out
	// again: it didn't know of B's change, so B's stays. What the player
	// changed that no computer did since goes in.
	b.kids(func(s *kids.Settings) error { return s.Allow(kids.Album, abbey) })
	b.merge(card)
	playerEdit(t, card, "- allow album "+abbey)
	playerEdit(t, card, "- allow podcast "+story)
	b.sync(card)
	a.merge(card)
	all = []string{"album " + abbey, "album " + potato, "playlist " + car}
	want(t, "A's items after B's add and the player's edits", a.allowed(), all)
	want(t, "B's items", b.allowed(), all)

	// a parent's change made after the player's edit was merged isn't
	// undone if the edits are merged again (a sync stopped before removing
	// them; the terminal UI merges every few seconds)
	playerEdit(t, card, "- allow playlist "+car)
	edits, _ := os.ReadFile(kids.EditsPath(card))
	a.sync(card)
	if a.kidsSettings().Allows(kids.Playlist, car) {
		t.Error("the player's removal didn't go in")
	}
	a.kids(func(s *kids.Settings) error { return s.Allow(kids.Playlist, car) })
	for range 3 {
		if err := os.WriteFile(kids.EditsPath(card), edits, 0o644); err != nil {
			t.Fatal(err)
		}
		a.merge(card)
		a.sync(card)
	}
	if !a.kidsSettings().Allows(kids.Playlist, car) {
		t.Error("an old edit, merged again, undid a parent's later change")
	}
}

// KM-T05: the PIN changed on the player reaches settings.json, kids.cfg
// and the other computer; one changed on a computer since wins over it.
func TestKidsPlayerPIN(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	pin := func(c *computer, p string) {
		c.kids(func(s *kids.Settings) error { return s.SetPIN(p) })
	}
	player := func(p string) *kids.PIN {
		n, err := kids.NewPIN(p)
		if err != nil {
			t.Fatal(err)
		}
		clock = clock.Add(time.Hour)
		playerEdit(t, card, "pin "+n.Salt+" "+n.Hash)
		return n
	}
	check := func(when, p string) {
		t.Helper()
		if !a.kidsSettings().PIN.Matches(p) || !b.kidsSettings().PIN.Matches(p) {
			t.Errorf("%s: the PIN isn't %s on both", when, p)
		}
	}
	pin(a, "1111")
	a.merge(card)
	a.sync(card)
	b.merge(card)

	n := player("2222")
	a.sync(card)
	for _, f := range []string{"settings.json", kids.CfgFile} {
		x, err := os.ReadFile(filepath.Join(card, ".quaver", f))
		if err != nil || !strings.Contains(string(x), n.Salt) || !strings.Contains(string(x), n.Hash) {
			t.Errorf("%s hasn't the player's PIN (%v):\n%s", f, err, x)
		}
	}
	b.merge(card)
	check("changed on the player", "2222")

	pin(b, "3333") // the player doesn't know of it yet
	player("4444")
	b.merge(card)
	b.sync(card)
	a.merge(card)
	check("changed on a computer since", "3333")

	player("5555") // it knows now; the other computer's sync brings it
	a.sync(card)
	b.merge(card)
	check("changed on the player again", "5555")
}

// What a card can bring for Kids Mode: only items in their places and a
// PIN's salt and hash, nothing else under their names.
func TestKidsHostileCard(t *testing.T) {
	b, card := newComputer(t), newCard(t)
	items := map[string]string{
		"kids/item/album:no artist":          `{"kind":"album","name":"no artist"}`,
		"kids/item/album:a\tb":               `{"kind":"album","name":"A\tC"}`,
		"kids/item/podcast:../x":             `{"kind":"podcast","name":"../x"}`,
		"kids/item/playlist:/etc/passwd":     `{"kind":"playlist","name":"/etc/passwd"}`,
		"kids/item/artist:a\nallow artist b": `{"kind":"artist","name":"a\nallow artist b"}`,
		"kids/item/podcast:story":            `{"kind":"podcast","name":"Story"}`,
		"kids/volume_max":                    `40`,
		"kids/daily_minutes":                 `"lots"`,
		"kids/bedtime":                       `{"from":"25:00","to":"06:00"}`,
		"kids/pin":                           `{"salt":"00","hash":"1234"}`,
	}
	d := newDoc()
	for k, v := range items {
		d.Items[k] = Item{Value: []byte(v), UpdatedAt: clock, UpdatedBy: "x"}
	}
	raw, _ := json.Marshal(d)
	if err := os.WriteFile(Path(card), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	b.merge(card)
	s := b.kidsSettings()
	want(t, "items", b.allowed(), []string{"podcast Story"})
	if s.VolumeMax != nil || s.DailyMinutes != 0 || s.Bedtime != nil || s.PIN != nil {
		t.Errorf("settings from a hostile card: %+v", s)
	}
}

// A computer where Kids Mode was never set up makes no kids.yaml.
func TestKidsNotSetUp(t *testing.T) {
	a, card := newComputer(t), newCard(t)
	a.edit(sub("History"))
	a.merge(card)
	a.store()
	if kids.There() {
		t.Error("kids.yaml made")
	}
}

// SFS-T04: sounds travel as the other items do, and so does "all sounds",
// with the player's edits.
func TestKidsSoundsTravel(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.kids(func(s *kids.Settings) error {
		if err := s.Allow(kids.Sound, "Brown noise"); err != nil {
			return err
		}
		return s.Allow(kids.Sound, kids.AllSounds)
	})
	a.merge(card)
	r := b.merge(card)
	want(t, "B's items", b.allowed(), []string{"sound " + kids.AllSounds, "sound Brown noise"})
	want(t, "received", r.Received, []string{"Kids Mode all sounds", "Kids Mode sound Brown noise"})
	a.sync(card)
	clock = clock.Add(time.Hour)
	playerEdit(t, card, "- allow sounds")
	playerEdit(t, card, "+ allow sound Fan")
	a.sync(card)
	b.merge(card)
	want(t, "B's items after the player's edits", b.allowed(), []string{"sound Brown noise", "sound Fan"})
}

// SM-T10: mixes travel as sounds do, "all mixes" too, with the player's
// edits.
func TestKidsMixesTravel(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.kids(func(s *kids.Settings) error {
		if err := s.Allow(kids.Mix, "Rainy Cabin"); err != nil {
			return err
		}
		return s.Allow(kids.Mix, kids.AllMixes)
	})
	a.merge(card)
	r := b.merge(card)
	want(t, "B's items", b.allowed(), []string{"mix " + kids.AllMixes, "mix Rainy Cabin"})
	want(t, "received", r.Received, []string{"Kids Mode all mixes", "Kids Mode mix Rainy Cabin"})
	a.sync(card)
	clock = clock.Add(time.Hour)
	playerEdit(t, card, "- allow mixes")
	playerEdit(t, card, "+ allow mix Night")
	a.sync(card)
	b.merge(card)
	want(t, "B's items after the player's edits", b.allowed(), []string{"mix Night", "mix Rainy Cabin"})
}
