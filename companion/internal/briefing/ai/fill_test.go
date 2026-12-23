// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
)

// The fill-in (BSA-T16): what the model leaves out is added to its text;
// only a section it gets wrong takes the template's.

func sampleWriter(fp *fakeProvider) (*Writer, *strings.Builder) {
	var logs strings.Builder
	w := newTestWriter(fp, Settings{})
	w.Log = slog.New(slog.NewTextHandler(&logs, nil))
	return w, &logs
}

// the sample's sections said well, but for what each test leaves out
var sampleGood = map[string]string{
	"intro":    "Good morning, Sam.",
	"weather":  "Rain is likely from 3pm, 80% chance, easing by 9pm. When you leave at 7:45am it's 19 degrees, and heading home at 3:30pm it's 22 with an 80% chance of rain.",
	"calendar": "Staff meeting at 8:30 in the Library. Soccer training at 4pm: take an umbrella.",
	"news#0":   "Light rail extension to Newcastle Beach approved. The light rail will be extended 2.1 kilometres to Newcastle Beach.",
	"news#1":   "Heatwave warning for the Hunter on the weekend. It could reach 39 degrees inland.",
}

func sampleReply(change map[string]string) string {
	var kv []string
	for _, id := range []string{"intro", "weather", "calendar", "news#0", "news#1"} {
		t := sampleGood[id]
		if c, ok := change[id]; ok {
			t = c
		}
		kv = append(kv, id, t)
	}
	return script(kv...)
}

func TestFillHeadlineOnlyStory(t *testing.T) {
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now)
	sum := "The light rail will be extended 2.1 kilometres to Newcastle Beach."
	head := "Light rail extension to Newcastle Beach approved"
	fp := &fakeProvider{summaries: []string{sum, "A heatwave warning is out for the Hunter."}, replies: []string{sampleReply(map[string]string{"news#0": head})}}
	w, logs := sampleWriter(fp)
	s, err := w.Write(context.Background(), f, p, briefing.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 2 || !strings.Contains(fp.main()[1].User, "the story news#0 is only its headline: say its summary too") {
		t.Fatalf("asked %d times", len(fp.main()))
	}
	if got, _ := find(s, "news#0"); got.Text != head+". "+sum {
		t.Errorf("news#0 %q", got.Text)
	}
	if strings.Contains(logs.String(), "using the template") || !strings.Contains(logs.String(), `filled="[news#0: short]"`) {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestFillRequiredAdvice(t *testing.T) {
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now)
	weather := "Rain is likely from 3pm, 80% chance, easing by 9pm."             // no commute
	cal := "Staff meeting at 8:30 in the Library. Soccer training is 4 to 5:30." // no umbrella
	fp := &fakeProvider{summaries: []string{"The light rail will be extended 2.1 kilometres to Newcastle Beach.", "A heatwave warning is out for the Hunter."},
		replies: []string{sampleReply(map[string]string{"weather": weather, "calendar": cal})}}
	w, logs := sampleWriter(fp)
	s, err := w.Write(context.Background(), f, p, briefing.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"weather": weather + " When you leave by bike at 7:45am it'll be 19 degrees with a 5% chance of rain." +
			" Heading home at 3:30pm it'll be 22 degrees with an 80% chance of rain: take a rain jacket.",
		"calendar": cal + " Soccer training at 4pm: 80% chance of rain, so take an umbrella.",
	}
	for id, w := range want {
		if got, _ := find(s, id); got.Text != w {
			t.Errorf("%s:\n got %q\nwant %q", id, got.Text, w)
		}
	}
	if strings.Contains(logs.String(), "using the template") {
		t.Errorf("the template was used:\n%s", logs.String())
	}
}

// A section that states something wrong is the template's, even when it
// also left something out; the others keep the model's text.
func TestFillNotForWrongFacts(t *testing.T) {
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now)
	weather := "Rain from 2pm, 95% chance." // wrong, and no commute
	fp := &fakeProvider{summaries: []string{"The light rail will be extended 2.1 kilometres to Newcastle Beach.", "A heatwave warning is out for the Hunter."},
		replies: []string{sampleReply(map[string]string{"weather": weather})}}
	w, logs := sampleWriter(fp)
	s, err := w.Write(context.Background(), f, p, briefing.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	tmpl, _ := briefing.TemplateWriter{}.Write(context.Background(), f, p, briefing.Options{Now: now})
	got, _ := find(s, "weather")
	wantW, _ := find(tmpl, "weather")
	if got.Text != wantW.Text {
		t.Errorf("weather %q, want the template's %q", got.Text, wantW.Text)
	}
	if got, _ := find(s, "calendar"); got.Text != sampleGood["calendar"] {
		t.Errorf("calendar %q: the model's", got.Text)
	}
	if !strings.Contains(logs.String(), "sections=[weather]") || strings.Contains(logs.String(), "filled in") {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestOnlyHeadline(t *testing.T) {
	title := "Light rail extension to Newcastle Beach approved"
	cases := []struct {
		text string
		want bool
	}{
		{title, true},
		{title + ".", true},
		{"The light rail extension to Newcastle Beach is approved.", true}, // two words more
		{"Light rail to Newcastle Beach approved: work starts in March.", false},
		{title + ". It costs $310 million.", false},
		{"The light rail will be extended 2.1 kilometres to Newcastle Beach.", false},
		{"A heatwave warning is out.", false},
	}
	for _, c := range cases {
		if got := onlyHeadline(c.text, title); got != c.want {
			t.Errorf("onlyHeadline(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestSaysValueAlternatives(t *testing.T) {
	for text, want := range map[string]bool{
		"Pack Ava a jacket for soccer.": true,
		"Take an umbrella.":             true,
		"Soccer's at 4.":                false,
	} {
		if got := saysValue(text, "umbrella|jacket|raincoat"); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

func TestFillText(t *testing.T) {
	ps := []Problem{{Fill: "Rain from 3pm."}, {Fill: "Rain from 3pm."}, {Fill: ""}, {Fill: "Take a jacket."}}
	if got := fill("Showers later", ps); got != "Showers later. Rain from 3pm. Take a jacket." {
		t.Errorf("%q", got)
	}
}

// A story that carries another story's facts is wrong (BSA-T16): it's
// checked against its own item only, asked again, then said as its
// headline and checked summary.
func TestStoryOwnFactsOnly(t *testing.T) {
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now)
	sum := "The light rail will be extended 2.1 kilometres to Newcastle Beach."
	swapped := "Light rail extension to Newcastle Beach approved. Temperatures could reach 39 degrees inland in the Hunter."
	fp := &fakeProvider{summaries: []string{sum, "A heatwave warning is out for the Hunter."},
		replies: []string{sampleReply(map[string]string{"news#0": swapped}), sampleReply(map[string]string{"news#0": swapped})}}
	w, logs := sampleWriter(fp)
	s, err := w.Write(context.Background(), f, p, briefing.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 2 || !strings.Contains(fp.main()[1].User, `"39 degrees" isn't in the facts (in news#0)`) {
		t.Fatalf("asked %d times:\n%s", len(fp.main()), fp.main()[len(fp.main())-1].User)
	}
	if got, _ := find(s, "news#0"); got.Text != "Light rail extension to Newcastle Beach approved. "+sum {
		t.Errorf("news#0 %q", got.Text)
	}
	if got, _ := find(s, "news#1"); got.Text != sampleGood["news#1"] {
		t.Errorf("news#1 %q: its own facts, the model's", got.Text)
	}
	if !strings.Contains(logs.String(), "sections=[news#0]") {
		t.Errorf("log:\n%s", logs.String())
	}
}

// A story over StoryWords is too long, however few its sentences.
func TestStoryWordCap(t *testing.T) {
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now)
	long := "Light rail extension to Newcastle Beach approved. " + strings.Repeat("The light rail goes to Newcastle Beach, ", 8) + "and more."
	if n := len(strings.Fields(long)); n <= StoryWords {
		t.Fatalf("test text is %d words", n)
	}
	probs := shapeProblems(f, p, []briefing.ScriptSection{{ID: "news#0", Text: long}}, nil)
	if len(probs) != 1 || probs[0].String() != "the story news#0 is 65 words, longer than its mode allows" {
		t.Errorf("%v", probs)
	}
}
