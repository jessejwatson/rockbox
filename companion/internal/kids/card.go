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
)

// The files on the card, in /.quaver (KM-T01's contract).
const (
	CfgFile   = "kids.cfg"       // the settings, written by the companion
	EditsFile = "kids-edits.txt" // the player's edits, until a sync merges them
	StateFile = "kids.state"     // the player's state: on or off, used today
	// CfgVersion is kids.cfg's format.
	CfgVersion = 1
)

func cardPath(mount, name string) string { return filepath.Join(mount, ".quaver", name) }

// CfgPath is kids.cfg on the card at mount.
func CfgPath(mount string) string { return cardPath(mount, CfgFile) }

// EditsPath is kids-edits.txt on the card at mount.
func EditsPath(mount string) string { return cardPath(mount, EditsFile) }

// StatePath is kids.state on the card at mount.
func StatePath(mount string) string { return cardPath(mount, StateFile) }

// Cfg is kids.cfg's contents: "name: value" lines, as the player's
// settings_parseline reads them. Items missing from the card (onCard says
// whether one is there; nil for all) are left out, not removed: they come
// back when a sync puts them on the card again.
func (s *Settings) Cfg(onCard func(Item) bool) []byte {
	var b bytes.Buffer
	b.WriteString("# Kids Mode, written by quaver at each sync: change it with quaver kids\n")
	b.WriteString("# or in quaver's Kids Mode screen. Edits here are lost.\n")
	fmt.Fprintf(&b, "version: %d\n", CfgVersion)
	if p := s.PIN; p != nil && p.Valid() {
		fmt.Fprintf(&b, "pin_salt: %s\npin_hash: %s\n", p.Salt, p.Hash)
	}
	if v := s.VolumeMax; v != nil {
		fmt.Fprintf(&b, "volume_max: %d\n", *v)
	}
	if s.DailyMinutes > 0 {
		fmt.Fprintf(&b, "daily_minutes: %d\n", s.DailyMinutes)
	}
	if bt := s.Bedtime; bt != nil {
		fmt.Fprintf(&b, "bedtime: %s\n", bt)
	}
	for _, k := range Kinds {
		for _, it := range s.Allowed {
			if it.Kind != k || !it.Valid() || strings.ContainsAny(it.Path, "\r\n") || onCard != nil && !onCard(it) {
				continue
			}
			fmt.Fprintf(&b, "%s: %s\n", it.Kind, it.Path)
		}
	}
	return b.Bytes()
}

// OnCard says an item is on the card at mount: its folder, or a
// playlist's file.
func OnCard(mount string) func(Item) bool {
	return func(it Item) bool {
		fi, err := os.Stat(filepath.Join(mount, filepath.FromSlash(it.Path)))
		return err == nil && fi.IsDir() == (it.Kind != Playlist)
	}
}

// Edit is one of the player's edits: an item added or removed, and when.
type Edit struct {
	At   time.Time
	Add  bool
	Item Item
}

// ParseEdits reads kids-edits.txt: a line an edit, appended by the player,
//
//	<unix seconds> add|remove playlist|album|artist|podcast <path on the card>
//
// A line it can't read (one cut short as the player was switched off) is
// left out: bad counts them.
func ParseEdits(r io.Reader) (edits []Edit, bad int, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 64<<10)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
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
	f := strings.SplitN(line, " ", 4)
	if len(f) != 4 {
		return Edit{}, false
	}
	secs, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil || secs < 0 {
		return Edit{}, false
	}
	var e Edit
	switch f[1] {
	case "add":
		e.Add = true
	case "remove":
	default:
		return Edit{}, false
	}
	k, err := ParseKind(f[2])
	if err != nil {
		return Edit{}, false
	}
	p, ok := CleanPath(f[3])
	e.Item = Item{Kind: k, Path: p}
	if !ok || !e.Item.Valid() {
		return Edit{}, false
	}
	e.At = time.Unix(secs, 0).UTC()
	return e, true
}

// earliest is the first time a player's clock can say: before it, the
// clock wasn't set (a player with a flat clock battery says 1970 or 2000).
var earliest = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// ApplyEdits merges the player's edits into s: each one wins if it's later
// than the item's last change here. An edit from a player whose clock
// wasn't set, or is ahead of this computer's, counts as made at now (the
// sync). It reports whether s changed.
func (s *Settings) ApplyEdits(edits []Edit, now time.Time) bool {
	edits = slices.Clone(edits)
	for i := range edits {
		if edits[i].At.Before(earliest) || edits[i].At.After(now) {
			edits[i].At = now
		}
	}
	// in time order; at the same time, in the file's order
	slices.SortStableFunc(edits, func(a, b Edit) int { return a.At.Compare(b.At) })
	changed := false
	for _, e := range edits {
		it := e.Item
		it.At = stamp(e.At)
		if s.Allows(it.Kind, it.Path) == e.Add {
			continue // already so: the time it was made stays
		}
		if s.Put(it, e.Add) {
			changed = true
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
// edits are merged into the settings, kids.cfg is written (atomically),
// and only then is kids-edits.txt removed. A computer where Kids Mode
// isn't set up leaves the card's alone: another computer may have set it
// up there.
func Sync(mount string, log *slog.Logger) error {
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
	wrote, err := WriteCard(mount, s)
	if err != nil {
		return err
	}
	if log != nil && (wrote || changed) {
		log.Info("kids: Kids Mode's settings written to the card", "allowed", len(s.Allowed), "player_edits", changed, "pin", s.PIN.String())
	}
	return nil
}

// WriteCard writes kids.cfg to the card at mount if it isn't what's there,
// then removes kids-edits.txt, whose edits are in it now.
func WriteCard(mount string, s *Settings) (bool, error) {
	b := s.Cfg(OnCard(mount))
	p := CfgPath(mount)
	wrote := false
	if old, err := os.ReadFile(p); err != nil || !bytes.Equal(old, b) {
		if err := config.WriteAtomic(p, b, 0o644); err != nil {
			return false, fmt.Errorf("kids.cfg wasn't written: %w", err)
		}
		wrote = true
	}
	if err := os.Remove(EditsPath(mount)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return wrote, err
	}
	return wrote, nil
}

// State is the player's kids.state: whether Kids Mode is on, and how long
// it has played today.
type State struct {
	On   bool
	Day  string        // YYYY-MM-DD, the player's
	Used time.Duration // played on Day
}

// ReadState reads the card's kids.state; nil if there's none.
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

// ParseState reads kids.state's "name: value" lines; unknown ones are
// left out.
func ParseState(b []byte) *State {
	st := &State{}
	for l := range strings.Lines(string(b)) {
		name, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(name) {
		case "on":
			st.On = v == "1" || v == "on" || v == "yes"
		case "day":
			st.Day = v
		case "used_seconds":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				st.Used = time.Duration(n) * time.Second
			}
		}
	}
	return st
}

// Available are the items on the card at mount a child could be allowed:
// its playlists, albums, artists and podcast shows, for the TUI's pickers
// and the CLI. The Daily Briefing's show is one too.
func Available(mount string) ([]Item, error) {
	var out []Item
	dirs := func(rel string) []string {
		ents, err := os.ReadDir(filepath.Join(mount, filepath.FromSlash(rel)))
		if err != nil {
			return nil
		}
		var l []string
		for _, e := range ents {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				l = append(l, e.Name())
			}
		}
		return l
	}
	if _, err := os.Stat(mount); err != nil {
		return nil, err
	}
	ents, _ := os.ReadDir(filepath.Join(mount, "Playlists"))
	for _, e := range ents {
		ext := strings.ToLower(path.Ext(e.Name()))
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && (ext == ".m3u8" || ext == ".m3u") {
			out = append(out, Item{Kind: Playlist, Path: "/Playlists/" + e.Name()})
		}
	}
	for _, a := range dirs("Music") {
		out = append(out, Item{Kind: Artist, Path: "/Music/" + a})
		for _, al := range dirs("Music/" + a) {
			out = append(out, Item{Kind: Album, Path: "/Music/" + a + "/" + al})
		}
	}
	for _, sh := range dirs("Podcasts") {
		out = append(out, Item{Kind: Podcast, Path: "/Podcasts/" + sh})
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		if a.Kind != b.Kind {
			return slices.Index(Kinds, a.Kind) - slices.Index(Kinds, b.Kind)
		}
		return strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path))
	})
	return slices.DeleteFunc(out, func(it Item) bool { return !it.Valid() }), nil
}

// Match looks for an item on the card by what someone typed: its path, or
// its name ("Abbey Road", "The Beatles/Abbey Road", a playlist's name
// without .m3u8, an album without its year). One match is the item; none
// or several are an error that says which.
func Match(avail []Item, k Kind, typed string) (Item, error) {
	typed = strings.TrimSpace(typed)
	if strings.HasPrefix(typed, "/") {
		p, ok := CleanPath(typed)
		it := Item{Kind: k, Path: p}
		if !ok || !it.Valid() {
			return Item{}, fmt.Errorf("%q isn't a %s's place on the card (%s)", typed, k, where(k))
		}
		return it, nil
	}
	norm := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	want := norm(typed)
	var exact, loose []Item
	for _, it := range avail {
		if it.Kind != k {
			continue
		}
		rel := strings.TrimPrefix(it.Path, "/")
		_, rel, _ = strings.Cut(rel, "/") // without Music/, Playlists/, Podcasts/
		base := path.Base(rel)
		if k == Playlist {
			base = strings.TrimSuffix(base, path.Ext(base))
			rel = strings.TrimSuffix(rel, path.Ext(rel))
		}
		switch {
		case norm(rel) == want || norm(base) == want:
			exact = append(exact, it)
		case strings.HasPrefix(norm(base), want) || strings.HasPrefix(norm(rel), want):
			loose = append(loose, it) // "Abbey Road" for "Abbey Road (1969)"
		}
	}
	m := exact
	if len(m) == 0 {
		m = loose
	}
	switch len(m) {
	case 0:
		return Item{}, fmt.Errorf("no %s %q on the card: quaver kids available lists them", k, typed)
	case 1:
		return m[0], nil
	}
	var names []string
	for _, it := range m {
		names = append(names, it.Path)
	}
	return Item{}, fmt.Errorf("%q is %d %ss on the card: give one's path (%s)", typed, len(m), k, strings.Join(names, ", "))
}
