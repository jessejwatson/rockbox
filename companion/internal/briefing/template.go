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
// Text (an empty new-on-card section is left out), then the section's
// advice (Advise); it ignores Instruction and RelevantOnly (the AI
// writer's), and for a summary it reads the article's first sentences. A
// news section is a lead-in (its title) and a part per story (BSA-T03).
type TemplateWriter struct{}

// SummarySentences are how many sentences a story's summary has: the
// template writer's headline and the article's first sentences, and the
// AI writer's summaries (BSA-T12).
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
	advice := map[string][]string{}
	for _, a := range Advise(f, p, o.Comfort, now) {
		advice[a.Section] = append(advice[a.Section], a.Text)
	}
	for _, sec := range f.Sections {
		if sec.Kind == KindNewOnCard && len(sec.Items) == 0 {
			continue // nothing new: not worth a chapter
		}
		text := sectionText(sec, day)
		if a := advice[sec.ID]; len(a) > 0 {
			text += " " + strings.Join(a, " ")
		}
		fmt.Fprintf(&notes, "\n%s\n", sec.Title)
		if HasStories(sec) {
			s.Sections = append(s.Sections, ScriptSection{ID: sec.ID, Title: sec.Title, Text: sec.Title + "."})
			for i, it := range sec.Items {
				s.Sections = append(s.Sections, ScriptSection{ID: StoryID(sec.ID, i), Title: StoryTitle(it), Text: storyText(sec, it)})
			}
		} else {
			s.Sections = append(s.Sections, ScriptSection{ID: sec.ID, Title: sec.Title, Text: text})
		}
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
		for _, a := range advice[sec.ID] {
			fmt.Fprintf(&notes, "- %s\n", a)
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
		b.WriteString(sec.Items[0].Text) // when rain is likely is advice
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
			b.WriteString(storyText(sec, it))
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

// storyText is what's said of one news-like item, by the section's Mode.
func storyText(sec Section, it Item) string {
	if sec.Mode == ModeSummary {
		// the headline and the article's first sentences: SummarySentences
		// in all, as a summary is said (BSA-T12)
		return strings.TrimSpace(it.Fields["title"] + ". " + FirstSentences(or(it.Detail, it.Fields["sentence"]), SummarySentences-1))
	}
	return strings.TrimSuffix(it.Text, ".") + "."
}

// FirstSentences is a text's first n sentences (BSA-T12: exported for the
// AI writer's summaries).
func FirstSentences(t string, n int) string {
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
