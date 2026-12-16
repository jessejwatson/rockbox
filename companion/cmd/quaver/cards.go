// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"strings"
	"time"

	"quaver/internal/agent"
	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/known"
	qsync "quaver/internal/sync"
)

// cardsRegistry is this computer's list of cards (tests point it elsewhere).
var cardsRegistry = known.Default

// localMount is auto-mount in this process (B1-T70): on Linux with
// agent.auto_mount on, the terminal UI and the commands that look for
// cards mount the card themselves when the agent isn't running (tests
// replace it).
var localMount = func(cfg *config.Config) *device.LocalMount {
	return device.NewLocalMount(runtime.GOOS, cfg.Agent.AutoMount, agent.Running)
}

// findCards mounts the cards nothing mounted (localMount), then finds the
// cards, and returns the roots it looked in and the mounter (for why
// there's none: NoCards).
func findCards(cfg *config.Config) ([]device.Card, []string, *device.LocalMount) {
	l := localMount(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	l.Scan(ctx)
	roots := append(device.Roots(cfg.Agent.WatchPaths), l.Roots()...)
	return device.Detect(roots), roots, l
}

// pickCard is --device PATH, --card NAME-OR-ID (B1-T54) or the single
// managed card plugged in. For a known card that isn't plugged in, mount
// is "" and card is this computer's record of it. A card found is recorded
// in the list of cards, and settings saved for it while it was unplugged
// are written to it (known.Registry.Observe).
func pickCard(cfg *config.Config, path, name string) (mount string, card *known.Card, err error) {
	reg := cardsRegistry()
	if path != "" && name != "" {
		return "", nil, errors.New("give --device or --card, not both")
	}
	var log *slog.Logger // where a card's changed device.yaml is noted
	if lg, closeLog, err := qsync.NewLogger(nil); err == nil {
		defer closeLog()
		log = lg
	}
	if name == "" {
		if mount, err = pickDevice(cfg, path); err != nil {
			return "", nil, err
		}
		reg.Observe([]string{mount}, log)
		if d, err := config.LoadDevice(mount); err == nil {
			card, _ = reg.Get(d.ID)
		}
		return mount, card, nil
	}
	if card, err = reg.Find(name); err != nil {
		return "", nil, err
	}
	// plugged in, wherever it's mounted now
	found, _, _ := findCards(cfg)
	for _, c := range found {
		if d, err := config.LoadDevice(c.Mount); c.Managed && err == nil && d.ID == card.ID {
			reg.Observe([]string{c.Mount}, log)
			card, _ = reg.Get(card.ID)
			return c.Mount, card, nil
		}
	}
	return "", card, nil
}

// pickMount is pickCard for commands that need the card plugged in.
func pickMount(cfg *config.Config, path, name string) (string, error) {
	mount, card, err := pickCard(cfg, path, name)
	if err == nil && mount == "" {
		err = fmt.Errorf("%s isn't plugged in (last seen %s). Plug it in; quaver settings --card %q changes its player settings for its next sync",
			card.Name, card.LastSeen.Local().Format("2 Jan 15:04"), card.Name)
	}
	return mount, err
}

const cardsUsage = `Usage: quaver cards [list | remove NAME-OR-ID [--yes]]

  (none) | list         every card this computer has seen: plugged in or when
                        it was last seen, its last sync, and changes saved for
                        its next sync
  remove NAME-OR-ID     forget a card on this computer (and the changes saved
                        for it here); the card itself isn't changed
`

func cardsCmd(w io.Writer, in io.Reader, args []string) error {
	sub := "list"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	reg := cardsRegistry()
	switch sub {
	case "list", "ls":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		var mounts []string
		found, roots, l := findCards(cfg)
		for _, c := range found {
			mounts = append(mounts, c.Mount)
		}
		for _, n := range reg.Observe(mounts, nil) {
			fmt.Fprintln(w, n)
		}
		if err := printCards(w, reg, mounts, time.Now()); err != nil {
			return err
		}
		if len(found) == 0 { // why none is plugged in (B1-T70)
			fmt.Fprintln(w, l.NoCards(roots))
		}
		return nil
	case "remove", "rm", "forget":
		yes := false
		var rest []string
		for _, a := range args {
			if a == "--yes" || a == "-y" {
				yes = true
			} else {
				rest = append(rest, a)
			}
		}
		if len(rest) != 1 {
			return errors.New("usage: quaver cards remove NAME-OR-ID [--yes]")
		}
		c, err := reg.Find(rest[0])
		if err != nil {
			return err
		}
		if !yes {
			fmt.Fprintf(w, "Remove %s (%s) from this computer? Its settings saved here go too; the card isn't changed. [y/N] ", c.Name, c.ID)
			line, _ := bufio.NewReader(in).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
				fmt.Fprintln(w, "Kept.")
				return nil
			}
		}
		if err := reg.Forget(c.ID); err != nil {
			return err
		}
		fmt.Fprintf(w, "Removed %s from this computer.\n", c.Name)
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(w, cardsUsage)
		return nil
	}
	fmt.Fprint(w, cardsUsage)
	return fmt.Errorf("unknown cards command %q", sub)
}

// printCards lists the known cards, plugged in (mounted at one of mounts)
// or not.
func printCards(w io.Writer, reg *known.Registry, mounts []string, now time.Time) error {
	cs, err := reg.Cards()
	if err != nil {
		return err
	}
	if len(cs) == 0 {
		fmt.Fprintln(w, "No cards yet: plug one in.")
	}
	on := map[string]bool{}
	for _, m := range mounts {
		on[m] = true
	}
	for _, c := range cs {
		where := "plugged in at " + c.Mount
		if !on[c.Mount] {
			where = "last seen " + c.LastSeen.Local().Format("2 Jan 15:04")
		}
		last := "never synced"
		if !c.LastSync.IsZero() {
			last = "synced " + c.LastSync.Local().Format("2 Jan 15:04")
		}
		if c.LastResult != "" {
			last += " (" + c.LastResult + ")"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", c.Name, c.ID, where, last)
		if c.HasPending() {
			var what []string
			for _, f := range c.Pending.Fields {
				what = append(what, known.FieldLabel(f))
			}
			for _, s := range c.Pending.Player {
				what = append(what, s.Name)
			}
			fmt.Fprintf(w, "  saved for its next sync: %s\n", strings.Join(what, ", "))
		}
	}
	return nil
}
