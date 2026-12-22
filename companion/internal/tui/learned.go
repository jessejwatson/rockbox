// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/briefing"
	"quaver/internal/briefing/learn"
	"quaver/internal/device"
)

// BSA-T09: "What Quaver has learned", from the Briefing screen. The card's
// /.quaver/preferences.json (BSA-T05) in three groups: News, Clothing and
// After-the-briefing music. A line can be set to liked, neutral or
// disliked, or a comfort temperature typed, as the person's own (manual:
// learning never changes it); a manual value can be cleared; a group, or
// everything, reset, each after a y. Each change is saved to the card at
// once.

// learnedShown is how many liked, and how many skipped, lines of a group
// the screen lists (the person's own always show); the CLI lists all.
const learnedShown = 8

// The groups, in order.
var learnedGroups = []struct{ section, title string }{
	{learn.SectionNews, "News"},
	{learn.SectionComfort, "Clothing"},
	{learn.SectionMusic, "After-the-briefing music"},
}

func groupTitle(section string) string {
	for _, g := range learnedGroups {
		if g.section == section {
			return g.title
		}
	}
	return "everything"
}

// learnView is how the lines are shown, from the briefing's settings: its
// own comfort temperatures until one is learned or set (BSA-T01's
// briefing.DefaultComfort), and each news feed's title, by URL (a
// feed:<url> key, BSA-T06). cfg nil: the defaults only.
func learnView(cfg *briefing.Config) learn.View {
	d := briefing.DefaultComfort()
	v := learn.View{ComfortDefaults: map[string]float64{"jacket_below_c": d.JacketBelowC, "layers_swing_c": d.LayersSwingC,
		"hot_at_c": d.HotAtC, "uv_high_at": d.UVHighAt, "rain_pct": d.RainPct}, FeedNames: map[string]string{}}
	if cfg != nil {
		for _, sc := range cfg.Sections {
			if sc.URL != "" && sc.Title != "" {
				v.FeedNames[sc.URL] = sc.Title
			}
		}
	}
	return v
}

// An lrow is one of the screen's rows.
type lrow struct {
	group string // the group's title, for the heading
	kind  string // "line", "note" (dim text), "reset" (a group's), "all"
	sec   string // the section a line or reset is of
	line  learn.Line
	text  string // a note's
}

type learnedScreen struct {
	list
	show    learn.View // how the lines are named
	mount   string
	prefs   *learn.Preferences
	err     error  // no card, or a file this Quaver can't change: nothing to edit
	note    string // preferences.json was damaged and put aside
	confirm string // a section to reset, or learn.SectionAll, asked
}

func newLearned(cfg *briefing.Config) *learnedScreen { return &learnedScreen{show: learnView(cfg)} }

func (s *learnedScreen) title() string { return "What Quaver has learned" }

func (s *learnedScreen) keys() string {
	return "↑/↓ move · l like · n neutral · d dislike · c clear yours · enter/←/→ a temperature · r reset the group · R reset all"
}

func (s *learnedScreen) init(m *Model) tea.Cmd {
	s.load(m)
	return nil
}

// learnedCard is the card whose preferences.json is shown: the first
// managed card plugged in.
func learnedCard(m *Model) (string, error) {
	if m.env.Roots != nil {
		for _, c := range device.Detect(m.env.Roots()) {
			if c.Managed {
				return c.Mount, nil
			}
		}
	}
	return "", errors.New("plug in a card: what Quaver has learned is kept on it, in /.quaver/preferences.json")
}

func (s *learnedScreen) load(m *Model) {
	s.prefs, s.err, s.note, s.confirm = nil, nil, "", ""
	mount, err := learnedCard(m)
	if err != nil {
		s.err = err
		return
	}
	s.mount = mount
	p, recovered, err := learn.Load(mount)
	switch {
	case learn.IsNewer(err):
		s.err = errors.New("the card's preferences.json is from a newer Quaver: update this one to see or change it")
		return
	case err != nil:
		s.err = err
		return
	}
	if recovered != nil {
		s.note = "The card's preferences.json was damaged: it's kept as preferences.json.bak, and learning starts afresh."
	}
	s.prefs = p
}

// shown is a group's lines as the screen lists them: the most liked, the
// person's own, then the most skipped; and how many neutral or further
// down the list aren't shown.
func shown(lines []learn.Line) (out []learn.Line, hidden int) {
	var liked, mine, skipped []learn.Line
	for _, l := range lines {
		switch {
		case l.Manual:
			mine = append(mine, l)
		case l.Feeling == learn.Liked && len(liked) < learnedShown:
			liked = append(liked, l)
		case l.Feeling == learn.Skipped:
			skipped = append(skipped, l)
		default:
			hidden++
		}
	}
	// the most skipped first: lines are most liked first
	for i, j := 0, len(skipped)-1; i < j; i, j = i+1, j-1 {
		skipped[i], skipped[j] = skipped[j], skipped[i]
	}
	if len(skipped) > learnedShown {
		hidden += len(skipped) - learnedShown
		skipped = skipped[:learnedShown]
	}
	out = append(append(liked, mine...), skipped...)
	return out, hidden
}

func (s *learnedScreen) rows(m *Model) []lrow {
	if s.prefs == nil {
		return nil
	}
	now := m.env.Now()
	var rs []lrow
	for _, g := range learnedGroups {
		lines := s.prefs.Lines(g.section, now, s.show)
		hidden := 0
		if g.section != learn.SectionComfort {
			lines, hidden = shown(lines)
		}
		if len(lines) == 0 {
			rs = append(rs, lrow{group: g.title, kind: "note", sec: g.section, text: "Nothing learned yet."})
		}
		for _, l := range lines {
			rs = append(rs, lrow{group: g.title, kind: "line", sec: g.section, line: l})
		}
		if hidden > 0 {
			rs = append(rs, lrow{group: g.title, kind: "note", sec: g.section,
				text: fmt.Sprintf("… and %d more, nearer neutral (quaver briefing learned lists them all)", hidden)})
		}
		rs = append(rs, lrow{group: g.title, kind: "reset", sec: g.section})
	}
	rs = append(rs, lrow{group: "Everything", kind: "all", sec: learn.SectionAll})
	return rs
}

// save writes the change to the card at once.
func (s *learnedScreen) save(m *Model, status string) {
	if err := s.prefs.Save(s.mount); err != nil {
		m.fail(fmt.Errorf("couldn't save to the card: %w", err))
		s.load(m) // what's on the card
		return
	}
	m.status = status
}

func (s *learnedScreen) scores(sec string) learn.Scores {
	switch sec {
	case learn.SectionNews:
		return s.prefs.News
	case learn.SectionMusic:
		return s.prefs.Music
	case learn.SectionComfort:
		return s.prefs.Comfort
	}
	return nil
}

func (s *learnedScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	key := k.String()
	if s.prefs == nil {
		if key == "enter" {
			s.load(m)
		}
		return nil
	}
	if s.confirm != "" {
		sec := s.confirm
		s.confirm = ""
		if key == "y" {
			if err := s.prefs.Reset(sec); err != nil {
				m.fail(err)
				return nil
			}
			s.save(m, "Reset "+groupTitle(sec)+": learning starts afresh.")
		} else {
			m.status = "Nothing reset."
		}
		return nil
	}
	rs := s.rows(m)
	s.n = len(rs)
	if s.move(k) {
		return nil
	}
	if key == "R" {
		s.confirm = learn.SectionAll
		return nil
	}
	if s.cursor >= len(rs) {
		return nil
	}
	r := rs[s.cursor]
	switch key {
	case "r":
		if r.sec != "" {
			s.confirm = r.sec
		}
		return nil
	case "enter", " ":
		switch r.kind {
		case "reset", "all":
			s.confirm = r.sec
			return nil
		}
	}
	if r.kind != "line" {
		return nil
	}
	l, scores := r.line, s.scores(r.sec)
	now := m.env.Now()
	if r.sec == learn.SectionComfort {
		c, _ := learn.ComfortKeyOf(l.Key)
		switch key {
		case "left", "h", "right", "l":
			d := 1.0
			if key == "left" || key == "h" {
				d = -1
			}
			scores.Manual(l.Key, l.Value+d, now)
			s.save(m, fmt.Sprintf("%s: %s, yours.", l.Name, c.Format(l.Value+d)))
		case "enter", " ":
			return m.push(newTextPrompt(l.Name, "A number"+unitHint(c)+"; it's yours: learning won't change it",
				strconv.FormatFloat(l.Value, 'f', -1, 64), func(v string) error {
					f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(v), "%"), "°C")), 64)
					if err != nil {
						return errors.New("a number, like 14")
					}
					scores.Manual(l.Key, f, m.env.Now())
					s.save(m, fmt.Sprintf("%s: %s, yours.", l.Name, c.Format(f)))
					return nil
				}))
		case "c", "backspace", "delete":
			s.clear(m, scores, l)
		}
		return nil
	}
	switch key {
	case "l", "+":
		scores.Manual(l.Key, learn.ManualLike, now)
		s.save(m, l.Name+": liked, yours. Learning won't change it.")
	case "d", "-":
		scores.Manual(l.Key, learn.ManualDislike, now)
		s.save(m, l.Name+": disliked, yours. Learning won't change it.")
	case "n", "=":
		scores.Manual(l.Key, learn.ManualNeutral, now)
		s.save(m, l.Name+": neutral, yours. Learning won't change it.")
	case "c", "backspace", "delete":
		s.clear(m, scores, l)
	}
	return nil
}

// clear takes the person's own value off a line: learning starts on it
// afresh (a comfort temperature goes back to the default until then).
func (s *learnedScreen) clear(m *Model, scores learn.Scores, l learn.Line) {
	if !l.Manual {
		m.status = l.Name + " isn't set by you: nothing to clear (r resets the group)."
		return
	}
	scores.Unset(l.Key)
	s.save(m, l.Name+": cleared, learning starts on it afresh.")
}

func unitHint(c learn.ComfortKey) string {
	if c.Unit == "" {
		return ""
	}
	return " in " + c.Unit
}

func (s *learnedScreen) view(m *Model) string {
	var b strings.Builder
	if s.err != nil {
		b.WriteString(sErr.Render("  ✗ "+s.err.Error()) + "\n\n" + sDim.Render("  enter looks again.") + "\n")
		return b.String()
	}
	b.WriteString(sDim.Render("  From the card at "+s.mount+". Quaver learns only from the Daily Briefing and the music played after it,") +
		"\n" + sDim.Render("  at each sync. What you set here is yours: learning never changes it.") + "\n")
	if s.note != "" {
		b.WriteString(sAccent.Render("  "+s.note) + "\n")
	}
	group := ""
	for i, r := range s.rows(m) {
		if r.group != group {
			group = r.group
			b.WriteString(sSection.Render(group) + "\n")
		}
		var line string
		switch r.kind {
		case "note":
			line = sDim.Render(r.text)
		case "reset":
			line = sAccent.Render("Reset "+r.group) + sDim.Render("  forget what was learned here, yours too")
		case "all":
			line = sAccent.Render("Reset all") + sDim.Render("  forget everything learned, yours too")
		default:
			line = learnedLine(r.line)
		}
		b.WriteString(row(i == s.cursor, line))
	}
	if s.confirm != "" {
		b.WriteString("\n" + sAccent.Render(fmt.Sprintf("  Reset %s? y to reset, any other key keeps it.", groupTitle(s.confirm))) + "\n")
	}
	return b.String()
}

func learnedLine(l learn.Line) string {
	v := l.Text()
	switch {
	case l.Manual:
		v = sAccent.Render(v)
	case l.Feeling == learn.Skipped:
		v = sErr.Render(v)
	}
	line := fmt.Sprintf("%-34s ", clip(l.Name, 34)) + v
	if l.Reason != "" && !l.Manual {
		line += sDim.Render("  " + clip(l.Reason, 60))
	}
	return line
}
