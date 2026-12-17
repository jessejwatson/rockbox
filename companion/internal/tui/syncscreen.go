// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"errors"
	"fmt"
	"os"
	"strings"
	gosync "sync"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	qsync "quaver/internal/sync"
)

// frameMsg is the latest frame of the sync, from its owner (B1-T10).
type frameMsg control.Frame

// attachedMsg: connected to the owner and asked it to sync.
type attachedMsg struct {
	conn   *control.Conn
	stream *control.Stream
	devID  string
	err    error
}

// actedMsg is the answer to a key sent to the owner (pause, stop…).
type actedMsg struct{ err error }

// lockedMsg: a sync the owner doesn't run holds the card's lock (an older
// quaver, another computer); watch it through its status file.
type lockedMsg struct{ deviceID string }

// watchMsg is one poll of the other sync's status file and lock.
type watchMsg struct {
	from *syncScreen // the screen that asked (a closed screen's last poll is dropped)
	st   *qsync.Status
	lock *device.LockInfo
	err  error // reading the status file
}

// WatchEvery is how often a sync the owner doesn't run is polled.
var WatchEvery = 500 * time.Millisecond

// syncScreen shows the sync on a card. The owner of the syncs (the agent,
// or this or another quaver serving the control socket) runs it; the screen
// asks it to sync, draws its frames, and sends enter (confirm), p (pause or
// resume) and x (stop) to it. A sync this screen asked for waits at its plan
// for enter; one already running (the agent's, another screen's) is
// followed. A lock held by a sync the owner doesn't run is watched through
// the status file, as before.
type syncScreen struct {
	mount   string
	stage   string       // preparing | confirm | running | watching | released | done
	st      qsync.Status // what's drawn
	ch      chan tea.Msg
	bar     progress.Model
	result  *qsync.Result
	err     error
	showLog bool
	now     func() time.Time
	note    string // the answer to the last key, if it failed

	conn    *control.Conn
	stream  *control.Stream
	started bool // this screen asked for the sync (it confirms it)
	owner   control.Hello
	mail    *mailbox

	// watching a sync the owner doesn't run, through its status file
	deviceID string
	watched  bool             // the sync is someone else's
	live     bool             // it publishes a live status
	lock     *device.LockInfo // its lock
	since    time.Time        // when the lock was found held
}

// mailbox keeps only the latest frame, so a screen that isn't reading
// (waiting at the plan) never holds up the owner's stream.
type mailbox struct {
	mu     gosync.Mutex
	latest *control.Frame
	ready  chan struct{}
}

func newMailbox() *mailbox { return &mailbox{ready: make(chan struct{}, 1)} }

func (b *mailbox) put(f control.Frame) {
	b.mu.Lock()
	b.latest = &f
	b.mu.Unlock()
	select {
	case b.ready <- struct{}{}:
	default:
	}
}

func (b *mailbox) take() *control.Frame {
	b.mu.Lock()
	defer b.mu.Unlock()
	f := b.latest
	b.latest = nil
	return f
}

func newSyncScreen(m *Model, mount string) *syncScreen {
	return &syncScreen{mount: mount, stage: "preparing", ch: make(chan tea.Msg, 8), now: time.Now, mail: newMailbox(),
		st:  qsync.Status{Stage: qsync.StagePreparing},
		bar: progress.New(progress.WithSolidFill(string(cAccent.Dark)), progress.WithoutPercentage())}
}

// title is the screen's heading, as the player's USB screen heads it
// (B1-T56): "Updating firmware" while the automatic update installs, then
// "Syncing" (or "Paused"); "Sync" at the plan, at the end, and for a sync
// that doesn't publish its progress.
func (s *syncScreen) title() string {
	if s.stage == "released" || s.stage == "watching" && !s.live {
		return "Sync"
	}
	switch {
	case s.st.UpdatingFirmware():
		return qsync.FirmwareUpdating
	case s.st.Stage == "" || s.st.Stage == qsync.StagePreparing || s.st.Stage == qsync.StageRunning:
		return "Syncing"
	case s.st.Stage == qsync.StagePaused:
		return "Paused"
	}
	return "Sync"
}

// capturing keeps q/esc for the screen at the plan (esc cancels it) and
// while connecting.
func (s *syncScreen) capturing() bool {
	return s.stage == "confirm" || s.stage == "preparing"
}

func (s *syncScreen) keys() string {
	ctl := "p pause or resume · x stop (progress is saved)"
	switch s.stage {
	case "confirm":
		return "enter start · esc cancel"
	case "running":
		return ctl + " · esc back (it keeps running)"
	case "watching":
		if s.conn != nil {
			return fmt.Sprintf("%s, pid %d · %s · l log · esc back (it keeps running)", ownerLabel(s.owner.Kind), s.owner.PID, ctl)
		}
		if s.live {
			return fmt.Sprintf("background sync, pid %d · l show or hide the log · esc back (it keeps running)", s.st.PID)
		}
		return "l show or hide the log · esc back"
	case "released":
		return "enter sync now · esc back"
	}
	if s.watched {
		return "background sync · r sync again · l show or hide the log · esc back"
	}
	return "l show or hide the log · esc back"
}

func ownerLabel(kind string) string {
	switch kind {
	case "agent":
		return "background sync (agent)"
	case "tui":
		return "sync of another quaver window"
	}
	return "sync of quaver sync"
}

func (s *syncScreen) init(m *Model) tea.Cmd {
	env, mount, ch, mail := m.env, s.mount, s.ch, s.mail
	go func() {
		dev, err := config.LoadDevice(mount)
		if err != nil {
			ch <- attachedMsg{err: err}
			return
		}
		conn, err := env.Connect()
		if err != nil {
			ch <- attachedMsg{err: err}
			return
		}
		st, err := conn.Sync(mount, true)
		if err != nil {
			conn.Close()
			ch <- attachedMsg{err: err}
			return
		}
		ch <- attachedMsg{conn: conn, stream: st, devID: dev.ID}
		control.Wait(st, mail.put)
		st.Close()
	}()
	return s.wait()
}

// close stops following (a sync waiting at its plan for this screen is
// cancelled by the owner) and releases the connection.
func (s *syncScreen) close() {
	if s.stream != nil {
		s.stream.Close()
		s.stream = nil
	}
	if s.conn != nil {
		s.conn.Close()
		s.conn = nil
	}
}

// poll reads the other sync's status and lock after WatchEvery.
func (s *syncScreen) poll() tea.Cmd {
	id, mount := s.deviceID, s.mount
	return tea.Tick(WatchEvery, func(time.Time) tea.Msg {
		st, err := qsync.ReadStatus(id)
		return watchMsg{from: s, st: st, lock: device.ReadLock(mount), err: err}
	})
}

// watch handles one poll of a sync the owner doesn't run.
func (s *syncScreen) watch(msg watchMsg) tea.Cmd {
	s.lock = msg.lock
	st := msg.st
	// A finished status counts only if it was written while we watched (with
	// slack for the moment between our lock attempt and the first poll):
	// one left by an earlier sync must not pass for the result of this one.
	finished := st != nil && st.Finished && !st.Updated.Before(s.since.Add(-2*time.Second))
	switch {
	case finished:
		s.stage, s.watched, s.st = "done", true, *st
		s.result, s.err = st.Result, nil
		if st.Err != "" {
			s.err = errors.New(st.Err)
		}
		return nil
	case st.Live(s.now()):
		s.live, s.watched, s.st = true, true, *st
	case msg.lock == nil:
		s.stage, s.live = "released", false
		return nil
	default:
		s.live = false // locked, but no fresh status: older quaver, another computer, or stale
	}
	return s.poll()
}

// restart begins a new sync on this screen.
func (s *syncScreen) restart(m *Model) tea.Cmd {
	s.close()
	*s = *newSyncScreen(m, s.mount)
	return s.init(m)
}

// wait delivers the next message: a one-off (attached, acted) or the
// latest frame.
func (s *syncScreen) wait() tea.Cmd {
	ch, mail := s.ch, s.mail
	return func() tea.Msg {
		for {
			select {
			case msg := <-ch:
				return msg
			case <-mail.ready:
				if f := mail.take(); f != nil {
					return frameMsg(*f)
				}
			}
		}
	}
}

// act sends a key to the owner.
func (s *syncScreen) act(f func(c *control.Conn, mount string) error) tea.Cmd {
	c, mount, ch := s.conn, s.mount, s.ch
	if c == nil {
		return nil
	}
	go func() { ch <- actedMsg{f(c, mount)} }()
	return nil
}

// frame draws the owner's latest frame.
func (s *syncScreen) frame(f control.Frame) tea.Cmd {
	if f.End && f.Locked != nil { // a sync the owner doesn't run has the card
		s.close()
		s.stage, s.since = "watching", time.Now()
		return s.poll()
	}
	s.st = f.Status
	switch {
	case f.End:
		s.stage, s.result, s.err = "done", f.Status.Result, nil
		if f.Status.Err != "" {
			s.err = errors.New(f.Status.Err)
		}
		s.close()
		return nil
	case !s.started:
		s.stage, s.watched, s.live = "watching", true, true
	case f.Await:
		s.stage = "confirm"
		return nil // enter reads on (the mailbox keeps the latest frame meanwhile)
	case f.Status.Stage == qsync.StagePreparing:
		s.stage = "preparing"
	default:
		s.stage = "running"
	}
	return s.wait()
}

func (s *syncScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case attachedMsg:
		if msg.err != nil {
			s.stage, s.err = "done", msg.err
			s.st.Stage, s.st.Err = qsync.StageDone, msg.err.Error()
			return nil
		}
		s.conn, s.stream, s.started, s.owner, s.deviceID = msg.conn, msg.stream, msg.stream.Started, msg.stream.Owner, msg.devID
		if !s.started {
			s.watched = true
		}
		return s.wait()
	case frameMsg:
		return s.frame(control.Frame(msg))
	case actedMsg:
		s.note = ""
		if msg.err != nil {
			s.note = msg.err.Error()
		}
		if s.stage == "running" || s.stage == "watching" && s.conn != nil {
			return s.wait()
		}
		return nil
	case lockedMsg:
		s.stage, s.deviceID, s.since = "watching", msg.deviceID, time.Now()
		return s.poll()
	case watchMsg:
		if msg.from != s || s.stage != "watching" || s.conn != nil {
			return nil
		}
		return s.watch(msg)
	case tea.KeyMsg:
		switch msg.String() {
		case "enter":
			switch s.stage {
			case "confirm":
				s.stage = "running"
				s.act(func(c *control.Conn, mount string) error { return c.Confirm(mount) })
				return s.wait()
			case "released":
				return s.restart(m)
			}
		case "r":
			if s.stage == "done" && s.watched {
				return s.restart(m)
			}
		case "p":
			if s.conn != nil && (s.stage == "running" || s.stage == "watching" || s.stage == "confirm") {
				if s.st.Stage == qsync.StagePaused && s.st.Note == qsync.PausedByUser {
					return s.act(func(c *control.Conn, mount string) error { return c.Resume(mount, qsync.PausedByUser) })
				}
				return s.act(func(c *control.Conn, mount string) error { return c.Pause(mount, qsync.PausedByUser) })
			}
		case "x":
			if s.conn != nil && (s.stage == "running" || s.stage == "watching") {
				return s.act(func(c *control.Conn, mount string) error { return c.Stop(mount) })
			}
		case "esc", "q":
			switch s.stage {
			case "confirm":
				s.act(func(c *control.Conn, mount string) error { return c.Cancel(mount) })
				s.close()
				return m.pop()
			case "preparing", "running", "done", "watching", "released":
				s.close() // the owner carries on with a running sync
				return m.pop()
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
	switch {
	case s.stage == "watching" && !s.live:
		b.WriteString(sAccent.Render("  Another sync is using this card.") + "\n")
		if l := s.lock; l != nil {
			host := l.Host
			if host == "" {
				host = "an unknown computer"
			}
			b.WriteString(sText.Render(fmt.Sprintf("  pid %d on %s, since %s", l.PID, host, l.Taken().Local().Format("Mon 15:04"))) + "\n")
		}
		b.WriteString(sDim.Render("  It doesn't publish its progress (an older quaver, another computer, or a\n  stuck process: quaver sync stop --force ends it). Waiting for it to finish…") + "\n")
	case s.stage == "released":
		b.WriteString(sAccent.Render("  The other sync has ended. Press enter to sync now.") + "\n")
	default:
		s.render(&b, m.width)
	}
	if s.note != "" {
		b.WriteString("\n" + sErr.Render("  "+s.note) + "\n")
	}
	if s.showLog {
		b.WriteString("\n" + sDim.Render(tail(qsync.LogPath(), 12)) + "\n")
	}
	return b.String()
}

// Plan paths shown per section, and recent items shown while running.
const (
	showPlanItems = 5
	showRecent    = 6
)

// render draws s.st: the same screen for our own sync and a watched one.
func (s *syncScreen) render(b *strings.Builder, width int) {
	st := &s.st
	line := func(style lipgloss.Style, text string) { b.WriteString(style.Render("  "+text) + "\n") }
	switch st.Stage {
	case "", qsync.StagePreparing:
		phase := st.Event.Phase
		if phase == "" {
			phase = "connecting"
		}
		if st.UpdatingFirmware() { // B1-T53: the automatic update installs
			line(sAccent, qsync.FirmwareUpdating+" on the player, before the sync…")
			firmwareProgress(b, &s.bar, width, st.Event.Percent, st.Event.File)
			line(sDim, "Then the sync: uploading play history, favourites and playlist edits, and planning.")
			return
		}
		if phase == "podcasts" && st.Event.File != "" { // B1-T44: the show whose feed is being read
			line(sAccent, fmt.Sprintf("Preparing: reading podcast feeds: %s (%d of %d)…",
				st.Event.File, st.Event.Done+1, max(st.Event.Total, st.Event.Done+1)))
		} else {
			line(sAccent, "Preparing ("+phase+")…")
		}
		line(sDim, "Uploading play history, favourites and playlist edits, then planning.")
		return
	}
	if p := st.Plan; p != nil {
		line(sText, fmt.Sprintf("Uploaded %d scrobbles · starred %d · unstarred %d · playlists updated %d",
			p.Scrobbles, p.Starred, p.Unstarred, p.PlaylistsUpdated))
		b.WriteString("\n")
		for _, l := range strings.Split(strings.TrimSpace(p.Summary()), "\n") {
			line(sText, l)
		}
		if src := p.SourcesLine(); src != "" {
			line(sDim, src)
		}
	}
	switch st.Stage {
	case qsync.StagePlanned:
		if p := st.Plan; p != nil {
			b.WriteString("\n")
			planList(b, "+", p.AddPaths, p.Add)
			planList(b, "~", p.ReplacePaths, p.Replace)
			planList(b, "-", p.RemovePaths, p.Remove)
		}
		if s.stage == "confirm" {
			b.WriteString("\n" + sAccent.Render("  Press enter to sync.") + "\n")
		} else {
			b.WriteString("\n" + sAccent.Render("  Starting…") + "\n")
		}
	case qsync.StageRunning, qsync.StagePaused:
		b.WriteString("\n")
		if st.Stage == qsync.StagePaused {
			line(sAccent, pausedText(st.Note))
		} else {
			s.progress(b, width)
		}
		recent(b, st.Recent, showRecent, false)
	case qsync.StageDone:
		b.WriteString("\n")
		s.doneView(b, width)
		n := len(st.Recent)
		if st.Problem != nil {
			n = showFailed // the summary says how many; a few examples are enough
		}
		recent(b, st.Recent, n, true)
		line(sDim, "Log: "+qsync.LogPath())
	}
}

// pausedText is "Paused for firmware update" (or just "Paused").
func pausedText(why string) string {
	if why == "" {
		return "Paused"
	}
	return "Paused for " + why
}

// planList shows the first paths of a plan section, then how many more.
func planList(b *strings.Builder, sign string, paths []string, total int) {
	n := min(len(paths), showPlanItems)
	for _, p := range paths[:n] {
		b.WriteString(sDim.Render("  "+sign+" "+p) + "\n")
	}
	if more := total - n; more > 0 && total > 0 {
		b.WriteString(sDim.Render(fmt.Sprintf("  %s … and %d more", sign, more)) + "\n")
	}
}

// recent shows the last n items (only the failures if failedOnly).
func recent(b *strings.Builder, items []qsync.Activity, n int, failedOnly bool) {
	var out []string
	for _, a := range items {
		switch {
		case a.Err != "":
			out = append(out, sErr.Render("  ✗ "+a.File+": "+a.Err))
		case !failedOnly:
			sign := "✓"
			if a.Phase == "remove" {
				sign = "-"
			}
			out = append(out, sDim.Render("  "+sign+" "+a.File))
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	if len(out) > 0 {
		b.WriteString("\n" + strings.Join(out, "\n") + "\n")
	}
}

// progress renders the bar, counts and current file of the current event.
func (s *syncScreen) progress(b *strings.Builder, width int) {
	e := s.st.Event
	frac := 0.0
	pct := ""
	switch {
	case s.st.Estimate != nil: // DB-T15: the whole sync's, as the player shows it
		frac = float64(s.st.Percent) / 10000
		pct = fmt.Sprintf("%d%%  ", s.st.Percent/100)
	case e.TotalBytes > 0:
		frac = min(float64(e.Bytes)/float64(e.TotalBytes), 1)
	case e.Total > 0:
		frac = float64(e.Done) / float64(e.Total)
	}
	w := 50
	if width > 20 {
		w = min(width-12, 70)
	}
	s.bar.Width = w
	b.WriteString("  " + s.bar.ViewAs(frac) + "\n")
	speed := ""
	if el := s.now().Sub(s.st.Running).Seconds(); !s.st.Running.IsZero() && el > 0 && e.Bytes > 0 {
		speed = qsync.HumanBytes(int64(float64(e.Bytes)/el)) + "/s"
	}
	if e.Phase == qsync.PhaseBriefing { // DB-T03: quietly, one line
		b.WriteString(sText.Render("  "+pct+qsync.BriefingLine(e)) + "\n\n")
		return
	}
	b.WriteString(sText.Render(fmt.Sprintf("  %s%s %d/%d  %s  %s", pct, e.Phase, e.Done, e.Total, qsync.HumanBytes(e.Bytes), speed)) + "\n")
	b.WriteString(sDim.Render("  "+e.File) + "\n")
}

// showFailed is how many failed songs a finished sync with a problem lists.
const showFailed = 3

// doneView renders the result or the error of a finished sync: with a
// problem, its summary (B1-T12).
func (s *syncScreen) doneView(b *strings.Builder, width int) {
	p := s.st.Problem
	switch {
	case s.err != nil && p != nil:
		head := "Sync failed: "
		if p.Stopped {
			head = "Sync stopped early: "
		}
		b.WriteString(sErr.Bold(true).Render("  "+head+p.Cause.Label()) + "\n")
		problemView(b, p, width)
		if s.result != nil {
			b.WriteString(sDim.Render("  So far: "+s.result.String()) + "\n")
			b.WriteString(sDim.Render("  Progress is saved; the next sync carries on from there.") + "\n")
		}
	case s.result != nil && p != nil:
		b.WriteString(sAccent.Render("  ✓ Done: "+s.result.String()) + "\n\n")
		b.WriteString(sErr.Bold(true).Render("  Some songs failed: "+p.Cause.Label()) + "\n")
		problemView(b, p, width)
		if len(s.result.Problems) > 1 {
			for _, q := range s.result.Problems[1:] {
				b.WriteString(sDim.Render(fmt.Sprintf("  Also %d: %s", q.Count, q.Short())) + "\n")
			}
		}
	case s.err != nil:
		b.WriteString(sErr.Render("  Sync stopped: "+s.err.Error()) + "\n")
		if s.result != nil {
			b.WriteString(sDim.Render("  Progress so far is saved; run the sync again to resume.") + "\n")
		}
	case s.result != nil:
		b.WriteString(sAccent.Render("  ✓ Done: "+s.result.String()) + "\n")
	}
	if s.result != nil && s.result.Firmware != "" { // B1-T21
		b.WriteString("\n" + sAccent.Render("  ✓ "+qsync.FirmwareNote(s.result.Firmware)) + "\n")
	}
	if s.result != nil {
		for _, w := range s.result.Warnings {
			b.WriteString("\n" + sText.Bold(true).Render("  ⚠ Warning: "+w.Cause.Label()) + "\n")
			problemView(b, w, width)
		}
		// B1-T44: set when this sync downloaded episodes from their hosts
		// (qsync.CacheTip): one dim line, not a notification
		if s.result.PlayerKept != "" { // USA-T12: the player's newer settings
			b.WriteString("\n" + sText.Render("  Player settings: "+s.result.PlayerKept+"; this computer's changes to them were dropped.") + "\n")
		}
		if s.result.PodcastNote != "" { // B1-T45: why no episodes came
			b.WriteString("\n" + sText.Render("  Podcasts: none, because "+s.result.PodcastNote+".") + "\n")
		}
		if s.result.Tip != "" {
			b.WriteString("\n" + sDim.Render("  "+s.result.Tip) + "\n")
		}
	}
}

// problemView is a problem's message, count and first example, and next step.
func problemView(b *strings.Builder, p *qsync.Problem, width int) {
	w := 76
	if width > 20 {
		w = min(width-4, 100)
	}
	para := func(style lipgloss.Style, text string) {
		b.WriteString(style.Width(w).Render(text) + "\n")
	}
	msg := strings.ToUpper(p.Message[:1]) + p.Message[1:]
	if p.Detail != "" {
		msg += ": " + p.Detail
	}
	para(sText.PaddingLeft(2), msg)
	if p.Count > 0 {
		n := "1 song failed"
		if p.Count > 1 {
			n = fmt.Sprintf("%d songs failed", p.Count)
		}
		if p.Example != "" {
			n += ", first " + p.Example
		}
		para(sText.PaddingLeft(2), n)
	}
	para(sAccent.PaddingLeft(2), "Next: "+p.Next)
	if p.Cause.NotQuaver() {
		para(sDim.PaddingLeft(2), "This isn't a Quaver problem.")
	}
}
