// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import "quaver/internal/kids"

// kidsMode writes Kids Mode's settings to the card as kids.cfg, with the
// player's edits merged in (KM-T03). Items no longer on the card are left
// out of it, but kept in the settings. A problem is logged, not the
// sync's: the player keeps the kids.cfg it has.
func (s *Session) kidsMode() {
	if s.DryRun {
		return
	}
	if err := kids.Sync(s.Mount, s.Log); err != nil {
		s.Log.Warn("kids: Kids Mode's settings weren't written to the card", "err", err)
	}
}
