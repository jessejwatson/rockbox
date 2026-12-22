// SPDX-License-Identifier: GPL-2.0-or-later

// Package learn is what the Daily Briefing learns from the player (BSA-T05):
// the briefing log the player writes (log.go), and the preferences it
// learns into, kept on the card (this file). The learning itself is the
// learners' (news BSA-T06, comfort BSA-T07, music BSA-T08), registered with
// Register and run once per sync by Run (run.go). docs/quaver/DESIGN.md,
// "Briefing: learning".
package learn

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"quaver/internal/config"
)

// PrefsPath is the preferences' file on the card. The card is the master
// copy (every computer that syncs the player learns into the same file).
const PrefsPath = ".quaver/preferences.json"

// Version is the file's format. A file with a newer one was written by a
// newer companion: Load refuses it (ErrNewer) so nothing here overwrites it.
const Version = 1

// HalfLife is how long a learned score takes to fade to half, when nothing
// bumps it again: a month, so what was liked last season counts for little.
const HalfLife = 30 * 24 * time.Hour

// The sections Reset takes.
const (
	SectionNews    = "news"
	SectionComfort = "comfort"
	SectionMusic   = "music"
	SectionSeen    = "seen_stories"
	SectionAll     = "all"
)

// ErrNewer: preferences.json is from a newer companion. Learning skips
// this sync rather than write over what it can't read.
var ErrNewer = errors.New("preferences.json is from a newer Quaver companion")

// A Score is one thing learned: a topic, a comfort temperature, a kind of
// music. Value is the learner's (a liking, in degrees, ...); N how many
// times it was learned from; Updated when; Reason the last why, for the
// TUI ("skipped 3 stories"). Manual: set by the person, which learning
// never changes.
type Score struct {
	Value   float64   `json:"value"`
	N       int       `json:"n"`
	Updated time.Time `json:"updated"`
	Reason  string    `json:"reason,omitempty"`
	Manual  bool      `json:"manual,omitempty"`
}

// Scores is a section's scores by key (a topic, "jacket_below_c", ...).
type Scores map[string]*Score

// Decayed is the score's value at now: halved for each HalfLife since it
// was updated. A manual value doesn't fade.
func (sc *Score) Decayed(now time.Time) float64 {
	if sc == nil {
		return 0
	}
	if sc.Manual || sc.Updated.IsZero() || !now.After(sc.Updated) {
		return sc.Value
	}
	return sc.Value * math.Pow(0.5, float64(now.Sub(sc.Updated))/float64(HalfLife))
}

// Get is the key's value at now (decayed), and whether it's known.
func (s Scores) Get(key string, now time.Time) (float64, bool) {
	sc, ok := s[key]
	if !ok || sc == nil {
		return 0, false
	}
	return sc.Decayed(now), true
}

// Bump learns delta for key: the old value decays to now, then delta is
// added. A manual score isn't touched (false).
func (s Scores) Bump(key string, delta float64, reason string, now time.Time) bool {
	sc := s[key]
	if sc == nil {
		sc = &Score{}
		s[key] = sc
	}
	if sc.Manual {
		return false
	}
	sc.Value = sc.Decayed(now) + delta
	sc.N++
	sc.Updated = now
	sc.Reason = reason
	return true
}

// Set learns key's value outright, for what doesn't fade towards zero (a
// comfort temperature). A manual score isn't touched (false).
func (s Scores) Set(key string, value float64, reason string, now time.Time) bool {
	sc := s[key]
	if sc == nil {
		sc = &Score{}
		s[key] = sc
	}
	if sc.Manual {
		return false
	}
	sc.Value = value
	sc.N++
	sc.Updated = now
	sc.Reason = reason
	return true
}

// Manual sets key as the person chose it: learning never changes it again
// until Unset or a Reset.
func (s Scores) Manual(key string, value float64, now time.Time) {
	s[key] = &Score{Value: value, Updated: now, Reason: "set by you", Manual: true}
}

// Unset forgets key, manual or learned.
func (s Scores) Unset(key string) { delete(s, key) }

// Preferences is preferences.json. Its sections are the learners': News
// (topics, BSA-T06), Comfort (temperatures such as "jacket_below_c" and
// "layers_swing_c", BSA-T07), Music (BSA-T08), and the stories already
// told (SeenStories, BSA-T06). Keys a newer companion added are kept as
// they were when this one saves.
type Preferences struct {
	Version     int
	News        Scores
	Comfort     Scores
	Music       Scores
	SeenStories []string

	other map[string]json.RawMessage // fields this version doesn't know
}

type section struct {
	Scores Scores `json:"scores"`
}

// New is empty preferences.
func New() *Preferences {
	return &Preferences{Version: Version, News: Scores{}, Comfort: Scores{}, Music: Scores{}}
}

// Reset forgets a section (SectionNews, ...), manual values too; SectionAll
// forgets everything this version knows.
func (p *Preferences) Reset(sec string) error {
	switch sec {
	case SectionNews:
		p.News = Scores{}
	case SectionComfort:
		p.Comfort = Scores{}
	case SectionMusic:
		p.Music = Scores{}
	case SectionSeen:
		p.SeenStories = nil
	case SectionAll:
		other := p.other
		*p = *New()
		p.other = other
	default:
		return fmt.Errorf("no preferences section %q", sec)
	}
	return nil
}

// MarshalJSON writes {version, news: {scores}, comfort: {...}, music:
// {scores}, seen_stories}, and any fields a newer companion added.
func (p *Preferences) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	for k, v := range p.other {
		m[k] = v
	}
	m["version"] = p.Version
	m["news"] = section{nonNil(p.News)}
	m["comfort"] = nonNil(p.Comfort)
	m["music"] = section{nonNil(p.Music)}
	seen := p.SeenStories
	if seen == nil {
		seen = []string{}
	}
	m["seen_stories"] = seen
	return json.Marshal(m)
}

// UnmarshalJSON reads what MarshalJSON writes.
func (p *Preferences) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	if m == nil {
		return errors.New("not an object")
	}
	*p = *New()
	p.Version = 0
	take := func(key string, into any) error {
		raw, ok := m[key]
		if !ok {
			return nil
		}
		delete(m, key)
		if err := json.Unmarshal(raw, into); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		return nil
	}
	var news, music section
	if err := errors.Join(take("version", &p.Version), take("news", &news),
		take("comfort", &p.Comfort), take("music", &music),
		take("seen_stories", &p.SeenStories)); err != nil {
		return err
	}
	if p.Version < 1 {
		return errors.New("no version")
	}
	p.News, p.Comfort, p.Music = nonNil(news.Scores), nonNil(p.Comfort), nonNil(music.Scores)
	for _, s := range []Scores{p.News, p.Comfort, p.Music} {
		for k, sc := range s {
			if sc == nil {
				delete(s, k)
			}
		}
	}
	if len(m) > 0 {
		p.other = m
	}
	return nil
}

func nonNil(s Scores) Scores {
	if s == nil {
		return Scores{}
	}
	return s
}

// Load reads the card's preferences. No file: empty ones. A damaged file
// is kept as preferences.json.bak (replacing an older one) and Load starts
// afresh, saying so in recovered (the caller logs it). A newer version:
// ErrNewer, and nothing is touched.
func Load(mount string) (p *Preferences, recovered error, err error) {
	path := filepath.Join(mount, PrefsPath)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return New(), nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	p = &Preferences{}
	perr := json.Unmarshal(b, p)
	if perr == nil && p.Version > Version {
		return nil, nil, fmt.Errorf("%w (version %d; this one reads %d)", ErrNewer, p.Version, Version)
	}
	if perr != nil {
		bak := path + ".bak"
		if err := config.RenameReplace(path, bak); err != nil {
			return nil, nil, fmt.Errorf("preferences.json is damaged (%v) and couldn't be put aside: %w", perr, err)
		}
		return New(), fmt.Errorf("preferences.json was damaged (%v): kept as %s, starting afresh", perr, filepath.Base(bak)), nil
	}
	p.Version = Version
	return p, nil, nil
}

// Save writes the preferences to the card, safely (a temporary file, then
// a rename: an unplugged card keeps the old file or the new one).
func (p *Preferences) Save(mount string) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteAtomic(filepath.Join(mount, PrefsPath), append(b, '\n'), 0o644)
}
