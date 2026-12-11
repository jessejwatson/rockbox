// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/device"
	qsync "quaver/internal/sync"
)

type prepMsg struct {
	s   *qsync.Session
	err error
}
type eventMsg qsync.Event
type doneMsg struct {
	r   *qsync.Result
	err error
}

// lockedMsg: another process holds the card's lock; watch it.
type lockedMsg struct{ deviceID string }

// watchMsg is one poll of the other sync's status file and lock.
type watchMsg struct {
	from *syncScreen // the screen that asked (a closed screen's last poll is dropped)
	st   *qsync.Status
	lock *device.LockInfo
	err  error // reading the status file
}

// WatchEvery is how often a background sync is polled.
var WatchEvery = 500 * time.Millisecond

type syncScreen struct {
	mount   string
	stage   string // preparing | confirm | running | watching | released | done
	sess    *qsync.Session
	ev      qsync.Event
	ch      chan tea.Msg
	cancel  context.CancelFunc
	started time.Time
	bar     progress.Model
	result  *qsync.Result
	err     error
	showLog bool
	// watching another process's sync
	deviceID string
	watched  bool             // the result shown came from another process
	other    *qsync.Status    // its live status, if it publishes one
	lock     *device.LockInfo // its lock
	since    time.Time        // when the lock was found held
}

func newSyncScreen(m *Model, mount string) *syncScreen {
	return &syncScreen{mount: mount, stage: "preparing", ch: make(chan tea.Msg, 64),
		bar: progress.New(progress.WithSolidFill(string(cAccent.Dark)), progress.WithoutPercentage())}
}

func (s *syncScreen) title() string { return "Sync" }

// capturing keeps q/esc from leaving while a session holds the card lock.
func (s *syncScreen) capturing() bool {
	return s.stage != "done" && s.stage != "watching" && s.stage != "released"
}
func (s *syncScreen) keys() string {
	switch s.stage {
	case "confirm":
		return "enter start · esc cancel"
	case "running":
		return "x stop safely (a re-run resumes)"
	case "watching":
		return "l show or hide the log · esc back (the other sync keeps running)"
	case "released":
		return "enter sync now · esc back"
	}
	if s.watched {
		return "r sync again · l show or hide the log · esc back"
	}
	return "l show or hide the log · esc back"
}

func (s *syncScreen) init(m *Model) tea.Cmd {
	env := m.env
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	ch := s.ch
	go func() {
		dev, err := config.LoadDevice(s.mount)
		if err != nil {
			ch <- prepMsg{err: err}
			return
		}
		c, err := env.ClientFor(dev)
		if err != nil {
			ch <- prepMsg{err: err}
			return
		}
		deps := env.Deps
		if deps.Log == nil {
			if lg, closeLog, err := qsync.NewLogger(nil); err == nil {
				deps.Log = lg
				defer closeLog()
			}
		}
		deps.Progress = func(e qsync.Event) {
			select {
			case ch <- eventMsg(e):
			default:
			}
		}
		sess, err := qsync.Open(ctx, s.mount, c, deps, false)
		if errors.Is(err, device.ErrLocked) {
			ch <- lockedMsg{deviceID: dev.ID}
			return
		}
		if err != nil {
			ch <- prepMsg{err: err}
			return
		}
		if err := sess.Prepare(ctx); err != nil {
			sess.Close()
			ch <- prepMsg{s: sess, err: err}
			return
		}
		if ctx.Err() != nil { // cancelled while preparing
			sess.Close()
			return
		}
		ch <- prepMsg{s: sess}
	}()
	return s.wait()
}

// poll reads the other sync's status and lock after WatchEvery.
func (s *syncScreen) poll() tea.Cmd {
	id, mount := s.deviceID, s.mount
	return tea.Tick(WatchEvery, func(time.Time) tea.Msg {
		st, err := qsync.ReadStatus(id)
		return watchMsg{from: s, st: st, lock: device.ReadLock(mount), err: err}
	})
}

// watch handles one poll of a sync running in another process.
func (s *syncScreen) watch(msg watchMsg) tea.Cmd {
	s.lock = msg.lock
	st := msg.st
	// A finished status counts only if it was written while we watched (with
	// slack for the moment between our lock attempt and the first poll):
	// one left by an earlier sync must not pass for the result of this one.
	finished := st != nil && st.Finished && !st.Updated.Before(s.since.Add(-2*time.Second))
	switch {
	case finished:
		s.stage, s.watched, s.other = "done", true, st
		s.result, s.err = st.Result, nil
		if st.Err != "" {
			s.err = errors.New(st.Err)
		}
		return nil
	case st.Live(time.Now()):
		s.other, s.ev, s.started = st, st.Event, st.Started
	case msg.lock == nil:
		s.stage, s.other = "released", nil
		return nil
	default:
		s.other = nil // locked, but no fresh status: older quaver, another computer, or stale
	}
	return s.poll()
}

// restart begins a new sync on this screen.
func (s *syncScreen) restart(m *Model) tea.Cmd {
	*s = *newSyncScreen(m, s.mount)
	return s.init(m)
}

func (s *syncScreen) wait() tea.Cmd {
	ch := s.ch
	return func() tea.Msg { return <-ch }
}

func (s *syncScreen) run(m *Model) tea.Cmd {
	s.stage, s.started = "running", time.Now()
	sess, ch := s.sess, s.ch
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go func() {
		r, err := sess.Execute(ctx)
		notify := m.env.Cfg.Agent.Notify
		sess.Finish(notify, r, err)
		sess.Close()
		ch <- doneMsg{r, err}
	}()
	return s.wait()
}

func (s *syncScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case prepMsg:
		s.sess = msg.s
		if msg.err != nil {
			s.stage, s.err = "done", msg.err
			return nil
		}
		s.stage = "confirm"
		return nil
	case eventMsg:
		s.ev = qsync.Event(msg)
		if s.stage == "confirm" {
			return nil
		}
		return s.wait()
	case doneMsg:
		s.stage, s.result, s.err = "done", msg.r, msg.err
		return nil
	case lockedMsg:
		s.stage, s.deviceID, s.since = "watching", msg.deviceID, time.Now()
		return s.poll()
	case watchMsg:
		if msg.from != s || s.stage != "watching" {
			return nil
		}
		return s.watch(msg)
	case tea.KeyMsg:
		switch msg.String() {
		case "enter":
			switch s.stage {
			case "confirm":
				return s.run(m)
			case "released":
				return s.restart(m)
			}
		case "r":
			if s.stage == "done" && s.watched {
				return s.restart(m)
			}
		case "esc", "q":
			switch s.stage {
			case "confirm":
				s.sess.Close()
				return m.pop()
			case "preparing":
				if s.cancel != nil {
					s.cancel()
				}
				return m.pop()
			case "done":
				return m.pop()
			}
		case "x":
			if s.stage == "running" && s.cancel != nil {
				s.cancel()
			}
		case "l":
			s.showLog = !s.showLog
		}
	}
	return nil
}

func tail(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "(no log yet)"
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func (s *syncScreen) view(m *Model) string {
	var b strings.Builder
	b.WriteString(sDim.Render("  Card: "+s.mount) + "\n\n")
	switch s.stage {
	case "preparing":
		phase := s.ev.Phase
		if phase == "" {
			phase = "connecting"
		}
		b.WriteString(sAccent.Render("  Preparing ("+phase+")…") + "\n")
		b.WriteString(sDim.Render("  Uploading play history and favourites, then planning.") + "\n")
	case "confirm":
		r := s.sess.Result
		b.WriteString(sText.Render(fmt.Sprintf("  Uploaded %d scrobbles · starred %d · unstarred %d", r.Scrobbles.Submitted, r.Starred, r.Unstarred)) + "\n\n")
		for _, l := range strings.Split(strings.TrimSpace(s.sess.Plan.Summary()), "\n") {
			b.WriteString(sText.Render("  "+l) + "\n")
		}
		b.WriteString("\n" + sAccent.Render("  Press enter to sync.") + "\n")
	case "watching":
		if s.other != nil {
			b.WriteString(sAccent.Render(fmt.Sprintf("  Background sync running (pid %d, started %s)", s.other.PID, s.other.Started.Local().Format(time.Kitchen))) + "\n\n")
			if p := s.other.Event.Phase; p == "" || p == "upload" || p == "plan" {
				b.WriteString(sText.Render("  "+s.other.ProgressLine()+"…") + "\n")
			} else {
				s.progress(&b, m)
			}
			break
		}
		b.WriteString(sAccent.Render("  Another sync is using this card.") + "\n")
		if l := s.lock; l != nil {
			host := l.Host
			if host == "" {
				host = "an unknown computer"
			}
			b.WriteString(sText.Render(fmt.Sprintf("  pid %d on %s, since %s", l.PID, host, l.Time.Local().Format("Mon 15:04"))) + "\n")
		}
		b.WriteString(sDim.Render("  It doesn't publish its progress (an older quaver, another computer, or a\n  stale lock, which is cleared after an hour). Waiting for it to finish…") + "\n")
	case "released":
		b.WriteString(sAccent.Render("  The other sync has ended. Press enter to sync now.") + "\n")
	case "running":
		s.progress(&b, m)
	case "done":
		if s.watched {
			b.WriteString(sDim.Render("  Background sync") + "\n")
		}
		s.doneView(&b)
		b.WriteString(sDim.Render("  Log: "+qsync.LogPath()) + "\n")
	}
	if s.showLog {
		b.WriteString("\n" + sDim.Render(tail(qsync.LogPath(), 12)) + "\n")
	}
	return b.String()
}

// progress renders the bar, counts and current file of s.ev.
func (s *syncScreen) progress(b *strings.Builder, m *Model) {
	e := s.ev
	frac := 0.0
	if e.TotalBytes > 0 {
		frac = min(float64(e.Bytes)/float64(e.TotalBytes), 1)
	} else if e.Total > 0 {
		frac = float64(e.Done) / float64(e.Total)
	}
	w := 50
	if m.width > 20 {
		w = min(m.width-12, 70)
	}
	s.bar.Width = w
	b.WriteString("  " + s.bar.ViewAs(frac) + "\n")
	speed := ""
	if el := time.Since(s.started).Seconds(); el > 0 && e.Bytes > 0 {
		speed = qsync.HumanBytes(int64(float64(e.Bytes)/el)) + "/s"
	}
	b.WriteString(sText.Render(fmt.Sprintf("  %s %d/%d  %s  %s", e.Phase, e.Done, e.Total, qsync.HumanBytes(e.Bytes), speed)) + "\n")
	b.WriteString(sDim.Render("  "+e.File) + "\n")
}

// doneView renders the result or the error of a finished sync.
func (s *syncScreen) doneView(b *strings.Builder) {
	switch {
	case s.err != nil:
		b.WriteString(sErr.Render("  Sync stopped: "+s.err.Error()) + "\n")
		if s.result != nil {
			b.WriteString(sDim.Render("  Progress so far is saved; run the sync again to resume.") + "\n")
		}
	case s.result != nil:
		b.WriteString(sAccent.Render("  ✓ Done: "+s.result.String()) + "\n")
	}
}
