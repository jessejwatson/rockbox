// SPDX-License-Identifier: GPL-2.0-or-later
package tui

// The Podcasts screen (B1-T41): the shows this computer subscribes to
// (config.yaml podcasts.subscriptions), search, add by feed URL, OPML
// import, unsubscribe, and the computer-wide pre-download toggle
// (podcasts.cache). The cards' own podcast settings are a group in Device
// settings (settings.go).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/podcast"
)

// podcastTimeout bounds a search or a feed read from the TUI.
const podcastTimeout = 30 * time.Second

// ---- the list ----

// podcasts lists the subscriptions under the pre-download toggle (row 0).
type podcasts struct {
	list
	// confirm is the subscription waiting for y to unsubscribe, or -1.
	confirm int
}

func newPodcasts(m *Model) *podcasts { return &podcasts{confirm: -1} }

func (p *podcasts) title() string { return "Podcasts" }
func (p *podcasts) keys() string {
	return "↑/↓ move · / search · a add by feed URL · i import OPML · d unsubscribe · space pre-download on/off"
}

func (p *podcasts) subs(m *Model) []config.Subscription { return m.env.Cfg.Podcasts.Subscriptions }

func (p *podcasts) update(m *Model, msg tea.Msg) tea.Cmd {
	p.n = len(p.subs(m)) + 1
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	if p.confirm >= 0 {
		i := p.confirm
		p.confirm = -1
		if k.String() == "y" && i < len(p.subs(m)) {
			pc := &m.env.Cfg.Podcasts
			sub, _ := pc.Unsubscribe(pc.Subscriptions[i].FeedURL)
			if err := m.env.SaveCfg(); err != nil {
				m.fail(err)
				return nil
			}
			m.status = "Unsubscribed from " + sub.Title + "."
			p.cursor = min(p.cursor, len(p.subs(m)))
		} else {
			m.status = "Kept it."
		}
		return nil
	}
	if p.move(k) {
		return nil
	}
	switch k.String() {
	case "/", "s":
		return m.push(newPodcastSearch(m))
	case "a":
		return m.push(newPodcastForm(m, formFeedURL))
	case "i":
		return m.push(newPodcastForm(m, formOPML))
	case " ", "enter", "c":
		if p.cursor == 0 || k.String() == "c" {
			pc := &m.env.Cfg.Podcasts
			pc.Cache = !pc.Cache
			if err := m.env.SaveCfg(); err != nil {
				pc.Cache = !pc.Cache
				m.fail(err)
				return nil
			}
			m.status = "Pre-download on this computer: " + onOff(pc.Cache) + "."
		}
	case "d", "delete", "backspace":
		if i := p.cursor - 1; i >= 0 && i < len(p.subs(m)) {
			p.confirm = i
			m.err, m.status = "", ""
		}
	}
	return nil
}

func (p *podcasts) view(m *Model) string {
	var b strings.Builder
	pc := m.env.Cfg.Podcasts
	b.WriteString(row(p.cursor == 0, fmt.Sprintf("%-40s %s", "Pre-download episodes on this computer", onOff(pc.Cache))))
	b.WriteString(sDim.Render("  New episodes are downloaded here in the background, so a sync only copies them.") + "\n")
	b.WriteString(sSection.Render("Subscriptions") + "\n")
	if len(pc.Subscriptions) == 0 {
		b.WriteString(sDim.Render("  No podcasts yet. Press / to search, a to add a feed URL, or i to import an OPML file.") + "\n")
	}
	for i, s := range pc.Subscriptions {
		b.WriteString(row(p.cursor == i+1, s.Title+sDim.Render(" · "+s.FeedURL)))
		if p.confirm == i {
			b.WriteString(sAccent.Render("  Unsubscribe from "+s.Title+"? y to confirm, any other key to keep it") + "\n")
		}
	}
	return b.String()
}

// ---- search ----

// searchMsg is a search's answer; seq tells a stale one from the latest.
type searchMsg struct {
	seq   int
	shows []podcast.Show
	err   error
}

// podcastSearch is a search box over a result list: enter in the box
// searches, ↓ moves into the results, enter on one subscribes to it.
type podcastSearch struct {
	list
	input     textinput.Model
	spin      spinner.Model
	seq       int
	searching bool
	searched  string // the terms of the results shown
	shows     []podcast.Show
	err       error
}

func newPodcastSearch(m *Model) *podcastSearch {
	ti := textinput.New()
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.Placeholder = "show name, topic or host"
	ti.CharLimit = 200
	ti.Width = 48
	ti.Focus()
	sp := spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(sAccent))
	return &podcastSearch{input: ti, spin: sp}
}

func (s *podcastSearch) title() string { return "Search" }
func (s *podcastSearch) keys() string {
	return "enter search · ↓ results · enter on a result subscribes · ↑ back to the box · esc back"
}

// capturing: typing goes to the box, so q and ? are text there.
func (s *podcastSearch) capturing() bool { return s.input.Focused() }

func (s *podcastSearch) search(m *Model) tea.Cmd {
	terms := strings.TrimSpace(s.input.Value())
	if terms == "" {
		return nil
	}
	s.seq++
	s.searching, s.err = true, nil
	seq, sr := s.seq, m.env.Searcher
	run := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), podcastTimeout)
		defer cancel()
		shows, err := sr.Search(ctx, terms)
		return searchMsg{seq: seq, shows: shows, err: err}
	}
	s.searched = terms
	// the search first: a test's driver runs a batch in order
	return tea.Batch(run, s.spin.Tick)
}

func (s *podcastSearch) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if !s.searching {
			return nil
		}
		var cmd tea.Cmd
		s.spin, cmd = s.spin.Update(msg)
		return cmd
	case searchMsg:
		if msg.seq != s.seq {
			return nil // an older search, overtaken by a newer one
		}
		s.searching = false
		s.shows, s.err = msg.shows, msg.err
		s.cursor, s.n = 0, len(s.shows)
		return nil
	case tea.KeyMsg:
		if s.input.Focused() {
			switch msg.String() {
			case "esc":
				return m.pop()
			case "enter":
				return s.search(m)
			case "down", "tab":
				if len(s.shows) > 0 {
					s.input.Blur()
					s.cursor = 0
				}
				return nil
			}
			var cmd tea.Cmd
			s.input, cmd = s.input.Update(msg)
			return cmd
		}
		switch msg.String() {
		case "up", "k":
			if s.cursor == 0 {
				s.input.Focus()
				return nil
			}
		case "/", "shift+tab":
			s.input.Focus()
			return nil
		case "enter", " ":
			if s.cursor < len(s.shows) {
				sh := s.shows[s.cursor]
				title := sh.Title
				if title == "" {
					title = sh.FeedURL
				}
				if !m.env.Cfg.Podcasts.Subscribe(title, sh.FeedURL) {
					m.status = "Already subscribed to " + title + "."
					return nil
				}
				if err := m.env.SaveCfg(); err != nil {
					m.env.Cfg.Podcasts.Unsubscribe(sh.FeedURL)
					m.fail(err)
					return nil
				}
				m.err, m.status = "", "Subscribed to "+title+"."
			}
			return nil
		}
		s.n = len(s.shows)
		s.move(msg)
	}
	return nil
}

func (s *podcastSearch) view(m *Model) string {
	var b strings.Builder
	b.WriteString(sDim.Render("  Search  ") + s.input.View() + "\n")
	b.WriteString(sDim.Render("  Your search terms are sent to Apple (the iTunes podcast directory).") + "\n\n")
	switch {
	case s.searching:
		b.WriteString("  " + s.spin.View() + sAccent.Render(" Searching for “"+s.searched+"”…") + "\n")
	case s.err != nil:
		b.WriteString(sErr.Render("  ✗ Search failed: "+searchError(s.err)) + "\n")
		b.WriteString(sDim.Render("  Press enter to try again, or add the show by its feed URL (a on Podcasts).") + "\n")
	case s.searched != "" && len(s.shows) == 0:
		b.WriteString(sDim.Render("  No shows with a public feed found for “"+s.searched+"”.") + "\n")
	}
	if !s.searching {
		for i, sh := range s.shows {
			line := sh.Title
			if sh.Author != "" {
				line += sDim.Render(" · " + sh.Author)
			}
			if subscribedFeed(m, sh.FeedURL) {
				line += sAccent.Render("  subscribed")
			}
			b.WriteString(row(!s.input.Focused() && s.cursor == i, line))
		}
	}
	return b.String()
}

// subscribedFeed: FindSubscription also matches a title, so a result counts
// as subscribed only by its feed.
func subscribedFeed(m *Model, feedURL string) bool {
	for _, x := range m.env.Cfg.Podcasts.Subscriptions {
		if config.SameFeed(x.FeedURL, feedURL) {
			return true
		}
	}
	return false
}

// searchError says which side failed: the directory (with its host) or
// the connection.
func searchError(err error) string {
	var he *podcast.HostError
	if errors.As(err, &he) {
		return he.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "no answer from the directory in time"
	}
	return err.Error()
}

// ---- add by feed URL / import OPML ----

type formKind int

const (
	formFeedURL formKind = iota
	formOPML
)

// feedMsg is a feed read's answer for add by URL.
type feedMsg struct {
	url   string
	title string
	err   error
}

// podcastForm is a one-field form: a feed URL to subscribe to, or an OPML
// file to import.
type podcastForm struct {
	kind  formKind
	input textinput.Model
	spin  spinner.Model
	busy  bool
	err   error
}

func newPodcastForm(m *Model, kind formKind) *podcastForm {
	ti := textinput.New()
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.CharLimit = 1024
	ti.Width = 56
	ti.Placeholder = "https://example.com/feed.xml"
	if kind == formOPML {
		ti.Placeholder = "~/Downloads/podcasts.opml"
	}
	ti.Focus()
	sp := spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(sAccent))
	return &podcastForm{kind: kind, input: ti, spin: sp}
}

func (f *podcastForm) title() string {
	if f.kind == formOPML {
		return "Import OPML"
	}
	return "Add by feed URL"
}
func (f *podcastForm) keys() string    { return "enter add · esc back" }
func (f *podcastForm) capturing() bool { return true }

func (f *podcastForm) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if !f.busy {
			return nil
		}
		var cmd tea.Cmd
		f.spin, cmd = f.spin.Update(msg)
		return cmd
	case feedMsg:
		f.busy = false
		if msg.err != nil {
			f.err = msg.err
			return nil
		}
		// the feed was read off the UI's goroutine, against a copy; the
		// config itself changes here
		if !m.env.Cfg.Podcasts.Subscribe(msg.title, msg.url) {
			cmd := m.pop()
			m.status = "Already subscribed to " + msg.title + "."
			return cmd
		}
		if err := m.env.SaveCfg(); err != nil {
			m.env.Cfg.Podcasts.Unsubscribe(msg.url)
			f.err = err
			return nil
		}
		cmd := m.pop()
		m.status = "Subscribed to " + msg.title + "."
		return cmd
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			return m.pop()
		case "enter":
			if f.busy {
				return nil
			}
			f.err = nil
			if f.kind == formOPML {
				return f.importOPML(m)
			}
			return f.addFeed(m)
		}
	}
	var cmd tea.Cmd
	f.input, cmd = f.input.Update(msg)
	return cmd
}

func (f *podcastForm) addFeed(m *Model) tea.Cmd {
	u := strings.TrimSpace(f.input.Value())
	if u == "" {
		return nil
	}
	// podcast.Subscribe checks the address and reads the feed; it runs on a
	// copy of the subscriptions so the UI's config isn't touched meanwhile
	pc := config.Podcasts{Subscriptions: append([]config.Subscription(nil), m.env.Cfg.Podcasts.Subscriptions...)}
	hc := m.env.HTTP
	f.busy = true
	run := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), podcastTimeout)
		defer cancel()
		title, _, err := podcast.Subscribe(ctx, hc, &pc, u)
		return feedMsg{url: u, title: title, err: err}
	}
	return tea.Batch(run, f.spin.Tick)
}

func (f *podcastForm) importOPML(m *Model) tea.Cmd {
	path := expandHome(strings.TrimSpace(f.input.Value()))
	if path == "" {
		return nil
	}
	r, err := os.Open(path)
	if err != nil {
		f.err = err
		return nil
	}
	defer r.Close()
	shows, err := podcast.ParseOPML(r)
	if err != nil {
		if errors.Is(err, podcast.ErrNotOPML) {
			err = fmt.Errorf("%s isn't an OPML subscription list (export one from your podcast app)", filepath.Base(path))
		}
		f.err = err
		return nil
	}
	pc := &m.env.Cfg.Podcasts
	before := append([]config.Subscription(nil), pc.Subscriptions...)
	added := podcast.Import(pc, shows)
	if len(added) > 0 {
		if err := m.env.SaveCfg(); err != nil {
			pc.Subscriptions = before
			f.err = err
			return nil
		}
	}
	cmd := m.pop()
	m.status = fmt.Sprintf("Imported %d show%s from %s", len(added), plural(len(added)), filepath.Base(path))
	if dup := len(shows) - len(added); dup > 0 {
		m.status += fmt.Sprintf(" (%d already subscribed)", dup)
	}
	m.status += "."
	return cmd
}

func (f *podcastForm) view(m *Model) string {
	var b strings.Builder
	label := "Feed URL"
	if f.kind == formOPML {
		label = "OPML file"
	}
	b.WriteString(sDim.Render(fmt.Sprintf("  %-9s", label)) + " " + f.input.View() + "\n\n")
	if f.kind == formOPML {
		b.WriteString(sDim.Render("  Most podcast apps can export your shows as an OPML file. The feeds aren't read now.") + "\n")
	} else {
		b.WriteString(sDim.Render("  The show's RSS feed. It's read once now, to check it and get the show's name.") + "\n")
	}
	if f.busy {
		b.WriteString("  " + f.spin.View() + sAccent.Render(" Reading the feed…") + "\n")
	}
	if f.err != nil {
		b.WriteString(sErr.Render("  ✗ "+f.err.Error()) + "\n")
	}
	return b.String()
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
