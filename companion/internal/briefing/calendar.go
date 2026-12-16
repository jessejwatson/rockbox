// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Calendar is the calendar source: the covered day's events from one or
// more ICS (iCalendar) URLs, recurring ones expanded (RRULE: daily,
// weekly, monthly and yearly, with BYDAY, BYMONTHDAY, BYMONTH, BYSETPOS,
// INTERVAL, COUNT and UNTIL; EXDATE; RDATE; moved or cancelled
// occurrences, RECURRENCE-ID). Times are in the briefing's time zone.
//
// Fields: title, date (2006-01-02), start and end (HH:MM, "" all day),
// all_day ("true"/"false"), location, calendar (which URL, by position:
// "1", "2", ...).
type Calendar struct{}

func (Calendar) Fetch(ctx context.Context, sc SectionConfig, env *Env, covers time.Time) (Section, error) {
	sec := Section{ID: sc.ID, Kind: sc.Kind, Title: sc.TitleOr(), Instruction: sc.Instruction}
	if len(sc.Calendars) == 0 {
		return sec, errors.New("no calendar: add an ICS URL (quaver briefing set " + sc.ID + " calendars URL)")
	}
	var all []occurrence
	var errs []string
	for i, u := range sc.Calendars {
		if strings.HasPrefix(u, "webcal://") {
			u = "https://" + strings.TrimPrefix(u, "webcal://")
		}
		b, err := get(ctx, env, u, 16<<20)
		if err != nil {
			errs = append(errs, fmt.Sprintf("calendar %d: %v", i+1, err))
			continue
		}
		evs, err := ParseICS(string(b), covers.Location())
		if err != nil {
			errs = append(errs, fmt.Sprintf("calendar %d: %v", i+1, err))
			continue
		}
		for _, o := range OnDay(evs, covers) {
			o.cal = strconv.Itoa(i + 1)
			all = append(all, o)
		}
	}
	if len(errs) == len(sc.Calendars) {
		return sec, errors.New(strings.Join(errs, "; "))
	}
	if len(errs) > 0 && env.Log != nil {
		env.Log.Warn("briefing: a calendar failed; the others are used", "section", sc.ID, "err", strings.Join(errs, "; "))
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].AllDay != all[j].AllDay {
			return all[i].AllDay
		}
		return all[i].Start.Before(all[j].Start)
	})
	loc := covers.Location()
	for _, o := range all {
		f := map[string]string{"title": o.Summary, "date": covers.Format("2006-01-02"), "all_day": strconv.FormatBool(o.AllDay),
			"calendar": o.cal}
		if o.Location != "" {
			f["location"] = o.Location
		}
		var text string
		if o.AllDay {
			f["start"], f["end"] = "", ""
			text = "All day: " + o.Summary
		} else {
			s, e := o.Start.In(loc), o.End.In(loc)
			f["start"], f["end"] = s.Format("15:04"), e.Format("15:04")
			switch {
			case !e.After(s):
				text = Spoken(s) + ": " + o.Summary
			case s.Before(covers): // from the day before
				text = "Until " + Spoken(e) + ": " + o.Summary
			case !e.Before(covers.AddDate(0, 0, 1)):
				text = "From " + Spoken(s) + ": " + o.Summary
			default:
				text = Spoken(s) + " to " + Spoken(e) + ": " + o.Summary
			}
		}
		if o.Location != "" {
			text += ", at " + o.Location
		}
		sec.Items = append(sec.Items, Item{Text: text + ".", Time: o.Start.In(loc), End: o.End.In(loc), URL: o.URL, Fields: f})
	}
	return sec, nil
}

// Event is a VEVENT.
type Event struct {
	UID, Summary, Location, URL, Status string
	Start, End                          time.Time
	AllDay                              bool
	RRule                               string
	ExDates, RDates                     []time.Time
	// RecurrenceID is the occurrence of the UID's series this one replaces.
	RecurrenceID time.Time
}

// occurrence is one time an event happens.
type occurrence struct {
	Event
	cal string
}

// ParseICS reads an iCalendar file's events. Floating times (no zone) are
// in loc.
func ParseICS(text string, loc *time.Location) ([]Event, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\n ", "")
	text = strings.ReplaceAll(text, "\n\t", "")
	if !strings.Contains(text, "BEGIN:VCALENDAR") {
		return nil, errors.New("not an iCalendar file")
	}
	var out []Event
	var ev *Event
	var dur string
	depth := 0 // inside a VEVENT's own components (VALARM)
	for _, line := range strings.Split(text, "\n") {
		name, params, value := icsLine(line)
		switch {
		case name == "BEGIN" && value == "VEVENT":
			ev, dur, depth = &Event{}, "", 0
			continue
		case ev == nil:
			continue
		case name == "BEGIN":
			depth++
			continue
		case name == "END" && value == "VEVENT":
			if ev.End.IsZero() {
				switch d, ok := icsDuration(dur); {
				case ok:
					ev.End = ev.Start.Add(d)
					if ev.AllDay && d%(24*time.Hour) == 0 {
						ev.End = ev.Start.AddDate(0, 0, int(d/(24*time.Hour)))
					}
				case ev.AllDay:
					ev.End = ev.Start.AddDate(0, 0, 1)
				default:
					ev.End = ev.Start
				}
			}
			if !ev.Start.IsZero() {
				out = append(out, *ev)
			}
			ev = nil
			continue
		case name == "END":
			depth--
			continue
		case depth > 0:
			continue
		}
		switch name {
		case "UID":
			ev.UID = value
		case "SUMMARY":
			ev.Summary = icsText(value)
		case "LOCATION":
			ev.Location = icsText(value)
		case "URL":
			ev.URL = value
		case "STATUS":
			ev.Status = strings.ToUpper(value)
		case "DTSTART":
			ev.Start, ev.AllDay = icsTime(value, params, loc)
		case "DTEND":
			ev.End, _ = icsTime(value, params, loc)
		case "DURATION":
			dur = value
		case "RRULE":
			ev.RRule = value
		case "RECURRENCE-ID":
			ev.RecurrenceID, _ = icsTime(value, params, loc)
		case "EXDATE", "RDATE":
			for _, v := range strings.Split(value, ",") {
				if t, _ := icsTime(v, params, loc); !t.IsZero() {
					if name == "EXDATE" {
						ev.ExDates = append(ev.ExDates, t)
					} else {
						ev.RDates = append(ev.RDates, t)
					}
				}
			}
		}
	}
	return out, nil
}

// icsLine splits "NAME;P=V;Q=\"a:b\":value".
func icsLine(line string) (name string, params map[string]string, value string) {
	line = strings.TrimRight(line, "\r")
	inQ, colon := false, -1
	for i, c := range line {
		if c == '"' {
			inQ = !inQ
		}
		if c == ':' && !inQ {
			colon = i
			break
		}
	}
	if colon < 0 {
		return "", nil, ""
	}
	head, value := line[:colon], line[colon+1:]
	parts := strings.Split(head, ";")
	name = strings.ToUpper(parts[0])
	params = map[string]string{}
	for _, p := range parts[1:] {
		if k, v, ok := strings.Cut(p, "="); ok {
			params[strings.ToUpper(k)] = strings.Trim(v, `"`)
		}
	}
	return name, params, value
}

// icsText unescapes a TEXT value.
func icsText(s string) string {
	r := strings.NewReplacer(`\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";", `\\`, `\`)
	return strings.TrimSpace(r.Replace(s))
}

// icsTime reads a DATE or DATE-TIME: UTC (Z), in TZID, or floating (loc).
func icsTime(v string, params map[string]string, loc *time.Location) (time.Time, bool) {
	v = strings.TrimSpace(v)
	if params["VALUE"] == "DATE" || len(v) == 8 {
		t, err := time.ParseInLocation("20060102", v, loc)
		if err != nil {
			return time.Time{}, false
		}
		return t, true
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse("20060102T150405Z", v)
		if err != nil {
			return time.Time{}, false
		}
		return t, false
	}
	tz := loc
	if id := params["TZID"]; id != "" {
		tz = tzFor(id, loc)
	}
	t, err := time.ParseInLocation("20060102T150405", v, tz)
	if err != nil {
		return time.Time{}, false
	}
	return t, false
}

// windowsZones are Outlook's zone names for the common IANA ones.
var windowsZones = map[string]string{
	"AUS Eastern Standard Time": "Australia/Sydney", "E. Australia Standard Time": "Australia/Brisbane",
	"Cen. Australia Standard Time": "Australia/Adelaide", "AUS Central Standard Time": "Australia/Darwin",
	"W. Australia Standard Time": "Australia/Perth", "Tasmania Standard Time": "Australia/Hobart",
	"New Zealand Standard Time": "Pacific/Auckland", "GMT Standard Time": "Europe/London",
	"W. Europe Standard Time": "Europe/Berlin", "Romance Standard Time": "Europe/Paris",
	"Central Europe Standard Time": "Europe/Budapest", "Eastern Standard Time": "America/New_York",
	"Central Standard Time": "America/Chicago", "Mountain Standard Time": "America/Denver",
	"Pacific Standard Time": "America/Los_Angeles", "UTC": "UTC", "Tokyo Standard Time": "Asia/Tokyo",
	"Singapore Standard Time": "Asia/Singapore", "India Standard Time": "Asia/Kolkata", "China Standard Time": "Asia/Shanghai",
}

// tzFor is a TZID's zone: an IANA name (also as the end of a longer id,
// "/mozilla.org/20050126_1/Europe/London"), a Windows name, else loc.
func tzFor(id string, loc *time.Location) *time.Location {
	id = strings.Trim(id, `"`)
	if l, err := time.LoadLocation(id); err == nil {
		return l
	}
	if w, ok := windowsZones[id]; ok {
		if l, err := time.LoadLocation(w); err == nil {
			return l
		}
	}
	parts := strings.Split(id, "/")
	for i := 1; i < len(parts); i++ {
		if l, err := time.LoadLocation(strings.Join(parts[i:], "/")); err == nil {
			return l
		}
	}
	return loc
}

// icsDuration reads "PT1H30M", "P1D", "P2W", "-PT15M".
func icsDuration(s string) (time.Duration, bool) {
	if s == "" {
		return 0, false
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimLeft(s, "+-")
	if !strings.HasPrefix(s, "P") {
		return 0, false
	}
	var d time.Duration
	n, inTime := 0, false
	for _, c := range s[1:] {
		switch {
		case c >= '0' && c <= '9':
			n = n*10 + int(c-'0')
		case c == 'T':
			inTime = true
		case c == 'W':
			d += time.Duration(n) * 7 * 24 * time.Hour
			n = 0
		case c == 'D':
			d += time.Duration(n) * 24 * time.Hour
			n = 0
		case c == 'H' && inTime:
			d += time.Duration(n) * time.Hour
			n = 0
		case c == 'M' && inTime:
			d += time.Duration(n) * time.Minute
			n = 0
		case c == 'S' && inTime:
			d += time.Duration(n) * time.Second
			n = 0
		default:
			return 0, false
		}
	}
	if neg {
		d = -d
	}
	return d, true
}

// OnDay is the occurrences of the events that overlap the day (midnight
// in its location to the next), recurring ones expanded, moved ones
// moved and cancelled ones left out.
func OnDay(evs []Event, day time.Time) []occurrence {
	dayEnd := day.AddDate(0, 0, 1)
	// moved or cancelled occurrences, by series and original start
	moved := map[string]bool{}
	for _, e := range evs {
		if !e.RecurrenceID.IsZero() {
			moved[e.UID+"|"+e.RecurrenceID.UTC().Format(time.RFC3339)] = true
		}
	}
	overlaps := func(e Event, s, end time.Time) bool {
		if e.AllDay {
			// dates: the event's days, as dates in the day's zone
			sd := time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, day.Location())
			ed := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, day.Location())
			if !ed.After(sd) {
				ed = sd.AddDate(0, 0, 1)
			}
			return sd.Before(dayEnd) && ed.After(day)
		}
		if !end.After(s) { // no length: at s
			return !s.Before(day) && s.Before(dayEnd)
		}
		return s.Before(dayEnd) && end.After(day)
	}
	var out []occurrence
	for _, e := range evs {
		if e.Status == "CANCELLED" {
			continue
		}
		length := e.End.Sub(e.Start)
		days := 0
		if e.AllDay {
			days = int(e.End.Sub(e.Start).Hours()/24 + 0.5)
		}
		add := func(s time.Time) {
			end := s.Add(length)
			if e.AllDay {
				end = s.AddDate(0, 0, max(days, 1))
			}
			if overlaps(e, s, end) {
				o := occurrence{Event: e}
				o.Start, o.End = s, end
				out = append(out, o)
			}
		}
		if e.RRule == "" || !e.RecurrenceID.IsZero() {
			add(e.Start)
			continue
		}
		// an occurrence long enough to reach the day can start before it
		from := day.Add(-length - 24*time.Hour)
		for _, s := range expand(e, from, dayEnd) {
			if moved[e.UID+"|"+s.UTC().Format(time.RFC3339)] {
				continue
			}
			add(s)
		}
	}
	return out
}

// rrule is a parsed RRULE.
type rrule struct {
	freq                string
	interval, count     int
	until               time.Time
	byDay               []byDay
	byMonthDay, byMonth []int
	bySetPos            []int
}

type byDay struct {
	n  int // 0: every; 1: first, -1: last
	wd time.Weekday
}

var weekdays = map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
	"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}

func parseRRule(s string, loc *time.Location) (rrule, error) {
	r := rrule{interval: 1}
	for _, part := range strings.Split(s, ";") {
		k, v, _ := strings.Cut(part, "=")
		switch strings.ToUpper(k) {
		case "FREQ":
			r.freq = strings.ToUpper(v)
		case "INTERVAL":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				r.interval = n
			}
		case "COUNT":
			r.count, _ = strconv.Atoi(v)
		case "UNTIL":
			r.until, _ = icsTime(v, nil, loc)
			if len(v) == 8 { // a date: the whole day
				r.until = r.until.AddDate(0, 0, 1).Add(-time.Second)
			}
		case "BYDAY":
			for _, d := range strings.Split(v, ",") {
				d = strings.ToUpper(strings.TrimSpace(d))
				if len(d) < 2 {
					continue
				}
				wd, ok := weekdays[d[len(d)-2:]]
				if !ok {
					continue
				}
				n, _ := strconv.Atoi(d[:len(d)-2])
				r.byDay = append(r.byDay, byDay{n, wd})
			}
		case "BYMONTHDAY", "BYMONTH", "BYSETPOS":
			var ns []int
			for _, x := range strings.Split(v, ",") {
				if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
					ns = append(ns, n)
				}
			}
			switch strings.ToUpper(k) {
			case "BYMONTHDAY":
				r.byMonthDay = ns
			case "BYMONTH":
				r.byMonth = ns
			default:
				r.bySetPos = ns
			}
		}
	}
	switch r.freq {
	case "DAILY", "WEEKLY", "MONTHLY", "YEARLY":
		return r, nil
	}
	return r, fmt.Errorf("RRULE frequency %q not supported", r.freq)
}

// expand is a recurring event's starts up to (not including) to, from
// about from on, with EXDATEs taken out and RDATEs added. COUNT counts from
// the first, as the RFC says (before EXDATEs).
func expand(e Event, from, to time.Time) []time.Time {
	loc := e.Start.Location()
	r, err := parseRRule(e.RRule, loc)
	if err != nil {
		return []time.Time{e.Start}
	}
	ex := map[int64]bool{}
	for _, x := range e.ExDates {
		ex[x.Unix()] = true
	}
	var out []time.Time
	n := 0
	keep := func(t time.Time) bool { // false: the series ended
		if t.Before(e.Start) {
			return true
		}
		if !r.until.IsZero() && t.After(r.until) {
			return false
		}
		n++
		if r.count > 0 && n > r.count {
			return false
		}
		if !t.Before(from) && t.Before(to) && !ex[t.Unix()] {
			out = append(out, t)
		}
		return !t.After(to)
	}
	s := e.Start
	at := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, s.Hour(), s.Minute(), s.Second(), 0, loc)
	}
	// periods: a long-running daily or weekly series skips ahead to near
	// from (COUNT needs every one counted, so not with COUNT)
	const maxPeriods = 200000
	switch r.freq {
	case "DAILY":
		start := 0
		if r.count == 0 && from.After(s) {
			start = int(from.Sub(s).Hours()/24) / r.interval * r.interval
		}
		for i := start; i < start+maxPeriods; i += r.interval {
			t := at(s.Year(), s.Month(), s.Day()+i)
			if len(r.byDay) > 0 && !hasWeekday(r.byDay, t.Weekday()) || len(r.byMonth) > 0 && !hasInt(r.byMonth, int(t.Month())) {
				if t.After(to) {
					break
				}
				continue
			}
			if !keep(t) {
				break
			}
		}
	case "WEEKLY":
		days := []time.Weekday{s.Weekday()}
		if len(r.byDay) > 0 {
			days = nil
			for _, b := range r.byDay {
				days = append(days, b.wd)
			}
		}
		// the week (from Monday) DTSTART is in
		wk := at(s.Year(), s.Month(), s.Day()-(int(s.Weekday())+6)%7)
		start := 0
		if r.count == 0 && from.After(s) {
			start = int(from.Sub(wk).Hours()/24/7) / r.interval * r.interval
		}
	weeks:
		for w := start; w < start+maxPeriods; w += r.interval {
			var ts []time.Time
			for _, d := range days {
				ts = append(ts, at(wk.Year(), wk.Month(), wk.Day()+7*w+(int(d)+6)%7))
			}
			sort.Slice(ts, func(i, j int) bool { return ts[i].Before(ts[j]) })
			for _, t := range ts {
				if !keep(t) {
					break weeks
				}
			}
		}
	case "MONTHLY":
	months:
		for i := 0; i < maxPeriods; i += r.interval {
			first := time.Date(s.Year(), s.Month()+time.Month(i), 1, 0, 0, 0, 0, loc)
			ts := monthDays(r, first, s, at)
			for _, t := range ts {
				if !keep(t) {
					break months
				}
			}
			if first.After(to) {
				break
			}
		}
	case "YEARLY":
		monthsOf := r.byMonth
		if len(monthsOf) == 0 {
			monthsOf = []int{int(s.Month())}
		}
	years:
		for i := 0; i < maxPeriods/12; i += r.interval {
			var ts []time.Time
			for _, m := range monthsOf {
				first := time.Date(s.Year()+i, time.Month(m), 1, 0, 0, 0, 0, loc)
				ts = append(ts, monthDays(r, first, s, at)...)
			}
			sort.Slice(ts, func(i, j int) bool { return ts[i].Before(ts[j]) })
			for _, t := range ts {
				if !keep(t) {
					break years
				}
			}
			if time.Date(s.Year()+i, 1, 1, 0, 0, 0, 0, loc).After(to) {
				break
			}
		}
	}
	for _, t := range e.RDates {
		if !t.Before(from) && t.Before(to) && !ex[t.Unix()] {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out
}

// monthDays are a month's occurrences (first is its first day): by
// BYMONTHDAY, by BYDAY (with ordinals: 2TU, -1FR; or every such day),
// with BYSETPOS, or DTSTART's day of the month.
func monthDays(r rrule, first, s time.Time, at func(int, time.Month, int) time.Time) []time.Time {
	y, m := first.Year(), first.Month()
	last := time.Date(y, m+1, 0, 0, 0, 0, 0, first.Location()).Day()
	var days []int
	switch {
	case len(r.byMonthDay) > 0:
		for _, d := range r.byMonthDay {
			if d < 0 {
				d = last + 1 + d
			}
			if d >= 1 && d <= last {
				days = append(days, d)
			}
		}
	case len(r.byDay) > 0:
		for _, b := range r.byDay {
			var match []int
			for d := 1; d <= last; d++ {
				if time.Date(y, m, d, 0, 0, 0, 0, first.Location()).Weekday() == b.wd {
					match = append(match, d)
				}
			}
			switch {
			case b.n == 0:
				days = append(days, match...)
			case b.n > 0 && b.n <= len(match):
				days = append(days, match[b.n-1])
			case b.n < 0 && -b.n <= len(match):
				days = append(days, match[len(match)+b.n])
			}
		}
	default:
		if s.Day() <= last {
			days = []int{s.Day()}
		}
	}
	sort.Ints(days)
	if len(r.bySetPos) > 0 && len(days) > 0 {
		var pick []int
		for _, p := range r.bySetPos {
			switch {
			case p > 0 && p <= len(days):
				pick = append(pick, days[p-1])
			case p < 0 && -p <= len(days):
				pick = append(pick, days[len(days)+p])
			}
		}
		sort.Ints(pick)
		days = pick
	}
	var out []time.Time
	for i, d := range days {
		if i > 0 && d == days[i-1] {
			continue
		}
		out = append(out, at(y, m, d))
	}
	return out
}

func hasWeekday(bs []byDay, wd time.Weekday) bool {
	for _, b := range bs {
		if b.wd == wd {
			return true
		}
	}
	return false
}

func hasInt(ns []int, n int) bool {
	for _, x := range ns {
		if x == n {
			return true
		}
	}
	return false
}
