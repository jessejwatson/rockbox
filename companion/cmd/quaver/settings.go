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
)

const settingsUsageText = `Usage: quaver settings [--device PATH] [command]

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

// splitDevice takes --device PATH (or --device=PATH) from anywhere in args.
func splitDevice(args []string) (dev string, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--device" || a == "-device":
			if i+1 >= len(args) {
				return "", nil, errors.New("--device needs a path")
			}
			dev = args[i+1]
			i++
		case strings.HasPrefix(a, "--device="):
			dev = strings.TrimPrefix(a, "--device=")
		default:
			rest = append(rest, a)
		}
	}
	return dev, rest, nil
}

func settingsCmd(args []string) error { return settingsRun(os.Stdout, args) }

func settingsRun(w io.Writer, args []string) error {
	devPath, args, err := splitDevice(args)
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
	mount, err := pickDevice(cfg, devPath)
	if err != nil {
		return err
	}
	need := func(n int, what string) error {
		if len(args) != n {
			return fmt.Errorf("usage: quaver settings %s %s", sub, what)
		}
		return nil
	}
	switch sub {
	case "list", "ls":
		return settingsList(w, mount)
	case "get":
		if err := need(1, "NAME"); err != nil {
			return err
		}
		return settingsGet(w, mount, args[0])
	case "set":
		if len(args) < 2 {
			return errors.New("usage: quaver settings set NAME VALUE")
		}
		name, err := devsettings.Resolve(args[0])
		if err != nil {
			return err
		}
		val := strings.Join(args[1:], " ")
		if err := devsettings.Queue(mount, devsettings.File{{Name: name, Value: val}}); err != nil {
			return err
		}
		s, err := devsettings.Read(mount)
		if err != nil {
			return err
		}
		if v, pending, _ := s.Value(name); pending {
			fmt.Fprintf(w, "%s: %s (pending: the player applies it on its next boot or when you unplug it)\n", label(name), show(name, v))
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
		if err := devsettings.Discard(mount, names...); err != nil {
			return err
		}
		fmt.Fprintln(w, "Discarded.")
		return nil
	case "export":
		if err := need(1, "FILE"); err != nil {
			return err
		}
		n, err := devsettings.Export(mount, args[0], deviceName(mount))
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Wrote %d settings to %s.\n", n, args[0])
		return nil
	case "import":
		if err := need(1, "FILE"); err != nil {
			return err
		}
		n, skipped, err := devsettings.Import(mount, args[0])
		printSkipped(w, skipped)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Queued %d settings: the player applies them on its next boot or when you unplug it.\n", n)
		return nil
	case "save-profile":
		dev, err := config.LoadDevice(mount)
		if err != nil {
			return err
		}
		p, n, err := devsettings.SaveProfile(mount, dev)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Saved %d settings of %s to %s.\n", n, dev.Name, p)
		return nil
	case "restore-profile":
		dev, err := config.LoadDevice(mount)
		if err != nil {
			return err
		}
		n, skipped, err := devsettings.RestoreProfile(mount, dev)
		printSkipped(w, skipped)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Queued %d saved settings for %s.\n", n, dev.Name)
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
		return it.Label
	}
	return name
}

func show(name, v string) string {
	if it, ok := devsettings.LookupItem(name); ok {
		return it.Show(v)
	}
	return v
}

func settingsGet(w io.Writer, mount, name string) error {
	n, err := devsettings.Resolve(name)
	if err != nil {
		return err
	}
	s, err := devsettings.Read(mount)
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

func settingsList(w io.Writer, mount string) error {
	s, err := devsettings.Read(mount)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s\n", deviceName(mount))
	if a, err := devsettings.ReadApplied(mount); err == nil && a != nil {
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
	if len(s.Pending) > 0 {
		fmt.Fprintf(w, "\n%d change%s pending: the player applies them on its next boot or when you unplug it.\n",
			len(s.Pending), map[bool]string{true: "", false: "s"}[len(s.Pending) == 1])
	}
	return nil
}
