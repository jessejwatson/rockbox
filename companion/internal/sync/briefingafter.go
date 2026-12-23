// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/after"
	"quaver/internal/briefing/ai"
	"quaver/internal/briefing/learn"
	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/playlist"
	"quaver/internal/podcast"
)

// DB-T05: what plays after the briefing. Once the script is written, the
// pick (after.Choose) is made from what's on the card after this sync and
// written to /.quaver/briefing-next.m3u8, and "Up next: …" goes in the
// briefing's notes. Each sync writes it fresh; a sync with the briefing or
// the pick off removes it, so the player never continues into a stale one.

// afterProvider is the model for the pick: the AI writer's, when it's the
// writer (tests replace it). nil: the rules pick.
var afterProvider = func(cfg *briefing.Config) ai.Provider {
	if cfg.Writer.Kind != "ai" {
		return nil
	}
	s, err := ai.Load(cfg.Writer)
	if err != nil {
		return nil
	}
	p, err := s.NewProvider(keychain.Default)
	if err != nil {
		return nil
	}
	return p
}

// afterWrite is briefing.Env.AfterWrite for cfg.
func (s *Session) afterWrite(cfg *briefing.Config) func(context.Context, briefing.Facts, *briefing.Script) {
	return func(ctx context.Context, f briefing.Facts, sc *briefing.Script) { s.briefingAfter(ctx, cfg, f, sc) }
}

// briefingAfter picks what plays after the briefing and puts it on the
// card (outside a sync too: MakeBriefing, without the plan's metadata); it adds the pick's line to the script's notes. A failure is a
// warning: the briefing goes ahead without a pick.
func (s *Session) briefingAfter(ctx context.Context, cfg *briefing.Config, f briefing.Facts, sc *briefing.Script) {
	s.briefStage(BriefStageAfter, 0, 0) // DB-T15
	s.afterSum = afterSum(cfg)          // DB-T17
	set, err := after.Load(cfg)
	if err != nil {
		s.Log.Warn("briefing: nothing set to play after it", "err", err)
		s.clearBriefingNext()
		return
	}
	if set.Mode == after.ModeNone {
		s.clearBriefingNext()
		return
	}
	in := after.Context{Facts: f, Profile: cfg.Profile, Now: s.Now(), BriefingShow: BriefingShow}
	if loc, err := time.LoadLocation(f.Location); err == nil && f.Location != "" {
		in.Now = in.Now.In(loc)
	}
	var prov ai.Provider
	if set.Pick != "rules" {
		prov = afterProvider(cfg)
	}
	cands := s.afterCandidates()
	// BSA-T08: what the music after past briefings taught (learned at the
	// start of this step, so the latest is in). The pick goes on without.
	if prefs, _, err := learn.Load(s.Mount); err == nil {
		cands.Music = prefs.Music
	} else {
		s.Log.Debug("briefing: the pick goes without what was learned", "err", err)
	}
	pick, err := after.Choose(ctx, set, cands, in, prov, s.Log)
	if err != nil {
		s.Log.Warn("briefing: nothing to play after it", "err", err)
	}
	if s.DryRun {
		s.Log.Info("briefing: would play after it", "pick", pick.Label, "paths", len(pick.Paths))
		return
	}
	if err := after.Write(s.Mount, pick); err != nil {
		s.Log.Warn("briefing: couldn't write what plays after it", "err", err)
		return
	}
	if err := learn.WriteTrackTags(s.Mount, pickTags(pick, cands)); err != nil {
		s.Log.Warn("briefing: couldn't keep the pick's tags to learn from", "err", err)
	}
	if line := pick.NoteLine(); line != "" {
		sc.Notes = strings.TrimRight(sc.Notes, "\n") + "\n\n" + line + "\n"
		s.Log.Info("briefing: after it plays", "pick", pick.Label, "by", pick.By, "paths", len(pick.Paths))
	}
}

// clearBriefingNext removes the pick from the card (not in a dry run).
func (s *Session) clearBriefingNext() {
	if s.DryRun {
		return
	}
	if err := after.Write(s.Mount, after.Pick{}); err != nil {
		s.Log.Warn("briefing: couldn't remove the last pick", "err", err)
	}
	if err := learn.WriteTrackTags(s.Mount, nil); err != nil {
		s.Log.Warn("briefing: couldn't remove the last pick's tags", "err", err)
	}
}

// pickTags are the tags of a music pick's songs, for the music learner
// (BSA-T08): the player logs a track by its path alone. None for a
// podcast or an empty pick.
func pickTags(p after.Pick, c after.Candidates) []learn.TrackTags {
	if p.Kind != after.KindMusic {
		return nil
	}
	byPath := make(map[string]after.Song, len(c.Songs))
	for _, so := range c.Songs {
		byPath["/"+strings.TrimLeft(so.Path, "/")] = so
	}
	var out []learn.TrackTags
	for _, path := range p.Paths {
		path = "/" + strings.TrimLeft(path, "/")
		if so, ok := byPath[path]; ok {
			out = append(out, learn.TrackTags{Path: path, Artist: so.Artist, Album: so.Album, Genre: so.Genre})
		}
	}
	return out
}

// learnLibrary is what this sync knows of the card's songs, by path from
// the card's root, for the music learner (BSA-T18): a song chosen after the
// briefing isn't in the pick's tags, and state.json has no genre. Its
// tags are the ones afterCandidates gives the after pick (the server's
// album artist, else the song's artist), so the keys learned are the keys
// ranked. Nil with no state.
func (s *Session) learnLibrary() learn.Lookup {
	if s.State == nil {
		return nil
	}
	var byPath map[string]learn.TrackTags
	return func(path string) (learn.TrackTags, bool) {
		if byPath == nil {
			byPath = make(map[string]learn.TrackTags, len(s.State.Songs))
			for id, st := range s.State.Songs {
				if st.Path == "" {
					continue
				}
				t := learn.TrackTags{Path: "/" + strings.TrimLeft(st.Path, "/"), Artist: st.Artist, Album: st.Album}
				if s.Plan != nil {
					if it, ok := s.Plan.Wanted[id]; ok {
						t.Genre = it.Song.Genre
						if it.Song.AlbumArtist != "" {
							t.Artist = it.Song.AlbumArtist
						}
					}
				}
				byPath[t.Path] = t
			}
		}
		t, ok := byPath[path]
		return t, ok
	}
}

// afterCandidates are the songs, episodes and playlists on the card now,
// with what the server says of each song (from this sync's plan).
func (s *Session) afterCandidates() after.Candidates {
	var c after.Candidates
	if s.State == nil {
		return c
	}
	onCard := map[string]bool{}
	ids := make([]string, 0, len(s.State.Songs))
	for id := range s.State.Songs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		st := s.State.Songs[id]
		if st.Path == "" {
			continue
		}
		so := after.Song{ID: id, Path: st.Path, Title: st.Title, Artist: st.Artist, Album: st.Album, AlbumID: st.AlbumID}
		if s.Plan != nil {
			if it, ok := s.Plan.Wanted[id]; ok {
				m := it.Song
				so.Genre, so.Year, so.Disc, so.Track = m.Genre, m.Year, m.DiscNumber, m.Track
				so.Duration = time.Duration(m.Duration) * time.Second
				so.Played, so.Plays = m.Played, m.PlayCount
				if m.AlbumArtist != "" {
					so.Artist = m.AlbumArtist // keeps an album's songs together
				}
			}
		}
		c.Songs = append(c.Songs, so)
		onCard[st.Path] = true
	}

	marks, err := podcast.ReadState(s.Mount)
	if err != nil {
		s.Log.Debug("briefing: no podcasts.state", "err", err)
		marks = &podcast.State{}
	}
	keys := make([]string, 0, len(s.State.Podcasts))
	for k := range s.State.Podcasts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		ep := s.State.Podcasts[k]
		if ep.Path == "" || !s.exists(ep.Path) {
			continue
		}
		e := after.Episode{Path: ep.Path, Show: ep.Show, Title: ep.Title, Published: ep.Published}
		if m := marks.Find("/" + ep.Path); m != nil {
			e.Played = m.Played
			e.Position = time.Duration(m.Position) * time.Millisecond
			e.Length = time.Duration(m.Length) * time.Millisecond
		}
		c.Episodes = append(c.Episodes, e)
		onCard[ep.Path] = true
	}

	// The playlists on the card, as the player has them (edits included),
	// keeping only entries whose files are there.
	ents, _ := os.ReadDir(filepath.Join(s.Mount, playlist.Dir))
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.EqualFold(path.Ext(name), ".m3u8") && !strings.EqualFold(path.Ext(name), ".m3u") {
			continue
		}
		paths, err := playlist.Read(filepath.Join(s.Mount, playlist.Dir, name))
		if err != nil {
			continue
		}
		pl := after.Playlist{Name: strings.TrimSuffix(name, path.Ext(name))}
		for _, p := range paths {
			if onCard[p] || s.exists(p) {
				pl.Paths = append(pl.Paths, p)
			}
		}
		c.Playlists = append(c.Playlists, pl)
	}
	return c
}

// exists reports whether a card path (from the root) is a file on the card.
func (s *Session) exists(p string) bool {
	fi, err := os.Stat(s.abs(strings.TrimPrefix(p, "/")))
	return err == nil && !fi.IsDir()
}

// afterDelivered picks what plays after a briefing prepared ahead of time
// (DB-T07), once it's on the card: only then are the card's contents
// known. The facts it was made from aren't kept, so the pick knows the
// day only; its Up next line is put in the notes on the card, in place of
// one already there.
func (s *Session) afterDelivered(ctx context.Context, cfg *briefing.Config) {
	st := s.State.Briefing
	if st == nil {
		return
	}
	f := briefing.Facts{Location: cfg.Timezone}
	if loc, err := cfg.Location(); err == nil {
		f.Covers, _ = time.ParseInLocation("2006-01-02", st.Covers, loc)
	}
	var sc briefing.Script
	s.briefingAfter(ctx, cfg, f, &sc)
	if ctx.Err() == nil {
		s.mu.Lock()
		st.After = s.afterSum
		s.mu.Unlock()
	}
	if st.Notes == "" || s.DryRun {
		return
	}
	b, err := os.ReadFile(s.abs(st.Notes))
	if err != nil {
		return
	}
	notes := withUpNext(string(b), strings.TrimSpace(sc.Notes))
	if notes == string(b) {
		return
	}
	if err := config.WriteAtomic(s.abs(st.Notes), []byte(notes), 0o644); err != nil {
		s.Log.Warn("briefing: Up next wasn't added to the notes", "path", st.Notes, "err", err)
	}
}

// withUpNext is notes with line (after.Pick.NoteLine; "" for none) as its
// Up next, in place of any there.
func withUpNext(notes, line string) string {
	var keep []string
	for l := range strings.Lines(notes) {
		if !strings.HasPrefix(l, "Up next: ") {
			keep = append(keep, l)
		}
	}
	out := strings.TrimRight(strings.Join(keep, ""), "\n") + "\n"
	if line != "" {
		out += "\n" + line + "\n"
	}
	return out
}
