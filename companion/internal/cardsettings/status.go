// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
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
