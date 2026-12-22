// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
	"quaver/internal/device"
)

// bkey is a key, with the arrows and space.
func bkey(s string) tea.KeyMsg {
	switch s {
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "space":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	}
	return key(s)
}

func bpress(t *testing.T, m *Model, keys ...string) {
	t.Helper()
	for _, k := range keys {
		_, cmd := m.Update(bkey(k))
		drive(t, m, cmd)
	}
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

func plain(s string) string { return ansi.ReplaceAllString(s, "") }

// toRow puts the cursor of the screen on top on the row containing text.
func toRow(t *testing.T, m *Model, text string) {
	t.Helper()
	var rs []brow
	var l *list
	switch s := m.top().(type) {
	case *briefingScreen:
		rs, l = s.rows(m), &s.list
	case *sectionEditor:
		rs, l = s.rows(m), &s.list
	default:
		t.Fatalf("not a briefing screen: %T", s)
	}
	l.n = len(rs)
	for i, r := range rs {
		if strings.Contains(plain(r.label+" "+r.value()), text) {
			l.cursor = i
			return
		}
	}
	t.Fatalf("no row %q", text)
}

func newBriefingModel(t *testing.T) (*Model, *fixture) {
	// The voice hooks start unset here, whatever voice package the binary
	// links (internal/briefing/voice sets them in its init); tests set fakes.
	voices, newVoice := briefing.Voices, briefing.NewVoice
	briefing.Voices, briefing.NewVoice = nil, nil
	t.Cleanup(func() { briefing.Voices, briefing.NewVoice = voices, newVoice })
	f := newFixture(t)
	m := New(f.env)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 60})
	bpress(t, m, "b")
	if _, ok := m.top().(*briefingScreen); !ok {
		t.Fatalf("b opened %T", m.top())
	}
	return m, f
}

func loadBriefing(t *testing.T) *briefing.Config {
	t.Helper()
	c, err := briefing.Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// capture writes a screen's text to QUAVER_TUI_CAPTURES (the PR's
// screenshots), if set.
func capture(t *testing.T, m *Model, name string) string {
	v := plain(m.View())
	if dir := os.Getenv("QUAVER_TUI_CAPTURES"); dir != "" {
		os.WriteFile(filepath.Join(dir, name+".txt"), []byte(v), 0o644)
	}
	return v
}

// When: on at sync, the cutoff hour, the time zone; saved with w.
func TestBriefingWhen(t *testing.T) {
	m, _ := newBriefingModel(t)
	toRow(t, m, "Make one when syncing")
	bpress(t, m, "space")
	toRow(t, m, "Covers tomorrow from")
	bpress(t, m, "left", "left")
	toRow(t, m, "Time zone")
	bpress(t, m, "enter")
	typeText(t, m, "Mars/Olympus")
	bpress(t, m, "enter")
	if !strings.Contains(plain(m.View()), "no time zone") {
		t.Fatal(plain(m.View()))
	}
	for range "Mars/Olympus" {
		m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	typeText(t, m, "Australia/Sydney")
	bpress(t, m, "enter")
	v := capture(t, m, "1-briefing")
	if !strings.Contains(v, "Unsaved changes") || !strings.Contains(v, "16:00") || !strings.Contains(v, "Australia/Sydney") {
		t.Fatal(v)
	}
	bpress(t, m, "w")
	c := loadBriefing(t)
	if !c.Enabled || c.Cutoff() != 16 || c.Timezone != "Australia/Sydney" || strings.Contains(plain(m.View()), "Unsaved") {
		t.Fatalf("%+v", c)
	}
	// Home says so
	bpress(t, m, "esc")
	if !strings.Contains(plain(m.View()), "Daily Briefing: on · 2 sections") {
		t.Fatal(plain(m.View()))
	}
}

// Sections: add (kind, then its settings), toggle, reorder, remove.
func TestBriefingSections(t *testing.T) {
	m, _ := newBriefingModel(t)
	bpress(t, m, "a")
	if v := capture(t, m, "2-add-a-section"); !strings.Contains(v, "Instapaper reading list") {
		t.Fatal(v)
	}
	bpress(t, m, "down", "down", "enter") // news
	e, ok := m.top().(*sectionEditor)
	if !ok || e.id != "news" {
		t.Fatalf("%T", m.top())
	}
	toRow(t, m, "Feed URL")
	bpress(t, m, "enter")
	typeText(t, m, "https://example.com/rss")
	bpress(t, m, "enter")
	toRow(t, m, "Say")
	bpress(t, m, "right", "right") // summary
	toRow(t, m, "Items, at most")
	bpress(t, m, "left", "left") // 3
	toRow(t, m, "Skip topics")
	bpress(t, m, "enter")
	typeText(t, m, "sport, celebrity gossip,")
	bpress(t, m, "enter")
	toRow(t, m, "Only if relevant")
	bpress(t, m, "space")
	toRow(t, m, "Instruction")
	bpress(t, m, "enter")
	typeText(t, m, "skip the stock market")
	bpress(t, m, "enter")
	if v := capture(t, m, "3-section-news"); !strings.Contains(v, "summary") || !strings.Contains(v, "sport, celebrity gossip") {
		t.Fatal(v)
	}
	bpress(t, m, "ctrl+s")
	n := loadBriefing(t).Section("news")
	if n == nil || n.URL != "https://example.com/rss" || n.Mode != briefing.ModeSummary || n.MaxItems != 3 ||
		strings.Join(n.Skip, "|") != "sport|celebrity gossip" || !n.RelevantOnly || n.Instruction != "skip the stock market" || !n.Enabled {
		t.Fatalf("%+v", n)
	}

	// a calendar with two links, one then removed
	bpress(t, m, "esc", "a", "down", "enter")
	for _, u := range []string{"https://a/1.ics", "webcal://b/2.ics"} {
		toRow(t, m, "Add a calendar")
		bpress(t, m, "enter")
		typeText(t, m, u)
		bpress(t, m, "enter")
	}
	capture(t, m, "4-section-calendar")
	toRow(t, m, "https://a/1.ics")
	bpress(t, m, "d", "w")
	if cs := loadBriefing(t).Section("calendar").Calendars; len(cs) != 1 || cs[0] != "webcal://b/2.ics" {
		t.Fatal(cs)
	}

	// back: order is weather, new-on-card, news, calendar; move calendar up twice, turn weather off, remove news
	bpress(t, m, "esc")
	toRow(t, m, "4. Your day")
	bpress(t, m, "[", "[")
	toRow(t, m, "1. Weather")
	bpress(t, m, "space")
	toRow(t, m, "News")
	bpress(t, m, "d")
	if !strings.Contains(plain(m.View()), "Remove news from the briefing?") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "y", "w")
	c := loadBriefing(t)
	var ids []string
	for _, s := range c.Sections {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "weather,calendar,new-on-card" || c.Section("weather").Enabled {
		t.Fatal(ids, c.Section("weather"))
	}
	// a weather place, then coordinates
	toRow(t, m, "Weather")
	bpress(t, m, "enter")
	toRow(t, m, "Latitude")
	bpress(t, m, "enter")
	typeText(t, m, "north")
	bpress(t, m, "enter")
	if !strings.Contains(plain(m.View()), "a number") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "esc")
	toRow(t, m, "Place")
	bpress(t, m, "enter")
	typeText(t, m, "Newcastle, Australia")
	bpress(t, m, "enter", "w")
	if w := loadBriefing(t).Section("weather"); w.Place != "Newcastle, Australia" || w.Lat != nil {
		t.Fatalf("%+v", w)
	}
}

// About me: the multi-line editor, and the structured fields.
func TestBriefingAboutMe(t *testing.T) {
	m, _ := newBriefingModel(t)
	toRow(t, m, "About me")
	bpress(t, m, "enter")
	typeText(t, m, "I teach maths.")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	typeText(t, m, "q quits nothing here; I ride to work.")
	capture(t, m, "5-about-me")
	bpress(t, m, "ctrl+s")
	if a := loadBriefing(t).Profile.About; a != "I teach maths.\nq quits nothing here; I ride to work." {
		t.Fatalf("%q", a)
	}
	for label, v := range map[string]string{"Name": "Jesse", "Commute": "bike", "Leave at": "07:45", "Work hours": "08:30-17:00",
		"Clothing advice": "a jacket under 15°C"} {
		toRow(t, m, label)
		bpress(t, m, "enter")
		typeText(t, m, v)
		bpress(t, m, "enter")
	}
	capture(t, m, "6-profile")
	bpress(t, m, "w")
	p := loadBriefing(t).Profile
	if p.Name != "Jesse" || p.Commute != "bike" || p.CommuteTime != "07:45" || p.WorkHours != "08:30-17:00" || p.Clothing != "a jacket under 15°C" {
		t.Fatalf("%+v", p)
	}
	// esc leaves About me unchanged
	toRow(t, m, "About me")
	bpress(t, m, "enter")
	typeText(t, m, " and more")
	bpress(t, m, "esc")
	if loadBriefing(t).Profile.About != p.About || m.top().title() != "Daily Briefing" {
		t.Fatal("changed")
	}
}

type slowWriter struct{}

func (slowWriter) Write(ctx context.Context, f briefing.Facts, p briefing.Profile, o briefing.Options) (briefing.Script, error) {
	if settingStr(o.Writer.Settings, "model") != "tiny" {
		return briefing.Script{}, errors.New("wrong model")
	}
	s, _ := briefing.TemplateWriter{}.Write(ctx, f, p, o)
	s.Writer = "ai:tiny"
	return s, nil
}

// Writer: template or AI, where, the model; Test; the cloud notice.
func TestBriefingWriter(t *testing.T) {
	// as in a build without the AI writer (the sync links it since DB-T05)
	old := briefing.NewAIWriter
	briefing.NewAIWriter = nil
	t.Cleanup(func() { briefing.NewAIWriter = old })
	m, _ := newBriefingModel(t)
	toRow(t, m, "Test the writer")
	bpress(t, m, "enter")
	if !strings.Contains(m.status, "-word sample in") || !strings.Contains(m.status, "(template writer)") {
		t.Fatal(m.status, m.err)
	}
	toRow(t, m, "Writer")
	bpress(t, m, "space")
	toRow(t, m, "Model")
	bpress(t, m, "enter")
	typeText(t, m, "tiny")
	bpress(t, m, "enter")
	// no AI writer in this build: Test says so
	toRow(t, m, "Test the writer")
	bpress(t, m, "enter")
	if !strings.Contains(m.err, "AI writer isn't in this version") {
		t.Fatal(m.err)
	}
	briefing.NewAIWriter = func(briefing.WriterConfig) (briefing.Writer, error) { return slowWriter{}, nil }
	m.err = ""
	bpress(t, m, "enter")
	if !strings.Contains(m.status, "(ai:tiny writer)") {
		t.Fatal(m.status, m.err)
	}
	toRow(t, m, "Where")
	bpress(t, m, "right", "right") // anthropic
	v := capture(t, m, "7-writer-cloud")
	if !strings.Contains(v, "cloud: Anthropic") || !strings.Contains(v, "sent to Anthropic (api.anthropic.com)") ||
		!strings.Contains(v, "not agreed") || strings.Contains(v, "Address") {
		t.Fatal(v)
	}
	// agreeing to send it: asked, y, saved as cloud_consent
	toRow(t, m, "Sending it")
	bpress(t, m, "enter")
	if v := capture(t, m, "7b-writer-consent"); !strings.Contains(v, "Send your briefings to Anthropic (api.anthropic.com)? y to agree") {
		t.Fatal(v)
	}
	bpress(t, m, "y")
	bpress(t, m, "w")
	w := loadBriefing(t).Writer
	if w.Kind != "ai" || settingStr(w.Settings, "provider") != "anthropic" || settingStr(w.Settings, "model") != "tiny" ||
		!writerSettings(w).CloudConsent {
		t.Fatalf("%+v", w)
	}
	// another provider isn't agreed to: the consent goes with the change
	toRow(t, m, "Where")
	bpress(t, m, "left") // openai-compatible
	toRow(t, m, "Address")
	bpress(t, m, "enter")
	typeText(t, m, "https://api.example.com/v1")
	bpress(t, m, "enter")
	if v := m.View(); !strings.Contains(v, "sent to https://api.example.com/v1") || !strings.Contains(v, "not agreed") {
		t.Fatal(v)
	}
	// any other key than y: not agreed
	toRow(t, m, "Sending it")
	bpress(t, m, "enter", "n")
	if writerSettings(m.top().(*briefingScreen).cfg.Writer).CloudConsent {
		t.Fatal("agreed without y")
	}
	// a server on this computer isn't cloud: nothing to agree to
	toRow(t, m, "Address")
	bpress(t, m, "enter")
	for range len("https://api.example.com/v1") {
		bpress(t, m, "backspace")
	}
	typeText(t, m, "http://localhost:1234/v1")
	bpress(t, m, "enter")
	if v := m.View(); strings.Contains(v, "Sending it") {
		t.Fatal(v)
	}
}

type fakeVoice struct{ path string }

func (v fakeVoice) Speak(ctx context.Context, text, id string) (string, time.Duration, error) {
	if id != "amy" || text != briefing.SampleText {
		return "", 0, errors.New("wrong voice")
	}
	return v.path, 4 * time.Second, nil
}

// Voice: choose from the engine's list; play a sample.
func TestBriefingVoice(t *testing.T) {
	m, f := newBriefingModel(t)
	toRow(t, m, "Play a sample")
	bpress(t, m, "enter")
	if !strings.Contains(m.err, "no voices") {
		t.Fatal(m.err)
	}
	m.err = ""
	briefing.Voices = func(context.Context, briefing.VoiceConfig) ([]briefing.VoiceChoice, error) {
		return []briefing.VoiceChoice{{ID: "amy", Label: "Amy, English (US)"}, {ID: "ryan", Label: "Ryan, English (UK)"}}, nil
	}
	briefing.NewVoice = func(briefing.VoiceConfig) (briefing.Voice, error) { return fakeVoice{"/tmp/sample.wav"}, nil }
	defer func() { briefing.Voices, briefing.NewVoice = nil, nil }()
	var played []string
	f.env.PlayAudio = func(p string) error { played = append(played, p); return nil }
	toRow(t, m, "Voice")
	bpress(t, m, "enter")
	if v := capture(t, m, "8-voice"); !strings.Contains(v, "Ryan, English (UK)") {
		t.Fatal(v)
	}
	bpress(t, m, "down", "enter") // amy
	toRow(t, m, "Play a sample")
	bpress(t, m, "enter")
	if len(played) != 1 || !strings.Contains(m.status, "Played a 4s sample") {
		t.Fatal(played, m.status, m.err)
	}
	toRow(t, m, "Engine")
	bpress(t, m, "enter")
	typeText(t, m, "kokoro")
	bpress(t, m, "enter")
	toRow(t, m, "Speed")
	bpress(t, m, "right", "right", "left", "left", "left") // 0.9
	bpress(t, m, "w")
	vc := loadBriefing(t).Voice
	if vc.ID != "amy" || vc.Settings["engine"] != "kokoro" || voiceRate(vc.Settings) != 0.9 {
		t.Fatal(vc)
	}
	toRow(t, m, "Speed")
	bpress(t, m, "right", "w") // 1.0: left out of the file
	if _, ok := loadBriefing(t).Voice.Settings["rate"]; ok {
		t.Fatal(loadBriefing(t).Voice)
	}
}

// Preview: each section's status (ok, or what failed, a network's
// failure said so), then the script, scrolled.
func TestBriefingPreview(t *testing.T) {
	m, f := newBriefingModel(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss":
			items := ""
			for i := range 8 { // eight stories (the same headline twice is one, BSA-T06)
				items += fmt.Sprintf(`<item><title>Big news %d</title><description>It happened. More soon.</description></item>`, i+1)
			}
			w.Write([]byte(`<rss><channel><title>Wire</title>` + items + `</channel></rss>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f.env.BriefingEnv = func() *briefing.Env { return &briefing.Env{HTTP: srv.Client()} }
	f.env.Now = func() time.Time { return time.Date(2026, 12, 17, 19, 0, 0, 0, time.Local) }
	s := m.top().(*briefingScreen)
	s.cfg.Sections = append(s.cfg.Sections,
		briefing.SectionConfig{ID: "news", Kind: briefing.KindNews, Enabled: true, URL: srv.URL + "/rss", MaxItems: 8},
		briefing.SectionConfig{ID: "calendar", Kind: briefing.KindCalendar, Enabled: true, Calendars: []string{"http://127.0.0.1:1/cal.ics"}})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	bpress(t, m, "v")
	v := capture(t, m, "9-preview")
	for _, want := range []string{"! Weather", "no place", "✓ New on your player", "filled in at a sync", "✓ Wire", "8 items",
		"! Your day", "needs a network", "Script · template writer", "for tomorrow", "lines 1–"} {
		if !strings.Contains(v, want) {
			t.Errorf("preview lacks %q:\n%s", want, v)
		}
	}
	bpress(t, m, "G")
	v = capture(t, m, "10-preview-end")
	if !strings.Contains(v, "That's your briefing") {
		t.Fatal(v)
	}
	bpress(t, m, "g")
	if !strings.Contains(plain(m.View()), "Sources") {
		t.Fatal("not at the top")
	}
	// the preview didn't save anything
	if len(loadBriefing(t).Sections) != 2 {
		t.Fatal("saved")
	}
}

// Every briefing screen renders (light and dark are the root test's).
func TestBriefingScreensRender(t *testing.T) {
	m, _ := newBriefingModel(t)
	p := m.top().(*briefingScreen)
	p.cfg.Sections = append(p.cfg.Sections, briefing.SectionConfig{ID: "x", Kind: "url", Enabled: true})
	for _, s := range []screen{newSectionEditor(p, "weather"), newSectionEditor(p, "new-on-card"), newSectionEditor(p, "x"),
		newKindPicker(p), newTextPrompt("T", "hint", "v", func(string) error { return nil }), newAboutEditor(p), newVoicePicker(p)} {
		m.stack = []screen{m.stack[0], p, s}
		if out := m.View(); !strings.Contains(out, s.title()) {
			t.Fatalf("%s did not render", s.title())
		}
	}
	// new on card: turning one off keeps the other on
	m.stack = []screen{m.stack[0], p, newSectionEditor(p, "new-on-card")}
	toRow(t, m, "New albums")
	bpress(t, m, "space")
	sc := p.cfg.Section("new-on-card")
	if sc.Episodes == nil || !*sc.Episodes || sc.Albums == nil || *sc.Albums {
		t.Fatalf("%+v", sc)
	}
}

// A change to briefing.yaml while the screen is open (settings from a
// card, DB-T08, or quaver briefing) survives a save: only the user's
// edits are applied to the file as it is then.
func TestBriefingSaveKeepsChangesMadeMeanwhile(t *testing.T) {
	m, _ := newBriefingModel(t)
	toRow(t, m, "Time zone")
	bpress(t, m, "enter")
	typeText(t, m, "Australia/Sydney")
	bpress(t, m, "enter")
	// meanwhile, from the card: a place, a new section, the writer, one removed
	c := loadBriefing(t)
	c.Sections[0].Place = "Newcastle"
	c.Sections = append(c.Sections, briefing.SectionConfig{ID: "news-2", Kind: "news", Enabled: true, URL: "https://example.com/feed"})
	c.Profile.Name = "Jesse"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	bpress(t, m, "w")
	c = loadBriefing(t)
	if c.Timezone != "Australia/Sydney" || c.Sections[0].Place != "Newcastle" || c.Section("news-2") == nil || c.Profile.Name != "Jesse" {
		t.Fatalf("%+v", c)
	}
	// and the screen shows the file as saved
	if s := m.top().(*briefingScreen); s.cfg.Section("news-2") == nil || s.cfg.Profile.Name != "Jesse" {
		t.Fatalf("%+v", s.cfg)
	}
	// the user's own edit of a value the card also changed wins
	toRow(t, m, "Time zone")
	bpress(t, m, "enter")
	for range "Australia/Sydney" {
		m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	typeText(t, m, "Europe/London")
	bpress(t, m, "enter")
	c.Timezone = "Asia/Tokyo"
	c.Save()
	bpress(t, m, "w")
	if c = loadBriefing(t); c.Timezone != "Europe/London" || c.Sections[0].Place != "Newcastle" {
		t.Fatalf("%+v", c)
	}
}

func TestMergeEditsSections(t *testing.T) {
	sec := func(id, place string) any { return map[string]any{"id": id, "place": place} }
	l := func(xs ...any) any { return xs }
	base := map[string]any{"sections": l(sec("a", ""), sec("b", ""), sec("c", ""))}
	// here: b removed, d added, a edited; on disk: c edited, e added
	mine := map[string]any{"sections": l(sec("a", "x"), sec("c", ""), sec("d", ""))}
	disk := map[string]any{"sections": l(sec("a", ""), sec("b", ""), sec("c", "y"), sec("e", ""))}
	got := mergeEdits(base, mine, disk).(map[string]any)["sections"]
	want := l(sec("a", "x"), sec("c", "y"), sec("e", ""), sec("d", ""))
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	// moved here: the user's order, with the file's new one after
	mine = map[string]any{"sections": l(sec("c", ""), sec("a", ""), sec("b", ""))}
	got = mergeEdits(base, mine, disk).(map[string]any)["sections"]
	if want := l(sec("c", "y"), sec("a", ""), sec("b", ""), sec("e", "")); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}

// DB-T17: once per day, and "Make again now" on the card plugged in, whose
// result arrives even from another screen.
func TestBriefingOnceAndRemake(t *testing.T) {
	m, f := newBriefingModel(t)
	f.env.Deps.BriefingVoices = func() []voice.Engine {
		return []voice.Engine{&voice.Fake{ID: voice.Kokoro, PerWord: 0.05}, &voice.Fake{ID: voice.Fallback(voice.Engines(t.TempDir())).Name(), PerWord: 0.05}}
	}
	f.env.BriefingEnv = func() *briefing.Env { return &briefing.Env{} }
	s := m.top().(*briefingScreen)
	s.cfg.Sections = []briefing.SectionConfig{{ID: "new-on-card", Kind: briefing.KindNewOnCard, Enabled: true}}
	toRow(t, m, "Once per day")
	if v := capture(t, m, "7-briefing-once"); !strings.Contains(v, "Once per day             on") || !strings.Contains(v, "Make again now") {
		t.Fatal(v)
	}
	bpress(t, m, "space", "w")
	if c := loadBriefing(t); c.Once() {
		t.Fatal("still once per day")
	}
	bpress(t, m, "space", "w")
	if c := loadBriefing(t); !c.Once() || c.OncePerDay == nil {
		t.Fatal("not once per day")
	}
	for i := range 2 {
		toRow(t, m, "Make again now")
		_, cmd := m.Update(bkey("enter"))
		if cmd == nil || !strings.Contains(plain(m.View()), "Making the briefing") {
			t.Fatal(plain(m.View()))
		}
		bpress(t, m, "esc") // Home
		for _, c := range cmd().(tea.BatchMsg) {
			if msg, ok := c().(briefingRemadeMsg); ok {
				m.Update(msg)
			}
		}
		if s.busy != "" || m.err != "" || !strings.Contains(m.status, "A new briefing is on the card") {
			t.Fatalf("busy %q, err %q, status %q", s.busy, m.err, m.status)
		}
		st, err := device.LoadState(f.card)
		if err != nil || st.Briefing == nil || strings.Contains(st.Briefing.Path, "Briefing 2") != (i == 1) {
			t.Fatalf("%v %+v", err, st.Briefing)
		}
		m.push(s)
	}
}

// BSA-T06: "All new stories" is off by default, and the toggle saves
// news_all_new.
func TestBriefingAllNewStories(t *testing.T) {
	m, _ := newBriefingModel(t)
	if loadBriefing(t).NewsAllNew {
		t.Fatal("on by default")
	}
	toRow(t, m, "All new stories")
	if v := capture(t, m, "8-briefing-all-new"); !strings.Contains(v, "All new stories          off") || !strings.Contains(v, "the stories you tend to listen to") {
		t.Fatal(v)
	}
	bpress(t, m, "space", "w")
	if !loadBriefing(t).NewsAllNew {
		t.Fatal("not on")
	}
	if v := plain(m.View()); !strings.Contains(v, "every new story from your feeds, not just the ones you tend to listen to") {
		t.Fatal(v)
	}
	bpress(t, m, "space", "w")
	if loadBriefing(t).NewsAllNew {
		t.Fatal("not off")
	}
}

// BSA-T07: the clothing question's toggle, only while the briefing is on.
func TestBriefingClothingQuestion(t *testing.T) {
	m, _ := newBriefingModel(t)
	s := m.top().(*briefingScreen)
	s.cfg.Enabled = false
	if strings.Contains(plain(m.View()), "Ask about clothing") {
		t.Fatal("shown with the briefing off")
	}
	toRow(t, m, "Make one when syncing")
	bpress(t, m, "space")
	if !s.cfg.Enabled {
		t.Fatal("not on")
	}
	toRow(t, m, "Ask about clothing")
	if v := capture(t, m, "bsa-t07-clothing-question"); !strings.Contains(v, "Ask about clothing       on") {
		t.Fatal(v)
	}
	bpress(t, m, "space", "w")
	if c := loadBriefing(t); c.AskClothing() || c.ClothingQuestion == nil {
		t.Fatal("still on")
	}
	if !strings.Contains(plain(m.View()), "Ask about clothing       off") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "space", "w")
	if c := loadBriefing(t); !c.AskClothing() {
		t.Fatal("not on again")
	}
}
