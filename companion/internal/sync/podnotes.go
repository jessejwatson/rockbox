// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path"
	"sort"
	"strings"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/podcast"
)

// B1-T59: each show's /Podcasts/<Show>/show.txt and each episode's notes
// next to it (<episode file>.txt), for the player (B1-T60). Formats in
// internal/podcast/notes.go and docs/quaver/DESIGN.md. They're Quaver's
// files: recorded in the state (PodcastText, EpisodeState.Notes), rewritten
// only when their content changes, and removed with their show or episode.
// A file Quaver didn't write is never replaced.

// ShowTextName is a show folder's description file.
const ShowTextName = "show.txt"

// NotesPath is the notes sidecar of the episode at p: its name with .txt
// for the audio extension ("" if that wouldn't fit MaxPath, which an
// episode path never makes it: its extension is at least as long).
func NotesPath(p string) string {
	n := strings.TrimSuffix(p, path.Ext(p)) + ".txt"
	if len(n) > MaxPath {
		return ""
	}
	return n
}

func textSum(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:8])
}

// textJob is one text file to write (or remove: text "").
type textJob struct {
	dest, text string
	old        string // the path recorded for it, "" if none
	oldSum     string
	set        func(dest, sum string) // records it
}

// podcastText writes the shows' and episodes' text files whose content
// changed (or that are missing), for the shows whose feeds were read.
func (s *Session) podcastText(ctx context.Context) error {
	if s.Plan == nil || s.Plan.ShowText == nil {
		return nil
	}
	var jobs []textJob
	live := map[string]bool{}
	for _, st := range s.State.Podcasts {
		live[path.Dir(st.Path)] = true
	}
	dirs := make([]string, 0, len(live))
	for d := range live {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		text, ok := s.Plan.ShowText[dir]
		if !ok {
			continue // its feed wasn't read: as it is
		}
		old := s.State.PodcastText[dir]
		jobs = append(jobs, textJob{dest: path.Join(dir, ShowTextName), text: text, old: old.Path, oldSum: old.Sum,
			set: func(dest, sum string) {
				if dest == "" {
					delete(s.State.PodcastText, dir)
				} else {
					s.State.PodcastText[dir] = device.TextFile{Path: dest, Sum: sum}
				}
			}})
	}
	keys := make([]string, 0, len(s.Plan.Episodes))
	for k := range s.Plan.Episodes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	notes := map[string]string{} // notes path (lower case) → the episode's key
	for _, st := range s.State.Podcasts {
		if st.Notes != "" {
			notes[strings.ToLower(st.Notes)] = ""
		}
	}
	for _, k := range keys {
		st, ok := s.State.Podcasts[k]
		if !ok {
			continue // not on the card (its download failed)
		}
		key := k
		text := podcast.EpisodeText(&s.Plan.Episodes[k].Episode.Episode)
		dest := NotesPath(st.Path)
		if dest != "" && dest != st.Notes {
			if _, taken := notes[strings.ToLower(dest)]; taken {
				// another episode's notes (A.mp3 and A.m4a): the first keeps it
				s.Log.Warn("podcast notes: the name is another episode's", "episode", st.Path, "notes", dest)
				dest = ""
			}
		}
		if dest == "" {
			text = ""
		} else if text != "" {
			notes[strings.ToLower(dest)] = key
		}
		jobs = append(jobs, textJob{dest: dest, text: text, old: st.Notes, oldSum: st.NotesSum,
			set: func(dest, sum string) {
				s.mu.Lock()
				defer s.mu.Unlock()
				if st, ok := s.State.Podcasts[key]; ok {
					st.Notes, st.NotesSum = dest, sum
					s.State.Podcasts[key] = st
				}
			}})
	}

	return s.writeText(ctx, "notes", jobs)
}

// writeText does text jobs: removes the files whose text is gone, and
// writes the ones that changed or are missing from the card (progress as
// phase).
func (s *Session) writeText(ctx context.Context, phase string, jobs []textJob) error {
	// the ones to write: changed, or gone from the card
	var todo []textJob
	for _, j := range jobs {
		switch {
		case j.text == "":
			if j.old != "" { // its text is gone (from the feed, or its source)
				os.Remove(s.abs(j.old))
				j.set("", "")
			}
		case j.old == j.dest && j.oldSum == textSum(j.text) && exists(s.abs(j.dest)):
		default:
			todo = append(todo, j)
		}
	}
	for i, j := range todo {
		if ctx.Err() != nil { // paused or stopped: redone (skipping what's done) after a resume
			return ctx.Err()
		}
		s.Progress(Event{Phase: phase, File: j.dest, Done: i, Total: len(todo)})
		if j.old != j.dest {
			// a file there that Quaver didn't write is never replaced,
			// unless it's this text (a run that stopped before recording it)
			if b, err := os.ReadFile(s.abs(j.dest)); err == nil && !bytes.Equal(b, []byte(j.text)) {
				s.Log.Warn("podcast text: a file Quaver didn't write is there; left as it is", "path", j.dest)
				continue
			}
		}
		if err := config.WriteAtomic(s.abs(j.dest), []byte(j.text), 0o644); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.Log.Warn("podcast text", "path", j.dest, "err", err)
			continue
		}
		if j.old != "" && j.old != j.dest {
			os.Remove(s.abs(j.old))
		}
		j.set(j.dest, textSum(j.text))
	}
	return nil
}
