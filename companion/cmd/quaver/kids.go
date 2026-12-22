// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/charmbracelet/x/term"

	"quaver/internal/config"
	"quaver/internal/kids"
	"quaver/internal/sounds"
	qsync "quaver/internal/sync"
)

// `quaver kids` (KM-T03): Kids Mode's settings. They're written to the
// card at each sync (kids.cfg), with the player's own edits merged in.

const kidsUsage = `Usage: quaver kids [--device PATH | --card NAME] COMMAND

Kids Mode: on the player, a child plays only what's allowed here, within the
limits, until the PIN is entered. The settings go to the card at each sync,
and to your other computers with the card.

  status                     the settings, and the player's Kids Mode (on or
                             off, played today) when the card is plugged in
  list                       what a child may play
  available                  what's on the plugged-in card that could be allowed
  allow KIND NAME...         let a child play it; KIND is playlist, album, artist,
                             podcast, sound or mix, NAME as on the card: "Car
                             songs", "Abbey Road" or "The Beatles/Abbey Road",
                             "The Wiggles", "Story Time", "Brown noise", "Rainy
                             Cabin" (part of it is enough)
  allow sounds               every sound, also those added later
  allow mixes                every saved Sound Mix, also those saved later (a
                             mix plays even if its sounds aren't allowed)
  remove KIND NAME...        take it out
  volume DB|off              the loudest the player goes, in dB (-74 to 0)
  daily MINUTES|off          how long a child may listen a day (60, 1h30m)
  bedtime HH:MM HH:MM|off    when nothing plays (19:30 06:30)
  pin set                    set the PIN that leaves Kids Mode (4 digits),
                             asked twice; also the way to reset a forgotten one:
                             the player takes it at the next sync

With the card plugged in, names are found on it. Something not on the card (or
with no card) is allowed as typed, an album as "ARTIST/ALBUM", and the player
gets it once a sync puts it there.
`

// kidsIn is where the PIN is read from (tests replace it).
var kidsIn io.Reader = os.Stdin

func kidsCmd(w io.Writer, args []string) error {
	// --device and --card anywhere (quaver kids allow album X --card Y); a
	// volume of -20 isn't a flag
	var devPath, cardName string
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || (name != "device" && name != "card") {
			rest = append(rest, a)
			continue
		}
		if !hasVal {
			if i+1 >= len(args) {
				return fmt.Errorf("--%s needs a value", name)
			}
			i++
			val = args[i]
		}
		if name == "device" {
			devPath = val
		} else {
			cardName = val
		}
	}
	sub := "status"
	if len(rest) > 0 {
		sub, rest = rest[0], rest[1:]
	}
	picked := devPath != "" || cardName != ""
	// mount is the card, if one is plugged in; "" if not. A card asked for
	// by name must be.
	mount := func() (string, error) {
		cfg, err := config.Load()
		if err != nil {
			return "", err
		}
		if picked {
			return pickMount(cfg, devPath, cardName)
		}
		m, _, err := pickCard(cfg, "", "")
		if err != nil {
			return "", nil
		}
		return m, nil
	}
	switch sub {
	case "status":
		m, err := mount()
		if err != nil {
			return err
		}
		return kidsStatus(w, m)
	case "list", "ls":
		return kidsList(w)
	case "available":
		m, err := mount()
		if err != nil {
			return err
		}
		if m == "" {
			return errors.New("no card is plugged in: plug it in to see what's on it")
		}
		return kidsAvailable(w, m)
	case "allow", "add", "remove", "rm":
		if len(rest) == 1 && (strings.EqualFold(rest[0], "sounds") || strings.EqualFold(rest[0], "mixes")) {
			k := kids.Sound
			if strings.EqualFold(rest[0], "mixes") {
				k = kids.Mix
			}
			return kidsAll(w, k, sub == "allow" || sub == "add")
		}
		if len(rest) < 2 {
			return fmt.Errorf("give a kind (playlist, album, artist, podcast, sound or mix) and a name: quaver kids %s album \"Abbey Road\"", sub)
		}
		k, err := kids.ParseKind(rest[0])
		if err != nil {
			return err
		}
		m, err := mount()
		if err != nil {
			return err
		}
		return kidsAllow(w, m, k, rest[1:], sub == "allow" || sub == "add")
	case "volume":
		if len(rest) != 1 {
			return errors.New("give a volume in dB (-20) or off")
		}
		v, err := kids.ParseVolume(rest[0])
		if err != nil {
			return err
		}
		if err := kids.Update(func(s *kids.Settings) error { s.VolumeMax = v; return nil }); err != nil {
			return err
		}
		fmt.Fprintf(w, "Volume limit: %s.%s\n", volumeText(v), nextSync)
		return nil
	case "daily":
		if len(rest) != 1 {
			return errors.New("give minutes a day (60, 1h30m) or off")
		}
		n, err := kids.ParseMinutes(rest[0])
		if err != nil {
			return err
		}
		if err := kids.Update(func(s *kids.Settings) error { s.DailyMinutes = n; return nil }); err != nil {
			return err
		}
		fmt.Fprintf(w, "Daily limit: %s.%s\n", dailyText(n), nextSync)
		return nil
	case "bedtime":
		b, err := kids.ParseBedtime(strings.Join(rest, " "))
		if err != nil {
			return err
		}
		if err := kids.Update(func(s *kids.Settings) error { s.Bedtime = b; return nil }); err != nil {
			return err
		}
		fmt.Fprintf(w, "Bedtime: %s.%s\n", bedtimeText(b), nextSync)
		return nil
	case "pin":
		if len(rest) != 1 || rest[0] != "set" {
			return errors.New("quaver kids pin set: sets the PIN (or resets a forgotten one)")
		}
		return kidsPINSet(w, kidsIn)
	case "help", "-h", "--help":
		fmt.Fprint(w, kidsUsage)
		return nil
	}
	fmt.Fprint(w, kidsUsage)
	return fmt.Errorf("unknown kids command %q", sub)
}

const nextSync = " The player gets it at the next sync."

func volumeText(v *int) string {
	if v == nil {
		return "none"
	}
	return fmt.Sprintf("%d dB", *v)
}

func dailyText(n int) string {
	switch {
	case n == 0:
		return "none"
	case n%60 == 0:
		return fmt.Sprintf("%d h a day", n/60)
	case n > 60:
		return fmt.Sprintf("%d h %d min a day", n/60, n%60)
	}
	return fmt.Sprintf("%d min a day", n)
}

func bedtimeText(b *kids.Bedtime) string {
	if b == nil {
		return "none"
	}
	return b.From + " to " + b.To
}

func kidsList(w io.Writer) error {
	s, err := kids.Load()
	if err != nil {
		return err
	}
	if len(s.Allowed) == 0 {
		fmt.Fprintln(w, "Nothing is allowed yet: quaver kids allow album \"Abbey Road\" (quaver kids available lists what's on the card).")
		return nil
	}
	for _, k := range kids.Kinds {
		for _, it := range s.Allowed {
			if it.Kind == k {
				fmt.Fprintf(w, "%-9s %s\n", it.Kind, it.Label())
			}
		}
	}
	return nil
}

// kidsAll allows every sound (SFS-T04) or every mix (SM-T10), or no
// longer does.
func kidsAll(w io.Writer, k kids.Kind, on bool) error {
	all := kids.Item{Kind: k, Name: "*"}
	later := "added"
	if k == kids.Mix {
		later = "saved"
	}
	one := 0
	err := kids.Update(func(s *kids.Settings) error {
		for _, it := range s.Allowed {
			if it.Kind == k && !it.All() {
				one++
			}
		}
		if on {
			return s.Allow(k, all.Name)
		}
		return s.Remove(k, all.Name)
	})
	switch {
	case err != nil:
		return err
	case on:
		fmt.Fprintf(w, "Allowed: %s, also those %s later.\n", all.Label(), later)
	case one > 0:
		fmt.Fprintf(w, "Removed: %s. The %d allowed by name still are (quaver kids list).\n", all.Label(), one)
	default:
		fmt.Fprintf(w, "Removed: %s. None is allowed now.\n", all.Label())
	}
	fmt.Fprintln(w, strings.TrimSpace(nextSync))
	return nil
}

// kidsSound finds a sound that isn't on the card yet among those this
// computer has, by the name the player will show.
func kidsSound(typed string) (kids.Item, error) {
	dir := ""
	if cfg, err := config.Load(); err == nil {
		dir = cfg.Sounds.ExtraDir
	}
	all, _ := sounds.List(dir) // those it can list
	var its []kids.Item
	seen := map[string]bool{}
	for _, s := range all {
		it, ok := kids.Item{Kind: kids.Sound, Name: qsync.SoundName(s)}.Clean()
		if ok && !seen[it.Key()] {
			seen[it.Key()] = true
			its = append(its, it)
		}
	}
	it, err := kids.Match(its, kids.Sound, typed)
	if errors.Is(err, kids.ErrNotFound) {
		return kidsTyped(kids.Sound, typed)
	}
	return it, err
}

func kidsAvailable(w io.Writer, mount string) error {
	avail, err := kids.Available(mount)
	if err != nil {
		return err
	}
	s, err := kids.Load()
	if err != nil {
		return err
	}
	if len(avail) == 0 {
		fmt.Fprintln(w, "Nothing on the card yet: sync it first.")
	}
	for _, it := range avail {
		mark := " "
		if s.AllowsAll(it.Kind, it.Name) {
			mark = "*"
		}
		fmt.Fprintf(w, "%s %-9s %s\n", mark, it.Kind, it.Label())
	}
	if len(avail) > 0 {
		fmt.Fprintln(w, "(* allowed)")
	}
	return nil
}

// kidsTyped is an item named as typed, for one that isn't on the card (or
// with no card plugged in): it's allowed now, and the player gets it once
// it's there. An album is "ARTIST/ALBUM".
func kidsTyped(k kids.Kind, typed string) (kids.Item, error) {
	name := strings.TrimSpace(typed)
	switch k {
	case kids.Playlist:
		if !strings.Contains(name, "/") {
			name = "/Playlists/" + name
		}
		if ext := strings.ToLower(path.Ext(name)); ext != ".m3u8" && ext != ".m3u" {
			name += ".m3u8"
		}
	case kids.Sound: // a file's name will do
		if sounds.Audio(name) {
			name = sounds.DisplayName(name)
		}
	case kids.Album:
		i := strings.LastIndex(name, "/")
		if i < 0 {
			return kids.Item{}, fmt.Errorf("album %q isn't on the card: give its album artist too, as \"ARTIST/ALBUM\"", typed)
		}
		name = kids.AlbumName(name[:i], name[i+1:])
	}
	it, ok := kids.Item{Kind: k, Name: name}.Clean()
	if !ok {
		return kids.Item{}, fmt.Errorf("%q isn't a %s's name", typed, k)
	}
	return it, nil
}

func kidsAllow(w io.Writer, mount string, k kids.Kind, names []string, on bool) error {
	var avail []kids.Item
	if mount != "" {
		var err error
		if avail, err = kids.Available(mount); err != nil {
			return err
		}
	}
	s, err := kids.Load()
	if err != nil {
		return err
	}
	var items []kids.Item
	var later []string
	for _, n := range names {
		var it kids.Item
		var err error
		if !on { // taking out: what's allowed, whether or not it's on the card
			it, err = kids.Match(s.Allowed, k, n)
			if (k == kids.Sound || k == kids.Mix) && errors.Is(err, kids.ErrNotFound) && s.Allows(k, "*") {
				w := kids.AllWord(k)
				err = fmt.Errorf("all %s are allowed, not this one by name: quaver kids remove %s, then allow the ones you want", w, w)
			}
		} else if it, err = kids.Match(avail, k, n); errors.Is(err, kids.ErrNotFound) {
			// not on the card (or none plugged in): as typed
			find := func(n string) (kids.Item, error) { return kidsTyped(k, n) }
			if k == kids.Sound {
				find = kidsSound
			}
			if it, err = find(n); err == nil {
				later = append(later, it.Label())
			}
		}
		if err != nil {
			return err
		}
		items = append(items, it)
	}
	err = kids.Update(func(s *kids.Settings) error {
		for _, it := range items {
			var err error
			if on {
				err = s.Allow(it.Kind, it.Name)
			} else {
				err = s.Remove(it.Kind, it.Name)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, it := range items {
		if on {
			fmt.Fprintf(w, "Allowed: %s %s.\n", it.Kind, it.Label())
		} else {
			fmt.Fprintf(w, "Removed: %s %s.\n", it.Kind, it.Label())
		}
	}
	if !on && (k == kids.Sound || k == kids.Mix) && s.Allows(k, "*") {
		w2 := kids.AllWord(k)
		fmt.Fprintf(w, "All %s are allowed, so it still plays: quaver kids remove %s changes that.\n", w2, w2)
	}
	if len(later) > 0 {
		where := "on the card"
		if mount == "" {
			where = "checked: no card is plugged in"
		}
		gets := "The player gets it once a sync puts it there."
		if k == kids.Mix { // SM-T10: mixes are made on the player
			gets = "It plays once a mix with that name is saved on the player."
		}
		fmt.Fprintf(w, "Not %s: %s. %s\n", where, strings.Join(later, "; "), gets)
	}
	fmt.Fprintln(w, strings.TrimSpace(nextSync))
	return nil
}

func kidsStatus(w io.Writer, mount string) error {
	s, err := kids.Load()
	if err != nil {
		return err
	}
	if !kids.There() {
		fmt.Fprintln(w, "Kids Mode isn't set up on this computer: start with quaver kids pin set, then quaver kids allow.")
	} else {
		pin := "set"
		if s.PIN == nil {
			pin = "No PIN: Kids Mode can't be turned on (quaver kids pin set)"
		}
		fmt.Fprintf(w, "PIN:           %s\n", pin)
		fmt.Fprintf(w, "Allowed:       %d (quaver kids list)\n", len(s.Allowed))
		fmt.Fprintf(w, "Volume limit:  %s\n", volumeText(s.VolumeMax))
		fmt.Fprintf(w, "Daily limit:   %s\n", dailyText(s.DailyMinutes))
		fmt.Fprintf(w, "Bedtime:       %s\n", bedtimeText(s.Bedtime))
	}
	if mount == "" {
		return nil
	}
	st, err := kids.ReadState(mount)
	if err != nil {
		return err
	}
	switch {
	case st == nil:
		fmt.Fprintln(w, "On the player: Kids Mode hasn't been used (no kids.state on the card)")
	default:
		on := "off"
		if st.On {
			on = "on"
		}
		used := fmt.Sprintf("%d min", int(st.Used.Minutes()))
		if st.Day != "" {
			used += " on " + st.Day
		}
		if st.Extra > 0 {
			used += fmt.Sprintf(" (%d min added with the PIN)", st.Extra)
		}
		fmt.Fprintf(w, "On the player: Kids Mode %s, played %s\n", on, used)
	}
	if _, err := os.Stat(kids.EditsPath(mount)); err == nil {
		fmt.Fprintln(w, "The player has changes to what's allowed: they're merged at the next sync.")
	}
	return nil
}

// kidsPINSet asks for the PIN twice, hidden on a terminal, and keeps only
// its hash. A PIN is never printed or logged.
func kidsPINSet(w io.Writer, in io.Reader) error {
	r := bufio.NewReader(in)
	read := func(prompt string) (string, error) {
		fmt.Fprint(w, prompt)
		defer fmt.Fprintln(w)
		if f, ok := in.(*os.File); ok && term.IsTerminal(f.Fd()) {
			b, err := term.ReadPassword(f.Fd())
			return strings.TrimSpace(string(b)), err
		}
		l, err := r.ReadString('\n')
		if err != nil && (err != io.EOF || l == "") {
			return "", errors.New("no PIN given: nothing changed")
		}
		return strings.TrimSpace(l), nil
	}
	pin, err := read("New Kids Mode PIN (4 digits): ")
	if err != nil {
		return err
	}
	if err := kids.CheckPIN(pin); err != nil {
		return err
	}
	again, err := read("The same PIN again: ")
	if err != nil {
		return err
	}
	if again != pin {
		return errors.New("the PINs differ: nothing changed")
	}
	had := false
	if err := kids.Update(func(s *kids.Settings) error {
		had = s.PIN != nil
		return s.SetPIN(pin)
	}); err != nil {
		return err
	}
	if had {
		fmt.Fprintln(w, "PIN changed. The player takes the new one at the next sync; until then the old one still works there.")
	} else {
		fmt.Fprintln(w, "PIN set. The player takes it at the next sync.")
	}
	return nil
}
