// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Speakable is the briefing's text as it should be said (BSA-T02): what a
// text-to-speech voice reads badly or aloud as symbols, written out the
// Australian way. It's applied to each section just before any voice,
// local or cloud, speaks it (Sections, Speaker.Speak), never to the show
// notes, which are read. Speakable(Speakable(s)) == Speakable(s), and
// ordinary prose is left as it is.
//
//   - markdown and links: headings' #s, bullets, *emphasis*, `code` and
//     [text](link) markers go, the text stays; a bare URL goes. A heading
//     or bullet line that doesn't end a sentence gets a full stop, for the
//     pause.
//   - dates: 2026-12-23 is "Wednesday the twenty-third of December" (the
//     year isn't said).
//   - times, 24-hour with two digits for the hour: 15:00 is "3 pm", 15:30
//     "3:30 pm", 12:00 "noon", 00:00 "midnight"; a range, 15:00–17:00, "3
//     to 5 pm". A time already with am or pm, or with seconds, is left.
//   - temperatures: 23°C and 23° are "23 degrees", -3°C "minus 3 degrees".
//   - percent, units after a number (units), "&" as "and", and a range
//     of numbers with a dash, 15–20, as "15 to 20".
//   - ordinals: 1st to 99th in words ("twenty-third").
//   - acronyms the voices mangle, said as letters or in full (acronyms).
func Speakable(text string) string {
	if text == "" {
		return text
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = speakLine(l)
	}
	return strings.Join(lines, "\n")
}

// units are said in full after a number: singular for 1. Add to it here.
var units = []struct{ symbol, one, many string }{
	{"km/h", "kilometre an hour", "kilometres an hour"},
	{"mm", "millimetre", "millimetres"},
	{"cm", "centimetre", "centimetres"},
	{"km", "kilometre", "kilometres"},
	{"kg", "kilogram", "kilograms"},
	{"hPa", "hectopascal", "hectopascals"},
}

// acronyms are said as written here instead (whole words, case as
// written). Spaced letters are said one by one. Add to it here.
var acronyms = map[string]string{
	"ABC":  "A B C",
	"AFL":  "A F L",
	"NRL":  "N R L",
	"NSW":  "N S W",
	"CEO":  "C E O",
	"UV":   "U V",
	"SBS":  "S B S",
	"CBD":  "C B D",
	"GST":  "G S T",
	"BOM":  "B O M",
	"BoM":  "B O M",
	"ACCC": "A triple C",
	"QLD":  "Queensland",
	"Qld":  "Queensland",
	"WA":   "W A",
	"NE":   "north-east",
	"NW":   "north-west",
	"SE":   "south-east",
	"SW":   "south-west",
}

var (
	reMdLink    = regexp.MustCompile(`\[([^\]\n]+)\]\((?:[^)\s]+)\)`)
	reURL       = regexp.MustCompile(`(?:https?://|www\.)[^\s)>\]]+`)
	reHeading   = regexp.MustCompile(`^\s*#{1,6}\s+`)
	reBullet    = regexp.MustCompile(`^\s*(?:[-*+•▪◦]|\d{1,2}[.)])\s+`)
	reStrong    = regexp.MustCompile(`(\*\*|__)([^*_\n]+?)(\*\*|__)`)
	reEm        = regexp.MustCompile(`(^|[\s(])[*_]([^*_\s][^*_\n]*?)[*_]([\s).,;:!?]|$)`)
	reCode      = regexp.MustCompile("`([^`\n]+)`")
	reDate      = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)
	reTimeRange = regexp.MustCompile(`\b([01]\d|2[0-3]):([0-5]\d)\s*(?:–|—|-|to)\s*([01]\d|2[0-3]):([0-5]\d)\b`)
	reTime      = regexp.MustCompile(`\b([01]\d|2[0-3]):([0-5]\d)(:[0-5]\d|\s*(?:[aApP]\.?[mM]\b\.?))?`)
	reMinusTemp = regexp.MustCompile(`(^|[\s(])[-−–](\d+(?:\.\d+)?)\s*°(?:\s*([CF])\b)?`)
	reTemp      = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*°(?:\s*([CF])\b)?`)
	reSpacePunc = regexp.MustCompile(`[ \t]+([.,;:!?])`)
	reHash      = regexp.MustCompile(`#(\d)`)
	rePercent   = regexp.MustCompile(`(\d)\s*%`)
	reNumRange  = regexp.MustCompile(`(\d)\s*[–—]\s*(\d)`)
	reAmp       = regexp.MustCompile(`\s*&\s*`)
	reOrdinal   = regexp.MustCompile(`\b(\d{1,2})(st|nd|rd|th)\b`)
	reSpaces    = regexp.MustCompile(`[ \t]{2,}`)
	reUnit      = unitPattern()
	reAcronym   = acronymPattern()
)

func unitPattern() *regexp.Regexp {
	var alt []string
	for _, u := range units {
		alt = append(alt, regexp.QuoteMeta(u.symbol))
	}
	// a range before it ("0–1 mm") makes it plural
	return regexp.MustCompile(`\b((?:\d+(?:\.\d+)?\s*(?:–|—|to)\s*)?)(\d+(?:\.\d+)?)\s*(` + strings.Join(alt, "|") + `)\b`)
}

func acronymPattern() *regexp.Regexp {
	var alt []string
	for a := range acronyms {
		alt = append(alt, regexp.QuoteMeta(a))
	}
	// longest first, so one isn't matched inside another
	sortByLen(alt)
	return regexp.MustCompile(`\b(` + strings.Join(alt, "|") + `)\b`)
}

func sortByLen(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && (len(s[j]) > len(s[j-1]) || len(s[j]) == len(s[j-1]) && s[j] < s[j-1]); j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func speakLine(l string) string {
	if strings.TrimSpace(l) == "" {
		return l
	}
	// markdown and links
	l = reMdLink.ReplaceAllString(l, "$1")
	hadURL := reURL.MatchString(l)
	l = reURL.ReplaceAllStringFunc(l, func(u string) string {
		// a sentence's full stop after it stays
		return u[len(strings.TrimRight(u, ".,;:!?")):]
	})
	if hadURL {
		l = reSpacePunc.ReplaceAllString(l, "$1")
		// "More: <link>" says nothing now
		l = strings.TrimRight(strings.TrimRight(l, " \t"), ":")
	}
	marked := reHeading.MatchString(l) || reBullet.MatchString(l)
	l = reHeading.ReplaceAllString(l, "")
	l = reBullet.ReplaceAllString(l, "")
	l = reStrong.ReplaceAllString(l, "$2")
	l = reEm.ReplaceAllString(l, "$1$2$3")
	l = reCode.ReplaceAllString(l, "$1")

	l = reDate.ReplaceAllStringFunc(l, sayDate)
	l = reTimeRange.ReplaceAllStringFunc(l, sayTimeRange)
	l = reTime.ReplaceAllStringFunc(l, sayTime)
	l = reMinusTemp.ReplaceAllStringFunc(l, func(t string) string {
		m := reMinusTemp.FindStringSubmatch(t)
		return m[1] + "minus " + degrees(m[2], m[3])
	})
	l = reTemp.ReplaceAllStringFunc(l, func(t string) string {
		m := reTemp.FindStringSubmatch(t)
		return degrees(m[1], m[2])
	})
	l = rePercent.ReplaceAllString(l, "$1 percent")
	l = reUnit.ReplaceAllStringFunc(l, sayUnit)
	l = reNumRange.ReplaceAllString(l, "$1 to $2")
	l = reAmp.ReplaceAllString(l, " and ")
	l = reHash.ReplaceAllString(l, "number $1")
	l = strings.NewReplacer("*", "", "#", "").Replace(l)
	l = reAcronym.ReplaceAllStringFunc(l, func(a string) string { return acronyms[a] })
	l = reOrdinal.ReplaceAllStringFunc(l, sayOrdinal)

	// runs of spaces left by what went: one (the indent is kept)
	body := strings.TrimLeft(l, " \t")
	l = l[:len(l)-len(body)] + reSpaces.ReplaceAllString(body, " ")
	l = strings.TrimRight(l, " \t")
	if marked {
		l = strings.TrimSpace(l)
		if l != "" && !strings.ContainsAny(l[len(l)-1:], ".!?:;") {
			l += "."
		}
	}
	return l
}

func sayDate(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s // not a real date: left
	}
	return t.Weekday().String() + " the " + ordinalWord(t.Day()) + " of " + t.Month().String()
}

// clock is 24-hour h:m said the 12-hour way, and its half of the day.
func clock(h, m int) (said, half string) {
	switch {
	case h == 12 && m == 0:
		return "noon", ""
	case h == 0 && m == 0:
		return "midnight", ""
	}
	half = "am"
	if h >= 12 {
		half = "pm"
	}
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	said = strconv.Itoa(h12)
	if m != 0 {
		said += ":" + twoDigits(m)
	}
	return said, half
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func sayTime(s string) string {
	m := reTime.FindStringSubmatch(s)
	if m[3] != "" {
		return s // seconds, or already am/pm
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	said, half := clock(h, mi)
	if half == "" {
		return said
	}
	return said + " " + half
}

func sayTimeRange(s string) string {
	m := reTimeRange.FindStringSubmatch(s)
	h1, _ := strconv.Atoi(m[1])
	m1, _ := strconv.Atoi(m[2])
	h2, _ := strconv.Atoi(m[3])
	m2, _ := strconv.Atoi(m[4])
	a, ha := clock(h1, m1)
	b, hb := clock(h2, m2)
	if ha != "" && ha == hb && !strings.Contains(a, ":") {
		return a + " to " + b + " " + hb // 3 to 5 pm; but 3:30 pm to 5 pm
	}
	if ha != "" {
		a += " " + ha
	}
	if hb != "" {
		b += " " + hb
	}
	return a + " to " + b
}

func degrees(n, scale string) string {
	if scale == "F" {
		return n + " degrees Fahrenheit"
	}
	return n + " degrees"
}

func sayUnit(s string) string {
	m := reUnit.FindStringSubmatch(s)
	for _, u := range units {
		if u.symbol == m[3] {
			if m[2] == "1" && m[1] == "" {
				return m[2] + " " + u.one
			}
			return m[1] + m[2] + " " + u.many
		}
	}
	return s
}

func sayOrdinal(s string) string {
	m := reOrdinal.FindStringSubmatch(s)
	n, _ := strconv.Atoi(m[1])
	if n == 0 || suffix(n) != strings.ToLower(m[2]) {
		return s // "0th", "2th": not an ordinal to say
	}
	return ordinalWord(n)
}

func suffix(n int) string {
	if n%100 >= 11 && n%100 <= 13 {
		return "th"
	}
	switch n % 10 {
	case 1:
		return "st"
	case 2:
		return "nd"
	case 3:
		return "rd"
	}
	return "th"
}

var (
	ones = []string{"", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine",
		"ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"}
	tens        = []string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
	ordinalOnes = map[string]string{"one": "first", "two": "second", "three": "third", "five": "fifth",
		"eight": "eighth", "nine": "ninth", "twelve": "twelfth"}
)

// ordinalWord is 1–99 as an ordinal in words ("twenty-third").
func ordinalWord(n int) string {
	var w string
	if n < 20 {
		w = ones[n]
	} else if n%10 == 0 {
		return strings.TrimSuffix(tens[n/10], "y") + "ieth"
	} else {
		return tens[n/10] + "-" + ordinalWord(n%10)
	}
	if o, ok := ordinalOnes[w]; ok {
		return o
	}
	return w + "th"
}
