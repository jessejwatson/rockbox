// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"path"
	"sort"
	"strings"
	"time"

	"quaver/internal/podcast"
)

// B1-T61: each episode's chapters next to it (<episode file>.chapters),
// for the player's chapter navigation (B1-T62). The format is
// podcast.ChaptersText's (docs/quaver/DESIGN.md). The sources, by
// priority: the item's Podcasting 2.0 JSON chapters, the MP3's ID3 CHAP
// frames, timestamps in the show notes. Like the notes (B1-T59) they're
// Quaver's files: recorded in the state, rewritten only when they change,
// removed with the episode, and a file Quaver didn't write is never replaced.
//
// What's read when: the JSON file every sync (publishers correct their
// chapters in place; a small file, next to the feed just read), the ID3 tag
// once after each download of the episode (a re-download, after ad
// insertion, can move the chapters), the notes every sync (they're in the
// feed). A JSON file that can't be read leaves the chapters it gave before.

// ChaptersExt is the chapters sidecar's extension.
const ChaptersExt = ".chapters"

// ChaptersPath is the chapters sidecar of the episode at p: its name with
// .chapters for the audio extension ("" if that wouldn't fit MaxPath).
func ChaptersPath(p string) string {
	n := strings.TrimSuffix(p, path.Ext(p)) + ChaptersExt
	if len(n) > MaxPath {
		return ""
	}
	return n
}

// ChaptersFetchTimeout bounds one episode's JSON chapters fetch, retries
// included.
var ChaptersFetchTimeout = 2 * time.Minute

// podcastChapters writes the episodes' chapters files whose content
// changed (or that are missing), for the episodes in the feeds read.
func (s *Session) podcastChapters(ctx context.Context) error {
	if s.Plan == nil || s.Plan.Episodes == nil || s.State.Podcasts == nil {
		return nil
	}
	keys := make([]string, 0, len(s.Plan.Episodes))
	for k := range s.Plan.Episodes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	taken := map[string]bool{} // chapters paths (lower case) recorded
	for _, st := range s.State.Podcasts {
		if st.Chapters != "" {
			taken[strings.ToLower(st.Chapters)] = true
		}
	}
	var jobs []textJob
	for _, k := range keys {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		st, ok := s.State.Podcasts[k]
		if !ok {
			continue // not on the card (its download failed)
		}
		key := k
		dest := ChaptersPath(st.Path)
		if dest != "" && dest != st.Chapters && taken[strings.ToLower(dest)] {
			// another episode's (A.mp3 and A.m4a): the first keeps it
			s.Log.Warn("podcast chapters: the name is another episode's", "episode", st.Path, "chapters", dest)
			dest = ""
		}
		var text, from string
		keep := false
		if dest != "" {
			text, from, keep = s.episodeChapters(ctx, key, &s.Plan.Episodes[k].Episode.Episode, dest)
		}
		if keep {
			continue
		}
		if text != "" {
			taken[strings.ToLower(dest)] = true
		}
		jobs = append(jobs, textJob{dest: dest, text: text, old: st.Chapters, oldSum: st.ChaptersSum,
			set: func(dest, sum string) {
				s.mu.Lock()
				defer s.mu.Unlock()
				if st, ok := s.State.Podcasts[key]; ok {
					st.Chapters, st.ChaptersSum, st.ChaptersFrom = dest, sum, from
					if dest == "" {
						st.ChaptersFrom = ""
					}
					s.State.Podcasts[key] = st
				}
			}})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.writeText(ctx, "chapters", jobs)
}

// episodeChapters is an episode's chapters file and its source ("" for
// none), or keep: the file on the card stands (its source unchanged).
func (s *Session) episodeChapters(ctx context.Context, key string, e *podcast.Episode, dest string) (text, from string, keep bool) {
	st := s.State.Podcasts[key]
	onCard := st.Chapters == dest && exists(s.abs(dest))

	// 1. Podcasting 2.0 JSON chapters
	if e.ChaptersURL != "" {
		src := "json " + e.ChaptersURL
		fctx, cancel := context.WithTimeout(ctx, ChaptersFetchTimeout)
		chs, err := podcast.FetchChapters(fctx, s.Podcasts.HTTP, e.ChaptersURL)
		cancel()
		switch {
		case ctx.Err() != nil:
			return "", "", true // paused or stopped: as it is
		case err != nil:
			s.Log.Warn("podcast chapters: the chapters file couldn't be read", "episode", st.Path, "url", e.ChaptersURL, "err", err)
			if strings.HasPrefix(st.ChaptersFrom, "json ") && onCard {
				return "", "", true // the chapters it had stand; tried again next sync
			}
		default:
			if t := podcast.ChaptersText(chs); t != "" {
				return t, src, false
			}
		}
	}

	// 2. the audio's ID3 CHAP frames, read once after each download
	if st.ChaptersID3 == "" || st.ChaptersID3 == "yes" {
		if st.ChaptersID3 == "yes" && st.ChaptersFrom == "id3" && onCard {
			return "", "", true
		}
		chs, err := podcast.ID3ChaptersFile(s.abs(st.Path))
		if err != nil {
			s.Log.Warn("podcast chapters: the episode's ID3 tag couldn't be read", "episode", st.Path, "err", err)
			if st.ChaptersFrom == "id3" && onCard {
				return "", "", true
			}
		} else {
			mark := "no"
			if len(chs) > 0 {
				mark = "yes"
			}
			s.mu.Lock()
			if cur, ok := s.State.Podcasts[key]; ok {
				cur.ChaptersID3 = mark
				s.State.Podcasts[key] = cur
			}
			s.mu.Unlock()
			if t := podcast.ChaptersText(chs); t != "" {
				return t, "id3", false
			}
		}
	}

	// 3. timestamps in the show notes
	if t := podcast.ChaptersText(podcast.NotesChapters(e.Notes, e.Duration)); t != "" {
		return t, "notes", false
	}
	return "", "", false
}
