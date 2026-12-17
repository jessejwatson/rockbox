// SPDX-License-Identifier: GPL-2.0-or-later

package kids

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
)

// The files on the card, in /.quaver (KM-T01's contract).
const (
	CfgFile   = "kids.cfg"       // the settings, written by the companion
	EditsFile = "kids-edits.txt" // the player's edits, until a sync merges them
	StateFile = "kids.state"     // the player's state: on or off, used today
	// CfgVersion is kids.cfg's format: its first line is "quaver-kids 1".
	CfgVersion = 1
)

func cardPath(mount, name string) string { return filepath.Join(mount, ".quaver", name) }

// CfgPath is kids.cfg on the card at mount.
func CfgPath(mount string) string { return cardPath(mount, CfgFile) }

// EditsPath is kids-edits.txt on the card at mount.
func EditsPath(mount string) string { return cardPath(mount, EditsFile) }

// StatePath is kids.state on the card at mount.
func StatePath(mount string) string { return cardPath(mount, StateFile) }

// The player keeps up to MaxItems allowed items and MaxNames bytes of
// their names (KM-T01); kids.cfg has no more.
const (
	MaxItems = 1000
	MaxNames = 48 << 10
)

// Cfg is kids.cfg's contents (KM-T01): "quaver-kids 1", then a line per
// setting and per allowed item. Items not on the card (onCard; nil for
// all) are left out, not removed: they come back when a sync puts them on
// the card. left is how many were left out because the player keeps no
// more (MaxItems, MaxNames).
func (s *Settings) Cfg(onCard func(Item) bool) (b []byte, left int) {
	var w bytes.Buffer
	fmt.Fprintf(&w, "quaver-kids %d\n", CfgVersion)
	w.WriteString("# Kids Mode, written by quaver at each sync: change it with quaver kids\n")
	w.WriteString("# or in quaver's Kids Mode screen. Edits here are lost.\n")
	if p := s.PIN; p != nil && p.Valid() {
		fmt.Fprintf(&w, "pin %s %s\n", p.Salt, p.Hash)
	}
	if v := s.VolumeMax; v != nil {
		fmt.Fprintf(&w, "volume_max %d\n", *v)
	}
	if s.DailyMinutes > 0 {
		fmt.Fprintf(&w, "daily_minutes %d\n", s.DailyMinutes)
	}
	if bt := s.Bedtime; bt != nil {
		fmt.Fprintf(&w, "bedtime %s %s\n", bt.From, bt.To)
	}
	n, names := 0, 0
	for _, k := range Kinds {
		for _, it := range s.Allowed {
			if it.Kind != k || !it.Valid() || onCard != nil && !onCard(it) {
				continue
			}
			if n == MaxItems || names+len(it.Name)+1 > MaxNames {
				left++
				continue
			}
			n, names = n+1, names+len(it.Name)+1
			fmt.Fprintf(&w, "allow %s %s\n", it.Kind, it.Name)
		}
	}
	return w.Bytes(), left
}

// OnCard says an item is on the card, from what's there (Available).
func OnCard(avail []Item) func(Item) bool {
	there := map[string]bool{}
	for _, it := range avail {
		there[it.Key()] = true
	}
	return func(it Item) bool { return there[it.Key()] }
}

// Edit is one of the player's edits: an item added or removed, and when.
type Edit struct {
	At   time.Time
	Add  bool
	Item Item
}

// ParseEdits reads kids-edits.txt (KM-T01): a line an edit, appended by
// the player, in order,
//
//	<seconds> + allow <kind> <name>      allowed
//	<seconds> - allow <kind> <name>      taken out
//
// the seconds being the player's clock, which is local wall-clock time. A
// line of another kind is left out, as is one it can't read (cut short as
// the player was switched off): bad counts those.
func ParseEdits(r io.Reader) (edits []Edit, bad int, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 64<<10)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		e, ok := parseEdit(line)
		if !ok {
			bad++
			continue
		}
		edits = append(edits, e)
	}
	return edits, bad, sc.Err()
}

func parseEdit(line string) (Edit, bool) {
	f := strings.SplitN(line, " ", 5)
	if len(f) != 5 || f[2] != "allow" {
		return Edit{}, false
	}
	secs, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil || secs < 0 {
		return Edit{}, false
	}
	var e Edit
	switch f[1] {
	case "+":
		e.Add = true
	case "-":
	default:
		return Edit{}, false
	}
	k, err := ParseKind(f[3])
	if err != nil {
		return Edit{}, false
	}
	it, ok := Item{Kind: k, Name: f[4]}.Clean()
	if !ok {
		return Edit{}, false
	}
	e.Item = it
	// the player's seconds are the local time's: the same wall clock here
	t := time.Unix(secs, 0).UTC()
	e.At = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local)
	return e, true
}

// earliest is the first time a player's clock can say: before it, the
// clock wasn't set (a player with a flat clock battery says 1970 or 2000).
var earliest = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// ApplyEdits merges the player's edits into s, in their order: each one
// wins if it's later than the item's last change here (one before them).
// An edit from a player whose clock wasn't set, or is ahead of this
// computer's, counts as made at now (the sync). The same edits applied
// again change nothing. It reports whether s changed.
func (s *Settings) ApplyEdits(edits []Edit, now time.Time) bool {
	mine := map[string]bool{} // items these edits changed: the next one wins
	changed := false
	for _, e := range edits {
		it, at := e.Item, e.At
		if at.Before(earliest) || at.After(now) {
			at = now
		}
		it.At = stamp(at)
		if s.Allows(it.Kind, it.Name) == e.Add {
			continue // already so: the time it was made stays
		}
		if last := s.changedAt(it.Key()); !mine[it.Key()] && !last.IsZero() && !it.At.After(last) {
			continue // changed here since
		}
		if s.set(it.Kind, it.Name, e.Add, it.At) == nil {
			mine[it.Key()], changed = true, true
		}
	}
	return changed
}

// ReadEdits reads the card's kids-edits.txt; none if there isn't one.
func ReadEdits(mount string) ([]Edit, int, error) {
	f, err := os.Open(EditsPath(mount))
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	return ParseEdits(io.LimitReader(f, maxFileSize))
}

// MergeEdits merges the card's kids-edits.txt into kids.yaml, the caller
// holding config.Lock (cardsettings, so that they travel at once). The
// edits file stays: WriteCard removes it. It does nothing where Kids Mode
// isn't set up (see Sync), and reports whether kids.yaml changed.
func MergeEdits(mount string, log *slog.Logger) (bool, error) {
	if !There() {
		return false, nil
	}
	edits, bad, err := ReadEdits(mount)
	if err != nil || len(edits) == 0 {
		return false, err
	}
	if bad > 0 && log != nil {
		log.Warn("kids: lines of kids-edits.txt that couldn't be read were left out", "lines", bad)
	}
	s, err := Load()
	if err != nil {
		return false, err
	}
	if !s.ApplyEdits(edits, Now()) {
		return false, nil
	}
	return true, s.SaveLocked()
}

// Sync is Kids Mode's part of a sync to the card at mount: the player's
// edits are merged into the settings, kids.cfg is written (atomically)
// with the items in avail (what's on the card: Available), and only then is
// kids-edits.txt removed. A computer where Kids Mode isn't set up leaves
// the card's alone: another computer may have set it up there.
func Sync(mount string, avail []Item, log *slog.Logger) error {
	if !There() {
		return nil
	}
	unlock, err := config.Lock()
	if err != nil {
		return err
	}
	changed, err := MergeEdits(mount, log)
	unlock()
	if err != nil {
		return err
	}
	if changed {
		config.Saved() // the player's edits get their time, for the card
	}
	s, err := Load()
	if err != nil {
		return err
	}
	wrote, left, err := WriteCard(mount, s, avail)
	if err != nil {
		return err
	}
	if log != nil && (wrote || changed) {
		log.Info("kids: Kids Mode's settings written to the card", "allowed", len(s.Allowed), "player_edits", changed, "pin", s.PIN.String())
	}
	if log != nil && left > 0 {
		log.Warn("kids: more is allowed than the player keeps: some was left out", "left_out", left, "max_items", MaxItems)
	}
	return nil
}

// WriteCard writes kids.cfg to the card at mount if it isn't what's there,
// then removes kids-edits.txt, whose edits are in it now. left is how many
// items the player keeps no room for.
func WriteCard(mount string, s *Settings, avail []Item) (wrote bool, left int, err error) {
	b, left := s.Cfg(OnCard(avail))
	p := CfgPath(mount)
	if old, err := os.ReadFile(p); err != nil || !bytes.Equal(old, b) {
		if err := config.WriteAtomic(p, b, 0o644); err != nil {
			return false, left, fmt.Errorf("kids.cfg wasn't written: %w", err)
		}
		wrote = true
	}
	if err := os.Remove(EditsPath(mount)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return wrote, left, err
	}
	return wrote, left, nil
}

// State is the player's kids.state (KM-T01): the companion reads it, and
// never writes or deletes it (that turns Kids Mode off).
type State struct {
	On    bool
	Day   string        // YYYY-MM-DD, the player's
	Used  time.Duration // played on Day
	Extra int           // minutes the PIN added on Day
}

// ReadState reads the card's kids.state; nil if there's none, or it isn't
// one.
func ReadState(mount string) (*State, error) {
	b, err := os.ReadFile(StatePath(mount))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseState(b), nil
}

// ParseState reads kids.state's lines; unknown ones are left out. nil if
// it doesn't start "quaver-kids-state 1".
func ParseState(b []byte) *State {
	var st *State
	for l := range strings.Lines(string(b)) {
		name, v, _ := strings.Cut(strings.TrimSpace(l), " ")
		v = strings.TrimSpace(v)
		if st == nil {
			if name != "quaver-kids-state" || v != "1" {
				return nil
			}
			st = &State{}
			continue
		}
		switch name {
		case "on":
			st.On = v == "1"
		case "date":
			st.Day = v
		case "used":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				st.Used = time.Duration(n) * time.Second
			}
		case "extra":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				st.Extra = n
			}
		}
	}
	return st
}

// Available are the items on the card at mount a child could be allowed,
// for the TUI's pickers, the CLI and kids.cfg: its playlists, the albums
// and artists of the songs Quaver put there (from state.json), and its
// podcast shows. Sorted by kind, then label.
func Available(mount string) ([]Item, error) {
	st, err := device.LoadState(mount)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return AvailableFrom(mount, st)
}

// AvailableFrom is Available with the songs from st (a sync's own; nil for
// none).
func AvailableFrom(mount string, st *device.State) ([]Item, error) {
	if _, err := os.Stat(mount); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []Item
	add := func(k Kind, name string) {
		it, ok := Item{Kind: k, Name: name}.Clean()
		if ok && !seen[it.Key()] {
			seen[it.Key()] = true
			out = append(out, it)
		}
	}
	ents, _ := os.ReadDir(filepath.Join(mount, "Playlists"))
	for _, e := range ents {
		ext := strings.ToLower(path.Ext(e.Name()))
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && (ext == ".m3u8" || ext == ".m3u") {
			add(Playlist, "/Playlists/"+e.Name())
		}
	}
	if st != nil {
		for _, so := range st.Songs {
			artist := so.AlbumArtist
			if artist == "" {
				artist = so.Artist
			}
			if so.Album != "" && artist != "" {
				add(Album, AlbumName(artist, so.Album))
			}
			add(Artist, so.Artist)
			add(Artist, so.AlbumArtist)
		}
	}
	ents, _ = os.ReadDir(filepath.Join(mount, "Podcasts"))
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			add(Podcast, e.Name())
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		if a.Kind != b.Kind {
			return slices.Index(Kinds, a.Kind) - slices.Index(Kinds, b.Kind)
		}
		return strings.Compare(sortKey(a), sortKey(b))
	})
	return out, nil
}

// sortKey sorts an album by title, then artist.
func sortKey(it Item) string {
	if it.Kind == Album {
		artist, album := SplitAlbum(it.Name)
		return fold(album) + "\x00" + fold(artist)
	}
	return fold(it.Label())
}

// ErrNotFound is Match's error when nothing matches (its text is empty).
var ErrNotFound = errors.New("")

// Match finds an item by what someone typed among avail (what's on the
// card, or what's allowed): a playlist's name or path, an album's title
// or "artist/title", an artist's or show's name, ignoring case; whole, or
// part of it ("Abbey Road" for "Abbey Road (Remastered)", "wiggles"). One match
// is the item; none or several are an error that says which.
func Match(avail []Item, k Kind, typed string) (Item, error) {
	want := strings.ToLower(CleanName(typed))
	var exact, loose []Item
	for _, it := range avail {
		if it.Kind != k {
			continue
		}
		var names []string
		switch k {
		case Playlist:
			names = []string{it.Name, it.Label(), path.Base(it.Name)}
		case Album:
			artist, album := SplitAlbum(it.Name)
			names = []string{album, artist + "/" + album, artist + " / " + album, artist + " - " + album}
		default:
			names = []string{it.Name}
		}
		ex, lo := false, false
		for _, n := range names {
			n = strings.ToLower(n)
			ex = ex || n == want
			lo = lo || strings.Contains(n, want)
		}
		switch {
		case ex:
			exact = append(exact, it)
		case lo && want != "":
			loose = append(loose, it)
		}
	}
	m := exact
	if len(m) == 0 {
		m = loose
	}
	switch len(m) {
	case 0:
		return Item{}, fmt.Errorf("no %s %q found%w", k, typed, ErrNotFound)
	case 1:
		return m[0], nil
	}
	var names []string
	for _, it := range m {
		names = append(names, it.Label())
	}
	return Item{}, fmt.Errorf("%q is %d %ss: %s; say which", typed, len(m), k, strings.Join(names, "; "))
}
