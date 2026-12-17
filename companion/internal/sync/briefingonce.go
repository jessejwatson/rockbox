// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/after"
	"quaver/internal/playlist"
)

// DB-T17: one briefing for each day it covers (briefing.Config.Once). The
// card says whether there's one: its record in state.json (the same for
// every computer the card is synced with) and the file itself, whole.

// briefingDay is the day a briefing made now would cover, and what there
// is for it.
type briefingDay struct {
	covers time.Time // midnight, in the briefing's zone
	made   bool      // it's on the card, and another isn't wanted
	ready  string    // the folder of one prepared ahead of time to put on the card; ""
}

// briefingToday looks for the day's briefing.
func (s *Session) briefingToday(cfg *briefing.Config) briefingDay {
	loc, err := cfg.Location()
	if err != nil {
		return briefingDay{} // Run says why
	}
	d := briefingDay{covers: briefing.CoversDay(s.Now(), loc, cfg.Cutoff())}
	if s.briefingForce {
		return d
	}
	day := d.covers.Format("2006-01-02")
	d.made = cfg.Once() && s.briefingOnCard(day)
	if s.Deps.BriefingReady != nil {
		if dir, ok := s.Deps.BriefingReady(day); ok && (!d.made || s.morningRun(dir, d.covers)) {
			d.ready = dir
		}
	}
	return d
}

// briefingOnCard says the briefing for covers (YYYY-MM-DD) was put on this
// card and is there, whole: one recorded but cut short, or deleted, isn't.
func (s *Session) briefingOnCard(covers string) bool {
	st := s.State.Briefing
	if st == nil || st.Covers != covers || st.Size == 0 {
		return false
	}
	fi, err := os.Stat(s.abs(st.Path))
	return err == nil && fi.Mode().IsRegular() && fi.Size() == st.Size
}

// morningRun says the briefing prepared in dir replaces the card's for the
// same day: the card's was made before the day began (a sync the evening
// before), the prepared one on the day, by the schedule. Any other time
// the card's stays, so two computers' schedules don't replace each
// other's.
func (s *Session) morningRun(dir string, covers time.Time) bool {
	rec, err := briefing.ReadPrepared(dir)
	st := s.State.Briefing
	return err == nil && st != nil && st.Made.Before(covers) && !rec.Made.Before(covers)
}

// briefingDest is where the briefing for covers goes. The day's has its
// name already: a new version takes it over, unless it was asked for
// (briefingForce). Then it has a name of its own ("… Daily Briefing
// 2.mp3"), as the player keeps its place in an episode by the file's name,
// and only the player writes those: this one starts from the beginning.
func (s *Session) briefingDest(covers string) string {
	dest := BriefingPath(covers)
	if st := s.State.Briefing; st != nil && st.Covers == covers && st.Path != "" {
		dest = st.Path
	}
	if !s.briefingForce {
		return dest
	}
	stem := strings.TrimSuffix(BriefingPath(covers), ".mp3")
	n := 1
	if v, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(dest, ".mp3"), stem))); err == nil {
		n = v
	}
	if s.State.Briefing == nil || s.State.Briefing.Path != dest {
		if !exists(s.abs(dest)) {
			return dest // the day's first
		}
	}
	for {
		n++
		if p := fmt.Sprintf("%s %d.mp3", stem, n); !exists(s.abs(p)) {
			return p
		}
	}
}

// keepBriefing is a sync's briefing step when the day's is on the card. What
// plays after it is only picked again if its settings changed, or this
// sync took something it would play off the card.
func (s *Session) keepBriefing(ctx context.Context, cfg *briefing.Config, d briefingDay) {
	s.Log.Info("Daily Briefing: already made for "+d.covers.Format("Mon 2 Jan"), "path", s.State.Briefing.Path)
	if s.State.Briefing.After == afterSum(cfg) && !s.briefingNextBroken() {
		return
	}
	s.briefingQuiet = true
	defer func() { s.briefingQuiet = false }()
	s.afterDelivered(ctx, cfg)
}

// briefingNextBroken says what plays after the briefing has files that
// aren't on the card any more.
func (s *Session) briefingNextBroken() bool {
	ps, err := playlist.Read(filepath.Join(s.Mount, filepath.FromSlash(after.File)))
	if err != nil {
		return false // none
	}
	for _, p := range ps {
		if !s.exists(path.Clean(p)) {
			return true
		}
	}
	return false
}

// afterSum is a checksum of the settings of what plays after the briefing.
func afterSum(cfg *briefing.Config) string {
	b, _ := json.Marshal(cfg.After)
	return textSum(cfg.Writer.Kind + "\x00" + string(b))
}
