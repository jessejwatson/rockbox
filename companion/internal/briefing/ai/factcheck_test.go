// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

var checkFacts = []string{
	"Weather: Gosford. High 24.6 °C, low 15 °C. Rain chance 70% from 15:00. Wind 20 km/h.",
	"Calendar: Soccer training, 16:00–17:30, Adcock Park.",
	"Calendar: Dentist, 2026-12-18T09:15:00+11:00.",
	"Commute: 38 min by car via Central Coast Highway, heavy traffic.",
	"News: Reserve Bank holds the cash rate at 3.85 percent.",
}

const checkAboutMe = "I'm Jesse. My daughter Ava plays soccer. I ride a bike to work when it's dry, about 12 km."

func problems(t *testing.T, text string) []string {
	t.Helper()
	s := NewSources(checkFacts, checkAboutMe)
	var out []string
	for _, p := range s.Check("x", text) {
		out = append(out, p.Kind+":"+p.Value)
	}
	return out
}

func TestCheckGood(t *testing.T) {
	good := []string{
		"Rain's likely from 3 pm, about a 70% chance, so pack an umbrella for Ava's soccer at 4.",
		"Rain from 3pm. Soccer training runs 4 p.m. to 5:30 p.m. at Adcock Park.",
		"It'll reach 25 degrees, dropping to 15° tonight.",
		"A high of 24.6°C today.",
		"Soccer is at 16:00 and the dentist is tomorrow at 9:15 am.",
		"The drive is 38 minutes on the Central Coast Highway, with heavy traffic.",
		"The Reserve Bank held the cash rate at 3.85 per cent.",
		"It's wet, so leave the bike at home today, Jesse.",
		"Wind around 20 km/h.",
	}
	for _, g := range good {
		if p := problems(t, g); len(p) != 0 {
			t.Errorf("%q: unexpected problems %v", g, p)
		}
	}
}

func TestCheckBad(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{"Rain from 2 pm.", "time:2 pm"},
		{"Rain from 14:30.", "time:14:30"},
		{"Soccer at 5, so eat early.", "time:5"},
		{"A high of 27 degrees.", "temperature:27 degrees"},
		{"A high of 31°C.", "temperature:31°C"},
		{"An 80% chance of rain.", "percent:80%"},
		{"The drive takes 45 minutes.", "number:45"},
		{"Soccer is at Gosford Oval.", "name:Gosford Oval"},
		{"Say hi to Michael at training.", "name:Michael"},
		{"The cash rate is 4.1 percent.", "percent:4.1 percent"},
	}
	for _, c := range cases {
		p := problems(t, c.text)
		if !strings.Contains(strings.Join(p, "|"), c.want) {
			t.Errorf("%q: got %v, want %s", c.text, p, c.want)
		}
	}
}

func TestTimeNormalisation(t *testing.T) {
	for _, in := range []string{"3 pm", "3pm", "3:00 p.m.", "3.00pm", "15:00", "3:00PM"} {
		ts := findTimes("at " + in + " today")
		if len(ts) != 1 || ts[0].minutes != 15*60 {
			t.Errorf("%q: got %+v, want 15:00", in, ts)
		}
	}
	if ts := findTimes("12 am"); len(ts) != 1 || ts[0].minutes != 0 {
		t.Errorf("12 am: %+v", ts)
	}
	if ts := findTimes("12 pm"); len(ts) != 1 || ts[0].minutes != 12*60 {
		t.Errorf("12 pm: %+v", ts)
	}
	var mins []int
	for _, ft := range findTimes("soccer 4 to 5:30, rain 9-10 am, 10 to 15 km") {
		mins = append(mins, ft.minutes)
	}
	slices.Sort(mins)
	if fmt.Sprint(mins) != "[240 330 540 600]" {
		t.Errorf("ranges: %v", mins)
	}
	if ts := findTimes("leave at 7, around 20 km/h, by 5 minutes"); len(ts) != 1 || ts[0].minutes != 7*60 {
		t.Errorf("bare hours: %+v", ts)
	}
	// A bare "4:00" from the model matches a 16:00 fact.
	s := NewSources([]string{"Soccer 16:00"}, "")
	if p := s.Check("", "Soccer at 4:00."); len(p) != 0 {
		t.Errorf("4:00 vs 16:00: %v", p)
	}
}

func TestProperNames(t *testing.T) {
	got := properNames("Good morning. Rain hits Gosford at 3, and Central Coast Highway is slow. Ask Ava; she knows. On Friday it's dry.")
	want := []string{"Gosford", "Central Coast Highway", "Ava"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", got, want)
	}
}
