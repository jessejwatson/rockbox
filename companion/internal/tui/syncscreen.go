// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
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

type syncScreen struct {
	mount   string
	stage   string // preparing | confirm | running | done
	sess    *qsync.Session
	ev      qsync.Event
	ch      chan tea.Msg
	cancel  context.CancelFunc
	started time.Time
	bar     progress.Model
	result  *qsync.Result
	err     error
	showLog bool
}

func newSyncScreen(m *Model, mount string) *syncScreen {
	return &syncScreen{mount: mount, stage: "preparing", ch: make(chan tea.Msg, 64),
		bar: progress.New(progress.WithSolidFill(string(cAccent.Dark)), progress.WithoutPercentage())}
}

func (s *syncScreen) title() string { return "Sync" }

// capturing keeps q/esc from leaving while a session holds the card lock.
func (s *syncScreen) capturing() bool { return s.stage != "done" }
func (s *syncScreen) keys() string {
	switch s.stage {
	case "confirm":
		return "enter start · esc cancel"
	case "running":
		return "x stop safely (a re-run resumes)"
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
	case tea.KeyMsg:
		switch msg.String() {
		case "enter":
			if s.stage == "confirm" {
				return s.run(m)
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
	case "running":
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
	case "done":
		if s.err != nil {
			b.WriteString(sErr.Render("  Sync stopped: "+s.err.Error()) + "\n")
			if s.result != nil {
				b.WriteString(sDim.Render("  Progress so far is saved; run the sync again to resume.") + "\n")
			}
		} else if s.result != nil {
			b.WriteString(sAccent.Render("  ✓ Done: "+s.result.String()) + "\n")
		}
		b.WriteString(sDim.Render("  Log: "+qsync.LogPath()) + "\n")
	}
	if s.showLog {
		b.WriteString("\n" + sDim.Render(tail(qsync.LogPath(), 12)) + "\n")
	}
	return b.String()
}
