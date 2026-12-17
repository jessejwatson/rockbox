// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	"quaver/internal/agent"
	"quaver/internal/briefing"
	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/usbstatus"
)

// The scheduled briefing (DB-T07): `quaver briefing schedule`, and the
// scheduler the agent runs.

func init() {
	briefingCommands["schedule"] = briefingScheduleCmd
	briefingHelp = append(briefingHelp,
		"  quaver briefing schedule [HH:MM [--days mon-fri] | off]",
		"                                  also make one at a set time, for a card left",
		"                                  plugged in (the agent delivers and ejects it);",
		"                                  without arguments, the schedule and the next run")
}

// agentRunning reports whether the agent runs (tests replace it).
var agentRunning = agent.Running

// briefingScheduler is the scheduler: a delivered card is ejected as a
// sync would (its eject when done).
func briefingScheduler(log *slog.Logger) *briefing.Scheduler {
	return &briefing.Scheduler{Log: log, Env: func() *briefing.Env { return briefingEnv() },
		Eject: func(mount string) error {
			dev, err := config.LoadDevice(mount)
			if err != nil || !dev.EjectWhenDone {
				return nil
			}
			err = device.Eject(mount)
			if errors.Is(err, device.ErrNotEjected) && log != nil {
				log.Info("briefing: unmounted after the delivery, not ejected", "mount", mount, "err", err)
				return nil
			}
			return err
		}}
}

// briefingOnCard has every USB status block say when the next scheduled
// briefing is (DB-T09): the player's Battery Care charges to full before
// it. Set once, as the program starts: syncs run side by side.
func briefingOnCard() {
	sch := briefingScheduler(nil)
	usbstatus.NextBriefing = func(time.Time) time.Time { return sch.NextSeen() }
}

func briefingScheduleCmd(w io.Writer, args []string) error {
	cfg, err := briefing.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		for _, l := range briefingScheduler(nil).Status() {
			fmt.Fprintln(w, l)
		}
		return nil
	}
	if args[0] == "off" {
		if err := cfg.SetSchedule(briefing.Schedule{}); err != nil {
			return err
		}
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Fprintln(w, "No scheduled briefing: one is made only when syncing.")
		return nil
	}
	fs := flag.NewFlagSet("briefing schedule", flag.ContinueOnError)
	fs.SetOutput(w)
	days := fs.String("days", "", "the days: mon-fri, sat,sun, weekdays, weekends (default every day)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected %q (usage: quaver briefing schedule HH:MM [--days mon-fri] | off)", fs.Arg(0))
	}
	at := args[0]
	if len(at) == 4 && at[1] == ':' { // 5:30
		at = "0" + at
	}
	ds, err := briefing.ParseDays(*days)
	if err != nil {
		return err
	}
	s := briefing.Schedule{At: at, Days: ds}
	if err := cfg.SetSchedule(s); err != nil {
		return err
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Fprintf(w, "Scheduled: the briefing is also made at %s.\n", s)
	for _, l := range briefingScheduler(nil).Status() {
		fmt.Fprintln(w, l)
	}
	switch {
	case !cfg.Enabled:
		fmt.Fprintln(w, "The Daily Briefing is off: quaver briefing enable to turn it on.")
	case !agentRunning():
		fmt.Fprintln(w, "The agent makes it, and it isn't running: quaver agent install (Linux) or brew services start quaver (macOS).")
	}
	return nil
}
