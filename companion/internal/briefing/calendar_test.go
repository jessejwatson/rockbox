// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"context"
	"strings"
	"testing"
	"time"
)

// covers is Friday 18 December 2026 in Sydney (AEDT, UTC+11).
const testICS = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:test\r\n" +
	// a one-off, in UTC: 22:30Z on the 17th is 9:30 on the 18th in Sydney
	"BEGIN:VEVENT\r\nUID:one\r\nSUMMARY:Dentist\r\nDTSTART:20261217T223000Z\r\nDTEND:20261217T230000Z\r\nLOCATION:Hunter St\\, Newcastle\r\nEND:VEVENT\r\n" +
	// weekly on Mon/Wed/Fri at 8:00 Sydney time, from November
	"BEGIN:VEVENT\r\nUID:standup\r\nSUMMARY:Stand-up\r\nDTSTART;TZID=Australia/Sydney:20261102T080000\r\nDURATION:PT15M\r\nRRULE:FREQ=WEEKLY;BYDAY=MO,WE,FR\r\n" +
	"BEGIN:VALARM\r\nSUMMARY:not this\r\nTRIGGER:-PT5M\r\nEND:VALARM\r\nEND:VEVENT\r\n" +
	// daily at 12:00 London time: 12:00 GMT on the 18th is 23:00 on the 18th in Sydney
	"BEGIN:VEVENT\r\nUID:london\r\nSUMMARY:London call\r\nDTSTART;TZID=/mozilla.org/20050126_1/Europe/London:20261201T120000\r\nDTEND;TZID=Europe/London:20261201T123000\r\nRRULE:FREQ=DAILY;COUNT=30\r\nEND:VEVENT\r\n" +
	// weekly on Fridays, but the 18th's is cancelled (EXDATE)
	"BEGIN:VEVENT\r\nUID:gym\r\nSUMMARY:Gym\r\nDTSTART;TZID=Australia/Sydney:20261204T063000\r\nDTEND;TZID=Australia/Sydney:20261204T073000\r\nRRULE:FREQ=WEEKLY\r\nEXDATE;TZID=Australia/Sydney:20261218T063000\r\nEND:VEVENT\r\n" +
	// the third Friday of each month, moved on the 18th to 16:00 (RECURRENCE-ID)
	"BEGIN:VEVENT\r\nUID:review\r\nSUMMARY:Monthly review\r\nDTSTART;TZID=AUS Eastern Standard Time:20260918T140000\r\nDTEND;TZID=AUS Eastern Standard Time:20260918T150000\r\nRRULE:FREQ=MONTHLY;BYDAY=3FR\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:review\r\nRECURRENCE-ID;TZID=AUS Eastern Standard Time:20261218T140000\r\nSUMMARY:Monthly review (moved)\r\nDTSTART;TZID=Australia/Sydney:20261218T160000\r\nDTEND;TZID=Australia/Sydney:20261218T170000\r\nEND:VEVENT\r\n" +
	// all day, two days
	"BEGIN:VEVENT\r\nUID:conf\r\nSUMMARY:Conference\r\nDTSTART;VALUE=DATE:20261217\r\nDTEND;VALUE=DATE:20261219\r\nEND:VEVENT\r\n" +
	// yearly birthday
	"BEGIN:VEVENT\r\nUID:bday\r\nSUMMARY:Sam's birthday\r\nDTSTART;VALUE=DATE:19901218\r\nRRULE:FREQ=YEARLY\r\nEND:VEVENT\r\n" +
	// a series that ended (UNTIL), one cancelled, one on another day, and a folded line
	"BEGIN:VEVENT\r\nUID:old\r\nSUMMARY:Old class\r\nDTSTART:20260101T010000Z\r\nDTEND:20260101T020000Z\r\nRRULE:FREQ=DAILY;UNTIL=20260301T000000Z\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:cx\r\nSUMMARY:Cancelled\r\nSTATUS:CANCELLED\r\nDTSTART;TZID=Australia/Sydney:20261218T100000\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:other\r\nSUMMARY:Another day\r\nDTSTART;TZID=Australia/Sydney:20261219T100000\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:every2\r\nSUMMARY:Every second\r\n  day\r\nDTSTART;TZID=Australia/Sydney:20261202T170000\r\nDTEND;TZID=Australia/Sydney:20261202T173000\r\nRRULE:FREQ=DAILY;INTERVAL=2\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:every3\r\nSUMMARY:Every third\r\nDTSTART;TZID=Australia/Sydney:20261202T180000\r\nRRULE:FREQ=DAILY;INTERVAL=3\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:lastfri\r\nSUMMARY:Last weekday\r\nDTSTART;TZID=Australia/Sydney:20261030T190000\r\nRRULE:FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1\r\nEND:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

func TestCalendar(t *testing.T) {
	w := newWorld(t)
	w.ics["/cal.ics"] = testICS
	sc := SectionConfig{ID: "cal", Kind: KindCalendar, Calendars: []string{w.URL + "/cal.ics", w.URL + "/gone.ics"}}
	sec, err := Calendar{}.Fetch(context.Background(), sc, w.env(), covers)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range sec.Items {
		got = append(got, it.Fields["start"]+" "+it.Fields["title"])
	}
	want := []string{
		" Conference", " Sam's birthday",
		"08:00 Stand-up", "09:30 Dentist", "16:00 Monthly review (moved)", "17:00 Every second day", "23:00 London call",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	d := sec.Items[3]
	if d.Text != "9:30am to 10am: Dentist, at Hunter St, Newcastle." || d.Fields["end"] != "10:00" || d.Fields["location"] != "Hunter St, Newcastle" ||
		d.Fields["all_day"] != "false" || d.Fields["calendar"] != "1" {
		t.Fatalf("%+v", d)
	}
	if sec.Items[0].Text != "All day: Conference." || sec.Items[0].Fields["all_day"] != "true" {
		t.Fatalf("%+v", sec.Items[0])
	}
	// every calendar failing fails the section
	sc.Calendars = []string{w.URL + "/gone.ics"}
	if _, err := (Calendar{}).Fetch(context.Background(), sc, w.env(), covers); err == nil {
		t.Fatal("no error")
	}
}

// The last weekday of the month (BYSETPOS=-1) is the 31st; COUNT ends a
// series; DST: a 9:00 Sydney series stays at 9:00 across the change.
func TestRecurrence(t *testing.T) {
	evs, err := ParseICS(testICS, syd)
	if err != nil {
		t.Fatal(err)
	}
	titles := func(day time.Time) string {
		var s []string
		for _, o := range OnDay(evs, day) {
			s = append(s, o.Summary)
		}
		return strings.Join(s, "|")
	}
	// the London call's 30th and last (COUNT=30, from 1 Dec) is 30 Dec 12:00 GMT, 23:00 in Sydney
	if got := titles(time.Date(2026, 12, 30, 0, 0, 0, 0, syd)); !strings.Contains(got, "London call") || strings.Contains(got, "Last weekday") {
		t.Fatal(got)
	}
	if got := titles(time.Date(2026, 12, 31, 0, 0, 0, 0, syd)); !strings.Contains(got, "Last weekday") || strings.Contains(got, "London call") {
		t.Fatal("COUNT not honoured: ", got)
	}
	if got := titles(time.Date(2026, 3, 5, 0, 0, 0, 0, syd)); strings.Contains(got, "Old class") {
		t.Fatal("UNTIL not honoured: ", got)
	}
	// DST: Sydney goes to AEDT on 4 October 2026
	dst, _ := ParseICS("BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:x\nSUMMARY:x\nDTSTART;TZID=Australia/Sydney:20260901T090000\nRRULE:FREQ=WEEKLY\nEND:VEVENT\nEND:VCALENDAR\n", time.UTC)
	o := OnDay(dst, time.Date(2026, 10, 6, 0, 0, 0, 0, syd))
	if len(o) != 1 || o[0].Start.In(syd).Hour() != 9 {
		t.Fatal(o)
	}
	// a floating time is in the briefing's zone
	fl, _ := ParseICS("BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:f\nSUMMARY:f\nDTSTART:20261218T070000\nEND:VEVENT\nEND:VCALENDAR\n", syd)
	if o := OnDay(fl, covers); len(o) != 1 || o[0].Start.In(syd).Hour() != 7 {
		t.Fatal(o)
	}
	if _, err := ParseICS("<html>", syd); err == nil {
		t.Fatal("no error")
	}
}
