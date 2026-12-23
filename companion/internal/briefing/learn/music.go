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
//
// BSA-T18: two more of the log's lines teach it. A track line "left"
// (the user left the AI's pick for other music) counts against the pick,
// as a skip does. A "chose" line, the first music the user started right
// after the briefing, counts for that music: what they wanted instead.

// How a track left changes its scores. Stopping is neutral: it says
// nothing of the music (the bus came).
const (
	EndDelta       = 1.0              // played to the end
	EarlySkipDelta = -2.0             // skipped in its first EarlySkip
	LateSkipDelta  = -0.5             // skipped after that
	EarlySkip      = 30 * time.Second // a skip this soon is a strong no

	// BSA-T18: leaving the pick for other music in its first LeftEarly
	// is an early skip; later, a late one.
	LeftEarly      = 60 * time.Second
	LeftEarlyDelta = EarlySkipDelta
	LeftLateDelta  = LateSkipDelta

	// BSA-T18: the first music chosen after the briefing counts for its
	// artist, album and genre when it played ChoseMin or to its end; a
	// quick skip or stop of the user's own choice says nothing.
	ChoseDelta = 1.0
	ChoseMin   = 30 * time.Second
)

// A Lookup gives what's known of a song on the card by its path from the
// card's root ("/Music/..."). The sync passes Run one with the server's
// genres (BSA-T18): a chosen song isn't in TagsPath, and state.json has no
// genre.
type Lookup func(path string) (TrackTags, bool)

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

// cardTags looks a path up in the tags file, then in library (the
// sync's, nil for none), then in the card's state.json (artist and album
// only).
func cardTags(mount string, library Lookup) (Lookup, error) {
	tags, err := ReadTrackTags(mount)
	if err != nil {
		return nil, err
	}
	var byPath map[string]device.SongState
	return func(path string) (TrackTags, bool) {
		if t, ok := tags[path]; ok {
			return t, true
		}
		if library != nil {
			if t, ok := library(path); ok {
				return t, true
			}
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

func init() { Register("music", musicLearner, KindTrack, KindChose) }

// musicLearner learns from the log's track and chose lines, by the tags
// on the card and the sync's library.
func musicLearner(l *Log, p *Preferences, now time.Time) error {
	if len(l.Tracks) == 0 && len(l.Chose) == 0 {
		return nil
	}
	look, err := cardTags(l.Mount, l.Library)
	if err != nil {
		return err
	}
	return learnMusic(l.Tracks, l.Chose, look, p.Music, now)
}

// tally is one key's lines in this log, for its reason.
type tally struct {
	label                          string
	heard, ends, skip, left, chose int
}

// LearnMusic scores tracks into s by their tags (look): each track's
// artist, album and genre go up when it was played to the end, down
// strongly when skipped in its first 30 s or left for other music in its
// first 60 s, a little when skipped or left later; a stop changes
// nothing. Each score's reason says what this log showed ("skipped 4 of 5
// after-briefing tracks by X"). Manual scores are left as they are. A
// track whose tags aren't known is passed over.
func LearnMusic(tracks []Track, look func(path string) (TrackTags, bool), s Scores, now time.Time) error {
	return learnMusic(tracks, nil, look, s, now)
}

// LearnChose scores the first music chosen after the briefing (BSA-T18)
// into s: its artist, album and genre go up when it played ChoseMin or to
// its end ("chosen after the briefing 3 times"). Only the first line of a
// local day counts (BSA-T20). As LearnMusic otherwise.
func LearnChose(chose []Chose, look func(path string) (TrackTags, bool), s Scores, now time.Time) error {
	return learnMusic(nil, chose, look, s, now)
}

// firstChosePerDay keeps the earliest chose line of each local day (in
// Zone, whatever zone the log's times were read in), in time order
// (BSA-T20). The player writes one per briefing, but forgets it wrote one
// when it restarts, so a reboot can write a second for the same briefing;
// the later ones are passed over, and still leave the log with the rest.
// The first counts as it is, a quick skip (nothing) included.
func firstChosePerDay(chose []Chose) []Chose {
	cs := slices.Clone(chose)
	slices.SortStableFunc(cs, func(a, b Chose) int { return a.Time.Compare(b.Time) })
	seen := map[string]bool{}
	out := cs[:0]
	for _, c := range cs {
		day := c.Time.In(Zone()).Format(time.DateOnly)
		if !seen[day] {
			seen[day] = true
			out = append(out, c)
		}
	}
	return out
}

// a music line of either kind, in the order played
type musicLine struct {
	at     time.Time
	path   string
	delta  float64
	counts bool // changes the scores
	how    string
	chose  bool
}

func learnMusic(tracks []Track, chose []Chose, look func(path string) (TrackTags, bool), s Scores, now time.Time) error {
	var lines []musicLine
	for _, t := range tracks {
		l := musicLine{at: t.Time, path: t.Path, how: t.How, counts: true}
		switch {
		case t.How == HowEnd:
			l.delta = EndDelta
		case t.How == HowSkip && t.Played < EarlySkip:
			l.delta = EarlySkipDelta
		case t.How == HowSkip:
			l.delta = LateSkipDelta
		case t.How == HowLeft && t.Played < LeftEarly:
			l.delta = LeftEarlyDelta
		case t.How == HowLeft:
			l.delta = LeftLateDelta
		default: // stopped: neutral
			l.counts = false
		}
		lines = append(lines, l)
	}
	for _, c := range firstChosePerDay(chose) {
		lines = append(lines, musicLine{at: c.Time, path: c.Path, how: c.How, chose: true, delta: ChoseDelta,
			counts: c.How == HowEnd || c.Played >= ChoseMin})
	}
	slices.SortStableFunc(lines, func(a, b musicLine) int { return a.at.Compare(b.at) })
	tallies := map[string]*tally{}
	var order []string
	unknown := 0
	for _, ml := range lines {
		tags, ok := look(ml.path)
		if !ok {
			unknown++
			continue
		}
		if ml.chose && !ml.counts {
			continue // a quick skip of their own choice: nothing
		}
		for _, key := range MusicKeys(tags.Artist, tags.Album, tags.Genre) {
			ty := tallies[key]
			if ty == nil {
				ty = &tally{label: keyLabel(key)}
				tallies[key] = ty
				order = append(order, key)
			}
			switch {
			case ml.chose:
				ty.chose++
			default:
				ty.heard++
				if !ml.counts {
					continue
				}
				switch ml.how {
				case HowEnd:
					ty.ends++
				case HowLeft:
					ty.left++
				default:
					ty.skip++
				}
			}
			at := ml.at
			if at.After(now) || at.IsZero() {
				at = now
			}
			if old := s[key]; old != nil && at.Before(old.Updated) {
				at = old.Updated // never back in time: that would fade it twice
			}
			s.Bump(key, ml.delta, "", at)
		}
	}
	for _, key := range order {
		ty := tallies[key]
		sc := s[key]
		if sc == nil || sc.Manual {
			continue
		}
		if r := ty.reason(); r != "" {
			sc.Reason = r
		}
	}
	if unknown > 0 && unknown == len(lines) {
		if len(chose) == 0 {
			return fmt.Errorf("none of the %d after-briefing tracks' tags are known", unknown)
		}
		return fmt.Errorf("none of the %d tracks' tags are known", unknown)
	}
	return nil
}

// reason is what this log showed of a key: the after-briefing tracks
// ("skipped 4 of 5 …", "left 3 of 4 after-briefing picks by X", "played 3
// of 4 … to the end"), then the times it was chosen after the briefing.
func (ty *tally) reason() string {
	var parts []string
	switch neg := ty.skip + ty.left; {
	case ty.ends+neg == 0:
	case neg > ty.ends && ty.left >= ty.skip:
		parts = append(parts, fmt.Sprintf("left %d of %d after-briefing picks %s", ty.left, ty.heard, ty.label))
	case neg > ty.ends:
		parts = append(parts, fmt.Sprintf("skipped %d of %d after-briefing tracks %s", ty.skip, ty.heard, ty.label))
	default:
		parts = append(parts, fmt.Sprintf("played %d of %d after-briefing tracks %s to the end", ty.ends, ty.heard, ty.label))
	}
	switch ty.chose {
	case 0:
	case 1:
		parts = append(parts, "chosen after the briefing once")
	case 2:
		parts = append(parts, "chosen after the briefing twice")
	default:
		parts = append(parts, fmt.Sprintf("chosen after the briefing %d times", ty.chose))
	}
	return strings.Join(parts, "; ")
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
