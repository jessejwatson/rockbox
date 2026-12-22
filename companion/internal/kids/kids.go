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
	Playlist Kind = "playlist" // its path on the card: /Playlists/<name>.m3u8
	Album    Kind = "album"    // "<album artist>\t<album>", by the songs' tags
	Artist   Kind = "artist"   // the artist's name: a song's artist or album artist
	Podcast  Kind = "podcast"  // the show's folder in /Podcasts
	Sound    Kind = "sound"    // the name the player shows: its file's in /Sounds, without number and extension
	Mix      Kind = "mix"      // SM-T10: a saved Sound Mix's name, as in the card's /.quaver/mixes.cfg
)

// AllSounds is the Sound that stands for all of them, also those added
// later (SFS-T04): "allow sounds" in the card's files. No file can have
// the name: FAT has no "*".
const AllSounds = "*"

// AllMixes is the Mix that stands for all of them, also those saved later
// (SM-T10): "allow mixes" in the card's files. Unlike a sound's file, a
// mix could be named "*" on the player; here that name means all mixes.
const AllMixes = "*"

// All says the item stands for all of its kind: all sounds, or all mixes.
func (i Item) All() bool { return (i.Kind == Sound || i.Kind == Mix) && i.Name == "*" }

// Kinds are the kinds, in the order they're listed.
var Kinds = []Kind{Playlist, Album, Artist, Podcast, Sound, Mix}

// ParseKind reads a kind, also plural (albums, mixes) or in capitals.
func ParseKind(s string) (Kind, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, k := range Kinds {
		if s == string(k) || s == string(k)+"s" || k == Mix && s == "mixes" {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q isn't playlist, album, artist, podcast, sound or mix", s)
}

// Item is something a child may play, named as the player finds it
// (KM-T01): a playlist by its path on the card, an album by its album
// artist and title tags, an artist by name, a podcast by its show's folder,
// a sound by the name the player shows (several files may share it).
// An item can be allowed before it's on the card: the player gets it once
// it is.
type Item struct {
	Kind Kind   `yaml:"kind" json:"kind"`
	Name string `yaml:"name" json:"name"`
	// At is when it was allowed, or removed (in Removed): the later
	// change wins, on this computer, another or the player.
	At time.Time `yaml:"at" json:"-"`
}

// MaxName is the longest name, in bytes: the player reads lines of up to
// 600 bytes.
const MaxName = 500

// AlbumName is an album's name: its album artist (or, on songs without
// one, their artist) and title, a tab between.
func AlbumName(artist, album string) string { return CleanName(artist) + "\t" + CleanName(album) }

// SplitAlbum is an album's artist and title.
func SplitAlbum(name string) (artist, album string) {
	artist, album, _ = strings.Cut(name, "\t")
	return artist, album
}

// CleanName is a tag as the player compares it (KM-T01): a tab or a line
// end in it is a space, other control characters go, and the ends are
// trimmed.
func CleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < 0x20 || r == 0x7f:
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// fold is a name as the player compares it: A to Z in any case.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// Key identifies an item: its kind and name, ignoring A-Z's case.
func (i Item) Key() string { return string(i.Kind) + ":" + fold(i.Name) }

// Label is the item for people: a playlist's name without its folder and
// .m3u8, an album as "Hot Potato, The Wiggles".
func (i Item) Label() string {
	switch i.Kind {
	case Playlist:
		base := path.Base(i.Name)
		return strings.TrimSuffix(base, path.Ext(base))
	case Album:
		artist, album := SplitAlbum(i.Name)
		if artist == "" {
			return album
		}
		return album + ", " + artist
	case Sound:
		if i.Name == AllSounds {
			return "all sounds"
		}
	case Mix:
		if i.Name == AllMixes {
			return "all mixes"
		}
	}
	return i.Name
}

// Clean is the item with its name as the player compares it; ok is false
// if it isn't one (see Valid).
func (i Item) Clean() (Item, bool) {
	switch i.Kind {
	case Album:
		artist, album, ok := strings.Cut(i.Name, "\t")
		if !ok {
			return i, false
		}
		i.Name = AlbumName(artist, album)
	case Playlist:
		p := strings.ReplaceAll(CleanName(i.Name), `\`, "/")
		for _, part := range strings.Split(p, "/") {
			if part == ".." {
				return i, false
			}
		}
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		i.Name = path.Clean(p)
	default:
		i.Name = CleanName(i.Name)
	}
	return i, i.Valid()
}

// Valid says an item is one the player can find: a playlist an .m3u8 or
// .m3u path from the card's root, an album an artist and a title, a show's
// folder no path; each clean (CleanName) and at most MaxName bytes. The
// player checks too: a card can be edited by anyone.
func (i Item) Valid() bool {
	n := i.Name
	if n == "" || len(n) > MaxName {
		return false
	}
	clean := func(s string) bool { return s != "" && CleanName(s) == s }
	switch i.Kind {
	case Playlist:
		ext := strings.ToLower(path.Ext(n))
		return clean(n) && strings.HasPrefix(n, "/") && path.Clean(n) == n && !strings.Contains(n, "/../") &&
			(ext == ".m3u8" || ext == ".m3u")
	case Album:
		artist, album, ok := strings.Cut(n, "\t")
		return ok && clean(artist) && clean(album)
	case Artist:
		return clean(n)
	case Podcast, Sound:
		return clean(n) && !strings.ContainsAny(n, "/\\") && n != "." && n != ".."
	case Mix: // any name the player's keyboard types, "/" too
		return clean(n)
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
	// At is when it was set, here, on another computer or the player; zero
	// in a kids.yaml from before KM-T05 (the next exchange of the settings
	// with a card fills it in).
	At time.Time `yaml:"at,omitempty" json:"-"`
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
	MinVolume   = -74 // dB, the H2's range
	MaxVolume   = 0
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
				return fmt.Errorf("%s %q isn't a %s's name (%s)", it.Kind, it.Name, it.Kind, what(it.Kind))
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

// Find is the allowed item of kind named name (ignoring A-Z's case); ok
// is false if it isn't allowed.
func (s *Settings) Find(k Kind, name string) (Item, bool) {
	key := Item{Kind: k, Name: name}.Key()
	if it, ok := (Item{Kind: k, Name: name}).Clean(); ok {
		key = it.Key()
	}
	i := slices.IndexFunc(s.Allowed, func(it Item) bool { return it.Key() == key })
	if i < 0 {
		return Item{}, false
	}
	return s.Allowed[i], true
}

// Allows says a child may play the item.
func (s *Settings) Allows(k Kind, name string) bool { _, ok := s.Find(k, name); return ok }

// AllowsSound says a child may play the sound: it's allowed, or all are.
func (s *Settings) AllowsSound(name string) bool {
	return s.Allows(Sound, AllSounds) || s.Allows(Sound, name)
}

// AllowsMix says a child may play the mix: it's allowed, or all are
// (SM-T10). Its sounds needn't be.
func (s *Settings) AllowsMix(name string) bool {
	return s.Allows(Mix, AllMixes) || s.Allows(Mix, name)
}

// AllowsAll says a child may play the item, or all of its kind (sounds,
// mixes).
func (s *Settings) AllowsAll(k Kind, name string) bool {
	switch k {
	case Sound:
		return s.AllowsSound(name)
	case Mix:
		return s.AllowsMix(name)
	}
	return s.Allows(k, name)
}

// Allow lets a child play the item (see Item for its name). It's a change
// made now; one already allowed is no change.
func (s *Settings) Allow(k Kind, name string) error {
	if _, err := check(k, name); err != nil {
		return err
	}
	if s.Allows(k, name) {
		return nil
	}
	return s.set(k, name, true, Now())
}

// Remove takes the item out of what a child may play. It's a change made
// now; one that isn't allowed is no change.
func (s *Settings) Remove(k Kind, name string) error {
	if !s.Allows(k, name) {
		return nil
	}
	return s.set(k, name, false, Now())
}

func check(k Kind, name string) (Item, error) {
	it, ok := Item{Kind: k, Name: name}.Clean()
	if !ok {
		return it, fmt.Errorf("%q isn't a %s's name (%s)", name, k, what(k))
	}
	return it, nil
}

// set allows (on) or removes an item, as of at.
func (s *Settings) set(k Kind, name string, on bool, at time.Time) error {
	it, err := check(k, name)
	if err != nil {
		return err
	}
	it.At = stamp(at)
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

// Expire forgets removed items older than RemovedAge.
func (s *Settings) Expire(t time.Time) {
	s.Removed = slices.DeleteFunc(s.Removed, func(x Item) bool { return t.Sub(x.At) > RemovedAge })
}

func what(k Kind) string {
	switch k {
	case Playlist:
		return "its path on the card, /Playlists/NAME.m3u8"
	case Album:
		return "its album artist and title"
	case Artist:
		return "the artist's name"
	case Sound:
		return "the name the player shows"
	case Mix:
		return "the mix's name on the player"
	}
	return "the show's folder in /Podcasts"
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
	at := stamp(it.At)
	it, ok := it.Clean()
	if !ok {
		return false
	}
	it.At = at
	l := &s.Removed
	if on {
		l = &s.Allowed
	}
	if i := slices.IndexFunc(*l, func(x Item) bool { return x.Key() == it.Key() }); i >= 0 {
		if (*l)[i] == it {
			return false
		}
		(*l)[i] = it
		return true
	}
	return s.set(it.Kind, it.Name, on, it.At) == nil
}

// ChangedAt is when the item was last allowed or removed here; zero if
// never.
func (s *Settings) ChangedAt(k Kind, name string) time.Time {
	if it, ok := (Item{Kind: k, Name: name}).Clean(); ok {
		return s.changedAt(it.Key())
	}
	return time.Time{}
}
