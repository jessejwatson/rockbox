// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Advice is a conclusion drawn across the facts (BSA-T01): rain while
// an event is on, the weather when the user leaves, what to wear. A small
// model is bad at combining sections, so Go works these out and the
// writers only say them: the AI writer gets them in its prompt as
// "advice", the template writer reads them out with their section.
type Advice struct {
	// Section is the id of the section the advice is said with ("weather",
	// "calendar").
	Section string `json:"section"`
	// Kind is what it's about: AdviceRain, AdviceCommute, ...
	Kind string `json:"kind"`
	// Text is the advice as a plain spoken sentence.
	Text string `json:"text"`
	// Fields are its values ("rain_peak_pct": "80"), facts for the AI
	// writer's fact check like an Item's.
	Fields map[string]string `json:"fields,omitempty"`
	// Required advice must be said (BSA-T10): the rain window, the
	// commute, and an event's weather (BSA-T16). The AI writer's check asks again for a section whose text
	// leaves it out, then has the template say that section.
	Required bool `json:"required,omitempty"`
	// Says are the values that show the advice was said, from Fields
	// ("15:00", "80"): a time is found however it's written ("3 pm"), a
	// number as a number, words in any case; "a|b" is either.
	Says []string `json:"says,omitempty"`
}

// The kinds of advice (Advice.Kind).
const (
	AdviceRain     = "rain"     // the rain window: when it starts, peaks and eases
	AdviceCommute  = "commute"  // the weather when they leave, and when they head home
	AdviceClothing = "clothing" // jacket, layers, dressing light
	AdviceEvent    = "event"    // an event in rain, heat or high UV
	AdviceFree     = "free"     // free time before the first event
	AdviceClash    = "clash"    // back-to-back or overlapping events
	AdviceSunset   = "sunset"   // dark before an evening event ends
)

// Comfort is the user's temperatures and thresholds for advice. A zero
// field means its default (DefaultComfort). A later task fills it from
// what the player learns; the profile's Clothing text still wins where it
// gives a temperature ("a jacket if under 15").
type Comfort struct {
	// JacketBelowC: a jacket when it's colder than this while they're out.
	JacketBelowC float64 `yaml:"jacket_below_c,omitempty" json:"jacket_below_c,omitempty"`
	// LayersSwingC: layers when the day's lowest and highest (while
	// they're out) are at least this far apart.
	LayersSwingC float64 `yaml:"layers_swing_c,omitempty" json:"layers_swing_c,omitempty"`
	// HotAtC: hot from this temperature (water, dressing light).
	HotAtC float64 `yaml:"hot_at_c,omitempty" json:"hot_at_c,omitempty"`
	// UVHighAt: sunscreen from this UV index.
	UVHighAt float64 `yaml:"uv_high_at,omitempty" json:"uv_high_at,omitempty"`
	// RainPct: rain counts as likely from this chance.
	RainPct float64 `yaml:"rain_pct,omitempty" json:"rain_pct,omitempty"`
}

// DefaultComfort is the comfort used until the player learns the user's.
func DefaultComfort() Comfort {
	return Comfort{JacketBelowC: 18, LayersSwingC: 10, HotAtC: 30, UVHighAt: 6, RainPct: 40}
}

// WithDefaults is c with its zero fields set to DefaultComfort's.
func (c Comfort) WithDefaults() Comfort {
	d := DefaultComfort()
	set := func(v *float64, def float64) {
		if *v == 0 {
			*v = def
		}
	}
	set(&c.JacketBelowC, d.JacketBelowC)
	set(&c.LayersSwingC, d.LayersSwingC)
	set(&c.HotAtC, d.HotAtC)
	set(&c.UVHighAt, d.UVHighAt)
	set(&c.RainPct, d.RainPct)
	return c
}

// The hours of the day advice looks at when they're out: from the leave
// time (or dayStart) to dayEnd.
const (
	dayStart = 7
	dayEnd   = 21
)

// FreeFromHour: a first event at or after this hour is worth "you're free
// until".
const FreeFromHour = 10

// Advise works out the advice for a briefing made at now. It uses the
// first weather section's hours (Section.Hours, else its items with an
// hour) and the calendar sections' timed events; on a dry day with no
// events it's empty. Hours and events already past (when the briefing is
// for today) are left out.
func Advise(f Facts, p Profile, c Comfort, now time.Time) []Advice {
	c = c.WithDefaults()
	if t, ok := clothingThreshold(p.Clothing); ok {
		c.JacketBelowC = t
	}
	loc := f.Covers.Location()
	if l, err := time.LoadLocation(f.Location); err == nil && f.Location != "" {
		loc = l
	}
	covers := f.Covers.In(loc)
	if !now.IsZero() {
		now = now.In(loc)
	}
	past := func(t time.Time) bool { return !now.IsZero() && t.Before(now) }

	var wsec *Section
	var cals []Section
	for i, s := range f.Sections {
		switch s.Kind {
		case KindWeather:
			if wsec == nil {
				wsec = &f.Sections[i]
			}
		case KindCalendar:
			cals = append(cals, s)
		}
	}
	var hrs []hour
	var day map[string]string
	if wsec != nil {
		hrs = hoursOf(*wsec, covers)
		for _, it := range wsec.Items {
			if it.Fields["hour"] == "" {
				day = it.Fields
				break
			}
		}
	}
	// hours not yet past (the current one counts)
	var ahead []hour
	for _, h := range hrs {
		if !past(h.t.Add(time.Hour)) {
			ahead = append(ahead, h)
		}
	}

	var out []Advice
	if wsec != nil {
		if a, ok := rainWindow(wsec.ID, ahead, c); ok {
			out = append(out, a)
		}
		out = append(out, commute(wsec.ID, p, covers, hrs, c, past)...)
		if a, ok := clothing(wsec.ID, p, covers, ahead, c); ok {
			out = append(out, a)
		}
	}
	for _, s := range cals {
		evs := eventsOf(s, past)
		out = append(out, freeUntil(s.ID, evs, now, covers)...)
		out = append(out, clashes(s.ID, evs)...)
		for _, e := range evs {
			if a, ok := eventWeather(s.ID, e, hrs, c); ok {
				out = append(out, a)
			}
		}
		if day != nil {
			out = append(out, sunset(s.ID, evs, day["sunset"], covers)...)
		}
	}
	return out
}

// hour is one hour's weather; NaN for a value the facts don't give.
type hour struct {
	t              time.Time
	temp, rain, uv float64
}

func (h hour) at() string     { return h.t.Format("15:04") }
func (h hour) spoken() string { return Spoken(h.t) }

// hoursOf are a weather section's hours, in order: Hours when the source
// fetched them all, else the items with an hour.
func hoursOf(s Section, covers time.Time) []hour {
	src := s.Hours
	if len(src) == 0 {
		src = s.Items
	}
	var out []hour
	for _, it := range src {
		hf := it.Fields["hour"]
		if hf == "" {
			continue
		}
		t := it.Time
		if t.IsZero() {
			var ok bool
			if t, ok = clock(covers, hf); !ok {
				continue
			}
		}
		out = append(out, hour{t: t.In(covers.Location()), temp: fieldNum(it.Fields, "temp_c"), rain: fieldNum(it.Fields, "rain_pct"), uv: fieldNum(it.Fields, "uv")})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].t.Before(out[j].t) })
	return out
}

// hourAt is the hour t falls in, else the latest hour before it within
// three hours (the six key hours only), else none.
func hourAt(hrs []hour, t time.Time) (hour, bool) {
	var best hour
	ok := false
	for _, h := range hrs {
		if h.t.After(t) {
			break
		}
		if t.Sub(h.t) < 3*time.Hour {
			best, ok = h, true
		}
	}
	return best, ok
}

// hoursDuring are the hours from the one start falls in to end.
func hoursDuring(hrs []hour, start, end time.Time) []hour {
	var out []hour
	first, ok := hourAt(hrs, start)
	if ok {
		out = append(out, first)
	}
	for _, h := range hrs {
		if h.t.After(start) && h.t.Before(end) && (!ok || h.t.After(first.t)) {
			out = append(out, h)
		}
	}
	return out
}

// rainWindow: when rain first becomes likely, its peak, and when it eases.
func rainWindow(sec string, hrs []hour, c Comfort) (Advice, bool) {
	from := -1
	for i, h := range hrs {
		if h.rain >= c.RainPct {
			from = i
			break
		}
	}
	if from < 0 {
		return Advice{}, false
	}
	peak, until := hrs[from], -1
	for i := from; i < len(hrs); i++ {
		if hrs[i].rain < c.RainPct {
			until = i
			break
		}
		if hrs[i].rain > peak.rain {
			peak = hrs[i]
		}
	}
	f := map[string]string{"rain_from": hrs[from].at(), "rain_peak_pct": num(peak.rain), "rain_peak_hour": peak.at()}
	text := "Rain is likely from " + hrs[from].spoken()
	if peak.t.Equal(hrs[from].t) {
		text += fmt.Sprintf(", %s%% chance", num(peak.rain))
	} else {
		text += fmt.Sprintf(", peaking at %s%% around %s", num(peak.rain), peak.spoken())
	}
	if until >= 0 {
		f["rain_until"] = hrs[until].at()
		text += ", easing by " + hrs[until].spoken() + "."
	} else {
		text += ", for the rest of the day."
	}
	return Advice{Section: sec, Kind: AdviceRain, Text: text, Fields: f, Required: true, Says: []string{f["rain_from"], f["rain_peak_pct"]}}, true
}

// commute: the weather when they leave (Profile.CommuteTime) and when
// they head home (the end of WorkHours), with what to take.
func commute(sec string, p Profile, covers time.Time, hrs []hour, c Comfort, past func(time.Time) bool) []Advice {
	var out []Advice
	trip := func(when, lead string, key string) {
		t, ok := clock(covers, when)
		if !ok || past(t) {
			return
		}
		h, ok := hourAt(hrs, t)
		if !ok || math.IsNaN(h.temp) {
			return
		}
		f := map[string]string{key: t.Format("15:04"), "temp_c": num(h.temp)}
		text := fmt.Sprintf("%s at %s it'll be %s degrees", lead, Spoken(t), num(h.temp))
		if !math.IsNaN(h.rain) {
			f["rain_pct"] = num(h.rain)
			text += fmt.Sprintf(" with %s %s%% chance of rain", aOrAn(num(h.rain)), num(h.rain))
		}
		var take []string
		if h.rain >= c.RainPct {
			take = append(take, "a rain jacket")
		} else if h.temp < c.JacketBelowC {
			take = append(take, "a jacket")
		}
		if len(take) > 0 {
			text += ": take " + list(take)
		}
		out = append(out, Advice{Section: sec, Kind: AdviceCommute, Text: text + ".", Fields: f, Required: true, Says: []string{f[key]}})
	}
	how := ""
	switch m := strings.ToLower(strings.TrimSpace(p.Commute)); m {
	case "bike", "train", "bus", "car", "tram", "ferry", "scooter":
		how = " by " + m
	case "walk", "walking", "on foot":
		how = " on foot"
	}
	if p.CommuteTime != "" {
		trip(p.CommuteTime, "When you leave"+how, "leaves_at")
	}
	if _, end, ok := strings.Cut(p.WorkHours, "-"); ok && p.CommuteTime != "" {
		trip(strings.TrimSpace(end), "Heading home", "home_at")
	}
	return out
}

// clothing: from the coldest and warmest hours while they're out.
func clothing(sec string, p Profile, covers time.Time, hrs []hour, c Comfort) (Advice, bool) {
	from := dayStart
	if t, ok := clock(covers, p.CommuteTime); ok {
		from = t.Hour()
	}
	var lo, hi hour
	n := 0
	for _, h := range hrs {
		if h.t.Hour() < from || h.t.Hour() > dayEnd || math.IsNaN(h.temp) {
			continue
		}
		if n == 0 || h.temp < lo.temp {
			lo = h
		}
		if n == 0 || h.temp > hi.temp {
			hi = h
		}
		n++
	}
	if n == 0 {
		return Advice{}, false
	}
	f := map[string]string{"coldest_c": num(lo.temp), "coldest_hour": lo.at(), "warmest_c": num(hi.temp), "warmest_hour": hi.at()}
	cold := lo.temp < c.JacketBelowC
	swing := hi.temp-lo.temp >= c.LayersSwingC
	hot := hi.temp >= c.HotAtC
	var text string
	switch {
	case swing && cold:
		text = fmt.Sprintf("Wear layers with a jacket: %s degrees at %s, up to %s by %s.", num(lo.temp), lo.spoken(), num(hi.temp), hi.spoken())
	case swing:
		text = fmt.Sprintf("Wear layers: %s degrees at %s, up to %s by %s.", num(lo.temp), lo.spoken(), num(hi.temp), hi.spoken())
	case cold:
		text = fmt.Sprintf("Take a jacket: it's %s degrees at %s.", num(lo.temp), lo.spoken())
		if hi.temp < c.JacketBelowC {
			text = fmt.Sprintf("Take a jacket: it only reaches %s degrees.", num(hi.temp))
		}
	case hot:
		text = fmt.Sprintf("Dress light: it reaches %s degrees by %s.", num(hi.temp), hi.spoken())
	default:
		return Advice{}, false
	}
	return Advice{Section: sec, Kind: AdviceClothing, Text: text, Fields: f}, true
}

// event is a timed calendar event.
type event struct {
	title, where string
	start, end   time.Time
}

// eventsOf are a calendar section's timed events not yet over, by start.
func eventsOf(s Section, past func(time.Time) bool) []event {
	var out []event
	for _, it := range s.Items {
		if it.Fields["all_day"] == "true" || it.Time.IsZero() {
			continue
		}
		end := it.End
		if end.IsZero() || end.Before(it.Time) {
			end = it.Time
		}
		if past(end) {
			continue
		}
		title := it.Fields["title"]
		if title == "" {
			title = strings.TrimSuffix(it.Text, ".")
		}
		out = append(out, event{title: title, where: it.Fields["location"], start: it.Time, end: end})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].start.Before(out[j].start) })
	return out
}

// takeWords are the ways of saying what to take, for Advice.Says.
var takeWords = map[string]string{
	"umbrella":  "umbrella|jacket|raincoat|poncho|rain gear",
	"water":     "water|drink",
	"sunscreen": "sunscreen|sunblock|sun cream|hat",
}

// online: an event with nowhere to go to (no weather advice for it).
var online = regexp.MustCompile(`(?i)zoom|teams|meet\.google|online|webex|https?://`)

// eventWeather: rain, heat or high UV while an event is on, and what to take.
func eventWeather(sec string, e event, hrs []hour, c Comfort) (Advice, bool) {
	if online.MatchString(e.where) {
		return Advice{}, false
	}
	during := hoursDuring(hrs, e.start, e.end)
	if len(during) == 0 {
		return Advice{}, false
	}
	rain, temp, uv := math.NaN(), math.NaN(), math.NaN()
	for _, h := range during {
		rain, temp, uv = maxNaN(rain, h.rain), maxNaN(temp, h.temp), maxNaN(uv, h.uv)
	}
	f := map[string]string{"title": e.title, "start": e.start.Format("15:04")}
	var facts, take []string
	if rain >= c.RainPct {
		f["rain_pct"] = num(rain)
		facts = append(facts, num(rain)+"% chance of rain")
		take = append(take, "an umbrella")
	}
	if temp >= c.HotAtC {
		f["temp_c"] = num(temp)
		facts = append(facts, num(temp)+" degrees")
		take = append(take, "water")
	}
	if uv >= c.UVHighAt {
		f["uv"] = num(uv)
		facts = append(facts, "UV index "+num(uv))
		take = append(take, "sunscreen")
	}
	if len(facts) == 0 {
		return Advice{}, false
	}
	text := fmt.Sprintf("%s at %s: %s, so take %s.", e.title, Spoken(e.start), list(facts), list(take))
	// required (BSA-T16): said when what to take is, in any of its words
	var says []string
	for _, t := range take {
		says = append(says, takeWords[t[strings.LastIndexByte(t, ' ')+1:]])
	}
	return Advice{Section: sec, Kind: AdviceEvent, Text: text, Fields: f, Required: true, Says: says}, true
}

// freeUntil: the morning free before a first event at FreeFromHour or later.
func freeUntil(sec string, evs []event, now, covers time.Time) []Advice {
	if len(evs) == 0 {
		return nil
	}
	first := evs[0]
	if first.start.Hour() < FreeFromHour || !sameDay(first.start, covers) {
		return nil
	}
	if !now.IsZero() && sameDay(now, covers) && now.Hour() >= FreeFromHour {
		return nil // it's already late in the morning
	}
	return []Advice{{Section: sec, Kind: AdviceFree,
		Text:   fmt.Sprintf("You're free until %s, when %s starts.", Spoken(first.start), first.title),
		Fields: map[string]string{"title": first.title, "start": first.start.Format("15:04")}}}
}

// clashes: events that run straight into the next, or overlap it.
func clashes(sec string, evs []event) []Advice {
	var out []Advice
	for i := 1; i < len(evs); i++ {
		a, b := evs[i-1], evs[i]
		if a.end.Equal(a.start) {
			continue
		}
		f := map[string]string{"title": a.title, "end": a.end.Format("15:04"), "next": b.title, "next_start": b.start.Format("15:04")}
		switch {
		case b.start.Before(a.end):
			out = append(out, Advice{Section: sec, Kind: AdviceClash, Fields: f,
				Text: fmt.Sprintf("%s overlaps %s: %s starts at %s, before %s ends at %s.", a.title, b.title, b.title, Spoken(b.start), a.title, Spoken(a.end))})
		case b.start.Equal(a.end):
			out = append(out, Advice{Section: sec, Kind: AdviceClash, Fields: f,
				Text: fmt.Sprintf("%s runs straight into %s at %s.", a.title, b.title, Spoken(b.start))})
		}
	}
	return out
}

// sunset: dark before an evening event ends: one that starts from three
// hours before sunset to an hour after (later, dark goes without saying).
func sunset(sec string, evs []event, at string, covers time.Time) []Advice {
	set, ok := clock(covers, at)
	if !ok {
		return nil
	}
	var out []Advice
	for _, e := range evs {
		if !e.end.After(set) || e.start.Before(set.Add(-3*time.Hour)) || e.start.After(set.Add(time.Hour)) {
			continue
		}
		f := map[string]string{"sunset": set.Format("15:04"), "title": e.title, "start": e.start.Format("15:04")}
		text := fmt.Sprintf("Sunset is at %s, so it'll be dark by the end of %s.", Spoken(set), e.title)
		if !e.start.Before(set) {
			text = fmt.Sprintf("Sunset is at %s, so it'll be dark for %s at %s.", Spoken(set), e.title, Spoken(e.start))
		}
		out = append(out, Advice{Section: sec, Kind: AdviceSunset, Text: text, Fields: f})
	}
	return out
}

var underRe = regexp.MustCompile(`(?i)(?:under|below|less than|colder than|<)\s*(-?\d+(?:\.\d+)?)`)

// clothingThreshold is the jacket temperature in the profile's clothing
// text ("a jacket if under 15"), if it gives one.
func clothingThreshold(s string) (float64, bool) {
	m := underRe.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	return v, err == nil
}

// clock is "HH:MM" on the covered day.
func clock(day time.Time, s string) (time.Time, bool) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location()), true
}

// aOrAn is the article for a number as it's said: "an 80%", "a 70%".
func aOrAn(n string) string {
	if strings.HasPrefix(n, "8") || n == "11" || n == "18" {
		return "an"
	}
	return "a"
}

func fieldNum(f map[string]string, k string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSuffix(f[k], "%"), 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

func maxNaN(a, b float64) float64 {
	switch {
	case math.IsNaN(a):
		return b
	case math.IsNaN(b):
		return a
	}
	return math.Max(a, b)
}

func sameDay(a, b time.Time) bool {
	b = b.In(a.Location())
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// ClothingAdvice is the briefing's clothing advice sentence (AdviceClothing)
// for f, "" if Advise gives none: what the player's clothing question
// quotes (BSA-T07).
func ClothingAdvice(f Facts, p Profile, c Comfort, now time.Time) string {
	for _, a := range Advise(f, p, c, now) {
		if a.Kind == AdviceClothing {
			return a.Text
		}
	}
	return ""
}
