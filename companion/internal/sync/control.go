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
)

// Pausing and stopping a running sync (B1-T09).
//
// A sync's work runs in steps: connect, upload, favourites, plan, remove,
// download, art, lyrics, playlists. Each step gets a work context that a
// pause or a stop cancels at once: requests, downloads and transcodes in
// flight are aborted and their partial files deleted, so a pause is
// acknowledged within moments, never "when the current file is done". After
// the resume the interrupted step runs again; every step skips what it
// already did (finished downloads are remembered, state.json has the rest).
//
// A session that isn't working (a foreground sync showing its plan, waiting
// for enter) acknowledges a pause at once.
//
// A pause has holders: a firmware install (PausedFor) and the user
// (PausedByUser). The sync carries on when the last holder lets go, so a sync
// the user paused stays paused after an install. A stop ends it cleanly:
// state.json saved, Prepare or Execute returning ErrStopped.
//
// Who asks, in this process: the owner of the session (Pause, Resume, Stop).
// From other processes: an installer's pause file (pause.go), and the
// request file of quaver sync pause|resume|stop (RequestControl), which
// every session watches every PausePoll.

// ErrStopped is the error of a sync stopped on request.
var ErrStopped = errors.New("sync stopped")

// PausedByUser is the pause holder (and status Note) of quaver sync pause.
const PausedByUser = ""

// Version is the quaver version, published in the status (set by main).
var Version = "dev"

type control struct {
	s        *Session
	mu       gosync.Mutex
	holds    map[string]bool // PausedFor, PausedByUser
	stopped  bool
	acked    bool   // the pause is published
	ackedFor string // ... with this note
	work     context.CancelFunc
	busy     bool // in Prepare or Execute (between steps too)
	changed  chan struct{}
}

func newControl(s *Session) *control {
	return &control{s: s, holds: map[string]bool{}, changed: make(chan struct{})}
}

// broadcast wakes everyone waiting for a change. Call with c.mu held.
func (c *control) broadcast() {
	close(c.changed)
	c.changed = make(chan struct{})
}

// note is what the pause is published as: the install wins, since the
// installer waits for it.
func (c *control) note() string {
	if c.holds[PausedFor] {
		return PausedFor
	}
	return PausedByUser
}

// pause adds a holder and interrupts the step in progress.
func (c *control) pause(why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped || c.holds[why] {
		return
	}
	c.holds[why] = true
	if c.work != nil {
		c.work()
	}
	switch {
	case c.acked:
		c.publishLocked() // the note may change
	case !c.busy:
		c.ackLocked(false) // nothing to interrupt
	}
	c.broadcast()
}

// ackLocked acknowledges the pause: state.json saved (when save: only the
// syncing goroutine may), the pause published. Call with c.mu held.
func (c *control) ackLocked(save bool) {
	if c.acked || len(c.holds) == 0 {
		return
	}
	s := c.s
	if save && s.State != nil {
		s.mu.Lock()
		s.saveState(true)
		s.mu.Unlock()
	}
	c.acked = true
	s.Log.Info("sync paused", "mount", s.Mount, "for", whyText(c.note()))
	c.ackedFor = c.note()
	s.Progress(Event{Phase: PhasePaused, File: c.ackedFor})
	c.broadcast() // wake waitPaused
}

// publishLocked publishes the pause, again if its note changed. Call with
// c.mu held.
func (c *control) publishLocked() {
	if n := c.note(); n != c.ackedFor {
		c.ackedFor = n
		c.s.Progress(Event{Phase: PhasePaused, File: n})
	}
}

func whyText(why string) string {
	if why == PausedByUser {
		return "user"
	}
	return why
}

// resume removes a holder; the sync carries on when none is left.
func (c *control) resume(why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.holds[why] {
		return
	}
	delete(c.holds, why)
	switch {
	case len(c.holds) > 0:
		if c.acked {
			c.publishLocked()
		}
	case c.acked:
		c.acked = false
		s := c.s
		s.Log.Info("sync resumed", "mount", s.Mount)
		if s.status != nil {
			s.status.unpause()
		}
	}
	c.broadcast()
}

// stop ends the sync: the step in progress is interrupted and the rest
// return ErrStopped.
func (c *control) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped {
		return
	}
	c.stopped = true
	c.s.Log.Info("sync stopping on request", "mount", c.s.Mount)
	if c.work != nil {
		c.work()
	}
	c.broadcast()
}

func (c *control) state() (paused, stopped bool, holds []string, changed <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for h := range c.holds {
		holds = append(holds, h)
	}
	return c.acked, c.stopped, holds, c.changed
}

// enter marks the session busy (Prepare, Execute); the returned func ends
// that, acknowledging a pause that arrived after the last step.
func (s *Session) enter() func() {
	c := s.ctl
	if c == nil {
		return func() {}
	}
	c.mu.Lock()
	c.busy = true
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		c.busy = false
		c.ackLocked(false)
		c.mu.Unlock()
	}
}

// waitPaused waits until the sync is paused or stopped, or done is closed,
// up to timeout.
func (c *control) waitPaused(done <-chan struct{}, timeout time.Duration) bool {
	t := time.NewTimer(timeout)
	defer t.Stop()
	for {
		paused, stopped, _, ch := c.state()
		if paused || stopped {
			return true
		}
		select {
		case <-ch:
		case <-done:
			return true
		case <-t.C:
			return false
		}
	}
}

// hold returns at once unless the sync is paused or stopped: it acknowledges
// the pause and waits for the resume, or returns ErrStopped.
func (c *control) hold(ctx context.Context) error {
	for {
		c.mu.Lock()
		if c.stopped {
			c.mu.Unlock()
			return ErrStopped
		}
		if len(c.holds) == 0 {
			c.mu.Unlock()
			return nil
		}
		c.ackLocked(true)
		ch := c.changed
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

// step runs fn with a work context that a pause or a stop cancels. After a
// pause it waits for the resume and runs fn again; fn must skip what it
// already did.
func (s *Session) step(ctx context.Context, fn func(ctx context.Context) error) error {
	c := s.ctl
	if c == nil { // dry run: nothing pauses it
		return fn(ctx)
	}
	for {
		if err := c.hold(ctx); err != nil {
			return err
		}
		wctx, cancel := context.WithCancel(ctx)
		c.mu.Lock()
		if len(c.holds) > 0 || c.stopped { // asked since hold returned
			c.mu.Unlock()
			cancel()
			continue
		}
		c.work = cancel
		c.mu.Unlock()

		err := fn(wctx)
		cancel()

		c.mu.Lock()
		c.work = nil
		interrupted := wctx.Err() != nil && (len(c.holds) > 0 || c.stopped)
		c.mu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil || !interrupted {
			return err
		}
		s.Log.Info("sync step interrupted; it's redone after the resume", "err", err)
	}
}

// ---- requests from other processes ----

// Control requests: what quaver sync pause|resume|stop ask of the sync on a
// card, in config.LogDir()/control-<device id>.json. A request is for the
// sync running when it was made (its pid and start time); another sync
// ignores it.
const (
	ReqPause  = "pause"
	ReqResume = "resume"
	ReqStop   = "stop"
)

// ControlRequest is the content of the request file.
type ControlRequest struct {
	Action  string    `json:"action"`
	PID     int       `json:"pid"`     // the sync's (from its status)
	Started time.Time `json:"started"` // the sync's
	From    int       `json:"from"`    // the asking process
	Time    time.Time `json:"time"`
}

// ControlPath is config.LogDir()/control-<device id>.json.
func ControlPath(deviceID string) string {
	return filepath.Join(config.LogDir(), "control-"+CleanPart(deviceID)+".json")
}

func readControl(deviceID string) *ControlRequest {
	b, err := os.ReadFile(ControlPath(deviceID))
	if err != nil {
		return nil
	}
	var r ControlRequest
	if json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

// ErrNoSync means no sync is running on the card (on this computer).
var ErrNoSync = errors.New("no sync is running on this card")

// ErrNoAnswer means the sync didn't answer a request in time: an older
// quaver, or a stuck process (see quaver install --force-stop-sync).
var ErrNoAnswer = errors.New("the sync didn't answer")

// ControlTimeout is how long RequestControl waits for the answer.
var ControlTimeout = 5 * time.Second

// RequestControl asks the sync running on the card of deviceID to pause,
// resume or stop, and waits up to ControlTimeout for its status to say so.
// It returns the last status read.
func RequestControl(ctx context.Context, deviceID, action string) (*Status, error) {
	st, err := ReadStatus(deviceID)
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	if st == nil || !st.Live(time.Now()) {
		return st, ErrNoSync
	}
	if st.Host != host {
		return st, fmt.Errorf("the sync on this card runs on %s: pause or stop it there", st.Host)
	}
	r := ControlRequest{Action: action, PID: st.PID, Started: st.Started, From: os.Getpid(), Time: time.Now()}
	b, _ := json.Marshal(r)
	if err := os.MkdirAll(config.LogDir(), 0o755); err != nil {
		return st, err
	}
	if err := config.WriteAtomic(ControlPath(deviceID), b, 0o644); err != nil {
		return st, err
	}
	deadline := time.Now().Add(ControlTimeout)
	t := time.NewTicker(PausePoll / 2)
	defer t.Stop()
	for {
		cur, _ := ReadStatus(deviceID)
		switch {
		case cur == nil || cur.PID != st.PID || !cur.Started.Equal(st.Started):
			return cur, nil // it ended, another began
		case cur.Finished || !cur.Live(time.Now()):
			return cur, nil
		case action == ReqPause && cur.Stage == StagePaused:
			return cur, nil
		case action == ReqResume && (cur.Stage != StagePaused || cur.Note == PausedFor):
			return cur, nil // a firmware install may still hold it: it carries on after
		}
		if time.Now().After(deadline) {
			return cur, fmt.Errorf("%w within %s (pid %d, %s)", ErrNoAnswer, ControlTimeout, st.PID, versionText(st.Version))
		}
		select {
		case <-ctx.Done():
			return cur, ctx.Err()
		case <-t.C:
		}
	}
}

// watch turns the pause file (an installer) and the request file (quaver
// sync pause|resume|stop) into pauses and stops, until the session closes.
func (s *Session) watch() {
	t := time.NewTicker(PausePoll)
	defer t.Stop()
	install := false
	var seen time.Time
	for {
		if w := s.pauseWanted(); w != install {
			install = w
			if w {
				s.ctl.pause(PausedFor)
			} else {
				s.ctl.resume(PausedFor)
			}
		}
		if r := readControl(s.Dev.ID); r != nil && r.Time.After(seen) && s.mine(r) {
			seen = r.Time
			switch r.Action {
			case ReqPause:
				s.ctl.pause(PausedByUser)
			case ReqResume:
				s.ctl.resume(PausedByUser)
			case ReqStop:
				s.ctl.stop()
			}
		}
		select {
		case <-s.closed:
			if r := readControl(s.Dev.ID); r != nil && s.mine(r) {
				os.Remove(ControlPath(s.Dev.ID))
			}
			return
		case <-t.C:
		}
	}
}

// mine reports whether a request is for this session.
func (s *Session) mine(r *ControlRequest) bool {
	if s.status == nil {
		return false
	}
	st := s.status.snapshot()
	return r.PID == st.PID && r.Started.Equal(st.Started)
}

// ---- for the owner of the session ----

// Pause pauses the sync for the user and waits up to timeout for it to say
// so. It stays paused until Resume(PausedByUser).
func (s *Session) Pause(timeout time.Duration) bool { return s.PauseFor(PausedByUser, timeout) }

// PauseFor pauses the sync for why (PausedByUser, or PausedFor: a firmware
// install) and waits up to timeout for it to say so. It stays paused until
// Resume(why).
func (s *Session) PauseFor(why string, timeout time.Duration) bool {
	if s.ctl == nil {
		return false
	}
	s.ctl.pause(why)
	return s.ctl.waitPaused(s.closed, timeout)
}

// Resume lifts a pause held for why (PausedByUser or PausedFor).
func (s *Session) Resume(why string) {
	if s.ctl != nil {
		s.ctl.resume(why)
	}
}

// Stop stops the sync cleanly: Prepare or Execute return ErrStopped soon.
func (s *Session) Stop() {
	if s.ctl != nil {
		s.ctl.stop()
	}
}

// Paused reports whether the sync is paused, and who holds the pause.
func (s *Session) Paused() (bool, []string) {
	if s.ctl == nil {
		return false, nil
	}
	p, _, h, _ := s.ctl.state()
	return p, h
}

// versionText names the quaver version a status was written by.
func versionText(v string) string {
	if v == "" {
		return "an older quaver"
	}
	return "quaver " + v
}
