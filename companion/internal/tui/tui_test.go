// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/fakesub"
	"quaver/internal/keychain"
	"quaver/internal/subsonic"
	qsync "quaver/internal/sync"
)

type fixture struct {
	srv   *fakesub.Server
	env   *Env
	root  string
	card  string
	fresh string
}

func newFixture(t *testing.T) *fixture {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	s := fakesub.New()
	t.Cleanup(s.Close)
	root := t.TempDir()
	card, fresh := filepath.Join(root, "H2"), filepath.Join(root, "NEW")
	d := config.NewDevice("Test H2")
	d.Server, d.Username, d.Libraries, d.EjectWhenDone, d.ReserveMB = s.URL, s.User, []string{"1"}, false, 1
	d.Save(card)
	os.MkdirAll(filepath.Join(fresh, ".rockbox"), 0o755)
	cfg := config.Defaults()
	cfg.Agent.Notify = false
	cfg.Servers = []config.Server{{Name: "Home", URL: s.URL, Username: s.User}}
	keys := &keychain.Memory{}
	keys.Set(keychain.Account(s.User, s.URL), keychain.Secret{Kind: keychain.KindPassword, Value: s.Password})
	env := &Env{Cfg: cfg, SaveCfg: func() error { return nil }, Keys: keys, Version: "test",
		Roots:        func() []string { return []string{root} },
		AgentRunning: func() bool { return false },
		Deps: qsync.Deps{FreeSpace: func(string) (uint64, error) { return 1 << 40, nil },
			Notify: func(string, string) {}, Eject: func(string) error { return nil }},
		ClientFor: func(*config.Device) (*subsonic.Client, error) { return s.Client(), nil },
	}
	return &fixture{srv: s, env: env, root: root, card: card, fresh: fresh}
}

// drive runs a command chain synchronously (bounded) and feeds messages back.
func drive(t *testing.T, m *Model, cmd tea.Cmd) {
	for i := 0; cmd != nil && i < 200; i++ {
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("command timed out")
		}
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				drive(t, m, c)
			}
			return
		}
		if msg == nil {
			return
		}
		_, cmd = m.Update(msg)
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(t *testing.T, m *Model, keys ...string) {
	for _, k := range keys {
		_, cmd := m.Update(key(k))
		drive(t, m, cmd)
	}
}

func TestScreensRenderLightAndDark(t *testing.T) {
	for _, dark := range []bool{false, true} {
		lipgloss.SetHasDarkBackground(dark)
		f := newFixture(t)
		m := New(f.env)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
		drive(t, m, m.Init())
		v := m.View()
		if !strings.Contains(v, "Test H2") || !strings.Contains(v, "new card") {
			t.Fatalf("home view:\n%s", v)
		}
		screens := []screen{newServers(m), newServerForm(m, -1), newServerForm(m, 0), newSettings(m, f.card),
			newSetup(m, f.fresh), newSyncScreen(m, f.card), newUpdates(m, f.card), newPlayerSettings(m, f.card)}
		for _, s := range screens {
			m.stack = []screen{m.stack[0], s}
			if out := m.View(); !strings.Contains(out, s.title()) {
				t.Fatalf("%s did not render", s.title())
			}
			m.help = !m.help
			_ = m.View()
		}
	}
}

func TestSettingsAndSyncFlow(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	drive(t, m, m.Init())
	// open device settings for the managed card (first row)
	press(t, m, "e")
	st, ok := m.top().(*settings)
	if !ok {
		t.Fatalf("expected settings, got %T", m.top())
	}
	if len(st.folders) != 2 || !strings.Contains(m.View(), "Audiobooks") {
		t.Fatalf("folders not loaded: %v %v", st.folders, m.err)
	}
	// toggle library 2 (row index: Name, Server, lib1, lib2)
	press(t, m, "down", "down", "down", " ", "w")
	d, _ := config.LoadDevice(f.card)
	if len(d.Libraries) != 2 {
		t.Fatalf("libraries not saved: %v (%s)", d.Libraries, m.err)
	}
	press(t, m, "esc", "enter")
	ss, ok := m.top().(*syncScreen)
	if !ok || ss.stage != "confirm" {
		t.Fatalf("sync not at confirm: %T %+v %v", m.top(), ss, m.err)
	}
	if !strings.Contains(m.View(), "Add: 5") {
		t.Fatal(m.View())
	}
	press(t, m, "enter")
	if ss.stage != "done" || ss.err != nil || ss.result.Added != 5 {
		t.Fatalf("sync result: %+v %v", ss.result, ss.err)
	}
	if !strings.Contains(m.View(), "Done") {
		t.Fatal(m.View())
	}
}

func TestSetupNewCard(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	drive(t, m, m.Init())
	press(t, m, "down", "enter") // second card: NEW
	if _, ok := m.top().(*setup); !ok {
		t.Fatalf("expected setup, got %T", m.top())
	}
	press(t, m, "enter", "enter") // leave name field, create
	if _, ok := m.top().(*settings); !ok {
		t.Fatalf("expected settings after setup, got %T (%s)", m.top(), m.err)
	}
	if _, err := config.LoadDevice(f.fresh); err != nil {
		t.Fatal(err)
	}
}

func TestAddServer(t *testing.T) {
	f := newFixture(t)
	f.env.Cfg.Servers = nil
	m := New(f.env)
	drive(t, m, m.Init())
	press(t, m, "s", "a")
	for _, v := range []string{"Home", f.srv.URL, "jesse", "secret"} {
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(v)})
		drive(t, m, cmd)
		press(t, m, "enter")
	}
	if len(f.env.Cfg.Servers) != 1 || f.env.Cfg.Servers[0].Name != "Home" {
		t.Fatalf("server not added: %+v (%s)", f.env.Cfg.Servers, m.err)
	}
	if sec, err := f.env.Keys.Get(keychain.Account("jesse", f.srv.URL)); err != nil || sec.Value != "secret" {
		t.Fatal("credential not stored")
	}
}

// editServer opens Edit server for the first server, applies edits to the
// Name/URL/Username fields (nil = leave as is), leaves Password blank and
// presses enter through to the end.
func editServer(t *testing.T, m *Model, fields ...*string) {
	t.Helper()
	press(t, m, "s", "enter")
	form, ok := m.top().(*serverForm)
	if !ok {
		t.Fatalf("Edit server not open: %T", m.top())
	}
	for i, v := range fields {
		if v != nil {
			form.inputs[i].SetValue(*v)
		}
	}
	press(t, m, "enter", "enter", "enter", "enter")
}

func TestEditServerRenameKeepsCredential(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	drive(t, m, m.Init())
	f.srv.Close() // a rename must not need the server or a password
	name := "Living room"
	editServer(t, m, &name)
	if got := f.env.Cfg.Servers[0].Name; got != name {
		t.Fatalf("name = %q, err %q", got, m.err)
	}
	sec, err := f.env.Keys.Get(keychain.Account(f.srv.User, f.srv.URL))
	if err != nil || sec.Value != f.srv.Password || sec.Kind != keychain.KindPassword {
		t.Fatalf("credential changed: %+v %v", sec, err)
	}
}

func TestEditServerURLBlankPasswordMovesCredential(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	drive(t, m, m.Init())
	newURL := strings.Replace(f.srv.URL, "127.0.0.1", "localhost", 1)
	editServer(t, m, nil, &newURL)
	if got := f.env.Cfg.Servers[0].URL; got != newURL {
		t.Fatalf("url = %q, err %q", got, m.err)
	}
	sec, err := f.env.Keys.Get(keychain.Account(f.srv.User, newURL))
	if err != nil || sec.Value != f.srv.Password {
		t.Fatalf("credential not moved: %+v %v", sec, err)
	}
	if _, err := f.env.Keys.Get(keychain.Account(f.srv.User, f.srv.URL)); err == nil {
		t.Fatal("old keychain entry left behind")
	}
}

func TestEditServerBlankPasswordWithoutStoredRejected(t *testing.T) {
	f := newFixture(t)
	f.env.Keys.Delete(keychain.Account(f.srv.User, f.srv.URL))
	m := New(f.env)
	drive(t, m, m.Init())
	name := "Living room"
	editServer(t, m, &name)
	if !strings.Contains(m.err, "required") {
		t.Fatalf("blank password accepted: err %q", m.err)
	}
	if f.env.Cfg.Servers[0].Name != "Home" {
		t.Fatal("server saved without a credential")
	}
}

// openSync opens the sync screen for the managed card from the home screen.
func openSync(t *testing.T, m *Model) *syncScreen {
	t.Helper()
	drive(t, m, m.Init())
	press(t, m, "enter")
	ss, ok := m.top().(*syncScreen)
	if !ok {
		t.Fatalf("expected the sync screen, got %T", m.top())
	}
	return ss
}

// pollUntil feeds the screen's polls until cond holds.
func pollUntil(t *testing.T, m *Model, ss *syncScreen, cond func() bool) {
	t.Helper()
	for i := 0; i < 400 && !cond(); i++ {
		drive(t, m, ss.poll())
	}
	if !cond() {
		t.Fatalf("condition not reached; stage %s\n%s", ss.stage, m.View())
	}
}

// B1-T06: a sync running in another process (here: another session) is
// shown live, then its result, instead of "another sync is running".
func TestWatchBackgroundSync(t *testing.T) {
	WatchEvery = 5 * time.Millisecond
	f := newFixture(t)
	release := make(chan bool)
	f.srv.OnFile = func(string) bool { return <-release }
	bg, err := qsync.Open(context.Background(), f.card, f.srv.Client(), f.env.Deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := bg.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	done := make(chan *qsync.Result)
	go func() {
		r, err := bg.Execute(context.Background())
		bg.Finish(false, r, err)
		bg.Close()
		done <- r
	}()
	feed := make(chan bool)
	go func() { // let the downloads through once told to; never leave them blocked
		<-feed
		for {
			select {
			case release <- true:
			case <-time.After(2 * time.Second):
				return
			}
		}
	}()
	defer func() {
		select {
		case feed <- true:
		default:
		}
	}()
	m := New(f.env)
	ss := openSync(t, m)
	if ss.stage != "watching" {
		t.Fatalf("stage %q, want watching\n%s", ss.stage, m.View())
	}
	release <- true // let one download through
	pollUntil(t, m, ss, func() bool { return ss.live && ss.st.Event.Phase == "download" })
	if v := m.View(); !strings.Contains(ss.keys(), "background sync") || strings.Contains(v, "Sync stopped") {
		t.Fatal(ss.keys(), v)
	}
	feed <- true
	r := <-done
	pollUntil(t, m, ss, func() bool { return ss.stage == "done" })
	if ss.err != nil || ss.result == nil || ss.result.Added != r.Added || !ss.watched {
		t.Fatalf("result %+v %v", ss.result, ss.err)
	}
	if v := m.View(); !strings.Contains(v, "Done") || strings.Contains(v, "Sync stopped") {
		t.Fatal(v)
	}
	press(t, m, "r") // sync again: now it's ours
	if ss.stage != "confirm" {
		t.Fatalf("sync again: stage %q %v", ss.stage, ss.err)
	}
	press(t, m, "esc")
}

// A lock without a status (older quaver, another computer) shows who holds
// it, waits, and offers to sync once it's released.
func TestWatchLockWithoutStatus(t *testing.T) {
	WatchEvery = 5 * time.Millisecond
	f := newFixture(t)
	unlock, err := device.Lock(f.card)
	if err != nil {
		t.Fatal(err)
	}
	m := New(f.env)
	ss := openSync(t, m)
	drive(t, m, ss.poll())
	v := m.View()
	if ss.stage != "watching" || ss.live || !strings.Contains(v, "Another sync is using this card") ||
		!strings.Contains(v, fmt.Sprintf("pid %d", os.Getpid())) {
		t.Fatalf("stage %q\n%s", ss.stage, v)
	}
	unlock()
	pollUntil(t, m, ss, func() bool { return ss.stage == "released" })
	press(t, m, "enter")
	if ss.stage != "confirm" {
		t.Fatalf("after release: stage %q %v", ss.stage, ss.err)
	}
	press(t, m, "esc")
}

// TestHelperBackgroundSync is the child process of
// TestWatchSyncInAnotherProcess: a slow sync on $QUAVER_TEST_BG_CARD.
func TestHelperBackgroundSync(t *testing.T) {
	card := os.Getenv("QUAVER_TEST_BG_CARD")
	if card == "" {
		t.Skip("child process of TestWatchSyncInAnotherProcess")
	}
	s := fakesub.New()
	defer s.Close()
	var one gosync.Mutex // one file at a time, so the count visibly advances
	s.OnFile = func(string) bool { one.Lock(); defer one.Unlock(); time.Sleep(500 * time.Millisecond); return true }
	deps := qsync.Deps{FreeSpace: func(string) (uint64, error) { return 1 << 40, nil },
		Notify: func(string, string) {}, Eject: func(string) error { return nil }}
	sess, err := qsync.Open(context.Background(), card, s.Client(), deps, false)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := sess.Execute(context.Background())
	sess.Finish(false, r, err)
	if err != nil {
		t.Fatal(err)
	}
}

// The done-when of B1-T06: a slow sync in another process is watched live
// from the TUI, progress advances, and the result is shown.
func TestWatchSyncInAnotherProcess(t *testing.T) {
	WatchEvery = 20 * time.Millisecond
	f := newFixture(t)
	child := exec.Command(os.Args[0], "-test.run=^TestHelperBackgroundSync$", "-test.v")
	child.Env = append(os.Environ(), "QUAVER_TEST_BG_CARD="+f.card) // QUAVER_LOG_DIR is inherited
	out := &strings.Builder{}
	child.Stdout, child.Stderr = out, out
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	for device.ReadLock(f.card) == nil {
		if time.Now().After(deadline) {
			t.Fatal("child never locked the card:\n" + out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	m := New(f.env)
	drive(t, m, m.Init())
	// step by hand (drive would follow the polls to the end)
	_, cmd := m.Update(key("enter"))
	ss, ok := m.top().(*syncScreen)
	if !ok {
		t.Fatalf("expected the sync screen, got %T", m.top())
	}
	var pid int
	sawPlan := false
	done := map[int]bool{}
	for i := 0; cmd != nil && ss.stage != "done" && i < 2000; i++ {
		msg := cmd()
		_, cmd = m.Update(msg)
		v := m.View()
		if strings.Contains(v, "Sync stopped") || strings.Contains(v, "another sync is running") {
			t.Fatal(v)
		}
		if ss.stage == "watching" && ss.live && ss.st.Event.Phase == "download" {
			if !strings.Contains(ss.keys(), "background sync") {
				t.Fatal(v)
			}
			pid = ss.st.PID
			done[ss.st.Event.Done] = true
			sawPlan = sawPlan || (strings.Contains(v, "Songs wanted: 3") && strings.Contains(v, "From: 3 library"))
		}
	}
	if ss.stage != "done" {
		t.Fatalf("never finished: stage %q\n%s", ss.stage, m.View())
	}
	if pid != child.Process.Pid {
		t.Fatalf("status pid %d, child %d", pid, child.Process.Pid)
	}
	if len(done) < 2 {
		t.Fatalf("progress didn't advance: saw done counts %v", done)
	}
	if !sawPlan {
		t.Fatal("the plan wasn't shown while watching")
	}
	if err := <-exited; err != nil {
		t.Fatalf("child: %v\n%s", err, out.String())
	}
	if ss.err != nil || ss.result == nil || ss.result.Added == 0 || strings.Contains(m.View(), "Sync stopped") {
		t.Fatalf("result %+v %v\n%s", ss.result, ss.err, m.View())
	}
	t.Logf("watched from pid %d: %s", child.Process.Pid, ss.result)
}

// An old finished status isn't shown as the result of a sync that doesn't
// publish one (an older quaver holding the lock).
func TestWatchIgnoresOldStatus(t *testing.T) {
	WatchEvery = 5 * time.Millisecond
	f := newFixture(t)
	d, _ := config.LoadDevice(f.card)
	old := qsync.Status{DeviceID: d.ID, PID: 1, Started: time.Now().Add(-time.Hour), Updated: time.Now().Add(-time.Hour),
		Finished: true, Result: &qsync.Result{Added: 42}}
	j, _ := json.Marshal(old)
	os.WriteFile(qsync.StatusPath(d.ID), j, 0o644)
	unlock, err := device.Lock(f.card)
	if err != nil {
		t.Fatal(err)
	}
	m := New(f.env)
	ss := openSync(t, m)
	drive(t, m, ss.poll())
	if ss.stage != "watching" || ss.live {
		t.Fatalf("stage %q live %v", ss.stage, ss.live)
	}
	unlock()
	pollUntil(t, m, ss, func() bool { return ss.stage != "watching" })
	if ss.stage != "released" || strings.Contains(m.View(), "added 42") {
		t.Fatalf("stage %q\n%s", ss.stage, m.View())
	}
}

// stepper runs a screen's command chain one message at a time.
type stepper struct {
	t   *testing.T
	m   *Model
	cmd tea.Cmd
}

func (s *stepper) step() {
	s.t.Helper()
	if s.cmd == nil {
		s.t.Fatal("no command to step")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- s.cmd() }()
	select {
	case msg := <-done:
		_, s.cmd = s.m.Update(msg)
	case <-time.After(5 * time.Second):
		s.t.Fatal("step timed out")
	}
}

// B1-T07: watching a sync draws exactly the screen the process running it
// draws: the plan, the progress with recent items, then the result.
func TestWatchedScreenMatchesForeground(t *testing.T) {
	WatchEvery = 5 * time.Millisecond
	f := newFixture(t)
	release := make(chan bool)
	f.srv.OnFile = func(string) bool { return <-release }
	defer func() { // never leave downloads blocked
		go func() {
			for {
				select {
				case release <- true:
				case <-time.After(time.Second):
					return
				}
			}
		}()
	}()
	clock := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	fixed := func() time.Time { return clock }

	// A: our own sync, at the plan
	mA := New(f.env)
	drive(t, mA, mA.Init())
	press(t, mA, "enter")
	a, ok := mA.top().(*syncScreen)
	if !ok || a.stage != "confirm" {
		t.Fatalf("A: %T %+v", mA.top(), a)
	}
	a.now = fixed
	// B: another Model on the same card watches it
	mB := New(f.env)
	drive(t, mB, mB.Init())
	_, cmd := mB.Update(key("enter"))
	b := mB.top().(*syncScreen)
	b.now = fixed
	sb := &stepper{t, mB, cmd}
	sb.step() // lockedMsg
	for i := 0; i < 100 && !(b.live && b.st.Stage == qsync.StagePlanned); i++ {
		sb.step()
	}
	b.now = fixed
	same := func(when string, prompt bool) {
		t.Helper()
		va, vb := a.view(mA), b.view(mB)
		if prompt {
			if !strings.Contains(va, "Press enter to sync.") || !strings.Contains(vb, "Starting…") {
				t.Fatalf("%s: prompts\nA:\n%s\nB:\n%s", when, va, vb)
			}
			vb = strings.Replace(vb, sAccent.Render("  Starting…"), sAccent.Render("  Press enter to sync."), 1)
		}
		if va != vb {
			t.Fatalf("%s: watched screen differs\n--- A (own sync)\n%s\n--- B (watching)\n%s", when, va, vb)
		}
		t.Logf("%s:\n%s", when, vb)
		if strings.Contains(vb, "Sync stopped") {
			t.Fatalf("%s:\n%s", when, vb)
		}
	}
	if !strings.Contains(a.view(mA), "+ Music/") {
		t.Fatalf("plan lists no paths:\n%s", a.view(mA))
	}
	same("plan", true)

	// run; let two downloads through, then hold
	mA.Update(key("enter"))
	release <- true
	release <- true
	deadline := time.Now().Add(5 * time.Second)
	for {
		st, _ := a.sess.Status()
		if st.Event.Phase == "download" && st.Event.Done == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("A never got to 2 downloads: %+v", st.Event)
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(qsync.StatusEvery + 100*time.Millisecond) // the trailing write
	a.fromSession()
	sb.step()
	if b.st.Event.Done != 2 || len(b.st.Recent) != 2 {
		t.Fatalf("B: %+v recent %v", b.st.Event, b.st.Recent)
	}
	same("progress", false)

	// paused (B1-T08 sends a "paused" event): both say why, in place of the bar
	a.sess.Progress(qsync.Event{Phase: qsync.PhasePaused, File: "firmware update"})
	a.fromSession()
	sb.step()
	if b.st.Stage != qsync.StagePaused {
		t.Fatalf("B not paused: %+v", b.st)
	}
	same("paused", false)
	if v := b.view(mB); !strings.Contains(v, "Paused for firmware update") || strings.Contains(v, "download 2/3") {
		t.Fatal(v)
	}

	// finish: A gets its doneMsg, B its finished status
	go func() {
		for i := 0; i < 10; i++ {
			select {
			case release <- true:
			case <-time.After(time.Second):
				return
			}
		}
	}()
	for a.stage != "done" {
		select {
		case msg := <-a.ch:
			mA.Update(msg)
		case <-time.After(5 * time.Second):
			t.Fatal("A never finished")
		}
	}
	for i := 0; i < 400 && b.stage != "done"; i++ {
		sb.step()
	}
	if a.err != nil || a.result == nil || a.result.Added == 0 {
		t.Fatalf("A result %+v %v", a.result, a.err)
	}
	same("result", false)
}

// A paused status (B1-T08) is drawn with its note instead of the bar.
func TestRenderPaused(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	ss := newSyncScreen(m, f.card)
	ss.stage = "watching"
	ss.live = true
	ss.st = qsync.Status{Stage: qsync.StagePaused, Note: "firmware update",
		Plan: &qsync.PlanInfo{Wanted: 3, Add: 3}, Event: qsync.Event{Phase: "download", Done: 1, Total: 3}}
	v := ss.view(m)
	if !strings.Contains(v, "Paused for firmware update") || !strings.Contains(v, "Songs wanted: 3") || strings.Contains(v, "download 1/3") {
		t.Fatal(v)
	}
}
