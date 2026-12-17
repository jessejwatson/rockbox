// SPDX-License-Identifier: GPL-2.0-or-later

// Command quaver is the Quaver companion: it syncs a Navidrome library onto a
// Rockbox (Quaver) player's card and installs firmware updates.
package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"quaver/internal/agent"
	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/keychain"
	qsync "quaver/internal/sync"
	"quaver/internal/tui"
	"quaver/internal/usbstatus"
)

// Version is set with -ldflags "-X main.Version=...".
var Version = "dev"

const usage = `Quaver companion %s

Usage:
  quaver                      full-screen terminal UI
  quaver sync [--device PATH | --card NAME] [--dry-run] [--yes]
  quaver sync pause|resume|stop [--device PATH | --card NAME]
                              pause, carry on or stop the sync running on a card
                              (stop --force ends a sync that doesn't answer)
  quaver sync status [--device PATH | --card NAME]
                              the running sync, or how the last one ended and why
  quaver sync status --usb [--device PATH | --card NAME | PATH]
                              the USB status block on the card, decoded: what
                              the player's USB screen reads
  quaver agent                background watcher (run by brew services, or quaver agent install)
  quaver agent install        run it as a service: from boot, without anyone logged in (Linux: systemd)
  quaver agent uninstall|status
  quaver install PATH [--force] [--force-stop-sync] [--zip FILE --sums FILE]
                              copy or update firmware onto a mounted card
  quaver status               list detected devices and the last sync
  quaver eject [--device PATH | --card NAME] [--power-off]
                              unmount and eject the card, as a sync does: the
                              player says it's safe to unplug (--power-off: also
                              power the drive off, Linux)
  quaver cards [list|remove NAME-OR-ID]
                              every card this computer has seen, plugged in or
                              not; remove forgets one here (not on the card)
  quaver settings [--device PATH | --card NAME] [list|get|set|discard|...]
                              the player's own settings (quaver settings help);
                              for a card that isn't plugged in, changes are
                              saved here and written at its next sync
  quaver settings status|pull|push [--device PATH | --card NAME]
                              the companion's settings on the card, shared with
                              your other computers (not passwords: see vault)
  quaver vault [status|create|unlock|change-passphrase|reset|repair|remove-server]
                              passwords and private links, encrypted on the
                              card with a passphrase (quaver vault help)
  quaver profile [list|show|enable|new|copy|rename|delete]
                              each computer's own settings (folders, schedule,
                              programs), kept on the player; another computer
                              can enable them (quaver profile help)
  quaver update-check         check now for a newer quaver (CLI commands say so
                              by themselves: at most once a day, in the background)
  quaver podcast search TERMS | add FEED-URL | import FILE.opml | list
                 | remove NAME-OR-URL
                              podcasts: find and subscribe to shows
                              (quaver podcast help)
  quaver briefing [enable|disable|add|remove|move|set|about|preview|make|list]
                              the Daily Briefing: a spoken episode made once a
                              day, when syncing (quaver briefing help)
  quaver kids [status|list|available|allow|remove|volume|daily|bedtime|pin set]
                              Kids Mode: what a child may play on the player, the
                              limits and the PIN (quaver kids help)
  quaver sounds [list|on|off|add|remove|folder|preview]
                              Sleep & Focus Sounds: noises made by Quaver, and
                              your own, that loop on the player (quaver sounds help)
  quaver config [list|get NAME|set NAME VALUE]
                              the companion's options on this computer, e.g.
                              auto_update_firmware on (quaver config help)
  quaver version
`

func main() {
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	uc := startUpdateCheck(cmd) // B1-T22
	briefingOnCard()            // DB-T09
	code := exitCode(run(args))
	switch cmd {
	case "version", "--version", "-v": // prints it itself
	default:
		printUpdateNotice(os.Stderr, uc, isTerminal(os.Stderr))
	}
	os.Exit(code)
}

// exitCode is the process's exit status for run's error.
func exitCode(err error) int {
	switch {
	case errors.Is(err, errRestart):
		return exitRestart
	case err != nil:
		fmt.Fprintln(os.Stderr, "quaver:", err)
		return 1
	}
	return 0
}

// errRestart ends the agent so that brew services starts it again: after
// an upgrade (B1-T20), or when a quaver of another version asks.
var errRestart = errors.New("restart")

// exitRestart is the agent's exit status for a restart (EX_TEMPFAIL). Not
// 0: brew services' systemd unit (Linux) has Restart=on-failure, so it
// only restarts an agent that exits with an error; launchd's KeepAlive
// (macOS) restarts it whatever the status.
const exitRestart = 75

func run(args []string) error {
	qsync.Version = Version
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		checkAgent(os.Stdout)
		// the podcasts (B1-T40); the card mounted if nothing did (B1-T70)
		return tui.Run(&tui.Env{Cfg: cfg, Version: Version, SelfCheck: selfCheck(), Mount: localMount(cfg),
			Deps: qsync.Deps{Podcasts: qsync.PodcastsFromDisk(), Briefing: briefingForSync()}}) // the card may bring subscriptions (DB-T08)
	case "version", "--version", "-v":
		ch := config.BuildChannel()
		if cfg, err := config.Load(); err == nil {
			ch = cfg.EffectiveChannel()
		}
		fmt.Printf("quaver %s (channel %s)\n", Version, ch)
		fmt.Printf("sync agent: %s\n", agentLine())
		if n := selfCheck().Notice(); n != "" {
			fmt.Println(n)
		}
		return nil
	case "status":
		return status()
	case "sync":
		return syncCmd(args)
	case "agent":
		return agentServiceCmd(args) // B1-T55: install, uninstall, status; none runs it
	case "install":
		return installCmd(args)
	case "settings":
		return settingsCmd(args)
	case "vault":
		return vaultCmd(os.Stdout, args) // SET-T01
	case "cards", "card":
		return cardsCmd(os.Stdout, os.Stdin, args)
	case "eject":
		return ejectCmd(os.Stdout, args)
	case "config":
		return configCmd(args)
	case "podcast", "podcasts":
		return podcastCmd(os.Stdout, args)
	case "briefing":
		return briefingCmd(os.Stdout, args)
	case "kids":
		return kidsCmd(os.Stdout, args) // KM-T03
	case "sounds":
		return soundsCmd(os.Stdout, args) // SFS-T02
	case "profile", "profiles":
		return profileRun(os.Stdout, args) // SET-T02
	case "update-check":
		return updateCheckCmd(os.Stdout)
	case "help", "-h", "--help":
		fmt.Printf(usage, Version)
		return nil
	}
	fmt.Fprintf(os.Stderr, usage, Version)
	return fmt.Errorf("unknown command %q", cmd)
}

func signalCtx() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func status() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cards, roots, lm := findCards(cfg) // B1-T70: mounted if nothing did
	var mounts []string
	for _, c := range cards {
		mounts = append(mounts, c.Mount)
	}
	reg := cardsRegistry()
	for _, n := range reg.Observe(mounts, nil) { // B1-T54
		fmt.Println(n)
	}
	if len(cards) == 0 {
		fmt.Println(lm.NoCards(roots))
	}
	for _, c := range cards {
		name, last := filepath.Base(c.Mount), "never"
		if d, err := config.LoadDevice(c.Mount); err == nil {
			name = d.Name
		}
		if st, err := device.LoadState(c.Mount); err == nil && !st.LastSync.IsZero() {
			last = st.LastSync.Local().Format(time.DateTime)
		}
		free, _ := device.FreeSpace(c.Mount)
		kind := "managed"
		if !c.Managed {
			kind = "not set up (run quaver)"
		}
		fmt.Printf("%s\t%s\t%s\tlast sync %s\t%s free\tfirmware %s\t%s\n", name, c.Mount, kind, last, qsync.HumanBytes(int64(free)), or(c.Firmware, "?"), c.FSType)
		if w := device.FSWarning(c.FSType); w != "" {
			fmt.Println("  " + strings.ReplaceAll(w, "\n", "\n  "))
		}
	}
	if known, err := reg.Cards(); err == nil {
		on := map[string]bool{}
		for _, m := range mounts {
			on[m] = true
		}
		for _, k := range known {
			if on[k.Mount] {
				continue
			}
			line := fmt.Sprintf("%s\tnot plugged in\tlast seen %s", k.Name, k.LastSeen.Local().Format(time.DateTime))
			if k.LastResult != "" {
				line += "\tlast sync: " + k.LastResult
			}
			if k.HasPending() {
				line += "\tchanges saved for its next sync"
			}
			fmt.Println(line)
		}
	}
	fmt.Printf("Servers: %d · agent: %s · log: %s\n", len(cfg.Servers), agentLine(), qsync.LogPath())
	return nil
}

func or(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// pickDevice returns --device or the single managed card.
func pickDevice(cfg *config.Config, path string) (string, error) {
	if path != "" {
		if _, err := os.Stat(config.DevicePath(path)); err != nil {
			return "", fmt.Errorf("%s is not set up for Quaver (no .quaver/device.yaml); run quaver to set it up", path)
		}
		return path, nil
	}
	var managed []string
	found, roots, l := findCards(cfg) // B1-T70: mounted if nothing did
	for _, c := range found {
		if c.Managed {
			managed = append(managed, c.Mount)
		}
	}
	switch {
	case len(found) == 0: // why (B1-T70)
		return "", errors.New(l.NoCards(roots) + "\nOr pass --device PATH.")
	case len(managed) == 0:
		return "", errors.New("no Quaver card found; plug one in or pass --device PATH")
	case len(managed) == 1:
		return managed[0], nil
	}
	return "", fmt.Errorf("several cards found (%s); choose one with --device", strings.Join(managed, ", "))
}

func syncCmd(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case qsync.ReqPause, qsync.ReqResume, qsync.ReqStop:
			return syncControlCmd(args[0], args[1:])
		case "status":
			return syncStatusCmd(os.Stdout, args[1:])
		}
	}
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	devPath := fs.String("device", "", "card mount path")
	cardName := fs.String("card", "", "a card this computer knows, by name or id (quaver cards)")
	dry := fs.Bool("dry-run", false, "print the plan without changing anything")
	yes := fs.Bool("yes", false, "don't ask for confirmation")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	mount, err := pickMount(cfg, *devPath, *cardName)
	if err != nil {
		return err
	}
	if !*dry {
		checkAgent(os.Stdout)
	}
	log, closeLog, err := qsync.NewLogger(nil)
	if err != nil {
		return err
	}
	defer closeLog()
	if !*dry { // DB-T08; a dry run writes nothing
		printNotes(os.Stdout, mergeSettings(mount, log))
		cfg = cfg.Current()
	}
	ctx, stop := signalCtx()
	defer stop()
	var res *qsync.Result
	if *dry { // a dry run changes nothing and locks nothing: no owner needed
		res, err = syncOnce(ctx, cfg, mount, qsync.Deps{Log: log, Progress: cliProgress(os.Stdout),
			Podcasts: qsync.PodcastsFromConfig(cfg), Cards: cardsRegistry(), Briefing: briefingForSync()}, true, *yes, false, true)
	} else {
		// the agent runs it if it's running; else this process, serving the
		// control socket meanwhile (B1-T10)
		conn, cerr := control.Connect(control.Options{Path: socketPath(), Version: Version, Kind: "cli",
			Owner: ownerConfig(cfg, log), Out: os.Stdout})
		if cerr != nil {
			return cerr
		}
		defer func() {
			if conn.Local != nil {
				conn.Local.Shutdown(30 * time.Second)
			}
		}()
		res, err = syncViaOwner(ctx, os.Stdout, conn, mount, *yes)
	}
	fmt.Println()
	if err != nil {
		return err
	}
	printDone(os.Stdout, res)
	return nil
}

// printDone is how `quaver sync` ends: the result, the main problem, and
// every warning (a playlist that isn't yours, a song the server didn't
// star: B1-T18), the same as `quaver sync status` shows.
func printDone(w io.Writer, res *qsync.Result) {
	if res == nil {
		return
	}
	fmt.Fprintln(w, "Done:", res)
	if n := res.FirmwareOutcome(); n != "" { // B1-T24: or why it was skipped
		fmt.Fprintln(w, n)
	}
	if p := res.Problem(); p != nil {
		fmt.Fprintln(w, p.Summary())
	}
	for _, x := range res.Warnings {
		fmt.Fprintln(w, "Warning: "+x.Summary())
	}
	if res.PlayerKept != "" { // USA-T12: the player's newer settings
		fmt.Fprintln(w, "Player settings: "+res.PlayerKept+"; this computer's changes to them were dropped.")
	}
	if res.PodcastNote != "" { // B1-T45
		fmt.Fprintln(w, "Podcasts: none, because "+res.PodcastNote+".")
	}
	if res.Tip != "" { // B1-T40: once, never a notification
		fmt.Fprintln(w, res.Tip)
	}
}

// syncStatusCmd prints a card's running sync, or how its last one ended:
// the cause, count, first example and next step (B1-T12).
func syncStatusCmd(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("sync status", flag.ContinueOnError)
	devPath := fs.String("device", "", "card mount path")
	cardName := fs.String("card", "", "a card this computer knows, by name or id (quaver cards)")
	usb := fs.Bool("usb", false, "print the USB status block on the card: what the player's USB screen reads (also takes a card path or a block file)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if *usb {
		if *cardName != "" {
			if *devPath, err = pickMount(cfg, "", *cardName); err != nil {
				return err
			}
		}
		return usbStatusCmd(w, *devPath, fs.Arg(0))
	}
	// a card that isn't plugged in: how its last sync ended (B1-T54)
	mount, card, err := pickCard(cfg, *devPath, *cardName)
	if err != nil {
		return err
	}
	id := ""
	if mount == "" {
		mount, id = card.Mount, card.ID
	} else {
		dev, err := config.LoadDevice(mount)
		if err != nil {
			return err
		}
		id = dev.ID
	}
	st, err := qsync.ReadStatus(id)
	if err != nil {
		return err
	}
	printSyncStatus(w, mount, st, time.Now())
	printFirmwareAuto(w, cfg, time.Now())
	return nil
}

// usbStatusCmd is `quaver sync status --usb [--device PATH | PATH]`
// (B1-T19): the block on the card, decoded, so you can check what the
// player's USB screen should be showing. PATH is a card, or a block file
// (a copy, or a sample).
func usbStatusCmd(w io.Writer, devPath, arg string) error {
	target := cmp.Or(arg, devPath)
	if fi, err := os.Stat(target); target != "" && err == nil && !fi.IsDir() {
		return printUSBBlock(w, target)
	}
	if target == "" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if target, err = pickDevice(cfg, ""); err != nil {
			return err
		}
	}
	return printUSBBlock(w, usbstatus.Path(target))
}

// printUSBBlock prints the block in a file, field by field.
func printUSBBlock(w io.Writer, path string) error {
	b, seq, raw, err := usbstatus.Read(path)
	switch {
	case errors.Is(err, usbstatus.ErrNotBlock):
		fmt.Fprintf(w, "%s: not a status block (magic %q, version %d): the player shows Connected\n", path, raw[:4], raw[4])
		return nil
	case err != nil:
		fmt.Fprintf(w, "%s: %v. The companion doesn't write the USB screen's progress to this card.\n", path, err)
		return nil
	}
	fmt.Fprintf(w, "%s\n", path)
	fmt.Fprintf(w, "  magic    %s\n", raw[:4])
	fmt.Fprintf(w, "  version  %d\n", raw[4])
	fmt.Fprintf(w, "  state    %s (%d)\n", b.State, uint8(b.State))
	fmt.Fprintf(w, "  seq      %d\n", seq)
	fmt.Fprintf(w, "  percent  %d.%02d%%\n", b.Percent/100, b.Percent%100)
	fmt.Fprintf(w, "  files    %d of %d\n", b.FilesDone, b.FilesTotal)
	fmt.Fprintf(w, "  bytes    %d of %d\n", b.BytesDone, b.BytesTotal)
	fmt.Fprintf(w, "  title    %s\n", b.Title)
	fmt.Fprintf(w, "  message  %s\n", b.Message)
	return nil
}

// printSyncStatus is what `quaver sync status` prints.
func printSyncStatus(w io.Writer, mount string, st *qsync.Status, now time.Time) {
	switch {
	case st == nil:
		fmt.Fprintf(w, "%s: no sync has run from this computer yet.\n", mount)
	case st.Live(now) && st.UpdatingFirmware(): // B1-T56: the ProgressLine says it
		fmt.Fprintf(w, "%s: sync (pid %d, started %s): %s\n", mount, st.PID, st.Started.Local().Format(time.Kitchen), st.ProgressLine())
	case st.Live(now):
		fmt.Fprintf(w, "%s: syncing (pid %d, started %s): %s\n", mount, st.PID, st.Started.Local().Format(time.Kitchen), st.ProgressLine())
	case !st.Finished:
		fmt.Fprintf(w, "%s: the last sync (started %s) stopped without finishing. Log: %s\n",
			mount, st.Started.Local().Format("2 Jan 15:04"), qsync.LogPath())
	default:
		fmt.Fprintf(w, "%s: last sync %s\n%s\n", mount, st.Updated.Local().Format("2 Jan 15:04"), st.Outcome())
		if st.Problem != nil {
			fmt.Fprintf(w, "Details are in the log, marked %q: %s\n", string(st.Problem.Cause)+" problem", qsync.LogPath())
		}
	}
}

// cliProgress prints a sync's events, at most 5 a second.
func cliProgress(w io.Writer) func(qsync.Event) {
	last := time.Time{}
	return func(e qsync.Event) {
		if time.Since(last) < 200*time.Millisecond && e.Phase != "done" && e.Phase != qsync.PhasePaused {
			return
		}
		last = time.Now()
		printEvent(w, e)
	}
}

// printEvent prints one progress line (over the previous one), headed as
// the player's USB screen is (B1-T56): "Updating firmware" while the
// automatic update installs, "Paused", else "Syncing".
func printEvent(w io.Writer, e qsync.Event) {
	const syncing = "\r\033[KSyncing: "
	switch e.Phase {
	case qsync.PhasePaused:
		if e.File == "" {
			fmt.Fprint(w, "\r\033[KPaused")
		} else {
			fmt.Fprintf(w, "\r\033[KPaused for %s", e.File)
		}
	case "download":
		fmt.Fprintf(w, syncing+"%sdownload %d/%d  %s  %s", overall(e), e.Done, e.Total, qsync.HumanBytes(e.Bytes), e.File)
	case qsync.PhaseFirmware:
		if e.File == "" {
			fmt.Fprint(w, syncing+"checking for new firmware…")
		} else { // B1-T53: installing
			fmt.Fprint(w, "\r\033[K"+qsync.FirmwareUpdating+" "+progressLine(e.Percent, e.File))
		}
	case "upload", "plan":
		fmt.Fprintf(w, syncing+"%s…", e.Phase)
	case "playlists":
		fmt.Fprintf(w, syncing+"%splaylists…", overall(e))
	case qsync.PhaseBriefing:
		fmt.Fprint(w, syncing+overall(e)+qsync.BriefingLine(e))
	default:
		fmt.Fprintf(w, syncing+"%s%s %d/%d %s", overall(e), e.Phase, e.Done, e.Total, e.File)
	}
}

// overall is the whole sync's percent (DB-T15), "42%  ", or "" before
// it's known.
func overall(e qsync.Event) string {
	if e.Overall <= 0 {
		return ""
	}
	return fmt.Sprintf("%d%%  ", e.Overall/100)
}

// planHeader is what `quaver sync` prints once the plan is ready.
func planHeader(w io.Writer, mount string, in *qsync.PlanInfo) {
	fmt.Fprintf(w, "\r\033[K%s: uploaded %d scrobbles, starred %d, unstarred %d\n%s", mount, in.Scrobbles, in.Starred, in.Unstarred, in.Summary())
}

// syncOnce runs one full sync; yes=false asks on stdin. If another sync
// holds the card, follow prints its plan and progress until it ends (the
// error is still ErrLocked); without follow it only says who holds it.
func syncOnce(ctx context.Context, cfg *config.Config, mount string, deps qsync.Deps, dry, yes, notify, follow bool) (*qsync.Result, error) {
	dev, err := config.LoadDevice(mount)
	if err != nil {
		return nil, err
	}
	c, err := qsync.ClientFor(cfg, keychain.Default, dev)
	if err != nil {
		return nil, err
	}
	s, err := qsync.Open(ctx, mount, c, deps, dry)
	if errors.Is(err, device.ErrLocked) {
		if follow {
			followBackground(ctx, os.Stdout, dev.ID, mount, 500*time.Millisecond)
		} else {
			printBackground(os.Stdout, dev.ID, mount)
		}
	}
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if err := s.Prepare(ctx); err != nil {
		if notify && !dry {
			s.Finish(true, nil, err)
		}
		return nil, err
	}
	r := s.Result
	fmt.Printf("\r\033[K%s: uploaded %d scrobbles, starred %d, unstarred %d\n%s", mount, r.Scrobbles.Submitted, r.Starred, r.Unstarred, s.Plan.Summary())
	if dry {
		for _, it := range s.Plan.Add {
			fmt.Println("  + " + it.Path)
		}
		for _, it := range s.Plan.Replace {
			fmt.Println("  ~ " + it.Path + "  (" + it.Reason + ")")
		}
		for _, id := range s.Plan.Remove {
			fmt.Println("  - " + s.RemovePath(id))
		}
		return nil, nil
	}
	if !yes {
		fmt.Print("Continue? [y/N] ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return nil, errors.New("cancelled")
		}
	}
	res, err := s.Execute(ctx)
	s.Finish(notify, res, err)
	return res, err
}

// printBackground says what the sync that holds the card's lock is doing.
func printBackground(w io.Writer, deviceID, mount string) {
	st, _ := qsync.ReadStatus(deviceID)
	li := device.ReadLock(mount)
	switch {
	case st != nil && st.Live(time.Now()):
		fmt.Fprintf(w, "%s: a background sync is running (pid %d, started %s): %s\n",
			mount, st.PID, st.Started.Local().Format(time.Kitchen), st.ProgressLine())
		fmt.Fprintln(w, "Watch it with `quaver` (open the card), or wait for it to finish.")
	case li != nil:
		fmt.Fprintf(w, "%s: another sync holds the card (pid %d on %s since %s) and doesn't report progress.\n",
			mount, li.PID, li.Host, li.Taken().Local().Format(time.Kitchen))
	}
}

// followBackground prints the plan and live progress of the sync that holds
// the card, the way `quaver sync` prints its own, until it ends (or ctx is
// done). A holder that doesn't publish its progress is only described.
func followBackground(ctx context.Context, w io.Writer, deviceID, mount string, every time.Duration) {
	st, _ := qsync.ReadStatus(deviceID)
	if st == nil || !st.Live(time.Now()) {
		printBackground(w, deviceID, mount)
		return
	}
	fmt.Fprintf(w, "%s: a background sync is running (pid %d, started %s); following it (ctrl-c stops watching, not the sync).\n",
		mount, st.PID, st.Started.Local().Format(time.Kitchen))
	planned, last := false, qsync.Event{}
	for {
		if !planned && st.Plan != nil {
			planHeader(w, mount, st.Plan)
			planned = true
		}
		if st.Stage == qsync.StagePaused {
			if p := (qsync.Event{Phase: qsync.PhasePaused, File: st.Note}); p != last {
				printEvent(w, p)
				last = p
			}
		} else if st.Event != last {
			printEvent(w, st.Event) // the polling already paces it
			last = st.Event
		}
		switch {
		case st.Finished && st.Err != "":
			fmt.Fprintf(w, "\nThe background sync stopped: %s\n", st.Err)
			return
		case st.Finished:
			if st.Result != nil {
				fmt.Fprintf(w, "\nThe background sync is done: %s\n", st.Result)
			}
			return
		case !st.Live(time.Now()):
			fmt.Fprintln(w, "\nThe background sync stopped without finishing (see the log).")
			return
		}
		select {
		case <-ctx.Done():
			fmt.Fprintln(w)
			return
		case <-time.After(every):
		}
		next, err := qsync.ReadStatus(deviceID)
		if err != nil || next == nil {
			if device.ReadLock(mount) == nil {
				fmt.Fprintln(w, "\nThe background sync has ended.")
				return
			}
			continue // unreadable for now: try again
		}
		st = next
	}
}

func agentCmd() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log, closeLog, err := qsync.NewLogger(os.Stderr)
	if err != nil {
		return err
	}
	defer closeLog()
	done, err := agent.WritePID(Version)
	if err != nil {
		return err
	}
	defer done()
	ctx, stop := signalCtx()
	defer stop()
	desktop := runtime.GOOS == "darwin" || device.HasDesktop(os.Getenv, func(p string) bool { _, err := os.Stat(p); return err == nil })
	started := []any{"version", Version, "roots", device.Roots(cfg.Agent.WatchPaths),
		"auto_mount", runtime.GOOS == "linux" && cfg.Agent.AutoMount, "notifications", desktop}
	if !desktop { // B1-T55: a server's keyring or file (a desktop's keyring isn't probed: it might ask to unlock)
		started = append(started, "credentials", keychain.Default.Where())
	}
	log.Info("agent started", started...)
	// QUAVER_SYS_ROOT puts /sys, /run/udev and /proc/mounts under a folder
	// (for testing auto-mount without a USB device)
	mounter := &device.Mounter{Sys: device.Sys{Root: os.Getenv("QUAVER_SYS_ROOT")}, Log: log}
	// the agent owns the syncs and serves the control socket (B1-T10); a
	// client of another version asks it to exit (stop): brew services
	// starts the installed version
	var asked atomic.Bool
	owner := control.ServeAgent(ctx, control.Options{Path: socketPath(), Version: Version, Owner: ownerConfig(cfg, log)}, func() {
		log.Info("agent exiting: asked by a quaver of another version")
		asked.Store(true)
		stop()
	})
	a := &agent.Agent{
		Log: log,
		// syncs a terminal UI or quaver sync asked for: an upgrade waits
		// for them too (B1-T20)
		Busy: func() bool { return len(owner.Active()) > 0 },
		Roots: func() []string {
			if c, err := config.Load(); err == nil {
				cfg = c
			}
			return append(device.Roots(cfg.Agent.WatchPaths), mounter.Roots()...)
		},
		Sync: func(ctx context.Context, mount string) bool {
			// as it is now: plugging the card in may have changed it, in a
			// profile another computer shares (SET-T02)
			if c, err := config.Load(); err == nil {
				cfg = c
			}
			if !cfg.Agent.AutoSync {
				log.Info("auto_sync is off; not syncing", "mount", mount)
				return false
			}
			f := agentSync(ctx, owner, mount)
			p := frameProblem(f, mount)
			switch {
			case f.Locked != nil:
				log.Info("not syncing: the card is locked", "mount", mount, "pid", f.Locked.PID, "host", f.Locked.Host)
			case f.Status.Err != "" && p != nil:
				log.Error(string(p.Cause)+" problem: sync failed", "mount", mount, "summary", p.Summary())
			case f.Status.Err != "":
				log.Error("sync failed", "mount", mount, "err", f.Status.Err)
			case f.Status.Result != nil && p != nil:
				log.Warn(string(p.Cause)+" problem: sync finished with failures", "mount", mount,
					"result", f.Status.Result.String(), "summary", p.Summary())
			case f.Status.Result != nil:
				log.Info("sync finished", "mount", mount, "result", f.Status.Result.String())
			}
			// back off after a sync that ended on the server's side or
			// couldn't reach it (B1-T12): retrying at once won't help
			return f.Status.Err != "" && p != nil && p.Cause.Backoff()
		},
	}
	// B1-T55: on a server without a desktop, nothing mounts the card: the
	// agent does (auto_mount, on by default)
	if runtime.GOOS == "linux" {
		a.Mount = func(ctx context.Context) {
			if cfg.Agent.AutoMount {
				mounter.Scan(ctx)
			}
		}
	}
	if Version != "dev" { // a dev build isn't run by brew services
		a.Upgrade = agent.NewInstalled(agentLaunchPath(), Version)
	}
	// B1-T54: the list of cards, and settings saved for a card while it
	// was unplugged, written as it's plugged in
	reg := cardsRegistry()
	a.Seen = func(mount string, present bool) {
		if !present {
			reg.Unplugged(mount)
			return
		}
		for _, n := range reg.Observe([]string{mount}, log) {
			log.Info(n)
		}
		mergeSettings(mount, log) // DB-T08
	}
	// DB-T07: the scheduled briefing, made at its time and delivered to the
	// cards left plugged in (then ejected), or at their next sync that day
	sched := briefingScheduler(log)
	a.Scheduled, a.Quiet = sched.Tick, sched.Quiet
	if n := sched.Next(); !n.IsZero() {
		log.Info("briefing: scheduled", "next", n.Format("Mon 2 Jan 15:04"))
	}
	// B1-T42: the podcast cache, at the start and hourly (while podcasts.cache is on)
	a.Podcasts = (&qsync.PodcastCacheCheck{Log: log}).Run
	go agentUpdateNotices(ctx, log, device.Notify) // B1-T22
	err = a.Run(ctx)
	switch {
	case errors.Is(err, agent.ErrUpgraded) || (errors.Is(err, context.Canceled) && asked.Load()):
		// brew services starts the installed version (see exitRestart)
		log.Info("agent exiting for its service (brew services or quaver agent install) to start it again", "exit_status", exitRestart)
		return errRestart
	case errors.Is(err, context.Canceled): // stopped (brew services stop, ctrl-c)
		return nil
	}
	return err
}

// agentLaunchPath is the installed executable the agent watches for an
// upgrade (a variable for tests).
var agentLaunchPath = agent.LaunchPath

// frameProblem is the problem a sync's last frame reports. A sync that
// failed before its session opened (the server can't be reached, a bad
// login) has it only in the card's status file.
func frameProblem(f control.Frame, mount string) *qsync.Problem {
	if f.Status.Problem != nil || f.Status.Err == "" {
		return f.Status.Problem
	}
	if dev, err := config.LoadDevice(mount); err == nil {
		if st, _ := qsync.ReadStatus(dev.ID); st != nil && st.Finished && st.Err == f.Status.Err {
			return st.Problem
		}
	}
	return nil
}

// agentSync runs the agent's sync of a card it found: through the owner
// serving the socket (a terminal UI syncing in-process, while it does), else
// its own. It returns the last frame.
func agentSync(ctx context.Context, owner *control.Owner, mount string) control.Frame {
	if c, err := control.Dial(socketPath(), Version); err == nil && c.Hello.PID != os.Getpid() {
		if s, err := c.Sync(mount, false); err == nil {
			defer s.Close()
			f, _ := control.Wait(s, nil)
			return f
		}
	}
	return owner.Run(ctx, mount)
}
