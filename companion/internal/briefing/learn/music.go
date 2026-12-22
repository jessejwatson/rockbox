// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
)

// BSA-T08: the music played after the briefing teaches the after pick
// what's liked. Only the log's track lines are read: the player writes
// them only for tracks from the after-briefing playlist
// (/.quaver/briefing-next.m3u8), so music played any other time never
// counts (the player's own play history is never read).

// How a track left changes its scores. Stopping is neutral: it says
// nothing of the music (the bus came).
const (
	EndDelta       = 1.0              // played to the end
	EarlySkipDelta = -2.0             // skipped in its first EarlySkip
	LateSkipDelta  = -0.5             // skipped after that
	EarlySkip      = 30 * time.Second // a skip this soon is a strong no
)

// MusicKeys are a track's keys in Preferences.Music: "artist:…",
// "album:…" and "genre:…" ("" tags left out). The after pick ranks by the
// same keys.
func MusicKeys(artist, album, genre string) []string {
	var keys []string
	for _, kv := range [][2]string{{"artist:", artist}, {"album:", album}, {"genre:", genre}} {
		if v := strings.TrimSpace(kv[1]); v != "" {
			keys = append(keys, kv[0]+v)
		}
	}
	return keys
}

// TrackTags are what the companion knew of a track when it put it in the
// after-briefing playlist.
type TrackTags struct {
	Path   string // from the card's root: "/Music/..."
	Artist string // the album artist when there is one, as after/ groups
	Album  string
	Genre  string
}

// TagsPath keeps the tags of the after-briefing playlist's tracks, written
// with it: the log's track lines have only the path, and the genre comes
// from the server, not the card. Learning runs before the next pick is
// written, so these are the tags of the tracks the player logged. The
// companion's own file: the player doesn't read it.
const TagsPath = ".quaver/briefing-next.tags"

const tagsHeader = "# quaver briefing-next tags 1"

// WriteTrackTags writes the tags for the after-briefing playlist; none
// removes the file.
func WriteTrackTags(mount string, tags []TrackTags) error {
	path := filepath.Join(mount, TagsPath)
	if len(tags) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	clean := func(s string) string { return strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s) }
	var b strings.Builder
	b.WriteString(tagsHeader + "\n")
	for _, t := range tags {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\n", clean("/"+strings.TrimLeft(t.Path, "/")), clean(t.Artist), clean(t.Album), clean(t.Genre))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return config.WriteAtomic(path, []byte(b.String()), 0o644)
}

// ReadTrackTags reads them, by path. No file: none.
func ReadTrackTags(mount string) (map[string]TrackTags, error) {
	b, err := os.ReadFile(filepath.Join(mount, TagsPath))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]TrackTags{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]TrackTags{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 4 || !strings.HasPrefix(f[0], "/") {
			continue
		}
		out[f[0]] = TrackTags{Path: f[0], Artist: f[1], Album: f[2], Genre: f[3]}
	}
	return out, sc.Err()
}

// cardTags looks a path up in the tags file, then in the card's state.json
// (artist and album only) for one the file doesn't have.
func cardTags(mount string) (func(path string) (TrackTags, bool), error) {
	tags, err := ReadTrackTags(mount)
	if err != nil {
		return nil, err
	}
	var byPath map[string]device.SongState
	return func(path string) (TrackTags, bool) {
		if t, ok := tags[path]; ok {
			return t, true
		}
		if byPath == nil {
			byPath = map[string]device.SongState{}
			if st, err := device.LoadState(mount); err == nil && st != nil {
				for _, so := range st.Songs {
					byPath["/"+strings.TrimLeft(so.Path, "/")] = so
				}
			}
		}
		so, ok := byPath[path]
		if !ok {
			return TrackTags{}, false
		}
		artist := so.AlbumArtist
		if artist == "" {
			artist = so.Artist
		}
		return TrackTags{Path: path, Artist: artist, Album: so.Album}, true
	}, nil
}

func init() { Register("music", musicLearner, KindTrack) }

// musicLearner learns from the log's track lines, by the tags on the card.
func musicLearner(l *Log, p *Preferences, now time.Time) error {
	if len(l.Tracks) == 0 {
		return nil
	}
	look, err := cardTags(l.Mount)
	if err != nil {
		return err
	}
	return LearnMusic(l.Tracks, look, p.Music, now)
}

// tally is one key's tracks in this log, for its reason.
type tally struct {
	label             string
	heard, ends, skip int
}

// LearnMusic scores tracks into s by their tags (look): each track's
// artist, album and genre go up when it was played to the end, down
// strongly when skipped in its first 30 s, a little when skipped later;
// a stop changes nothing. Each score's reason says what this log showed
// ("skipped 4 of 5 after-briefing tracks by X"). Manual scores are left
// as they are. A track whose tags aren't known is passed over.
func LearnMusic(tracks []Track, look func(path string) (TrackTags, bool), s Scores, now time.Time) error {
	ts := slices.Clone(tracks)
	slices.SortStableFunc(ts, func(a, b Track) int { return a.Time.Compare(b.Time) })
	tallies := map[string]*tally{}
	var order []string
	unknown := 0
	for _, t := range ts {
		tags, ok := look(t.Path)
		if !ok {
			unknown++
			continue
		}
		delta, counted := 0.0, true
		switch {
		case t.How == HowEnd:
			delta = EndDelta
		case t.How == HowSkip && t.Played < EarlySkip:
			delta = EarlySkipDelta
		case t.How == HowSkip:
			delta = LateSkipDelta
		default: // stopped: neutral
			counted = false
		}
		for _, key := range MusicKeys(tags.Artist, tags.Album, tags.Genre) {
			ty := tallies[key]
			if ty == nil {
				ty = &tally{label: keyLabel(key)}
				tallies[key] = ty
				order = append(order, key)
			}
			ty.heard++
			if !counted {
				continue
			}
			if t.How == HowEnd {
				ty.ends++
			} else {
				ty.skip++
			}
			at := t.Time
			if at.After(now) || at.IsZero() {
				at = now
			}
			if old := s[key]; old != nil && at.Before(old.Updated) {
				at = old.Updated // never back in time: that would fade it twice
			}
			s.Bump(key, delta, "", at)
		}
	}
	for _, key := range order {
		ty := tallies[key]
		sc := s[key]
		if sc == nil || sc.Manual || ty.ends+ty.skip == 0 {
			continue
		}
		if ty.skip > ty.ends {
			sc.Reason = fmt.Sprintf("skipped %d of %d after-briefing tracks %s", ty.skip, ty.heard, ty.label)
		} else {
			sc.Reason = fmt.Sprintf("played %d of %d after-briefing tracks %s to the end", ty.ends, ty.heard, ty.label)
		}
	}
	if unknown > 0 && unknown == len(ts) {
		return fmt.Errorf("none of the %d after-briefing tracks' tags are known", unknown)
	}
	return nil
}

// keyLabel is how a music key reads: "by Big Thief", "from Dragon New
// Warm Mountain", "of folk".
func keyLabel(key string) string {
	kind, v, _ := strings.Cut(key, ":")
	switch kind {
	case "artist":
		return "by " + v
	case "album":
		return "from " + v
	case "genre":
		return "of " + v
	}
	return key
}

// KeyName is a music key for people: "Big Thief", "the album X", "folk".
func KeyName(key string) string {
	kind, v, _ := strings.Cut(key, ":")
	switch kind {
	case "album":
		return "the album " + v
	case "genre":
		return v + " (genre)"
	}
	return v
}
