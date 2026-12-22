// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"quaver/internal/briefing"
)

// fakeProvider replies from a queue: briefing replies for the main prompt,
// summaries for article calls.
type fakeProvider struct {
	mu        sync.Mutex
	replies   []string
	summaries []string
	requests  []Request
	block     bool // wait for the context instead
	err       error
}

func (p *fakeProvider) Name() string { return "fake" }
func (p *fakeProvider) Cloud() bool  { return false }

func (p *fakeProvider) Generate(ctx context.Context, r Request) (Result, error) {
	p.mu.Lock()
	p.requests = append(p.requests, r)
	p.mu.Unlock()
	if p.block {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}
	if p.err != nil {
		return Result{}, p.err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	q := &p.replies
	if r.System == summarySystem {
		q = &p.summaries
	}
	if len(*q) == 0 {
		return Result{}, errors.New("fake: no reply queued")
	}
	t := (*q)[0]
	if len(*q) > 1 {
		*q = (*q)[1:]
	}
	return Result{Text: t}, nil
}

// main is the briefing requests, without the article summaries.
func (p *fakeProvider) main() []Request {
	var out []Request
	for _, r := range p.requests {
		if r.System != summarySystem {
			out = append(out, r)
		}
	}
	return out
}

func script(kv ...string) string {
	var r reply
	for i := 0; i+1 < len(kv); i += 2 {
		r.Sections = append(r.Sections, struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}{kv[i], kv[i+1]})
	}
	b, _ := json.Marshal(r)
	return string(b)
}

func testFacts() (briefing.Facts, briefing.Profile) {
	loc, _ := time.LoadLocation("Australia/Sydney")
	covers := time.Date(2026, 12, 18, 0, 0, 0, 0, loc)
	at := func(h, m int) time.Time { return time.Date(2026, 12, 18, h, m, 0, 0, loc) }
	f := briefing.Facts{
		Generated: at(6, 0).Add(-12 * time.Hour),
		Covers:    covers,
		Location:  "Australia/Sydney",
		Place:     "Gosford",
		Sections: []briefing.Section{
			{ID: "weather", Kind: briefing.KindWeather, Title: "Weather", Items: []briefing.Item{
				{Text: "Showers, 24 to 15 degrees.", Fields: map[string]string{"summary": "showers", "max_c": "24.4", "min_c": "15", "rain_max_pct": "70", "wettest_hour": "15:00"}},
				{Text: "3 pm: showers, 70%.", Time: at(15, 0), Fields: map[string]string{"hour": "15:00", "temp_c": "22", "rain_pct": "70"}},
			}},
			{ID: "calendar", Kind: briefing.KindCalendar, Title: "Calendar", Items: []briefing.Item{
				{Text: "Soccer training, 16:00 to 17:30, Adcock Park.", Time: at(16, 0), End: at(17, 30), Fields: map[string]string{"title": "Soccer training", "start": "16:00", "end": "17:30", "location": "Adcock Park"}},
			}},
			{ID: "news", Kind: briefing.KindNews, Title: "News", Mode: briefing.ModeSummary, Items: []briefing.Item{
				{Text: "Reserve Bank holds rates", URL: "https://example.com/rba", Fields: map[string]string{"title": "Reserve Bank holds rates", "source": "ABC News"},
					Detail: "The Reserve Bank left the cash rate at 3.85 per cent on Tuesday, citing sticky services inflation. Governor Michele Bullock said cuts were not on the table."},
				{Text: "Rain closes the M1", URL: "https://example.com/m1", Fields: map[string]string{"title": "Rain closes the M1"},
					Detail: "Flooding closed two lanes of the M1 near Kariong overnight."},
			}},
		},
	}
	p := briefing.Profile{Name: "Jesse", About: "I'm a teacher. My daughter Ava plays soccer."}
	return f, p
}

func newTestWriter(p *fakeProvider, s Settings) *Writer {
	return &Writer{Settings: s, Provider: p, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

const goodWeather = "Showers today, top of 24, and a 70% chance of rain around 3 pm."
const goodCalendar = "Soccer training is 4 to 5:30 at Adcock Park, right after the rain, so pack Ava a jacket."
const goodM1 = "Flooding closed two lanes of the M1 near Kariong."

func TestWriteGood(t *testing.T) {
	f, p := testFacts()
	fp := &fakeProvider{
		summaries: []string{"The Reserve Bank kept the cash rate at 3.85 per cent."},
		replies: []string{script(
			"outro", "Have a good one.",
			"intro", "Morning, Jesse. Here's Thursday.",
			"calendar", goodCalendar,
			"weather", goodWeather,
			"bogus", "Not a section.",
			"news#1", goodM1,
			"news#7", "Not a story.",
			"news", "In the news.",
			"news#0", "The Reserve Bank kept the cash rate at 3.85 per cent.",
		)},
	}
	w := newTestWriter(fp, Settings{MaxArticles: 1})
	s, err := w.Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, sec := range s.Sections {
		ids = append(ids, sec.ID+"="+sec.Title)
	}
	if got := strings.Join(ids, ","); got != "intro=Introduction,weather=Weather,calendar=Calendar,news=News,news#0=Reserve Bank holds rates,news#1=Rain closes the M1,outro=That's all" {
		t.Errorf("sections %s", got)
	}
	if s.Writer != "ai:fake" {
		t.Errorf("writer %q", s.Writer)
	}
	if !strings.Contains(s.Notes, "https://example.com/rba") {
		t.Errorf("notes lack the link:\n%s", s.Notes)
	}
	// One summary (MaxArticles 1), then the briefing.
	if len(fp.requests) != 2 || fp.requests[0].System != summarySystem || fp.requests[1].Schema == nil {
		t.Fatalf("requests %d", len(fp.requests))
	}
	u := fp.requests[1].User
	for _, want := range []string{"Adcock Park", "kept the cash rate", "about_me", "Friday 18 December", `"id": "news#1"`} {
		if !strings.Contains(u, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if !strings.Contains(fp.requests[1].System, `"<section id>#<n>"`) {
		t.Error("the system prompt doesn't give the story ids")
	}
	if strings.Contains(u, "https://") {
		t.Error("the prompt shouldn't carry URLs")
	}
}

func TestWriteRetriesThenPasses(t *testing.T) {
	f, p := testFacts()
	fp := &fakeProvider{replies: []string{
		script("weather", "A top of 27 degrees and rain at 2 pm."),
		script("weather", goodWeather),
	}}
	s, err := newTestWriter(fp, Settings{}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 2 {
		t.Fatalf("%d requests", len(fp.main()))
	}
	retry := fp.main()[1].User
	if !strings.Contains(retry, `temperature "27 degrees"`) || !strings.Contains(retry, `time "2 pm"`) {
		t.Errorf("the retry doesn't list the problems:\n%s", retry[strings.Index(retry, "Your briefing had"):])
	}
	if s.Sections[0].Text != goodWeather {
		t.Errorf("got %q", s.Sections[0].Text)
	}
}

func TestWriteFallsBackPerSection(t *testing.T) {
	f, p := testFacts()
	bad := script("weather", goodWeather, "calendar", "Soccer with Coach Dave at 6 pm.")
	fp := &fakeProvider{replies: []string{bad, bad}}
	s, err := newTestWriter(fp, Settings{}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	// weather the AI's; calendar (wrong twice) and news (left out: its
	// lead-in and stories) the template's
	if len(s.Sections) != 5 || s.Sections[0].Text != goodWeather {
		t.Fatalf("sections %+v", s.Sections)
	}
	tmpl, _ := briefing.TemplateWriter{}.Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	for i, id := range []string{"calendar", "news", "news#0", "news#1"} {
		want, _ := find(tmpl, id)
		if got := s.Sections[i+1]; got.ID != id || got.Text != want.Text || got.Title != want.Title {
			t.Errorf("%s %+v, want the template's %+v", id, got, want)
		}
	}
}

// A model that answers with the introduction only (gemma3:4b with the
// schema, in the benchmark) is asked again for the missing sections; still
// missing, the template says them, in their places.
func TestWriteMissingSections(t *testing.T) {
	f, p := testFacts()
	introOnly := script(briefing.IntroID, "Here's your briefing.")
	fp := &fakeProvider{replies: []string{introOnly, introOnly}}
	s, err := newTestWriter(fp, Settings{}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 2 || !strings.Contains(fp.main()[1].User, "These sections are missing") ||
		!strings.Contains(fp.main()[1].User, "- calendar\n") || !strings.Contains(fp.main()[1].User, "- news#1\n") {
		t.Fatalf("%d requests; retry:\n%s", len(fp.main()), fp.main()[len(fp.main())-1].User)
	}
	var ids []string
	for _, sec := range s.Sections {
		ids = append(ids, sec.ID)
	}
	if strings.Join(ids, " ") != briefing.IntroID+" weather calendar news news#0 news#1" || s.Sections[0].Text != "Here's your briefing." {
		t.Fatalf("%q %+v", ids, s.Sections)
	}
}

func TestWriteBadJSONTwice(t *testing.T) {
	f, p := testFacts()
	fp := &fakeProvider{replies: []string{"Sure! Here's your briefing:"}}
	_, err := newTestWriter(fp, Settings{}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err == nil || !strings.Contains(err.Error(), "isn't the JSON") || len(fp.main()) != 2 {
		t.Fatalf("err %v after %d requests", err, len(fp.main()))
	}
}

func TestWriteLengthCap(t *testing.T) {
	f, p := testFacts()
	long := strings.Repeat("Showers today. ", 40)
	fp := &fakeProvider{replies: []string{script("intro", "Morning.", "weather", long)}}
	s, err := newTestWriter(fp, Settings{MaxWords: 25}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	if n := countWords(s.Sections); n > 25 || n < 20 {
		t.Errorf("%d words", n)
	}
	if !strings.Contains(fp.main()[1].User, "the limit is 25") {
		t.Error("the retry didn't ask for a shorter script")
	}
	if last := s.Sections[len(s.Sections)-1].Text; !strings.HasSuffix(last, ".") {
		t.Errorf("cut mid-sentence: %q", last)
	}
}

func TestWriteTimeout(t *testing.T) {
	f, p := testFacts()
	fp := &fakeProvider{block: true}
	start := time.Now()
	_, err := newTestWriter(fp, Settings{Timeout: "50ms"}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("the timeout didn't stop it")
	}
}

func TestSummaryCapAndCheck(t *testing.T) {
	f, p := testFacts()
	fp := &fakeProvider{
		// The first summary invents a number; the second is fine.
		summaries: []string{"Rates held at 5 per cent.", "Flooding closed two lanes of the M1 near Kariong."},
		replies:   []string{script("weather", goodWeather)},
	}
	w := newTestWriter(fp, Settings{MaxArticles: 5})
	sums, err := w.summarise(context.Background(), fp, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sums["news"][0]; ok {
		t.Error("a summary that failed the check was kept")
	}
	if sums["news"][1] == "" {
		t.Error("the good summary was dropped")
	}
	fp.requests = nil
	w.Settings.MaxArticles = 1
	w.summarise(context.Background(), fp, f)
	if len(fp.requests) != 1 {
		t.Errorf("max_articles 1 made %d calls", len(fp.requests))
	}
	_ = p
}

// Without Ollama, the briefing is the template's, with the reason.
func TestWriterForFallsBackWithoutOllama(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + l.Addr().String()
	l.Close()
	cfg := &briefing.Config{Writer: briefing.WriterConfig{Kind: "ai", Settings: briefing.Settings{"url": url}}}
	w, err := briefing.WriterFor(cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	f, p := testFacts()
	s, err := w.Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s.Writer, "template") || !strings.Contains(s.Writer, "isn't running") {
		t.Errorf("writer %q", s.Writer)
	}
}

func TestCloudNeedsConsent(t *testing.T) {
	s := Settings{Provider: ProviderAnthropic}
	if _, err := s.NewProvider(nil); !errors.Is(err, ErrUnavailable) {
		t.Errorf("no consent: %v", err)
	}
	s.CloudConsent = true
	if p, err := s.NewProvider(nil); err != nil || !p.Cloud() {
		t.Errorf("consent: %v", err)
	}
	local := Settings{Provider: ProviderOpenAI, URL: "http://localhost:1234/v1"}
	if _, err := local.NewProvider(nil); err != nil {
		t.Errorf("a local openai-compatible server needs no consent: %v", err)
	}
	if _, err := Load(briefing.WriterConfig{Settings: briefing.Settings{"provider": "gemini"}}); err == nil {
		t.Error("an unknown provider loaded")
	}
}

// TestWriteAdvice: each section in the prompt carries its own advice
// (BSA-T01, BSA-T10), without the hours it came from or the weather's
// hourly items, and the advice's numbers pass the fact check though no
// item states them.
func TestWriteAdvice(t *testing.T) {
	f, p := testFacts()
	loc, _ := time.LoadLocation(f.Location)
	for h, temp := range map[int]string{7: "13", 12: "20", 15: "22", 18: "19"} {
		rain := "10"
		if h >= 15 {
			rain = "70"
		}
		f.Sections[0].Hours = append(f.Sections[0].Hours, briefing.Item{Time: time.Date(2026, 12, 18, h, 0, 0, 0, loc),
			Fields: map[string]string{"hour": fmt.Sprintf("%02d:00", h), "temp_c": temp, "rain_pct": rain, "uv": "3"}})
	}
	sort.Slice(f.Sections[0].Hours, func(i, j int) bool { return f.Sections[0].Hours[i].Time.Before(f.Sections[0].Hours[j].Time) })
	weather := "Showers from 3 pm, 70% chance. It's 13 degrees at 7 am, so take a jacket."
	fp := &fakeProvider{summaries: []string{"The Reserve Bank kept the cash rate at 3.85 per cent."},
		replies: []string{script("weather", weather, "calendar", goodCalendar, "news#0", "The Reserve Bank kept the cash rate at 3.85 per cent.", "news#1", goodM1)}}
	w := newTestWriter(fp, Settings{MaxArticles: 1})
	s, err := w.Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 1 {
		t.Fatalf("asked %d times; the advice's numbers should pass the check:\n%s", len(fp.main()), fp.main()[len(fp.main())-1].User)
	}
	if sec, _ := find(s, "weather"); sec.Text != weather {
		t.Errorf("weather %q", sec.Text)
	}
	// each section's advice in it (BSA-T10)
	var in struct {
		Sections []promptSection `json:"sections"`
	}
	u := fp.main()[0].User
	if err := json.NewDecoder(strings.NewReader(u[strings.Index(u, "{"):])).Decode(&in); err != nil {
		t.Fatal(err)
	}
	adv := map[string][]string{}
	for _, sec := range in.Sections {
		adv[sec.ID] = sec.Advice
		if sec.ID == "weather" && len(sec.Items) != 1 {
			t.Errorf("the weather's hourly items went to the model: %+v", sec.Items)
		}
	}
	want := map[string][]string{
		"weather":  {"Rain is likely from 3pm, 70% chance, for the rest of the day.", "Take a jacket: it's 13 degrees at 7am."},
		"calendar": {"You're free until 4pm, when Soccer training starts.", "Soccer training at 4pm: 70% chance of rain, so take an umbrella."},
		"news":     nil,
	}
	if !reflect.DeepEqual(adv, want) {
		t.Errorf("advice %q, want %q", adv, want)
	}
	if strings.Contains(u, `"hours"`) || strings.Contains(u, `"advice": [`) && strings.Contains(u, `"section": "weather"`) {
		t.Error("the prompt shouldn't carry the hours, or a list of advice beside the sections")
	}
	for _, rule := range []string{"Say every piece of a section's advice in that section", "Don't invent other advice",
		"Don't read the weather out hour by hour", "say each event by its title"} {
		if !strings.Contains(fp.main()[0].System, rule) {
			t.Errorf("the system prompt lacks %q", rule)
		}
	}
}

// TestFactTextsAdvice: advice text and fields are facts.
func TestFactTextsAdvice(t *testing.T) {
	f, p := testFacts()
	adv := []briefing.Advice{{Section: "weather", Text: "When you leave at 7:45am it'll be 13 degrees.", Fields: map[string]string{"leaves_at": "07:45", "temp_c": "13"}}}
	src := NewSources(factTexts(f, p, adv, nil), p.About)
	if probs := src.Check("weather", "It's 13 degrees when you leave at 7:45."); len(probs) > 0 {
		t.Errorf("advice numbers rejected: %v", probs)
	}
	src = NewSources(factTexts(f, p, nil, nil), p.About)
	if probs := src.Check("weather", "It's 13 degrees when you leave at 7:45."); len(probs) == 0 {
		t.Error("without the advice, 13 degrees should fail")
	}
}

// BSA-T03: a story the model gets wrong twice is the template's; the
// section's other stories and its lead-in stay the model's.
func TestWriteStoryFallsBack(t *testing.T) {
	f, p := testFacts()
	reply := script("weather", goodWeather, "calendar", goodCalendar,
		"news", "Two stories.",
		"news#0", "The Reserve Bank kept the cash rate at 3.85 per cent.",
		"news#1", "Flooding closed the M1 at Wyong.")
	fp := &fakeProvider{replies: []string{reply, reply}}
	s, err := newTestWriter(fp, Settings{}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 2 || !strings.Contains(fp.main()[1].User, `name "Wyong" isn't in the facts (in news#1)`) {
		t.Fatalf("%d requests", len(fp.main()))
	}
	tmpl, _ := briefing.TemplateWriter{}.Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	t1, _ := find(tmpl, "news#1")
	want := map[string]string{"news": "Two stories.", "news#0": "The Reserve Bank kept the cash rate at 3.85 per cent.", "news#1": t1.Text}
	got := map[string]string{}
	for _, sec := range s.Sections {
		got[sec.ID] = sec.Text
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %q, want %q", id, got[id], w)
		}
	}
	if !strings.Contains(s.Notes, "\nRain closes the M1\n"+t1.Text+"\n- Rain closes the M1 https://example.com/m1\n") {
		t.Errorf("notes:\n%s", s.Notes)
	}
}

// The reply's stories: in the facts' order, known ones only, titled by
// headline; a lead-in too long to be one is dropped (the model wrote the
// section in one), so its stories are missing.
func TestParseReplyStories(t *testing.T) {
	f, _ := testFacts()
	f.Sections[2].Items[1].Fields["title"] = "Rain closes the M1 between Kariong and Somersby for the third time this month after the storm"
	secs, err := parseReply(script("news#1", "B.", "news#2", "No such story.", "news", "A.", "news#0", "C.", "news#0", "Again."), f)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range secs {
		got = append(got, s.ID+"|"+s.Title+"|"+s.Text)
	}
	if want := "news|News|A. news#0|Reserve Bank holds rates|C. news#1|Rain closes the M1 between Kariong and Somersby for the…|B."; strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
	long := "The Reserve Bank kept the cash rate at 3.85 per cent, and flooding closed two lanes of the M1 near Kariong overnight, so allow time."
	secs, _ = parseReply(script("weather", goodWeather, "news", long), f)
	if len(secs) != 1 || secs[0].ID != "weather" {
		t.Errorf("a whole-section news entry was kept: %+v", secs)
	}
	if probs := missing(f, secs); len(probs) != 3 || probs[1].Section != "news#0" || probs[2].Section != "news#1" ||
		probs[2].String() != "the story news#1 is missing" {
		t.Errorf("missing %v", probs)
	}
}

// A section that lets the model choose (relevant_only, an instruction)
// may leave stories out, but not all of them.
func TestMissingStoriesChosen(t *testing.T) {
	f, _ := testFacts()
	one := []briefing.ScriptSection{{ID: "weather"}, {ID: "calendar"}, {ID: "news#1"}}
	if probs := missing(f, one); len(probs) != 1 || probs[0].Section != "news#0" {
		t.Errorf("plain: %v", probs)
	}
	f.Sections[2].RelevantOnly = true
	if probs := missing(f, one); len(probs) != 0 {
		t.Errorf("relevant only: %v", probs)
	}
	if probs := missing(f, one[:2]); len(probs) != 2 {
		t.Errorf("relevant only, none said: %v", probs)
	}
	f.Sections[2].RelevantOnly = false
	f.Sections[2].Instruction = "skip anything about rates"
	if probs := missing(f, one); len(probs) != 0 {
		t.Errorf("instruction: %v", probs)
	}
}

// Two news sections of three stories: six story parts, each titled by its
// headline, in order.
func TestWriteSixStories(t *testing.T) {
	f, p := testFacts()
	f.Sections = f.Sections[:2]
	kv := []string{"weather", goodWeather, "calendar", goodCalendar}
	for _, id := range []string{"world", "local"} {
		sec := briefing.Section{ID: id, Kind: briefing.KindNews, Title: id, Mode: briefing.ModeHeadlines}
		for i := 0; i < 3; i++ {
			h := fmt.Sprintf("Headline %s %d", id, i)
			sec.Items = append(sec.Items, briefing.Item{Text: h, Fields: map[string]string{"title": h}})
			kv = append(kv, briefing.StoryID(id, i), h+".")
		}
		f.Sections = append(f.Sections, sec)
	}
	fp := &fakeProvider{replies: []string{script(kv...)}}
	s, err := newTestWriter(fp, Settings{}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, sec := range s.Sections {
		if _, _, ok := briefing.ParseStoryID(sec.ID); ok {
			got = append(got, sec.ID+"="+sec.Title)
		}
	}
	if want := "world#0=Headline world 0 world#1=Headline world 1 world#2=Headline world 2 local#0=Headline local 0 local#1=Headline local 1 local#2=Headline local 2"; strings.Join(got, " ") != want || len(fp.main()) != 1 {
		t.Errorf("%d requests: %s", len(fp.main()), strings.Join(got, " "))
	}
}

// BSA-T06: with news_all_new, the news stories don't count towards
// max_words and aren't cut; the rest still is.
func TestWriteAllNewUncapped(t *testing.T) {
	f, p := testFacts()
	f.Sections[2].Mode = briefing.ModeHeadlines
	long0 := "The Reserve Bank held the cash rate at 3.85 per cent on Tuesday, and Michele Bullock said cuts were not on the table."
	long1 := "Flooding closed two lanes of the M1 near Kariong overnight, so the M1 is slow."
	reply := script("intro", "Morning.", "weather", goodWeather, "calendar", goodCalendar, "news#0", long0, "news#1", long1)
	f.AllNew = true
	fp := &fakeProvider{replies: []string{reply}}
	s, err := newTestWriter(fp, Settings{MaxWords: 35}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, sec := range s.Sections {
		got[sec.ID] = sec.Text
	}
	// intro, weather and calendar are 1+13+19 words: under 35 without the stories
	if len(fp.main()) != 1 || got["news#0"] != long0 || got["news#1"] != long1 || got["calendar"] != goodCalendar {
		t.Fatalf("%d requests: %q", len(fp.main()), got)
	}
	u := fp.main()[0].User
	if !strings.Contains(u, "At most 35 words besides the news stories") || fp.main()[0].MaxTokens != 35*3+300+2*60*3 {
		t.Errorf("prompt: %.120s; tokens %d", u, fp.main()[0].MaxTokens)
	}

	// the cap's cut keeps every story, even after the cut
	secs := []briefing.ScriptSection{{ID: "intro", Text: "One. Two. Three."}, {ID: "news#0", Text: long0}, {ID: "weather", Text: "Four. Five."}, {ID: "news#1", Text: long1}}
	cut := capWords(secs, 2, uncapped(f))
	if len(cut) != 3 || cut[0].Text != "One. Two." || cut[1].ID != "news#0" || cut[2].ID != "news#1" {
		t.Errorf("cut %+v", cut)
	}

	// without it, the same reply is over the cap: asked again, then cut
	f.AllNew = false
	fp = &fakeProvider{replies: []string{reply}}
	s, _ = newTestWriter(fp, Settings{MaxWords: 35}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if len(fp.main()) != 2 || countWords(s.Sections) > 35 {
		t.Errorf("%d requests, %d words", len(fp.main()), countWords(s.Sections))
	}
}

// BSA-T06: a story's learned interest is a hint on its item in the prompt
// (listener_interest), never a field or a fact: said aloud, the fact check
// catches it as an unknown number.
func TestPromptInterest(t *testing.T) {
	f, p := testFacts()
	f.Sections[2].Items[0].Interest = 2
	f.Sections[2].Items[1].Interest = -1.64
	f.Sections[1].Items[0].Interest = 5 // not a story: no hint
	u := userPrompt(f, p, nil, f.Generated, 300, nil)
	if !regexp.MustCompile(`"id": "news#0",\s+"listener_interest": 2,`).MatchString(u) || !strings.Contains(u, `"listener_interest": -1.6,`) ||
		strings.Count(u, `"listener_interest"`) != 2 {
		t.Errorf("prompt:\n%s", u)
	}
	for _, s := range factTexts(f, p, nil, nil) {
		if s == "2" || s == "-1.6" {
			t.Errorf("the interest is a fact: %q", s)
		}
	}
	if !strings.Contains(systemPrompt, `"listener_interest"`) || !strings.Contains(systemPrompt, "never to be said") {
		t.Error("the system prompt doesn't explain listener_interest")
	}
	src := NewSources(factTexts(f, p, nil, nil), p.About)
	if probs := src.Check("news#1", "This one scores 1.64 with you."); len(probs) == 0 {
		t.Error("a spoken score passed the fact check")
	}
}
