// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
	"quaver/internal/profile"
)

const profileUsage = `Usage: quaver profile [--device PATH | --card NAME] [command]

A profile is one computer's own settings: whether it syncs by itself, its
folders, its briefing schedule, the programs its briefing runs, where its
updates come from. Each computer has one, kept on the player in the encrypted
vault (quaver vault help). A profile from another computer is never used here
until you enable it.

  (none) | list           the profiles on the player, and which computers use them
  show NAME               what's in one, and what it would change here
  enable NAME [--yes]     use it on this computer, after showing what changes;
                          your settings until now stay in the profile you had
  new NAME                a profile of its own for this computer, with the
                          settings it has now
  copy NAME NEW-NAME      copy one; it isn't enabled
  rename NAME NEW-NAME
  delete NAME [--yes]     a computer that uses it keeps its settings, in a new
                          profile

NAME is a profile's name, or the start of its id when two have the same.
Computers with the same profile share it: a change on one reaches the others.
`

// profileRun finds the card, then runs the command on it.
func profileRun(w io.Writer, args []string) error {
	dev, card, args, err := splitDevice(args)
	if err != nil {
		return err
	}
	if len(args) > 0 && slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		fmt.Fprint(w, profileUsage)
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	mount, c, err := pickCard(cfg, dev, card)
	if err != nil {
		return err
	}
	if mount == "" {
		return fmt.Errorf("%s isn't plugged in: the profiles are on the card", c.Name)
	}
	return profileCmd(w, mount, args)
}

func profileCmd(w io.Writer, mount string, args []string) error {
	sub := "list"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	yes := false
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool {
		is := a == "--yes" || a == "-yes"
		yes = yes || is
		return is
	})
	want := map[string]int{"list": 0, "show": 1, "enable": 1, "new": 1, "copy": 2, "rename": 2, "delete": 1}
	switch n, ok := want[sub]; {
	case !ok:
		return fmt.Errorf("unknown command %q: quaver profile help", sub)
	case len(args) != n:
		return fmt.Errorf("quaver profile %s takes %d names: quaver profile help", sub, n)
	case yes && sub != "enable" && sub != "delete":
		return fmt.Errorf("quaver profile %s doesn't ask: leave --yes out", sub)
	}
	st := &cardsettings.Store{}
	switch sub {
	case "list":
		ps, err := st.Profiles(mount)
		if err != nil {
			return err
		}
		printProfiles(w, ps)
	case "show":
		o, err := st.Offer(mount, args[0])
		if err != nil {
			return err
		}
		printProfile(w, o)
		printOffer(w, o)
	case "enable":
		return enableProfile(w, st, mount, args[0], yes)
	case "new":
		if _, err := st.NewProfile(mount, args[0]); err != nil {
			return err
		}
		fmt.Fprintf(w, "This computer now has its own profile, %s. Nothing about how it works changed.\n", args[0])
	case "copy":
		if _, err := st.CopyProfile(mount, args[0], args[1]); err != nil {
			return err
		}
		fmt.Fprintf(w, "Copied to %s. To use it here: quaver profile enable %q\n", args[1], args[1])
	case "rename":
		if _, err := st.RenameProfile(mount, args[0], args[1]); err != nil {
			return err
		}
		fmt.Fprintf(w, "Renamed to %s.\n", args[1])
	case "delete":
		o, err := st.Offer(mount, args[0])
		if err != nil {
			return err
		}
		if !yes && !o.Current { // its own is refused below
			fmt.Fprintf(w, "Delete the profile %s from the player?\n", o.Profile.Name)
			if len(o.Others) > 0 {
				fmt.Fprintf(w, "%s will keep the settings, in a new profile.\n", strings.Join(o.Others, ", "))
			}
			if !confirm(w) {
				return errors.New("nothing was deleted")
			}
		}
		if _, err := st.DeleteProfile(mount, o.Profile.ID); err != nil {
			return err
		}
		fmt.Fprintf(w, "Deleted %s.\n", o.Profile.Name)
	}
	return nil
}

func enableProfile(w io.Writer, st *cardsettings.Store, mount, name string, yes bool) error {
	o, err := st.Offer(mount, name)
	if err != nil {
		return err
	}
	if o.Current && len(o.Changes) == 0 {
		fmt.Fprintf(w, "This computer uses %s already.\n", o.Profile.Name)
		return nil
	}
	printOffer(w, o)
	if !yes && !confirm(w) {
		return errors.New("nothing was changed")
	}
	if _, err := st.Enable(mount, o); err != nil {
		return err
	}
	fmt.Fprintf(w, "This computer now uses %s.\n", o.Profile.Name)
	return nil
}

func printProfiles(w io.Writer, ps *cardsettings.Profiles) {
	names := map[string]int{}
	for _, p := range ps.List {
		names[strings.ToLower(p.Name)]++
	}
	for _, p := range ps.List {
		mark, name := " ", p.Name
		if p.ID == ps.Enabled {
			mark = "*"
		}
		if names[strings.ToLower(p.Name)] > 1 {
			name += " (" + p.Short() + ")"
		}
		used := "not used"
		var by []string
		if _, here := p.UsedBy[ps.Computer]; here {
			by = append(by, "this computer")
		}
		if by = append(by, p.Others(ps.Computer)...); len(by) > 0 {
			used = "used by " + strings.Join(by, ", ")
		}
		fmt.Fprintf(w, "%s %s: %s, changed %s\n", mark, name, used, p.Changed.Local().Format("2 Jan 15:04"))
	}
	if n := ps.WaitingNote(); n != "" {
		fmt.Fprintln(w, n)
	}
}

// printProfile lists everything in a profile.
func printProfile(w io.Writer, o *cardsettings.Offer) {
	fmt.Fprintf(w, "%s (%s)\n", o.Profile.Name, o.Profile.Short())
	for _, c := range profile.Preview(nil, o.Profile.Values) {
		if c.To != "" {
			fmt.Fprintf(w, "  %s: %s\n", c.Label, c.To)
		}
	}
	fmt.Fprintln(w)
}

// printOffer says what enabling it changes here, the serious things first.
func printOffer(w io.Writer, o *cardsettings.Offer) {
	switch {
	case len(o.Changes) == 0 && o.Current:
		fmt.Fprintln(w, "This computer uses it.")
	case len(o.Changes) == 0:
		fmt.Fprintf(w, "Enabling %s changes no setting on this computer.\n", o.Profile.Name)
	case o.Current:
		fmt.Fprintf(w, "Another computer changed %s. Waiting for your OK on this one:\n", o.Profile.Name)
	default:
		fmt.Fprintf(w, "Enabling %s changes this on this computer:\n", o.Profile.Name)
	}
	kind := profile.Kind(-1)
	for _, c := range o.Changes {
		if c.Kind != kind {
			kind = c.Kind
			fmt.Fprintf(w, "\n%s\n", kind)
		}
		fmt.Fprintf(w, "  %s\n", c)
	}
	if len(o.Changes) > 0 {
		fmt.Fprintln(w)
	}
	for _, m := range o.Missing {
		fmt.Fprintf(w, "Note: %s. The setting is kept.\n", m)
	}
	if len(o.Others) > 0 && !o.Current {
		fmt.Fprintf(w, "Shared with %s: a change on one reaches the others.\n", strings.Join(o.Others, ", "))
		if o.Scheduled {
			fmt.Fprintln(w, "It has a briefing schedule: each of these computers would make the briefing, and the first one that day goes on the player.")
		}
	}
}
