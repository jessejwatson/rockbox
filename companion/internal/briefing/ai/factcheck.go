// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"quaver/internal/briefing"
)

// The fact check: every time, temperature, percentage, number and proper
// name the model writes must appear in the facts (or, for advice, in About
// me). Values are normalised first, so "3 pm", "3pm", "3:00 p.m." and
// "15:00" are the same time, and "18°" matches 18.4 in the facts.

// Problem is one thing the model wrote that the facts don't support.
type Problem struct {
	Section string // the script section's id ("" for notes)
	Kind    string // time | temperature | percent | number | name
	Value   string // as written
	// Fill is what fills in a piece left out (BSA-T16): an advice's
	// sentence, an event's text, a story's summary. A problem with a Fill
	// keeps the model's section, with Fill added after the retry; one
	// without sends the section to the template.
	Fill string
}

func (p Problem) String() string {
	where := ""
	if p.Section != "" {
		where = " (in " + p.Section + ")"
	}
	switch p.Kind {
	case KindLong:
		return fmt.Sprintf("the story %s is %s, longer than its mode allows", p.Section, p.Value)
	case KindTravel:
		return fmt.Sprintf("%q in the %s assumes how they travel", p.Value, p.Section)
	case KindShort:
		return fmt.Sprintf("the story %s is only its headline: say its summary too", p.Section)
	case KindGreetingAdvice:
		return fmt.Sprintf("%q in the %s is advice; the sections say it", p.Value, p.Section)
	case KindMissing:
		if _, _, story := briefing.ParseStoryID(p.Section); story {
			return fmt.Sprintf("the story %s is missing", p.Section)
		}
		return fmt.Sprintf("the %s section is missing", p.Section)
	case KindEvent:
		return fmt.Sprintf("the event %q isn't said%s", p.Value, where)
	case KindAdvice:
		return fmt.Sprintf("the advice %q isn't said%s", p.Value, where)
	}
	return fmt.Sprintf("%s %q isn't in the facts%s", p.Kind, p.Value, where)
}

// KindMissing is a Problem's Kind for a section of facts the script left
// out (a model that answers with the introduction only), or a news story
// (its StoryID, BSA-T03).
const KindMissing = "missing"

// KindEvent and KindAdvice are Problem kinds for what a section's text
// leaves out (BSA-T10): a calendar event (Value its title) and required
// advice (Value its text).
const (
	KindEvent  = "event"
	KindAdvice = "advice"
)

// Sources is what the output may draw on, indexed for the check.
type Sources struct {
	times   map[int]bool // minutes since midnight
	numbers []float64
	words   map[string]bool // lower-case words from the facts and About me
	// stories are each news story's own sources, by StoryID (BSA-T16): a
	// story is checked against its own item, so one that carries another
	// story's facts is a wrong statement.
	stories map[string]*Sources
}

// NewSources indexes the facts' text. aboutMe is indexed too: it may
// supply names and numbers for advice ("your 9 am train", "Sam").
func NewSources(facts []string, aboutMe string) *Sources {
	s := &Sources{times: map[int]bool{}, words: map[string]bool{}}
	for _, t := range append(facts, aboutMe) {
		s.add(t)
	}
	return s
}

func (s *Sources) add(text string) {
	for _, m := range findTimes(text) {
		s.times[m.minutes] = true
		// A 12-hour time in the facts without am/pm ("3:00") could be
		// either half of the day.
		if !m.meridiem && m.minutes < 13*60 {
			s.times[(m.minutes+12*60)%(24*60)] = true
		}
	}
	// ISO timestamps: 2026-12-17T15:00:00+10:00.
	for _, m := range isoTime.FindAllStringSubmatch(text, -1) {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		s.times[h*60+mi] = true
	}
	for _, n := range numberRe.FindAllString(text, -1) {
		if f, err := parseNumber(n); err == nil {
			s.numbers = append(s.numbers, f)
		}
	}
	for _, w := range wordRe.FindAllString(text, -1) {
		s.words[strings.ToLower(w)] = true
	}
}

// hasNumber reports whether v is in the facts, allowing the model to round
// (18.4 → 18) but not to invent.
func (s *Sources) hasNumber(v float64) bool {
	for _, n := range s.numbers {
		if n == v || math.Round(n) == v || math.Abs(n-v) < 0.051 {
			return true
		}
	}
	return false
}

var (
	// 3 pm, 3pm, 3:30 p.m., 11:05AM
	time12 = regexp.MustCompile(`(?i)\b(\d{1,2})(?:[:.](\d{2}))?\s*([ap])\.?\s?m\b\.?`)
	// 15:00, 9:30 (no am/pm). Not part of a longer number or an ISO stamp.
	time24  = regexp.MustCompile(`(?:^|[^\d:T.])(\d{1,2}):(\d{2})\b`)
	isoTime = regexp.MustCompile(`\dT(\d{2}):(\d{2})`)
	// "soccer at 4", "rain from 3": a bare hour after a time word.
	timeBare = regexp.MustCompile(`(?i)\b(?:at|from|until|till|by|before|after|around)\s+(\d{1,2})\b`)
	// "4 to 5:30", "9-10 am": the first hour of a range.
	timeRange = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:to|-|–|until|till)\s*\d{1,2}(?:[:.]\d{2})?\s*(?:[ap]\.?\s?m\b)?`)
	// …unless a unit follows ("around 20 km/h", "by 5 minutes").
	unitAfter = regexp.MustCompile(`(?i)^\s*(?:[%°.,:]\d|%|°|degrees?|percent|per\s?cent|k?m\b|km|kph|mph|mm|cm|min|mins|minutes?|hours?|hrs?|seconds?|days?|weeks?|years?|kilomet|met|mile|people|times)`)
	// 18°, 18 °C, 18 degrees, -2.5°F
	tempRe = regexp.MustCompile(`(?i)(-?\d+(?:\.\d+)?)\s*(?:°\s*[CF]?|degrees?\b(?:\s+(?:celsius|fahrenheit))?)`)
	// 40%, 40 percent, 40 per cent
	percentRe = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(?:%|percent\b|per cent\b)`)
	numberRe  = regexp.MustCompile(`-?\d+(?:[.,]\d+)*`)
	wordRe    = regexp.MustCompile(`[\p{L}][\p{L}\p{N}'’\-]*`)
)

type foundTime struct {
	text     string
	minutes  int
	meridiem bool
	start    int
	end      int
}

func findTimes(text string) []foundTime {
	var out []foundTime
	for _, m := range time12.FindAllStringSubmatchIndex(text, -1) {
		h, _ := strconv.Atoi(text[m[2]:m[3]])
		mi := 0
		if m[4] >= 0 {
			mi, _ = strconv.Atoi(text[m[4]:m[5]])
		}
		if h < 1 || h > 12 || mi > 59 {
			continue
		}
		h %= 12
		if strings.EqualFold(text[m[6]:m[7]], "p") {
			h += 12
		}
		v := text[m[0]:m[1]]
		if strings.HasSuffix(v, "m.") && !strings.Contains(v, ".m.") {
			v = v[:len(v)-1] // "2 pm." ends a sentence
		}
		out = append(out, foundTime{v, h*60 + mi, true, m[0], m[1]})
	}
	bare := append(timeBare.FindAllStringSubmatchIndex(text, -1), timeRange.FindAllStringSubmatchIndex(text, -1)...)
	for _, m := range bare {
		if overlaps(out, m[2], m[3]) || unitAfter.MatchString(text[m[3]:]) || unitAfter.MatchString(text[m[1]:]) {
			continue
		}
		h, _ := strconv.Atoi(text[m[2]:m[3]])
		if h < 1 || h > 12 {
			continue
		}
		out = append(out, foundTime{text[m[2]:m[3]], (h % 12) * 60, false, m[2], m[3]})
	}
	for _, m := range time24.FindAllStringSubmatchIndex(text, -1) {
		if overlaps(out, m[2], m[5]) {
			continue
		}
		h, _ := strconv.Atoi(text[m[2]:m[3]])
		mi, _ := strconv.Atoi(text[m[4]:m[5]])
		if h > 23 || mi > 59 {
			continue
		}
		out = append(out, foundTime{text[m[2]:m[5]], h*60 + mi, h > 12 || h == 0, m[2], m[5]})
	}
	return out
}

func overlaps(ts []foundTime, start, end int) bool {
	for _, t := range ts {
		if start < t.end && t.start < end {
			return true
		}
	}
	return false
}

func parseNumber(s string) (float64, error) {
	// 1,200 is a thousands separator; 2,5 (one digit group under 3) a
	// decimal comma.
	if strings.Contains(s, ",") {
		parts := strings.Split(s, ",")
		if len(parts[len(parts)-1]) == 3 {
			s = strings.ReplaceAll(s, ",", "")
		} else {
			s = strings.ReplaceAll(s, ",", ".")
		}
	}
	return strconv.ParseFloat(s, 64)
}

// Check returns everything in text the sources don't support.
func (s *Sources) Check(section, text string) []Problem {
	var probs []Problem
	used := make([]bool, len(text)) // spans already accounted for
	mark := func(a, b int) {
		for i := a; i < b && i < len(used); i++ {
			used[i] = true
		}
	}
	free := func(a, b int) bool {
		for i := a; i < b; i++ {
			if used[i] {
				return false
			}
		}
		return true
	}
	add := func(kind, v string) {
		probs = append(probs, Problem{Section: section, Kind: kind, Value: strings.TrimSpace(v)})
	}

	for _, t := range findTimes(text) {
		mark(t.start, t.end)
		ok := s.times[t.minutes]
		if !t.meridiem && !ok {
			ok = s.times[(t.minutes+12*60)%(24*60)]
		}
		if !ok {
			add("time", t.text)
		}
	}
	for _, m := range tempRe.FindAllStringSubmatchIndex(text, -1) {
		if !free(m[0], m[1]) {
			continue
		}
		mark(m[0], m[1])
		if v, err := strconv.ParseFloat(text[m[2]:m[3]], 64); err != nil || !s.hasNumber(v) {
			add("temperature", text[m[0]:m[1]])
		}
	}
	for _, m := range percentRe.FindAllStringSubmatchIndex(text, -1) {
		if !free(m[0], m[1]) {
			continue
		}
		mark(m[0], m[1])
		if v, err := strconv.ParseFloat(text[m[2]:m[3]], 64); err != nil || !s.hasNumber(v) {
			add("percent", text[m[0]:m[1]])
		}
	}
	for _, m := range numberRe.FindAllStringIndex(text, -1) {
		if !free(m[0], m[1]) {
			continue
		}
		raw := strings.TrimRight(text[m[0]:m[1]], ".,")
		if v, err := parseNumber(raw); err != nil || !s.hasNumber(v) {
			add("number", raw)
		}
	}
	for _, n := range properNames(text) {
		if !s.hasName(n) {
			add("name", n)
		}
	}
	return probs
}

// hasName: every word of a name must be in the sources (case-insensitive,
// with a possessive 's dropped).
func (s *Sources) hasName(name string) bool {
	for _, w := range strings.Fields(name) {
		w = strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(w, "'s"), "’s"))
		if !s.words[w] && !commonCapitalised[w] {
			return false
		}
	}
	return true
}

// properNames finds capitalised words that don't start a sentence, joined
// into runs ("Central Coast"). Sentence-initial words are skipped: they're
// capitalised whatever they are.
func properNames(text string) []string {
	var names []string
	var run []string
	flush := func() {
		if len(run) > 0 {
			names = append(names, strings.Join(run, " "))
			run = nil
		}
	}
	sentenceStart := true
	for _, tok := range strings.Fields(text) {
		word := strings.TrimFunc(tok, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' && r != '’'
		})
		lead := strings.IndexFunc(tok, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
		// An opening quote or bracket doesn't end a run, but sentence
		// punctuation before the word does.
		if lead > 0 && strings.ContainsAny(tok[:lead], "([\"“") {
			flush()
		}
		first, _ := firstRune(word)
		switch {
		case word == "":
		case sentenceStart:
			flush()
		case unicode.IsUpper(first) && !commonCapitalised[strings.ToLower(word)]:
			run = append(run, word)
		default:
			flush()
		}
		if word != "" {
			sentenceStart = false
		}
		if trail := lastRunes(tok); trail != "" {
			if strings.ContainsAny(trail, ".!?:") {
				sentenceStart = true
			}
			flush()
		}
	}
	flush()
	return names
}

func firstRune(s string) (rune, bool) {
	for _, r := range s {
		return r, true
	}
	return 0, false
}

// lastRunes is the punctuation trailing a token.
func lastRunes(tok string) string {
	i := strings.LastIndexFunc(tok, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
	return tok[i+1:]
}

// Capitalised words that aren't facts: days, months, the pronoun I, and
// the few words a briefing capitalises for itself.
var commonCapitalised = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`i i'm i'll i've i'd ok am pm uv
		monday tuesday wednesday thursday friday saturday sunday
		january february march april may june july august september october november december
		today tomorrow tonight yesterday
		celsius fahrenheit`) {
		m[w] = true
	}
	return m
}()

// unsaid are the problems with what the script leaves out of the sections
// it does say (a section left out entirely is missing's): each calendar
// event not over by now, by its title (saysTitle), and each required
// advice (Advice.Required), by its values (saysValue). A calendar section
// with an instruction or relevant_only may choose its events.
func unsaid(f briefing.Facts, advice []briefing.Advice, secs []briefing.ScriptSection, now time.Time) []Problem {
	text := map[string]string{}
	for _, s := range secs {
		text[s.ID] = s.Text
	}
	var out []Problem
	for _, s := range f.Sections {
		t, ok := text[s.ID]
		if !ok || s.Kind != briefing.KindCalendar || s.RelevantOnly || s.Instruction != "" {
			continue
		}
		for _, it := range s.Items {
			title := it.Fields["title"]
			if title == "" || !now.IsZero() && !it.End.IsZero() && !it.End.After(now) {
				continue
			}
			if !saysTitle(t, title) {
				out = append(out, Problem{Section: s.ID, Kind: KindEvent, Value: title, Fill: strings.TrimSuffix(strings.TrimSpace(it.Text), ".") + "."})
			}
		}
	}
	chooses := map[string]bool{} // calendar sections that may leave events out
	for _, s := range f.Sections {
		chooses[s.ID] = s.RelevantOnly || s.Instruction != ""
	}
	for _, a := range advice {
		t, ok := text[a.Section]
		if !ok || !a.Required || a.Kind == briefing.AdviceEvent && chooses[a.Section] {
			continue
		}
		for _, v := range a.Says {
			if !saysValue(t, v) {
				out = append(out, Problem{Section: a.Section, Kind: KindAdvice, Value: a.Text, Fill: a.Text})
				break
			}
		}
	}
	return out
}

// titleStop are words too common to show a title was said.
var titleStop = map[string]bool{"the": true, "and": true, "for": true, "with": true, "meeting": true, "call": true, "appointment": true}

// saysTitle reports whether text names an event: its whole title, or a
// clear part of it, at least half its words of three letters or more,
// one of them not a common word ("meeting"), case and a plural or 's
// ignored. "Soccer" names "Soccer training"; "the meeting" doesn't name
// "Staff meeting".
func saysTitle(text, title string) bool {
	norm := func(s string) []string {
		var out []string
		for _, w := range wordRe.FindAllString(strings.ToLower(s), -1) {
			w = strings.TrimSuffix(strings.TrimSuffix(w, "'s"), "’s")
			if len(w) > 3 {
				w = strings.TrimSuffix(w, "s")
			}
			out = append(out, w)
		}
		return out
	}
	tw := norm(text)
	words := map[string]bool{}
	for _, w := range tw {
		words[w] = true
	}
	tl := norm(title)
	if len(tl) > 0 && strings.Contains(" "+strings.Join(tw, " ")+" ", " "+strings.Join(tl, " ")+" ") {
		return true
	}
	sig, said, clear := 0, 0, false
	for _, w := range tl {
		if len(w) < 3 {
			continue
		}
		sig++
		if words[w] {
			said++
			clear = clear || !titleStop[w]
		}
	}
	return sig > 0 && clear && 2*said >= sig
}

// saysValue reports whether text says a value: "15:00" as a time however
// it's written ("3 pm", "3pm", "15:00"), else a number.
func saysValue(text, v string) bool {
	if v == "" {
		return true
	}
	if alts := strings.Split(v, "|"); len(alts) > 1 { // any of them (BSA-T16)
		for _, a := range alts {
			if saysValue(text, a) {
				return true
			}
		}
		return false
	}
	if t, err := time.Parse("15:04", v); err == nil {
		m := t.Hour()*60 + t.Minute()
		for _, ft := range findTimes(text) {
			if ft.minutes == m || !ft.meridiem && (ft.minutes+12*60)%(24*60) == m {
				return true
			}
		}
		return false
	}
	want, err := parseNumber(v)
	if err != nil {
		return strings.Contains(strings.ToLower(text), strings.ToLower(v))
	}
	for _, n := range numberRe.FindAllString(text, -1) {
		if f, err := parseNumber(n); err == nil && (f == want || math.Round(f) == want) {
			return true
		}
	}
	return false
}
