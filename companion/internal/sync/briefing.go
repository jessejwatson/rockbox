// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"errors"
	"sort"
	gosync "sync"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
)

// makeBriefing makes the Daily Briefing (DB-T01), after the podcasts:
// the facts, with what this sync put on the card, and the script, handed
// to the episode maker (briefing.Produce, DB-T03). It never fails the
// sync: a failure is a warning. Once per sync, even after a pause.
func (s *Session) makeBriefing(ctx context.Context) error {
	s.learnBriefing() // BSA-T05: what the player logged, before the next one is made
	cfg := s.Deps.Briefing
	if s.briefingDone {
		return nil
	}
	if cfg == nil || !cfg.Enabled {
		s.clearBriefingNext() // DB-T05: no briefing, nothing after it
		return nil
	}
	day := s.briefingToday(cfg)
	if day.ready != "" {
		s.trackBriefing() // DB-T15
		if s.deliverReady(ctx, cfg, day.ready) {
			s.endBriefing(nil, cfg)
			s.briefingDone = true
			return nil
		}
	}
	if day.made { // DB-T17
		s.endBriefing(briefing.ErrMade, cfg)
		s.keepBriefing(ctx, cfg, day)
		s.briefingDone = ctx.Err() == nil
		return ctx.Err()
	}
	s.trackBriefing() // DB-T15
	if t := s.brTrack; t != nil && t.stages[0].name == BriefStageCopy {
		// the prepared one couldn't be copied: made now, all its stages
		vc, _ := voice.ConfigOf(cfg.Voice)
		t.restage(LoadTimings().BriefingEstimate(writerKind(cfg), vc.EngineName(), false))
	}
	env := &briefing.Env{Log: s.Log, NewOnCard: s.newOnCard()}
	if s.Deps.BriefingEnv != nil {
		env = s.Deps.BriefingEnv()
		env.Log, env.NewOnCard = s.Log, s.newOnCard()
	}
	if briefing.Produce == nil { // DB-T03: the episode, recorded in this card's state (a test may set Produce instead)
		env.Produce = func(ctx context.Context, f briefing.Facts, sc briefing.Script) error {
			return s.produceBriefing(ctx, f, sc, cfg)
		}
	}
	env.Stage = s.briefStage           // DB-T15: sources, then writing
	env.AfterWrite = s.afterWrite(cfg) // DB-T05
	err := briefing.Run(ctx, cfg, env, s.Mount, s.Now())
	if ctx.Err() != nil {
		s.endBriefing(ctx.Err(), cfg)
		return ctx.Err() // paused or stopped: made again after a resume
	}
	if err != nil {
		s.Log.Warn("briefing: not made; the sync carries on", "err", err)
	}
	s.endBriefing(err, cfg)
	s.briefingDone = true
	return nil
}

// trackBriefing starts following the briefing's stages (DB-T15), when the
// sync has an estimate of them.
func (s *Session) trackBriefing() {
	if s.brTrack != nil || len(s.briefStages) == 0 {
		return
	}
	// the tracker publishes from its own goroutine too: one at a time
	// with the sync's own events, until endBriefing
	var mu gosync.Mutex
	progress := s.Progress
	locked := func(e Event) {
		mu.Lock()
		defer mu.Unlock()
		progress(e)
	}
	s.Progress, s.brProgress = locked, progress
	s.brTrack = newBriefingTracker(s.briefStages, s.Now, locked)
	s.brTrack.run()
}

// endBriefing stops the tracker; a briefing made without an error records
// its stages' times for the next sync's estimate.
func (s *Session) endBriefing(err error, cfg *briefing.Config) {
	t := s.brTrack
	if t == nil {
		return
	}
	s.brTrack = nil
	paused := errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
	took := t.end(!paused) // its goroutine has stopped
	s.Progress, s.brProgress = s.brProgress, nil
	if err != nil || len(took) == 0 {
		return
	}
	vc, _ := voice.ConfigOf(cfg.Voice)
	run := BriefingRun{At: s.Now().UTC(), Writer: writerKind(cfg), Engine: vc.EngineName(), Stages: took}
	saveTimings(func(t *Timings) { t.Briefings = append(t.Briefings, run) })
}

// briefStage says where the briefing is: to the tracker during a sync,
// else (MakeBriefing) as a plain progress event.
func (s *Session) briefStage(stage string, done, total int) {
	if s.briefingQuiet {
		return
	}
	if t := s.brTrack; t != nil {
		t.stage(stage, done, total)
		return
	}
	s.Progress(Event{Phase: PhaseBriefing, File: BriefingStageText(stage, done, total), Done: done, Total: total})
}

// recordRate records a download rate for the next sync's estimate
// (DB-T15): only from enough bytes to say something.
func (s *Session) recordRate(bytes int64, took time.Duration) {
	if s.DryRun || bytes < 8<<20 || took < 5*time.Second {
		return
	}
	rate := float64(bytes) / took.Seconds()
	saveTimings(func(t *Timings) { t.DownloadRates = append(t.DownloadRates, rate) })
}

// deliverReady puts the briefing prepared ahead of time in dir
// (briefingToday's ready, DB-T07) on the card, and is true if it did. If
// it can't be, one is made as at any sync.
func (s *Session) deliverReady(ctx context.Context, cfg *briefing.Config, dir string) bool {
	s.briefStage(BriefStageCopy, 0, 0) // DB-T15
	if err := s.deliverBriefing(dir); err != nil {
		s.Log.Warn("briefing: the prepared one wasn't put on the card", "dir", dir, "err", err)
		return false
	}
	s.afterDelivered(ctx, cfg) // DB-T05
	return true
}

// newOnCard is what this sync added: the episodes and the albums whose
// songs it put on the card.
func (s *Session) newOnCard() briefing.NewOnCard {
	var n briefing.NewOnCard
	if s.Plan == nil {
		return n
	}
	type key struct{ artist, album string }
	albums := map[key]int{}
	var order []key
	for _, it := range s.Plan.Add {
		if it.Episode != nil {
			if _, ok := s.State.Podcasts[it.Episode.Key]; ok {
				n.Episodes = append(n.Episodes, briefing.NewEpisode{Show: it.Episode.Show, Title: it.Episode.Episode.Title,
					Published: it.Episode.Episode.Published})
			}
			continue
		}
		if _, ok := s.State.Songs[it.Song.ID]; !ok || it.Song.Album == "" {
			continue
		}
		k := key{or(it.Song.AlbumArtist, it.Song.Artist), it.Song.Album}
		if albums[k] == 0 {
			order = append(order, k)
		}
		albums[k]++
	}
	sort.SliceStable(order, func(i, j int) bool { return albums[order[i]] > albums[order[j]] })
	for _, k := range order {
		n.Albums = append(n.Albums, briefing.NewAlbum{Artist: k.artist, Album: k.album, Songs: albums[k]})
	}
	return n
}
