// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/briefing"
)

// voicePicker picks a voice from every engine's (briefing.Voices): each
// with its engine, accent and gender, filtered by accent (a) and gender
// (m). Choosing a cloud voice asks first: its script is sent away
// (voiceConsent). DB-T13.
type voicePicker struct {
	list
	parent  *briefingScreen
	choices []briefing.VoiceChoice
	shown   []int // the choices shown (filtered), by index
	accent  string
	gender  string
	loading bool
	err     error
}

type voicesMsg struct {
	choices []briefing.VoiceChoice
	err     error
}

func newVoicePicker(p *briefingScreen) *voicePicker { return &voicePicker{parent: p, loading: true} }

func (v *voicePicker) title() string { return "Voice" }
func (v *voicePicker) keys() string {
	return "↑/↓ move · a accent · m men/women · enter choose"
}

func (v *voicePicker) init(m *Model) tea.Cmd {
	vc := v.parent.cfg.Voice
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cs, err := briefing.Voices(ctx, vc)
		return voicesMsg{cs, err}
	}
}

// engine is the configured engine ("" the default).
func (v *voicePicker) engine() string { return settingStr(v.parent.cfg.Voice.Settings, "engine") }

func (v *voicePicker) current(c briefing.VoiceChoice) bool {
	e := v.engine()
	return c.ID == v.parent.cfg.Voice.ID && (c.Engine == "" || c.Engine == e || e == "" && c.Engine == "kokoro")
}

// filter shows the choices of the accent and gender chosen, the cursor
// kept on the same voice if it's still shown.
func (v *voicePicker) filter() {
	keep := -1
	if v.cursor > 0 && v.cursor-1 < len(v.shown) {
		keep = v.shown[v.cursor-1]
	}
	v.shown = v.shown[:0]
	v.cursor = 0
	for i, c := range v.choices {
		if (v.accent == "" || c.Accent == v.accent) && (v.gender == "" || c.Gender == v.gender) {
			v.shown = append(v.shown, i)
			if i == keep || keep < 0 && v.current(c) {
				v.cursor = len(v.shown)
			}
		}
	}
	v.n = len(v.shown) + 1
}

// accents are the choices' accents, British and Australian first.
func (v *voicePicker) accents() []string {
	var out []string
	for _, a := range []string{"en-GB", "en-AU"} {
		if slices.ContainsFunc(v.choices, func(c briefing.VoiceChoice) bool { return c.Accent == a }) {
			out = append(out, a)
		}
	}
	for _, c := range v.choices {
		if c.Accent != "" && !slices.Contains(out, c.Accent) {
			out = append(out, c.Accent)
		}
	}
	return out
}

func next(all []string, cur string) string {
	i := slices.Index(all, cur)
	if i+1 >= len(all) {
		return ""
	}
	return all[i+1]
}

func (v *voicePicker) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case voicesMsg:
		v.loading, v.choices, v.err = false, msg.choices, msg.err
		v.filter()
	case tea.KeyMsg:
		if v.loading || v.move(msg) {
			return nil
		}
		switch msg.String() {
		case "a":
			v.accent = next(v.accents(), v.accent)
			v.filter()
			return nil
		case "m":
			v.gender = next([]string{"male", "female"}, v.gender)
			v.filter()
			return nil
		case "enter":
		default:
			return nil
		}
		if v.cursor == 0 { // the configured engine's default voice
			if v.parent.cfg.Voice.ID != "" {
				v.parent.cfg.Voice.ID = ""
				v.parent.changed()
			}
			return m.pop()
		}
		c := v.choices[v.shown[v.cursor-1]]
		if c.Cloud != "" && settingStr(v.parent.cfg.Voice.Settings, "cloud_consent") != "true" {
			return m.push(&voiceConsent{picker: v, choice: c})
		}
		v.choose(c)
		return m.pop()
	}
	return nil
}

// choose makes c the briefing's voice (its engine too).
func (v *voicePicker) choose(c briefing.VoiceChoice) {
	vc := &v.parent.cfg.Voice
	if c.Engine != "" && c.Engine != v.engine() && !(v.engine() == "" && c.Engine == "kokoro") {
		setSetting(&vc.Settings, "engine", c.Engine)
	}
	if c.ID != vc.ID || c.Engine != "" {
		vc.ID = c.ID
		v.parent.changed()
	}
}

// pickerRows is how many voices are shown at once.
const pickerRows = 16

func (v *voicePicker) view(m *Model) string {
	switch {
	case v.loading:
		return sDim.Render("  Finding voices…") + "\n"
	case v.err != nil:
		return sErr.Render("  ✗ "+v.err.Error()) + "\n"
	}
	var b strings.Builder
	f := "all accents"
	if v.accent != "" {
		f = v.accent
	}
	if v.gender != "" {
		f += ", " + map[string]string{"male": "men", "female": "women"}[v.gender]
	} else {
		f += ", men and women"
	}
	b.WriteString(sDim.Render(fmt.Sprintf("  Showing %s: %d voices", f, len(v.shown))) + "\n\n")
	b.WriteString(row(v.cursor == 0, "default"+sDim.Render("  the engine's own")))
	top := min(max(v.cursor-pickerRows/2, 0), max(len(v.shown)-pickerRows, 0))
	if top > 0 {
		b.WriteString(sDim.Render(fmt.Sprintf("    … %d more above", top)) + "\n")
	}
	end := min(top+pickerRows, len(v.shown))
	for i := top; i < end; i++ {
		c := v.choices[v.shown[i]]
		mark := " "
		if v.current(c) {
			mark = "*"
		}
		cloud := ""
		if c.Cloud != "" {
			cloud = sAccent.Render(" ☁ cloud")
		}
		b.WriteString(row(v.cursor == i+1, fmt.Sprintf("%s %-24s %-10s %-6s %-7s %s%s", mark, clip(c.ID, 24), or(c.Engine, "?"),
			or(c.Accent, "?"), or(c.Gender, "?"), sDim.Render(c.Label), cloud)))
	}
	if end < len(v.shown) {
		b.WriteString(sDim.Render(fmt.Sprintf("    … %d more below", len(v.shown)-end)) + "\n")
	}
	if v.cursor > 0 {
		if c := v.choices[v.shown[v.cursor-1]]; c.Cloud != "" {
			b.WriteString("\n" + sAccent.Render(indent(wrap("☁ "+c.Cloud, 76), "  ")) + "\n")
		}
	}
	b.WriteString("\n" + sDim.Render("  On a server: a British man (a en-GB, m) speaks with no cloud. On a Mac: Lee (en-AU, say), once downloaded:\n"+
		"  System Settings → Accessibility → Spoken Content → System voice → Manage Voices… → English (Australia).") + "\n")
	return b.String()
}

// voiceConsent asks before a cloud voice is chosen: what's sent, and to
// whom. y agrees on this computer (voice: cloud_consent, kept off the
// card).
type voiceConsent struct {
	picker *voicePicker
	choice briefing.VoiceChoice
}

func (c *voiceConsent) title() string         { return "Cloud voice" }
func (c *voiceConsent) keys() string          { return "y agree · any other key: not now" }
func (c *voiceConsent) init(m *Model) tea.Cmd { return nil }

func (c *voiceConsent) update(m *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	if k.String() == "y" {
		vc := &c.picker.parent.cfg.Voice
		if vc.Settings == nil {
			vc.Settings = briefing.Settings{}
		}
		vc.Settings["cloud_consent"] = true
		c.picker.choose(c.choice)
		c.picker.parent.changed()
		m.pop()
		cmd := m.pop()
		m.status = "Cloud voice chosen: give its key in a terminal with quaver briefing voice cloud " + c.choice.Engine
		return cmd
	}
	return m.pop()
}

func (c *voiceConsent) view(m *Model) string {
	return sText.Render("  "+c.choice.ID+" ("+c.choice.Label+")") + "\n\n" +
		sAccent.Render(indent(wrap(c.choice.Cloud, 76), "  ")) + "\n\n" +
		sDim.Render("  Agreeing is this computer's answer: it's in its profile, and each computer that uses it is asked again.\n  The key is given in a terminal:\n"+
			"  quaver briefing voice cloud "+c.choice.Engine+" (it's kept in the keychain, and on the player only encrypted).") + "\n"
}
