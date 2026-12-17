// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"os"
	"slices"
	"sort"
	"time"

	"quaver/internal/config"
)

// Status compares a card's settings with this computer's.
type Status struct {
	On, About    bool // sync_settings_to_card, sync_about_to_card
	NoFile       bool // the card has none
	OnCard, Here int  // how many settings each has
	Differ       []Difference
	Last         Last // this computer's last merge with the card
}

// Difference is a setting the next merge changes on one side.
type Difference struct {
	Label     string
	CardNewer bool
	// At and By are the newer change's time and computer.
	At time.Time
	By string
}

// Status reads both sides and writes nothing.
func (s *Store) Status(mount string) (*Status, error) {
	unlock, err := config.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	f, err := readFiles()
	if err != nil {
		return nil, err
	}
	sd, err := loadSide()
	if err != nil {
		return nil, err
	}
	s.stamp(sd, f) // in memory
	for k := range sd.Removed {
		delete(sd.Doc.Items, k)
	}
	card, err := readCard(mount)
	if err != nil {
		return nil, err
	}
	out := &Status{On: f.cfg.SyncSettingsOn(), About: f.cfg.SyncAboutOn(), NoFile: card == nil}
	if card == nil {
		card = newDoc()
	}
	out.OnCard, out.Here = len(card.values()), len(sd.Doc.values())
	names := merge(sd.Doc, card).Computers
	skip := held(f.cfg)
	for k, it := range merge(sd.Doc, card).Items {
		a, inA := sd.Doc.Items[k]
		b, inB := card.Items[k]
		if skip(k) || sd.Removed[k] || (inA && inB && sameValue(a, b)) || (it.Deleted && (!inA || !inB)) {
			continue
		}
		old := a
		if inB && sameValue(it, a) {
			old = b
		}
		l := label(k, it.Value)
		if it.Deleted {
			l = label(k, old.Value) + " removed"
		}
		out.Differ = append(out.Differ, Difference{Label: l, CardNewer: inB && (!inA || newer(b, a)), At: it.UpdatedAt, By: names[it.UpdatedBy]})
	}
	sort.Slice(out.Differ, func(i, j int) bool { return out.Differ[i].Label < out.Differ[j].Label })
	if d, err := config.LoadDevice(mount); err == nil {
		out.Last = sd.Last[d.ID]
	}
	return out, nil
}

// Computers are the names of the other computers that share settings with
// this one, as far as it has seen.
func (s *Store) Computers() ([]string, error) {
	unlock, err := config.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	sd, err := loadSide()
	if err != nil {
		return nil, err
	}
	var out []string
	for id, n := range sd.Doc.Computers {
		if id != sd.Computer && n != "" {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// Unplugged runs fn, which can use any of the Store's methods, while no
// card is plugged in (SET-T03): mount is a stand-in, an empty folder that
// has this computer's copies as a new card would. What fn changes is in
// those copies, and the next merge takes it to a real card. fn should use
// the Store it's given.
func (s *Store) Unplugged(fn func(st *Store, mount string) error) (err error) {
	mount, err := os.MkdirTemp("", "quaver-unplugged-") // only this user can read it
	if err != nil {
		return err
	}
	defer os.RemoveAll(mount)
	defer func() {
		quietMu.Lock()
		delete(quiet, quietKey(mount))
		quietMu.Unlock()
	}()
	st := *s
	st.Log = nil // it isn't a card
	told, met, err := s.notes()
	if err != nil {
		return err
	}
	defer func() {
		if e := s.restoreNotes(mount, told, met); err == nil {
			err = e
		}
	}()
	if _, err := st.Merge(mount); err != nil {
		return err
	}
	return fn(&st, mount)
}

// notes are what a merge notes about the card it was with: what the user
// was told, and which vaults it met.
func (s *Store) notes() (told side, met map[string]time.Time, err error) {
	unlock, err := config.Lock()
	if err != nil {
		return told, nil, err
	}
	defer unlock()
	sd, err := loadSide()
	if err != nil {
		return told, nil, err
	}
	told.Told, told.ToldLeft = sd.Told, sd.ToldLeft
	if v, _, err := s.loadLocal(""); err != nil {
		return told, nil, err
	} else if v != nil {
		met = v.Met
	}
	return told, met, nil
}

// restoreNotes undoes what merging with the stand-in noted: no card was
// met.
func (s *Store) restoreNotes(mount string, told side, met map[string]time.Time) error {
	unlock, err := config.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	sd, err := loadSide()
	if err != nil {
		return err
	}
	was := sd.bytes()
	delete(sd.Last, mount)
	if sd.Told == "" {
		sd.Told = told.Told
	}
	if sd.ToldLeft == nil {
		sd.ToldLeft = told.ToldLeft
	}
	if !bytes.Equal(was, sd.bytes()) {
		if err := sd.save(); err != nil {
			return err
		}
	}
	v, b, err := s.loadLocal(sd.Computer)
	if err != nil || v == nil {
		return err
	}
	v.Met = met
	return s.saveLocal(&vaultSide{sd: v, was: b})
}
