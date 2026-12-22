// SPDX-License-Identifier: GPL-2.0-or-later

package after

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/ai"
	"quaver/internal/briefing/learn"
)

// Context is what the model knows of the day: the facts (for the weather
// and the day) and the user.
type Context struct {
	Facts   briefing.Facts
	Profile briefing.Profile
	Now     time.Time
	// BriefingShow is the briefing's own show, never picked.
	BriefingShow string
}

// The most candidates the model is shown: enough to choose well, small
// enough for a 3B model's context on a CPU.
const (
	maxAlbums   = 200
	maxSongs    = 250
	maxEpisodes = 40
)

// Choose picks what plays after the briefing: with the model when prov is
// set and the settings allow it, else (or when its answer isn't usable)
// by the rules. It never returns a path that isn't in c.
func Choose(ctx context.Context, s Settings, c Candidates, in Context, prov ai.Provider, log *slog.Logger) (Pick, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if s.Mode == ModeNone || s.Mode == "" {
		return Pick{}, nil
	}
	if s.Mode == ModePlaylist || prov == nil || s.Pick == "rules" {
		return RulePick(s, c, in.Now, in.BriefingShow)
	}
	p, err := aiPick(ctx, s, c.wanted(in.Now), in, prov)
	if err == nil && !p.Empty() {
		log.Info("briefing: picked what plays after", "by", p.By, "pick", p.Label, "reason", p.Reason)
		return p, nil
	}
	if err == nil {
		err = errors.New("it picked nothing")
	}
	if ctx.Err() != nil {
		return Pick{}, ctx.Err()
	}
	log.Warn("briefing: the AI's pick for after the briefing wasn't usable; using the rules", "model", prov.Name(), "err", err)
	return RulePick(s, c, in.Now, in.BriefingShow)
}

// listing is the candidates as the model sees them, by short id.
type listing struct {
	lines  []string
	albums map[string]Album
	songs  map[string]Song
	eps    map[string]Episode
}

func ago(now, t time.Time) string {
	if t.IsZero() {
		return "never played"
	}
	d := now.Sub(t)
	switch {
	case d < 36*time.Hour:
		return "played in the last day"
	case d < 14*24*time.Hour:
		return fmt.Sprintf("last played %d days ago", int(d.Hours()/24+0.5))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("last played %d weeks ago", int(d.Hours()/24/7+0.5))
	}
	return fmt.Sprintf("last played %d months ago", int(d.Hours()/24/30+0.5))
}

// sample keeps at most n, preferring the least recently played and then a
// per-day spread of the rest, so a big library still gets a fair list.
func sample[T any](xs []T, n int, played func(T) time.Time, key func(T) string, now time.Time) []T {
	if len(xs) <= n {
		return xs
	}
	ys := slices.Clone(xs)
	slices.SortStableFunc(ys, func(a, b T) int { return played(a).Compare(played(b)) })
	keep := ys[:n*3/5]
	rest := slices.Clone(ys[n*3/5:])
	slices.SortStableFunc(rest, func(a, b T) int { return cmp.Compare(seed(now, key(a)), seed(now, key(b))) })
	return append(keep, rest[:n-len(keep)]...)
}

func listAlbums(c Candidates, now time.Time) listing {
	l := listing{albums: map[string]Album{}}
	albums := sample(c.Albums(), maxAlbums, func(a Album) time.Time { return a.Played }, func(a Album) string { return a.ID }, now)
	slices.SortStableFunc(albums, func(a, b Album) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Artist), strings.ToLower(b.Artist)), strings.Compare(a.Name, b.Name))
	})
	for i, a := range albums {
		id := fmt.Sprintf("a%d", i+1)
		l.albums[id] = a
		parts := []string{id, a.Artist + " — " + a.Name}
		if a.Year > 0 {
			parts = append(parts, fmt.Sprint(a.Year))
		}
		if a.Genre != "" {
			parts = append(parts, a.Genre)
		}
		desc := fmt.Sprintf("%d songs", len(a.Songs))
		if a.Duration > 0 {
			desc += fmt.Sprintf(", %d min", int(a.Duration.Minutes()+0.5))
		}
		parts = append(parts, desc, ago(now, a.Played))
		l.lines = append(l.lines, strings.Join(parts, " | "))
	}
	return l
}

func listSongs(c Candidates, now time.Time) listing {
	l := listing{songs: map[string]Song{}}
	songs := sample(c.Songs, maxSongs, func(s Song) time.Time { return s.Played }, func(s Song) string { return s.ID + s.Path }, now)
	for i, s := range songs {
		id := fmt.Sprintf("s%d", i+1)
		l.songs[id] = s
		parts := []string{id, s.Artist + " — " + s.Title, s.Album}
		if s.Genre != "" {
			parts = append(parts, s.Genre)
		}
		if s.Duration > 0 {
			parts = append(parts, fmt.Sprintf("%d:%02d", int(s.Duration.Minutes()), int(s.Duration.Seconds())%60))
		}
		parts = append(parts, ago(now, s.Played))
		l.lines = append(l.lines, strings.Join(parts, " | "))
	}
	return l
}

func listEpisodes(eps []Episode, now time.Time) listing {
	l := listing{eps: map[string]Episode{}}
	if len(eps) > maxEpisodes {
		eps = eps[:maxEpisodes]
	}
	for i, e := range eps {
		id := fmt.Sprintf("e%d", i+1)
		l.eps[id] = e
		parts := []string{id, e.Show + " — " + e.Title}
		if !e.Published.IsZero() {
			parts = append(parts, "published "+e.Published.Format("Mon 2 Jan"))
		}
		if e.Length > 0 {
			d := fmt.Sprintf("%d min", int(e.Length.Minutes()+0.5))
			if e.Position > time.Minute {
				d += fmt.Sprintf(", %d min in", int(e.Position.Minutes()))
			}
			parts = append(parts, d)
		}
		l.lines = append(l.lines, strings.Join(parts, " | "))
	}
	return l
}

const pickSystem = `You choose what plays on someone's music player straight after their spoken morning briefing. Choose only from the numbered list you're given, by id. Follow their rules exactly; they override everything else. Use About me and the day (weekday or weekend, the weather, what's on) to suit their mood and plans, but never pick something the rules exclude. Prefer variety: don't pick what they played in the last day unless the rules ask for it. Reply with JSON only: {"ids":["…"],"reason":"one short sentence"}, ids in the order to play them.`

var pickSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"ids":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"reason": map[string]any{"type": "string"},
	},
	"required":             []any{"ids", "reason"},
	"additionalProperties": false,
}

// dayContext is the day as the model sees it: the date, and the briefing's
// weather and calendar in a line or two.
func dayContext(in Context) string {
	now := in.Now
	var b strings.Builder
	fmt.Fprintf(&b, "Today: %s, %s.\n", now.Format("Monday 2 January"), partOfDay(now))
	for _, s := range in.Facts.Sections {
		if len(s.Items) == 0 {
			continue
		}
		switch s.Kind {
		case briefing.KindWeather:
			fmt.Fprintf(&b, "Weather: %s\n", s.Items[0].Text)
		case briefing.KindCalendar:
			var ev []string
			for _, it := range s.Items {
				ev = append(ev, it.Text)
			}
			fmt.Fprintf(&b, "Calendar: %s\n", strings.Join(ev, "; "))
		}
	}
	return b.String()
}

func partOfDay(t time.Time) string {
	switch h := t.Hour(); {
	case h < 12:
		return "morning"
	case h < 18:
		return "afternoon"
	}
	return "evening"
}

// wanted is c without the songs whose artist, album or genre the person
// marked not wanted (a manual score below zero), unless that's all of
// them: a manual mark wins over the model too.
func (c Candidates) wanted(now time.Time) Candidates {
	if len(c.Music) == 0 {
		return c
	}
	var keep []Song
	for _, so := range c.Songs {
		if c.liking(now, so.Artist, so.Album, so.Genre).Tier >= 0 {
			keep = append(keep, so)
		}
	}
	if len(keep) > 0 {
		c.Songs = keep
	}
	return c
}

// summaryKeys is how many liked and how many skipped keys the prompt names.
const summaryKeys = 5

// musicSummary is what the music after past briefings taught, for the
// model: the few most liked and most skipped artists, albums and genres
// ("" when nothing's been learned), and the variety rule.
func musicSummary(scores learn.Scores, now time.Time) string {
	type kv struct {
		key string
		v   float64
	}
	var all []kv
	for key, sc := range scores {
		v := sc.Decayed(now)
		if sc.Manual {
			v *= 100 // their own marks come first
		}
		if v > 0.25 || v < -0.25 {
			all = append(all, kv{key, v})
		}
	}
	if len(all) == 0 {
		return ""
	}
	slices.SortFunc(all, func(a, b kv) int { return cmp.Or(cmp.Compare(b.v, a.v), strings.Compare(a.key, b.key)) })
	var likes, skips []string
	for _, x := range all {
		if x.v > 0 && len(likes) < summaryKeys {
			likes = append(likes, learn.KeyName(x.key))
		}
	}
	for i := len(all) - 1; i >= 0; i-- {
		if x := all[i]; x.v < 0 && len(skips) < summaryKeys {
			skips = append(skips, learn.KeyName(x.key))
		}
	}
	var b strings.Builder
	if len(likes) > 0 {
		b.WriteString("Likes after the briefing: " + strings.Join(likes, ", ") + "\n")
	}
	if len(skips) > 0 {
		b.WriteString("Tends to skip after the briefing: " + strings.Join(skips, ", ") + "\n")
	}
	b.WriteString("Lean towards what they like, but keep some variety: about one pick in five should be something not named here.\n")
	return b.String()
}

func aiPick(ctx context.Context, s Settings, c Candidates, in Context, prov ai.Provider) (Pick, error) {
	l, _ := ParseLength(s.Length)
	var list listing
	var what string
	switch {
	case s.Mode == ModePodcast:
		eps := c.Unplayed(in.BriefingShow)
		if len(eps) == 0 {
			return Pick{}, nil
		}
		list = listEpisodes(eps, in.Now)
		n := "one episode"
		if l.Minutes > 0 {
			n = fmt.Sprintf("episodes for about %d minutes", l.Minutes)
		}
		what = "Pick " + n + " to play. Unfinished episodes resume where they were left."
	case l.Songs > 0 || (l.Minutes > 0 && len(c.Albums()) < 3):
		list = listSongs(c, in.Now)
		what = fmt.Sprintf("Pick %s of songs, in the order to play them.", l)
	default:
		list = listAlbums(c, in.Now)
		n := max(l.Albums, 1)
		what = fmt.Sprintf("Pick %d album(s) to play in full.", n)
		if l.Minutes > 0 {
			what = fmt.Sprintf("Pick albums to play in full, about %d minutes in all (one is fine if it's close).", l.Minutes)
		}
	}
	if len(list.lines) == 0 {
		return Pick{}, nil
	}
	var u strings.Builder
	u.WriteString(what + "\n\n")
	if r := strings.TrimSpace(s.Rules); r != "" {
		u.WriteString("Their rules: " + r + "\n")
	}
	if a := strings.TrimSpace(in.Profile.About); a != "" {
		u.WriteString("About me: " + a + "\n")
	}
	if s.Mode == ModeMusic {
		u.WriteString(musicSummary(c.Music, in.Now))
	}
	u.WriteString(dayContext(in))
	u.WriteString("\nThe list (id | what | details):\n" + strings.Join(list.lines, "\n"))

	res, err := prov.Generate(ctx, ai.Request{System: pickSystem, User: u.String(), Schema: pickSchema, MaxTokens: 400})
	if err != nil {
		return Pick{}, err
	}
	var r struct {
		IDs    []string `json:"ids"`
		Reason string   `json:"reason"`
	}
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(res.Text), "```json"), "```"), "```"))
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		return Pick{}, fmt.Errorf("the reply isn't the JSON asked for: %w", err)
	}
	p, err := validate(r.IDs, list, l)
	if err != nil {
		return Pick{}, err
	}
	p.By, p.Reason = "ai:"+prov.Name(), strings.TrimSpace(r.Reason)
	return p, nil
}

// validate keeps the ids that are in the list, each once, and cuts the
// pick to the length. Ids not in the list are an error only if none is
// left.
func validate(ids []string, list listing, l Length) (Pick, error) {
	seen := map[string]bool{}
	var albums []Album
	var songs []Song
	var eps []Episode
	var unknown []string
	for _, raw := range ids {
		id := strings.ToLower(strings.TrimSpace(raw))
		if seen[id] {
			continue
		}
		seen[id] = true
		if a, ok := list.albums[id]; ok {
			albums = append(albums, a)
		} else if s, ok := list.songs[id]; ok {
			songs = append(songs, s)
		} else if e, ok := list.eps[id]; ok {
			eps = append(eps, e)
		} else {
			unknown = append(unknown, raw)
		}
	}
	switch {
	case len(albums) > 0:
		if l.Minutes > 0 {
			n, total := 0, time.Duration(0)
			for _, a := range albums {
				n++
				total += a.Duration
				if total >= time.Duration(l.Minutes)*time.Minute {
					break
				}
			}
			albums = albums[:n]
		} else {
			albums = albums[:min(max(l.Albums, 1), len(albums))]
		}
		return albumsPick(albums, ""), nil
	case len(songs) > 0:
		if l.Songs == 0 && l.Minutes == 0 {
			l.Songs = len(songs)
		}
		return songsTo(songs, l, ""), nil
	case len(eps) > 0:
		return episodePick(eps[:min(episodesFor(eps, l), len(eps))], ""), nil
	}
	if len(unknown) > 0 {
		return Pick{}, fmt.Errorf("none of its ids are in the list (%s)", strings.Join(unknown, ", "))
	}
	return Pick{}, errors.New("it picked nothing")
}
