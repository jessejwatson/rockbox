// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
// does, at the computers' clock.
func playerEdit(t *testing.T, card, line string) {
	t.Helper()
	p := kids.EditsPath(card)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "%d %s\n", wall(clock), line)
}

// wall is t as the player's clock says it: local wall-clock seconds.
func wall(t time.Time) int64 {
	l := t.In(time.Local)
	return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), 0, time.UTC).Unix()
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

	// the player removes one and adds one; A syncs and they're on the card
	// at once, for B
	clock = clock.Add(time.Hour)
	playerEdit(t, card, "- allow album "+abbey)
	playerEdit(t, card, "+ allow album "+potato)
	a.merge(card)
	b.merge(card)
	all = []string{"album " + potato, "playlist " + car, "podcast " + story}
	want(t, "A's items after the player's edits", a.allowed(), all)
	want(t, "B's items after the player's edits", b.allowed(), all)
	if got := b.kidsSettings().ChangedAt(kids.Album, abbey); !got.Equal(clock.Add(-2 * time.Minute).Truncate(time.Second)) {
		t.Errorf("the removal's time on B %v: the player's, %v", got, clock.Add(-2*time.Minute).Truncate(time.Second))
	}

	// B adds it back later than the player removed it; the player's
	// edit, still on the card, doesn't undo that
	b.kids(func(s *kids.Settings) error { return s.Allow(kids.Album, abbey) })
	b.merge(card)
	a.merge(card)
	all = []string{"album " + abbey, "album " + potato, "playlist " + car, "podcast " + story}
	want(t, "A's items after B's add", a.allowed(), all)

	// the player's edit made before a computer's change loses to it, even
	// when that computer syncs the card first
	old := clock.Add(10 * time.Minute)
	a.kids(func(s *kids.Settings) error { return s.Remove(kids.Playlist, car) })
	f, _ := os.OpenFile(kids.EditsPath(card), os.O_APPEND|os.O_WRONLY, 0o644)
	fmt.Fprintf(f, "%d + allow playlist %s\n", wall(old), car)
	f.Close()
	a.merge(card)
	b.merge(card)
	if b.kidsSettings().Allows(kids.Playlist, car) || a.kidsSettings().Allows(kids.Playlist, car) {
		t.Error("the player's older add won over A's removal")
	}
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
