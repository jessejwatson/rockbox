// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/known"
	"quaver/internal/sounds"
	qsync "quaver/internal/sync"
)

// `quaver sounds` (SFS-T02): which Sleep & Focus Sounds a card takes.

const soundsUsage = `Usage: quaver sounds [--device PATH | --card NAME] COMMAND

Sleep & Focus Sounds: sounds that loop without a gap on the player. Quaver
makes the noises itself, downloads the nature sounds, and can add your own
files. The next sync puts the chosen ones on the card, in /Sounds. Off until you
turn it on.

  list                 the sounds, their sizes, and which are on the card
  on | off             turn Sounds on (first with every noise, and everything in
                       your folder) or off: the next sync takes them off the card
  add NAME...          choose a sound ("brown", "rain"); this turns Sounds on.
                       "yours" is everything in your folder
  remove NAME...       take one off the card
  folder PATH | off    a folder on this computer with your own sounds. They're
                       copied as they are; FLAC and WAV loop without a gap
  preview NAME         play 10 seconds of it on this computer

With several cards plugged in, say which: --card NAME. For a card that isn't
plugged in, the change is saved here for its next sync.
`

// soundsPlay plays a preview (tests replace it).
var soundsPlay = sounds.Play

func soundsCmd(w io.Writer, args []string) error {
	var devPath, cardName string
	var rest []string
	for i := 0; i < len(args); i++ { // --device and --card anywhere
		name, val, hasVal := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		if !strings.HasPrefix(args[i], "-") || (name != "device" && name != "card") {
			rest = append(rest, args[i])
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
	sub := "list"
	if len(rest) > 0 {
		sub, rest = rest[0], rest[1:]
	}
	if sub == "help" || sub == "-h" || sub == "--help" {
		fmt.Fprint(w, soundsUsage)
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	all, errs := sounds.List(cfg.Sounds.ExtraDir)
	for _, err := range errs {
		fmt.Fprintf(w, "Couldn't list %v\n", err)
	}
	c := &soundsCard{reg: cardsRegistry()}
	pick := func() error {
		var card *known.Card
		if c.mount, card, err = pickCard(cfg, devPath, cardName); err != nil {
			return err
		}
		return c.load(card)
	}
	names := strings.Join(rest, " ")

	switch sub {
	case "list", "ls":
		if err := pick(); err != nil {
			if devPath != "" || cardName != "" {
				return err
			}
			fmt.Fprintf(w, "%v\nThe sounds there are:\n", err)
			c = nil
		}
		return soundsList(w, cfg, all, c)
	case "on", "enable", "off", "disable":
		if err := pick(); err != nil {
			return err
		}
		on := sub == "on" || sub == "enable"
		if err := c.edit(func(s *config.DeviceSounds) { sounds.Turn(s, on) }); err != nil {
			return err
		}
		if !on {
			fmt.Fprintf(w, "Sounds is off for %s. %s\n", c.dev.Name, c.when("takes its sounds off the card"))
			return nil
		}
		return soundsSaid(w, c, all)
	case "add", "remove", "rm":
		if len(rest) == 0 {
			return fmt.Errorf("Usage: quaver sounds %s NAME (quaver sounds list has the names)", sub)
		}
		if err := pick(); err != nil {
			return err
		}
		// each argument a name, or all of them one ("brown noise" unquoted)
		ids, err := soundIDs(c.entries(all), rest)
		if err != nil && len(rest) > 1 {
			if one, err1 := soundIDs(c.entries(all), []string{names}); err1 == nil {
				ids, err = one, nil
			}
		}
		if err != nil {
			return err
		}
		add := sub == "add"
		if err := c.edit(func(s *config.DeviceSounds) {
			for _, id := range ids {
				s.Items = sounds.Choose(s.Items, all, id, add)
			}
			s.Enabled = s.Enabled || add
		}); err != nil {
			return err
		}
		return soundsSaid(w, c, all)
	case "folder", "dir":
		if len(rest) == 0 {
			if cfg.Sounds.ExtraDir == "" {
				fmt.Fprintln(w, "No folder of your own sounds. Set one with: quaver sounds folder PATH")
			} else {
				fmt.Fprintln(w, cfg.Sounds.ExtraDir)
			}
			return nil
		}
		if names == "off" || names == "none" {
			cfg.Sounds.ExtraDir = ""
			if err := cfg.Save(); err != nil {
				return err
			}
			fmt.Fprintln(w, "No folder of your own sounds now. The ones on a card stay until you take them off: quaver sounds remove yours")
			return nil
		}
		dir, err := sounds.CheckFolder(names)
		if err != nil {
			return err
		}
		cfg.Sounds.ExtraDir = dir
		if err := cfg.Save(); err != nil {
			return err
		}
		all, _ = sounds.List(dir)
		n := 0
		fmt.Fprintf(w, "Your own sounds are in %s:\n", dir)
		for _, s := range all {
			if s.Group != sounds.Yours {
				continue
			}
			n++
			fmt.Fprintf(w, "  %s\n", strings.TrimSpace(s.Name+s.Ext+"  "+s.Note))
		}
		if n == 0 {
			fmt.Fprintln(w, "  no sounds in it yet (FLAC, WAV, MP3, OGG, M4A, ...)")
		}
		if err := pick(); err != nil {
			if devPath != "" || cardName != "" {
				return err
			}
			fmt.Fprintln(w, "Cards with \"yours\" chosen get them: quaver sounds add yours")
			return nil
		}
		added := false
		if err := c.edit(func(s *config.DeviceSounds) { added = sounds.AddYours(s) }); err != nil {
			return err
		}
		switch {
		case added:
			fmt.Fprintf(w, "Chosen for %s. %s\n", c.dev.Name, c.when("copies them"))
		case !c.dev.Sounds.Enabled:
			fmt.Fprintf(w, "Sounds is off for %s. Turn it on with: quaver sounds on\n", c.dev.Name)
		}
		return nil
	case "preview", "play":
		if len(rest) == 0 {
			return errors.New("Usage: quaver sounds preview NAME")
		}
		s, err := sounds.Find(all, names)
		if err != nil {
			return err
		}
		ctx, stop := signalCtx()
		defer stop()
		return soundsPreview(ctx, w, s)
	}
	return fmt.Errorf("unknown sounds command %q\n\n%s", sub, soundsUsage)
}

// soundsCard is the card a command is about.
type soundsCard struct {
	reg   *known.Registry
	mount string // "" if it isn't plugged in
	dev   *config.Device
	state map[string]device.SoundState
}

func (c *soundsCard) load(card *known.Card) (err error) {
	if c.mount == "" {
		c.dev = card.PendingDevice()
		return nil
	}
	if c.dev, err = config.LoadDevice(c.mount); err != nil {
		return err
	}
	st, err := device.LoadState(c.mount)
	if err != nil {
		return err
	}
	c.state = st.Sounds
	return nil
}

func (c *soundsCard) edit(fn func(*config.DeviceSounds)) error {
	d, err := c.reg.EditDevice(c.mount, c.dev.ID, func(d *config.Device) error { fn(&d.Sounds); return nil })
	if err == nil {
		c.dev = d
	}
	return err
}

func (c *soundsCard) entries(all []sounds.Sound) []sounds.Entry {
	return sounds.ForCard(c.dev.Sounds, all, c.state)
}

// when is "The next sync <does it>."
func (c *soundsCard) when(does string) string {
	if c.mount == "" {
		return "It isn't plugged in: its next sync " + does + "."
	}
	return "The next sync " + does + "."
}

func soundIDs(es []sounds.Entry, names []string) ([]string, error) {
	var all []sounds.Sound
	for _, e := range es {
		all = append(all, e.Sound)
	}
	var ids []string
	for _, n := range names {
		if strings.EqualFold(n, sounds.AllYours) {
			ids = append(ids, sounds.AllYours)
			continue
		}
		s, err := sounds.Find(all, n)
		if err != nil {
			return nil, err
		}
		ids = append(ids, s.ID)
	}
	return ids, nil
}

// soundsSaid says what the card takes after a change.
func soundsSaid(w io.Writer, c *soundsCard, all []sounds.Sound) error {
	var names []string
	es := c.entries(all)
	for _, e := range es {
		if e.Chosen {
			names = append(names, e.Name)
		}
		if e.Chosen && e.Note != "" {
			fmt.Fprintf(w, "Note: %s %s\n", e.Name, e.Note)
		}
	}
	if !c.dev.Sounds.Enabled {
		fmt.Fprintf(w, "Sounds is off for %s. Turn it on with: quaver sounds on\n", c.dev.Name)
		return nil
	}
	if len(names) == 0 {
		fmt.Fprintf(w, "No sounds are chosen for %s. %s\n", c.dev.Name, c.when("takes the ones there off"))
		return nil
	}
	_, size := sounds.Total(es)
	fmt.Fprintf(w, "Sounds for %s: %s (%s). %s\n", c.dev.Name, strings.Join(names, ", "), qsync.HumanBytes(size), c.when("puts them on the card"))
	return nil
}

// soundsList is `quaver sounds list`; c is nil without a card.
func soundsList(w io.Writer, cfg *config.Config, all []sounds.Sound, c *soundsCard) error {
	var es []sounds.Entry
	if c == nil {
		es = sounds.ForCard(config.DeviceSounds{}, all, nil)
	} else {
		es = c.entries(all)
		on := "on"
		if !c.dev.Sounds.Enabled {
			on = "off (turn it on with: quaver sounds on)"
		}
		fmt.Fprintf(w, "Sounds for %s: %s\n", c.dev.Name, on)
	}
	for _, e := range es {
		mark, on := "", ""
		if c != nil {
			mark = "[ ] "
			if e.Chosen {
				mark = "[x] "
			}
			switch {
			case c.mount == "":
			case e.OnCard && (!e.Chosen || !c.dev.Sounds.Enabled):
				on = "on the card until the next sync"
			case e.OnCard:
				on = "on the card"
			case e.Chosen && c.dev.Sounds.Enabled:
				on = "on the card after the next sync"
			}
		}
		fmt.Fprintf(w, "  %s%-28s %9s  %s\n", mark, e.Name, qsync.HumanBytes(e.Size), strings.Join(entryNotes(e, on), " · "))
	}
	if c != nil {
		n, size := sounds.Total(es)
		fmt.Fprintf(w, "Chosen: %d, %s\n", n, qsync.HumanBytes(size))
		if c.mount == "" {
			fmt.Fprintf(w, "%s isn't plugged in: plug it in to see what's on it.\n", c.dev.Name)
		}
	}
	if cfg.Sounds.ExtraDir != "" {
		fmt.Fprintf(w, "Your folder: %s\n", cfg.Sounds.ExtraDir)
	} else {
		fmt.Fprintln(w, "Add your own sounds with: quaver sounds folder PATH")
	}
	return nil
}

func entryNotes(e sounds.Entry, on string) []string {
	var notes []string
	if e.Group == sounds.Yours {
		notes = append(notes, "Yours")
	}
	if e.Elsewhere != "" {
		notes = append(notes, "from "+e.Elsewhere)
	}
	for _, n := range []string{on, e.Note} {
		if n != "" {
			notes = append(notes, n)
		}
	}
	return notes
}

func soundsPreview(ctx context.Context, w io.Writer, s sounds.Sound) error {
	if !s.Cached {
		fmt.Fprintf(w, "Getting %s ready…\n", s.Name)
	}
	p, err := s.File(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := os.Stat(p); err != nil {
		return err
	}
	fmt.Fprintf(w, "Playing 10 seconds of %s. Ctrl-C stops it.\n", s.Name)
	if err := soundsPlay(ctx, p); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w. The file is %s", err, p)
	}
	return nil
}
