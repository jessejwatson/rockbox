// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"quaver/internal/briefing/learn"
)

// learnBriefing is the hook the briefing's learners run from (BSA-T05):
// once per sync, before the Daily Briefing is made, so what the player
// logged since the last sync (chapters heard or skipped, the after-briefing
// tracks, the clothing answer) shapes the next one. learn.Run reads the
// log and preferences.json, runs every learner registered with
// learn.Register, saves the preferences and empties the log. It never
// fails the sync: a problem is a warning, and the log is kept to learn
// from next time. Nothing is changed in a dry run.
func (s *Session) learnBriefing() {
	if s.learned || s.DryRun {
		return
	}
	s.learned = true
	r, err := learn.Run(s.Mount, s.Now(), s.learnLibrary()) // BSA-T18: a chosen song's genre
	if r.Recovered != nil {
		s.Log.Warn("briefing: learning", "problem", r.Recovered)
	}
	for _, f := range r.Failed {
		s.Log.Warn("briefing: a learner failed; the others ran", "learner", f)
	}
	switch {
	case learn.IsNewer(err):
		s.Log.Warn("briefing: not learning this sync", "err", err)
	case err != nil:
		s.Log.Warn("briefing: not learned from; the log is kept for next time", "err", err)
	case len(r.Learners) > 0:
		s.Log.Info("briefing: learned", "entries", r.Entries, "skipped", r.Skipped,
			"learners", r.Learners)
	}
}
