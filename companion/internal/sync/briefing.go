// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"sort"

	"quaver/internal/briefing"
)

// makeBriefing makes the Daily Briefing (DB-T01), after the podcasts:
// the facts, with what this sync put on the card, and the script, handed
// to the episode maker (briefing.Produce, DB-T03). It never fails the
// sync: a failure is a warning. Once per sync, even after a pause.
func (s *Session) makeBriefing(ctx context.Context) error {
	cfg := s.Deps.Briefing
	if s.briefingDone {
		return nil
	}
	if cfg == nil || !cfg.Enabled {
		s.clearBriefingNext() // DB-T05: no briefing, nothing after it
		return nil
	}
	if s.deliverReady(ctx, cfg) {
		s.briefingDone = true
		return nil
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
	s.Progress(Event{Phase: PhaseBriefing, File: BriefingWriting})
	env.AfterWrite = s.afterWrite(cfg) // DB-T05
	err := briefing.Run(ctx, cfg, env, s.Mount, s.Now())
	if ctx.Err() != nil {
		return ctx.Err() // paused or stopped: made again after a resume
	}
	if err != nil {
		s.Log.Warn("briefing: not made; the sync carries on", "err", err)
	}
	s.briefingDone = true
	return nil
}

// deliverReady puts the briefing prepared ahead of time for the day this
// one would cover on the card (Deps.BriefingReady, DB-T07), and is true if
// it did. If it can't be, one is made as at any sync.
func (s *Session) deliverReady(ctx context.Context, cfg *briefing.Config) bool {
	if s.Deps.BriefingReady == nil {
		return false
	}
	loc, err := cfg.Location()
	if err != nil {
		return false // Run says why
	}
	covers := briefing.CoversDay(s.Now(), loc, cfg.Cutoff()).Format("2006-01-02")
	dir, ok := s.Deps.BriefingReady(covers)
	if !ok {
		return false
	}
	if err := s.deliverBriefing(dir); err != nil {
		s.Log.Warn("briefing: the prepared one wasn't put on the card; made now instead", "dir", dir, "err", err)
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
