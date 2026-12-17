// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"quaver/internal/config"
	"quaver/internal/kids"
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
  allow KIND NAME...         let a child play it; KIND is playlist, album, artist
                             or podcast, NAME as on the card ("Abbey Road",
                             "The Beatles/Abbey Road") or its path
                             (/Music/The Beatles/Abbey Road (1969))
  remove KIND NAME...        take it out
  volume DB|off              the loudest the player goes, in dB (-20)
  daily MINUTES|off          how long a child may listen a day (60, 1h30m)
  bedtime HH:MM HH:MM|off    when nothing plays (19:30 06:30)
  pin set                    set the PIN that leaves Kids Mode (4 to 8 digits),
                             asked twice; also the way to reset a forgotten one:
                             the player takes it at the next sync

A name needs the card plugged in, to find it; a path doesn't.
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
		if len(rest) < 2 {
			return fmt.Errorf("give a kind (playlist, album, artist or podcast) and a name: quaver kids %s album \"Abbey Road\"", sub)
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
				fmt.Fprintf(w, "%-9s %s  (%s)\n", it.Kind, it.Name(), it.Path)
			}
		}
	}
	return nil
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
		if s.Allows(it.Kind, it.Path) {
			mark = "*"
		}
		fmt.Fprintf(w, "%s %-9s %s\n", mark, it.Kind, it.Name())
	}
	if len(avail) > 0 {
		fmt.Fprintln(w, "(* allowed)")
	}
	return nil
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
	for _, n := range names {
		var it kids.Item
		var err error
		switch {
		case !on && !strings.HasPrefix(strings.TrimSpace(n), "/"):
			// taking out: what's allowed, whether or not it's on the card
			it, err = kids.Match(s.Allowed, k, n)
		case mount == "" && !strings.HasPrefix(strings.TrimSpace(n), "/"):
			err = fmt.Errorf("plug the card in to find %s %q, or give its path (%s)", k, n, kidsWhere(k))
		default:
			it, err = kids.Match(avail, k, n)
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
				err = s.Allow(it.Kind, it.Path)
			} else {
				err = s.Remove(it.Kind, it.Path)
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
			fmt.Fprintf(w, "Allowed: %s %s.\n", it.Kind, it.Name())
		} else {
			fmt.Fprintf(w, "Removed: %s %s.\n", it.Kind, it.Name())
		}
	}
	fmt.Fprintln(w, strings.TrimSpace(nextSync))
	return nil
}

func kidsWhere(k kids.Kind) string {
	switch k {
	case kids.Playlist:
		return "/Playlists/NAME.m3u8"
	case kids.Album:
		return "/Music/ARTIST/ALBUM"
	case kids.Artist:
		return "/Music/ARTIST"
	}
	return "/Podcasts/SHOW"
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
			pin = "not set (quaver kids pin set): Kids Mode can't be left without one"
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
	pin, err := read("New Kids Mode PIN (4 to 8 digits): ")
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
