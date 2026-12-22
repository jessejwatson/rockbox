// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"quaver/internal/briefing"
)

// systemPrompt is the writer's brief. DESIGN.md "Daily Briefing: AI
// writer" explains each rule.
const systemPrompt = `You write a spoken daily briefing for one person. It will be read aloud by a text-to-speech voice, as an episode on their music player, one chapter per section.

Sound like a sharp, friendly person briefing them in person: plain spoken English, short sentences, contractions. Say only what the information needs. No preamble ("Here is your briefing"), no filler ("Let's dive in", "Stay tuned"), no sign-off fluff, no lists or markdown, no emoji, no URLs. A quiet day gets a short briefing; a section with little to say gets a sentence.

FACTS ARE THE ONLY SOURCE. Every time, temperature, percentage, number, place, person and event you mention must come from the facts you're given, written the same way or as the same value (15:00 may be said "3 pm"; 24.6 °C may be said "25 degrees"). Never invent, estimate or calculate new numbers or times, and never add events, names or news that aren't in the facts. If something isn't in the facts, don't say it.

ABOUT ME IS CONTEXT, NOT FACTS. Use it to decide what matters to them. Never report anything from About me as if it were happening today.

ADVICE IS WORKED OUT FOR YOU. A section's "advice" has the conclusions drawn across sections: when rain is likely, the weather when they leave and head home, what to wear, rain or heat during an event, free time, clashing events, dark before an evening event. Say every piece of a section's advice in that section, next to the item it's about, keeping its times and numbers exactly. Don't invent other advice, and don't work out your own from the facts. Don't read the weather out hour by hour: the day's forecast and the advice are enough.

SAY EVERY EVENT. In a calendar section, say each event by its title, with its time, and put its advice with it. Advice is said as well as the events, never instead of them.

SECTIONS. Write one entry per section you keep, using its id. Follow each section's instruction exactly; it overrides these defaults. Leave out a section with nothing worth saying (no events, no relevant news) rather than saying "nothing to report", unless its instruction asks for it. When relevant_only is true, keep only items that matter to this person given About me, and leave the section out if none do. News modes: "headlines" means the headline only; "one-sentence" means the headline in one sentence; "summary" means two or three sentences from the item's summary, never more. Don't repeat the section's title as its first words; the chapter already has it. A news section is one entry per story you keep, each with the story's own id (the item's "id", "<section id>#<n>"), in the items' order; it may start with a short lead-in entry (a few words) with the section's id. A story's "listener_interest" is how much this person tends to listen to stories like it (above 0 more, below 0 less): it's for choosing and weighing stories (relevant_only), never to be said.

Add an "intro" entry (one short greeting with the day; use their name if given) and an "outro" entry of a few words. The intro and outro are only a greeting and a goodbye: no advice, and nothing about how they travel, what they'll do or how their day will go.

Reply with JSON only, in the shape the end of the facts gives, with exactly the ids it lists, in the order to say them: intro first and outro last.`

// reply is the shape replies had before BSA-T15, still read (replyTexts).
type reply struct {
	Sections []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"sections"`
}

// promptItem and promptSection are the facts as the model sees them:
// compact, with what it needs and nothing it might read out (URLs).
type promptItem struct {
	ID string `json:"id,omitempty"` // a news story's (BSA-T03)
	// Interest is a news story's learned score (BSA-T06), a hint for
	// choosing; 0 (unknown, neutral) is left out. It isn't a fact: said
	// aloud, the fact check catches it as an unknown number.
	Interest float64           `json:"listener_interest,omitempty"`
	Text     string            `json:"text"`
	Fields   map[string]string `json:"fields,omitempty"`
	Summary  string            `json:"summary,omitempty"`
}

type promptSection struct {
	ID           string       `json:"id"`
	Kind         string       `json:"kind"`
	Title        string       `json:"title"`
	Instruction  string       `json:"instruction,omitempty"`
	RelevantOnly bool         `json:"relevant_only,omitempty"`
	Mode         string       `json:"mode,omitempty"`
	Items        []promptItem `json:"items"`
	// Advice is the section's advice (briefing.Advise), to be said in it.
	Advice []string `json:"advice,omitempty"`
}

type promptProfile struct {
	Name        string `json:"name,omitempty"`
	About       string `json:"about_me,omitempty"`
	Commute     string `json:"commute,omitempty"`
	CommuteTime string `json:"leaves_at,omitempty"`
	WorkHours   string `json:"work_hours,omitempty"`
	Clothing    string `json:"clothing_advice,omitempty"`
}

// userPrompt is the facts, profile, advice and limits for one briefing.
// summaries are the article summaries by section id and item index. Each
// section carries its own advice (BSA-T10: phi4-mini ignored a list of
// it beside the sections). The weather's hours stay out, the key hours
// (its hourly items) as well as Section.Hours: the model read them out as
// a list, and the advice says what matters of them. They're still facts
// for the fact check (factTexts).
func userPrompt(f briefing.Facts, p briefing.Profile, advice []briefing.Advice, now time.Time, maxWords int, summaries map[string]map[int]string) string {
	loc := now.Location()
	if l, err := time.LoadLocation(f.Location); err == nil && f.Location != "" {
		loc = l
	}
	now = now.In(loc)
	var secs []promptSection
	for _, s := range f.Sections {
		ps := promptSection{ID: s.ID, Kind: s.Kind, Title: s.Title, Instruction: s.Instruction, RelevantOnly: s.RelevantOnly, Mode: s.Mode, Items: []promptItem{}}
		for i, it := range s.Items {
			if s.Kind == briefing.KindWeather && it.Fields["hour"] != "" {
				continue
			}
			pi := promptItem{Text: it.Text, Fields: it.Fields}
			if s.Mode == briefing.ModeHeadlines && it.Fields["sentence"] != "" { // the headline only (BSA-T12)
				pi.Fields = map[string]string{}
				for k, v := range it.Fields {
					if k != "sentence" {
						pi.Fields[k] = v
					}
				}
			}
			if briefing.HasStories(s) {
				pi.ID = briefing.StoryID(s.ID, i)
				pi.Interest = math.Round(it.Interest*10) / 10
			}
			if s.Mode == briefing.ModeSummary {
				// the summary, else the article's first sentences: never the
				// whole article (BSA-T12)
				pi.Summary = summaries[s.ID][i]
				if pi.Summary == "" {
					pi.Summary = brief(it.Detail)
				}
			}
			ps.Items = append(ps.Items, pi)
		}
		for _, a := range advice {
			if a.Section == s.ID {
				ps.Advice = append(ps.Advice, a.Text)
			}
		}
		secs = append(secs, ps)
	}
	day := briefing.DayName(f.Covers, now)
	in := map[string]any{
		"briefing_for": fmt.Sprintf("%s, %s", day, f.Covers.Format("Monday 2 January")),
		"made_at":      now.Format("Monday 15:04"),
		"place":        f.Place,
		"profile":      promptProfile{p.Name, p.About, p.Commute, p.CommuteTime, p.WorkHours, p.Clothing},
		"sections":     secs,
	}
	b, _ := json.MarshalIndent(in, "", " ")
	if f.AllNew {
		return fmt.Sprintf("Write the briefing from these facts. At most %d words besides the news stories, which don't count: say every news story, each briefly. Fewer is better when there's less to say.\n\n%s\n\n%s", maxWords, b, replyShapeText(f))
	}
	return fmt.Sprintf("Write the briefing from these facts. At most %d words in all; fewer is better when there's less to say.\n\n%s\n\n%s", maxWords, b, replyShapeText(f))
}

// retryPrompt asks the model to fix what the check found.
func retryPrompt(first string, probs []Problem, tooLong int, maxWords int) string {
	var b strings.Builder
	b.WriteString("Your briefing had problems. Rewrite it, keeping everything else the same.\n")
	var wrong, missing, unsaid, shape []Problem
	for _, p := range probs {
		switch p.Kind {
		case KindMissing:
			missing = append(missing, p)
		case KindEvent, KindAdvice:
			unsaid = append(unsaid, p)
		case KindLong, KindTravel, KindGreetingAdvice, KindShort:
			shape = append(shape, p)
		default:
			wrong = append(wrong, p)
		}
	}
	if len(wrong) > 0 {
		b.WriteString("These aren't in the facts. Remove them, or use the exact values from the facts:\n")
		for _, p := range wrong {
			b.WriteString("- " + p.String() + "\n")
		}
	}
	if len(shape) > 0 {
		b.WriteString("These are the wrong shape. Fix each: a story only as long as its mode; an intro or outro only a greeting, with no advice or travel:\n")
		for _, p := range shape {
			b.WriteString("- " + p.String() + "\n")
		}
	}
	if len(missing) > 0 {
		b.WriteString("These sections are missing. Write one for each, with its id, from its facts:\n")
		for _, p := range missing {
			b.WriteString("- " + p.Section + "\n")
		}
	}
	if len(unsaid) > 0 {
		b.WriteString("These were left out. Say each in its section:\n")
		for _, p := range unsaid {
			b.WriteString("- " + p.Section + ": " + p.Value + "\n")
		}
	}
	if tooLong > 0 {
		fmt.Fprintf(&b, "It was %d words; the limit is %d. Cut the least useful parts.\n", tooLong, maxWords)
	}
	b.WriteString("\nYour briefing was:\n" + first)
	return b.String()
}

// summaryPrompt asks for one article's summary.
const summarySystem = `You summarise a news article in two or three short spoken sentences for a daily audio briefing. Use only what the article says: keep its numbers, names and places exactly, and add nothing. No preamble, no "This article", no opinion. Plain text only.`

func summaryPrompt(title, detail string) string {
	return "Headline: " + title + "\n\nArticle:\n" + clip(detail, 6000)
}

// clip cuts text to about n bytes at a word.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	if i := strings.LastIndexAny(s, " \n"); i > n/2 {
		s = s[:i]
	}
	return s + " …"
}

// factTexts is every string the script may draw on, for the fact check.
// The advice's text and fields count: its numbers are worked out from the
// facts (Advise), so saying them isn't "calculated".
func factTexts(f briefing.Facts, p briefing.Profile, advice []briefing.Advice, summaries map[string]map[int]string) []string {
	out := []string{f.Place, f.Location, p.Name, p.Commute, p.CommuteTime, p.WorkHours, p.Clothing,
		f.Covers.Format("Monday 2 January 2006")}
	for _, s := range f.Sections {
		out = append(out, s.Title, s.Instruction)
		for _, it := range s.Items {
			out = append(out, it.Text, it.Detail)
			keys := make([]string, 0, len(it.Fields))
			for k := range it.Fields {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				out = append(out, it.Fields[k])
			}
			for _, t := range []time.Time{it.Time, it.End} {
				if !t.IsZero() {
					out = append(out, t.Format("15:04"), t.Format("Monday 2 January"))
				}
			}
		}
		for _, sum := range summaries[s.ID] {
			out = append(out, sum)
		}
	}
	for _, a := range advice {
		out = append(out, a.Text)
		keys := make([]string, 0, len(a.Fields))
		for k := range a.Fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, a.Fields[k])
		}
	}
	return out
}

// storySources are each news story's sources (BSA-T16): its own item
// (text, article, fields, times) and checked summary, with the facts any
// part may name (the place, the date, the listener, About me).
func storySources(f briefing.Facts, p briefing.Profile, summaries map[string]map[int]string) map[string]*Sources {
	out := map[string]*Sources{}
	for _, s := range f.Sections {
		if !briefing.HasStories(s) {
			continue
		}
		for i, it := range s.Items {
			facts := []string{f.Place, f.Location, p.Name, f.Covers.Format("Monday 2 January 2006"), s.Title,
				it.Text, it.Detail, summaries[s.ID][i]}
			for _, v := range it.Fields {
				facts = append(facts, v)
			}
			for _, t := range []time.Time{it.Time, it.End} {
				if !t.IsZero() {
					facts = append(facts, t.Format("15:04"), t.Format("Monday 2 January"))
				}
			}
			out[briefing.StoryID(s.ID, i)] = NewSources(facts, p.About)
		}
	}
	return out
}
