// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
)

// TestNoArticleInPrompt (BSA-T12): phi4-mini's "summary" of a short
// article was the article, so the main prompt read it out. A summary is
// cut to its sentences, an article without one is its first sentences,
// and a headline section's items lose their sentence.
func TestNoArticleInPrompt(t *testing.T) {
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now)
	news := f.Sections[2]
	art := news.Items[0].Detail
	last := "Transport Minister Jo Haylen said the line would carry about 4,000 extra passengers a day."
	if !strings.HasSuffix(art, last) {
		t.Fatal("the sample's article changed")
	}
	// a third story, in one-sentence form, and a headlines section
	f.Sections = append(f.Sections, briefing.Section{ID: "heads", Kind: briefing.KindNews, Title: "Headlines", Mode: briefing.ModeHeadlines,
		Items: []briefing.Item{{Text: "Bridge reopens", Fields: map[string]string{"title": "Bridge reopens", "sentence": "The Stockton bridge reopened on Thursday."}}}})
	fp := &fakeProvider{summaries: []string{art}, replies: []string{script("intro", "Hi.")}}
	newTestWriter(fp, Settings{MaxArticles: 1}).Write(context.Background(), f, p, briefing.Options{Now: now})
	if n := len(fp.requests) - len(fp.main()); n != 1 {
		t.Fatalf("%d summary calls, want 1 (max_articles)", n)
	}
	u := fp.main()[0].User
	var in struct {
		Sections []promptSection `json:"sections"`
	}
	if err := json.NewDecoder(strings.NewReader(u[strings.Index(u, "{"):])).Decode(&in); err != nil {
		t.Fatal(err)
	}
	for _, s := range in.Sections {
		for _, it := range s.Items {
			if strings.Contains(it.Summary, last) || strings.Contains(it.Text, last) {
				t.Errorf("%s: the whole article went to the prompt: %q", s.ID, it.Summary)
			}
			if s.Mode == briefing.ModeSummary && (countSentences(it.Summary) > briefing.SummarySentences || it.Summary == "") {
				t.Errorf("%s: summary %q", s.ID, it.Summary)
			}
			if s.Mode == briefing.ModeHeadlines && it.Fields["sentence"] != "" {
				t.Errorf("a headline's sentence went to the prompt")
			}
		}
	}
	// the first: the model's summary, cut; the second (past max_articles):
	// the article's first sentences, not the headline alone
	if got := in.Sections[2].Items[0].Summary; got != briefing.FirstSentences(art, 3) {
		t.Errorf("first summary %q", got)
	}
	if got := in.Sections[2].Items[1].Summary; !strings.HasPrefix(got, "The Bureau of Meteorology has issued a heatwave warning") || countSentences(got) > 3 {
		t.Errorf("second summary %q", got)
	}
}

func TestBrief(t *testing.T) {
	long := strings.Repeat("word ", 70) + "end."
	cases := []struct{ in, want string }{
		{"One. Two. Three. Four.", "One. Two. Three."},
		{"One. Two.", "One. Two."},
		{"Short one. " + long, "Short one."},
		{long, strings.TrimSpace(long)}, // one sentence over the cap: kept whole
	}
	for _, c := range cases {
		if got := brief(c.in); got != c.want {
			t.Errorf("brief(%.30q) = %.40q, want %.40q", c.in, got, c.want)
		}
	}
}

func TestCountSentences(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"Light rail approved.", 1},
		{"Light rail approved. It costs $310 million and runs 2.1 km.", 2},
		{"Mr. Smith said so. Then he left. Really? Yes!", 4},
		{"No full stop at all", 1},
		{strings.Repeat("a ", 400), 1},
	}
	for _, c := range cases {
		if got := countSentences(c.in); got != c.want {
			t.Errorf("countSentences(%.30q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestStrayTravel(t *testing.T) {
	cases := []struct{ text, commute, want string }{
		{"Drive safely home, Sam.", "bike", "Drive"},
		{"Drive safely home, Sam.", "car", ""},
		{"Drive safely home, Sam.", "I drive to work", ""},
		{"Ride safely, Sam.", "bike", ""},
		{"Enjoy the ride in.", "", "ride"},
		{"Enjoy your commute.", "", "commute"},
		{"Enjoy your commute.", "train", ""},
		{"Catch the bus, then walk.", "bus", "walk"},
		{"Have a good Friday.", "", ""},
		{"Have a good Friday.", "bike", ""},
		{"Mind the traffic on your cycle in.", "bike", "traffic"},
	}
	for _, c := range cases {
		if got := strayTravel(c.text, c.commute); got != c.want {
			t.Errorf("strayTravel(%q, %q) = %q, want %q", c.text, c.commute, got, c.want)
		}
	}
}

func TestShapeProblems(t *testing.T) {
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now) // news in summary mode; commute by bike
	f.Sections = append(f.Sections, briefing.Section{ID: "one", Kind: briefing.KindNews, Mode: briefing.ModeOneSentence,
		Items: []briefing.Item{{Text: "Bridge reopens"}}})
	secs := []briefing.ScriptSection{
		{ID: "intro", Text: "Morning, Sam."},
		{ID: "news#0", Text: "Light rail to Newcastle Beach is approved. It's 2.1 kilometres. Work starts in March. It costs $310 million."}, // 4: allowed
		{ID: "news#1", Text: "Heatwave warning. One. Two. Three. Four."},                                                                     // 5
		{ID: "one#0", Text: "The Stockton bridge reopened on Thursday. Traffic was heavy."},                                                  // 2
		{ID: "outro", Text: "Drive safely home, Sam. Don't forget to stay hydrated."},
	}
	var got []string
	for _, pr := range shapeProblems(f, p, secs, nil) {
		got = append(got, pr.String())
	}
	want := []string{"the story news#1 is 5 sentences, longer than its mode allows",
		"the story one#0 is 2 sentences, longer than its mode allows",
		`"Drive" in the outro assumes how they travel`,
		`"Don't forget" in the outro is advice; the sections say it`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// TestWriteFixesShape: an outro that assumes they drive and a story read
// out whole are asked again; still wrong, they're the template's.
func TestWriteFixesShape(t *testing.T) {
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now)
	art := f.Sections[2].Items[0].Detail
	reply := script(
		"intro", "Good morning, Sam.",
		"weather", "Rain is likely from 3pm, 80% chance, easing by 9pm. When you leave by bike at 7:45am it'll be 19 degrees with a 5% chance of rain. Heading home at 3:30pm it'll be 22 degrees with an 80% chance of rain: take a rain jacket.",
		"calendar", "Staff meeting at 8:30 in the Library. Soccer training at 4pm: 80% chance of rain, so take an umbrella.",
		"news#0", "Light rail extension to Newcastle Beach approved. "+art,
		"news#1", "Heatwave warning for the Hunter on the weekend.",
		"outro", "Drive safely home, Sam.")
	fp := &fakeProvider{summaries: []string{"The light rail will be extended 2.1 kilometres to Newcastle Beach."}, replies: []string{reply}}
	s, err := newTestWriter(fp, Settings{}).Write(context.Background(), f, p, briefing.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 2 {
		t.Fatalf("asked %d times", len(fp.main()))
	}
	retry := fp.main()[1].User
	for _, want := range []string{"These are the wrong shape.", "the story news#0 is 5 sentences", `"Drive" in the outro assumes how they travel`} {
		if !strings.Contains(retry, want) {
			t.Errorf("retry lacks %q:\n%s", want, retry)
		}
	}
	// the story falls back to its headline and checked summary, not the
	// template's sentences of the article
	if got, _ := find(s, "news#0"); got.Text != "Light rail extension to Newcastle Beach approved. The light rail will be extended 2.1 kilometres to Newcastle Beach." {
		t.Errorf("news#0 %q, want the headline and its summary", got.Text)
	}
	tmpl, _ := briefing.TemplateWriter{}.Write(context.Background(), f, p, briefing.Options{Now: now})
	for _, id := range []string{"outro"} {
		got, _ := find(s, id)
		want, _ := find(tmpl, id)
		if got.Text != want.Text {
			t.Errorf("%s %q, want the template's %q", id, got.Text, want.Text)
		}
	}
	if got, _ := find(s, "intro"); got.Text != "Good morning, Sam." {
		t.Errorf("intro %q: fine, it stays", got.Text)
	}
}

func TestGreetingAdvice(t *testing.T) {
	cases := []struct{ text, want string }{
		{"Have a great day, Sam! Don't forget to stay hydrated during the heatwave.", "Don't forget"},
		{"Remember to take an umbrella for soccer training.", "Remember to"},
		{"Stay cool this weekend.", "Stay cool"},
		{"Take a jacket.", "Take a jacket"},
		{"Have a good Friday, Sam.", ""},
		{"That's all for today. Take care.", ""},
		{"Enjoy the new light rail extension.", ""},
	}
	for _, c := range cases {
		if got := greetingAdvice.FindString(c.text); got != c.want {
			t.Errorf("%q: %q, want %q", c.text, got, c.want)
		}
	}
}

// TestTrimGreeting: only the sentences of advice or travel go.
func TestTrimGreeting(t *testing.T) {
	cases := []struct{ text, commute, want string }{
		{"That's your briefing. Take a rain jacket for the ride home.", "bike", "That's your briefing."},
		{"Have a great day, Sam! Don't forget to stay hydrated.", "bike", "Have a great day, Sam!"},
		{"Good morning, Sam. Traffic is light today. It's Friday.", "bike", "Good morning, Sam. It's Friday."},
		{"Enjoy your ride, Sam.", "", ""}, // no commute: any travel goes
		{"Enjoy your ride, Sam.", "bike", "Enjoy your ride, Sam."},
		{"Take a jacket.", "bike", ""},
		{"Have a good Friday.", "bike", "Have a good Friday."},
	}
	for _, c := range cases {
		if got := trimGreeting(c.text, c.commute); got != c.want {
			t.Errorf("trimGreeting(%q, %q) = %q, want %q", c.text, c.commute, got, c.want)
		}
	}
}

// TestWriteTrimsGreeting: an outro that also gives advice, still after the
// retry, keeps its goodbye without the advice, not the template's; an
// intro that's only travel is the template's.
func TestWriteTrimsGreeting(t *testing.T) {
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now)
	reply := script(
		"intro", "Drive safely, Sam.",
		"weather", "Rain is likely from 3pm, 80% chance, easing by 9pm. When you leave by bike at 7:45am it'll be 19 degrees with a 5% chance of rain. Heading home at 3:30pm it'll be 22 degrees with an 80% chance of rain: take a rain jacket.",
		"calendar", "Staff meeting at 8:30 in the Library. Soccer training at 4pm: 80% chance of rain, so take an umbrella.",
		"news#0", "Light rail extension to Newcastle Beach approved. The light rail will be extended 2.1 kilometres to Newcastle Beach.",
		"news#1", "Heatwave warning for the Hunter on the weekend. It could reach 39 degrees inland.",
		"outro", "That's your briefing, Sam. Take a rain jacket for the ride home.")
	fp := &fakeProvider{summaries: []string{"The light rail will be extended 2.1 kilometres to Newcastle Beach."}, replies: []string{reply, reply}}
	var logs strings.Builder
	w := newTestWriter(fp, Settings{})
	w.Log = slog.New(slog.NewTextHandler(&logs, nil))
	s, err := w.Write(context.Background(), f, p, briefing.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 2 {
		t.Fatalf("asked %d times", len(fp.main()))
	}
	if got, _ := find(s, "outro"); got.Text != "That's your briefing, Sam." {
		t.Errorf("outro %q", got.Text)
	}
	tmpl, _ := briefing.TemplateWriter{}.Write(context.Background(), f, p, briefing.Options{Now: now})
	got, _ := find(s, "intro")
	want, _ := find(tmpl, "intro")
	if got.Text != want.Text {
		t.Errorf("intro %q, want the template's %q", got.Text, want.Text)
	}
	if !strings.Contains(logs.String(), "dropped advice or travel from the greeting") || !strings.Contains(logs.String(), "sections=[intro]") ||
		!strings.Contains(logs.String(), `the greeting was all advice or travel; the template's" model=fake section=intro text="Drive safely, Sam."`) {
		t.Errorf("log:\n%s", logs.String())
	}
}
