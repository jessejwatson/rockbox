// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	gosync "sync"
	"syscall"
	"time"

	"quaver/internal/config"
	"quaver/internal/usbstatus"
)

// Status is the progress of a sync, published by the process that holds the
// card's lock so another process (the TUI, `quaver sync`) can show it.
// It lives on the computer, in config.LogDir()/sync-<device id>.json, not on
// the card: no extra writes to the FAT card and no FAT rename quirks.
//
// It carries everything the sync screen shows, so a sync watched from
// another process looks exactly like one started there: the stage, the plan
// (capped, see PlanInfo), the current event, recent items and the result.
type Status struct {
	DeviceID string     `json:"device_id"`
	Mount    string     `json:"mount"`
	PID      int        `json:"pid"`
	Host     string     `json:"host"`
	Version  string     `json:"version,omitempty"` // quaver's; empty before B1-T09
	Started  time.Time  `json:"started"`
	Updated  time.Time  `json:"updated"`
	Running  time.Time  `json:"running,omitempty"` // when it started applying the plan
	Stage    string     `json:"stage"`             // see the Stage constants
	Note     string     `json:"note,omitempty"`    // e.g. why it's paused
	Plan     *PlanInfo  `json:"plan,omitempty"`
	Event    Event      `json:"event"`
	Recent   []Activity `json:"recent,omitempty"` // oldest first, at most RecentItems
	Finished bool       `json:"finished"`
	Result   *Result    `json:"result,omitempty"`
	Err      string     `json:"error,omitempty"`
	// Problem is why it failed, or (with a Result) the main reason some
	// downloads failed: whose side it's on and what to do (B1-T12).
	Problem *Problem `json:"problem,omitempty"`
	// Firmware is the version an automatic update installed before the
	// sync (B1-T21): kept when the sync then fails. FirmwareFrom is the
	// card's version before it; FirmwareSkipped why there was no update
	// (B1-T24).
	Firmware        string `json:"firmware,omitempty"`
	FirmwareFrom    string `json:"firmware_from,omitempty"`
	FirmwareSkipped string `json:"firmware_skipped,omitempty"`
	// Estimate is how long the downloads and the Daily Briefing are
	// expected to take (DB-T15), set as the sync starts running; Percent
	// the whole sync's progress ×100 from it, which only goes up and is
	// under 100% until it's done (overallPercent). Every surface shows it.
	Estimate *Estimate `json:"estimate,omitempty"`
	Percent  int       `json:"percent"`
}

// Stages of a sync, as published in Status.Stage.
const (
	StagePreparing = "preparing" // uploading play history and favourites, planning
	StagePlanned   = "planned"   // the plan is ready (a foreground sync waits here for enter)
	StageRunning   = "running"   // applying the plan
	StagePaused    = "paused"    // waiting (Status.Note says why): a PhasePaused event, or PublishStage

	StageDone = "done" // finished: Result and/or Err
)

// PhasePaused is the event a paused sync sends (B1-T08); its File says why,
// e.g. "firmware update". The next event of another phase resumes it.
const PhasePaused = "paused"

// Activity is one item handled while running (a download or a removal).
type Activity struct {
	Phase string `json:"phase"`
	File  string `json:"file"`
	Err   string `json:"error,omitempty"`
}

// RecentItems is how many items Status.Recent keeps.
const RecentItems = 20

// StatusEvery is the shortest time between two status writes (except the
// first, a phase change and the end, which are always written).
var StatusEvery = 500 * time.Millisecond

// StatusHeartbeat rewrites the status while nothing else changes (planning
// a big library can take a while), so readers can tell it's alive.
var StatusHeartbeat = 5 * time.Second

// StatusStale is how old an unfinished status from another host (whose pid
// can't be checked) may be before it no longer counts as running.
var StatusStale = 30 * time.Second

// StatusPath is config.LogDir()/sync-<device id>.json.
func StatusPath(deviceID string) string {
	return filepath.Join(config.LogDir(), "sync-"+CleanPart(deviceID)+".json")
}

// ReadStatus reads a device's status file. A missing file is (nil, nil);
// a corrupt one is an error.
func ReadStatus(deviceID string) (*Status, error) {
	b, err := os.ReadFile(StatusPath(deviceID))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st Status
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("%s: %w", StatusPath(deviceID), err)
	}
	return &st, nil
}

// Live reports whether the status belongs to a sync that is still running:
// not finished, and its process is alive (same host) or it was updated
// recently (another host).
func (st *Status) Live(now time.Time) bool {
	if st == nil || st.Finished {
		return false
	}
	if host, _ := os.Hostname(); st.Host == host && st.PID > 0 {
		return pidAlive(st.PID)
	}
	return now.Sub(st.Updated) < StatusStale
}

// Clone is a deep copy (the slices and pointers aren't shared).
func (st Status) Clone() Status {
	c := st
	c.Recent = append([]Activity(nil), st.Recent...)
	if st.Plan != nil {
		p := st.Plan.clone()
		c.Plan = &p
	}
	if st.Result != nil {
		r := *st.Result
		r.Problems = cloneProblems(r.Problems)
		r.Warnings = cloneProblems(r.Warnings)
		c.Result = &r
	}
	if st.Problem != nil {
		p := *st.Problem
		c.Problem = &p
	}
	if st.Estimate != nil {
		e := *st.Estimate
		c.Estimate = &e
	}
	return c
}

func cloneProblems(ps []*Problem) []*Problem {
	if ps == nil {
		return nil
	}
	out := make([]*Problem, len(ps))
	for i, p := range ps {
		c := *p
		out[i] = &c
	}
	return out
}

// Outcome is how a finished sync ended, in a few lines: the result or the
// error, and the main problem's summary (cause, count, first example, next
// step). "" if it isn't finished.
func (st *Status) Outcome() string {
	if st == nil || !st.Finished {
		return ""
	}
	s := st.outcome()
	if n := firmwareNote(st.FirmwareFrom, st.Firmware, st.FirmwareSkipped); n != "" {
		s += "\n" + n
	}
	if st.Result != nil {
		for _, w := range st.Result.Warnings {
			s += "\nWarning: " + w.Summary()
		}
	}
	return s
}

func (st *Status) outcome() string {
	switch {
	case st.Err != "":
		if st.Problem != nil && st.Problem.Stopped && st.Result != nil {
			return "Sync stopped: " + st.Problem.Summary() + "\nSo far: " + st.Result.String()
		}
		if st.Problem != nil {
			return "Sync failed: " + st.Problem.Summary()
		}
		return "Sync failed: " + st.Err
	case st.Result != nil && st.Problem != nil:
		return "Sync done: " + st.Result.String() + "\n" + st.Problem.Summary()
	case st.Result != nil:
		return "Sync done: " + st.Result.String()
	}
	return "Sync ended."
}

// ProgressLine is a one-line summary of the event, as the CLI prints it.
func (st *Status) ProgressLine() string {
	e := st.Event
	if st.UpdatingFirmware() { // B1-T56
		return fmt.Sprintf("updating firmware: %s (%d%%)", e.File, min(max(e.Percent, 0), 10000)/100)
	}
	switch e.Phase {
	case "", "upload", "plan", "podcasts", PhaseFirmware:
		ph := e.Phase
		if ph == "" {
			ph = "starting"
		}
		return "preparing (" + ph + ")"
	case "download":
		return fmt.Sprintf("download %d/%d  %s  %s", e.Done, e.Total, HumanBytes(e.Bytes), e.File)
	case PhaseBriefing:
		return BriefingLine(e) + st.percentText()
	}
	return fmt.Sprintf("%s %d/%d %s", e.Phase, e.Done, e.Total, e.File) + st.percentText()
}

// percentText is "  (42%)", the whole sync's percent (DB-T15), or "".
func (st *Status) percentText() string {
	if st.Estimate == nil || st.Stage == StagePreparing || st.Stage == StagePlanned {
		return ""
	}
	return fmt.Sprintf("  (%d%%)", st.Percent/100)
}

// UpdatingFirmware reports whether the sync is updating the player's
// firmware before it starts (the automatic update, B1-T21): the
// firmware's install is under way, not only the check for one. Every
// surface says "Updating firmware" then, and "Syncing" again after
// (B1-T56).
func (st *Status) UpdatingFirmware() bool {
	return (st.Stage == "" || st.Stage == StagePreparing) && st.Event.Phase == PhaseFirmware && st.Event.File != ""
}

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// statusWriter publishes a session's progress, throttled.
type statusWriter struct {
	mu      gosync.Mutex
	path    string
	st      Status
	last    time.Time
	now     func() time.Time
	write   func(path string, b []byte) error
	stop    chan struct{}
	done    bool
	pending bool   // a trailing write is scheduled
	resume  string // the stage to go back to after a pause
	after   func(d time.Duration, f func())
	// usb is the card's USB status block (B1-T16): nil without one
	usb *usbstatus.Writer
	dl  Event // the last download event: the files and bytes it shows
}

func newStatusWriter(deviceID, mount string, now func() time.Time) *statusWriter {
	host, _ := os.Hostname()
	t := now()
	w := &statusWriter{path: StatusPath(deviceID), now: now, stop: make(chan struct{}),
		st:    Status{DeviceID: deviceID, Mount: mount, PID: os.Getpid(), Host: host, Version: Version, Started: t, Updated: t, Stage: StagePreparing},
		write: func(p string, b []byte) error { return config.WriteAtomic(p, b, 0o644) },
		after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }}
	return w
}

// start writes the first status and the heartbeat.
func (w *statusWriter) start() {
	w.mu.Lock()
	w.flush()
	w.mu.Unlock()
	go func() {
		t := time.NewTicker(StatusHeartbeat)
		defer t.Stop()
		for {
			select {
			case <-w.stop:
				return
			case <-t.C:
				w.mu.Lock()
				if !w.done {
					w.flush()
				}
				w.mu.Unlock()
			}
		}
	}()
}

// event records e. It's written now, unless the last write was under
// StatusEvery ago and the phase is the same: then it's written when that
// time is up (so the latest event is never held back for long). It returns
// the whole sync's percent with it (Event.Overall).
func (w *statusWriter) event(e Event) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return w.st.Percent
	}
	if e.Phase == PhasePaused { // keep the last progress on screen; publish now
		if w.st.Stage != StagePaused {
			w.resume = w.st.Stage
		}
		w.st.Stage, w.st.Note = StagePaused, e.File
		w.flush()
		return w.st.Percent
	}
	resumed := false
	if w.st.Stage == StagePaused && w.resume != "" {
		w.st.Stage, w.st.Note, w.resume, resumed = w.resume, "", "", true
	}
	phase := w.st.Event.Phase
	w.st.Event = e
	if e.Phase == "download" {
		w.dl = e
	}
	if e.File != "" && (e.Phase == "download" || e.Phase == "remove") {
		w.st.Recent = append(w.st.Recent, Activity{Phase: e.Phase, File: e.File, Err: e.Err})
		if n := len(w.st.Recent) - RecentItems; n > 0 {
			w.st.Recent = append(w.st.Recent[:0:0], w.st.Recent[n:]...)
		}
	}
	w.percent()
	if wait := StatusEvery - w.now().Sub(w.last); e.Phase == phase && wait > 0 && !resumed {
		if !w.pending {
			w.pending = true
			w.after(wait, w.trailing)
		}
		return w.st.Percent
	}
	w.flush()
	return w.st.Percent
}

// setEstimate sets the sync's Estimate (DB-T15).
func (w *statusWriter) setEstimate(e *Estimate) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.st.Estimate = e
}

// percent brings Status.Percent up to the progress now; it never goes
// down (a resume, a new estimate).
func (w *statusWriter) percent() {
	if p := overallPercent(&w.st, w.dl); p > w.st.Percent {
		w.st.Percent = p
	}
}

// stage records a new stage (and plan, if p isn't nil) and writes it now.
func (w *statusWriter) stage(stage, note string, p *PlanInfo) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return
	}
	w.st.Stage, w.st.Note = stage, note
	// An explicit stage wins over a pause event's automatic resume: after
	// PublishStage(StagePaused), events from downloads still in flight
	// don't unpause it; only the next PublishStage does.
	w.resume = ""
	if stage == StageRunning && w.st.Running.IsZero() {
		w.st.Running = w.now()
	}
	if p != nil {
		w.st.Plan = p
	}
	w.flush()
}

// unpause goes back to the stage before the pause (see event), at once.
func (w *statusWriter) unpause() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done || w.st.Stage != StagePaused {
		return
	}
	w.st.Stage, w.st.Note = StageRunning, ""
	if w.resume != "" {
		w.st.Stage = w.resume
	}
	w.resume = ""
	w.flush()
}

// snapshot is a copy of the current status.
func (w *statusWriter) snapshot() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.st.Clone()
}

func (w *statusWriter) trailing() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending && !w.done {
		w.flush()
	}
}

// finish writes the final status; later calls do nothing.
// setFirmware records an automatic firmware update (B1-T21), or why there
// wasn't one (B1-T24), for the finished status: kept when the sync then
// fails, when there's no Result.
func (w *statusWriter) setFirmware(r *Result) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.done {
		w.st.Firmware, w.st.FirmwareFrom, w.st.FirmwareSkipped = r.Firmware, r.FirmwareFrom, r.FirmwareSkipped
	}
}

func (w *statusWriter) finish(r *Result, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return
	}
	w.done = true
	close(w.stop)
	w.st.Finished, w.st.Stage, w.st.Note = true, StageDone, ""
	if err == nil && w.st.Estimate != nil {
		w.st.Percent = 10000 // DB-T15: only now
	}
	if r != nil {
		rc := *r
		rc.Problems = cloneProblems(r.Problems)
		rc.Warnings = cloneProblems(r.Warnings)
		w.st.Result = &rc
		w.st.Problem = rc.Problem()
	}
	if err != nil {
		w.st.Err = err.Error()
		if p := ProblemOf(err); p != nil {
			c := *p
			w.st.Problem = &c
		}
	}
	w.flush()
	w.usb.Finish(usbFinal(&w.st, w.dl, err))
}

func (w *statusWriter) flush() {
	switch {
	case w.done:
	case w.st.Stage == StagePaused && w.st.Note == PausedFor:
		w.usb.Yield() // B1-T53: the install shows its progress meanwhile
	default:
		w.usb.Update(usbBlock(&w.st, w.dl))
	}
	w.pending = false
	w.st.Updated = w.now()
	w.last = w.st.Updated
	b, err := json.Marshal(w.st)
	if err == nil {
		_ = w.write(w.path, b) // best effort: progress display only
	}
}

// PublishStage publishes a stage change with a note, e.g. StagePaused with
// why, then StageRunning when it carries on (for the pause hooks of B1-T08;
// a resumed run keeps its Running time). No-op in a dry run.
func (s *Session) PublishStage(stage, note string) {
	if s.status != nil {
		s.status.stage(stage, note, nil)
	}
}

// BriefingLine is the briefing's progress: "Briefing: gathering 2 of 5",
// "Briefing: writing…", "Briefing: voice 3 of 7" (DB-T15: the stage's text,
// BriefingStageText, says its counts).
func BriefingLine(e Event) string {
	return "Briefing: " + e.File
}
