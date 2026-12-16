// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// TemplateWriter writes a plain script from the facts, without AI: always
// available, and what the AI writer falls back to. It says each item's
// Text (an empty new-on-card section is left out); it ignores Instruction and RelevantOnly (the AI writer's), and
// for a summary it reads the article's first sentences.
type TemplateWriter struct{}

// SummarySentences are how many of an article's sentences the template
// writer reads in ModeSummary.
const SummarySentences = 3

func (TemplateWriter) Write(ctx context.Context, f Facts, p Profile, o Options) (Script, error) {
	now := o.Now
	if now.IsZero() {
		now = f.Generated
	}
	loc, err := time.LoadLocation(f.Location)
	if err != nil || f.Location == "" {
		loc = time.Local
	}
	now = now.In(loc)
	s := Script{Writer: "template"}
	var notes strings.Builder
	day := DayName(f.Covers, now)
	hello := greeting(now)
	if p.Name != "" {
		hello += ", " + p.Name
	}
	intro := fmt.Sprintf("%s. Here's your briefing for %s, %s.", hello, day, f.Covers.Format("Monday 2 January"))
	s.Sections = append(s.Sections, ScriptSection{ID: IntroID, Title: "Introduction", Text: intro})
	fmt.Fprintf(&notes, "Briefing for %s\n", f.Covers.Format("Monday 2 January 2006"))
	for _, sec := range f.Sections {
		if sec.Kind == KindNewOnCard && len(sec.Items) == 0 {
			continue // nothing new: not worth a chapter
		}
		text := sectionText(sec, day)
		s.Sections = append(s.Sections, ScriptSection{ID: sec.ID, Title: sec.Title, Text: text})
		fmt.Fprintf(&notes, "\n%s\n", sec.Title)
		if len(sec.Items) == 0 {
			fmt.Fprintf(&notes, "- %s\n", text)
		}
		for _, it := range sec.Items {
			if sec.Kind == KindWeather && it.Fields["hour"] != "" {
				continue
			}
			line := it.Text
			if it.URL != "" {
				line += " " + it.URL
			}
			fmt.Fprintf(&notes, "- %s\n", line)
		}
	}
	s.Sections = append(s.Sections, ScriptSection{ID: OutroID, Title: "That's all", Text: "That's your briefing. Have a good " + f.Covers.Format("Monday") + "."})
	s.Notes = notes.String()
	return s, nil
}

// sectionText is a section's spoken text.
func sectionText(sec Section, day string) string {
	var b strings.Builder
	if sec.Kind == KindWeather {
		b.WriteString(sec.Title + " for " + day + ". ")
	} else {
		b.WriteString(sec.Title + ". ")
	}
	if len(sec.Items) == 0 {
		switch sec.Kind {
		case KindCalendar:
			b.WriteString("Nothing in your calendar " + day + ".")
		default:
			b.WriteString("Nothing to report.")
		}
		return b.String()
	}
	switch sec.Kind {
	case KindWeather:
		b.WriteString(sec.Items[0].Text)
		// the hours with rain likely, if any
		var wet []string
		for _, it := range sec.Items[1:] {
			if r := it.Fields["rain_pct"]; r != "" && atoiOr(r) >= 50 {
				wet = append(wet, Spoken(it.Time))
			}
		}
		if len(wet) > 0 {
			b.WriteString(" Rain is likely at " + list(wet) + ".")
		}
	case KindCalendar:
		n := len(sec.Items)
		if n == 1 {
			b.WriteString("You have one event " + day + ". ")
		} else {
			b.WriteString(fmt.Sprintf("You have %d events %s. ", n, day))
		}
		for _, it := range sec.Items {
			b.WriteString(it.Text + " ")
		}
	case KindNews, KindInstapaper, KindURL:
		for i, it := range sec.Items {
			if i > 0 {
				b.WriteString(" ")
			}
			switch sec.Mode {
			case ModeSummary:
				b.WriteString(it.Fields["title"] + ". ")
				b.WriteString(firstSentences(or(it.Detail, it.Fields["sentence"]), SummarySentences))
			default:
				b.WriteString(strings.TrimSuffix(it.Text, ".") + ".")
			}
		}
	default:
		for i, it := range sec.Items {
			if i > 0 {
				b.WriteString(" ")
			}
			b.WriteString(it.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

// firstSentences is a text's first n sentences.
func firstSentences(t string, n int) string {
	t = strings.Join(strings.Fields(t), " ")
	var out []string
	for i := 0; i < n && t != ""; i++ {
		s := FirstSentence(t)
		if s == "" {
			break
		}
		out = append(out, strings.TrimSuffix(s, "…"))
		t = strings.TrimSpace(strings.TrimPrefix(t, s))
	}
	return strings.Join(out, " ")
}

// DayName is how the covered day is said, made at now: "today",
// "tomorrow", else its weekday.
func DayName(covers, now time.Time) string {
	n := now.In(covers.Location())
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, covers.Location())
	switch {
	case covers.Equal(today):
		return "today"
	case covers.Equal(today.AddDate(0, 0, 1)):
		return "tomorrow"
	}
	return covers.Format("Monday")
}

func greeting(now time.Time) string {
	switch h := now.Hour(); {
	case h < 12:
		return "Good morning"
	case h < 18:
		return "Good afternoon"
	}
	return "Good evening"
}

func list(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

func atoiOr(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}
