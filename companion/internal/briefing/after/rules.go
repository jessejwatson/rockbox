// SPDX-License-Identifier: GPL-2.0-or-later

package after

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"
)

// Song is a song on the card.
type Song struct {
	ID       string
	Path     string // on the card, from /
	Title    string
	Artist   string
	Album    string
	AlbumID  string
	Genre    string
	Year     int
	Disc     int
	Track    int
	Duration time.Duration
	// Played is when it was last played (zero: never, or unknown), Plays
	// how often (the server's history).
	Played time.Time
	Plays  int64
}

// Episode is a podcast episode on the card.
type Episode struct {
	Path      string
	Show      string
	Title     string
	Published time.Time
	Length    time.Duration // 0 until the player has read it
	Position  time.Duration // where the player left it
	Played    bool
}

// Playlist is a playlist on the card.
type Playlist struct {
	Name  string
	Paths []string
}

// Candidates are what's on the card after the sync: the only things a
// pick may use.
type Candidates struct {
	Songs     []Song
	Episodes  []Episode
	Playlists []Playlist
}

// Album is the card's songs of one album, in disc and track order.
type Album struct {
	ID       string
	Name     string
	Artist   string
	Genre    string
	Year     int
	Songs    []Song
	Duration time.Duration
	Played   time.Time // the latest of its songs'
	Plays    int64
}

// Albums groups the songs by album, in a stable order (artist, name).
func (c Candidates) Albums() []Album {
	idx := map[string]int{}
	var out []Album
	for _, s := range c.Songs {
		key := s.AlbumID
		if key == "" {
			key = s.Artist + "\x00" + s.Album
		}
		i, ok := idx[key]
		if !ok {
			i = len(out)
			idx[key] = i
			out = append(out, Album{ID: key, Name: s.Album, Artist: s.Artist, Genre: s.Genre, Year: s.Year})
		}
		a := &out[i]
		a.Songs = append(a.Songs, s)
		a.Duration += s.Duration
		a.Plays += s.Plays
		if s.Played.After(a.Played) {
			a.Played = s.Played
		}
		if a.Genre == "" {
			a.Genre = s.Genre
		}
	}
	for i := range out {
		slices.SortStableFunc(out[i].Songs, func(a, b Song) int {
			return cmp.Or(cmp.Compare(a.Disc, b.Disc), cmp.Compare(a.Track, b.Track), cmp.Compare(a.Path, b.Path))
		})
	}
	slices.SortStableFunc(out, func(a, b Album) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Artist), strings.ToLower(b.Artist)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out
}

// Unplayed are the episodes not played to the end, newest first. The
// briefing's own show is left out (show is its name).
func (c Candidates) Unplayed(show string) []Episode {
	var out []Episode
	for _, e := range c.Episodes {
		if !e.Played && e.Show != show {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b Episode) int { return b.Published.Compare(a.Published) })
	return out
}

// seasonal reports whether an album or song is Christmas music.
func seasonal(fields ...string) bool {
	for _, f := range fields {
		l := strings.ToLower(f)
		if strings.Contains(l, "christmas") || strings.Contains(l, "xmas") || strings.Contains(l, "noël") || strings.Contains(l, "holiday") {
			return true
		}
	}
	return false
}

// seed is a per-day number, so the rules vary the pick from day to day
// but give the same answer if a sync runs twice.
func seed(day time.Time, s string) uint64 {
	h := fnv.New64a()
	fmt.Fprint(h, day.Format("2006-01-02"), "\x00", s)
	return h.Sum64()
}

// RulePick is the pick without AI:
//   - music: the album played least recently (never played first; ties
//     differ by day), then more albums or songs to the length; Christmas
//     music only in December
//   - podcast: the newest unplayed episode (one, or several to the length
//     in minutes)
//   - playlist: the named playlist (cut to the length when one is given)
func RulePick(s Settings, c Candidates, now time.Time, briefingShow string) (Pick, error) {
	l, _ := ParseLength(s.Length)
	switch s.Mode {
	case ModeMusic:
		return ruleMusic(c, l, now), nil
	case ModePodcast:
		eps := c.Unplayed(briefingShow)
		if len(eps) == 0 {
			return Pick{}, nil
		}
		return episodePick(eps[:episodesFor(eps, l)], "rules"), nil
	case ModePlaylist:
		return playlistPick(s, c, l)
	}
	return Pick{}, nil
}

func ruleMusic(c Candidates, l Length, now time.Time) Pick {
	var albums []Album
	for _, a := range c.Albums() {
		if now.Month() != time.December && seasonal(a.Name, a.Genre) {
			continue
		}
		albums = append(albums, a)
	}
	if len(albums) == 0 {
		return Pick{}
	}
	slices.SortStableFunc(albums, func(a, b Album) int {
		return cmp.Or(a.Played.Compare(b.Played), cmp.Compare(seed(now, a.ID), seed(now, b.ID)))
	})
	if l.Songs > 0 {
		return songsPick(albums, l, now, "rules")
	}
	if l.Minutes > 0 {
		// Whole albums while they fit, the first one at least.
		var chosen []Album
		var total time.Duration
		for _, a := range albums {
			if len(chosen) > 0 && total+a.Duration > time.Duration(l.Minutes)*time.Minute+5*time.Minute {
				continue
			}
			chosen = append(chosen, a)
			total += a.Duration
			if total >= time.Duration(l.Minutes)*time.Minute {
				break
			}
		}
		return albumsPick(chosen, "rules")
	}
	n := max(l.Albums, 1)
	return albumsPick(albums[:min(n, len(albums))], "rules")
}

// songsPick: songs from the least recently played albums, shuffled by
// day, skipping songs played in the last week, to the length.
func songsPick(albums []Album, l Length, now time.Time, by string) Pick {
	var pool []Song
	for _, a := range albums {
		for _, s := range a.Songs {
			if !s.Played.IsZero() && now.Sub(s.Played) < 7*24*time.Hour {
				continue
			}
			pool = append(pool, s)
		}
	}
	slices.SortStableFunc(pool, func(a, b Song) int { return cmp.Compare(seed(now, a.ID+a.Path), seed(now, b.ID+b.Path)) })
	return songsTo(pool, l, by)
}

// songsTo takes songs in order to the length.
func songsTo(pool []Song, l Length, by string) Pick {
	var paths []string
	var total time.Duration
	for _, s := range pool {
		if l.Songs > 0 && len(paths) >= l.Songs {
			break
		}
		if l.Minutes > 0 && total >= time.Duration(l.Minutes)*time.Minute {
			break
		}
		paths = append(paths, s.Path)
		total += s.Duration
	}
	if len(paths) == 0 {
		return Pick{}
	}
	label := fmt.Sprintf("%d songs", len(paths))
	if total > 0 {
		label += fmt.Sprintf(", about %d minutes", int(total.Minutes()+0.5))
	}
	return Pick{Kind: KindMusic, Paths: paths, Label: label, By: by}
}

func albumsPick(albums []Album, by string) Pick {
	var p Pick
	var names []string
	for _, a := range albums {
		for _, s := range a.Songs {
			p.Paths = append(p.Paths, s.Path)
		}
		names = append(names, a.Name+" by "+a.Artist)
	}
	if len(p.Paths) == 0 {
		return Pick{}
	}
	p.Kind, p.By, p.Label = KindMusic, by, joinAnd(names)
	return p
}

// episodesFor is how many of eps fill the length: one, unless a length in
// minutes asks for more (an episode of unknown length counts as 30).
func episodesFor(eps []Episode, l Length) int {
	if l.Minutes == 0 {
		return 1
	}
	n, total := 0, time.Duration(0)
	for _, e := range eps {
		n++
		d := e.Length - e.Position
		if e.Length == 0 {
			d = 30 * time.Minute
		}
		total += d
		if total >= time.Duration(l.Minutes)*time.Minute {
			break
		}
	}
	return n
}

func episodePick(eps []Episode, by string) Pick {
	p := Pick{Kind: KindPodcast, By: by}
	var names []string
	for _, e := range eps {
		p.Paths = append(p.Paths, e.Path)
		names = append(names, fmt.Sprintf("%s (%s)", e.Title, e.Show))
	}
	p.Label = joinAnd(names)
	return p
}

func playlistPick(s Settings, c Candidates, l Length) (Pick, error) {
	want := strings.TrimSpace(s.Playlist)
	for _, pl := range c.Playlists {
		if !strings.EqualFold(pl.Name, want) {
			continue
		}
		paths := pl.Paths
		if s.Length != "" {
			byPath := map[string]Song{}
			for _, so := range c.Songs {
				byPath[so.Path] = so
			}
			var songs []Song
			for _, p := range paths {
				so, ok := byPath[p]
				if !ok {
					so = Song{Path: p}
				}
				songs = append(songs, so)
			}
			if l.Albums == 0 {
				pk := songsTo(songs, l, "rules")
				pk.Label = "the playlist " + pl.Name
				return pk, nil
			}
		}
		if len(paths) == 0 {
			return Pick{}, nil
		}
		return Pick{Kind: KindMusic, Paths: paths, Label: "the playlist " + pl.Name, By: "rules"}, nil
	}
	return Pick{}, fmt.Errorf("there's no playlist %q on the card", want)
}

func joinAnd(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}
