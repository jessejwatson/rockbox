// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"fmt"
	"regexp"
	"strings"

	"quaver/internal/briefing"
)

// The shape of the script (BSA-T12): a news story as long as its mode
// says, and an intro and outro that are a greeting, not advice.

// SummaryWords caps an article's summary, whoever wrote it: phi4-mini's
// "summary" of a short article was the article.
const SummaryWords = 60

// StoryWords caps a story as the model says it, headline included
// (BSA-T16): a long article squeezed into a few long sentences is too
// long however few its sentences.
const StoryWords = 60

// brief is a summary as the main prompt gets it: its first
// briefing.SummarySentences sentences, within SummaryWords (whole
// sentences, at least the first).
func brief(t string) string {
	t = briefing.FirstSentences(t, briefing.SummarySentences)
	if len(strings.Fields(t)) <= SummaryWords {
		return t
	}
	if cut := cutSentences(t, SummaryWords); cut != "" {
		return cut
	}
	return briefing.FirstSentences(t, 1)
}

// KindLong and KindTravel are Problem kinds: a news story longer than its
// mode allows (Value its sentences), and an intro or outro that assumes
// how the person travels (Value the word).
const (
	KindLong   = "long"
	KindTravel = "travel"
	// KindGreetingAdvice: an intro or outro that gives advice (Value the
	// words).
	KindGreetingAdvice = "greeting-advice"
	// KindShort: a summary-mode story that's only its headline (BSA-T16).
	KindShort = "short"
)

// storySentences is the most sentences a story may have in a mode: the
// headline alone, or in one sentence; a summary's sentences and the
// headline (as the template writer says it).
func storySentences(mode string) int {
	switch mode {
	case briefing.ModeSummary:
		return briefing.SummarySentences + 1
	case briefing.ModeHeadlines, briefing.ModeOneSentence:
		return 1
	}
	return 0 // no limit
}

// countSentences counts a text's sentences.
func countSentences(t string) int {
	t = strings.Join(strings.Fields(t), " ")
	n := 0
	for t != "" {
		s := briefing.FirstSentence(t)
		if s == "" || !strings.HasPrefix(t, s) { // a long run with no stop, cut ("…")
			return n + 1
		}
		n++
		t = strings.TrimSpace(strings.TrimPrefix(t, s))
	}
	return n
}

// shapeProblems are the stories longer than their mode allows, a
// summary-mode story that's only its headline (KindShort, filled with its
// summary: summaries, else the article's first sentences), and an intro or
// outro that names a way of travelling the profile doesn't.
func shapeProblems(f briefing.Facts, p briefing.Profile, secs []briefing.ScriptSection, summaries map[string]map[int]string) []Problem {
	var out []Problem
	for _, s := range secs {
		if sid, i, ok := briefing.ParseStoryID(s.ID); ok {
			for _, fs := range f.Sections {
				if fs.ID != sid {
					continue
				}
				n := countSentences(s.Text)
				if max := storySentences(fs.Mode); max > 0 && n > max {
					out = append(out, Problem{Section: s.ID, Kind: KindLong, Value: fmt.Sprint(n, " sentences")})
				} else if w := len(strings.Fields(s.Text)); w > StoryWords {
					out = append(out, Problem{Section: s.ID, Kind: KindLong, Value: fmt.Sprint(w, " words")})
				}
				if fs.Mode == briefing.ModeSummary && i < len(fs.Items) && onlyHeadline(s.Text, briefing.StoryTitle(fs.Items[i])) {
					sum := summaries[sid][i]
					if sum == "" {
						sum = brief(fs.Items[i].Detail)
					}
					if sum != "" && !strings.Contains(s.Text, sum) {
						out = append(out, Problem{Section: s.ID, Kind: KindShort, Value: s.Text, Fill: sum})
					}
				}
			}
			continue
		}
		if s.ID == briefing.IntroID || s.ID == briefing.OutroID {
			if w := strayTravel(s.Text, p.Commute); w != "" {
				out = append(out, Problem{Section: s.ID, Kind: KindTravel, Value: w})
			}
			if w := greetingAdvice.FindString(s.Text); w != "" {
				out = append(out, Problem{Section: s.ID, Kind: KindGreetingAdvice, Value: w})
			}
		}
	}
	return out
}

// travelModes are the ways of getting about, each by the words that say
// it. "ride" is any of them, and "commute" none in particular.
var travelModes = map[string]*regexp.Regexp{
	"car":   regexp.MustCompile(`(?i)\b(drive|drives|driving|drove|car|cars|traffic|parking)\b`),
	"bike":  regexp.MustCompile(`(?i)\b(bike|bikes|biking|bicycle|cycle|cycling|cyclist)\b`),
	"train": regexp.MustCompile(`(?i)\b(train|trains|rail|railway)\b`),
	"bus":   regexp.MustCompile(`(?i)\b(bus|buses)\b`),
	"tram":  regexp.MustCompile(`(?i)\b(tram|trams)\b`),
	"ferry": regexp.MustCompile(`(?i)\b(ferry|ferries)\b`),
	"walk":  regexp.MustCompile(`(?i)\b(walk|walks|walking|stroll|on foot)\b`),
}

// greetingAdvice are the words that make an intro or outro advice: the
// sections say the advice, where it belongs.
var greetingAdvice = regexp.MustCompile(`(?i)\b(don'?t forget|do not forget|remember to|make sure|be sure to|stay (?:hydrated|cool|dry|safe|warm)|take (?:a|an|your|some) \w+|bring (?:a|an|your|some) \w+|pack (?:a|an|your|some) \w+|wear (?:a|an|your|some) \w+|drink (?:water|plenty))`)

var anyTravel = regexp.MustCompile(`(?i)\b(commute|commuting|ride|rides|riding|journey|trip)\b`)

// strayTravel is the first word of text that names a way of travelling
// the profile's commute doesn't say, or any travel at all when it says
// none; "" if there's none.
func strayTravel(text, commute string) string {
	have := map[string]bool{}
	for mode, re := range travelModes {
		if re.MatchString(commute) {
			have[mode] = true
		}
	}
	first, at := "", len(text)
	for mode, re := range travelModes {
		if have[mode] {
			continue
		}
		if loc := re.FindStringIndex(text); loc != nil && loc[0] < at {
			first, at = text[loc[0]:loc[1]], loc[0]
		}
	}
	if strings.TrimSpace(commute) == "" {
		if loc := anyTravel.FindStringIndex(text); loc != nil && loc[0] < at {
			first = text[loc[0]:loc[1]]
		}
	}
	return first
}

// sentences splits a text into its sentences (as countSentences counts
// them).
func sentences(t string) []string {
	t = strings.Join(strings.Fields(t), " ")
	var out []string
	for t != "" {
		s := briefing.FirstSentence(t)
		if s == "" || !strings.HasPrefix(t, s) { // a long run with no stop
			return append(out, t)
		}
		out = append(out, s)
		t = strings.TrimSpace(strings.TrimPrefix(t, s))
	}
	return out
}

// trimGreeting is an intro or outro without its sentences of advice or
// travel the profile's commute doesn't name: "" when nothing is left.
func trimGreeting(text, commute string) string {
	var keep []string
	for _, s := range sentences(text) {
		if strayTravel(s, commute) == "" && !greetingAdvice.MatchString(s) {
			keep = append(keep, s)
		}
	}
	return strings.Join(keep, " ")
}

// trimGreetings drops the sentences of advice or travel from an intro or
// outro whose only problems are those, rather than use the template's: a
// goodbye that also says "take a rain jacket" keeps its goodbye. One with
// nothing left, or another problem, keeps its problems. It returns the
// sections, the problems still to fix, the ids trimmed, and the text of
// any that would have nothing left (for the log).
func trimGreetings(secs []briefing.ScriptSection, probs []Problem, commute string) ([]briefing.ScriptSection, []Problem, []string, map[string]string) {
	only := map[string]bool{briefing.IntroID: true, briefing.OutroID: true}
	for _, p := range probs {
		if only[p.Section] && p.Kind != KindTravel && p.Kind != KindGreetingAdvice {
			only[p.Section] = false
		}
	}
	trimmed := map[string]bool{}
	empty := map[string]string{}
	out := append([]briefing.ScriptSection(nil), secs...)
	for i, s := range out {
		if !only[s.ID] {
			continue
		}
		switch t := trimGreeting(s.Text, commute); {
		case t == "":
			empty[s.ID] = s.Text
		case t != s.Text:
			out[i].Text = t
			trimmed[s.ID] = true
		}
	}
	var rest []Problem
	var ids []string
	for _, p := range probs {
		if !trimmed[p.Section] {
			rest = append(rest, p)
		}
	}
	for _, id := range []string{briefing.IntroID, briefing.OutroID} {
		if trimmed[id] {
			ids = append(ids, id)
		}
	}
	return out, rest, ids, empty
}

// fill adds the pieces left out to a section's text, each once, in
// order: a story's summary after its headline (as one sentence, then the
// summary), the rest as sentences after the model's.
func fill(text string, ps []Problem) string {
	for _, p := range ps {
		if p.Fill == "" || strings.Contains(text, p.Fill) {
			continue
		}
		t := strings.TrimSpace(text)
		if t != "" && !strings.HasSuffix(t, ".") && !strings.HasSuffix(t, "!") && !strings.HasSuffix(t, "?") {
			t += "."
		}
		text = strings.TrimSpace(t + " " + p.Fill)
	}
	return text
}

// filled counts the pieces added to sections the model kept.
func filled(fills map[string][]Problem, bad map[string]bool) int {
	n := 0
	for id, ps := range fills {
		if !bad[id] {
			n += len(ps)
		}
	}
	return n
}

// onlyHeadline reports whether a story's text is its headline and no
// more: one sentence, naming the title (saysTitle), with at most two
// words the title doesn't have.
func onlyHeadline(text, title string) bool {
	if countSentences(text) > 1 || !saysTitle(text, title) {
		return false
	}
	tw := map[string]bool{}
	for _, w := range wordRe.FindAllString(strings.ToLower(title), -1) {
		tw[w] = true
	}
	extra := 0
	for _, w := range wordRe.FindAllString(strings.ToLower(text), -1) {
		if !tw[w] {
			extra++
		}
	}
	return extra <= 2
}
