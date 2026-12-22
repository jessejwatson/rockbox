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

// shapeProblems are the stories longer than their mode allows, and an
// intro or outro that names a way of travelling the profile doesn't.
func shapeProblems(f briefing.Facts, p briefing.Profile, secs []briefing.ScriptSection) []Problem {
	var out []Problem
	for _, s := range secs {
		if sid, _, ok := briefing.ParseStoryID(s.ID); ok {
			for _, fs := range f.Sections {
				if fs.ID != sid {
					continue
				}
				if max := storySentences(fs.Mode); max > 0 {
					if n := countSentences(s.Text); n > max {
						out = append(out, Problem{Section: s.ID, Kind: KindLong, Value: fmt.Sprint(n)})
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
