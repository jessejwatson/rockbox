// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/firmware"
	"quaver/internal/keychain"
	qsync "quaver/internal/sync"
)

// socketPath is the control socket (tests point it elsewhere).
var socketPath = control.SocketPath

// ownerConfig is how this process runs syncs when it's the owner (the agent,
// or quaver sync with no agent running).
func ownerConfig(cfg *config.Config, log *slog.Logger) control.Config {
	return control.Config{
		Open: func(ctx context.Context, mount string) (*qsync.Session, error) {
			// the card's settings first (DB-T08): this sync uses them
			mergeSettings(mount, log)
			dev, err := config.LoadDevice(mount)
			if err != nil {
				return nil, err
			}
			c, err := qsync.ClientFor(cfg.Current(), keychain.Default, dev)
			if err != nil {
				return nil, err
			}
			sch := briefingScheduler(log) // DB-T07
			return qsync.Open(ctx, mount, c, qsync.Deps{Log: log, UpdateFirmware: firmware.Hook(log),
				Podcasts: qsync.PodcastsFromDisk(), Cards: cardsRegistry(), Briefing: briefingForSync(),
				BriefingSchedule: sch, BriefingReady: sch.ReadyFor}, false) // B1-T40: the subscriptions as they are now; B1-T54
		},
		Notify: cfg.Agent.Notify,
		Log:    log,
	}
}

// stdin is where quaver sync reads its confirmation (tests replace it).
var stdin io.Reader = os.Stdin

// syncViaOwner runs (or follows) the sync on mount through the owner (B1-T10):
// the agent if it runs, else this process, serving the socket meanwhile.
// It prints the plan and progress; yes skips the confirmation. Ctrl-C (ctx)
// stops a sync this process owns, cleanly; one the agent owns carries on.
func syncViaOwner(ctx context.Context, w io.Writer, conn *control.Conn, mount string, yes bool) (*qsync.Result, error) {
	s, err := conn.Sync(mount, !yes)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if !s.Started {
		fmt.Fprintf(w, "%s: a sync is already running (%s, pid %d); following it (ctrl-c stops watching, not the sync).\n",
			mount, ownerName(s.Owner.Kind), s.Owner.PID)
	}
	frames := make(chan control.Frame, 16)
	var lost error
	go func() {
		_, lost = control.Wait(s, func(f control.Frame) { frames <- f })
		close(frames)
	}()
	planned, last := false, qsync.Event{}
	for {
		var f control.Frame
		var ok bool
		select {
		case f, ok = <-frames:
			if !ok {
				return nil, fmt.Errorf("lost the owner of the sync: %v", lost)
			}
		case <-ctx.Done():
			if conn.Local != nil {
				fmt.Fprintln(w, "\nStopping the sync (progress is saved)…")
				conn.Stop(mount)
				for range frames { // to its last frame
				}
				return nil, qsync.ErrStopped
			}
			fmt.Fprintln(w, "\nStopped watching; the sync carries on.")
			return nil, ctx.Err()
		}
		st := f.Status
		if f.End && f.Locked != nil {
			dev, _ := config.LoadDevice(mount)
			if dev != nil {
				followBackground(ctx, w, dev.ID, mount, 500*time.Millisecond)
			}
			return nil, fmt.Errorf("%w (pid %d on %s)", device.ErrLocked, f.Locked.PID, f.Locked.Host)
		}
		if !planned && st.Plan != nil {
			planHeader(w, mount, st.Plan)
			planned = true
		}
		if f.Await && s.Started {
			if !confirm(w) {
				conn.Cancel(mount)
				return nil, errors.New("cancelled")
			}
			if err := conn.Confirm(mount); err != nil {
				return nil, err
			}
		}
		if st.Stage == qsync.StagePaused {
			if p := (qsync.Event{Phase: qsync.PhasePaused, File: st.Note}); p != last {
				printEvent(w, p)
				last = p
			}
		} else if st.Event != last && st.Event.Phase != "" {
			printEvent(w, st.Event)
			last = st.Event
		}
		if f.End {
			if st.Err != "" {
				if strings.Contains(st.Err, qsync.ErrStopped.Error()) {
					return st.Result, qsync.ErrStopped
				}
				return st.Result, errors.New(st.Err)
			}
			if !s.Started && st.Result != nil {
				fmt.Fprintf(w, "\nThe sync is done: %s\n", st.Result)
				return nil, nil
			}
			return st.Result, nil
		}
	}
}

func confirm(w io.Writer) bool {
	fmt.Fprint(w, "Continue? [y/N] ")
	line, _ := bufio.NewReader(stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

func ownerName(kind string) string {
	switch kind {
	case "agent":
		return "the background agent"
	case "tui":
		return "the terminal UI"
	}
	return "another quaver sync"
}
