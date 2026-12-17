// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"quaver/internal/cardsettings"
	"quaver/internal/kids"
)

// kidsMode writes Kids Mode's settings to the card as kids.cfg, with the
// player's edits merged in (KM-T03). Items not on the card now are left
// out of it, but kept in the settings. A problem is logged, not the
// sync's: the player keeps the kids.cfg it has.
func (s *Session) kidsMode() {
	if s.DryRun {
		return
	}
	s.albumArtists()
	avail, err := kids.AvailableFrom(s.Mount, s.State)
	if err == nil {
		// the player's edits go to the card's settings.json before
		// kids-edits.txt goes: the next computer to see the card has them
		share := func() error {
			_, err := (&cardsettings.Store{Log: s.Log}).Merge(s.Mount)
			return err
		}
		err = kids.Sync(s.Mount, avail, share, s.Log)
	}
	if err != nil {
		s.Log.Warn("kids: Kids Mode's settings weren't written to the card", "err", err)
	}
}

// albumArtists fills in the album artist of songs put on the card before
// state.json had it, from this sync's plan: Kids Mode names albums by it.
func (s *Session) albumArtists() {
	if s.Plan == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, st := range s.State.Songs {
		if it, ok := s.Plan.Wanted[id]; ok && st.AlbumArtist != it.Song.AlbumArtist {
			st.AlbumArtist = it.Song.AlbumArtist
			s.State.Songs[id] = st
		}
	}
}
