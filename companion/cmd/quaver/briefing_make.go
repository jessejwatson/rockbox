// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
	"quaver/internal/config"
	"quaver/internal/device"
	qsync "quaver/internal/sync"
)

// quaver briefing make and remake (DB-T17): a briefing now, without a sync.

// briefingVoices are the speech engines `make` uses (tests set them); nil:
// this computer's.
var briefingVoices func() []voice.Engine

func init() {
	briefingCommands["make"] = func(w io.Writer, args []string) error { return briefingMakeCmd(w, args, false) }
	briefingCommands["remake"] = func(w io.Writer, args []string) error { return briefingMakeCmd(w, args, true) }
	briefingHelp = append(briefingHelp,
		"  quaver briefing make [--force] [--device MOUNT | --card NAME]",
		"                                  make the day's briefing now and put it on the card,",
		"                                  if it isn't there; --force (or remake): a new one in",
		"                                  its place, which the player starts from the beginning")
}

func briefingMakeCmd(w io.Writer, args []string, force bool) error {
	fs := flag.NewFlagSet("briefing make", flag.ContinueOnError)
	fs.SetOutput(w)
	fs.BoolVar(&force, "force", force, "make a new one even if the day's is on the card, in its place")
	dir := fs.String("device", "", "the card's mount point (default: the card plugged in)")
	card := fs.String("card", "", "the card, by name")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("usage: quaver briefing make [--force] [--device MOUNT | --card NAME]")
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	mount, err := pickMount(c, *dir, *card)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	mergeSettings(mount, log) // as a sync does: the card may have newer ones
	cfg, err := briefing.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	last := ""
	deps := qsync.Deps{Log: log, Now: briefingNow, BriefingVoices: briefingVoices, BriefingReady: briefingScheduler(log).ReadyFor,
		Progress: func(e qsync.Event) {
			if l := qsync.BriefingLine(e); e.Phase == qsync.PhaseBriefing && l != last {
				last = l
				fmt.Fprintln(w, l)
			}
		}}
	err = qsync.MakeBriefing(ctx, mount, cfg, deps, briefingEnv(), force)
	switch {
	case errors.Is(err, briefing.ErrMade):
		fmt.Fprintf(w, "Daily Briefing: %v. For a new one: quaver briefing remake\n", err)
		return nil
	case errors.Is(err, device.ErrLocked):
		return errors.New("the card is being synced: try again when it's done")
	case err != nil:
		return err
	}
	if st, err := device.LoadState(mount); err == nil && st.Briefing != nil {
		fmt.Fprintf(w, "On the card: %s. Eject the card before you unplug it.\n", path.Base(st.Briefing.Path))
	}
	return nil
}
