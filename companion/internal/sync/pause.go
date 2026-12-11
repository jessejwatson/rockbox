// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	gosync "sync"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
)

// Pausing a sync for a firmware install.
//
// The installer and the sync hold the card's lock one at a time, except that a
// firmware install may run while a sync is paused:
//
//  1. The installer claims config.LogDir()/pause-<device id>.json (created
//     exclusively, with its pid and the time). On the computer, like the
//     status file: nothing extra on the card.
//  2. The sync checks for that request at safe points only: between files,
//     never mid-file (in-flight downloads finish first). It saves state.json,
//     sends a PhasePaused event (its status stage becomes StagePaused, with
//     Note PausedFor), and waits.
//  3. The installer waits for that acknowledgement (PauseTimeout), installs,
//     and removes the request; the sync carries on.
//
// A request whose process is gone, or older than PauseStale, is ignored, so a
// crashed installer can't stop syncing for good. The same file guards the
// end-of-sync eject: the sync claims it while ejecting, so an install never
// starts during an eject, and an eject never starts during an install.

// PausedFor is the File of the PhasePaused event (and so the status Note):
// what the sync is paused for.
const PausedFor = "firmware update"

// PauseStale is how old a pause request may be before a sync ignores it.
var PauseStale = 10 * time.Minute

// PauseTimeout is how long an installer waits for a running sync to pause.
var PauseTimeout = 60 * time.Second

// PausePoll is how often both sides look at the other.
var PausePoll = 200 * time.Millisecond

// What a claim of the pause file is for.
const (
	claimInstall = "install"
	claimEject   = "eject"
)

// PauseRequest is the content of the pause file.
type PauseRequest struct {
	Kind string    `json:"kind"` // install | eject
	PID  int       `json:"pid"`
	Host string    `json:"host"`
	Time time.Time `json:"time"`
}

// PausePath is config.LogDir()/pause-<device id>.json.
func PausePath(deviceID string) string {
	return filepath.Join(config.LogDir(), "pause-"+CleanPart(deviceID)+".json")
}

// readPause returns the pause file's request, or nil if there is none.
// An unreadable file counts as a request made at its file time.
func readPause(deviceID string) *PauseRequest {
	p := PausePath(deviceID)
	fi, err := os.Stat(p)
	if err != nil {
		return nil
	}
	var r PauseRequest
	if b, err := os.ReadFile(p); err != nil || json.Unmarshal(b, &r) != nil || r.Time.IsZero() {
		r = PauseRequest{Kind: claimInstall, Time: fi.ModTime()}
	}
	return &r
}

// live reports whether the request still counts: its process is alive (when
// it's on this computer) and it's younger than PauseStale.
func (r *PauseRequest) live(now time.Time) bool {
	if r == nil || now.Sub(r.Time) >= PauseStale {
		return false
	}
	if host, _ := os.Hostname(); r.Host == host && r.PID > 0 {
		return pidAlive(r.PID)
	}
	return true
}

// errClaimed is returned by claimPause when a live claim exists.
type errClaimed struct{ holder *PauseRequest }

func (e errClaimed) Error() string { return "pause file claimed by " + e.holder.Kind }

// claimPause creates the pause file exclusively, replacing a stale one.
func claimPause(deviceID, kind string, now time.Time) (release func(), err error) {
	p := PausePath(deviceID)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	b, _ := json.Marshal(PauseRequest{Kind: kind, PID: os.Getpid(), Host: host, Time: now})
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_, werr := f.Write(b)
			if cerr := f.Close(); werr == nil {
				werr = cerr
			}
			if werr != nil {
				os.Remove(p)
				return nil, werr
			}
			var once gosync.Once
			return func() { once.Do(func() { os.Remove(p) }) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		if r := readPause(deviceID); r.live(now) {
			return nil, errClaimed{r}
		}
		os.Remove(p) // stale: a crashed installer or eject
	}
	return nil, errors.New("could not claim " + p)
}

// ---- the sync's side ----

// pausable makes the session remember its last event, so a resumed sync
// shows where it was again. Called once by Open.
func (s *Session) pausable() {
	progress := s.Progress
	s.Progress = func(e Event) {
		if e.Phase != PhasePaused {
			s.evMu.Lock()
			s.lastEv = e
			s.evMu.Unlock()
		}
		progress(e)
	}
}

// pauseWanted reports whether an installer is asking this sync to pause.
func (s *Session) pauseWanted() bool {
	if s.DryRun || s.Dev == nil {
		return false
	}
	r := readPause(s.Dev.ID)
	return r != nil && r.Kind == claimInstall && r.live(s.Now())
}

// pausePoint is a safe point: no file is half written. If an installer asks
// for a pause, it saves state.json, publishes the paused phase and waits
// until the request is gone or stale (or ctx ends). The caller must not hold
// s.mu, and no download may be in flight.
func (s *Session) pausePoint(ctx context.Context) error {
	if !s.pauseWanted() {
		return nil
	}
	s.mu.Lock()
	s.saveState(true)
	s.mu.Unlock()
	s.Log.Info("sync paused for a firmware install", "mount", s.Mount)
	s.Progress(Event{Phase: PhasePaused, File: PausedFor}) // the status stage becomes paused
	t := time.NewTicker(PausePoll)
	defer t.Stop()
	for s.pauseWanted() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	s.Log.Info("sync resumed", "mount", s.Mount)
	s.evMu.Lock()
	e := s.lastEv
	s.evMu.Unlock()
	s.Progress(e) // the status goes back to the stage it had, at once
	return nil
}

// gate is the download dispatcher's pause point: it lets the downloads in
// flight finish before pausing.
type gate struct {
	s        *Session
	inflight gosync.WaitGroup
}

// next is called before handing out a job; done after each job.
func (g *gate) next(ctx context.Context) error {
	if g.s.pauseWanted() {
		g.inflight.Wait()
		if err := g.s.pausePoint(ctx); err != nil {
			return err
		}
	}
	g.inflight.Add(1)
	return nil
}

func (g *gate) done() { g.inflight.Done() }

// claimEject claims the pause file for the end-of-sync eject. ok is false if
// a firmware install holds it (or it can't be claimed): then don't eject.
func (s *Session) claimEject() (release func(), ok bool) {
	release, err := claimPause(s.Dev.ID, claimEject, s.Now())
	if err != nil {
		s.Log.Warn("not ejecting: a firmware install is using the card", "err", err)
		return func() {}, false
	}
	return release, true
}

// ---- the installer's side ----

// ErrNotPaused means another sync holds the card and didn't pause for the
// install; nothing was installed.
var ErrNotPaused = errors.New("another sync is using this card and can't be paused")

// HoldForInstall makes the card safe for firmware.Install and returns the
// function that ends the hold (call it on every path, error included).
//
// With no sync running it takes the card's lock, as before. With a sync
// running it asks the sync to pause and waits for it to say so (calling
// waiting once with a message to show), up to PauseTimeout. A lock holder
// that can't pause (an older quaver, another computer, a stuck process)
// gives an error wrapping ErrNotPaused and device.ErrLocked.
func HoldForInstall(ctx context.Context, mount string, waiting func(msg string)) (release func(), err error) {
	if waiting == nil {
		waiting = func(string) {}
	}
	dev, derr := config.LoadDevice(mount)
	if derr != nil {
		// not set up for syncing: nothing syncs it, the lock is enough
		return device.Lock(mount)
	}
	unclaim, err := claimPause(dev.ID, claimInstall, time.Now())
	var held errClaimed
	if errors.As(err, &held) {
		if held.holder.Kind == claimEject {
			return nil, errors.New("the sync just finished and is ejecting the card: plug it back in, then install again")
		}
		return nil, fmt.Errorf("another firmware install is running on this card (pid %d)", held.holder.PID)
	}
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			unclaim()
		}
	}()
	unlock, err := device.Lock(mount)
	if err == nil {
		ok = true
		return func() { unlock(); unclaim() }, nil
	}
	if !errors.Is(err, device.ErrLocked) {
		return nil, err
	}
	if why := cantPause(dev.ID, mount); why != "" {
		return nil, fmt.Errorf("%w: %s. Nothing was installed; wait for it to finish (or remove a stuck .quaver/sync.lock), then install again (%w)",
			ErrNotPaused, why, err)
	}
	waiting("Pausing the sync…")
	deadline := time.Now().Add(PauseTimeout)
	t := time.NewTicker(PausePoll)
	defer t.Stop()
	for {
		st, _ := ReadStatus(dev.ID)
		if st != nil && !st.Finished && st.Stage == StagePaused && st.Note == PausedFor && st.Live(time.Now()) {
			ok = true
			return unclaim, nil
		}
		if device.ReadLock(mount) == nil {
			// the sync ended; while we hold the claim it won't eject
			if unlock, err := device.Lock(mount); err == nil {
				ok = true
				return func() { unlock(); unclaim() }, nil
			}
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%w: the sync didn't pause within %s. Nothing was installed; try again when it's done", ErrNotPaused, PauseTimeout)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

// cantPause says why the lock holder can't be asked to pause ("" if it can):
// only a running quaver on this computer that publishes its status reads the
// pause request.
func cantPause(deviceID, mount string) string {
	li := device.ReadLock(mount)
	holder := "another sync"
	if li != nil {
		holder = fmt.Sprintf("another sync (pid %d on %s since %s)", li.PID, li.Host, li.Time.Local().Format(time.Kitchen))
	}
	host, _ := os.Hostname()
	if li != nil && li.Host != "" && li.Host != host {
		return holder + " is running on another computer"
	}
	st, _ := ReadStatus(deviceID)
	// a finished status whose process still holds the lock is a sync that is
	// ending: it releases the lock soon (and won't eject while we're waiting)
	ending := st != nil && st.Finished && st.Host == host && st.PID > 0 && pidAlive(st.PID)
	if st == nil || !(st.Live(time.Now()) || ending) || (li != nil && li.PID != st.PID) {
		return holder + " holds the card but doesn't report progress (an older quaver, or a stuck lock)"
	}
	return ""
}
