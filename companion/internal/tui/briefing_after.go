// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/briefing"
	"quaver/internal/briefing/after"
	"quaver/internal/device"
	qsync "quaver/internal/sync"
)

// DB-T12: the Briefing screen's "After the briefing" (DB-T05's after:)
// and its schedule (DB-T07's schedule:), edited through the same config
// API as `quaver briefing after` and `quaver briefing schedule`.

// The schedule's presets: ←/→ on "On days".
var dayPresets = [][]string{nil, {"mon", "tue", "wed", "thu", "fri"}, {"sat", "sun"}}

// defaultScheduleAt is the time a schedule turned on starts at.
const defaultScheduleAt = "06:00"

// scheduleRows are the When group's schedule rows.
func (s *briefingScreen) scheduleRows(m *Model, add func(brow)) {
	c := s.cfg
	sched, err := c.ScheduleOf()
	if err != nil {
		add(brow{group: "When", label: "Schedule", value: func() string { return sErr.Render(err.Error()) },
			open: func(m *Model) tea.Cmd { return s.scheduleTimePrompt(m, "") }})
		return
	}
	set := func(sc briefing.Schedule) {
		if err := c.SetSchedule(sc); err != nil {
			m.fail(err)
		}
	}
	add(brow{group: "When", label: "Scheduled run", value: func() string {
		if !sched.On() {
			return "off" + sDim.Render("  only when syncing")
		}
		return sched.At
	}, change: func(d int) {
		switch {
		case d == 0 && sched.On(): // off, keeping the days for on again
			s.offDays = sched.Days
			set(briefing.Schedule{})
		case !sched.On():
			set(briefing.Schedule{At: defaultScheduleAt, Days: s.offDays})
		default: // a quarter hour later or earlier
			t, _ := time.Parse("15:04", sched.At)
			mins := t.Hour()*60 + t.Minute()
			if d > 0 { // the next quarter hour: 05:37 → 05:45
				mins = (mins/15 + 1) * 15
			} else { // the one before: 05:37 → 05:30
				mins = ((mins+14)/15 - 1) * 15
			}
			mins = (mins + 24*60) % (24 * 60)
			sched.At = fmt.Sprintf("%02d:%02d", mins/60, mins%60)
			set(sched)
		}
	}, open: func(m *Model) tea.Cmd { return s.scheduleTimePrompt(m, sched.At) }})
	if !sched.On() {
		add(brow{group: "When", dim: true, value: func() string {
			return sDim.Render("A schedule makes it at a set time too, for a card left plugged in overnight.")
		}})
		return
	}
	add(brow{group: "When", label: "On days", value: func() string { return daysLabel(sched.Days) },
		change: func(d int) {
			if d == 0 {
				d = 1
			}
			i := -1
			for j, p := range dayPresets {
				if strings.Join(p, ",") == strings.Join(sched.Days, ",") {
					i = j
				}
			}
			if i < 0 && d < 0 {
				i = 0
			}
			sched.Days = dayPresets[(i+d+len(dayPresets))%len(dayPresets)]
			set(sched)
		},
		open: func(m *Model) tea.Cmd {
			return m.push(newTextPrompt("On days", "mon-fri, sat,sun, weekdays, weekends, every day; or mon,wed,fri",
				strings.Join(sched.Days, ","), func(v string) error {
					days, err := briefing.ParseDays(v)
					if err != nil {
						return err
					}
					sched.Days = days
					if err := c.SetSchedule(sched); err != nil {
						return err
					}
					s.changed()
					return nil
				}))
		}})
	add(brow{group: "When", label: "Next run", dim: true, value: func() string { return nextRunLabel(c, sched, m.env.Now()) }})
	add(brow{group: "When", dim: true, value: func() string {
		v := sDim.Render("The schedule is in this computer's profile: another computer uses it only if you enable it there. A scheduled briefing covers the day it's made.")
		if m.env.AgentRunning != nil && !m.env.AgentRunning() {
			v += "\n    " + sAccent.Render("The agent makes it, and it isn't running: quaver agent install (Linux), brew services start quaver (Mac).")
		}
		return v
	}})
}

func (s *briefingScreen) scheduleTimePrompt(m *Model, at string) tea.Cmd {
	return m.push(newTextPrompt("Scheduled run", `The time, 24-hour (05:30); "off": only when syncing`, at, func(v string) error {
		sc, _ := s.cfg.ScheduleOf()
		if v == "" || strings.EqualFold(v, "off") {
			s.offDays = sc.Days
			sc = briefing.Schedule{}
		} else {
			t, err := time.Parse("15:04", v)
			if err != nil {
				if t, err = time.Parse("3:04", v); err != nil {
					return fmt.Errorf("a time like 05:30, or off")
				}
			}
			if !sc.On() {
				sc.Days = s.offDays
			}
			sc.At = t.Format("15:04")
		}
		if err := s.cfg.SetSchedule(sc); err != nil {
			return err
		}
		s.changed()
		return nil
	}))
}

func daysLabel(days []string) string {
	switch strings.Join(days, ",") {
	case "":
		return "every day"
	case "mon,tue,wed,thu,fri":
		return "weekdays (mon–fri)"
	case "sat,sun":
		return "weekends (sat, sun)"
	}
	return strings.Join(days, ", ")
}

// nextRunLabel is when the schedule next makes a briefing: "Fri 18 Dec
// 05:30 (in 7h 12m)".
func nextRunLabel(c *briefing.Config, sc briefing.Schedule, now time.Time) string {
	if !c.Enabled { // the scheduler makes none while the briefing is off
		return sAccent.Render("none: the briefing is off (Make one when syncing)")
	}
	loc, err := c.Location()
	if err != nil {
		return sErr.Render(err.Error())
	}
	next := sc.Next(now, loc)
	if next.IsZero() {
		return sDim.Render("none")
	}
	return next.Format("Mon 2 Jan 15:04") + sDim.Render("  (in "+untilLabel(next.Sub(now))+")")
}

func untilLabel(d time.Duration) string {
	d = d.Round(time.Minute)
	h, m := int(d.Hours()), int(d.Minutes())%60
	switch {
	case h >= 24:
		return fmt.Sprintf("%dd %dh", h/24, h%24)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", max(m, 1))
}

// afterSet is the screen's after: settings, as they are (not checked:
// mid-edit, a playlist mode may have no playlist yet).
func (s *briefingScreen) afterSet() after.Settings {
	var a after.Settings
	if s.cfg.After != nil {
		_ = s.cfg.After.Decode(&a)
	}
	if a.Mode == "" {
		a.Mode = after.ModeNone
	}
	return a
}

func (s *briefingScreen) setAfter(a after.Settings) {
	if a.Mode == after.ModeNone {
		a.Mode = "" // the default: left out of the file
	}
	var st briefing.Settings
	if err := st.Encode(a); err == nil {
		if len(st) == 0 {
			st = nil
		}
		s.cfg.After = st
	}
	s.changed()
}

var afterModes = []string{after.ModeNone, after.ModeMusic, after.ModePodcast, after.ModePlaylist}

func afterModeLabel(mode string) string {
	switch mode {
	case after.ModeMusic:
		return "music from the card"
	case after.ModePodcast:
		return "a podcast episode"
	case after.ModePlaylist:
		return "a playlist"
	}
	return "nothing" + sDim.Render("  the player stops after it")
}

// The lengths ←/→ goes through, by mode ("": the mode's default).
var afterLengths = map[string][]string{
	after.ModeMusic:    {"", "2 albums", "3 albums", "10 songs", "20 songs", "30 minutes", "45 minutes", "an hour"},
	after.ModePodcast:  {"", "30 minutes", "45 minutes", "an hour", "90 minutes"},
	after.ModePlaylist: {"", "10 songs", "20 songs", "30 minutes", "45 minutes", "an hour"},
}

func lengthLabel(mode, length string) string {
	l, err := after.ParseLength(length)
	if err != nil {
		return sErr.Render(err.Error())
	}
	switch mode {
	case after.ModePodcast:
		if l.Minutes > 0 {
			return fmt.Sprintf("episodes for about %d minutes", l.Minutes)
		}
		return "one episode"
	case after.ModePlaylist:
		if l.Songs == 0 && l.Minutes == 0 {
			return "the whole playlist"
		}
	}
	return l.String()
}

// aiPicks: the AI writer's model would make the pick.
func (s *briefingScreen) aiPicks(a after.Settings) bool {
	return a.Mode != after.ModePlaylist && a.Pick != "rules" && s.cfg.Writer.Kind == "ai"
}

func (s *briefingScreen) afterRows(m *Model, add func(brow)) {
	a := s.afterSet()
	g := "After the briefing"
	add(brow{group: g, label: "Then play", value: func() string { return afterModeLabel(a.Mode) }, change: func(d int) {
		if d == 0 {
			d = 1
		}
		a.Mode = cycle(afterModes, a.Mode, d)
		if a.Mode == after.ModePodcast && a.Pick == "" {
			a.Pick = "rules" // the newest unplayed, as `quaver briefing after podcast`
		}
		s.setAfter(a)
	}})
	if a.Mode == after.ModeNone {
		return
	}
	if a.Mode == after.ModePlaylist {
		add(brow{group: g, label: "Playlist", value: func() string { return orNone(a.Playlist, "not chosen: enter to choose") },
			open: func(m *Model) tea.Cmd { return m.push(newPlaylistPicker(s)) }})
	} else {
		add(brow{group: g, label: "Picked by", value: func() string {
			switch {
			case a.Pick == "rules" && a.Mode == after.ModePodcast:
				return "rules" + sDim.Render("  the newest unplayed episode")
			case a.Pick == "rules":
				return "rules" + sDim.Render("  the album played least lately")
			case s.cfg.Writer.Kind != "ai":
				return "AI" + sAccent.Render("  the writer isn't AI, so the rules pick")
			}
			return "AI" + sDim.Render("  the AI writer's model, following your rules")
		}, change: func(int) {
			if a.Pick == "rules" {
				a.Pick = "ai"
			} else {
				a.Pick = "rules"
			}
			s.setAfter(a)
		}})
		add(brow{group: g, label: "Rules", value: func() string {
			if strings.TrimSpace(a.Rules) == "" {
				return sDim.Render("none: e.g. upbeat on weekdays; never Christmas music outside December")
			}
			v := clip(a.Rules, 48)
			if n := len(strings.Split(strings.TrimSpace(a.Rules), "\n")); n > 1 {
				v += sDim.Render(fmt.Sprintf("  (%d lines)", n))
			}
			if !s.aiPicks(a) {
				v += sDim.Render("  for the AI: not followed by the rules")
			}
			return v
		}, open: func(m *Model) tea.Cmd { return m.push(newRulesEditor(s)) }})
	}
	add(brow{group: g, label: "Length", value: func() string { return lengthLabel(a.Mode, a.Length) },
		change: func(d int) {
			if d == 0 {
				d = 1
			}
			a.Length = cycle(afterLengths[a.Mode], a.Length, d)
			s.setAfter(a)
		},
		open: func(m *Model) tea.Cmd {
			return m.push(newTextPrompt("Length", `"one album", "2 albums", "12 songs", "45 minutes", "an hour"; empty: the default`,
				a.Length, func(v string) error {
					if _, err := after.ParseLength(v); err != nil {
						return err
					}
					a.Length = v
					s.setAfter(a)
					return nil
				}))
		}})
	add(brow{group: g, value: func() string {
		return sAccent.Render("Preview pick") + sDim.Render("  what it would choose now, from the card plugged in")
	}, open: func(m *Model) tea.Cmd { return m.push(newAfterPreview(m, s.cfg)) }})
}

// rulesEditor is the after-pick's rules: several lines, plain English.
type rulesEditor struct {
	parent *briefingScreen
	area   textarea.Model
}

func newRulesEditor(p *briefingScreen) *rulesEditor {
	ta := textarea.New()
	ta.Placeholder = "Upbeat on weekdays, calm on weekends.\nNever Christmas music outside December.\nPrefer albums I haven't played lately."
	ta.CharLimit = 2000
	ta.SetWidth(72)
	ta.SetHeight(8)
	ta.ShowLineNumbers = false
	ta.Cursor.SetMode(cursor.CursorStatic)
	ta.SetValue(p.afterSet().Rules)
	ta.Focus()
	return &rulesEditor{parent: p, area: ta}
}

func (r *rulesEditor) title() string   { return "Rules for the pick" }
func (r *rulesEditor) keys() string    { return "type · enter new line · ctrl+s done · esc cancel" }
func (r *rulesEditor) capturing() bool { return true }

func (r *rulesEditor) update(m *Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "esc":
			return m.pop()
		case "ctrl+s":
			a := r.parent.afterSet()
			if v := strings.TrimSpace(r.area.Value()); v != a.Rules {
				a.Rules = v
				r.parent.setAfter(a)
			}
			cmd := m.pop()
			if r.parent.save(m) {
				m.status = "Saved the rules."
			}
			return cmd
		}
	}
	var cmd tea.Cmd
	r.area, cmd = r.area.Update(msg)
	return cmd
}

func (r *rulesEditor) view(m *Model) string {
	return sDim.Render("  In plain English: what to pick, when, and what never to. The AI writer's model follows them.") +
		"\n\n" + r.area.View() + "\n"
}

// briefingCard is the card a preview or the playlist list is made from:
// the first managed card plugged in.
func briefingCard(m *Model) (string, error) {
	if m.env.Roots != nil {
		for _, c := range device.Detect(m.env.Roots()) {
			if c.Managed {
				return c.Mount, nil
			}
		}
	}
	return "", errors.New("plug in a card: the pick is made from what's on it")
}

// playlistPicker chooses one of the card's playlists.
type playlistPicker struct {
	list
	parent *briefingScreen
	names  []string
	err    error
}

func newPlaylistPicker(p *briefingScreen) *playlistPicker { return &playlistPicker{parent: p} }

func (p *playlistPicker) title() string { return "Playlist" }
func (p *playlistPicker) keys() string  { return "↑/↓ move · enter choose · n type a name" }

func (p *playlistPicker) init(m *Model) tea.Cmd {
	mount, err := briefingCard(m)
	if err == nil {
		p.names, err = qsync.CardPlaylists(mount)
		if err == nil && len(p.names) == 0 {
			err = errors.New("there are no playlists on the card")
		}
	}
	p.err = err
	p.n = len(p.names)
	cur := p.parent.afterSet().Playlist
	for i, n := range p.names {
		if strings.EqualFold(n, cur) {
			p.cursor = i
		}
	}
	return nil
}

func (p *playlistPicker) choose(name string) {
	a := p.parent.afterSet()
	if name != a.Playlist {
		a.Playlist = name
		p.parent.setAfter(a)
	}
}

func (p *playlistPicker) update(m *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyMsg)
	if !ok || p.move(k) {
		return nil
	}
	switch k.String() {
	case "n":
		m.pop()
		return m.push(newTextPrompt("Playlist", "The playlist's name, as on the player", p.parent.afterSet().Playlist, func(v string) error {
			if v == "" {
				return errors.New("a playlist's name")
			}
			p.choose(v)
			return nil
		}))
	case "enter":
		if len(p.names) > 0 {
			p.choose(p.names[p.cursor])
		}
		return m.pop()
	}
	return nil
}

func (p *playlistPicker) view(m *Model) string {
	var b strings.Builder
	if p.err != nil {
		b.WriteString(sErr.Render("  ✗ "+p.err.Error()) + "\n" + sDim.Render("  n types a name instead.") + "\n")
	}
	for i, n := range p.names {
		b.WriteString(row(p.cursor == i, n))
	}
	return b.String()
}

// afterPreview runs the pick now (DB-T05's after.Choose, as at a sync)
// on the card plugged in, and shows what it would play, who picked and
// why. Nothing is written.
type afterPreview struct {
	cfg     *briefing.Config
	loading bool
	mount   string
	res     qsync.AfterPreview
	err     error
	took    time.Duration
}

type afterPreviewMsg struct {
	mount string
	res   qsync.AfterPreview
	err   error
	took  time.Duration
}

func newAfterPreview(m *Model, cfg *briefing.Config) *afterPreview {
	c := *cfg // the settings on screen, saved or not
	return &afterPreview{cfg: &c}
}

func (p *afterPreview) title() string { return "Preview pick" }
func (p *afterPreview) keys() string  { return "r run again · esc back" }

func (p *afterPreview) init(m *Model) tea.Cmd { return p.run(m) }

func (p *afterPreview) run(m *Model) tea.Cmd {
	p.loading, p.err = true, nil
	cfg, now := p.cfg, m.env.Now()
	mount, err := briefingCard(m)
	return func() tea.Msg {
		if err != nil {
			return afterPreviewMsg{err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		start := time.Now()
		res, err := qsync.PreviewAfter(ctx, mount, cfg, now)
		return afterPreviewMsg{mount: mount, res: res, err: err, took: time.Since(start)}
	}
}

func (p *afterPreview) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case afterPreviewMsg:
		p.loading, p.mount, p.res, p.err, p.took = false, msg.mount, msg.res, msg.err, msg.took
	case tea.KeyMsg:
		if msg.String() == "r" && !p.loading {
			return p.run(m)
		}
	}
	return nil
}

// previewPaths is how many of the pick's files the preview lists.
const previewPaths = 12

func (p *afterPreview) view(m *Model) string {
	if p.loading {
		return sDim.Render("  Picking…") + "\n"
	}
	var b strings.Builder
	if p.mount != "" {
		b.WriteString(sDim.Render("  From the card at "+p.mount) + "\n\n")
	}
	if p.err != nil {
		b.WriteString(sErr.Render("  ✗ "+p.err.Error()) + "\n")
		if p.res.Pick.Empty() {
			return b.String()
		}
	}
	a, _ := after.Load(p.cfg)
	pk := p.res.Pick
	switch {
	case a.Mode == after.ModeNone:
		b.WriteString(sText.Render("  Nothing is set to play after the briefing.") + "\n")
		return b.String()
	case pk.Empty():
		b.WriteString(sText.Render("  Nothing to play: the player would stop after the briefing.") + "\n")
	default:
		b.WriteString(sText.Render("  Up next: "+pk.Label) + sDim.Render(fmt.Sprintf("  (%d files, %s)", len(pk.Paths), or(pk.Kind, "by folder"))) + "\n")
	}
	switch {
	case strings.HasPrefix(pk.By, "ai:"):
		b.WriteString(fmt.Sprintf("  Picked by the AI (%s) in %s.\n", strings.TrimPrefix(pk.By, "ai:"), p.took.Round(100*time.Millisecond)))
		if pk.Reason != "" {
			b.WriteString("  " + sAccent.Render("Why: ") + pk.Reason + "\n")
		}
	case p.res.Rules != "":
		b.WriteString("  Picked by the rules: " + sAccent.Render(p.res.Rules) + ".\n")
	case !pk.Empty():
		b.WriteString("  Picked by the rules.\n")
	}
	if !pk.Empty() {
		b.WriteString("\n")
		for i, path := range pk.Paths {
			if i == previewPaths {
				b.WriteString(sDim.Render(fmt.Sprintf("    … and %d more", len(pk.Paths)-previewPaths)) + "\n")
				break
			}
			b.WriteString("    /" + strings.TrimLeft(path, "/") + "\n")
		}
	}
	b.WriteString("\n" + sDim.Render("  From what's on the card now. At a sync the pick also knows the server's play counts and the day's facts,") +
		"\n" + sDim.Render("  so it may choose differently. Nothing is written to the card.") + "\n")
	return b.String()
}
