// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing/learn"
)

// wx is one hour's weather for a test: temperature, rain chance, UV.
type wx struct{ temp, rain, uv float64 }

var adviceLoc, _ = time.LoadLocation("Australia/Sydney")

func adviceAt(h, m int) time.Time { return time.Date(2026, 12, 18, h, m, 0, 0, adviceLoc) }

// adviceFacts is a day with these hours (Section.Hours) and events. sunset
// "" leaves it out.
func adviceFacts(hours map[int]wx, sunset string, events ...Item) Facts {
	day := map[string]string{"summary": "clear", "max_c": "25", "min_c": "15"}
	if sunset != "" {
		day["sunset"] = sunset
	}
	w := Section{ID: "weather", Kind: KindWeather, Title: "Weather", Items: []Item{{Text: "Clear.", Fields: day}}}
	var hs []int
	for h := range hours {
		hs = append(hs, h)
	}
	sort.Ints(hs)
	for _, h := range hs {
		x := hours[h]
		w.Hours = append(w.Hours, Item{Time: adviceAt(h, 0), Fields: map[string]string{"hour": fmt.Sprintf("%02d:00", h),
			"temp_c": num(x.temp), "rain_pct": num(x.rain), "uv": num(x.uv)}})
	}
	cal := Section{ID: "cal", Kind: KindCalendar, Title: "Your day", Items: events}
	return Facts{Covers: adviceAt(0, 0), Location: "Australia/Sydney", Sections: []Section{w, cal}}
}

// ev is a timed event; where "" for none.
func ev(title string, h1, m1, h2, m2 int, where string) Item {
	return Item{Text: title + ".", Time: adviceAt(h1, m1), End: adviceAt(h2, m2),
		Fields: map[string]string{"title": title, "start": fmt.Sprintf("%02d:%02d", h1, m1), "end": fmt.Sprintf("%02d:%02d", h2, m2), "all_day": "false", "location": where}}
}

// mild is a dry, mild day: no advice of its own.
func mild() map[int]wx {
	m := map[int]wx{}
	for h := 0; h < 24; h++ {
		m[h] = wx{temp: 20, rain: 5, uv: 2}
	}
	return m
}

// with is mild() with some hours changed.
func with(changes map[int]wx) map[int]wx {
	m := mild()
	for h, x := range changes {
		m[h] = x
	}
	return m
}

// evening is the day before: a briefing for tomorrow, nothing past.
var evening = adviceAt(0, 0).Add(-3 * time.Hour)

func TestAdvise(t *testing.T) {
	cases := []struct {
		name string
		kind string // only advice of this kind is compared ("" all)
		f    Facts
		p    Profile
		c    Comfort
		now  time.Time
		want []string
	}{
		{name: "a dry, empty day", f: adviceFacts(mild(), "19:58"), now: evening},
		{name: "no weather, no calendar", f: Facts{Covers: adviceAt(0, 0), Location: "Australia/Sydney"}, now: evening},

		// the rain window
		{name: "rain window", kind: AdviceRain, now: evening,
			f:    adviceFacts(with(map[int]wx{12: {20, 10, 2}, 13: {20, 20, 2}, 14: {20, 45, 2}, 15: {20, 80, 2}, 16: {20, 60, 2}, 17: {20, 30, 2}}), ""),
			want: []string{"Rain is likely from 2pm, peaking at 80% around 3pm, easing by 5pm."}},
		{name: "rain from the first hour it's likely", kind: AdviceRain, now: evening,
			f:    adviceFacts(with(map[int]wx{9: {20, 40, 2}, 10: {20, 20, 2}}), ""),
			want: []string{"Rain is likely from 9am, 40% chance, easing by 10am."}},
		{name: "rain for the rest of the day", kind: AdviceRain, now: evening,
			f:    adviceFacts(with(map[int]wx{20: {20, 50, 0}, 21: {20, 70, 0}, 22: {20, 70, 0}, 23: {20, 55, 0}}), ""),
			want: []string{"Rain is likely from 8pm, peaking at 70% around 9pm, for the rest of the day."}},
		{name: "rain under 40% isn't advice", kind: AdviceRain, now: evening,
			f: adviceFacts(with(map[int]wx{15: {20, 39, 2}}), "")},
		{name: "a lower rain threshold", kind: AdviceRain, now: evening, c: Comfort{RainPct: 30},
			f:    adviceFacts(with(map[int]wx{15: {20, 35, 2}}), ""),
			want: []string{"Rain is likely from 3pm, 35% chance, easing by 4pm."}},
		{name: "rain that's over by now", kind: AdviceRain, now: adviceAt(14, 10),
			f: adviceFacts(with(map[int]wx{9: {20, 60, 2}, 10: {20, 70, 2}}), "")},

		// the commute
		{name: "leaving and heading home", kind: AdviceCommute, now: evening,
			p: Profile{Commute: "bike", CommuteTime: "07:45", WorkHours: "08:30-17:00"},
			f: adviceFacts(with(map[int]wx{7: {12, 10, 1}, 17: {20, 60, 4}}), ""),
			want: []string{"When you leave by bike at 7:45am it'll be 12 degrees with a 10% chance of rain: take a jacket.",
				"Heading home at 5pm it'll be 20 degrees with a 60% chance of rain: take a rain jacket."}},
		{name: "a fine morning, a long commute description", kind: AdviceCommute, now: evening,
			p:    Profile{Commute: "the 7:52 train from Hamilton", CommuteTime: "07:30"},
			f:    adviceFacts(with(map[int]wx{7: {21, 80, 1}}), ""),
			want: []string{"When you leave at 7:30am it'll be 21 degrees with an 80% chance of rain: take a rain jacket."}},
		{name: "no leave time, no commute advice", kind: AdviceCommute, now: evening,
			p: Profile{Commute: "bike", WorkHours: "08:30-17:00"}, f: adviceFacts(with(map[int]wx{7: {12, 10, 1}}), "")},
		{name: "already left", kind: AdviceCommute, now: adviceAt(9, 0),
			p:    Profile{CommuteTime: "07:45", WorkHours: "08:30-17:00"},
			f:    adviceFacts(mild(), ""),
			want: []string{"Heading home at 5pm it'll be 20 degrees with a 5% chance of rain."}},
		{name: "the six key hours only: the hour before", kind: AdviceCommute, now: evening,
			p: Profile{CommuteTime: "07:45"},
			f: func() Facts {
				f := adviceFacts(nil, "")
				f.Sections[0].Items = append(f.Sections[0].Items, Item{Time: adviceAt(6, 0), Fields: map[string]string{"hour": "06:00", "temp_c": "16", "rain_pct": "0"}})
				return f
			}(),
			want: []string{"When you leave at 7:45am it'll be 16 degrees with a 0% chance of rain: take a jacket."}},

		// clothing
		{name: "layers and a jacket", kind: AdviceClothing, now: evening,
			f:    adviceFacts(with(map[int]wx{7: {10, 0, 1}, 15: {24, 0, 8}}), ""),
			want: []string{"Wear layers with a jacket: 10 degrees at 7am, up to 24 by 3pm."}},
		{name: "layers", kind: AdviceClothing, now: evening,
			f:    adviceFacts(with(map[int]wx{7: {18, 0, 1}, 15: {29, 0, 8}}), ""),
			want: []string{"Wear layers: 18 degrees at 7am, up to 29 by 3pm."}},
		{name: "a cold day", kind: AdviceClothing, now: evening,
			f: func() Facts {
				m := mild()
				for h := range m {
					m[h] = wx{12, 0, 1}
				}
				m[14] = wx{16, 0, 3}
				return adviceFacts(m, "")
			}(),
			want: []string{"Take a jacket: it only reaches 16 degrees."}},
		{name: "a cool morning", kind: AdviceClothing, now: evening,
			f:    adviceFacts(with(map[int]wx{7: {14, 0, 1}}), ""),
			want: []string{"Take a jacket: it's 14 degrees at 7am."}},
		{name: "the overnight low doesn't count", kind: AdviceClothing, now: evening,
			f: adviceFacts(with(map[int]wx{3: {9, 0, 0}, 23: {9, 0, 0}}), "")},
		{name: "from the leave time", kind: AdviceClothing, now: evening, p: Profile{CommuteTime: "09:00"},
			f: adviceFacts(with(map[int]wx{7: {12, 0, 0}, 8: {12, 0, 0}}), "")},
		{name: "a hot day", kind: AdviceClothing, now: evening,
			f: func() Facts {
				m := mild()
				for h := range m {
					m[h] = wx{26, 0, 5}
				}
				m[14] = wx{33, 0, 11}
				return adviceFacts(m, "")
			}(),
			want: []string{"Dress light: it reaches 33 degrees by 2pm."}},
		{name: "the profile's jacket temperature wins", kind: AdviceClothing, now: evening,
			p: Profile{Clothing: "suggest a jacket if it's under 15 or raining"},
			f: adviceFacts(with(map[int]wx{7: {16, 0, 1}}), "")},
		{name: "a learned jacket temperature", kind: AdviceClothing, now: evening, c: Comfort{JacketBelowC: 21},
			f:    adviceFacts(mild(), ""),
			want: []string{"Take a jacket: it only reaches 20 degrees."}},

		// events in the weather
		{name: "rain during an event", kind: AdviceEvent, now: evening,
			f:    adviceFacts(with(map[int]wx{16: {22, 30, 3}, 17: {21, 70, 1}}), "", ev("Soccer training", 16, 0, 17, 30, "Adcock Park")),
			want: []string{"Soccer training at 4pm: 70% chance of rain, so take an umbrella."}},
		{name: "heat and UV", kind: AdviceEvent, now: evening,
			f:    adviceFacts(with(map[int]wx{12: {31, 0, 11}}), "", ev("Lunch in the park", 12, 0, 13, 0, "")),
			want: []string{"Lunch in the park at midday: 31 degrees and UV index 11, so take water and sunscreen."}},
		{name: "everything at once", kind: AdviceEvent, now: evening,
			f:    adviceFacts(with(map[int]wx{12: {31, 50, 7}}), "", ev("Fete", 12, 30, 13, 0, "")),
			want: []string{"Fete at 12:30pm: 50% chance of rain, 31 degrees and UV index 7, so take an umbrella, water and sunscreen."}},
		{name: "an online meeting needs nothing", kind: AdviceEvent, now: evening,
			f: adviceFacts(with(map[int]wx{16: {33, 80, 9}}), "", ev("Planning", 16, 0, 17, 0, "Zoom"))},
		{name: "fine weather, no advice", kind: AdviceEvent, now: evening,
			f: adviceFacts(mild(), "", ev("Soccer training", 16, 0, 17, 30, "Adcock Park"))},
		{name: "the six key hours only: the hour before", kind: AdviceEvent, now: evening,
			f: func() Facts {
				f := adviceFacts(nil, "", ev("Soccer training", 16, 0, 17, 30, ""))
				f.Sections[0].Items = append(f.Sections[0].Items, Item{Time: adviceAt(15, 0), Fields: map[string]string{"hour": "15:00", "temp_c": "22", "rain_pct": "80"}})
				return f
			}(),
			want: []string{"Soccer training at 4pm: 80% chance of rain, so take an umbrella."}},
		{name: "all-day events have no weather", kind: AdviceEvent, now: evening,
			f: func() Facts {
				e := ev("Conference", 0, 0, 0, 0, "")
				e.Fields["all_day"] = "true"
				e.End = adviceAt(24, 0)
				return adviceFacts(with(map[int]wx{12: {20, 90, 1}}), "", e)
			}()},

		// free time
		{name: "free until 11", kind: AdviceFree, now: evening,
			f:    adviceFacts(mild(), "", ev("Board meeting", 11, 0, 12, 0, ""), ev("Lunch", 12, 30, 13, 0, "")),
			want: []string{"You're free until 11am, when Board meeting starts."}},
		{name: "an early first event", kind: AdviceFree, now: evening,
			f: adviceFacts(mild(), "", ev("Stand-up", 9, 0, 9, 15, ""), ev("Board meeting", 11, 0, 12, 0, ""))},
		{name: "made late in the morning", kind: AdviceFree, now: adviceAt(10, 30),
			f: adviceFacts(mild(), "", ev("Board meeting", 11, 0, 12, 0, ""))},

		// clashes
		{name: "back to back", kind: AdviceClash, now: evening,
			f:    adviceFacts(mild(), "", ev("Staff meeting", 8, 30, 9, 15, ""), ev("Year 9 maths", 9, 15, 10, 15, "")),
			want: []string{"Staff meeting runs straight into Year 9 maths at 9:15am."}},
		{name: "overlapping", kind: AdviceClash, now: evening,
			f:    adviceFacts(mild(), "", ev("Assembly", 9, 0, 10, 0, ""), ev("Staff meeting", 8, 30, 9, 15, "")),
			want: []string{"Staff meeting overlaps Assembly: Assembly starts at 9am, before Staff meeting ends at 9:15am."}},
		{name: "a gap", kind: AdviceClash, now: evening,
			f: adviceFacts(mild(), "", ev("Staff meeting", 8, 30, 9, 15, ""), ev("Year 9 maths", 9, 30, 10, 15, ""))},

		// sunset
		{name: "dark by the end", kind: AdviceSunset, now: evening,
			f:    adviceFacts(mild(), "19:58", ev("Soccer training", 18, 30, 20, 30, "")),
			want: []string{"Sunset is at 7:58pm, so it'll be dark by the end of Soccer training."}},
		{name: "dark for an evening event", kind: AdviceSunset, now: evening,
			f:    adviceFacts(mild(), "19:58", ev("Trivia night", 20, 15, 22, 0, "")),
			want: []string{"Sunset is at 7:58pm, so it'll be dark for Trivia night at 8:15pm."}},
		{name: "late at night goes without saying", kind: AdviceSunset, now: evening,
			f: adviceFacts(mild(), "19:58", ev("London call", 23, 0, 23, 30, ""))},
		{name: "over before sunset", kind: AdviceSunset, now: evening,
			f: adviceFacts(mild(), "19:58", ev("Soccer training", 16, 0, 17, 30, ""))},
		{name: "a working day isn't an evening event", kind: AdviceSunset, now: evening,
			f: adviceFacts(mild(), "19:58", ev("Shift", 9, 0, 21, 0, ""))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, a := range Advise(tc.f, tc.p, tc.c, tc.now) {
				if tc.kind == "" || a.Kind == tc.kind {
					got = append(got, a.Text)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

// TestAdviceSectionsAndFields: each advice names the section it's said
// with, and its fields hold the values its text says.
func TestAdviceSectionsAndFields(t *testing.T) {
	f := adviceFacts(with(map[int]wx{7: {12, 10, 1}, 15: {22, 80, 3}}), "19:58",
		ev("Soccer training", 15, 0, 16, 0, ""), ev("Trivia night", 20, 0, 22, 0, ""))
	p := Profile{CommuteTime: "07:45"}
	adv := Advise(f, p, Comfort{}, evening)
	sections := map[string]string{}
	for _, a := range adv {
		sections[a.Kind] = a.Section
		for k, v := range a.Fields {
			if strings.HasSuffix(k, "_pct") || strings.HasSuffix(k, "_c") {
				if !strings.Contains(a.Text, v) {
					t.Errorf("%s: %s=%s isn't in %q", a.Kind, k, v, a.Text)
				}
			}
		}
	}
	want := map[string]string{AdviceRain: "weather", AdviceCommute: "weather", AdviceClothing: "weather", AdviceEvent: "cal", AdviceFree: "cal", AdviceSunset: "cal"}
	if !reflect.DeepEqual(sections, want) {
		t.Errorf("sections %v, want %v", sections, want)
	}
}

func TestComfortDefaults(t *testing.T) {
	if got := (Comfort{}).WithDefaults(); got != DefaultComfort() {
		t.Errorf("%+v", got)
	}
	if got := (Comfort{JacketBelowC: 15}).WithDefaults(); got.JacketBelowC != 15 || got.LayersSwingC != 10 {
		t.Errorf("%+v", got)
	}
	if d := DefaultComfort(); d.JacketBelowC != 18 || d.LayersSwingC != 10 {
		t.Errorf("%+v", d)
	}
}

// BSA-T07: the sentence the clothing question quotes, from the comfort.
func TestClothingAdvice(t *testing.T) {
	// 17 degrees at 7am, 21 the rest of the day
	f := adviceFacts(with(map[int]wx{7: {17, 0, 1}, 8: {17, 0, 1}}), "")
	if got := ClothingAdvice(f, Profile{}, Comfort{}, time.Time{}); !strings.Contains(got, "jacket") {
		t.Errorf("at the default 18: %q", got)
	}
	if got := ClothingAdvice(f, Profile{}, Comfort{JacketBelowC: 16}, time.Time{}); got != "" {
		t.Errorf("learned 16: %q", got)
	}
	// the profile's own temperature still wins over what's learned
	if got := ClothingAdvice(f, Profile{Clothing: "a jacket if under 18"}, Comfort{JacketBelowC: 16}, time.Time{}); !strings.Contains(got, "jacket") {
		t.Errorf("profile's 18 over learned 16: %q", got)
	}
}

// learn starts a learned temperature from these; it can't import briefing.
func TestLearnDefaultsAgree(t *testing.T) {
	d := DefaultComfort()
	if d.JacketBelowC != learn.DefaultJacketC || d.HotAtC != learn.DefaultHotC {
		t.Errorf("DefaultComfort %+v; learn starts from %v and %v", d, learn.DefaultJacketC, learn.DefaultHotC)
	}
}

// learnedTooWarm writes a card whose log has two too-warm answers and runs
// the learners on it, as a sync does.
func learnedTooWarm(t *testing.T, now time.Time) string {
	t.Helper()
	mount := t.TempDir()
	path := filepath.Join(mount, filepath.FromSlash(learn.LogPath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	log := learn.LogHeader + "\n" +
		"clothing\t1766520100\t2026-12-21\ttoo-warm\n" +
		"clothing\t1766606500\t2026-12-22\ttoo-warm\n"
	if err := os.WriteFile(path, []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, err := learn.Run(mount, now); err != nil || !r.Consumed {
		t.Fatalf("learn.Run: %+v %v", r, err)
	}
	return mount
}

// The card's preferences first; with no card, or one whose file can't be
// read, this computer's copy (BSA-T06's SaveCopy).
func TestLearnedComfort(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	if c := LearnedComfort(t.TempDir(), now); c != (Comfort{}) {
		t.Errorf("nothing learned: %+v", c)
	}
	mount := learnedTooWarm(t, now)
	want := Comfort{JacketBelowC: 16, HotAtC: 28}
	if c := LearnedComfort(mount, now); c != want {
		t.Errorf("from the card: %+v, want %+v", c, want)
	}
	if c := LearnedComfort("", now); c != (Comfort{}) {
		t.Errorf("no copy yet: %+v", c)
	}
	p, _, err := learn.Load(mount)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SaveCopy(); err != nil {
		t.Fatal(err)
	}
	if c := LearnedComfort("", now); c != want {
		t.Errorf("from this computer's copy: %+v, want %+v", c, want)
	}
	if err := os.WriteFile(filepath.Join(mount, filepath.FromSlash(learn.PrefsPath)), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := LearnedComfort(mount, now); c != want {
		t.Errorf("bad card file: %+v, want the copy %+v", c, want)
	}
}

// Through learn.Run, as the sync calls it: two too-warm answers and the
// next day's jacket advice is gone.
func TestLearnedComfortChangesAdvice(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	mount := learnedTooWarm(t, now)
	// a day out from 7am with a coldest hour of 17 degrees
	covers := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	var hours []Item
	for h := 0; h < 24; h++ {
		temp := "21"
		if h <= 9 {
			temp = "17"
		}
		hours = append(hours, Item{Time: covers.Add(time.Duration(h) * time.Hour),
			Fields: map[string]string{"hour": fmt.Sprintf("%02d:00", h), "temp_c": temp, "rain_pct": "0"}})
	}
	f := Facts{Covers: covers, Location: "UTC",
		Sections: []Section{{ID: "weather", Kind: KindWeather, Hours: hours}}}
	before := ClothingAdvice(f, Profile{}, Comfort{}, time.Time{})
	after := ClothingAdvice(f, Profile{}, LearnedComfort(mount, now), time.Time{})
	if !strings.Contains(before, "jacket") || after != "" {
		t.Errorf("advice before learning %q, after two too-warm %q (jacket now below 16)", before, after)
	}
}

// Event-weather advice is required (BSA-T16), said by what to take in
// any of its words.
func TestEventAdviceRequired(t *testing.T) {
	f := adviceFacts(with(map[int]wx{12: {31, 50, 7}}), "", ev("Fete", 12, 30, 13, 0, ""))
	for _, a := range Advise(f, Profile{}, Comfort{}, evening) {
		if a.Kind != AdviceEvent {
			continue
		}
		if !a.Required || !reflect.DeepEqual(a.Says, []string{"umbrella|jacket|raincoat|poncho|rain gear", "water|drink", "sunscreen|sunblock|sun cream|hat"}) {
			t.Errorf("%+v", a)
		}
		return
	}
	t.Error("no event advice")
}
