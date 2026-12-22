// SPDX-License-Identifier: GPL-2.0-or-later

// Package scrobble reads Rockbox play history and submits listened entries.
//
// The primary source is the core "play log" (/.rockbox/playback.log and its
// rotated playback_NNNN.log files, lines "<ts>:<elapsed_ms>:<length_ms>:<path>").
// An Audioscrobbler 1.1 /.scrobbler.log (lastfm_scrobbler plugin) is read too.
package scrobble

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"quaver/internal/device"
	"quaver/internal/sounds"
	"quaver/internal/subsonic"
)

// LogName is the Audioscrobbler log at the card root (lastfm_scrobbler, HOME_DIR "/").
const LogName = ".scrobbler.log"

// PlaybackLog is the core play log.
const PlaybackLog = ".rockbox/playback.log"

// Untagged is what the plugin writes as artist when metadata is missing.
const Untagged = "<Untagged>"

// Entry is one log line.
type Entry struct {
	Artist, Album, Title string
	TrackNum             string
	Length               int
	Rating               string // L or S
	Timestamp            int64
	MBID                 string
	Path                 string // card-relative, from the play log
}

// Log is a parsed log.
type Log struct {
	TZUTC   bool
	Entries []Entry
	Bad     int // unparseable lines
}

// Parse reads a scrobbler log.
func Parse(r io.Reader) Log {
	var l Log
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if strings.EqualFold(strings.TrimSpace(line), "#TZ/UTC") {
				l.TZUTC = true
			}
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 7 {
			l.Bad++
			continue
		}
		length, err1 := strconv.Atoi(strings.TrimSpace(f[4]))
		ts, err2 := strconv.ParseInt(strings.TrimSpace(f[6]), 10, 64)
		rating := strings.ToUpper(strings.TrimSpace(f[5]))
		if err1 != nil || err2 != nil || (rating != "L" && rating != "S") || strings.TrimSpace(f[2]) == "" {
			l.Bad++
			continue
		}
		e := Entry{Artist: f[0], Album: f[1], Title: f[2], TrackNum: f[3], Length: length, Rating: rating, Timestamp: ts}
		if len(f) > 7 {
			e.MBID = f[7]
		}
		l.Entries = append(l.Entries, e)
	}
	return l
}

// Listened applies the Last.fm rule: at least half the track or 4 minutes,
// and tracks shorter than 30 seconds are ignored.
func Listened(elapsedMS, lengthMS int64) bool {
	if lengthMS < 30000 {
		return false
	}
	return elapsedMS >= min(lengthMS/2, 240000)
}

// ParsePlayback reads the core play log. Its timestamps are local wall-clock.
func ParsePlayback(r io.Reader) Log {
	var l Log
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, ":", 4)
		if len(f) != 4 || f[3] == "" {
			l.Bad++
			continue
		}
		ts, e1 := strconv.ParseInt(f[0], 10, 64)
		el, e2 := strconv.ParseInt(f[1], 10, 64)
		ln, e3 := strconv.ParseInt(f[2], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil {
			l.Bad++
			continue
		}
		rating := "S"
		if Listened(el, ln) {
			rating = "L"
		}
		p := strings.TrimPrefix(strings.ReplaceAll(f[3], `\`, "/"), "/")
		l.Entries = append(l.Entries, Entry{Title: path.Base(p), Path: p, Length: int(ln / 1000), Rating: rating, Timestamp: ts})
	}
	return l
}

// Time converts an entry timestamp. ok is false if the device clock looks wrong.
func Time(ts int64, tzUTC bool, now time.Time) (time.Time, bool) {
	return timeIn(ts, tzUTC, now, time.Local)
}

// timeIn is Time with the computer's zone as loc. Without "#TZ/UTC" a
// stamp is the player's wall clock written as if it were UTC: its fields
// are that wall-clock time, read in loc as learn.ReadLog does (B1-T94).
// Taking loc's offset at the stamp read as UTC was an hour out within
// that offset of a daylight-saving change. A wall-clock time a change
// skips is moved past it; one it repeats is either of the two.
func timeIn(ts int64, tzUTC bool, now time.Time, loc *time.Location) (time.Time, bool) {
	t := time.Unix(ts, 0)
	if !tzUTC {
		w := t.UTC()
		t = time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), 0, loc)
	}
	if ts <= 0 || t.Year() < 2020 || t.After(now.Add(time.Hour)) {
		return time.Time{}, false
	}
	return t, true
}

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// Index matches log entries to song ids using state.json.
type Index struct {
	byTags map[string]string
	byFile map[string]string
	byPath map[string]string
	// podcast episodes on the card (B1-T40), by title and file name: their
	// plays are never scrobbled nor searched for on the server
	podTitle map[string]bool
	podFile  map[string]bool
	// sounds on the card (SFS-T02), by file name, and by title with the
	// artists it may have (none: any)
	soundFile  map[string]bool
	soundTitle map[string][]string
}

// PodcastDir is the card's podcast folder: nothing played from it is
// scrobbled (B1-T40).
const PodcastDir = "Podcasts"

// IsPodcast reports whether an entry is a podcast episode: played from
// /Podcasts (the play log), or (the Audioscrobbler log, which has no path)
// with the title or file name of an episode Quaver put there.
func (ix *Index) IsPodcast(e Entry) bool {
	if e.Path != "" {
		p := strings.ToLower(strings.TrimPrefix(e.Path, "/"))
		return strings.HasPrefix(p, strings.ToLower(PodcastDir)+"/")
	}
	if e.Artist == Untagged {
		return ix.podFile[norm(e.Title)]
	}
	return ix.podTitle[norm(e.Title)]
}

// SoundsDir is the card's folder of sleep and focus sounds: they aren't
// music, and nothing played from it is scrobbled (SFS-T02).
const SoundsDir = "Sounds"

// IsSound reports whether an entry is one of those: played from /Sounds
// (the play log), or (the Audioscrobbler log, which has no path) tagged as
// a sound Quaver put there. A song may have a noise's name, so a noise of
// Quaver's must have its artist too, and a song on the card is a song.
func (ix *Index) IsSound(e Entry) bool {
	if e.Path != "" {
		p := strings.ToLower(strings.TrimPrefix(e.Path, "/"))
		return strings.HasPrefix(p, strings.ToLower(SoundsDir)+"/")
	}
	if e.Artist == Untagged {
		return ix.soundFile[norm(e.Title)]
	}
	artists, ok := ix.soundTitle[norm(e.Title)]
	if !ok || len(artists) > 0 && !slices.Contains(artists, norm(e.Artist)) {
		return false
	}
	_, song := ix.byTags[norm(e.Artist)+"\x00"+norm(e.Album)+"\x00"+norm(e.Title)]
	return !song
}

// NewIndex builds an index from state.
func NewIndex(st *device.State) *Index {
	ix := &Index{byTags: map[string]string{}, byFile: map[string]string{}, byPath: map[string]string{},
		podTitle: map[string]bool{}, podFile: map[string]bool{},
		soundFile: map[string]bool{}, soundTitle: map[string][]string{}}
	for id, s := range st.Songs {
		ix.byTags[norm(s.Artist)+"\x00"+norm(s.Album)+"\x00"+norm(s.Title)] = id
		ix.byFile[norm(path.Base(s.Path))] = id
		ix.byPath[norm(s.Path)] = id
	}
	for _, e := range st.Podcasts {
		if e.Title != "" {
			ix.podTitle[norm(e.Title)] = true
		}
		ix.podFile[norm(path.Base(e.Path))] = true
	}
	for _, s := range st.Sounds {
		ix.soundFile[norm(path.Base(s.Path))] = true
		var artists []string
		if s.Credit == sounds.MadeByQuaver {
			artists = []string{norm(sounds.Artist), norm(sounds.OldArtist)} // plays from before the tag changed
		}
		ix.soundTitle[norm(s.Name)] = artists
	}
	return ix
}

// API is the subset of the client used here.
type API interface {
	Scrobble(ctx context.Context, id string, at time.Time) error
	Search(ctx context.Context, q string, n int) ([]subsonic.Song, error)
}

// Match finds a song id for an entry. A podcast episode never matches,
// and is never searched for on the server.
func (ix *Index) Match(ctx context.Context, api API, e Entry) string {
	if ix.IsPodcast(e) || ix.IsSound(e) {
		return ""
	}
	if e.Path != "" {
		return ix.byPath[norm(e.Path)]
	}
	if e.Artist == Untagged {
		return ix.byFile[norm(e.Title)]
	}
	if id := ix.byTags[norm(e.Artist)+"\x00"+norm(e.Album)+"\x00"+norm(e.Title)]; id != "" {
		return id
	}
	songs, err := api.Search(ctx, e.Artist+" "+e.Title, 20)
	if err != nil {
		return ""
	}
	for _, s := range songs {
		if norm(s.Title) == norm(e.Title) && norm(s.Artist) == norm(e.Artist) && (e.Album == "" || norm(s.Album) == norm(e.Album)) {
			return s.ID
		}
	}
	return ""
}

// Result summarises a submission. Podcasts are the plays of podcast
// episodes, left out (B1-T40), and Sounds those of sounds (SFS-T02).
type Result struct{ Submitted, Skipped, Unmatched, Bad, Podcasts, Sounds int }

type source struct {
	rel     string // card-relative file
	rotated bool   // a rotated play log: moved to the archive instead of truncated
	data    []byte
	log     Log
}

func sources(mount string) ([]source, error) {
	var rels []source
	rot, _ := filepath.Glob(filepath.Join(mount, ".rockbox", "playback_*.log"))
	sort.Strings(rot)
	for _, r := range rot {
		rels = append(rels, source{rel: filepath.ToSlash(filepath.Join(".rockbox", filepath.Base(r))), rotated: true})
	}
	rels = append(rels, source{rel: PlaybackLog}, source{rel: LogName})
	var out []source
	for _, src := range rels {
		b, err := os.ReadFile(filepath.Join(mount, filepath.FromSlash(src.rel)))
		if os.IsNotExist(err) || len(b) == 0 {
			continue
		}
		if err != nil {
			return nil, err
		}
		src.data = b
		if src.rel == LogName {
			src.log = Parse(strings.NewReader(string(b)))
		} else {
			src.log = ParsePlayback(strings.NewReader(string(b)))
		}
		out = append(out, src)
	}
	return out, nil
}

// Process submits the card's play logs, then archives them (rotated logs are
// moved, live logs are copied and truncated). If a submission fails the logs
// are left in place so a re-run retries them.
func Process(ctx context.Context, mount string, st *device.State, api API, log *slog.Logger, now time.Time, dryRun bool) (Result, error) {
	return ProcessResume(ctx, mount, st, api, log, now, dryRun, nil)
}

// ProcessResume is Process for an upload that may be interrupted (a sync
// paused or stopped) and redone: sent remembers the entries already
// submitted, so a redo doesn't submit them twice. A cancelled ctx leaves the
// play logs on the card (nothing counted as unmatched).
func ProcessResume(ctx context.Context, mount string, st *device.State, api API, log *slog.Logger, now time.Time, dryRun bool, sent map[string]bool) (Result, error) {
	if sent == nil {
		sent = map[string]bool{}
	}
	var res Result
	srcs, err := sources(mount)
	if err != nil || len(srcs) == 0 {
		return res, err
	}
	ix := NewIndex(st)
	for _, src := range srcs {
		res.Bad += src.log.Bad
		for i, e := range src.log.Entries {
			key := fmt.Sprintf("%s\x00%d\x00%d", src.rel, i, e.Timestamp)
			if sent[key] {
				continue // submitted before an interruption (counted then)
			}
			if ix.IsPodcast(e) { // never scrobbled, never searched for (B1-T40)
				res.Podcasts++
				continue
			}
			if ix.IsSound(e) { // nor are sleep and focus sounds (SFS-T02)
				res.Sounds++
				continue
			}
			if e.Rating != "L" {
				res.Skipped++
				continue
			}
			id := ix.Match(ctx, api, e)
			if ctx.Err() != nil {
				return res, ctx.Err() // keep the logs: a cancelled lookup isn't "no match"
			}
			if id == "" {
				res.Unmatched++
				log.Warn("scrobble: no match", "file", src.rel, "artist", e.Artist, "title", e.Title, "path", e.Path)
				continue
			}
			at, ok := Time(e.Timestamp, src.log.TZUTC, now)
			if !ok {
				log.Warn("scrobble: device clock looks wrong, submitting without timestamp", "title", e.Title, "ts", e.Timestamp)
			}
			if dryRun {
				res.Submitted++
				continue
			}
			if err := api.Scrobble(ctx, id, at); err != nil {
				return res, fmt.Errorf("scrobble %q: %w", e.Title, err)
			}
			sent[key] = true
			res.Submitted++
		}
	}
	if dryRun {
		return res, nil
	}
	arch := filepath.Join(mount, ".quaver", "scrobbles", "archive")
	if err := os.MkdirAll(arch, 0o755); err != nil {
		return res, err
	}
	stamp := now.UTC().Format("20060102T150405Z")
	for _, src := range srcs {
		dst := filepath.Join(arch, stamp+"-"+strings.TrimPrefix(path.Base(src.rel), "."))
		if err := os.WriteFile(dst, src.data, 0o644); err != nil {
			return res, err
		}
		p := filepath.Join(mount, filepath.FromSlash(src.rel))
		if src.rotated {
			err = os.Remove(p)
		} else {
			err = os.Truncate(p, 0)
		}
		if err != nil {
			return res, err
		}
	}
	return res, nil
}
