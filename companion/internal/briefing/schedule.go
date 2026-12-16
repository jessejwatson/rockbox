// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Schedule is briefing.yaml's `schedule:` (DB-T07): make the briefing at
// a set time, on some days, besides at each sync, so a card left plugged
// in (charging overnight) has a fresh one in the morning.
//
//	schedule:
//	  at: "05:30"           # local time (the briefing's zone); "" or "off": no schedule
//	  days: [mon, tue, wed, thu, fri]   # none: every day
//
// A scheduled run's briefing covers that day (the cutoff hour doesn't
// apply).
type Schedule struct {
	At   string   `yaml:"at,omitempty"`
	Days []string `yaml:"days,omitempty"`
}

// CatchUp is how late a missed run is still made (the computer was asleep
// or off at the time).
const CatchUp = 2 * time.Hour

// HoldFor: a sync with a scheduled run due within this holds the card for
// it: unmounted (safe to unplug) but not ejected, so the run can mount it
// again, put the briefing on it and eject it. (The player can't take an
// ejected card back without being plugged in again.)
const HoldFor = 24 * time.Hour

// dayNames are the days' names, as in briefing.yaml.
var dayNames = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// ScheduleOf is the config's schedule (its Settings decoded).
func (c *Config) ScheduleOf() (Schedule, error) {
	var s Schedule
	if err := c.Schedule.Decode(&s); err != nil {
		return s, fmt.Errorf("briefing.yaml: schedule: %w", err)
	}
	if strings.EqualFold(s.At, "off") {
		s.At = ""
	}
	return s, s.Validate()
}

// SetSchedule writes the schedule into the config (off: removed),
// keeping any other keys under schedule:.
func (c *Config) SetSchedule(s Schedule) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if c.Schedule == nil {
		c.Schedule = Settings{}
	}
	delete(c.Schedule, "at")
	delete(c.Schedule, "days")
	if s.On() {
		c.Schedule["at"] = s.At
		if len(s.Days) > 0 && len(s.Days) < 7 {
			days := make([]any, len(s.Days))
			for i, d := range s.Days {
				days[i] = d
			}
			c.Schedule["days"] = days
		}
	}
	if len(c.Schedule) == 0 {
		c.Schedule = nil
	}
	return nil
}

// On reports whether there's a schedule.
func (s Schedule) On() bool { return s.At != "" }

// Validate checks the time and the days.
func (s Schedule) Validate() error {
	if !s.On() {
		return nil
	}
	if _, _, err := s.clock(); err != nil {
		return err
	}
	for _, d := range s.Days {
		if dayIndex(d) < 0 {
			return fmt.Errorf("schedule: %q isn't a day (mon, tue, ...)", d)
		}
	}
	return nil
}

func (s Schedule) clock() (h, m int, err error) {
	t, err := time.Parse("15:04", s.At)
	if err != nil {
		return 0, 0, fmt.Errorf("schedule: at %q: a time like 05:30", s.At)
	}
	return t.Hour(), t.Minute(), nil
}

func dayIndex(d string) int {
	d = strings.ToLower(strings.TrimSpace(d))
	if len(d) < 3 {
		return -1
	}
	for i, n := range fullDayNames { // mon, tues, thur, thursday; not monkey
		if strings.HasPrefix(n, d) {
			return i
		}
	}
	return -1
}

var fullDayNames = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

// on reports whether the schedule runs on a weekday.
func (s Schedule) on(wd time.Weekday) bool {
	if len(s.Days) == 0 {
		return true
	}
	for _, d := range s.Days {
		if dayIndex(d) == int(wd) {
			return true
		}
	}
	return false
}

// slotOn is the run on a day (any time that day), in loc. A time skipped
// by daylight saving (02:30 on the day clocks go forward) is the moment
// after the jump.
func (s Schedule) slotOn(day time.Time, loc *time.Location) time.Time {
	h, m, _ := s.clock()
	d := day.In(loc)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, loc)
}

// Next is the first run after t (zero: no schedule).
func (s Schedule) Next(t time.Time, loc *time.Location) time.Time {
	if !s.On() || s.Validate() != nil {
		return time.Time{}
	}
	t = t.Round(0) // wall clock: a computer asleep has missed time
	for i := 0; i <= 7; i++ {
		d := t.In(loc).AddDate(0, 0, i)
		if !s.on(d.Weekday()) {
			continue
		}
		if at := s.slotOn(d, loc); at.After(t) {
			return at
		}
	}
	return time.Time{}
}

// Due is the run to make now: the latest one at or before now, if it's
// after last (the last run made) and no more than CatchUp ago. ok false:
// none (not yet, made, or missed by too much).
func (s Schedule) Due(now, last time.Time, loc *time.Location) (time.Time, bool) {
	if !s.On() || s.Validate() != nil {
		return time.Time{}, false
	}
	now = now.Round(0)
	for i := 0; i <= 7; i++ {
		d := now.In(loc).AddDate(0, 0, -i)
		if !s.on(d.Weekday()) {
			continue
		}
		at := s.slotOn(d, loc)
		if at.After(now) {
			continue
		}
		if !at.After(last) || now.Sub(at) > CatchUp {
			return time.Time{}, false
		}
		return at, true
	}
	return time.Time{}, false
}

// ParseDays reads `--days`: "mon-fri", "mon,wed,fri", "sat-sun",
// "weekdays", "weekends", "every day" or "all" (none: every day).
func ParseDays(s string) ([]string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "all", "every day", "everyday", "daily":
		return nil, nil
	case "weekdays":
		s = "mon-fri"
	case "weekends", "weekend":
		s = "sat-sun"
	}
	seen := map[int]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		from, to, isRange := strings.Cut(part, "-")
		a, b := dayIndex(from), dayIndex(to)
		if !isRange {
			b = a
		}
		if a < 0 || b < 0 {
			return nil, fmt.Errorf("%q: days are mon, tue, wed, thu, fri, sat, sun (or a range: mon-fri)", part)
		}
		for i := a; ; i = (i + 1) % 7 {
			seen[i] = true
			if i == b {
				break
			}
		}
	}
	if len(seen) == 0 {
		return nil, errors.New("no days")
	}
	if len(seen) == 7 {
		return nil, nil
	}
	var out []string
	for _, i := range []int{1, 2, 3, 4, 5, 6, 0} { // Monday first
		if seen[i] {
			out = append(out, dayNames[i])
		}
	}
	return out, nil
}

// String is the schedule in words: "05:30 on mon–fri", "05:30 every day",
// "off".
func (s Schedule) String() string {
	if !s.On() {
		return "off"
	}
	if len(s.Days) == 0 || len(s.Days) == 7 {
		return s.At + " every day"
	}
	return s.At + " on " + strings.Join(s.Days, ", ")
}
