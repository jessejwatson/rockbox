// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"quaver/internal/config"
	"quaver/internal/devsettings"
	"quaver/internal/known"
)

const settingsUsageText = `Usage: quaver settings [--device PATH | --card NAME-OR-ID] [command]

--card names a card this computer knows (quaver cards). When it isn't
plugged in, its settings are this computer's copy, and set, discard, import
and restore-profile save changes here: they are written to the card at its
next sync (or when it's next plugged in while quaver runs).

  (none) | list           the player's settings, as its Settings menu shows them,
                          then every other setting on the card
  get NAME                one setting
  set NAME VALUE          queue a change; the player applies it on its next
                          boot or when you unplug it
  discard [NAME]          drop queued changes (all of them without a NAME)
  export FILE             write the settings to a .cfg file
  import FILE             queue the settings in a .cfg file (an export, or any
                          Rockbox .cfg); unknown names are skipped
  save-profile            keep a copy of this player's settings on this computer
  restore-profile         queue that copy back onto the player

The companion's own settings (podcasts, the briefing, servers without their
passwords, options) travel on the card too: at every sync, each one's newer
change wins.
  status                  what's on the card and here, and the last merge
  pull                    take the card's settings here, even if older
  push [--no-about]       put this computer's on the card, even if older;
                          --no-about keeps the briefing's About me off it from
                          now on (quaver config set sync_about_to_card on)

%s
`

// settingsUsage is the help, with every plain name devsettings accepts:
// built from devsettings.Items, so a new setting can't be left out.
var settingsUsage = fmt.Sprintf(settingsUsageText, settingsNamesHelp())

// settingsNamesHelp is the NAME paragraph, wrapped to 80 columns.
func settingsNamesHelp() string {
	keys := make([]string, len(devsettings.Items))
	for i, it := range devsettings.Items {
		keys[i] = it.Key
	}
	words := strings.Fields("NAME is a plain name (" + strings.Join(keys, ", ") +
		`) or, for anything else, the Rockbox setting name as in config.cfg ("start in screen").` +
		" Quote names and values with spaces.")
	var b, line strings.Builder
	for _, w := range words {
		if line.Len() > 0 && line.Len()+1+len(w) > 80 {
			b.WriteString(line.String() + "\n")
			line.Reset()
		}
		if line.Len() > 0 {
			line.WriteByte(' ')
		}
		line.WriteString(w)
	}
	b.WriteString(line.String())
	return b.String()
}

// splitDevice takes --device PATH and --card NAME (or --device=PATH,
// --card=NAME) from anywhere in args.
func splitDevice(args []string) (dev, card string, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--device" || a == "-device" || a == "--card" || a == "-card":
			if i+1 >= len(args) {
				return "", "", nil, fmt.Errorf("%s needs a value", a)
			}
			if strings.HasSuffix(a, "card") {
				card = args[i+1]
			} else {
				dev = args[i+1]
			}
			i++
		case strings.HasPrefix(a, "--device="):
			dev = strings.TrimPrefix(a, "--device=")
		case strings.HasPrefix(a, "--card="):
			card = strings.TrimPrefix(a, "--card=")
		default:
			rest = append(rest, a)
		}
	}
	return dev, card, rest, nil
}

// settingsTarget is the card whose settings a command reads or changes:
// on the card, or this computer's copy while it isn't plugged in (B1-T54).
type settingsTarget struct {
	ps       known.PlayerSettings
	id, name string
}

// pendingNote is how a queued change is described.
func (t *settingsTarget) pendingNote() string {
	if t.ps.Unplugged() {
		return "saved on this computer: written to " + t.name + " at its next sync"
	}
	return "pending: the player applies it on its next boot or when you unplug it"
}

func settingsCmd(args []string) error { return settingsRun(os.Stdout, args) }

func settingsRun(w io.Writer, args []string) error {
	devPath, cardName, args, err := splitDevice(args)
	if err != nil {
		return err
	}
	sub := "list"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	if sub == "help" || sub == "-h" || sub == "--help" {
		fmt.Fprint(w, settingsUsage)
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	mount, card, err := pickCard(cfg, devPath, cardName)
	if err != nil {
		return err
	}
	switch sub {
	case "status", "pull", "push":
		if mount == "" {
			return fmt.Errorf("%s isn't plugged in: its shared settings are on the card", card.Name)
		}
		return sharedSettings(w, cfg, mount, sub, args)
	}
	t := &settingsTarget{}
	switch {
	case mount != "":
		t.ps, t.name = known.OnCard(mount), deviceName(mount)
		if d, err := config.LoadDevice(mount); err == nil {
			t.id = d.ID
		}
	default:
		t.ps, t.id, t.name = known.Unplugged{R: cardsRegistry(), ID: card.ID}, card.ID, card.Name
		fmt.Fprintf(w, "%s isn't plugged in: this computer's copy of its settings (last seen %s).\n",
			card.Name, card.LastSeen.Local().Format("2 Jan 15:04"))
	}
	need := func(n int, what string) error {
		if len(args) != n {
			return fmt.Errorf("usage: quaver settings %s %s", sub, what)
		}
		return nil
	}
	switch sub {
	case "list", "ls":
		return settingsList(w, t)
	case "get":
		if err := need(1, "NAME"); err != nil {
			return err
		}
		return settingsGet(w, t, args[0])
	case "set":
		if len(args) < 2 {
			return errors.New("usage: quaver settings set NAME VALUE")
		}
		name, err := devsettings.Resolve(args[0])
		if err != nil {
			return err
		}
		val := strings.Join(args[1:], " ")
		if err := t.ps.Queue(devsettings.File{{Name: name, Value: val}}); err != nil {
			return err
		}
		s, err := t.ps.Read()
		if err != nil {
			return err
		}
		if v, pending, _ := s.Value(name); pending {
			fmt.Fprintf(w, "%s: %s (%s)\n", label(name), show(name, v), t.pendingNote())
		} else {
			fmt.Fprintf(w, "%s: %s (the player already has this; nothing queued)\n", label(name), show(name, v))
		}
		return nil
	case "discard":
		var names []string
		for _, a := range args {
			n, err := devsettings.Resolve(a)
			if err != nil {
				return err
			}
			names = append(names, n)
		}
		if err := t.ps.Discard(names...); err != nil {
			return err
		}
		fmt.Fprintln(w, "Discarded.")
		return nil
	case "export":
		if err := need(1, "FILE"); err != nil {
			return err
		}
		s, err := t.ps.Read()
		if err != nil {
			return err
		}
		n, err := devsettings.WriteExport(s.Effective(), args[0], t.name)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Wrote %d settings to %s.\n", n, args[0])
		return nil
	case "import":
		if err := need(1, "FILE"); err != nil {
			return err
		}
		f, skipped, err := devsettings.Collect(args[0])
		printSkipped(w, skipped)
		if err == nil {
			err = t.ps.Queue(f)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Queued %d settings (%s).\n", len(f), t.pendingNote())
		return nil
	case "save-profile":
		s, err := t.ps.Read()
		if err != nil {
			return err
		}
		p := devsettings.ProfilePath(t.id)
		n, err := devsettings.WriteExport(s.Effective(), p, t.name)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Saved %d settings of %s to %s.\n", n, t.name, p)
		return nil
	case "restore-profile":
		f, skipped, err := devsettings.Collect(devsettings.ProfilePath(t.id))
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no saved settings for %s on this computer (save them first)", t.name)
		}
		printSkipped(w, skipped)
		if err == nil {
			err = t.ps.Queue(f)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Queued %d saved settings for %s (%s).\n", len(f), t.name, t.pendingNote())
		return nil
	}
	fmt.Fprint(w, settingsUsage)
	return fmt.Errorf("unknown settings command %q", sub)
}

func printSkipped(w io.Writer, skipped []devsettings.Skipped) {
	for _, s := range skipped {
		fmt.Fprintf(w, "  skipped %s: %s\n", s.Name, s.Reason)
	}
}

func deviceName(mount string) string {
	if d, err := config.LoadDevice(mount); err == nil && d.Name != "" {
		return d.Name
	}
	return mount
}

func label(name string) string {
	if it, ok := devsettings.LookupItem(name); ok {
		return it.Title() // B1-T90: "Pomodoro › Maximum"
	}
	return name
}

func show(name, v string) string {
	if it, ok := devsettings.LookupItem(name); ok {
		return it.Show(v)
	}
	return v
}

func settingsGet(w io.Writer, t *settingsTarget, name string) error {
	n, err := devsettings.Resolve(name)
	if err != nil {
		return err
	}
	s, err := t.ps.Read()
	if err != nil {
		return err
	}
	v, pending, set := s.Value(n)
	switch {
	case pending:
		fmt.Fprintf(w, "%s (pending)\n", show(n, v))
	case set:
		fmt.Fprintln(w, show(n, v))
	default:
		if it, ok := devsettings.LookupItem(n); ok {
			fmt.Fprintf(w, "%s (default)\n", it.Show(it.Default))
		} else {
			fmt.Fprintln(w, "(default: not in the player's config.cfg)")
		}
	}
	return nil
}

func settingsList(w io.Writer, t *settingsTarget) error {
	s, err := t.ps.Read()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s\n", t.name)
	if a, err := t.ps.Applied(); err == nil && a != nil {
		fmt.Fprintln(w, a.Summary())
		for _, r := range a.Rejected {
			fmt.Fprintf(w, "  rejected %s: %s\n", r.Name, r.Reason)
		}
	}
	sec := ""
	shown := map[string]bool{}
	get := func(n string) string {
		v, _, set := s.Value(n)
		if !set {
			if it, ok := devsettings.LookupItem(n); ok {
				return it.Default
			}
		}
		return v
	}
	for _, it := range devsettings.Items {
		shown[it.Name] = true
		if !it.Visible(get) {
			continue
		}
		if it.Section != sec {
			sec = it.Section
			fmt.Fprintf(w, "\n%s\n", sec)
		}
		shown[it.Name] = true
		v, pending, set := s.Value(it.Name)
		note := ""
		switch {
		case pending:
			note = "  (pending)"
		case !set:
			v, note = it.Default, "  (default)"
		}
		fmt.Fprintf(w, "  %-22s %-14s %s%s\n", it.Label, it.Key, it.Show(v), note)
	}
	var other devsettings.File
	for _, e := range s.Effective() {
		if !shown[e.Name] {
			other = append(other, e)
		}
	}
	if len(other) > 0 {
		fmt.Fprintf(w, "\nAdvanced (Rockbox names)\n")
		for _, e := range other {
			note := ""
			if _, p, _ := s.Value(e.Name); p {
				note = "  (pending)"
			}
			fmt.Fprintf(w, "  %-37s %s%s\n", e.Name, e.Value, note)
		}
	}
	switch {
	case len(s.Pending) > 0 && t.ps.Unplugged():
		fmt.Fprintf(w, "\n%d change%s pending: written to %s at its next sync, then the player applies them on its next boot.\n",
			len(s.Pending), map[bool]string{true: "", false: "s"}[len(s.Pending) == 1], t.name)
	case len(s.Pending) > 0:
		fmt.Fprintf(w, "\n%d change%s pending: the player applies them on its next boot or when you unplug it.\n",
			len(s.Pending), map[bool]string{true: "", false: "s"}[len(s.Pending) == 1])
	}
	return nil
}
