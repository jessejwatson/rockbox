// SPDX-License-Identifier: GPL-2.0-or-later

// Package scrobble parses Rockbox's Audioscrobbler 1.1 .scrobbler.log and
// submits listened entries to the server.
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
	"strconv"
	"strings"
	"time"

	"quaver/internal/device"
	"quaver/internal/subsonic"
)

// LogName is the log file at the card root (lastfm_scrobbler, HOME_DIR "/").
const LogName = ".scrobbler.log"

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

// Time converts an entry timestamp. ok is false if the device clock looks wrong.
func Time(ts int64, tzUTC bool, now time.Time) (time.Time, bool) {
	t := time.Unix(ts, 0)
	if !tzUTC { // local wall-clock seconds; shift by the computer's zone offset
		_, off := time.Unix(ts, 0).In(time.Local).Zone()
		t = t.Add(-time.Duration(off) * time.Second)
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
}

// NewIndex builds an index from state.
func NewIndex(st *device.State) *Index {
	ix := &Index{byTags: map[string]string{}, byFile: map[string]string{}}
	for id, s := range st.Songs {
		ix.byTags[norm(s.Artist)+"\x00"+norm(s.Album)+"\x00"+norm(s.Title)] = id
		ix.byFile[norm(path.Base(s.Path))] = id
	}
	return ix
}

// API is the subset of the client used here.
type API interface {
	Scrobble(ctx context.Context, id string, at time.Time) error
	Search(ctx context.Context, q string, n int) ([]subsonic.Song, error)
}

// Match finds a song id for an entry.
func (ix *Index) Match(ctx context.Context, api API, e Entry) string {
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

// Result summarises a submission.
type Result struct{ Submitted, Skipped, Unmatched, Bad int }

// Process submits the card's scrobble log, then archives and truncates it.
// If a submission fails the log is left in place so a re-run retries it.
func Process(ctx context.Context, mount string, st *device.State, api API, log *slog.Logger, now time.Time, dryRun bool) (Result, error) {
	var res Result
	p := filepath.Join(mount, LogName)
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) || len(b) == 0 {
		return res, nil
	}
	if err != nil {
		return res, err
	}
	l := Parse(strings.NewReader(string(b)))
	res.Bad = l.Bad
	ix := NewIndex(st)
	for _, e := range l.Entries {
		if e.Rating != "L" {
			res.Skipped++
			continue
		}
		id := ix.Match(ctx, api, e)
		if id == "" {
			res.Unmatched++
			log.Warn("scrobble: no match", "artist", e.Artist, "album", e.Album, "title", e.Title)
			continue
		}
		at, ok := Time(e.Timestamp, l.TZUTC, now)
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
		res.Submitted++
	}
	if dryRun {
		return res, nil
	}
	arch := filepath.Join(mount, ".quaver", "scrobbles", "archive")
	if err := os.MkdirAll(arch, 0o755); err != nil {
		return res, err
	}
	if err := os.WriteFile(filepath.Join(arch, now.UTC().Format("20060102T150405Z")+".log"), b, 0o644); err != nil {
		return res, err
	}
	return res, os.Truncate(p, 0)
}
