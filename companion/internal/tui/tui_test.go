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
	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/fakesub"
	"quaver/internal/keychain"
	"quaver/internal/profile"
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
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir()) // the control socket
	oldFrame := control.FrameEvery
	control.FrameEvery = 5 * time.Millisecond
	t.Cleanup(func() { control.FrameEvery = oldFrame })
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
		Poll:      -1, // tests probe Home themselves (probeHome)
	}
	// stop this process's syncs (the in-process owner) before the temp dirs
	// go: a cancelled or finished run still writes its status file and log
	// for a moment (cleanups run last-in first-out)
	t.Cleanup(env.shutdown)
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
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "ctrl+g":
		return tea.KeyMsg{Type: tea.KeyCtrlG}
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
			newSetup(m, f.fresh), newSyncScreen(m, f.card), newUpdates(m, f.card), newPlayerSettings(m, f.card),
			newPodcasts(m), newPodcastSearch(m), newPodcastForm(m, formFeedURL), newPodcastForm(m, formOPML),
			newPlayerScreen(m, f.card), newPassphrase(&playerState{}, "Create a passphrase", "", nil),
			newProfiles(&playerState{}), newOffer(newProfiles(&playerState{}), profile.Profile{Name: "Studio"}),
			&confirm{name: "Change the passphrase", text: "Sure?"}}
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

// B1-T07/B1-T10: two TUIs on the same card at once. The first asks the
// owner (itself: no agent) to sync and confirms the plan over the socket;
// the second follows the same sync and draws exactly the same screen: the
// plan, the progress with recent items, a pause, then the result.
func TestTwoTUIsDrawTheSameSync(t *testing.T) {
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

	// A: asks for the sync, waits at the plan
	mA := New(f.env)
	drive(t, mA, mA.Init())
	press(t, mA, "enter")
	a, ok := mA.top().(*syncScreen)
	if !ok || a.stage != "confirm" || !a.started || a.conn == nil || a.conn.Local == nil {
		t.Fatalf("A: %T %+v", mA.top(), a)
	}
	a.now = fixed
	// B: another TUI (its own Model and Env) follows it through the socket
	e := f.env
	envB := &Env{Cfg: e.Cfg, SaveCfg: e.SaveCfg, Keys: e.Keys, Roots: e.Roots, AgentRunning: e.AgentRunning,
		Version: e.Version, Deps: e.Deps, ClientFor: e.ClientFor, Poll: -1}
	t.Cleanup(envB.shutdown)
	mB := New(envB)
	drive(t, mB, mB.Init())
	_, cmd := mB.Update(key("enter"))
	b := mB.top().(*syncScreen)
	b.now = fixed
	sb := &stepper{t, mB, cmd}
	for i := 0; i < 100 && !(b.conn != nil && b.st.Stage == qsync.StagePlanned); i++ {
		sb.step()
	}
	if b.started || b.conn.Local != nil || b.owner.PID != os.Getpid() || b.stage != "watching" {
		t.Fatalf("B should follow A's sync: started %v owner %+v stage %s", b.started, b.owner, b.stage)
	}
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
			t.Fatalf("%s: watched screen differs\n--- A (asked for it)\n%s\n--- B (following)\n%s", when, va, vb)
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

	// A confirms (over the socket); two downloads go through, then hold
	_, cmdA := mA.Update(key("enter"))
	sa := &stepper{t, mA, cmdA}
	release <- true
	release <- true
	at := func(s *stepper, sc *syncScreen, cond func() bool) {
		t.Helper()
		for i := 0; i < 400 && !cond(); i++ {
			s.step()
		}
		if !cond() {
			t.Fatalf("not reached: %+v", sc.st.Event)
		}
	}
	two := func(sc *syncScreen) func() bool {
		return func() bool { return sc.st.Event.Phase == "download" && sc.st.Event.Done == 2 && len(sc.st.Recent) == 2 }
	}
	at(sa, a, two(a))
	at(sb, b, two(b))
	if a.stage != "running" {
		t.Fatalf("A stage %s", a.stage)
	}
	same("progress", false)

	// an install pauses it over the socket: both say why, in place of the bar
	c, err := control.Dial(control.SocketPath(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Pause(f.card, qsync.PausedFor); err != nil {
		t.Fatal(err)
	}
	paused := func(sc *syncScreen) func() bool { return func() bool { return sc.st.Stage == qsync.StagePaused } }
	at(sa, a, paused(a))
	at(sb, b, paused(b))
	same("paused", false)
	if v := b.view(mB); !strings.Contains(v, "Paused for firmware update") || strings.Contains(v, "download 2/3") {
		t.Fatal(v)
	}

	// carry on and finish
	go func() {
		for i := 0; i < 10; i++ {
			select {
			case release <- true:
			case <-time.After(time.Second):
				return
			}
		}
	}()
	if err := c.Resume(f.card, qsync.PausedFor); err != nil {
		t.Fatal(err)
	}
	done := func(sc *syncScreen) func() bool { return func() bool { return sc.stage == "done" } }
	at(sa, a, done(a))
	at(sb, b, done(b))
	if a.err != nil || a.result == nil || a.result.Added == 0 {
		t.Fatalf("A result %+v %v", a.result, a.err)
	}
	same("result", false)
}

// B1-T10: with the agent running, the TUI doesn't sync in-process: it
// follows the agent's sync, and p and x pause, resume and stop it.
func TestTUIFollowsAgentSync(t *testing.T) {
	f := newFixture(t)
	release := make(chan bool)
	stopFeed := make(chan struct{})
	defer close(stopFeed) // never leave a download blocked (the server's Close waits for it)
	f.srv.OnFile = func(string) bool {
		select {
		case v := <-release:
			return v
		case <-stopFeed:
			return false
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deps := f.env.Deps
	owner := control.ServeAgent(ctx, control.Options{Version: "test", Owner: control.Config{
		Open: func(ctx context.Context, mount string) (*qsync.Session, error) {
			return qsync.Open(ctx, mount, f.srv.Client(), deps, false)
		}}}, cancel)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if c, err := control.Dial(control.SocketPath(), "test"); err == nil && c.Hello.Kind == "agent" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the agent never served")
		}
		time.Sleep(10 * time.Millisecond)
	}
	agentDone := make(chan control.Frame, 1)
	go func() { agentDone <- owner.Run(ctx, f.card) }() // the agent found the card
	release <- true                                     // one download

	m := New(f.env)
	drive(t, m, m.Init())
	_, cmd := m.Update(key("enter"))
	ss := m.top().(*syncScreen)
	st := &stepper{t, m, cmd}
	for i := 0; i < 400 && !(ss.conn != nil && ss.st.Event.Phase == "download" && ss.st.Event.Done >= 1); i++ {
		st.step()
	}
	if ss.started || ss.owner.Kind != "agent" || ss.stage != "watching" || ss.conn.Local != nil {
		t.Fatalf("TUI should follow the agent's sync: started %v owner %+v stage %s", ss.started, ss.owner, ss.stage)
	}
	if k := ss.keys(); !strings.Contains(k, "agent") || !strings.Contains(k, "p pause") {
		t.Fatal(k)
	}
	press(t, m, "p") // pause
	for i := 0; i < 400 && ss.st.Stage != qsync.StagePaused; i++ {
		st.step()
	}
	if ss.st.Stage != qsync.StagePaused || ss.st.Note != qsync.PausedByUser || !strings.Contains(m.View(), "Paused") {
		t.Fatalf("not paused: %+v\n%s", ss.st, m.View())
	}
	press(t, m, "p") // resume
	for i := 0; i < 400 && ss.st.Stage == qsync.StagePaused; i++ {
		st.step()
	}
	press(t, m, "x") // stop
	for i := 0; i < 400 && ss.stage != "done"; i++ {
		st.step()
	}
	if ss.stage != "done" || ss.err == nil || !strings.Contains(ss.err.Error(), "stopped") {
		t.Fatalf("after x: stage %s err %v", ss.stage, ss.err)
	}
	if fr := <-agentDone; !strings.Contains(fr.Status.Err, "stopped") {
		t.Fatalf("agent's run: %+v", fr.Status)
	}
	if device.ReadLock(f.card) != nil {
		t.Fatal("lock left after stop")
	}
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

// unreadable makes the fake server Navidrome with 40 more songs it can't
// read (the real case: its music folders were drwx------).
func (f *fixture) unreadable() {
	f.srv.Type = "navidrome"
	base := f.srv.Songs[0]
	for i := range 40 {
		x := base
		x.ID, x.Title, x.Track = fmt.Sprintf("m%02d", i), fmt.Sprintf("Many %02d", i), i+3
		f.srv.Songs = append(f.srv.Songs, x)
	}
	f.srv.FileError = func(id string) (int, int, string) {
		return 500, 0, "Internal Server Error: open /music/Alpha/First/" + id + ".flac: permission denied"
	}
}

// shot saves a screen's view (ANSI) for the PR's screenshots when
// QUAVER_TUI_SHOTS names a folder.
func shot(t *testing.T, m *Model, name string) {
	if dir := os.Getenv("QUAVER_TUI_SHOTS"); dir != "" {
		os.WriteFile(filepath.Join(dir, name+".ans"), []byte(m.View()), 0o644)
	}
}

func wantSummary(t *testing.T, v string) {
	t.Helper()
	for _, s := range []string{"Sync stopped early: Server problem", "Navidrome couldn't read this file: /music/Alpha/First/",
		"songs failed, first Music/", "Next: Check the music folder permissions on the server", "This isn't a Quaver problem"} {
		if !strings.Contains(v, s) {
			t.Fatalf("no %q in\n%s", s, v)
		}
	}
	if n := strings.Count(v, "✗"); n > showFailed {
		t.Fatalf("%d failed songs listed", n)
	}
}

// B1-T12: a sync where the server can't read any file stops early, and the
// sync screen shows one summary: the cause, the count and first example,
// the next step.
func TestSyncScreenServerProblem(t *testing.T) {
	f := newFixture(t)
	f.unreadable()
	m := New(f.env)
	m.width, m.height = 100, 40
	ss := openSync(t, m)
	press(t, m, "enter")
	if ss.stage != "done" || ss.st.Problem == nil || !ss.st.Problem.Stopped {
		t.Fatalf("stage %s problem %+v err %v", ss.stage, ss.st.Problem, ss.err)
	}
	wantSummary(t, m.View())
	shot(t, m, "foreground")
}

// The same summary when the TUI watches a sync another process runs.
func TestWatchedSyncServerProblem(t *testing.T) {
	WatchEvery = 5 * time.Millisecond
	f := newFixture(t)
	f.unreadable()
	release := make(chan struct{})
	f.srv.OnFile = func(string) bool { <-release; return true }
	bg, err := qsync.Open(context.Background(), f.card, f.srv.Client(), f.env.Deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := bg.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		r, err := bg.Execute(context.Background())
		bg.Finish(false, r, err)
		bg.Close()
		close(done)
	}()
	m := New(f.env)
	m.width, m.height = 100, 40
	ss := openSync(t, m)
	if ss.stage != "watching" {
		t.Fatalf("stage %q, want watching\n%s", ss.stage, m.View())
	}
	close(release)
	<-done
	pollUntil(t, m, ss, func() bool { return ss.stage == "done" })
	if !ss.watched || ss.st.Problem == nil {
		t.Fatalf("watched %v problem %+v", ss.watched, ss.st.Problem)
	}
	wantSummary(t, m.View())
	shot(t, m, "watched")
}

// B1-T13: a playlist edit Navidrome refuses (not the user's playlist) is
// a warning under the result; the sync is done.
func TestSyncScreenPlaylistWarning(t *testing.T) {
	f := newFixture(t)
	f.srv.Type = "navidrome"
	d, err := config.LoadDevice(f.card)
	if err != nil {
		t.Fatal(err)
	}
	d.Playlists = config.Playlists{Mode: "all"}
	d.Save(f.card)
	bg, err := qsync.Open(context.Background(), f.card, f.srv.Client(), f.env.Deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := bg.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := bg.Execute(context.Background())
	bg.Finish(false, r, err)
	bg.Close()
	if err != nil {
		t.Fatal(err)
	}
	st, _ := device.LoadState(f.card)
	gym := filepath.Join(f.card, "Playlists", "Gym.m3u8")
	b, err := os.ReadFile(gym)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(gym, append(b, "#EXTINF:200,Alpha - Song s1\n../"+st.Songs["s1"].Path+"\n"...), 0o644)
	f.srv.PlaylistError = func(name string) int {
		if name == "Gym" {
			return 50
		}
		return 0
	}
	m := New(f.env)
	m.width, m.height = 100, 40
	ss := openSync(t, m)
	press(t, m, "enter")
	if ss.stage != "done" || ss.err != nil || ss.result == nil || len(ss.result.Warnings) != 1 {
		t.Fatalf("stage %s err %v result %+v", ss.stage, ss.err, ss.result)
	}
	v := m.View()
	for _, s := range []string{"✓ Done:", "playlists updated 0", "⚠ Warning: Server problem",
		"Navidrome won't let you edit 'Gym' (it isn't yours)", "Next: Your changes are kept on the player.",
		"This isn't a Quaver problem"} {
		if !strings.Contains(v, s) {
			t.Fatalf("no %q in\n%s", s, v)
		}
	}
	shot(t, m, "playlist-warning")
}

// Home names this build's brew services formula when the agent isn't
// running (B1-T18): quaver-beta in a beta build, quaver in a stable one.
func TestHomeAgentHintFollowsBuildChannel(t *testing.T) {
	f := newFixture(t)
	old := config.DefaultChannel
	defer func() { config.DefaultChannel = old }()
	oldOS := goos
	defer func() { goos = oldOS }()
	goos = "darwin"
	for ch, want := range map[string]string{"beta": "quaver-beta", "": "quaver"} {
		config.DefaultChannel = ch
		m := New(f.env)
		if v := m.View(); !strings.Contains(v, "not running (brew services start "+want+")") {
			t.Errorf("channel %q: %s", ch, v)
		}
	}
	// B1-T55: on Linux, quaver agent install (a systemd service that
	// outlives the login, brew or not)
	goos = "linux"
	if v := New(f.env).View(); !strings.Contains(v, "not running (quaver agent install)") {
		t.Error(v)
	}
}
