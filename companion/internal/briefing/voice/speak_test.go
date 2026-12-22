// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"context"
	"strings"
	"testing"

	"quaver/internal/briefing"
)

func TestSpeakable(t *testing.T) {
	cases := []struct{ rule, in, want string }{
		// times
		{"time pm", "Rain from 15:00.", "Rain from 3 pm."},
		{"time minutes", "Sunset at 19:42.", "Sunset at 7:42 pm."},
		{"time am", "Leave at 07:05", "Leave at 7:05 am"},
		{"time noon", "Lunch at 12:00.", "Lunch at noon."},
		{"time midnight", "Closes at 00:00.", "Closes at midnight."},
		{"time after noon", "At 12:30 then.", "At 12:30 pm then."},
		{"time after midnight", "At 00:15 then.", "At 12:15 am then."},
		{"time already 12-hour", "At 10:30 am and 03:00 PM.", "At 10:30 am and 03:00 PM."},
		{"time with seconds", "Logged 15:04:05.", "Logged 15:04:05."},
		{"time single-digit hour left", "John 3:16", "John 3:16"},
		{"range same half", "Storms 15:00–17:00.", "Storms 3 to 5 pm."},
		{"range hyphen", "Open 09:00-11:00", "Open 9 to 11 am"},
		{"range across noon", "Open 09:00–13:30", "Open 9 am to 1:30 pm"},
		{"range with minutes", "Talk 22:30–23:00", "Talk 10:30 pm to 11 pm"},
		{"range to noon", "Market 10:00–12:00", "Market 10 am to noon"},
		// temperatures
		{"celsius", "A top of 31°C.", "A top of 31 degrees."},
		{"celsius spaced", "Low 8 °C", "Low 8 degrees"},
		{"degrees bare", "Around 24° today.", "Around 24 degrees today."},
		{"negative", "Perisher -3°C overnight.", "Perisher minus 3 degrees overnight."},
		{"temperature range", "Highs 25–28°C.", "Highs 25 to 28 degrees."},
		{"decimal", "Water 18.5°C", "Water 18.5 degrees"},
		{"fahrenheit", "Phoenix 104°F", "Phoenix 104 degrees Fahrenheit"},
		{"degree before a word", "It's 22° Cloudy", "It's 22 degrees Cloudy"},
		// percent, units, symbols
		{"percent", "A 60% chance.", "A 60 percent chance."},
		{"percent spaced", "Up 2.5 %", "Up 2.5 percent"},
		{"km/h", "Winds to 40 km/h.", "Winds to 40 kilometres an hour."},
		{"km/h unspaced", "Gusts 65km/h", "Gusts 65 kilometres an hour"},
		{"mm", "Up to 10 mm of rain.", "Up to 10 millimetres of rain."},
		{"mm one", "1 mm expected", "1 millimetre expected"},
		{"mm range", "5–15 mm", "5 to 15 millimetres"},
		{"mm range to one", "0–1 mm", "0 to 1 millimetres"},
		{"wind", "Winds NE 15–25 km/h, SW later", "Winds north-east 15 to 25 kilometres an hour, south-west later"},
		{"url after a label", "More: https://example.com", "More"},
		{"hPa", "Pressure 1012 hPa", "Pressure 1012 hectopascals"},
		{"km", "A 5 km run", "A 5 kilometres run"},
		{"ampersand", "Arts & culture", "Arts and culture"},
		{"ampersand unspaced", "R&B tonight", "R and B tonight"},
		{"number range", "Pages 10–12", "Pages 10 to 12"},
		{"hash number", "Now #1 in the charts", "Now number 1 in the charts"},
		// dates and ordinals
		{"date", "Due 2026-12-23.", "Due Wednesday the twenty-third of December."},
		{"date first", "On 2027-01-01", "On Friday the first of January"},
		{"date not real", "Ref 2026-13-45", "Ref 2026-13-45"},
		{"date in a timestamp", "2026-12-23T15:00Z", "2026-12-23T15:00Z"},
		{"ordinal", "The 3rd test", "The third test"},
		{"ordinal teen", "Her 11th, 12th and 13th", "Her eleventh, twelfth and thirteenth"},
		{"ordinal tens", "The 20th and 42nd", "The twentieth and forty-second"},
		{"ordinal wrong suffix left", "the 2th", "the 2th"},
		{"ordinal over 99 left", "the 101st", "the 101st"},
		// acronyms
		{"acronyms", "The ABC says NSW and the AFL", "The A B C says N S W and the A F L"},
		{"UV", "UV index 11, extreme.", "U V index 11, extreme."},
		{"acronym in full", "Rain in QLD", "Rain in Queensland"},
		{"acronym inside a word left", "ABCD and NSWelsh", "ABCD and NSWelsh"},
		{"acronym case", "nsw and Abc", "nsw and Abc"},
		// markdown and links
		{"heading", "## Weather", "Weather."},
		{"heading with stop", "# Today's news!", "Today's news!"},
		{"bullet", "- Rain later", "Rain later."},
		{"bullet star", "* Sunny", "Sunny."},
		{"bullet dot", "• Windy.", "Windy."},
		{"numbered", "2. Traffic on the M1", "Traffic on the M1."},
		{"strong", "It's **very** hot", "It's very hot"},
		{"emphasis", "An *amazing* day", "An amazing day"},
		{"underscore emphasis", "An _odd_ one", "An odd one"},
		{"code", "Run `quaver sync`", "Run quaver sync"},
		{"link", "See [the forecast](https://bom.gov.au/x) now", "See the forecast now"},
		{"url", "More at https://example.com/a?b=1.", "More at."},
		{"www", "Visit www.abc.net.au for more", "Visit for more"},
		{"hashtag", "Trending #Ashes", "Trending Ashes"},
		{"lines kept", "## Weather\nSunny, 28°C.\n\n- 10% rain", "Weather.\nSunny, 28 degrees.\n\n10 percent rain."},
	}
	for _, c := range cases {
		got := Speakable(c.in)
		if got != c.want {
			t.Errorf("%s: Speakable(%q) = %q, want %q", c.rule, c.in, got, c.want)
		}
		if again := Speakable(got); again != got {
			t.Errorf("%s: not idempotent: %q then %q", c.rule, got, again)
		}
	}
}

func TestSpeakableLeavesProse(t *testing.T) {
	prose := []string{
		"",
		"Good morning. It's a quiet start to the day, with light winds and some sun.",
		"The council meets on Tuesday to talk about the new library.",
		"Wallabies coach names an unchanged side; kick-off is in the evening.",
		"She said: \"We'll see what happens,\" and left (for now).",
		"Ninety-nine bottles, one hundred people, and 3 dogs.",
		"Version 2 of the plan costs $40 million over 4 years.",
		"A well-known co-op in the inner-west opens at nine.",
		"   indented text stays indented",
		"Use the M4 or the A1 to get there.",
	}
	for _, p := range prose {
		if got := Speakable(p); got != p {
			t.Errorf("prose changed: %q became %q", p, got)
		}
	}
}

func TestSpeakableTables(t *testing.T) {
	for a, said := range acronyms {
		if got := Speakable("The " + a + " today"); got != "The "+said+" today" {
			t.Errorf("acronym %s: %q", a, got)
		}
	}
	for _, u := range units {
		if got := Speakable("2 " + u.symbol); got != "2 "+u.many {
			t.Errorf("unit %s: %q", u.symbol, got)
		}
	}
	for n := 1; n <= 99; n++ {
		w := ordinalWord(n)
		if w == "" || strings.ContainsAny(w, "0123456789") || !strings.HasSuffix(w, "st") &&
			!strings.HasSuffix(w, "nd") && !strings.HasSuffix(w, "rd") && !strings.HasSuffix(w, "th") {
			t.Errorf("ordinalWord(%d) = %q", n, w)
		}
	}
}

// The voice is given the speakable text, the show notes aren't touched.
func TestSectionsSpeakable(t *testing.T) {
	sc := briefing.Script{
		Sections: []briefing.ScriptSection{{ID: "weather", Title: "Weather", Text: "Top of 31°C, 60% chance of storms 15:00–17:00."}},
		Notes:    "Top of 31°C at 15:00.",
	}
	got := Sections(sc)
	if want := "Top of 31 degrees, 60 percent chance of storms 3 to 5 pm."; len(got) != 1 || got[0].Text != want {
		t.Fatalf("Sections: %+v, want text %q", got, want)
	}
	if sc.Notes != "Top of 31°C at 15:00." {
		t.Errorf("notes changed: %q", sc.Notes)
	}
}

// Speaker (samples, the TUI) speaks the speakable text too.
func TestSpeakerSpeakable(t *testing.T) {
	e := &Fake{}
	s := &Speaker{Choice: Choice{Engine: e, Voice: "v", Rate: 1}, Dir: t.TempDir()}
	if _, _, err := s.Speak(context.Background(), "UV 11 & 30°C", ""); err != nil {
		t.Fatal(err)
	}
	if len(e.Said) != 1 || e.Said[0] != "U V 11 and 30 degrees" {
		t.Errorf("engine was given %q", e.Said)
	}
}
