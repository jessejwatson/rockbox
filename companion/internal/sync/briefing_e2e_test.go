// SPDX-License-Identifier: GPL-2.0-or-later
package sync

// DB-T11: the whole Daily Briefing, end to end, with no network. Fake
// services (Open-Meteo, a calendar, feeds, a JSON API, a command), the
// settings saved and read back as the CLI does, a real sync into a card
// folder with a fake speech engine, and the card checked as the player
// would see it: the episode, its chapters, notes and cover, state.json and
// settings.json. Parts not merged yet have their checks in files behind
// build tags (briefing_e2e_*_test.go), to be untagged as they land.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
	"quaver/internal/cardsettings"
	"quaver/internal/usbstatus"
)

var e2eZone = func() *time.Location {
	l, err := time.LoadLocation("Australia/Sydney")
	if err != nil {
		panic(err)
	}
	return l
}()

// e2eWorld is the internet the briefing reads: Open-Meteo, a calendar, a
// news feed, Instapaper's, a JSON API, and a feed that fails.
type e2eWorld struct {
	*httptest.Server
	mu       gosync.Mutex
	forecast []string // the days the forecast was asked for
}

const e2eICS = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:e2e\r\n" +
	"BEGIN:VEVENT\r\nUID:dentist\r\nSUMMARY:Dentist\r\nDTSTART;TZID=Australia/Sydney:20261217T093000\r\nDTEND;TZID=Australia/Sydney:20261217T100000\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:soccer\r\nSUMMARY:Soccer training\r\nDTSTART;TZID=Australia/Sydney:20261218T160000\r\nDTEND;TZID=Australia/Sydney:20261218T173000\r\nEND:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

const e2eNews = `<?xml version="1.0"?><rss version="2.0"><channel><title>Hunter News</title>
<item><title>Bridge reopens after repairs</title><link>{{URL}}/a/bridge</link><description>The Stockton bridge reopened.</description><category>Transport</category></item>
<item><title>Library hours change</title><link>{{URL}}/a/lib</link><description>Libraries open later.</description></item>
</channel></rss>`

const e2eReading = `<?xml version="1.0"?><rss version="2.0"><channel><title>Instapaper: Unread</title>
<item><title>How sourdough works</title><link>{{URL}}/a/sourdough</link><description>Yeast and bacteria.</description></item>
</channel></rss>`

func newE2EWorld(t *testing.T) *e2eWorld {
	w := &e2eWorld{}
	w.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/v1/search":
			fmt.Fprintf(rw, `{"results":[{"name":"Newcastle","latitude":-32.93,"longitude":151.78,"country":"Australia","admin1":"New South Wales"}]}`)
		case "/v1/forecast":
			day := q.Get("start_date")
			if q.Get("timezone") != "Australia/Sydney" || day == "" {
				http.Error(rw, "bad query", 400)
				return
			}
			w.mu.Lock()
			w.forecast = append(w.forecast, day)
			w.mu.Unlock()
			var times []string
			var temp, rain, wind, uv, code []float64
			for h := range 24 {
				times = append(times, fmt.Sprintf("%sT%02d:00", day, h))
				temp = append(temp, 15+float64(h)/2)
				rain = append(rain, map[bool]float64{true: 70, false: 5}[h >= 14 && h <= 17])
				wind = append(wind, 12)
				uv = append(uv, 3)
				code = append(code, 2)
			}
			json.NewEncoder(rw).Encode(map[string]any{
				"hourly": map[string]any{"time": times, "temperature_2m": temp, "precipitation_probability": rain,
					"wind_speed_10m": wind, "uv_index": uv, "weather_code": code},
				"daily": map[string]any{"time": []string{day}, "weather_code": []float64{61}, "temperature_2m_max": []float64{26},
					"temperature_2m_min": []float64{15}, "precipitation_probability_max": []float64{70}, "precipitation_sum": []float64{3},
					"wind_speed_10m_max": []float64{24}, "uv_index_max": []float64{9},
					"sunrise": []string{day + "T05:41"}, "sunset": []string{day + "T20:05"}},
			})
		case "/private/cal.ics":
			rw.Write([]byte(e2eICS))
		case "/news.rss":
			rw.Write([]byte(strings.ReplaceAll(e2eNews, "{{URL}}", w.URL)))
		case "/instapaper.rss":
			rw.Write([]byte(strings.ReplaceAll(e2eReading, "{{URL}}", w.URL)))
		case "/api/home.json":
			if q.Get("token") != "s3cret" {
				http.Error(rw, "no", 401)
				return
			}
			rw.Write([]byte(`{"backup":{"state":"finished","size_gb":41},"solar":{"today_kwh":18}}`))
		case "/broken.rss":
			http.Error(rw, "down", 500)
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(w.Close)
	return w
}

func (w *e2eWorld) days() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.forecast)
}

// e2e is a card, this computer's config folder and the fakes.
type e2e struct {
	*briefingEnv
	world *e2eWorld
	logs  *bytes.Buffer
	// sections are the titles of the sections set up, in order (the
	// news section's: its stories' headlines, BSA-T03).
	sections []string
}

// newE2E saves a briefing with every kind of section, as `quaver briefing`
// would, and loads it back for the sync.
func newE2E(t *testing.T) *e2e {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	e := &e2e{briefingEnv: newBriefingEnv(t), world: newE2EWorld(t), logs: &bytes.Buffer{}}
	e.engine.Lead, e.engine.PerWord = 0.3, 0.02
	u := e.world.URL
	cfg := &briefing.Config{Enabled: true, Timezone: "Australia/Sydney",
		Profile: briefing.Profile{About: "I coach the under-12s soccer team.", Name: "Sam"},
		Writer:  briefing.WriterConfig{Kind: "template"},
		Sections: []briefing.SectionConfig{
			{ID: "weather", Kind: briefing.KindWeather, Enabled: true, Title: "The weather", Place: "Newcastle"},
			{ID: "calendar", Kind: briefing.KindCalendar, Enabled: true, Title: "Your day", Calendars: []string{u + "/private/cal.ics"}},
			{ID: "news", Kind: briefing.KindNews, Enabled: true, Title: "Headlines", URL: u + "/news.rss", Mode: briefing.ModeHeadlines},
			{ID: "broken", Kind: briefing.KindNews, Enabled: true, Title: "Broken feed", URL: u + "/broken.rss"},
			{ID: "instapaper", Kind: briefing.KindInstapaper, Enabled: true, Title: "Reading list", URL: u + "/instapaper.rss"},
			{ID: "home", Kind: briefing.KindURL, Enabled: true, Title: "Home", URL: u + "/api/home.json?token=s3cret",
				Fields: []briefing.FieldConfig{{Label: "Backup", Path: "backup.state"}, {Label: "Solar kilowatt hours", Path: "solar.today_kwh"}}},
			{ID: "printer", Kind: briefing.KindCommand, Enabled: true, Title: "Printer", Shell: true, Command: []string{"echo 'Printer toner is low'"}},
			{ID: "new-on-card", Kind: briefing.KindNewOnCard, Enabled: true, Title: "New on the card"},
		}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := briefing.Load()
	if err != nil {
		t.Fatal(err)
	}
	e.cfg = loaded
	e.sections = []string{"The weather", "Your day", "Bridge reopens after repairs", "Library hours change", "Reading list", "Home", "Printer", "New on the card"}
	return e
}

// sync is a sync at a Sydney time, with the fakes and a log to read.
func (e *e2e) sync(at time.Time) *Result {
	e.t.Helper()
	e.now = at
	e.logs.Reset()
	d := e.deps()
	d.Log = slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	d.Now = func() time.Time { return e.now }
	d.Briefing = e.cfg
	d.BriefingEnv = func() *briefing.Env {
		return &briefing.Env{HTTP: e.world.Client(), URLs: briefing.BaseURLs{Geocoding: e.world.URL, Forecast: e.world.URL}}
	}
	d.BriefingVoices = func() []voice.Engine { return []voice.Engine{e.engine, &voice.Fake{ID: voice.Piper}, e.fb} }
	d.BriefingReady = e.ready
	e.engine.Said = nil
	s, err := Open(context.Background(), e.card, e.srv.Client(), d, false)
	if err != nil {
		e.t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// logged says a log line has all of parts.
func (e *e2e) logged(parts ...string) bool {
	for l := range strings.Lines(e.logs.String()) {
		if !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(l, p) }) {
			return true
		}
	}
	return false
}

type e2eChapter struct {
	start time.Duration
	title string
}

func (e *e2e) chapters(p string) []e2eChapter {
	e.t.Helper()
	var out []e2eChapter
	for l := range strings.Lines(e.read(p)) {
		ms, title, ok := strings.Cut(strings.TrimSuffix(l, "\n"), "\t")
		n, err := strconv.Atoi(ms)
		if !ok || err != nil {
			e.t.Fatalf("chapters line %q", l)
		}
		out = append(out, e2eChapter{time.Duration(n) * time.Millisecond, title})
	}
	return out
}

// spoken is how long the fake engine's text lasts in the episode: the
// tone, and the silence kept at each end (voice.Render trims the rest).
func (e *e2e) spoken(text string) time.Duration {
	words := len(strings.Fields(text))
	tone := time.Duration(float64(words) * e.engine.PerWord * float64(time.Second))
	return tone + 300*time.Millisecond
}

func TestBriefingEndToEnd(t *testing.T) {
	e := newE2E(t)

	// --- a sync at 06:30 covers today (before the 18:00 cutoff) ---
	e.sync(time.Date(2026, 12, 17, 6, 30, 0, 0, e2eZone))
	dir := "Podcasts/Daily Briefing"
	day1 := dir + "/2026-12-17 Daily Briefing"
	st := e.state().Briefing
	if st == nil || st.Path != day1+".mp3" || st.Covers != "2026-12-17" || st.Engine != voice.Kokoro {
		t.Fatalf("state.json: %+v\n%s", st, e.logs)
	}
	if st.Chapters != day1+".chapters" || st.Notes != day1+".txt" || st.Cover != dir+"/cover.jpg" {
		t.Fatalf("state.json: %+v", st)
	}
	for _, p := range []string{st.Path, st.Chapters, st.Notes, st.Cover} {
		if fi, err := os.Stat(e.card + "/" + p); err != nil || fi.Size() == 0 {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if fi, _ := os.Stat(e.card + "/" + st.Path); fi.Size() != st.Size {
		t.Errorf("state.json size %d, file %d", st.Size, fi.Size())
	}
	if got := e.world.days(); len(got) != 1 || got[0] != "2026-12-17" {
		t.Errorf("forecast asked for %q", got)
	}

	// every source said something: the facts reached the speech
	said := strings.Join(e.engine.Said, "\n")
	for _, want := range []string{"Newcastle", "Dentist", "Bridge reopens", "sourdough", "finished", "toner", "First by Alpha"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q not said in\n%s", want, said)
		}
	}
	// tomorrow's event isn't today's
	if strings.Contains(said, "Soccer training") {
		t.Errorf("tomorrow's event said today:\n%s", said)
	}

	// a chapter for each part said, in order, at its offset in the audio
	chs := e.chapters(st.Chapters)
	if len(chs) != len(e.engine.Said) {
		t.Fatalf("%d chapters for %d parts said: %+v", len(chs), len(e.engine.Said), chs)
	}
	var at time.Duration
	for i, c := range chs {
		if d := c.start - at; d < -40*time.Millisecond || d > 40*time.Millisecond {
			t.Errorf("chapter %d %q at %v, want about %v", i, c.title, c.start, at)
		}
		at += e.spoken(e.engine.Said[i]) + voice.Pause
	}
	var titles []string
	for _, c := range chs {
		titles = append(titles, c.title)
	}
	for _, s := range e.sections {
		if !slices.Contains(titles, s) {
			t.Errorf("no chapter %q in %q", s, titles)
		}
	}
	if slices.Contains(titles, "Broken feed") || slices.Contains(titles, "Headlines") {
		t.Errorf("the failed feed, or the news section, has a chapter: %q", titles)
	}

	// the stories sidecar: each news story's chapter
	var stories []BriefingStory
	if err := json.Unmarshal([]byte(e.read(StoriesPath(st.Path))), &stories); err != nil || len(stories) != 2 {
		t.Fatalf("stories %v %+v", err, stories)
	}
	for i, s := range stories {
		if titles[s.Chapter] != s.Title || s.Section != "news" || s.Feed != e.world.URL+"/news.rss" || s.Source != "Hunter News" || (i == 0) != (len(s.Categories) == 1) {
			t.Errorf("story %d %+v, chapters %q", i, s, titles)
		}
	}

	// the notes: the show, the day, and the script's notes (the links)
	notes := e.read(st.Notes)
	if !strings.HasPrefix(notes, "Daily Briefing\n2026-12-17 · ") || !strings.Contains(notes, e.world.URL+"/a/bridge") {
		t.Errorf("notes:\n%s", notes)
	}

	// a failing source is left out, and says so in the log
	if !e.logged("briefing: written", "left_out=1") || !e.logged("WARN", "broken") {
		t.Errorf("the failing feed isn't a warning:\n%s", e.logs)
	}

	// --- settings.json: the briefing travels, without its private links
	// or the command (as the CLI and agent merge them, cmd/quaver) ---
	if _, err := (&cardsettings.Store{}).Merge(e.card); err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile(cardsettings.Path(e.card))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Newcastle"`, `/news.rss`, `"Headlines"`, `"Home"`, `"backup.state"`, `I coach the under-12s`} {
		if !bytes.Contains(doc, []byte(want)) {
			t.Errorf("settings.json hasn't %s:\n%s", want, doc)
		}
	}
	for _, never := range []string{"cal.ics", "instapaper.rss", "s3cret", "toner", `"printer"`, "echo"} {
		if bytes.Contains(doc, []byte(never)) {
			t.Errorf("settings.json has %s:\n%s", never, doc)
		}
	}

	// --- a sync at 18:30 covers tomorrow, and replaces today's ---
	e.sync(time.Date(2026, 12, 17, 18, 30, 0, 0, e2eZone))
	day2 := dir + "/2026-12-18 Daily Briefing"
	st2 := e.state().Briefing
	if st2 == nil || st2.Path != day2+".mp3" || st2.Covers != "2026-12-18" || st2.Chapters != day2+".chapters" || st2.Notes != day2+".txt" {
		t.Fatalf("state.json: %+v\n%s", st2, e.logs)
	}
	for _, p := range []string{st.Path, st.Chapters, st.Notes, StoriesPath(st.Path)} {
		if e.exists(p) {
			t.Errorf("yesterday's %s is still on the card", p)
		}
	}
	for _, p := range []string{st2.Path, st2.Chapters, st2.Notes, st2.Cover} {
		if !e.exists(p) {
			t.Errorf("no %s", p)
		}
	}
	if got := e.world.days(); len(got) != 2 || got[1] != "2026-12-18" {
		t.Errorf("forecast asked for %q", got)
	}
	said = strings.Join(e.engine.Said, "\n")
	if !strings.Contains(said, "Soccer training") || strings.Contains(said, "Dentist") {
		t.Errorf("not tomorrow's calendar:\n%s", said)
	}
	// BSA-T06: the feed hasn't changed, and its stories were told today:
	// not again, so no stories and no sidecar
	if strings.Contains(said, "Bridge reopens") || strings.Contains(said, "Library hours") || e.exists(StoriesPath(st2.Path)) {
		t.Errorf("yesterday's stories told again:\n%s", said)
	}
	if !strings.HasPrefix(e.read(st2.Notes), "Daily Briefing\n2026-12-18 · ") {
		t.Errorf("notes:\n%s", e.read(st2.Notes))
	}
	if eps, _ := os.ReadDir(e.card + "/" + dir); len(eps) != 4 { // the mp3, chapters, notes and cover
		var names []string
		for _, f := range eps {
			names = append(names, f.Name())
		}
		t.Errorf("%s: %q", dir, names)
	}
}

// A writer that fails, or a voice that isn't there, never stops the sync:
// the template writer stands in, then the system voice. A voice that fails
// mid-way leaves the card's briefing as it was, and the sync carries on.
func TestBriefingEndToEndDegrades(t *testing.T) {
	e := newE2E(t)
	e.cfg.Writer = briefing.WriterConfig{Kind: "ai", Settings: briefing.Settings{"provider": "local", "url": "http://127.0.0.1:1", "timeout": "2s"}}
	e.engine.NotReady = fmt.Errorf("kokoro isn't installed")
	r := e.sync(time.Date(2026, 12, 17, 6, 30, 0, 0, e2eZone))
	if r.Failed != 0 {
		t.Fatalf("%+v", r)
	}
	// without the AI writer in this build (DB-T02 not merged) or with it
	// and no Ollama: the template's script either way
	if !e.logged("template writer stands in") && !e.logged("briefing: written", "writer=\"template (the AI writer failed") {
		t.Errorf("no template writer:\n%s", e.logs)
	}
	st := e.state().Briefing
	if st == nil || !e.exists(st.Path) || st.Engine != e.fb.Name() || len(e.fb.Said) == 0 {
		t.Fatalf("not spoken by the system voice: %+v\n%s", st, e.logs)
	}

	// the next day's voice fails while speaking: no new briefing, the
	// sync done, yesterday's left as it was
	e.engine.NotReady, e.engine.Err = nil, fmt.Errorf("kokoro crashed")
	r = e.sync(time.Date(2026, 12, 18, 6, 30, 0, 0, e2eZone))
	if r.Failed != 0 || !e.logged("WARN", "briefing: not made; the sync carries on", "kokoro crashed") {
		t.Fatalf("%+v\n%s", r, e.logs)
	}
	if b := e.state().Briefing; b == nil || b.Path != st.Path || !e.exists(st.Path) {
		t.Errorf("%+v", b)
	}

	// turned off: the sync is as before, and the card's briefing stays
	// until a briefing replaces it
	e.engine.Err = nil
	e.cfg.Enabled = false
	e.sync(time.Date(2026, 12, 19, 6, 30, 0, 0, e2eZone))
	if b := e.state().Briefing; b == nil || b.Path != st.Path || !e.exists(path.Clean(st.Path)) || len(e.engine.Said) != 0 {
		t.Errorf("%+v", b)
	}
}

// A briefing made outside a sync (sync.MakeBriefing, what DB-T07's schedule
// runs) puts the same files on the card and replaces the one before.
func TestBriefingEndToEndOutsideASync(t *testing.T) {
	e := newE2E(t)
	e.sync(time.Date(2026, 12, 17, 6, 30, 0, 0, e2eZone))
	old := e.state().Briefing

	at := time.Date(2026, 12, 18, 5, 30, 0, 0, e2eZone)
	d := e.deps()
	d.Log = slog.New(slog.NewTextHandler(e.logs, nil))
	d.Now = func() time.Time { return at }
	d.BriefingVoices = func() []voice.Engine { return []voice.Engine{e.engine, e.fb} }
	env := &briefing.Env{HTTP: e.world.Client(), URLs: briefing.BaseURLs{Geocoding: e.world.URL, Forecast: e.world.URL}}
	e.engine.Said = nil
	if err := MakeBriefing(context.Background(), e.card, e.cfg, d, env, false); err != nil {
		t.Fatalf("%v\n%s", err, e.logs)
	}
	st := e.state().Briefing
	if st == nil || st.Covers != "2026-12-18" || e.exists(old.Path) || !e.exists(st.Path) || !e.exists(st.Chapters) || !e.exists(st.Notes) {
		t.Fatalf("%+v\n%s", st, e.logs)
	}
	// nothing new on the card outside a sync: that section is left out
	if said := strings.Join(e.engine.Said, "\n"); !strings.Contains(said, "Soccer training") || strings.Contains(said, "First by Alpha") {
		t.Errorf("said %q", e.engine.Said)
	}
}

// TestBriefingSimCard keeps a card with a briefing for the simulator's
// checks (docs/quaver/TESTING.md): QUAVER_E2E_CARD=<a new folder>. Each
// word is half a second of tone, so the chapters are long enough to skip.
func TestBriefingSimCard(t *testing.T) {
	out := os.Getenv("QUAVER_E2E_CARD")
	if out == "" {
		t.Skip("set QUAVER_E2E_CARD to a new folder to keep a card for the simulator (docs/quaver/TESTING.md)")
	}
	e := newE2E(t)
	e.engine.PerWord = 0.5
	e.sync(time.Date(2026, 12, 17, 6, 30, 0, 0, e2eZone))
	if err := os.CopyFS(out, os.DirFS(e.card)); err != nil {
		t.Fatal(err)
	}
	t.Logf("the card is in %s", out)
}

// DB-T07 (#127): the scheduler makes the briefing at its time, keeps it
// in briefing/ready/ and delivers it to a held card or at the next sync
// that day (Deps.BriefingReady). Add its checks here when it's merged.
// DB-T07: the scheduled briefing, through the real Prepare and Deliver,
// with only the speech engine and the mount commands faked.
//   - The card held overnight: the evening sync unmounts it, not ejected
//     (a Held USB status block); at 05:30 the scheduler mounts it again,
//     puts the next day's briefing on it and ejects it.
//   - No card at 05:30: it's made anyway, and a sync later that day
//     delivers it rather than speaking another.
func TestBriefingEndToEndScheduled(t *testing.T) {
	e := newE2E(t)
	e.dev.EjectWhenDone = true
	e.save()
	if err := os.WriteFile(usbstatus.Path(e.card), make([]byte, usbstatus.FileSize), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.cfg.SetSchedule(briefing.Schedule{At: "05:30"}); err != nil {
		t.Fatal(err)
	}
	engines := briefingEngines
	briefingEngines = func() []voice.Engine { return []voice.Engine{e.engine, e.fb} }
	prepareNow = func() time.Time { return e.now }
	t.Cleanup(func() { briefingEngines, prepareNow = engines, time.Now })
	var unmounted, ejected, mounted []string
	sch := &briefing.Scheduler{
		Load: func() (*briefing.Config, error) { return e.cfg, nil },
		Env: func() *briefing.Env {
			return &briefing.Env{HTTP: e.world.Client(), URLs: briefing.BaseURLs{Geocoding: e.world.URL, Forecast: e.world.URL}}
		},
		Now:        func() time.Time { return e.now },
		Dir:        t.TempDir(),
		Log:        slog.New(slog.NewTextHandler(e.logs, nil)),
		Eject:      func(m string) error { ejected = append(ejected, m); return nil },
		MountAgain: func(dev string) (string, error) { mounted = append(mounted, dev); return e.card, nil },
		Unmount:    func(m string) (string, error) { unmounted = append(unmounted, m); return "/dev/sdb1", nil },
	}
	sync := func(at time.Time) {
		t.Helper()
		e.now = at
		d := e.deps()
		d.Log = slog.New(slog.NewTextHandler(e.logs, nil))
		d.Now = func() time.Time { return e.now }
		d.Briefing = e.cfg
		d.BriefingEnv = sch.Env
		d.BriefingVoices = briefingEngines
		d.BriefingSchedule, d.BriefingReady = sch, sch.ReadyFor
		d.Eject = func(m string) error { ejected = append(ejected, m); return nil }
		d.Unmount = sch.Unmount
		s, err := Open(context.Background(), e.card, e.srv.Client(), d, false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.Prepare(context.Background()); err != nil {
			t.Fatal(err)
		}
		r, err := s.Execute(context.Background())
		s.Finish(false, r, err)
		if err != nil {
			t.Fatalf("%v\n%s", err, e.logs)
		}
	}
	tick := func(at time.Time) {
		e.now = at
		sch.Tick(context.Background(), nil)
	}

	// the evening: synced, then held for the morning
	sync(time.Date(2026, 12, 17, 21, 0, 0, 0, e2eZone))
	if len(unmounted) != 1 || len(ejected) != 0 {
		t.Fatalf("unmounted %v, ejected %v\n%s", unmounted, ejected, e.logs)
	}
	b, _, _, err := usbstatus.Read(usbstatus.Path(e.card))
	if err != nil || b.State != usbstatus.Held || !strings.HasPrefix(b.Message, "Briefing at 05:30. ") {
		t.Fatal(b, err)
	}
	evening := e.state().Briefing // the next day's already (after 18:00)

	// 05:30: mounted again, the briefing made and delivered, ejected
	e.engine.Said = nil
	tick(time.Date(2026, 12, 18, 5, 29, 0, 0, e2eZone))
	if len(mounted) != 0 {
		t.Fatal("mounted early")
	}
	tick(time.Date(2026, 12, 18, 5, 30, 0, 0, e2eZone))
	st := e.state().Briefing
	if len(mounted) != 1 || len(ejected) != 1 || st == nil || st.Covers != "2026-12-18" || !e.exists(st.Path) || !e.exists(st.Chapters) {
		t.Fatalf("mounted %v, ejected %v, %+v\n%s", mounted, ejected, st, e.logs)
	}
	if evening != nil && st.Made.Equal(evening.Made) {
		t.Fatal("not the morning's")
	}
	if said := strings.Join(e.engine.Said, "\n"); !strings.Contains(said, "Soccer training") {
		t.Errorf("said %q", e.engine.Said) // the 18th's calendar
	}
	if b, _, _, _ := usbstatus.Read(usbstatus.Path(e.card)); b.State != usbstatus.Done {
		t.Fatal(b)
	}

	// the next morning, no card: made at 05:30, delivered at the 07:00 sync, not spoken again
	tick(time.Date(2026, 12, 19, 5, 30, 0, 0, e2eZone))
	if len(mounted) != 1 || e.state().Briefing.Covers != "2026-12-18" {
		t.Fatal("delivered without a card")
	}
	e.engine.Said = nil
	sync(time.Date(2026, 12, 19, 7, 0, 0, 0, e2eZone))
	if st := e.state().Briefing; st == nil || st.Covers != "2026-12-19" || !e.exists(st.Path) || len(e.engine.Said) != 0 {
		t.Fatalf("%+v, said %q\n%s", st, e.engine.Said, e.logs)
	}
}
