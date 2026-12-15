// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"quaver/internal/agent"
	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	qsync "quaver/internal/sync"
)

// serviceName is the Homebrew formula (and brew services name) of this build.
func serviceName() string { return control.ServiceName() }

// AgentRestartWait is how long a client waits for brew services to start the
// new agent after it asked the old one to exit (launchd restarts it after
// its 10 s throttle).
var AgentRestartWait = 20 * time.Second

// checkAgent makes sure a running agent is this version (B1-T09): after a
// brew upgrade the old agent keeps running the old binary until it's
// restarted, and an old agent pauses for firmware installs late or never.
// A mismatched agent is asked to exit (its sync stops cleanly, progress
// saved); brew services starts the installed version. A dev build leaves
// it alone.
func checkAgent(w io.Writer) {
	// an agent serving the control socket is asked to exit over it (B1-T10)
	if c, err := control.Dial(socketPath(), Version); err == nil && c.Hello.Kind == "agent" {
		control.RestartAgent(control.Options{Path: socketPath(), Version: Version, Out: w, RestartWait: AgentRestartWait})
		return
	}
	a := agent.Read()
	if a == nil || a.Version == Version || Version == "dev" || a.PID == os.Getpid() {
		return
	}
	old := "quaver " + a.Version
	if a.Version == "" {
		old = "an older quaver"
	}
	fmt.Fprintf(w, "The sync agent (pid %d) runs %s, not %s: restarting it…\n", a.PID, old, Version)
	n, err := agent.Restart(a, AgentRestartWait)
	switch {
	case err != nil:
		fmt.Fprintf(w, "Couldn't restart it (%v). Run: brew services restart %s\n", err, serviceName())
	case n == nil:
		fmt.Fprintf(w, "The old agent stopped, but no new one started. Start it with: brew services restart %s\n", serviceName())
	case n.Version != Version:
		fmt.Fprintf(w, "The agent restarted as quaver %s. Run: brew services restart %s\n", or(n.Version, "?"), serviceName())
	default:
		fmt.Fprintf(w, "The agent now runs quaver %s.\n", n.Version)
	}
}

// agentLine describes the running agent for quaver version and status.
func agentLine() string {
	a := agent.Read()
	switch {
	case a == nil:
		return "not running"
	case a.Version == "":
		return fmt.Sprintf("pid %d, an older version: restart it with brew services restart %s", a.PID, serviceName())
	case a.Version != Version:
		return fmt.Sprintf("pid %d, quaver %s (not this version): restart it with brew services restart %s", a.PID, a.Version, serviceName())
	}
	return fmt.Sprintf("pid %d, quaver %s", a.PID, a.Version)
}

// syncControlCmd is quaver sync pause|resume|stop [--device PATH] [--force].
func syncControlCmd(action string, args []string) error {
	fs := flag.NewFlagSet("sync "+action, flag.ContinueOnError)
	devPath := fs.String("device", "", "card mount path")
	cardName := fs.String("card", "", "a card this computer knows, by name or id (quaver cards)")
	force := false
	if action == qsync.ReqStop {
		fs.BoolVar(&force, "force", false, "if the sync doesn't stop, end its process (and clear its lock)")
	}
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
	dev, err := config.LoadDevice(mount)
	if err != nil {
		return err
	}
	// the owner, over the control socket (B1-T10)
	if c, err := control.Dial(socketPath(), Version); err == nil {
		switch err := ownerControl(c, action, mount); {
		case err == nil:
			return nil
		case !errors.Is(err, control.ErrNoRun):
			return err
		}
		// not a sync the owner runs (an older quaver): the request file
	}
	ctx, stop := signalCtx()
	defer stop()
	st, err := qsync.RequestControl(ctx, dev.ID, action)
	switch {
	case errors.Is(err, qsync.ErrNoSync):
		if action == qsync.ReqStop && device.ReadLock(mount) != nil {
			if force {
				return forceStopSync(os.Stdout, mount)
			}
			return fmt.Errorf("%s: a sync holds the card but doesn't report progress (%s). End it with: quaver sync stop --force", mount, lockLine(mount))
		}
		fmt.Printf("%s: no sync is running.\n", mount)
		return nil
	case errors.Is(err, qsync.ErrNoAnswer):
		if force {
			fmt.Println(err.Error() + ": ending it.")
			return forceStopSync(os.Stdout, mount)
		}
		return fmt.Errorf("%w. An older sync only pauses between files; end it with: quaver sync stop --force (its progress is saved and the next sync resumes)", err)
	case err != nil:
		return err
	}
	switch {
	case st == nil || st.Finished:
		fmt.Printf("%s: the sync has ended.\n", mount)
	case action == qsync.ReqPause:
		fmt.Printf("%s: paused (pid %d). Carry on with: quaver sync resume\n", mount, st.PID)
	case action == qsync.ReqResume && st.Stage == qsync.StagePaused:
		fmt.Printf("%s: resumed; it carries on when the firmware update is done.\n", mount)
	case action == qsync.ReqResume:
		fmt.Printf("%s: resumed (pid %d).\n", mount, st.PID)
	}
	if action == qsync.ReqStop && st != nil && !st.Finished {
		return waitUnlocked(mount, 10*time.Second)
	}
	return nil
}

// waitUnlocked waits for the card's lock to be released.
func waitUnlocked(mount string, d time.Duration) error {
	deadline := time.Now().Add(d)
	for device.ReadLock(mount) != nil {
		if time.Now().After(deadline) {
			return fmt.Errorf("%s: the sync didn't stop within %s (%s). End it with: quaver sync stop --force", mount, d, lockLine(mount))
		}
		time.Sleep(100 * time.Millisecond)
	}
	fmt.Printf("%s: stopped. Progress is saved; the next sync carries on from there.\n", mount)
	return nil
}

func lockLine(mount string) string {
	li := device.ReadLock(mount)
	if li == nil {
		return "no lock"
	}
	return fmt.Sprintf("pid %d on %s since %s", li.PID, or(li.Host, "an unknown computer"), li.Taken().Local().Format(time.Kitchen))
}

// ForceStopWait is how long --force-stop-sync gives a process to exit after
// SIGTERM (it saves its progress), and again after SIGKILL.
var ForceStopWait = 5 * time.Second

// KillWait is how long a force stop waits for the process to be gone after
// SIGKILL. It ends as soon as it is; it's long because nothing can delay a
// SIGKILL except the machine being busy (B1-T12: a loaded CI runner took
// over the 1 s the tests gave the SIGTERM wait, which this shared).
var KillWait = 15 * time.Second

// forceStopSync ends the sync that holds the card's lock: politely (a stop
// request, then SIGTERM, which saves progress), then SIGKILL. A lock whose
// process is gone is removed. A lock held from another computer isn't
// touched.
func forceStopSync(w io.Writer, mount string) error {
	li := device.ReadLock(mount)
	if li == nil {
		return nil
	}
	host, _ := os.Hostname()
	if li.Host != "" && li.Host != host {
		return fmt.Errorf("the card is locked by a sync on %s (pid %d since %s). Stop it there, or if that computer isn't syncing any more, delete %s",
			li.Host, li.PID, li.Taken().Local().Format(time.Kitchen), device.LockPath(mount))
	}
	if li.PID <= 0 || li.PID == os.Getpid() || !pidAlive(li.PID) {
		fmt.Fprintf(w, "The sync that locked the card (pid %d) is gone: removing its lock.\n", li.PID)
		return removeLock(mount, li)
	}
	if dev, err := config.LoadDevice(mount); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		saved := qsync.ControlTimeout
		qsync.ControlTimeout = 2 * time.Second
		_, err := qsync.RequestControl(ctx, dev.ID, qsync.ReqStop)
		qsync.ControlTimeout = saved
		cancel()
		if err == nil && gone(mount, li, ForceStopWait) {
			fmt.Fprintf(w, "Stopped the sync (pid %d). Its progress is saved.\n", li.PID)
			return nil
		}
	}
	fmt.Fprintf(w, "Ending the sync process (pid %d)…\n", li.PID)
	if err := syscall.Kill(li.PID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("end pid %d: %w", li.PID, err)
	}
	if !gone(mount, li, ForceStopWait) {
		fmt.Fprintf(w, "It didn't exit: killing it.\n")
		if err := syscall.Kill(li.PID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return fmt.Errorf("kill pid %d: %w", li.PID, err)
		}
		if !gone(mount, li, KillWait) {
			return fmt.Errorf("pid %d is still running after SIGKILL; nothing was installed", li.PID)
		}
	}
	if l := device.ReadLock(mount); l != nil && l.PID == li.PID {
		return removeLock(mount, li)
	}
	return nil
}

// gone waits for the lock of li to be released or its process to exit.
func gone(mount string, li *device.LockInfo, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		l := device.ReadLock(mount)
		if l == nil || l.PID != li.PID || !pidAlive(li.PID) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// removeLock removes the lock of li (not a newer one).
func removeLock(mount string, li *device.LockInfo) error {
	if l := device.ReadLock(mount); l == nil || l.PID != li.PID || l.Host != li.Host || !l.Taken().Equal(li.Taken()) {
		return nil
	}
	if err := os.Remove(device.LockPath(mount)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// ownerControl pauses, resumes or stops the owner's sync on mount.
func ownerControl(c *control.Client, action, mount string) error {
	var err error
	switch action {
	case qsync.ReqPause:
		err = c.Pause(mount, qsync.PausedByUser)
	case qsync.ReqResume:
		err = c.Resume(mount, qsync.PausedByUser)
	case qsync.ReqStop:
		err = c.Stop(mount)
	}
	if err != nil {
		return err
	}
	who := fmt.Sprintf("%s, pid %d", ownerName(c.Hello.Kind), c.Hello.PID)
	switch action {
	case qsync.ReqPause:
		fmt.Printf("%s: paused (%s). Carry on with: quaver sync resume\n", mount, who)
	case qsync.ReqResume:
		fmt.Printf("%s: resumed (%s).\n", mount, who)
	case qsync.ReqStop:
		return waitUnlocked(mount, 10*time.Second)
	}
	return nil
}
