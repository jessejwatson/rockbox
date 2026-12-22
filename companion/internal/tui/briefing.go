// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"gopkg.in/yaml.v3"

	"quaver/internal/briefing"
	"quaver/internal/briefing/ai"
	"quaver/internal/device"
	qsync "quaver/internal/sync"
)

// The Daily Briefing screen (DB-T04): everything in briefing.yaml, edited
// through the same config API as `quaver briefing`, and saved with ctrl+s
// or w as the card screens are.

// brow is one row: a value changed with ←/→ and space, or opened with
// enter (a text box, a section, a test).
type brow struct {
	group, label string
	value        func() string
	change       func(delta int)      // ←/→ (−1/+1), space (0); nil: none
	open         func(*Model) tea.Cmd // enter; nil: as space
	section      string               // a section row's id (d, [ and ])
	dim          bool                 // a note, not a setting
	consent      bool                 // the cloud consent row: its question goes under it
}

type briefingScreen struct {
	list
	cfg     *briefing.Config
	base    map[string]any // briefing.yaml as loaded or last saved: what the user's edits are measured against
	dirty   bool
	confirm string       // a section to remove, asked
	consent bool         // sending the briefing to a cloud writer, asked
	busy    string       // "testing the writer…", "speaking…"
	stage   atomic.Value // string: the stage of the briefing being made (remake)
	spin    spinner.Model
	offDays []string // the schedule's days while it's off, for on again
}

func newBriefing(m *Model) *briefingScreen {
	cfg, err := briefing.Load()
	if err != nil {
		m.fail(fmt.Errorf("%v: fix briefing.yaml, or remove it to start again", err))
		cfg = briefing.DefaultConfig()
	}
	return &briefingScreen{cfg: cfg, base: asMap(cfg), spin: spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(sAccent))}
}

func (s *briefingScreen) title() string { return "Daily Briefing" }
func (s *briefingScreen) keys() string {
	return "↑/↓ move · enter open or edit · space toggle · ←/→ change · a add a section · d remove it · [ ] move it up/down · " +
		"v preview · ctrl+s or w save"
}

// save writes briefing.yaml. It reads the file again first and applies
// only what the user changed here, so a change made meanwhile (settings
// from a card, DB-T08, or quaver briefing in a terminal) isn't undone.
func (s *briefingScreen) save(m *Model) bool {
	if disk, err := briefing.Load(); err == nil {
		mm, _ := mergeEdits(s.base, asMap(s.cfg), asMap(disk)).(map[string]any)
		if merged, err := fromMap(mm); err == nil {
			*s.cfg = *merged
		}
	}
	if err := s.cfg.Save(); err != nil {
		m.fail(err)
		return false
	}
	s.base = asMap(s.cfg)
	s.dirty = false
	m.err = ""
	m.status = "Saved briefing.yaml."
	return true
}

func (s *briefingScreen) changed() { s.dirty = true }

// asMap is a config as briefing.yaml has it, for mergeEdits.
func asMap(c *briefing.Config) map[string]any {
	b, err := yaml.Marshal(c)
	m := map[string]any{}
	if err == nil {
		_ = yaml.Unmarshal(b, &m)
	}
	return m
}

func fromMap(m map[string]any) (*briefing.Config, error) {
	b, err := yaml.Marshal(m)
	if err != nil {
		return nil, err
	}
	c := &briefing.Config{}
	return c, yaml.Unmarshal(b, c)
}

// mergeEdits applies the edits from base to mine onto disk: a value the
// user changed is theirs, any other is the file's as it is now. Maps are
// merged key by key, and sections by id (added, removed, edited, moved).
func mergeEdits(base, mine, disk any) any {
	if reflect.DeepEqual(base, mine) {
		return disk
	}
	bm, ok1 := base.(map[string]any)
	mm, ok2 := mine.(map[string]any)
	dm, ok3 := disk.(map[string]any)
	if ok1 && ok2 && ok3 {
		out := map[string]any{}
		for k, v := range dm {
			out[k] = v
		}
		for _, k := range keysOf(bm, mm) {
			b, inB := bm[k]
			v, inM := mm[k]
			switch {
			case reflect.DeepEqual(b, v) && inB == inM:
			case !inM:
				delete(out, k)
			case k == "sections":
				out[k] = mergeSections(b, v, dm[k])
			default:
				out[k] = mergeEdits(b, v, dm[k])
			}
		}
		return out
	}
	return mine
}

func keysOf(ms ...map[string]any) []string {
	seen := map[string]bool{}
	var ks []string
	for _, m := range ms {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				ks = append(ks, k)
			}
		}
	}
	sort.Strings(ks)
	return ks
}

func mergeSections(base, mine, disk any) any {
	byID := func(v any) ([]string, map[string]any) {
		l, _ := v.([]any)
		var ids []string
		m := map[string]any{}
		for _, x := range l {
			id, _ := x.(map[string]any)["id"].(string)
			ids = append(ids, id)
			m[id] = x
		}
		return ids, m
	}
	bIDs, b := byID(base)
	mIDs, mi := byID(mine)
	dIDs, d := byID(disk)
	order := dIDs // the file's order, unless the user moved sections
	if moved := func() bool {
		var kept []string
		for _, id := range bIDs {
			if _, ok := mi[id]; ok {
				kept = append(kept, id)
			}
		}
		var old []string
		for _, id := range mIDs {
			if _, ok := b[id]; ok {
				old = append(old, id)
			}
		}
		return !reflect.DeepEqual(kept, old)
	}(); moved {
		order = append([]string{}, mIDs...)
		for _, id := range dIDs {
			if _, ok := mi[id]; !ok {
				order = append(order, id)
			}
		}
	} else {
		for _, id := range mIDs {
			if _, ok := b[id]; !ok {
				order = append(order, id) // added here
			}
		}
	}
	var out []any
	seen := map[string]bool{}
	for _, id := range order {
		if seen[id] {
			continue
		}
		seen[id] = true
		bv, inB := b[id]
		mv, inM := mi[id]
		dv, inD := d[id]
		switch {
		case inB && !inM: // removed here
		case !inB && inM: // added here
			out = append(out, mv)
		case !inD: // removed meanwhile: unless the user edited it
			if inM && !reflect.DeepEqual(bv, mv) {
				out = append(out, mv)
			}
		case inM:
			out = append(out, mergeEdits(bv, mv, dv))
		default:
			out = append(out, dv)
		}
	}
	return out
}

// AI providers (DB-T02's writer settings: provider, url, model).
var aiProviders = []string{"local", "openai-compatible", "anthropic"}

func providerLabel(p string) string {
	switch p {
	case "", "local":
		return "local: on this computer (Ollama, llama.cpp)"
	case "openai-compatible":
		return "cloud: OpenAI-compatible"
	case "anthropic":
		return "cloud: Anthropic"
	}
	return p
}

// writerSettings are the AI writer's settings as it reads them.
func writerSettings(wc briefing.WriterConfig) ai.Settings {
	s, err := ai.Load(wc)
	if err != nil { // a bad value elsewhere (a timeout): the provider still counts
		s.Provider = or(settingStr(wc.Settings, "provider"), ai.ProviderLocal)
		s.URL = settingStr(wc.Settings, "url")
		s.CloudConsent = settingStr(wc.Settings, "cloud_consent") == "true"
	}
	return s
}

func settingStr(st briefing.Settings, k string) string {
	if v, ok := st[k]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func setSetting(st *briefing.Settings, k, v string) {
	if *st == nil {
		*st = briefing.Settings{}
	}
	if v == "" {
		delete(*st, k)
		return
	}
	(*st)[k] = v
}

func orNone(s, none string) string {
	if strings.TrimSpace(s) == "" {
		return sDim.Render(none)
	}
	return s
}

// clip is s on one line, at most n runes.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func cutoffLabel(h int) string {
	if h >= 24 {
		return "never: always today"
	}
	return fmt.Sprintf("%02d:00", h)
}

func (s *briefingScreen) rows(m *Model) []brow {
	c := s.cfg
	var rs []brow
	add := func(r brow) {
		if ch := r.change; ch != nil {
			r.change = func(d int) { ch(d); s.changed() }
		}
		rs = append(rs, r)
	}
	text := func(group, label, hint string, get func() string, set func(string) error) {
		add(brow{group: group, label: label, value: func() string { return orNone(get(), "not set") },
			open: func(m *Model) tea.Cmd {
				return m.push(newTextPrompt(label, hint, get(), func(v string) error {
					if err := set(strings.TrimSpace(v)); err != nil {
						return err
					}
					s.changed()
					return nil
				}))
			}})
	}

	// When
	add(brow{group: "When", label: "Make one when syncing", value: func() string { return onOff(c.Enabled) },
		change: func(int) { c.Enabled = !c.Enabled }})
	add(brow{group: "When", label: "Once per day", value: func() string { // DB-T17
		if c.Once() {
			return "on" + sDim.Render("  one for each day it covers")
		}
		return "off" + sDim.Render("  a new one at every sync")
	}, change: func(int) { c.SetOnce(!c.Once()) }})
	add(brow{group: "When", label: "Covers tomorrow from", value: func() string { return cutoffLabel(c.Cutoff()) },
		change: func(d int) {
			if d == 0 {
				d = 1
			}
			h := min(max(c.Cutoff()+d, 0), 24)
			c.CutoffHour = &h
		}})
	text("When", "Time zone", "An IANA zone (Australia/Sydney); empty: this computer's", func() string { return c.Timezone },
		func(v string) error {
			if v != "" {
				if _, err := time.LoadLocation(v); err != nil {
					return fmt.Errorf("no time zone %q (e.g. Australia/Sydney)", v)
				}
			}
			c.Timezone = v
			return nil
		})
	s.scheduleRows(m, add) // DB-T12
	add(brow{group: "When", value: func() string {
		return sAccent.Render("Make again now") + sDim.Render("  a new one on the card plugged in, in place of the day's")
	}, open: s.remake})

	// Sections
	for i := range c.Sections {
		sc := &c.Sections[i]
		add(brow{group: "Sections", section: sc.ID,
			value: func() string {
				v := fmt.Sprintf("%s %d. %s", check(sc.Enabled), i+1, sc.TitleOr())
				if sum := sectionLine(*sc); sum != "" {
					v += sDim.Render("  " + sum)
				}
				return v
			},
			change: func(int) { sc.Enabled = !sc.Enabled },
			open:   func(m *Model) tea.Cmd { return m.push(newSectionEditor(s, sc.ID)) }})
	}
	add(brow{group: "Sections", value: func() string { return sAccent.Render("+ Add a section") },
		open: func(m *Model) tea.Cmd { return m.push(newKindPicker(s)) }})
	add(brow{group: "Sections", label: "All new stories", value: func() string { // BSA-T06
		if c.NewsAllNew {
			return "on" + sDim.Render("  every new story from your feeds, not just the ones you tend to listen to; the briefing gets longer")
		}
		return "off" + sDim.Render("  the stories you tend to listen to, each feed's most; on: every new story from your feeds")
	}, change: func(int) { c.NewsAllNew = !c.NewsAllNew }})

	// About me
	p := &c.Profile
	add(brow{group: "About me", label: "About me", value: func() string {
		if p.About == "" {
			return sDim.Render("not set: what you do, what matters to you, what to leave out")
		}
		return clip(p.About, 48) + sDim.Render(fmt.Sprintf("  (%d words)", len(strings.Fields(p.About))))
	}, open: func(m *Model) tea.Cmd { return m.push(newAboutEditor(s)) }})
	text("About me", "Name", "What the briefing calls you", func() string { return p.Name }, func(v string) error { p.Name = v; return nil })
	text("About me", "Commute", "How you get to work: bike, train, car, walk", func() string { return p.Commute }, func(v string) error { p.Commute = v; return nil })
	text("About me", "Leave at", "When you leave (07:45)", func() string { return p.CommuteTime }, func(v string) error {
		if v != "" {
			if _, err := time.Parse("15:04", v); err != nil {
				return fmt.Errorf("a time like 07:45")
			}
		}
		p.CommuteTime = v
		return nil
	})
	text("About me", "Work hours", "08:30-17:00", func() string { return p.WorkHours }, func(v string) error { p.WorkHours = v; return nil })
	text("About me", "Clothing advice", `e.g. "suggest a jacket under 15°C"; empty: none`, func() string { return p.Clothing }, func(v string) error { p.Clothing = v; return nil })

	// Writer
	w := &c.Writer
	add(brow{group: "Writer", label: "Writer", value: func() string {
		if w.Kind == "ai" {
			return "AI"
		}
		return "template (no AI)"
	}, change: func(int) {
		if w.Kind == "ai" {
			w.Kind = "template"
		} else {
			w.Kind = "ai"
		}
	}})
	if w.Kind == "ai" {
		prov := func() string { return or(settingStr(w.Settings, "provider"), "local") }
		add(brow{group: "Writer", label: "Where", value: func() string { return providerLabel(prov()) }, change: func(d int) {
			setSetting(&w.Settings, "provider", cycle(aiProviders, prov(), d))
			delete(w.Settings, "cloud_consent") // agreed for one provider, not another
		}})
		text("Writer", "Model", "The model's name (llama3.2, gpt-4o-mini, claude-haiku-5-5)", func() string { return settingStr(w.Settings, "model") },
			func(v string) error { setSetting(&w.Settings, "model", v); return nil })
		if prov() != "anthropic" {
			text("Writer", "Address", "The server's URL (local default: http://localhost:11434)", func() string { return settingStr(w.Settings, "url") },
				func(v string) error {
					if v != settingStr(w.Settings, "url") {
						delete(w.Settings, "cloud_consent") // agreed for one address, not another
					}
					setSetting(&w.Settings, "url", v)
					return nil
				})
		}
		if as := writerSettings(*w); as.Cloud() {
			add(brow{group: "Writer", dim: true, value: func() string {
				return sDim.Render(ai.PrivacyNotice(providerLabel(as.Provider), as.Where()))
			}})
			add(brow{group: "Writer", dim: true, value: func() string {
				return sDim.Render("The API key is in the keychain, and on the player only encrypted (v on Home): quaver briefing writer cloud " + as.Provider + " --key")
			}})
			add(brow{group: "Writer", label: "Sending it", value: func() string {
				if writerSettings(*w).CloudConsent {
					return "agreed  " + sDim.Render("(enter to withdraw)")
				}
				return sAccent.Render("not agreed: the template writer is used") + sDim.Render("  (enter to agree)")
			}, consent: true, open: func(*Model) tea.Cmd {
				if writerSettings(*w).CloudConsent {
					delete(w.Settings, "cloud_consent")
					s.changed()
				} else {
					s.consent = true
				}
				return nil
			}})
		}
	}
	add(brow{group: "Writer", value: func() string {
		return sAccent.Render("Test the writer") + sDim.Render("  writes a sample briefing and times it")
	},
		open: s.testWriter})

	// Voice
	v := &c.Voice
	add(brow{group: "Voice", label: "Voice", value: func() string { return orNone(v.ID, "default") }, open: func(m *Model) tea.Cmd {
		if briefing.Voices != nil {
			return m.push(newVoicePicker(s))
		}
		return m.push(newTextPrompt("Voice", "The voice's id; empty: the default", v.ID, func(x string) error {
			v.ID = strings.TrimSpace(x)
			s.changed()
			return nil
		}))
	}})
	text("Voice", "Engine", "The text-to-speech engine (kokoro, piper, say, espeak-ng, azure, google); empty: kokoro",
		func() string { return settingStr(v.Settings, "engine") }, func(x string) error { setSetting(&v.Settings, "engine", x); return nil })
	add(brow{group: "Voice", label: "Speed", value: func() string { return fmt.Sprintf("%.1f×", voiceRate(v.Settings)) }, change: func(d int) {
		if d == 0 {
			d = 1
		}
		r := min(max(voiceRate(v.Settings)+float64(d)*0.1, 0.5), 2.0)
		r = float64(int(r*10+0.5)) / 10
		if v.Settings == nil {
			v.Settings = briefing.Settings{}
		}
		if r == 1.0 {
			delete(v.Settings, "rate")
		} else {
			v.Settings["rate"] = r
		}
	}})
	add(brow{group: "Voice", value: func() string { return sAccent.Render("Play a sample") }, open: s.playSample})

	// After the briefing (DB-T12)
	s.afterRows(m, add)

	if c.Enabled { // BSA-T07: only while there's a briefing to ask about
		add(brow{group: "Learning", label: "Ask about clothing", value: func() string {
			if c.AskClothing() {
				return "on" + sDim.Render("  the player asks if the advice was right, and learns")
			}
			return "off" + sDim.Render("  the advice uses what it has learned so far")
		}, change: func(int) { c.SetAskClothing(!c.AskClothing()) }})
	}

	// What Quaver has learned (BSA-T09)
	add(brow{group: "Learning", value: func() string {
		return sAccent.Render("What Quaver has learned") + sDim.Render("  from the briefing and the music after it: see, change or reset")
	}, open: func(m *Model) tea.Cmd { return m.push(newLearned(s.cfg)) }})

	// Preview
	add(brow{group: "Preview", value: func() string {
		return sAccent.Render("Preview now") + sDim.Render("  fetch the facts and write the script, with each section's status")
	}, open: func(m *Model) tea.Cmd { return m.push(newBriefingPreview(m, s.cfg)) }})
	return rs
}

// voiceRate is the voice's speed (DB-T03's rate; 1 is normal).
func voiceRate(st briefing.Settings) float64 {
	switch r := st["rate"].(type) {
	case float64:
		return r
	case int:
		return float64(r)
	case string:
		if f, err := strconv.ParseFloat(r, 64); err == nil {
			return f
		}
	}
	return 1.0
}

// sectionLine is a section's settings in brief.
func sectionLine(sc briefing.SectionConfig) string {
	switch sc.Kind {
	case briefing.KindWeather:
		switch {
		case sc.Lat != nil && sc.Lon != nil:
			return fmt.Sprintf("%.3f, %.3f", *sc.Lat, *sc.Lon)
		case sc.Place != "":
			return sc.Place
		}
		return "no place set"
	case briefing.KindCalendar:
		switch len(sc.Calendars) {
		case 0:
			return "no calendar set"
		case 1:
			return "1 calendar"
		}
		return fmt.Sprintf("%d calendars", len(sc.Calendars))
	case briefing.KindNews, briefing.KindInstapaper:
		if sc.URL == "" {
			return "no feed set"
		}
		return modeLabel(sc) + fmt.Sprintf(", up to %d", maxItems(sc))
	case briefing.KindNewOnCard:
		return ""
	}
	return sc.Kind
}

func modeLabel(sc briefing.SectionConfig) string {
	m := sc.Mode
	if m == "" {
		m = briefing.ModeHeadlines
		if sc.Kind == briefing.KindInstapaper {
			m = briefing.ModeOneSentence
		}
	}
	switch m {
	case briefing.ModeOneSentence:
		return "headline and one sentence"
	case briefing.ModeSummary:
		return "summary"
	}
	return "headlines"
}

func maxItems(sc briefing.SectionConfig) int {
	if sc.MaxItems > 0 {
		return sc.MaxItems
	}
	return briefing.DefaultMaxItems
}

// briefingResultMsg is a test of the writer or the voice, done.
type briefingResultMsg struct {
	status string
	err    error
}

// sampleFacts are what "Test the writer" writes from: made up, so the
// test needs no network.
func sampleFacts(now time.Time, loc *time.Location) briefing.Facts {
	day := briefing.CoversDay(now, loc, 18)
	at := func(h, m int) time.Time { return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc) }
	return briefing.Facts{Generated: now, Covers: day, Location: loc.String(), Sections: []briefing.Section{
		{ID: "weather", Kind: briefing.KindWeather, Title: "Weather", Items: []briefing.Item{{
			Text: "Partly cloudy, 15 to 24 degrees. Chance of rain up to 30% around 3pm. Wind up to 20 km/h. UV index up to 8.",
			Fields: map[string]string{"summary": "partly cloudy", "min_c": "15", "max_c": "24", "rain_max_pct": "30", "wettest_hour": "15:00",
				"wind_max_kmh": "20", "uv_max": "8"}}}},
		{ID: "calendar", Kind: briefing.KindCalendar, Title: "Your day", Items: []briefing.Item{
			{Text: "9am to 9:30am: Team meeting.", Time: at(9, 0), End: at(9, 30), Fields: map[string]string{"title": "Team meeting", "start": "09:00", "end": "09:30"}},
			{Text: "12:30pm to 1:30pm: Lunch with Sam, at the cafe.", Time: at(12, 30), End: at(13, 30),
				Fields: map[string]string{"title": "Lunch with Sam", "start": "12:30", "end": "13:30", "location": "the cafe"}}}},
		{ID: "news", Kind: briefing.KindNews, Title: "News", Mode: briefing.ModeOneSentence, Items: []briefing.Item{
			{Text: "Library opens later on weekends. Hours extend to 8pm from next month.",
				Fields: map[string]string{"title": "Library opens later on weekends", "sentence": "Hours extend to 8pm from next month.", "source": "Sample"}}}},
	}}
}

func (s *briefingScreen) testWriter(m *Model) tea.Cmd {
	if s.busy != "" {
		return nil
	}
	cfg := *s.cfg // the screen's settings, saved or not
	wr, err := briefing.WriterFor(&cfg, "")
	if err != nil {
		m.fail(err)
		return nil
	}
	loc, err := cfg.Location()
	if err != nil {
		m.fail(err)
		return nil
	}
	now := m.env.Now()
	s.busy = "Writing a sample briefing…"
	m.err, m.status = "", ""
	run := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		start := time.Now()
		sc, err := wr.Write(ctx, sampleFacts(now, loc), cfg.Profile, briefing.Options{Now: now, Writer: cfg.Writer})
		took := time.Since(start)
		if err != nil {
			return briefingResultMsg{err: fmt.Errorf("the writer failed after %s: %w", took.Round(100*time.Millisecond), err)}
		}
		words := len(strings.Fields(sc.Text()))
		return briefingResultMsg{status: fmt.Sprintf("Wrote a %d-word sample in %s (%s writer).", words, took.Round(100*time.Millisecond), sc.Writer)}
	}
	return tea.Batch(run, s.spin.Tick)
}

// briefingRemadeMsg is "Make again now", done: it may take minutes, so
// Model.Update hands it to its screen whichever is on top.
type briefingRemadeMsg struct {
	s      *briefingScreen
	result briefingResultMsg
}

// remake makes a new briefing with the settings on screen and puts it on
// the card, outside a sync (DB-T17).
func (s *briefingScreen) remake(m *Model) tea.Cmd {
	if s.busy != "" {
		return nil
	}
	mount, err := briefingCard(m)
	if err != nil {
		m.fail(errors.New("plug in a card: the briefing goes on it"))
		return nil
	}
	cfg, err := fromMap(asMap(s.cfg)) // a copy: the screen may be edited meanwhile
	if err != nil {
		m.fail(err)
		return nil
	}
	s.busy = "Making the briefing. It can take a few minutes…"
	s.stage.Store("")
	m.err, m.status = "", ""
	deps := qsync.Deps{Log: m.env.Deps.Log, Now: m.env.Now, BriefingVoices: m.env.Deps.BriefingVoices,
		Progress: func(e qsync.Event) {
			if e.Phase == qsync.PhaseBriefing {
				s.stage.Store(e.File)
			}
		}}
	env := m.env.BriefingEnv()
	run := func() tea.Msg {
		out := briefingRemadeMsg{s: s}
		err := qsync.MakeBriefing(context.Background(), mount, cfg, deps, env, true)
		switch {
		case errors.Is(err, device.ErrLocked):
			out.result.err = errors.New("the card is being synced: try again when it's done")
		case err != nil:
			out.result.err = fmt.Errorf("the briefing wasn't made: %w", err)
		default:
			out.result.status = "A new briefing is on the card. Eject the card before you unplug it."
		}
		return out
	}
	return tea.Batch(run, s.spin.Tick)
}

func (s *briefingScreen) playSample(m *Model) tea.Cmd {
	if s.busy != "" {
		return nil
	}
	if briefing.NewVoice == nil {
		m.fail(fmt.Errorf("no voices in this version of quaver yet"))
		return nil
	}
	vc := s.cfg.Voice
	play := m.env.PlayAudio
	s.busy = "Speaking a sample…"
	m.err, m.status = "", ""
	run := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		v, err := briefing.NewVoice(vc)
		if err != nil {
			return briefingResultMsg{err: err}
		}
		start := time.Now()
		path, dur, err := v.Speak(ctx, briefing.SampleText, vc.ID)
		if err != nil {
			return briefingResultMsg{err: err}
		}
		took := time.Since(start)
		if err := play(path); err != nil {
			return briefingResultMsg{err: fmt.Errorf("spoken (%s), but couldn't play it: %w", path, err)}
		}
		return briefingResultMsg{status: fmt.Sprintf("Played a %s sample (made in %s).", dur.Round(time.Second), took.Round(100*time.Millisecond))}
	}
	return tea.Batch(run, s.spin.Tick)
}

// playAudio plays a sound file with the system's player.
func playAudio(path string) error {
	var cands [][]string
	if runtime.GOOS == "darwin" {
		cands = [][]string{{"afplay"}}
	}
	cands = append(cands, []string{"paplay"}, []string{"pw-play"}, []string{"aplay", "-q"}, []string{"ffplay", "-nodisp", "-autoexit", "-loglevel", "quiet"})
	for _, c := range cands {
		if p, err := exec.LookPath(c[0]); err == nil {
			return exec.Command(p, append(c[1:], path)...).Run()
		}
	}
	return fmt.Errorf("no audio player found (afplay, paplay, pw-play, aplay or ffplay)")
}

func (s *briefingScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	rs := s.rows(m)
	s.n = len(rs)
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if s.busy == "" {
			return nil
		}
		var cmd tea.Cmd
		s.spin, cmd = s.spin.Update(msg)
		return cmd
	case briefingResultMsg:
		s.busy = ""
		s.stage.Store("")
		if msg.err != nil {
			m.fail(msg.err)
		} else {
			m.status = msg.status
		}
	case tea.KeyMsg:
		k := msg.String()
		if s.consent {
			s.consent = false
			if k == "y" {
				if s.cfg.Writer.Settings == nil {
					s.cfg.Writer.Settings = briefing.Settings{}
				}
				s.cfg.Writer.Settings["cloud_consent"] = true
				s.changed()
				m.status = "Agreed: briefings go to " + writerSettings(s.cfg.Writer).Where() + ". Save with ctrl+s or w."
			}
			return nil
		}
		if s.confirm != "" {
			if k == "y" {
				s.remove(s.confirm)
				m.status = "Removed " + s.confirm + ". Save with ctrl+s or w."
			}
			s.confirm = ""
			return nil
		}
		if s.move(msg) {
			return nil
		}
		switch k {
		case "ctrl+s", "w":
			s.save(m)
			return nil
		case "a", "+":
			return m.push(newKindPicker(s))
		case "v":
			return m.push(newBriefingPreview(m, s.cfg))
		}
		if s.cursor >= len(rs) {
			return nil
		}
		r := rs[s.cursor]
		switch k {
		case "enter":
			if r.open != nil {
				return r.open(m)
			}
			if r.change != nil {
				r.change(0)
			}
		case " ":
			if r.change != nil {
				r.change(0)
			} else if r.open != nil {
				return r.open(m)
			}
		case "left", "h":
			if r.change != nil {
				r.change(-1)
			}
		case "right", "l":
			if r.change != nil {
				r.change(1)
			}
		case "d", "delete", "backspace":
			if r.section != "" {
				s.confirm = r.section
			}
		case "[", "]":
			if r.section != "" {
				d := -1
				if k == "]" {
					d = 1
				}
				if s.shift(r.section, d) {
					s.cursor += d
					s.changed()
				}
			}
		}
	}
	return nil
}

// busyText is what it's doing, with the stage of a briefing being made.
func (s *briefingScreen) busyText() string {
	if st, _ := s.stage.Load().(string); st != "" {
		return "Making the briefing: " + st
	}
	return s.busy
}

// shift moves a section up (−1) or down (+1).
func (s *briefingScreen) shift(id string, d int) bool {
	ss := s.cfg.Sections
	for i := range ss {
		if ss[i].ID == id {
			j := i + d
			if j < 0 || j >= len(ss) {
				return false
			}
			ss[i], ss[j] = ss[j], ss[i]
			return true
		}
	}
	return false
}

func (s *briefingScreen) remove(id string) {
	var kept []briefing.SectionConfig
	for _, sc := range s.cfg.Sections {
		if sc.ID != id {
			kept = append(kept, sc)
		}
	}
	s.cfg.Sections = kept
	s.changed()
}

func (s *briefingScreen) view(m *Model) string {
	var b strings.Builder
	group := ""
	for i, r := range s.rows(m) {
		if r.group != group {
			group = r.group
			b.WriteString(sSection.Render(group) + "\n")
		}
		line := r.value()
		if r.label != "" {
			line = fmt.Sprintf("%-24s %s", r.label, line)
		}
		b.WriteString(row(i == s.cursor, line))
		if r.consent && s.consent {
			b.WriteString(sAccent.Render(fmt.Sprintf("    Send your briefings to %s? y to agree, any other key doesn't.", writerSettings(s.cfg.Writer).Where())) + "\n")
		}
		if r.section != "" && r.section == s.confirm {
			b.WriteString(sAccent.Render(fmt.Sprintf("    Remove %s from the briefing? y to remove, any other key keeps it.", r.section)) + "\n")
		}
	}
	if s.busy != "" {
		b.WriteString("\n  " + s.spin.View() + " " + sDim.Render(s.busyText()) + "\n")
	}
	if s.dirty {
		b.WriteString("\n" + sAccent.Render("  Unsaved changes: press ctrl+s or w to save") + "\n")
	}
	return b.String()
}

// sectionEditor edits one section's settings and instruction.
type sectionEditor struct {
	list
	parent *briefingScreen
	id     string
}

func newSectionEditor(p *briefingScreen, id string) *sectionEditor {
	return &sectionEditor{parent: p, id: id}
}

func (e *sectionEditor) sc() *briefing.SectionConfig { return e.parent.cfg.Section(e.id) }

func (e *sectionEditor) title() string {
	if sc := e.sc(); sc != nil {
		return sc.TitleOr()
	}
	return e.id
}
func (e *sectionEditor) keys() string {
	return "↑/↓ move · enter edit · space toggle · ←/→ change · d remove a calendar · ctrl+s or w save"
}

func (e *sectionEditor) rows(m *Model) []brow {
	sc := e.sc()
	if sc == nil {
		return nil
	}
	p := e.parent
	var rs []brow
	add := func(r brow) {
		if ch := r.change; ch != nil {
			r.change = func(d int) { ch(d); p.changed() }
		}
		rs = append(rs, r)
	}
	text := func(group, label, hint string, get func() string, set func(string) error) {
		add(brow{group: group, label: label, value: func() string { return orNone(get(), "not set") },
			open: func(m *Model) tea.Cmd {
				return m.push(newTextPrompt(label, hint, get(), func(v string) error {
					if err := set(strings.TrimSpace(v)); err != nil {
						return err
					}
					p.changed()
					return nil
				}))
			}})
	}
	g := "Section · " + sc.Kind + " · id " + sc.ID
	add(brow{group: g, label: "On", value: func() string { return onOff(sc.Enabled) }, change: func(int) { sc.Enabled = !sc.Enabled }})
	text(g, "Title", "The heading (and the chapter's name); empty: "+briefing.DefaultTitle(sc.Kind),
		func() string { return sc.Title }, func(v string) error { sc.Title = v; return nil })
	rs[len(rs)-1].value = func() string { return orNone(sc.Title, "default: "+briefing.DefaultTitle(sc.Kind)) }
	text(g, "Instruction", `A rule for the AI writer, in plain English ("only mention rain if it's over 40%")`,
		func() string { return sc.Instruction }, func(v string) error { sc.Instruction = v; return nil })

	switch sc.Kind {
	case briefing.KindWeather:
		text("Where", "Place", `A place name ("Newcastle, Australia"); clears the latitude and longitude`,
			func() string { return sc.Place }, func(v string) error { sc.Place, sc.Lat, sc.Lon = v, nil, nil; return nil })
		coord := func(label string, get func() *float64, set func(*float64)) {
			text("Where", label, "Or the coordinates (decimal degrees); empty: by the place's name", func() string {
				if f := get(); f != nil {
					return strconv.FormatFloat(*f, 'f', -1, 64)
				}
				return ""
			}, func(v string) error {
				if v == "" {
					set(nil)
					return nil
				}
				f, err := strconv.ParseFloat(v, 64)
				if err != nil {
					return fmt.Errorf("a number, like -32.93")
				}
				set(&f)
				return nil
			})
		}
		coord("Latitude", func() *float64 { return sc.Lat }, func(f *float64) { sc.Lat = f })
		coord("Longitude", func() *float64 { return sc.Lon }, func(f *float64) { sc.Lon = f })
	case briefing.KindCalendar:
		for i := range sc.Calendars {
			add(brow{group: "Calendars (ICS links)", value: func() string { return clip(sc.Calendars[i], 70) },
				section: strconv.Itoa(i),
				open: func(m *Model) tea.Cmd {
					return m.push(newTextPrompt("Calendar", "An ICS link (https:// or webcal://); empty removes it", sc.Calendars[i], func(v string) error {
						if v == "" {
							sc.Calendars = append(sc.Calendars[:i:i], sc.Calendars[i+1:]...)
						} else {
							sc.Calendars[i] = v
						}
						p.changed()
						return nil
					}))
				}})
		}
		add(brow{group: "Calendars (ICS links)", value: func() string { return sAccent.Render("+ Add a calendar") }, open: func(m *Model) tea.Cmd {
			return m.push(newTextPrompt("Add a calendar", "Its ICS link: Google Calendar's secret address in iCal format, Outlook's published ICS", "",
				func(v string) error {
					if v != "" {
						sc.Calendars = append(sc.Calendars, v)
						p.changed()
					}
					return nil
				}))
		}})
	case briefing.KindNews, briefing.KindInstapaper:
		hint := "The feed's URL (RSS or Atom)"
		if sc.Kind == briefing.KindInstapaper {
			hint = "Your unread list's RSS link (Instapaper: Settings → Export → RSS)"
		}
		text("Feed", "Feed URL", hint, func() string { return sc.URL }, func(v string) error { sc.URL = v; return nil })
		modes := []string{briefing.ModeHeadlines, briefing.ModeOneSentence, briefing.ModeSummary}
		add(brow{group: "Feed", label: "Say", value: func() string { return modeLabel(*sc) }, change: func(d int) {
			cur := sc.Mode
			if cur == "" {
				cur = briefing.ModeHeadlines
				if sc.Kind == briefing.KindInstapaper {
					cur = briefing.ModeOneSentence
				}
			}
			sc.Mode = cycle(modes, cur, d)
		}})
		add(brow{group: "Feed", label: "Items, at most", value: func() string { return strconv.Itoa(maxItems(*sc)) }, change: func(d int) {
			if d == 0 {
				d = 1
			}
			sc.MaxItems = min(max(maxItems(*sc)+d, 1), 20)
		}})
		text("Feed", "Skip topics", "Words or phrases, comma-separated: items mentioning any are left out",
			func() string { return strings.Join(sc.Skip, ", ") }, func(v string) error {
				sc.Skip = nil
				for _, x := range strings.Split(v, ",") {
					if x = strings.TrimSpace(x); x != "" {
						sc.Skip = append(sc.Skip, x)
					}
				}
				return nil
			})
		add(brow{group: "Feed", label: "Only if relevant to me", value: func() string { return onOff(sc.RelevantOnly) },
			change: func(int) { sc.RelevantOnly = !sc.RelevantOnly }})
		add(brow{group: "Feed", dim: true, value: func() string {
			return sDim.Render("Summary reads each article; \"only if relevant\" uses About me (the AI writer).")
		}})
	case briefing.KindNewOnCard:
		flag := func(label string, get func() *bool, set func(*bool)) {
			add(brow{group: "What to mention", label: label, value: func() string {
				return onOff(sc.Episodes == nil && sc.Albums == nil || get() != nil && *get())
			}, change: func(int) {
				on := !(sc.Episodes == nil && sc.Albums == nil || get() != nil && *get())
				if sc.Episodes == nil && sc.Albums == nil {
					t1, t2 := true, true
					sc.Episodes, sc.Albums = &t1, &t2
				}
				set(&on)
			}})
		}
		flag("New episodes", func() *bool { return sc.Episodes }, func(b *bool) { sc.Episodes = b })
		flag("New albums", func() *bool { return sc.Albums }, func(b *bool) { sc.Albums = b })
	default:
		add(brow{group: "Settings", dim: true, value: func() string {
			return sDim.Render("This kind's own settings: quaver briefing set " + sc.ID + " FIELD VALUE")
		}})
	}
	return rs
}

func (e *sectionEditor) update(m *Model, msg tea.Msg) tea.Cmd {
	rs := e.rows(m)
	e.n = len(rs)
	k, ok := msg.(tea.KeyMsg)
	if !ok || e.move(k) {
		return nil
	}
	switch k.String() {
	case "ctrl+s", "w":
		e.parent.save(m)
		return nil
	}
	if e.cursor >= len(rs) {
		return nil
	}
	r := rs[e.cursor]
	switch k.String() {
	case "enter":
		if r.open != nil {
			return r.open(m)
		}
		if r.change != nil {
			r.change(0)
		}
	case " ":
		if r.change != nil {
			r.change(0)
		} else if r.open != nil {
			return r.open(m)
		}
	case "left", "h":
		if r.change != nil {
			r.change(-1)
		}
	case "right", "l":
		if r.change != nil {
			r.change(1)
		}
	case "d", "delete", "backspace":
		if sc := e.sc(); sc != nil && sc.Kind == briefing.KindCalendar && r.section != "" {
			i, _ := strconv.Atoi(r.section)
			sc.Calendars = append(sc.Calendars[:i:i], sc.Calendars[i+1:]...)
			e.parent.changed()
			m.status = "Removed the calendar. Save with ctrl+s or w."
		}
	}
	return nil
}

func (e *sectionEditor) view(m *Model) string {
	var b strings.Builder
	group := ""
	for i, r := range e.rows(m) {
		if r.group != group {
			group = r.group
			b.WriteString(sSection.Render(group) + "\n")
		}
		line := r.value()
		if r.label != "" {
			line = fmt.Sprintf("%-24s %s", r.label, line)
		}
		b.WriteString(row(i == e.cursor, line))
	}
	if e.parent.dirty {
		b.WriteString("\n" + sAccent.Render("  Unsaved changes: press ctrl+s or w to save") + "\n")
	}
	return b.String()
}

// kindDescriptions say what each kind of section is.
var kindDescriptions = map[string]string{
	briefing.KindWeather:    "the day's forecast (Open-Meteo, no account)",
	briefing.KindCalendar:   "the day's events, from ICS links",
	briefing.KindNews:       "a news feed: headlines, a sentence each, or summaries",
	briefing.KindInstapaper: "your Instapaper reading list",
	briefing.KindNewOnCard:  "the episodes and albums a sync put on the player",
}

// kindPicker picks a new section's kind; the section is added and opened.
type kindPicker struct {
	list
	parent *briefingScreen
}

func newKindPicker(p *briefingScreen) *kindPicker { return &kindPicker{parent: p} }

func (k *kindPicker) title() string { return "Add a section" }
func (k *kindPicker) keys() string  { return "↑/↓ move · enter add" }

func (k *kindPicker) update(m *Model, msg tea.Msg) tea.Cmd {
	k.n = len(briefing.Kinds)
	km, ok := msg.(tea.KeyMsg)
	if !ok || k.move(km) {
		return nil
	}
	if km.String() != "enter" || k.cursor >= len(briefing.Kinds) {
		return nil
	}
	kind := briefing.Kinds[k.cursor]
	cfg := k.parent.cfg
	id := cfg.NewID(kind)
	cfg.Sections = append(cfg.Sections, briefing.SectionConfig{ID: id, Kind: kind, Enabled: true})
	k.parent.changed()
	k.parent.cursor = 0
	m.pop()
	cmd := m.push(newSectionEditor(k.parent, id))
	m.status = "Added " + id + ". Fill in its settings, then save with ctrl+s or w."
	return cmd
}

func (k *kindPicker) view(m *Model) string {
	var b strings.Builder
	for i, kind := range briefing.Kinds {
		b.WriteString(row(i == k.cursor, fmt.Sprintf("%-24s %s", briefing.DefaultTitle(kind), sDim.Render(or(kindDescriptions[kind], kind)))))
	}
	return b.String()
}

// textPrompt edits one line of text; set says if it's wrong.
type textPrompt struct {
	label, hint string
	input       textinput.Model
	set         func(string) error
	err         error
}

func newTextPrompt(label, hint, value string, set func(string) error) *textPrompt {
	ti := textinput.New()
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.CharLimit = 2048
	ti.Width = 64
	ti.SetValue(value)
	ti.CursorEnd()
	ti.Focus()
	return &textPrompt{label: label, hint: hint, input: ti, set: set}
}

func (t *textPrompt) title() string   { return t.label }
func (t *textPrompt) keys() string    { return "enter done · esc cancel" }
func (t *textPrompt) capturing() bool { return true }
func (t *textPrompt) update(m *Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "esc":
			return m.pop()
		case "enter":
			if err := t.set(t.input.Value()); err != nil {
				t.err = err
				return nil
			}
			return m.pop()
		}
	}
	var cmd tea.Cmd
	t.input, cmd = t.input.Update(msg)
	return cmd
}

func (t *textPrompt) view(m *Model) string {
	s := sText.Render("  "+t.label) + "\n  " + t.input.View() + "\n"
	if t.hint != "" {
		s += sDim.Render("  "+t.hint) + "\n"
	}
	if t.err != nil {
		s += "\n" + sErr.Render("  ✗ "+t.err.Error()) + "\n"
	}
	return s
}

// aboutEditor is "About me": several lines.
type aboutEditor struct {
	parent *briefingScreen
	area   textarea.Model
}

func newAboutEditor(p *briefingScreen) *aboutEditor {
	ta := textarea.New()
	ta.Placeholder = "I teach maths in Newcastle and ride to work. I follow the Knights. Skip celebrity news."
	ta.CharLimit = 4000
	ta.SetWidth(72)
	ta.SetHeight(10)
	ta.ShowLineNumbers = false
	ta.Cursor.SetMode(cursor.CursorStatic)
	ta.SetValue(p.cfg.Profile.About)
	ta.Focus()
	return &aboutEditor{parent: p, area: ta}
}

func (a *aboutEditor) title() string   { return "About me" }
func (a *aboutEditor) keys() string    { return "type · enter new line · ctrl+s done · esc cancel" }
func (a *aboutEditor) capturing() bool { return true }

func (a *aboutEditor) update(m *Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "esc":
			return m.pop()
		case "ctrl+s":
			v := strings.TrimSpace(a.area.Value())
			if v != a.parent.cfg.Profile.About {
				a.parent.cfg.Profile.About = v
				a.parent.changed()
			}
			cmd := m.pop()
			if a.parent.save(m) {
				m.status = "Saved About me."
			}
			return cmd
		}
	}
	var cmd tea.Cmd
	a.area, cmd = a.area.Update(msg)
	return cmd
}

func (a *aboutEditor) view(m *Model) string {
	return sDim.Render("  What the briefing's writer knows of you: what you do, where you go, what matters, what to leave out.") +
		"\n\n" + a.area.View() + "\n\n" + sDim.Render(fmt.Sprintf("  %d words", len(strings.Fields(a.area.Value())))) + "\n"
}

// briefingPreview fetches the facts and writes the script now, and shows
// both: each section's status, then the script, scrolled.
type briefingPreview struct {
	cfg     briefing.Config
	running bool
	spin    spinner.Model
	facts   briefing.Facts
	script  briefing.Script
	took    time.Duration
	err     error
	top     int
}

type previewMsg struct {
	f    briefing.Facts
	s    briefing.Script
	took time.Duration
	err  error
}

func newBriefingPreview(m *Model, cfg *briefing.Config) *briefingPreview {
	return &briefingPreview{cfg: *cfg, spin: spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(sAccent))}
}

func (p *briefingPreview) title() string { return "Preview" }
func (p *briefingPreview) keys() string  { return "↑/↓ pgup/pgdn scroll · r run again" }

func (p *briefingPreview) init(m *Model) tea.Cmd { return p.run(m) }

func (p *briefingPreview) run(m *Model) tea.Cmd {
	if p.running {
		return nil
	}
	p.running, p.err, p.top = true, nil, 0
	cfg := p.cfg
	env := m.env.BriefingEnv()
	now := m.env.Now()
	return tea.Batch(func() tea.Msg {
		start := time.Now()
		wr, err := briefing.WriterFor(&cfg, "")
		if err != nil {
			return previewMsg{err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		f, s, err := briefing.Make(ctx, &cfg, env, wr, now)
		return previewMsg{f, s, time.Since(start), err}
	}, p.spin.Tick)
}

// needsNetwork reports whether a source's error is the network's.
func needsNetwork(err string) bool {
	for _, s := range []string{"dial tcp", "no such host", "network is unreachable", "i/o timeout", "connection refused",
		"Client.Timeout", "TLS handshake", "server misbehaving", "context deadline exceeded"} {
		if strings.Contains(err, s) {
			return true
		}
	}
	return false
}

func (p *briefingPreview) lines(m *Model) []string {
	var out []string
	add := func(s string) { out = append(out, strings.Split(s, "\n")...) }
	width := max(m.width-10, 40)
	f, s := p.facts, p.script
	add(sSection.Render("Sources"))
	kept := map[string]briefing.Section{}
	for _, sec := range f.Sections {
		kept[sec.ID] = sec
	}
	for _, sc := range p.cfg.Sections {
		if !sc.Enabled {
			continue
		}
		if sec, ok := kept[sc.ID]; ok {
			n := len(sec.Items)
			msg := fmt.Sprintf("%d item%s", n, plural(n))
			if sc.Kind == briefing.KindNewOnCard && n == 0 {
				msg = "filled in at a sync"
			}
			add(sAccent.Render("  ✓ ") + sText.Render(fmt.Sprintf("%-24s", sec.Title)) + sDim.Render(msg))
			continue
		}
		e := f.Failed[sc.ID]
		if needsNetwork(e) {
			e = "needs a network: " + e
		}
		add(sErr.Render("  ! ") + sText.Render(fmt.Sprintf("%-24s", sc.TitleOr())) + sErr.Render(clip(e, width-30)))
	}
	words := len(strings.Fields(s.Text()))
	add(sSection.Render(fmt.Sprintf("Script · %s writer · %d words, about %s spoken · made in %s",
		s.Writer, words, (time.Duration(words) * time.Minute / 150).Round(time.Second), p.took.Round(100*time.Millisecond))))
	for _, sec := range s.Sections {
		add(sAccent.Render("  " + sec.Title))
		add(sText.Render(indent(wrap(sec.Text, width), "  ")))
		add("")
	}
	return out
}

func indent(s, pre string) string {
	return pre + strings.ReplaceAll(s, "\n", "\n"+pre)
}

// wrap breaks text into lines of at most width.
func wrap(s string, width int) string {
	var b strings.Builder
	n := 0
	for _, w := range strings.Fields(s) {
		if n > 0 && n+1+len([]rune(w)) > width {
			b.WriteString("\n")
			n = 0
		} else if n > 0 {
			b.WriteString(" ")
			n++
		}
		b.WriteString(w)
		n += len([]rune(w))
	}
	return b.String()
}

// pageSize is how many of the preview's lines fit.
func (p *briefingPreview) pageSize(m *Model) int {
	if m.height <= 0 {
		return 40
	}
	return max(m.height-10, 5)
}

func (p *briefingPreview) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if !p.running {
			return nil
		}
		var cmd tea.Cmd
		p.spin, cmd = p.spin.Update(msg)
		return cmd
	case previewMsg:
		p.running = false
		p.facts, p.script, p.took, p.err = msg.f, msg.s, msg.took, msg.err
	case tea.KeyMsg:
		if p.running {
			return nil
		}
		n, page := len(p.lines(m)), p.pageSize(m)
		last := max(n-page, 0)
		switch msg.String() {
		case "r":
			return p.run(m)
		case "up", "k":
			p.top--
		case "down", "j":
			p.top++
		case "pgup", "b":
			p.top -= page
		case "pgdown", "f", " ":
			p.top += page
		case "home", "g":
			p.top = 0
		case "end", "G":
			p.top = last
		}
		p.top = min(max(p.top, 0), last)
	}
	return nil
}

func (p *briefingPreview) view(m *Model) string {
	if p.running {
		return "  " + p.spin.View() + " " + sDim.Render("Fetching the facts and writing the script…") + "\n"
	}
	if p.err != nil {
		return sErr.Render("  ✗ "+p.err.Error()) + "\n"
	}
	ls := p.lines(m)
	page := p.pageSize(m)
	end := min(p.top+page, len(ls))
	out := strings.Join(ls[p.top:end], "\n") + "\n"
	if len(ls) > page {
		out += sDim.Render(fmt.Sprintf("\n  lines %d–%d of %d", p.top+1, end, len(ls))) + "\n"
	}
	return out
}

// briefingLine is Home's row for the Daily Briefing.
func briefingLine() string {
	c, err := briefing.Load()
	if err != nil {
		return "Daily Briefing: briefing.yaml can't be read"
	}
	if !c.Enabled {
		return "Daily Briefing: off"
	}
	n := 0
	for _, s := range c.Sections {
		if s.Enabled {
			n++
		}
	}
	return fmt.Sprintf("Daily Briefing: on · %d section%s", n, plural(n))
}

func or(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
