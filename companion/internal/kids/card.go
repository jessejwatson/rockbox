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
	"quaver/internal/sounds"
)

// The files on the card, in /.quaver (KM-T01's contract).
const (
	CfgFile   = "kids.cfg"       // the settings, written by the companion
	EditsFile = "kids-edits.txt" // the player's edits, until a sync merges them
	StateFile = "kids.state"     // the player's state: on or off, used today
	// GenFile is the companion's own: when each generation of kids.cfg
	// was written, so an edit made on one can be weighed against the
	// computers' changes since. The player doesn't read it.
	GenFile = "kids-generations.txt"
	// CfgVersion is kids.cfg's format: its first line is "quaver-kids 1".
	CfgVersion = 1
	// keepGens is how many generations GenFile remembers.
	keepGens = 100
)

func cardPath(mount, name string) string { return filepath.Join(mount, ".quaver", name) }

// CfgPath is kids.cfg on the card at mount.
func CfgPath(mount string) string { return cardPath(mount, CfgFile) }

// EditsPath is kids-edits.txt on the card at mount.
func EditsPath(mount string) string { return cardPath(mount, EditsFile) }

// StatePath is kids.state on the card at mount.
func StatePath(mount string) string { return cardPath(mount, StateFile) }

// GenPath is kids-generations.txt on the card at mount.
func GenPath(mount string) string { return cardPath(mount, GenFile) }

// The player keeps up to MaxItems allowed items and MaxNames bytes of
// their names (KM-T01); kids.cfg has no more.
const (
	MaxItems = 1000
	MaxNames = 48 << 10
)

// Cfg is kids.cfg's contents (KM-T01): "quaver-kids 1", its generation,
// then a line per setting and per allowed item. Items not on the card
// (onCard; nil for all) are left out, not removed: they come back when a
// sync puts them on the card. left is how many were left out because the
// player keeps no more (MaxItems, MaxNames).
func (s *Settings) Cfg(gen int, onCard func(Item) bool) (b []byte, left int) {
	var w bytes.Buffer
	fmt.Fprintf(&w, "quaver-kids %d\n", CfgVersion)
	w.WriteString("# Kids Mode, written by quaver at each sync: change it with quaver kids\n")
	w.WriteString("# or in quaver's Kids Mode screen. Edits here are lost.\n")
	fmt.Fprintf(&w, "generation %d\n", gen)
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
			fmt.Fprintf(&w, "allow %s\n", it.line())
		}
	}
	return w.Bytes(), left
}

// line is the item in the card's files, after "allow ".
func (i Item) line() string {
	if i.All() { // "sounds", "mixes" (SM-T10)
		return AllWord(i.Kind)
	}
	return string(i.Kind) + " " + i.Name
}

// AllWord is the card's word for all of a kind: "sounds", "mixes".
func AllWord(k Kind) string {
	if k == Mix {
		return "mixes"
	}
	return string(k) + "s"
}

// OnCard says an item is on the card, from what's there (Available).
// "All sounds" and "all mixes" always are: they're for those added later
// too.
func OnCard(avail []Item) func(Item) bool {
	there := map[string]bool{}
	for _, it := range avail {
		there[it.Key()] = true
	}
	return func(it Item) bool {
		return there[it.Key()] || it.All() // whichever there are
	}
}

// Edit is one of the player's edits: an item added or removed, or a new
// PIN, with the generation of kids.cfg the player had then.
type Edit struct {
	Gen  int // -1: not said (an older player)
	Add  bool
	Item Item
	PIN  *PIN // the new PIN's salt and hash (KM-T05); nil for an item's edit
}

// ParseEdits reads kids-edits.txt (KM-T01): a line an edit, appended by
// the player, in order,
//
//	<seconds> <generation> + allow <kind> <name>      allowed
//	<seconds> <generation> - allow <kind> <name>      taken out
//	<seconds> <generation> pin <salt> <hash>          the PIN changed
//
// and "allow sounds" (or "- allow sounds") for all sounds, "allow mixes"
// for all mixes (SM-T10).
//
// The seconds are the player's clock, which may be anything: they're not
// used. The generation is the one of the kids.cfg the player had loaded;
// the player leaves it out when that had none, and the line is read with
// its generation unknown (0, from an older draft, counts the same). A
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
	secs, rest, _ := strings.Cut(line, " ")
	if n, err := strconv.ParseInt(secs, 10, 64); err != nil || n < 0 {
		return Edit{}, false
	}
	e := Edit{Gen: -1}
	if g, r, ok := strings.Cut(rest, " "); ok {
		if n, err := strconv.Atoi(g); err == nil {
			if n < 0 {
				return Edit{}, false
			}
			e.Gen, rest = n, r
		}
	}
	if v, ok := strings.CutPrefix(rest, "pin "); ok {
		salt, hash, _ := strings.Cut(strings.TrimRight(v, " "), " ")
		e.PIN = &PIN{Salt: salt, Hash: hash}
		return e, e.PIN.Valid()
	}
	for _, k := range []Kind{Sound, Mix} {
		if op, ok := strings.CutSuffix(strings.TrimRight(rest, " "), " allow "+AllWord(k)); ok {
			rest = op + " allow " + string(k) + " *"
		}
	}
	f := strings.SplitN(rest, " ", 4)
	if len(f) != 4 || f[1] != "allow" {
		return Edit{}, false
	}
	switch f[0] {
	case "+":
		e.Add = true
	case "-":
	default:
		return Edit{}, false
	}
	k, err := ParseKind(f[2])
	if err != nil || f[2] == "sounds" || f[2] == "mixes" { // these have no name
		return Edit{}, false
	}
	it, ok := Item{Kind: k, Name: f[3]}.Clean()
	if !ok {
		return Edit{}, false
	}
	e.Item = it
	return e, true
}

// ApplyEdits merges the player's edits into s, in their order. written is
// when a generation of kids.cfg was written (ok false if that isn't
// known). An edit wins unless its item was changed on a computer after
// the kids.cfg the player had then was written: the player didn't know of
// that change, and the computer's wins. Of the edits that win, the later
// ones of an item win over the earlier. An applied edit counts as made
// when its generation was written (the player's clock isn't used: it may
// be years off), so the same edits merged again change nothing, and a
// change made on a computer since still wins over them. The PIN is weighed
// the same way. It reports whether s changed.
func (s *Settings) ApplyEdits(edits []Edit, written func(gen int) (time.Time, bool), now time.Time) bool {
	type win struct {
		e  Edit
		at time.Time
	}
	final := map[string]win{} // each item's last edit that wins
	var order []string
	const pinKey = "pin" // no item's: those have a colon
	for _, e := range edits {
		key := e.Item.Key()
		last := s.changedAt(key) // before these edits: s isn't changed yet
		if e.PIN != nil {
			key, last = pinKey, time.Time{}
			if s.PIN != nil {
				last = s.PIN.At
			}
		}
		at, ok := written(e.Gen)
		if e.Gen == 0 { // the player had no kids.cfg: it knew of no change here
			at, ok = time.Time{}, true
		}
		if !last.IsZero() && (!ok || last.After(at)) {
			continue // changed on a computer since the player last heard
		}
		if at.IsZero() {
			at = now // a new item: now is as good as any
		}
		if _, seen := final[key]; !seen {
			order = append(order, key)
		}
		final[key] = win{e, at}
	}
	changed := false
	for _, key := range order {
		w := final[key]
		if key == pinKey {
			if !w.e.PIN.same(s.PIN) {
				s.PIN = &PIN{Salt: w.e.PIN.Salt, Hash: w.e.PIN.Hash, At: stamp(w.at)}
				changed = true
			}
			continue
		}
		if s.Allows(w.e.Item.Kind, w.e.Item.Name) == w.e.Add {
			continue // so already: its time stays
		}
		if s.set(w.e.Item.Kind, w.e.Item.Name, w.e.Add, w.at) == nil {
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

// Generations is when each generation of kids.cfg on a card was written
// (the computer's clock), from its kids-generations.txt.
type Generations map[int]time.Time

// ReadGenerations reads the card's kids-generations.txt: "<generation>
// <RFC 3339 time>" lines. None if it isn't there; a line it can't read is
// left out.
func ReadGenerations(mount string) (Generations, error) {
	g := Generations{}
	b, err := os.ReadFile(GenPath(mount))
	if errors.Is(err, os.ErrNotExist) {
		return g, nil
	}
	if err != nil {
		return nil, err
	}
	for l := range strings.Lines(string(b)) {
		n, t, _ := strings.Cut(strings.TrimSpace(l), " ")
		gen, err1 := strconv.Atoi(n)
		at, err2 := time.Parse(time.RFC3339Nano, t)
		if err1 == nil && err2 == nil && gen > 0 {
			g[gen] = at
		}
	}
	return g, nil
}

// Last is the latest generation; 0 for none.
func (g Generations) Last() int {
	n := 0
	for k := range g {
		n = max(n, k)
	}
	return n
}

// Written is ApplyEdits' written.
func (g Generations) Written(gen int) (time.Time, bool) { t, ok := g[gen]; return t, ok }

func (g Generations) bytes() []byte {
	gens := make([]int, 0, len(g))
	for k := range g {
		gens = append(gens, k)
	}
	slices.Sort(gens)
	if len(gens) > keepGens {
		gens = gens[len(gens)-keepGens:]
	}
	var b bytes.Buffer
	for _, k := range gens {
		fmt.Fprintf(&b, "%d %s\n", k, g[k].UTC().Format(time.RFC3339Nano))
	}
	return b.Bytes()
}

// cardGen is the generation in the card's kids.cfg; 0 for none.
func cardGen(mount string) int {
	b, err := os.ReadFile(CfgPath(mount))
	if err != nil {
		return 0
	}
	for l := range strings.Lines(string(b)) {
		if n, ok := strings.CutPrefix(strings.TrimSpace(l), "generation "); ok {
			g, _ := strconv.Atoi(n)
			return max(g, 0)
		}
	}
	return 0
}

// playerOnly says Kids Mode was set up on the player (the PIN, KM-T05) and
// by no computer: there are edits on the card, and no kids.cfg.
func playerOnly(mount string) bool {
	_, err := os.Stat(CfgPath(mount))
	_, err2 := os.Stat(EditsPath(mount))
	return errors.Is(err, os.ErrNotExist) && err2 == nil
}

// MergeEdits merges the card's kids-edits.txt into kids.yaml, the caller
// holding config.Lock. The edits file stays: WriteCard removes it. It does
// nothing where Kids Mode isn't set up (see Sync), and reports whether
// kids.yaml changed.
func MergeEdits(mount string, log *slog.Logger) (bool, error) {
	if !There() && !playerOnly(mount) {
		return false, nil
	}
	edits, bad, err := ReadEdits(mount)
	if err != nil || len(edits) == 0 {
		return false, err
	}
	if bad > 0 && log != nil {
		log.Warn("kids: lines of kids-edits.txt that couldn't be read were left out", "lines", bad)
	}
	gens, err := ReadGenerations(mount)
	if err != nil {
		return false, err
	}
	s, err := Load()
	if err != nil {
		return false, err
	}
	if !s.ApplyEdits(edits, gens.Written, Now()) {
		return false, nil
	}
	return true, s.SaveLocked()
}

// Sync is Kids Mode's part of a sync to the card at mount:
//  1. the player's edits are merged into the settings;
//  2. share, if not nil, exchanges the settings with the card's
//     settings.json (cardsettings), so the edits travel before the edits
//     file goes, and another computer's changes arrive;
//  3. kids.cfg is written (atomically) with the items in avail (what's on
//     the card: Available), in a new generation if it changed;
//  4. only then is kids-edits.txt removed.
//
// The edits are merged here only, once a sync: merged again (the sync
// stopped before 4), they change nothing. A computer where Kids Mode isn't
// set up leaves the card's alone: another computer may have set it up
// there (the sync's first merge with the card's settings.json brings it
// here if that one shares it). Set up on the player only, it's set up here
// from the edits.
func Sync(mount string, avail []Item, share func() error, log *slog.Logger) error {
	if !There() && !playerOnly(mount) {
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
	if !There() {
		return nil // no edit on the card could be used
	}
	if changed {
		config.Saved() // the player's edits get their time, for the card
	}
	if share != nil {
		if err := share(); err != nil && log != nil {
			log.Warn("kids: Kids Mode's settings weren't exchanged with the card's", "err", err)
		}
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
// in the next generation, then removes kids-edits.txt, whose edits are in
// it now. The generation's time is written first: an edit made on it can
// always be weighed. left is how many items the player keeps no room for.
func WriteCard(mount string, s *Settings, avail []Item) (wrote bool, left int, err error) {
	gens, err := ReadGenerations(mount)
	if err != nil {
		return false, 0, err
	}
	gen := max(cardGen(mount), gens.Last())
	b, left := s.Cfg(gen, OnCard(avail))
	p := CfgPath(mount)
	if old, err := os.ReadFile(p); err != nil || gen == 0 || !bytes.Equal(old, b) {
		gen++
		b, _ = s.Cfg(gen, OnCard(avail))
		gens[gen] = Now().UTC()
		if err := config.WriteAtomic(GenPath(mount), gens.bytes(), 0o644); err != nil {
			return false, left, fmt.Errorf("kids-generations.txt wasn't written: %w", err)
		}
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
// podcast shows, its sounds, and its saved mixes (SM-T10). Sorted by
// kind, then label.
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
	ents, _ = os.ReadDir(filepath.Join(mount, sounds.Dir))
	for _, e := range ents {
		if !e.IsDir() && sounds.Audio(e.Name()) {
			add(Sound, sounds.DisplayName(e.Name()))
		}
	}
	names, _ := MixNames(mount) // one the player can't read is none
	for _, n := range names {
		add(Mix, n)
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
		if it.Kind != k || it.All() {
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
