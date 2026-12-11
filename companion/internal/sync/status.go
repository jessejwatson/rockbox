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
)

// Status is the progress of a sync, published by the process that holds the
// card's lock so another process (the TUI, `quaver sync`) can show it.
// It lives on the computer, in config.LogDir()/sync-<device id>.json, not on
// the card: no extra writes to the FAT card and no FAT rename quirks.
type Status struct {
	DeviceID string    `json:"device_id"`
	Mount    string    `json:"mount"`
	PID      int       `json:"pid"`
	Host     string    `json:"host"`
	Started  time.Time `json:"started"`
	Updated  time.Time `json:"updated"`
	Event    Event     `json:"event"`
	Finished bool      `json:"finished"`
	Result   *Result   `json:"result,omitempty"`
	Err      string    `json:"error,omitempty"`
}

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

// ProgressLine is a one-line summary of the event, as the CLI prints it.
func (st *Status) ProgressLine() string {
	e := st.Event
	switch e.Phase {
	case "", "upload", "plan":
		ph := e.Phase
		if ph == "" {
			ph = "starting"
		}
		return "preparing (" + ph + ")"
	case "download":
		return fmt.Sprintf("download %d/%d  %s  %s", e.Done, e.Total, HumanBytes(e.Bytes), e.File)
	}
	return fmt.Sprintf("%s %d/%d %s", e.Phase, e.Done, e.Total, e.File)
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
	pending bool // a trailing write is scheduled
	after   func(d time.Duration, f func())
}

func newStatusWriter(deviceID, mount string, now func() time.Time) *statusWriter {
	host, _ := os.Hostname()
	t := now()
	w := &statusWriter{path: StatusPath(deviceID), now: now, stop: make(chan struct{}),
		st:    Status{DeviceID: deviceID, Mount: mount, PID: os.Getpid(), Host: host, Started: t, Updated: t},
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
// time is up (so the latest event is never held back for long).
func (w *statusWriter) event(e Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return
	}
	phase := w.st.Event.Phase
	w.st.Event = e
	if wait := StatusEvery - w.now().Sub(w.last); e.Phase == phase && wait > 0 {
		if !w.pending {
			w.pending = true
			w.after(wait, w.trailing)
		}
		return
	}
	w.flush()
}

func (w *statusWriter) trailing() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending && !w.done {
		w.flush()
	}
}

// finish writes the final status; later calls do nothing.
func (w *statusWriter) finish(r *Result, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return
	}
	w.done = true
	close(w.stop)
	w.st.Finished = true
	if r != nil {
		rc := *r
		w.st.Result = &rc
	}
	if err != nil {
		w.st.Err = err.Error()
	}
	w.flush()
}

func (w *statusWriter) flush() {
	w.pending = false
	w.st.Updated = w.now()
	w.last = w.st.Updated
	b, err := json.Marshal(w.st)
	if err == nil {
		_ = w.write(w.path, b) // best effort: progress display only
	}
}
