// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"context"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
)

func TestSaysTitle(t *testing.T) {
	cases := []struct {
		text, title string
		want        bool
	}{
		{"Soccer training is at 4.", "Soccer training", true},
		{"SOCCER TRAINING at 4.", "Soccer training", true},
		{"Soccer's at 4.", "Soccer training", true},                  // a clear part: half its words
		{"Training at 4.", "Soccer training", true},                  // the other half
		{"Then the meeting at 9.", "Staff meeting", false},           // "meeting" alone isn't clear
		{"Staff at 8:30.", "Staff meeting", true},                    // "staff" is
		{"The monthly one at 4.", "Monthly review (moved)", false},   // one of three words
		{"The monthly review at 4.", "Monthly review (moved)", true}, // two of three
		{"Year 9 maths at 9:15.", "Year 9 maths", true},
		{"Maths at 9:15.", "Year 9 maths", true},
		{"Lunch at midday.", "Dentist", false},
		{"Your dentist appointments at 9:30.", "Dentist appointment", true},
		{"Nothing else today.", "", false},
	}
	for _, c := range cases {
		if got := saysTitle(c.text, c.title); got != c.want {
			t.Errorf("saysTitle(%q, %q) = %v, want %v", c.text, c.title, got, c.want)
		}
	}
}

func TestSaysValue(t *testing.T) {
	cases := []struct {
		text, value string
		want        bool
	}{
		{"Rain from 3 pm.", "15:00", true},
		{"Rain from 3pm.", "15:00", true},
		{"Rain from 15:00.", "15:00", true},
		{"Rain from 3.", "15:00", true}, // a bare hour is either half of the day
		{"Rain from 3 am.", "15:00", false},
		{"Rain from 4 pm.", "15:00", false},
		{"Leave at 7:45.", "07:45", true},
		{"Leave at quarter to eight.", "07:45", false},
		{"Up to 80% chance.", "80", true},
		{"Up to 80 percent.", "80", true},
		{"Up to 8%.", "80", false},
		{"Anything.", "", true},
	}
	for _, c := range cases {
		if got := saysValue(c.text, c.value); got != c.want {
			t.Errorf("saysValue(%q, %q) = %v, want %v", c.text, c.value, got, c.want)
		}
	}
}

// adviceDay is testFacts with a morning event and a commute: its required
// advice is the rain window (15:00, 70%) and the 07:45 leave.
func adviceDay() (briefing.Facts, briefing.Profile) {
	f, p := testFacts()
	loc, _ := time.LoadLocation(f.Location)
	at := func(h, m int) time.Time { return time.Date(2026, 12, 18, h, m, 0, 0, loc) }
	f.Sections[0].Items = append(f.Sections[0].Items,
		briefing.Item{Text: "7 am: fine, 18%.", Time: at(7, 0), Fields: map[string]string{"hour": "07:00", "temp_c": "18", "rain_pct": "5"}})
	f.Sections[1].Items = append([]briefing.Item{{Text: "Staff meeting, 08:30 to 09:15, Library.", Time: at(8, 30), End: at(9, 15),
		Fields: map[string]string{"title": "Staff meeting", "start": "08:30", "end": "09:15", "location": "Library"}}}, f.Sections[1].Items...)
	p.CommuteTime = "07:45"
	return f, p
}

func TestUnsaid(t *testing.T) {
	f, p := adviceDay()
	adv := briefing.Advise(f, p, briefing.Comfort{}, f.Generated)
	weather := "Rain from 3 pm, up to 70%. When you leave at 7:45 it's 18 degrees."
	cal := "Staff meeting at 8:30, then soccer training at 4: take an umbrella."
	sec := func(kv ...string) []briefing.ScriptSection {
		var out []briefing.ScriptSection
		for i := 0; i+1 < len(kv); i += 2 {
			out = append(out, briefing.ScriptSection{ID: kv[i], Text: kv[i+1]})
		}
		return out
	}
	cases := []struct {
		name string
		secs []briefing.ScriptSection
		now  time.Time
		want []string // Problem.String()s
	}{
		{name: "all said", secs: sec("weather", weather, "calendar", cal)},
		{name: "a section left out is missing's, not this", secs: sec("weather", weather)},
		{name: "advice instead of the events", secs: sec("weather", weather, "calendar", "Soccer training at 4pm: 70% chance of rain, so take an umbrella."),
			want: []string{`the event "Staff meeting" isn't said (in calendar)`}},
		{name: "an event already over", secs: sec("weather", weather, "calendar", "Soccer at 4: take an umbrella."), now: time.Date(2026, 12, 18, 10, 0, 0, 0, f.Covers.Location())},
		{name: "the rain window left out", secs: sec("weather", "Showers, top of 24. When you leave at 7:45 it's 18 degrees.", "calendar", cal),
			want: []string{`the advice "Rain is likely from 3pm, 70% chance, for the rest of the day." isn't said (in weather)`}},
		{name: "the commute left out", secs: sec("weather", "Rain from 3 pm, up to 70%.", "calendar", cal),
			want: []string{`the advice "When you leave at 7:45am it'll be 18 degrees with a 5% chance of rain." isn't said (in weather)`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, p := range unsaid(f, adv, c.secs, c.now) {
				got = append(got, p.String())
			}
			if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(c.want, "\n  "))
			}
		})
	}
	// a calendar section that may choose its events
	f.Sections[1].Instruction = "only mention sport"
	if probs := unsaid(f, adv, sec("weather", weather, "calendar", "Soccer at 4."), time.Time{}); len(probs) != 0 {
		t.Errorf("with an instruction: %v", probs)
	}
}

// TestWriteSaysEvents: a script that says the advice instead of an event,
// and leaves out the rain window, is asked again for both by name; still
// leaving them out, those sections are the template's, which says them.
func TestWriteSaysEvents(t *testing.T) {
	f, p := adviceDay()
	weather := "Showers, top of 24. When you leave at 7:45 it's 18 degrees."
	cal := "Soccer training at 4pm: 70% chance of rain, so take an umbrella."
	news := "The Reserve Bank held rates."
	fp := &fakeProvider{replies: []string{script("weather", weather, "calendar", cal, "news", news)}}
	s, err := newTestWriter(fp, Settings{}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 2 {
		t.Fatalf("asked %d times", len(fp.main()))
	}
	retry := fp.main()[1].User
	for _, want := range []string{"These were left out. Say each in its section:", "- calendar: Staff meeting\n",
		"- weather: Rain is likely from 3pm, 70% chance, for the rest of the day.\n"} {
		if !strings.Contains(retry, want) {
			t.Errorf("retry lacks %q:\n%s", want, retry)
		}
	}
	tmpl, _ := briefing.TemplateWriter{}.Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	for _, id := range []string{"weather", "calendar"} {
		got, _ := find(s, id)
		want, _ := find(tmpl, id)
		if got.Text != want.Text {
			t.Errorf("%s %q, want the template's %q", id, got.Text, want.Text)
		}
	}
	if got, _ := find(s, "calendar"); !strings.Contains(got.Text, "Staff meeting") || !strings.Contains(got.Text, "Soccer training at 4pm: 70% chance of rain") {
		t.Errorf("the template's calendar should have the event and its advice: %q", got.Text)
	}
	if got, _ := find(s, "weather"); !strings.Contains(got.Text, "Rain is likely from 3pm") {
		t.Errorf("the template's weather should have the rain window: %q", got.Text)
	}
	if got, _ := find(s, "news"); got.Text != news {
		t.Errorf("news %q: said, it stays the model's", got.Text)
	}
}
