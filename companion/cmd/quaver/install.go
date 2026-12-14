// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/firmware"
	qsync "quaver/internal/sync"
)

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
	forceStop := fs.Bool("force-stop-sync", false, "end the sync using the card if it doesn't pause (its progress is saved)")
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
		return errors.New("usage: quaver install PATH [--force] [--force-stop-sync] [--zip FILE --sums FILE]")
	}
	// absolute from here on (B1-T23): whatever reads them, and the errors,
	// name exactly the files given, from the directory quaver was run in
	for _, p := range []*string{zipPath, sums} {
		if *p != "" {
			a, err := filepath.Abs(*p)
			if err != nil {
				return err
			}
			*p = a
		}
	}
	if *zipPath != "" {
		if _, err := os.Stat(*zipPath); err != nil {
			return fmt.Errorf("--zip: %w", err)
		}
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
	// an agent of another version (after brew upgrade) is restarted first
	checkAgent(installOut)
	// a running sync pauses at once while we install (see qsync.HoldForInstall)
	paused := false
	waiting := func(msg string) {
		paused = true
		fmt.Fprintln(installOut, msg)
	}
	hold := func() (func(), error) { return control.HoldForInstall(ctx, socketPath(), Version, mount, waiting) }
	if *forceStop {
		hold = func() (func(), error) {
			saved := qsync.PauseTimeout
			qsync.PauseTimeout = min(saved, ForceStopWait)
			release, err := control.HoldForInstall(ctx, socketPath(), Version, mount, waiting)
			qsync.PauseTimeout = saved
			if !errors.Is(err, qsync.ErrNotPaused) || errors.Is(err, qsync.ErrOtherComputer) {
				return release, err
			}
			fmt.Fprintln(installOut, "The sync didn't pause.")
			if err := forceStopSync(installOut, mount); err != nil {
				return nil, err
			}
			paused = false
			return control.HoldForInstall(ctx, socketPath(), Version, mount, waiting)
		}
	}
	release, err := hold()
	if errors.Is(err, qsync.ErrNotPaused) && !errors.Is(err, qsync.ErrOtherComputer) && !*forceStop {
		return fmt.Errorf("%w\nTo end that sync and install anyway (its progress is saved; the next sync resumes): quaver install %s --force-stop-sync", err, mount)
	}
	if err != nil {
		return err
	}
	n, err := firmware.Install(mount, *zipPath, ver)
	release()
	if err != nil {
		return err
	}
	fmt.Fprintf(installOut, "Installed %s (%d files). Your settings, database and bookmarks were kept.\n", device.FirmwareVersion(mount), n)
	if paused {
		fmt.Fprintln(installOut, "The sync carries on from where it paused.")
	}
	return nil
}
