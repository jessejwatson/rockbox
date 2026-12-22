// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// BSA-T09: preferences.json in plain words, for "What Quaver has learned"
// (the TUI) and `quaver briefing learned` (the CLI).

// How a news or music score reads.
const (
	Liked   = "liked"
	Neutral = "neutral"
	Skipped = "skipped"
)

// FeelingBand: a score this far from zero (either way) is liked or
// skipped; nearer, neutral.
const FeelingBand = 0.5

// The values the screen stores as the person's own (Manual): learning
// never changes them.
const (
	ManualLike    = 5.0
	ManualDislike = -5.0
	ManualNeutral = 0.0
)

// FeelingOf is how a value reads: liked, neutral or skipped.
func FeelingOf(v float64) string {
	switch {
	case v >= FeelingBand:
		return Liked
	case v <= -FeelingBand:
		return Skipped
	}
	return Neutral
}

// A ComfortKey is one of the comfort temperatures the briefing's
// clothing advice uses (briefing.Comfort's fields), in plain words.
type ComfortKey struct {
	Key   string
	Label string // "A jacket below"
	Unit  string // "°C", "%", ""
}

// ComfortKeys are the comfort section's keys, in the order shown.
var ComfortKeys = []ComfortKey{
	{"jacket_below_c", "A jacket below", "°C"},
	{"layers_swing_c", "Layers when the day swings by", "°C"},
	{"hot_at_c", "Hot from", "°C"},
	{"uv_high_at", "Sunscreen from UV index", ""},
	{"rain_pct", "Rain counts as likely from", "%"},
}

// ComfortKeyOf is key's ComfortKey (ok false for one not known here).
func ComfortKeyOf(key string) (ComfortKey, bool) {
	for _, c := range ComfortKeys {
		if c.Key == key {
			return c, true
		}
	}
	return ComfortKey{}, false
}

// Format is a comfort value with its unit: "14 °C", "40%", "6".
func (c ComfortKey) Format(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	switch c.Unit {
	case "":
		return s
	case "%":
		return s + "%"
	}
	return s + " " + c.Unit
}

// A View is what the lines are shown with, from the briefing's settings.
type View struct {
	// ComfortDefaults are the briefing's own comfort temperatures
	// (briefing.DefaultComfort), shown until one is learned or set.
	ComfortDefaults map[string]float64
	// FeedNames are the news feeds' titles in briefing.yaml, by URL.
	FeedNames map[string]string
}

// Name is a news or music key in plain words (Name with no feed names).
func Name(key string) string { return View{}.Name(key) }

// Name is a news or music key in plain words:
//   - news (BSA-T06): NewsKey.Label's words (NewsKeyLabel, BSA-T14),
//     with a feed named by its title in briefing.yaml, else its host:
//     "stories from ABC News", "crypto stories", "stories with “x” in the
//     headline";
//   - music (BSA-T08): "Big Thief (artist)", "… (album)", "… (genre)";
//   - another "kind:value" is "value (kind)", and a key without one
//     itself.
func (v View) Name(key string) string {
	kind, val, ok := strings.Cut(key, ":")
	if !ok || val == "" || kind == "" {
		return key
	}
	if kind == "feed" || kind == "cat" || kind == "word" {
		label, _ := NewsKeyLabel(key, feedName(val, v.FeedNames))
		return label
	}
	return val + " (" + kind + ")"
}

// feedName is a feed's title, else the host of its URL, else the URL.
func feedName(u string, names map[string]string) string {
	if n := strings.TrimSpace(names[u]); n != "" {
		return n
	}
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return strings.TrimPrefix(p.Hostname(), "www.")
	}
	return u
}

// A Line is one thing learned, as the screen and the CLI show it.
type Line struct {
	Section string // SectionNews, SectionComfort or SectionMusic
	Key     string
	Name    string  // in plain words
	Value   float64 // news and music: faded to now; comfort: the temperature
	Feeling string  // news and music: Liked, Neutral or Skipped
	Reason  string  // why, as the learner put it
	Manual  bool    // the person's own: learning leaves it
	Default bool    // comfort: not learned or set, the briefing's default
	Known   bool    // the key is in preferences.json
}

// Text is the line's value in words: "liked", "skipped (set by you)",
// "14 °C (the default)".
func (l Line) Text() string {
	var s string
	if l.Section == SectionComfort {
		c, _ := ComfortKeyOf(l.Key)
		s = c.Format(l.Value)
	} else {
		s = l.Feeling
		if l.Manual && l.Feeling == Skipped {
			s = "disliked" // the person's word for it, not a skip
		}
	}
	switch {
	case l.Manual:
		s += " (set by you)"
	case l.Default:
		s += " (the default)"
	}
	return s
}

// Lines is a section of p in plain words.
//   - news and music: every key, liked first (most liked first), then the
//     neutral, then the skipped (most skipped last);
//   - comfort: ComfortKeys in order, each learned, set, or else its value
//     in view.ComfortDefaults (left out with no default), then any other
//     keys.
func (p *Preferences) Lines(section string, now time.Time, view View) []Line {
	var scores Scores
	switch section {
	case SectionNews:
		scores = p.News
	case SectionMusic:
		scores = p.Music
	case SectionComfort:
		return p.comfortLines(view.ComfortDefaults)
	default:
		return nil
	}
	out := make([]Line, 0, len(scores))
	for key, sc := range scores {
		v := sc.Decayed(now)
		out = append(out, Line{Section: section, Key: key, Name: view.Name(key), Value: v, Feeling: FeelingOf(v),
			Reason: sc.Reason, Manual: sc.Manual, Known: true})
	}
	slices.SortFunc(out, func(a, b Line) int { return cmp.Or(cmp.Compare(b.Value, a.Value), strings.Compare(a.Key, b.Key)) })
	return out
}

func (p *Preferences) comfortLines(defaults map[string]float64) []Line {
	var out []Line
	seen := map[string]bool{}
	for _, c := range ComfortKeys {
		seen[c.Key] = true
		l := Line{Section: SectionComfort, Key: c.Key, Name: c.Label}
		if sc := p.Comfort[c.Key]; sc != nil {
			l.Value, l.Reason, l.Manual, l.Known = sc.Value, sc.Reason, sc.Manual, true
		} else if d, ok := defaults[c.Key]; ok {
			l.Value, l.Default = d, true
		} else {
			continue
		}
		out = append(out, l)
	}
	var rest []string
	for key := range p.Comfort {
		if !seen[key] {
			rest = append(rest, key)
		}
	}
	slices.Sort(rest)
	for _, key := range rest {
		sc := p.Comfort[key]
		out = append(out, Line{Section: SectionComfort, Key: key, Name: key, Value: sc.Value, Reason: sc.Reason,
			Manual: sc.Manual, Known: true})
	}
	return out
}

// SectionOf is a group's section from the name the CLI and the screen use
// ("clothing" for comfort, "seen" for seen_stories), for Reset.
func SectionOf(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case SectionNews:
		return SectionNews, nil
	case "clothing", SectionComfort:
		return SectionComfort, nil
	case SectionMusic:
		return SectionMusic, nil
	case "seen", SectionSeen:
		return SectionSeen, nil
	case SectionAll:
		return SectionAll, nil
	}
	return "", fmt.Errorf("%q: news, clothing, music or all", name)
}
