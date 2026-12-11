// SPDX-License-Identifier: GPL-2.0-or-later

// Command quaver is the Quaver companion: it syncs a Navidrome library onto a
// Rockbox (Quaver) player's card and installs firmware updates.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"quaver/internal/agent"
	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/firmware"
	"quaver/internal/keychain"
	qsync "quaver/internal/sync"
	"quaver/internal/tui"
)

// Version is set with -ldflags "-X main.Version=...".
var Version = "dev"

const usage = `Quaver companion %s

Usage:
  quaver                      full-screen terminal UI
  quaver sync [--device PATH] [--dry-run] [--yes]
  quaver agent                background watcher (run by brew services)
  quaver install PATH [--force] [--zip FILE --sums FILE]
                              copy or update firmware onto a mounted card
  quaver status               list detected devices and the last sync
  quaver version
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "quaver:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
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
		return tui.Run(&tui.Env{Cfg: cfg, Version: Version})
	case "version", "--version", "-v":
		ch := config.BuildChannel()
		if cfg, err := config.Load(); err == nil {
			ch = cfg.EffectiveChannel()
		}
		fmt.Printf("quaver %s (channel %s)\n", Version, ch)
		return nil
	case "status":
		return status()
	case "sync":
		return syncCmd(args)
	case "agent":
		return agentCmd()
	case "install":
		return installCmd(args)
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
	cards := device.Detect(device.Roots(cfg.Agent.WatchPaths))
	if len(cards) == 0 {
		fmt.Println("No cards found.")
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
	fmt.Printf("Servers: %d · agent running: %v · log: %s\n", len(cfg.Servers), agent.Running(), qsync.LogPath())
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
	for _, c := range device.Detect(device.Roots(cfg.Agent.WatchPaths)) {
		if c.Managed {
			managed = append(managed, c.Mount)
		}
	}
	switch len(managed) {
	case 0:
		return "", errors.New("no Quaver card found; plug one in or pass --device PATH")
	case 1:
		return managed[0], nil
	}
	return "", fmt.Errorf("several cards found (%s); choose one with --device", strings.Join(managed, ", "))
}

func syncCmd(args []string) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	devPath := fs.String("device", "", "card mount path")
	dry := fs.Bool("dry-run", false, "print the plan without changing anything")
	yes := fs.Bool("yes", false, "don't ask for confirmation")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	mount, err := pickDevice(cfg, *devPath)
	if err != nil {
		return err
	}
	log, closeLog, err := qsync.NewLogger(nil)
	if err != nil {
		return err
	}
	defer closeLog()
	ctx, stop := signalCtx()
	defer stop()
	res, err := syncOnce(ctx, cfg, mount, qsync.Deps{Log: log, Progress: cliProgress(os.Stdout)}, *dry, *yes, cfg.Agent.Notify, true)
	fmt.Println()
	if err != nil {
		return err
	}
	if res != nil {
		fmt.Println("Done:", res)
	}
	return nil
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

// printEvent prints one progress line (over the previous one).
func printEvent(w io.Writer, e qsync.Event) {
	switch e.Phase {
	case qsync.PhasePaused:
		if e.File == "" {
			fmt.Fprint(w, "\r\033[KPaused")
		} else {
			fmt.Fprintf(w, "\r\033[KPaused for %s", e.File)
		}
	case "download":
		fmt.Fprintf(w, "\r\033[Kdownload %d/%d  %s  %s", e.Done, e.Total, qsync.HumanBytes(e.Bytes), e.File)
	case "upload", "plan", "playlists":
		fmt.Fprintf(w, "\r\033[K%s…", e.Phase)
	default:
		fmt.Fprintf(w, "\r\033[K%s %d/%d %s", e.Phase, e.Done, e.Total, e.File)
	}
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
	c, err := qsync.ClientFor(cfg, keychain.OS{}, dev)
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
			fmt.Println("  - " + s.State.Songs[id].Path)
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
			mount, li.PID, li.Host, li.Time.Local().Format(time.Kitchen))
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
	done, err := agent.WritePID()
	if err != nil {
		return err
	}
	defer done()
	ctx, stop := signalCtx()
	defer stop()
	log.Info("agent started", "version", Version, "roots", device.Roots(cfg.Agent.WatchPaths))
	a := &agent.Agent{
		Log: log,
		Roots: func() []string {
			if c, err := config.Load(); err == nil {
				cfg = c
			}
			return device.Roots(cfg.Agent.WatchPaths)
		},
		Sync: func(ctx context.Context, mount string) {
			if !cfg.Agent.AutoSync {
				log.Info("auto_sync is off; not syncing", "mount", mount)
				return
			}
			res, err := syncOnce(ctx, cfg, mount, qsync.Deps{Log: log}, false, true, cfg.Agent.Notify, false)
			if err != nil {
				log.Error("sync failed", "mount", mount, "err", err)
				return
			}
			log.Info("sync finished", "mount", mount, "result", res.String())
		},
	}
	err = a.Run(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// installOut is where quaver install reports (tests capture it).
var installOut io.Writer = os.Stdout

// installReport is what quaver install decided from, printed every time so
// a failed or skipped update can be diagnosed from its output alone.
type installReport struct {
	channel, channelFrom, feed, feedFrom, installed, chosen string
}

func (r installReport) print(w io.Writer) {
	exe, _ := os.Executable()
	fmt.Fprintf(w, "Companion: %s (%s)\n", Version, or(exe, "?"))
	fmt.Fprintf(w, "Channel: %s (%s)\n", r.channel, r.channelFrom)
	fmt.Fprintf(w, "Update feed: %s (%s)\n", or(r.feed, "none"), r.feedFrom)
	fmt.Fprintf(w, "Installed firmware: %s\n", or(r.installed, "none"))
	fmt.Fprintf(w, "Chosen release: %s\n", or(r.chosen, "none"))
}

func installCmd(args []string) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	zipPath := fs.String("zip", "", "install from a local quaver-*-erosq.zip instead of the update feed")
	sums := fs.String("sums", "", "SHA256SUMS file for --zip (default: next to the zip)")
	version := fs.String("version", "", "version to record if the zip has no quaver.version")
	force := fs.Bool("force", false, "install even if the card already has this release or a newer one")
	// accept PATH before or after the flags
	var mount string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		mount, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if mount == "" {
		mount = fs.Arg(0)
	}
	if mount == "" {
		return errors.New("usage: quaver install PATH [--force] [--zip FILE --sums FILE]")
	}
	if fi, err := os.Stat(mount); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s is not a mounted card", mount)
	}
	if t, err := device.FSType(mount); err == nil {
		if w := device.FSWarning(t); w != "" {
			fmt.Fprintln(os.Stderr, "warning:", w)
		}
	}
	ctx, stop := signalCtx()
	defer stop()
	ver := *version
	if *zipPath == "" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		rep := installReport{
			channel: cfg.EffectiveChannel(), channelFrom: cfg.ChannelSource(),
			feed: cfg.UpdateFeed, feedFrom: cfg.FeedNote,
			installed: device.FirmwareVersion(mount),
		}
		hc := &http.Client{Timeout: 10 * time.Minute}
		rel, err := firmware.ForChannel(ctx, hc, cfg.UpdateFeed, rep.channel)
		if err != nil {
			rep.print(installOut)
			return err
		}
		rep.chosen = strings.TrimPrefix(rel.Tag, "v") + " (" + rel.ZipName + ")"
		rep.print(installOut)
		if rep.installed != "" && firmware.Compare(rep.installed, rel.Tag) >= 0 && !*force {
			fmt.Fprintf(installOut, "Nothing to do: the card already has %s, and the newest %s release is %s. Use --force to reinstall.\n",
				rep.installed, rep.channel, strings.TrimPrefix(rel.Tag, "v"))
			return nil
		}
		dir, err := os.MkdirTemp("", "quaver-fw")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if *zipPath, *sums, err = firmware.Download(ctx, hc, rel, dir); err != nil {
			return err
		}
		if ver == "" {
			ver = strings.TrimPrefix(rel.Tag, "v")
		}
	}
	if *sums == "" {
		*sums = filepath.Join(filepath.Dir(*zipPath), "SHA256SUMS")
	}
	if err := firmware.Verify(*zipPath, *sums); err != nil {
		return err
	}
	unlock, err := device.Lock(mount)
	if err != nil {
		return err
	}
	defer unlock()
	n, err := firmware.Install(mount, *zipPath, ver)
	if err != nil {
		return err
	}
	fmt.Fprintf(installOut, "Installed %s (%d files). Your settings, database and bookmarks were kept.\n", device.FirmwareVersion(mount), n)
	return nil
}
