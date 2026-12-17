// SPDX-License-Identifier: GPL-2.0-or-later

// Package kids is Kids Mode's settings on the computer (KM-T03): what a
// child may play, the volume cap, the daily limit, bedtime and the PIN's
// hash. They're in kids.yaml in the config folder, travel between
// computers on the card like the other settings (internal/cardsettings),
// and are written to the card at each sync as /.quaver/kids.cfg, which the
// player reads (KM-T01). The player's own edits ("Add to Kids Mode") come
// back in /.quaver/kids-edits.txt and are merged in, the later change of
// each item winning.
//
//   - kids.go: the settings, and editing them (the API the TUI uses)
//   - pin.go: the PIN's hash; the PIN itself is never kept
//   - card.go: kids.cfg, kids-edits.txt and kids.state on the card
package kids

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/config"
)

// Kind is a kind of allowed item.
type Kind string

const (
	Playlist Kind = "playlist" // /Playlists/<name>.m3u8
	Album    Kind = "album"    // /Music/<artist>/<album>
	Artist   Kind = "artist"   // /Music/<artist>
	Podcast  Kind = "podcast"  // /Podcasts/<show>
)

// Kinds are the kinds, in the order they're listed.
var Kinds = []Kind{Playlist, Album, Artist, Podcast}

// ParseKind reads a kind, also plural (albums) or in capitals.
func ParseKind(s string) (Kind, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, k := range Kinds {
		if s == string(k) || s == string(k)+"s" {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q isn't playlist, album, artist or podcast", s)
}

// Item is something a child may play: a folder (or, for a playlist, a
// file) on the card, by its path from the card's root.
type Item struct {
	Kind Kind   `yaml:"kind" json:"kind"`
	Path string `yaml:"path" json:"path"`
	// At is when it was allowed, or removed (in Removed): the later
	// change wins, on this computer, another or the player.
	At time.Time `yaml:"at" json:"-"`
}

// Key identifies an item: its kind and path.
func (i Item) Key() string { return string(i.Kind) + ":" + i.Path }

// Name is the item for people: the playlist's, album's, artist's or show's
// name ("Abbey Road (1969), The Beatles" for an album).
func (i Item) Name() string {
	base := path.Base(i.Path)
	switch i.Kind {
	case Playlist:
		return strings.TrimSuffix(base, path.Ext(base))
	case Album:
		return base + ", " + path.Base(path.Dir(i.Path))
	}
	return base
}

// CleanPath is p as an item's path: from the root, with "/" between
// folders, and no "." or ".." parts. ok is false if it's none (empty, or
// the root).
func CleanPath(p string) (string, bool) {
	p = strings.TrimSpace(strings.ReplaceAll(p, `\`, "/"))
	if p == "" || strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", false // a line of its own in kids.cfg
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return "", false
		}
	}
	p = path.Clean("/" + p)
	return p, p != "/"
}

// Valid says an item's path is where its kind is on the card. The player
// checks this too: a card can be edited by anyone.
func (i Item) Valid() bool {
	p, ok := CleanPath(i.Path)
	if !ok || p != i.Path {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	switch i.Kind {
	case Playlist:
		ext := strings.ToLower(path.Ext(p))
		return len(parts) == 2 && strings.EqualFold(parts[0], "Playlists") && (ext == ".m3u8" || ext == ".m3u")
	case Album:
		return len(parts) == 3 && strings.EqualFold(parts[0], "Music")
	case Artist:
		return len(parts) == 2 && strings.EqualFold(parts[0], "Music")
	case Podcast:
		return len(parts) == 2 && strings.EqualFold(parts[0], "Podcasts")
	}
	return false
}

// Bedtime is when the player plays nothing in Kids Mode: from From to To
// ("19:30" to "06:30", over midnight when To is earlier).
type Bedtime struct {
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to" json:"to"`
}

func (b Bedtime) String() string { return b.From + "-" + b.To }

// PIN is the PIN's salt and hash (see pin.go), never the PIN.
type PIN struct {
	Salt string `yaml:"salt" json:"salt"`
	Hash string `yaml:"hash" json:"hash"`
}

// Settings are Kids Mode's settings. The zero value is a Kids Mode with
// nothing allowed, no limits and no PIN.
type Settings struct {
	// Allowed are what a child may play, in the order they were added.
	Allowed []Item `yaml:"allowed,omitempty"`
	// Removed are the items taken out, with when: a player's older add
	// doesn't bring one back. Forgotten after RemovedAge.
	Removed []Item `yaml:"removed,omitempty"`
	// VolumeMax is the loudest the player goes, in dB; nil for no cap.
	VolumeMax *int `yaml:"volume_max,omitempty"`
	// DailyMinutes is how long a child may listen a day; 0 for no limit.
	DailyMinutes int `yaml:"daily_minutes,omitempty"`
	// Bedtime is when nothing plays; nil for none.
	Bedtime *Bedtime `yaml:"bedtime,omitempty"`
	// PIN leaves Kids Mode on the player; nil for none set yet.
	PIN *PIN `yaml:"pin,omitempty"`
}

// The limits' ranges.
const (
	MinVolume   = -80 // dB
	MaxVolume   = 6
	MaxMinutes  = 24 * 60
	RemovedAge  = 90 * 24 * time.Hour // as cardsettings.TombstoneAge
	maxFileSize = 1 << 20
)

// Path is kids.yaml.
func Path() string { return filepath.Join(config.Dir(), "kids.yaml") }

// There says Kids Mode has been set up on this computer (kids.yaml exists).
func There() bool {
	fi, err := os.Stat(Path())
	return err == nil && fi.Size() > 0
}

// Load reads kids.yaml; the zero Settings if there's none.
func Load() (*Settings, error) {
	b, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return &Settings{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Parse reads kids.yaml's contents.
func Parse(b []byte) (*Settings, error) {
	s := &Settings{}
	if err := yaml.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("kids.yaml: %w", err)
	}
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("kids.yaml: %w", err)
	}
	return s, nil
}

// Bytes is kids.yaml's contents.
func (s *Settings) Bytes() ([]byte, error) {
	return yaml.Marshal(s)
}

// Validate checks the settings are ones the player can use.
func (s *Settings) Validate() error {
	for _, l := range [][]Item{s.Allowed, s.Removed} {
		for _, it := range l {
			if !it.Valid() {
				return fmt.Errorf("%s %q isn't a %s's place on the card", it.Kind, it.Path, it.Kind)
			}
		}
	}
	if v := s.VolumeMax; v != nil && (*v < MinVolume || *v > MaxVolume) {
		return fmt.Errorf("volume_max %d dB isn't between %d and %d", *v, MinVolume, MaxVolume)
	}
	if s.DailyMinutes < 0 || s.DailyMinutes > MaxMinutes {
		return fmt.Errorf("daily_minutes %d isn't between 0 (no limit) and %d", s.DailyMinutes, MaxMinutes)
	}
	if b := s.Bedtime; b != nil {
		if _, err := parseClock(b.From); err != nil {
			return fmt.Errorf("bedtime: %w", err)
		}
		if _, err := parseClock(b.To); err != nil {
			return fmt.Errorf("bedtime: %w", err)
		}
		if b.From == b.To {
			return errors.New("bedtime starts and ends at the same time")
		}
	}
	if p := s.PIN; p != nil && !p.Valid() {
		return errors.New("the PIN's hash is damaged: set the PIN again (quaver kids pin set)")
	}
	return nil
}

// Save writes kids.yaml, under the config folder's lock, and gives the
// changes their time for the card. Most callers want Update.
func (s *Settings) Save() error {
	unlock, err := config.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.SaveLocked(); err != nil {
		return err
	}
	if config.OnSave != nil {
		config.OnSave()
	}
	return nil
}

// SaveLocked is Save for a caller that holds config.Lock (cardsettings);
// it doesn't call config.OnSave.
func (s *Settings) SaveLocked() error {
	if err := s.Validate(); err != nil {
		return err
	}
	b, err := s.Bytes()
	if err != nil {
		return err
	}
	// only its owner reads it: the PIN's hash can be guessed from
	return config.WriteAtomic(Path(), b, 0o600)
}

// Update loads kids.yaml, changes it with fn and saves it, all under the
// config folder's lock, so the TUI, the CLI and a sync don't undo each
// other's changes. Nothing is written if fn fails or changes nothing.
func Update(fn func(*Settings) error) error {
	unlock, err := config.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	s, err := Load()
	if err != nil {
		return err
	}
	was, _ := s.Bytes()
	if err := fn(s); err != nil {
		return err
	}
	if now, _ := s.Bytes(); string(now) == string(was) {
		return nil
	}
	if err := s.SaveLocked(); err != nil {
		return err
	}
	if config.OnSave != nil {
		config.OnSave()
	}
	return nil
}

// Now is the time a change is made; tests set it.
var Now = time.Now

func stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Millisecond) }

// Find is the allowed item of kind at p; ok is false if it isn't allowed.
func (s *Settings) Find(k Kind, p string) (Item, bool) {
	i := slices.IndexFunc(s.Allowed, func(it Item) bool { return it.Kind == k && it.Path == p })
	if i < 0 {
		return Item{}, false
	}
	return s.Allowed[i], true
}

// Allows says a child may play the item.
func (s *Settings) Allows(k Kind, p string) bool { _, ok := s.Find(k, p); return ok }

// Allow lets a child play the item at p (a path on the card: see
// CleanPath). It's a change made now.
func (s *Settings) Allow(k Kind, p string) error { return s.set(k, p, true, Now()) }

// Remove takes the item out of what a child may play. It's a change made
// now; one that isn't there is no change.
func (s *Settings) Remove(k Kind, p string) error {
	cp, _ := CleanPath(p)
	if !s.Allows(k, cp) {
		return nil
	}
	return s.set(k, cp, false, Now())
}

// set allows (on) or removes an item, as of at.
func (s *Settings) set(k Kind, p string, on bool, at time.Time) error {
	cp, ok := CleanPath(p)
	it := Item{Kind: k, Path: cp, At: stamp(at)}
	if !ok || !it.Valid() {
		return fmt.Errorf("%q isn't a %s on the card (%s)", p, k, where(k))
	}
	s.Allowed = slices.DeleteFunc(s.Allowed, func(x Item) bool { return x.Key() == it.Key() })
	s.Removed = slices.DeleteFunc(s.Removed, func(x Item) bool { return x.Key() == it.Key() })
	if on {
		s.Allowed = append(s.Allowed, it)
	} else {
		s.Removed = append(s.Removed, it)
	}
	return nil
}

// changedAt is when the item was last allowed or removed; zero if never.
func (s *Settings) changedAt(key string) time.Time {
	for _, l := range [][]Item{s.Allowed, s.Removed} {
		if i := slices.IndexFunc(l, func(x Item) bool { return x.Key() == key }); i >= 0 {
			return l[i].At
		}
	}
	return time.Time{}
}

// Put allows (on) or removes an item as of at, if that's later than its
// last change. cardsettings uses it for another computer's change.
func (s *Settings) Put(it Item, on bool) bool {
	if at := s.changedAt(it.Key()); !at.IsZero() && !it.At.After(at) {
		return false
	}
	return s.set(it.Kind, it.Path, on, it.At) == nil
}

// Expire forgets removed items older than RemovedAge.
func (s *Settings) Expire(t time.Time) {
	s.Removed = slices.DeleteFunc(s.Removed, func(x Item) bool { return t.Sub(x.At) > RemovedAge })
}

func where(k Kind) string {
	switch k {
	case Playlist:
		return "/Playlists/<name>.m3u8"
	case Album:
		return "/Music/<artist>/<album>"
	case Artist:
		return "/Music/<artist>"
	}
	return "/Podcasts/<show>"
}

// ParseVolume reads a volume cap: "-20", "-20dB" or "off" (nil).
func ParseVolume(s string) (*int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "off" || s == "none" || s == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(s, "db")))
	if err != nil {
		return nil, fmt.Errorf("%q isn't a volume in dB (-20) or off", s)
	}
	if n < MinVolume || n > MaxVolume {
		return nil, fmt.Errorf("%d dB isn't between %d and %d", n, MinVolume, MaxVolume)
	}
	return &n, nil
}

// ParseMinutes reads a daily limit: "60", "90m", "1h30m" or "off" (0).
func ParseMinutes(s string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "off" || s == "none" || s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		d, derr := time.ParseDuration(s)
		if derr != nil || d%time.Minute != 0 {
			return 0, fmt.Errorf("%q isn't minutes (60, 1h30m) or off", s)
		}
		n = int(d / time.Minute)
	}
	if n <= 0 || n > MaxMinutes {
		return 0, fmt.Errorf("%d minutes isn't between 1 and %d", n, MaxMinutes)
	}
	return n, nil
}

// ParseBedtime reads a bedtime: "19:30 06:30", "19:30-06:30" or "off" (nil).
func ParseBedtime(s string) (*Bedtime, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "off" || s == "none" || s == "" {
		return nil, nil
	}
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '-' || r == ',' })
	if len(f) == 3 && f[1] == "to" {
		f = []string{f[0], f[2]}
	}
	if len(f) != 2 {
		return nil, fmt.Errorf("%q isn't a bedtime: from and to (19:30 06:30), or off", s)
	}
	var b Bedtime
	for i, p := range []*string{&b.From, &b.To} {
		t, err := parseClock(f[i])
		if err != nil {
			return nil, err
		}
		*p = t
	}
	if b.From == b.To {
		return nil, errors.New("bedtime starts and ends at the same time")
	}
	return &b, nil
}

// parseClock reads HH:MM (or H:MM) as HH:MM.
func parseClock(s string) (string, error) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if !ok || err1 != nil || err2 != nil || len(m) != 2 || len(h) > 2 || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return "", fmt.Errorf("%q isn't a time of day (HH:MM)", s)
	}
	return fmt.Sprintf("%02d:%02d", hh, mm), nil
}

// Adopt makes the item allowed (on) or removed as of it.At, whatever its
// last change here: cardsettings uses it for the change that won among
// the computers and the card. It reports whether s changed; an item
// already so keeps its place in the list.
func (s *Settings) Adopt(it Item, on bool) bool {
	it.At = stamp(it.At)
	if !it.Valid() {
		return false
	}
	l := &s.Removed
	if on {
		l = &s.Allowed
	}
	if i := slices.IndexFunc(*l, func(x Item) bool { return x.Key() == it.Key() }); i >= 0 {
		if (*l)[i].At.Equal(it.At) {
			return false
		}
		(*l)[i].At = it.At
		return true
	}
	return s.set(it.Kind, it.Path, on, it.At) == nil
}

// ChangedAt is when the item was last allowed or removed here; zero if
// never.
func (s *Settings) ChangedAt(k Kind, p string) time.Time {
	return s.changedAt(Item{Kind: k, Path: p}.Key())
}
