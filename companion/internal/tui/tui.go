// SPDX-License-Identifier: GPL-2.0-or-later

// Package tui is the full-screen Bubble Tea terminal UI.
package tui

import (
	"context"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	gosync "sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"quaver/internal/agent"
	"quaver/internal/briefing"
	"quaver/internal/cardsettings"
	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/firmware"
	"quaver/internal/keychain"
	"quaver/internal/known"
	"quaver/internal/podcast"
	"quaver/internal/sounds"
	"quaver/internal/subsonic"
	qsync "quaver/internal/sync"
)

// Env holds dependencies (injectable for tests).
type Env struct {
	Cfg          *config.Config
	SaveCfg      func() error
	Keys         keychain.Store
	Roots        func() []string
	AgentRunning func() bool
	HTTP         *http.Client
	Version      string
	Deps         qsync.Deps
	// ClientFor builds a client for a device (defaults to sync.ClientFor).
	ClientFor func(dev *config.Device) (*subsonic.Client, error)
	// Connect reaches the owner of the syncs (B1-T10): the agent, another
	// quaver, or this one, serving the control socket meanwhile.
	Connect func() (*control.Conn, error)
	// SelfCheck says when a newer quaver is available (B1-T22); nil: off.
	SelfCheck *firmware.SelfCheck
	// Searcher finds podcasts for the Podcasts screen (B1-T41); defaults to
	// Apple's directory.
	Searcher podcast.Searcher
	// Cards is this computer's list of cards (B1-T54); defaults to
	// cards.yaml in the config directory.
	Cards *known.Registry
	// Now is the clock (tests fake it); defaults to time.Now.
	Now func() time.Time
	// Poll is how often Home looks for cards plugged in or unplugged
	// (default a second; negative: never, as in tests, which probe).
	Poll time.Duration
	// Mount mounts the cards nothing mounted (B1-T70: a Linux server, when
	// the agent isn't running) as Home looks for cards, and says why when
	// there are none. nil: nothing is mounted.
	Mount *device.LocalMount
	// BriefingEnv is the Daily Briefing's sources' environment for its
	// preview (DB-T04; tests point it at fakes), and PlayAudio plays a
	// voice's sample. Default: the real services, the system's player.
	BriefingEnv func() *briefing.Env
	PlayAudio   func(path string) error
	// PlaySound plays the start of a sound (SFS-T02; tests fake it).
	PlaySound func(ctx context.Context, path string) error

	mu     gosync.Mutex
	locals []*control.Local // this process as the owner
	log    *slog.Logger
	// shareErr is the last merge's error (shared.go: one look at a time).
	shareErr string
}

// goos is the OS the hints are for (tests set it).
var goos = runtime.GOOS

func (e *Env) defaults() {
	if e.SaveCfg == nil {
		e.SaveCfg = e.Cfg.Save
	}
	if e.Keys == nil {
		e.Keys = keychain.Default // B1-T55: the keyring, else a 0600 file
	}
	if e.Roots == nil {
		watch := e.Cfg.Agent.WatchPaths // Cfg is reloaded under commands (DB-T08)
		e.Roots = func() []string { return append(device.Roots(watch), e.Mount.Roots()...) }
	}
	if e.AgentRunning == nil {
		e.AgentRunning = agent.Running
	}
	if e.HTTP == nil {
		e.HTTP = http.DefaultClient
	}
	if e.ClientFor == nil {
		// runs in commands, while Cfg may be reloaded (DB-T08): from the
		// file, if that's where Cfg is from
		cfg, fromFile := e.Cfg, e.Cfg.FromFile()
		e.ClientFor = func(d *config.Device) (*subsonic.Client, error) {
			c := cfg
			if fromFile {
				var err error
				if c, err = config.Load(); err != nil {
					return nil, err
				}
			}
			return qsync.ClientFor(c, e.Keys, d)
		}
	}
	if e.Connect == nil {
		e.Connect = e.connect
	}
	if e.Searcher == nil {
		e.Searcher = &podcast.ITunes{HTTP: e.HTTP}
	}
	if e.Now == nil {
		e.Now = time.Now
	}
	if e.Cards == nil {
		e.Cards = known.Default()
	}
	if e.Cards.Now == nil {
		e.Cards.Now = e.Now
	}
	if e.BriefingEnv == nil {
		e.BriefingEnv = func() *briefing.Env { return &briefing.Env{HTTP: &http.Client{Timeout: 30 * time.Second}} }
	}
	if e.PlaySound == nil {
		e.PlaySound = sounds.Play
	}
	if e.PlayAudio == nil {
		e.PlayAudio = playAudio
	}
	if e.Poll == 0 {
		e.Poll = time.Second
	}
}

// connect reaches the owner, or makes this process the owner: its syncs
// use the TUI's client and dependencies.
func (e *Env) connect() (*control.Conn, error) {
	e.mu.Lock()
	if e.Deps.Log == nil && e.log == nil {
		if lg, _, err := qsync.NewLogger(nil); err == nil { // one log file for the TUI's lifetime
			e.log = lg
		}
	}
	deps := e.Deps
	if deps.Log == nil {
		deps.Log = e.log
	}
	if deps.Cards == nil {
		deps.Cards = e.Cards // B1-T54
	}
	if deps.UpdateFirmware == nil {
		deps.UpdateFirmware = firmware.Hook(deps.Log) // B1-T21
	}
	e.mu.Unlock()
	return control.Connect(control.Options{Version: e.Version, Kind: "tui", Owner: control.Config{
		Open: func(ctx context.Context, mount string) (*qsync.Session, error) {
			st := &cardsettings.Store{Log: deps.Log}
			if k, ok := e.Keys.(cardsettings.Keys); ok {
				st.Keys = k
			}
			if _, err := st.Merge(mount); err != nil && deps.Log != nil { // DB-T08
				deps.Log.Warn("couldn't merge the card's settings", "mount", mount, "err", err)
			}
			dev, err := config.LoadDevice(mount)
			if err != nil {
				return nil, err
			}
			cl, err := e.ClientFor(dev)
			if err != nil {
				return nil, err
			}
			return qsync.Open(ctx, mount, cl, deps, false)
		},
		Notify: e.Cfg.Agent.Notify,
		Log:    deps.Log,
	}, OnLocal: func(l *control.Local) {
		e.mu.Lock()
		e.locals = append(e.locals, l)
		e.mu.Unlock()
	}})
}

// logger is the sync log (one file for the TUI's lifetime), or nil.
func (e *Env) logger() *slog.Logger {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Deps.Log != nil {
		return e.Deps.Log
	}
	if e.log == nil {
		if lg, _, err := qsync.NewLogger(nil); err == nil {
			e.log = lg
		}
	}
	return e.log
}

// shutdown stops the syncs this process owns (cleanly) as the TUI exits.
func (e *Env) shutdown() {
	e.mu.Lock()
	ls := e.locals
	e.locals = nil
	e.mu.Unlock()
	for _, l := range ls {
		l.Shutdown(30 * time.Second)
	}
}

// Palette (plan §3.2), adapting to the terminal background.
var (
	cFg     = lipgloss.AdaptiveColor{Light: "#1C1C1E", Dark: "#F2F2F4"}
	cSecond = lipgloss.AdaptiveColor{Light: "#6E6E73", Dark: "#9A9AA0"}
	cAccent = lipgloss.AdaptiveColor{Light: "#2F6FEB", Dark: "#5B8CFF"}
	cSelect = lipgloss.AdaptiveColor{Light: "#DCE6FA", Dark: "#1E2A45"}
	cError  = lipgloss.AdaptiveColor{Light: "#C62828", Dark: "#FF6B6B"}

	sTitle   = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	sText    = lipgloss.NewStyle().Foreground(cFg)
	sDim     = lipgloss.NewStyle().Foreground(cSecond)
	sSel     = lipgloss.NewStyle().Foreground(cFg).Background(cSelect).Bold(true)
	sErr     = lipgloss.NewStyle().Foreground(cError)
	sAccent  = lipgloss.NewStyle().Foreground(cAccent)
	sFrame   = lipgloss.NewStyle().Padding(1, 2)
	sSection = lipgloss.NewStyle().Foreground(cSecond).Bold(true).MarginTop(1)
)

// screen is one page of the UI.
type screen interface {
	title() string
	update(m *Model, msg tea.Msg) tea.Cmd
	view(m *Model) string
	keys() string // help line
}

// capturer is implemented by screens with text input (they get raw keys like q and esc).
type capturer interface{ capturing() bool }

// Model is the root model.
type Model struct {
	env    *Env
	stack  []screen
	width  int
	height int
	help   bool
	status string
	err    string
	// update is "quaver X is available: brew upgrade …" (B1-T22), or "".
	update string
	// cards are the ones plugged in, as of the last look at their settings
	// (shared.go), and notNow the ones whose passphrase the user won't enter
	// until quaver is opened again (SET-T03).
	cards  []pluggedIn
	notNow map[string]bool
}

// updateNoticeMsg is a background update check's notice.
type updateNoticeMsg string

// checkUpdate shows the cached notice at once and, when the cache is
// stale, refreshes it in the background (the screen never waits).
func (m *Model) checkUpdate() tea.Cmd {
	c := m.env.SelfCheck
	if c == nil {
		return nil
	}
	m.update = c.Notice()
	if !c.Stale() {
		return nil
	}
	c.Claim()
	return func() tea.Msg {
		n, _ := c.Refresh(context.Background())
		return updateNoticeMsg(n)
	}
}

// New returns the root model on the Home screen.
func New(env *Env) *Model {
	env.defaults()
	m := &Model{env: env}
	m.stack = []screen{newHome(m)}
	return m
}

func (m *Model) top() screen { return m.stack[len(m.stack)-1] }

func (m *Model) push(s screen) tea.Cmd {
	m.stack = append(m.stack, s)
	m.err, m.status = "", ""
	if i, ok := s.(interface{ init(*Model) tea.Cmd }); ok {
		return i.init(m)
	}
	return nil
}

func (m *Model) pop() tea.Cmd {
	if len(m.stack) > 1 {
		m.stack = m.stack[:len(m.stack)-1]
	}
	m.err, m.status = "", ""
	if r, ok := m.top().(interface{ refresh(*Model) tea.Cmd }); ok {
		return r.refresh(m)
	}
	return nil
}

func (m *Model) fail(err error) {
	if err != nil {
		m.err = err.Error()
	}
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	upd := tea.Batch(m.checkUpdate(), shareSettings(m.env, 0))
	if i, ok := m.top().(interface{ init(*Model) tea.Cmd }); ok {
		return tea.Batch(i.init(m), upd)
	}
	return upd
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case updateNoticeMsg:
		if msg != "" {
			m.update = string(msg)
		}
		return m, nil
	case sharedMsg:
		return m, m.shared(msg)
	case playerMsg: // SET-T03: for a screen that may be under a prompt
		return m, msg.s.update(m, msg)
	case passphraseMsg:
		return m, msg.s.update(m, msg)
	case repairedMsg:
		return m, msg.s.update(m, msg)
	case removedMsg:
		return m, msg.s.update(m, msg)
	case briefingRemadeMsg:
		return m, msg.s.update(m, msg.result)
	case homeProbeMsg, cardsMsg:
		// Home's, even under another screen (B1-T54: live plug and unplug)
		return m, m.stack[0].update(m, msg)
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.MouseMsg:
		if msg.Action == tea.MouseActionPress {
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				return m, m.top().update(m, tea.KeyMsg{Type: tea.KeyUp})
			case tea.MouseButtonWheelDown:
				return m, m.top().update(m, tea.KeyMsg{Type: tea.KeyDown})
			}
		}
		return m, nil
	case tea.KeyMsg:
		capt := false
		if c, ok := m.top().(capturer); ok {
			capt = c.capturing()
		}
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "q":
			if !capt {
				if len(m.stack) == 1 {
					return m, tea.Quit
				}
				return m, m.pop()
			}
		case "?":
			if !capt {
				m.help = !m.help
				return m, nil
			}
		case "esc":
			if !capt && len(m.stack) > 1 {
				return m, m.pop()
			}
		}
	}
	return m, m.top().update(m, msg)
}

// View implements tea.Model.
func (m *Model) View() string {
	var b strings.Builder
	crumbs := make([]string, len(m.stack))
	for i, s := range m.stack {
		crumbs[i] = s.title()
	}
	b.WriteString(sTitle.Render("♪ Quaver") + sDim.Render("  "+strings.Join(crumbs, " › ")) + "\n\n")
	b.WriteString(m.top().view(m))
	b.WriteString("\n")
	if m.status != "" {
		b.WriteString("\n" + sAccent.Render(m.status))
	}
	if m.err != "" {
		b.WriteString("\n" + sErr.Render("✗ "+m.err))
	}
	help := "? help · q quit"
	if m.help {
		help = m.top().keys() + " · esc back · ? hide help · q quit"
	}
	b.WriteString("\n\n" + sDim.Render(help))
	return sFrame.Render(b.String())
}

// list is a simple cursor helper.
type list struct{ cursor, n int }

func (l *list) move(msg tea.KeyMsg) bool {
	switch msg.String() {
	case "up", "k":
		if l.cursor > 0 {
			l.cursor--
		}
		return true
	case "down", "j":
		if l.cursor < l.n-1 {
			l.cursor++
		}
		return true
	case "home", "g":
		l.cursor = 0
		return true
	case "end", "G":
		l.cursor = max(l.n-1, 0)
		return true
	}
	return false
}

func row(sel bool, s string) string {
	if sel {
		return sSel.Render("› "+s) + "\n"
	}
	return sText.Render("  "+s) + "\n"
}

func check(b bool) string {
	if b {
		return "[x]"
	}
	return "[ ]"
}

// Run starts the full-screen UI.
func Run(env *Env) error {
	_, err := tea.NewProgram(New(env), tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	env.shutdown()
	return err
}
