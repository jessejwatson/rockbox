// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The template writer, from every kind of source, made the evening before.
func TestTemplateWriter(t *testing.T) {
	w := newWorld(t)
	w.ics["/cal.ics"] = testICS
	w.feeds["/news.xml"] = strings.ReplaceAll(rssFeed, "{{URL}}", w.URL)
	w.feeds["/ip.xml"] = strings.ReplaceAll(atomFeed, "{{URL}}", w.URL)
	w.pages["/a/bridge"] = article
	cfg := &Config{Timezone: "Australia/Sydney", Profile: Profile{Name: "Jesse"}, Sections: []SectionConfig{
		{ID: "weather", Kind: KindWeather, Enabled: true, Place: "Newcastle"},
		{ID: "calendar", Kind: KindCalendar, Enabled: true, Calendars: []string{w.URL + "/cal.ics"}},
		{ID: "news", Kind: KindNews, Enabled: true, URL: w.URL + "/news.xml", MaxItems: 2, Mode: ModeSummary, Title: "Local news"},
		{ID: "news-2", Kind: KindNews, Enabled: true, URL: w.URL + "/news.xml", MaxItems: 1, Mode: ModeHeadlines},
		{ID: "news-3", Kind: KindNews, Enabled: true, URL: w.URL + "/news.xml", MaxItems: 1, Mode: ModeOneSentence},
		{ID: "instapaper", Kind: KindInstapaper, Enabled: true, URL: w.URL + "/ip.xml"},
		{ID: "new-on-card", Kind: KindNewOnCard, Enabled: true},
	}}
	env := w.env()
	env.NewOnCard = NewOnCard{Episodes: []NewEpisode{{Show: "The Daily", Title: "Rates explained"}},
		Albums: []NewAlbum{{Artist: "Tame Impala", Album: "Currents", Songs: 13}}}
	now := time.Date(2026, 12, 17, 20, 15, 0, 0, syd)
	f, s, err := Make(context.Background(), cfg, env, TemplateWriter{}, now)
	if err != nil {
		t.Fatal(err)
	}
	// the news sections: a lead-in and a part per story (BSA-T03)
	if len(f.Warnings) != 0 || len(s.Sections) != len(cfg.Sections)+2+4 || s.Writer != "template" {
		t.Fatalf("%v %+v", f.Warnings, s)
	}
	byID := map[string]string{}
	for _, sec := range s.Sections {
		byID[sec.ID] = sec.Text
	}
	want := map[string]string{
		IntroID:   "Good evening, Jesse. Here's your briefing for tomorrow, Friday 18 December.",
		"weather": "Weather for tomorrow. In Newcastle: light rain, 15 to 26 degrees. Chance of rain up to 70% around 2pm. Wind up to 25 km/h. UV index up to 9. Rain is likely from 2pm, 70% chance, easing by 6pm.",
		"calendar": "Your day. You have 7 events tomorrow. All day: Conference. All day: Sam's birthday. 8am to 8:15am: Stand-up. " +
			"9:30am to 10am: Dentist, at Hunter St, Newcastle. 4pm to 5pm: Monthly review (moved). 5pm to 5:30pm: Every second day. 11pm to 11:30pm: London call. " +
			"Monthly review (moved) runs straight into Every second day at 5pm. " +
			"Monthly review (moved) at 4pm: 70% chance of rain and UV index 6, so take an umbrella and sunscreen. " +
			"Every second day at 5pm: 70% chance of rain, so take an umbrella.",
		"news": "Local news.",
		"news#0": "Bridge reopens after repairs. The Stockton bridge reopened on Thursday after three months of repairs costing $12 million. " +
			"Council said the new deck would last fifty years, and cyclists get a wider lane. Traffic was heavy in the morning but cleared by nine.",
		"news#1":      "Knights win the final. A sport story. Rugby league.",
		"news-2":      "Hunter News.",
		"news-2#0":    "Rates held at 3.6%.", // the bridge is news's (BSA-T06: one story, told once)
		"news-3":      "Hunter News.",
		"news-3#0":    "Beach & harbour clean-up. Volunteers cleared 2 tonnes of rubbish.",
		"instapaper":  "From your reading list. How to sleep better. Sleep matters.",
		"new-on-card": "New on your player. A new episode of The Daily: Rates explained. New music: Currents by Tame Impala.",
		OutroID:       "That's your briefing. Have a good Friday.",
	}
	for id, txt := range want {
		if byID[id] != txt {
			t.Errorf("%s:\n got %q\nwant %q", id, byID[id], txt)
		}
	}
	var order []string
	for _, sec := range s.Sections {
		order = append(order, sec.ID+"="+sec.Title)
	}
	if got := strings.Join(order, ","); !strings.Contains(got, ",news=Local news,news#0=Bridge reopens after repairs,news#1=Knights win the final,news-2=Hunter News,news-2#0=Rates held at 3.6%,news-3=") {
		t.Errorf("order %s", got)
	}
	if !strings.HasPrefix(s.Notes, "Briefing for Friday 18 December 2026\n") || !strings.Contains(s.Notes, "- Bridge reopens after repairs "+w.URL+"/a/bridge\n") ||
		strings.Contains(s.Notes, "midday:") {
		t.Fatal(s.Notes)
	}
	// made in the morning: today
	f, s, _ = Make(context.Background(), cfg, env, TemplateWriter{}, now.Add(-13*time.Hour))
	if s.Sections[0].Text != "Good morning, Jesse. Here's your briefing for today, Thursday 17 December." || !strings.HasPrefix(s.Sections[1].Text, "Weather for today.") ||
		s.Sections[len(s.Sections)-1].Text != "That's your briefing. Have a good Thursday." {
		t.Fatalf("%+v", s.Sections)
	}
}

// Empty sections are said as such.
func TestTemplateEmpty(t *testing.T) {
	f := Facts{Covers: covers, Location: "Australia/Sydney", Generated: covers.Add(-5 * time.Hour), Sections: []Section{
		{ID: "c", Kind: KindCalendar, Title: "Your day"}, {ID: "n", Kind: KindNewOnCard, Title: "New"}}}
	s, _ := TemplateWriter{}.Write(context.Background(), f, Profile{}, Options{})
	if s.Sections[0].Text != "Good evening. Here's your briefing for tomorrow, Friday 18 December." || s.Sections[1].Text != "Your day. Nothing in your calendar tomorrow." ||
		len(s.Sections) != 3 || s.Sections[2].ID != OutroID {
		t.Fatalf("%+v", s.Sections)
	}
}

type failingWriter struct{}

func (failingWriter) Write(context.Context, Facts, Profile, Options) (Script, error) {
	return Script{}, errors.New("model offline")
}

// The AI writer falls back to the template's.
func TestWriterFor(t *testing.T) {
	cfg := &Config{}
	if w, err := WriterFor(cfg, ""); err != nil || w != (TemplateWriter{}) {
		t.Fatal(w, err)
	}
	if _, err := WriterFor(cfg, "ai"); err == nil {
		t.Fatal("an AI writer without one")
	}
	NewAIWriter = func(WriterConfig) (Writer, error) { return failingWriter{}, nil }
	defer func() { NewAIWriter = nil }()
	cfg.Writer.Kind = "ai"
	w, err := WriterFor(cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := w.Write(context.Background(), Facts{Covers: covers, Generated: covers, Location: "Australia/Sydney"}, Profile{}, Options{})
	if err != nil || !strings.HasPrefix(s.Writer, "template (the AI writer failed: model offline)") || len(s.Sections) != 2 {
		t.Fatal(s, err)
	}
	if _, err := WriterFor(cfg, "gpt"); err == nil {
		t.Fatal("no error")
	}
}

// Run hands the briefing to the call's Produce before the package's.
func TestRunProduce(t *testing.T) {
	cfg := &Config{Sections: []SectionConfig{{ID: "n", Kind: KindNewOnCard, Enabled: true}}}
	var pkg, call int
	Produce = func(context.Context, string, Facts, Script, *Config, *slog.Logger) error { pkg++; return nil }
	defer func() { Produce = nil }()
	if err := Run(context.Background(), cfg, &Env{}, "/card", time.Now()); err != nil || pkg != 1 {
		t.Fatal(err, pkg)
	}
	env := &Env{Produce: func(_ context.Context, f Facts, s Script) error {
		call++
		if len(s.Sections) == 0 {
			return errors.New("no script")
		}
		return nil
	}}
	if err := Run(context.Background(), cfg, env, "/card", time.Now()); err != nil || call != 1 || pkg != 1 {
		t.Fatal(err, call, pkg)
	}
}

// BSA-T03's story ids and titles.
func TestStoryIDs(t *testing.T) {
	if id := StoryID("news-2", 3); id != "news-2#3" {
		t.Fatal(id)
	}
	for id, want := range map[string]string{"news-2#3": "news-2 3", "a#b#0": "a#b 0", "news": "", "#1": "", "news#": "", "news#-1": "", "news#01": "", "news#x": ""} {
		sec, i, ok := ParseStoryID(id)
		got := ""
		if ok {
			got = sec + " " + strconv.Itoa(i)
		}
		if got != want {
			t.Errorf("%q: %q, want %q", id, got, want)
		}
	}
	f := Facts{Sections: []Section{{ID: "w", Kind: KindWeather, Items: []Item{{Text: "x"}}}, {ID: "n", Kind: KindNews, Items: []Item{{Text: "A"}, {Text: "B"}}}}}
	if _, it, ok := f.Story("n#1"); !ok || it.Text != "B" {
		t.Error("n#1")
	}
	for _, id := range []string{"n#2", "w#0", "n"} {
		if _, _, ok := f.Story(id); ok {
			t.Errorf("%s found", id)
		}
	}
	for h, want := range map[string]string{
		"Short one": "Short one",
		"Rain closes the M1 between Kariong and Somersby for the third time this month": "Rain closes the M1 between Kariong and Somersby for the…",
		strings.Repeat("Ä", 40): strings.Repeat("Ä", 28) + "…",
	} {
		got := StoryTitle(Item{Fields: map[string]string{"title": h}})
		if got != want || len(got) > MaxStoryTitle {
			t.Errorf("%q: %q (%d bytes)", h, got, len(got))
		}
	}
}
