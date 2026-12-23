// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/keychain"
)

func init() {
	briefing.NewAIWriter = func(wc briefing.WriterConfig) (briefing.Writer, error) {
		s, err := Load(wc)
		if err != nil {
			return nil, err
		}
		return &Writer{Settings: s, Keys: keychain.Default}, nil
	}
}

// Writer is the AI writer: briefing.Writer with a language model.
type Writer struct {
	Settings Settings
	Keys     keychain.Store
	// Provider overrides the one Settings make (tests).
	Provider Provider
	Log      *slog.Logger
	// Fallback writes the sections the model gets wrong twice
	// (briefing.TemplateWriter when nil).
	Fallback briefing.Writer
}

func (w *Writer) log() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}

func (w *Writer) fallback() briefing.Writer {
	if w.Fallback != nil {
		return w.Fallback
	}
	return briefing.TemplateWriter{}
}

// Write implements briefing.Writer. An error (the model isn't running or
// installed, a timeout, unusable replies twice) means the caller should
// use the template writer for the whole script, which
// briefing.WriterFor's wrapper does. A section the model gets wrong twice
// is replaced by the template's text for that section; in a news section,
// for that story (BSA-T03).
func (w *Writer) Write(ctx context.Context, f briefing.Facts, p briefing.Profile, o briefing.Options) (briefing.Script, error) {
	prov := w.Provider
	if prov == nil {
		var err error
		if prov, err = w.Settings.NewProvider(w.Keys); err != nil {
			return briefing.Script{}, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, w.Settings.timeout())
	defer cancel()
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	maxWords := w.Settings.maxWords()
	if o.MaxWords > 0 && o.MaxWords < maxWords {
		maxWords = o.MaxWords
	}
	start := time.Now()

	summaries, err := w.summarise(ctx, prov, f)
	if err != nil {
		return briefing.Script{}, err
	}
	if err := ctx.Err(); err != nil {
		return briefing.Script{}, fmt.Errorf("%s timed out summarising articles: %w", prov.Name(), err)
	}
	advice := briefing.Advise(f, p, o.Comfort, now)
	src := NewSources(factTexts(f, p, advice, summaries), p.About)
	src.stories = storySources(f, p, summaries)

	req := Request{
		System:    systemPrompt,
		User:      userPrompt(f, p, advice, now, maxWords, summaries),
		Schema:    replySchema(f),
		MaxTokens: maxWords*3 + 300 + freeTokens(f), // words → tokens, plus the JSON around them
	}
	first, err := w.generate(ctx, prov, req, f)
	if err != nil && !errors.Is(err, ErrUnavailable) && ctx.Err() == nil {
		// Unusable JSON or a server error: once more.
		w.log().Info("briefing: the AI writer failed; asking again", "model", prov.Name(), "err", err)
		first, err = w.generate(ctx, prov, req, f)
	}
	if err != nil {
		return briefing.Script{}, err
	}
	free := uncapped(f)
	probs, words := check(src, first, free)
	probs = append(probs, missing(f, first)...)
	probs = append(probs, unsaid(f, advice, first, now)...)
	probs = append(probs, shapeProblems(f, p, first, summaries)...)
	final := first
	if len(probs) > 0 || words > maxWords {
		w.log().Info("briefing: the AI writer's script failed the check; asking again", "model", prov.Name(), "problems", fmt.Sprint(probs), "words", words)
		raw, _ := json.Marshal(first)
		retry := req
		tooLong := 0
		if words > maxWords {
			tooLong = words
		}
		retry.User = req.User + "\n\n" + retryPrompt(string(raw), probs, tooLong, maxWords)
		second, err := w.generate(ctx, prov, retry, f)
		switch {
		case err == nil:
			final = second
			probs, words = check(src, second, free)
			probs = append(probs, missing(f, second)...)
			probs = append(probs, unsaid(f, advice, second, now)...)
			probs = append(probs, shapeProblems(f, p, second, summaries)...)
		case ctx.Err() != nil:
			return briefing.Script{}, err
		default:
			w.log().Warn("briefing: the AI writer's second try failed; keeping the first", "err", err)
		}
	}

	// Sections still wrong: the template's text for them. A piece still
	// left out (a problem with a Fill) is added to the model's text
	// instead (BSA-T16): only what the model got wrong, or a section left
	// out, takes the template's.
	// An intro or outro with advice or travel: those sentences dropped,
	// the greeting kept.
	final, probs, trimmed, empty := trimGreetings(final, probs, p.Commute)
	if len(trimmed) > 0 {
		w.log().Info("briefing: dropped advice or travel from the greeting", "model", prov.Name(), "sections", trimmed)
	}
	for id, text := range empty {
		w.log().Info("briefing: the greeting was all advice or travel; the template's", "model", prov.Name(), "section", id, "text", text)
	}

	// Sections still wrong: the template's text for them. A piece still
	// left out (a problem with a Fill) is added to the model's text
	// instead (BSA-T16): only what the model got wrong, or a section left
	// out, takes the template's.
	bad := map[string]bool{}
	fills := map[string][]Problem{}
	for _, p := range probs {
		if p.Fill != "" {
			fills[p.Section] = append(fills[p.Section], p)
			continue
		}
		bad[p.Section] = true
	}
	for _, s := range f.Sections { // stories all the template's: its lead-in too, if the model gave none
		if !briefing.HasStories(s) {
			continue
		}
		all := true
		for i := range s.Items {
			all = all && bad[briefing.StoryID(s.ID, i)]
		}
		if _, ok := find(briefing.Script{Sections: final}, s.ID); all && !ok {
			bad[s.ID] = true
		}
	}
	var tmpl briefing.Script
	if len(bad) > 0 {
		var ids []string
		for _, id := range order(f) {
			if bad[id] {
				ids = append(ids, id)
			}
		}
		w.log().Warn("briefing: using the template for sections that failed the fact check twice", "model", prov.Name(), "sections", ids, "problems", fmt.Sprint(probs))
		tmpl, err = w.fallback().Write(ctx, f, p, o)
		if err != nil {
			return briefing.Script{}, fmt.Errorf("the template writer: %w", err)
		}
	}
	out := briefing.Script{Writer: "ai:" + prov.Name()}
	for _, id := range order(f) {
		s, ok := find(briefing.Script{Sections: final}, id)
		if !ok && !bad[id] {
			continue // an introduction or outro left out
		}
		if bad[id] {
			t, tok := find(tmpl, id)
			if !tok {
				continue
			}
			if !ok {
				s = t // left out: the template's, with its title
			}
			s.Text = t.Text
			// a story with a checked summary: its headline and the summary,
			// shorter than the template's sentences of the article (BSA-T12)
			if sec, it, story := f.Story(id); story && sec.Mode == briefing.ModeSummary {
				if _, i, _ := briefing.ParseStoryID(id); summaries[sec.ID][i] != "" {
					s.Text = strings.TrimSuffix(briefing.StoryTitle(it), ".") + ". " + summaries[sec.ID][i]
				}
			}
		}
		if !bad[id] && ok {
			s.Text = fill(s.Text, fills[id])
		}
		out.Sections = append(out.Sections, s)
	}
	if n := filled(fills, bad); n > 0 {
		var what []string
		for _, id := range order(f) {
			if bad[id] {
				continue
			}
			for _, p := range fills[id] {
				what = append(what, p.Section+": "+p.Kind)
			}
		}
		w.log().Info("briefing: filled in what the model left out", "model", prov.Name(), "filled", what)
	}
	if words > maxWords {
		out.Sections = capWords(out.Sections, maxWords, free)
		w.log().Warn("briefing: the AI writer's script was over the length cap; cut", "words", words, "max", maxWords)
	}
	out.Notes = notes(f, out)
	w.log().Info("briefing: AI writer done", "model", prov.Name(), "took", time.Since(start).Round(100*time.Millisecond), "words", countWords(out.Sections), "template_sections", len(bad), "filled", filled(fills, bad))
	return out, nil
}

// generate asks once and parses the reply into sections, in the facts'
// order, with the facts' titles.
func (w *Writer) generate(ctx context.Context, prov Provider, req Request, f briefing.Facts) ([]briefing.ScriptSection, error) {
	res, err := prov.Generate(ctx, req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s took longer than %s: %w", prov.Name(), w.Settings.timeout(), ctx.Err())
		}
		return nil, err
	}
	w.log().Debug("briefing: AI reply", "model", prov.Name(), "took", res.Elapsed, "tokens", res.Tokens)
	return parseReply(res.Text, f)
}

// parseReply turns the model's JSON into script sections: known ids only,
// each once, intro first, the facts' sections in the facts' order, outro
// last. A news section's are its stories' (StoryID), in the facts' order,
// after an optional lead-in with the section's id of at most maxLeadIn
// words (longer is the whole section in one, which isn't kept: its
// stories are then missing).
func parseReply(text string, f briefing.Facts) ([]briefing.ScriptSection, error) {
	text = strings.TrimSpace(text)
	// Some models wrap JSON in a code fence despite being asked not to.
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	texts, err := replyTexts(text)
	if err != nil {
		return nil, fmt.Errorf("the AI writer's reply isn't the JSON asked for: %w", err)
	}
	var out []briefing.ScriptSection
	add := func(id, title string) {
		if t, ok := texts[id]; ok {
			out = append(out, briefing.ScriptSection{ID: id, Title: title, Text: t})
		}
	}
	add(briefing.IntroID, "Introduction")
	for _, s := range f.Sections {
		if !briefing.HasStories(s) {
			add(s.ID, s.Title)
			continue
		}
		if t, ok := texts[s.ID]; ok && len(strings.Fields(t)) > maxLeadIn {
			delete(texts, s.ID)
		}
		add(s.ID, s.Title)
		for i, it := range s.Items {
			add(briefing.StoryID(s.ID, i), briefing.StoryTitle(it))
		}
	}
	add(briefing.OutroID, "That's all")
	if len(out) == 0 {
		return nil, errors.New("the AI writer's reply had no sections")
	}
	return out, nil
}

// maxLeadIn is the most words a news section's lead-in may have.
const maxLeadIn = 20

// check fact-checks every section and counts the words the length cap
// counts (not free's).
func check(src *Sources, secs []briefing.ScriptSection, free func(id string) bool) ([]Problem, int) {
	var probs []Problem
	words := 0
	for _, s := range secs {
		c := src
		if st, ok := src.stories[s.ID]; ok { // a story only from its own item (BSA-T16)
			c = st
		}
		probs = append(probs, c.Check(s.ID, s.Text)...)
		if !free(s.ID) {
			words += len(strings.Fields(s.Text))
		}
	}
	return probs, words
}

// uncapped says which parts the length cap doesn't count or cut: with
// news_all_new (Facts.AllNew, BSA-T06), the news stories and their
// sections' lead-ins; else none.
func uncapped(f briefing.Facts) func(id string) bool {
	if !f.AllNew {
		return func(string) bool { return false }
	}
	news := map[string]bool{}
	for _, s := range f.Sections {
		if briefing.HasStories(s) {
			news[s.ID] = true
		}
	}
	return func(id string) bool {
		if sid, _, ok := briefing.ParseStoryID(id); ok {
			id = sid
		}
		return news[id]
	}
}

// freeTokens is the reply's room for the news stories that don't count
// towards max_words (news_all_new): about 60 words each.
func freeTokens(f briefing.Facts) int {
	if !f.AllNew {
		return 0
	}
	n := 0
	for _, s := range f.Sections {
		if briefing.HasStories(s) {
			n += len(s.Items)
		}
	}
	return n * 60 * 3
}

func countWords(secs []briefing.ScriptSection) int {
	n := 0
	for _, s := range secs {
		n += len(strings.Fields(s.Text))
	}
	return n
}

// capWords cuts the script to max words at a sentence end, dropping what
// follows (the outro is kept if it fits). The parts free says are free
// aren't counted, cut or dropped (news_all_new's stories).
func capWords(secs []briefing.ScriptSection, max int, free func(id string) bool) []briefing.ScriptSection {
	var out []briefing.ScriptSection
	left := max
	full := false
	for _, s := range secs {
		if free(s.ID) {
			out = append(out, s)
			continue
		}
		if full {
			continue
		}
		n := len(strings.Fields(s.Text))
		if n <= left {
			out = append(out, s)
			left -= n
			continue
		}
		if cut := cutSentences(s.Text, left); cut != "" {
			s.Text = cut
			out = append(out, s)
		}
		full = true
	}
	return out
}

// cutSentences is the longest run of whole sentences from t within n words.
func cutSentences(t string, n int) string {
	words := strings.Fields(t)
	if n > len(words) {
		n = len(words)
	}
	for i := n; i > 0; i-- {
		w := words[i-1]
		if strings.HasSuffix(w, ".") || strings.HasSuffix(w, "!") || strings.HasSuffix(w, "?") {
			return strings.Join(words[:i], " ")
		}
	}
	return ""
}

// order is the script's section ids in the order they're said.
func order(f briefing.Facts) []string {
	ids := []string{briefing.IntroID}
	for _, s := range f.Sections {
		ids = append(ids, s.ID)
		if briefing.HasStories(s) {
			for i := range s.Items {
				ids = append(ids, briefing.StoryID(s.ID, i))
			}
		}
	}
	return append(ids, briefing.OutroID)
}

// missing are the sections with facts that secs leaves out: each a
// problem, so the writer asks again, then has the template say it. In a
// news section it's the stories left out (by their StoryID): all of them
// when none is said, else each one, unless the section lets the model
// choose (relevant_only, or an instruction such as "skip sport").
func missing(f briefing.Facts, secs []briefing.ScriptSection) []Problem {
	var out []Problem
	have := func(id string) bool {
		_, ok := find(briefing.Script{Sections: secs}, id)
		return ok
	}
	for _, s := range f.Sections {
		if len(s.Items) == 0 {
			continue
		}
		if !briefing.HasStories(s) {
			if !have(s.ID) {
				out = append(out, Problem{Section: s.ID, Kind: KindMissing})
			}
			continue
		}
		var absent []Problem
		for i := range s.Items {
			if id := briefing.StoryID(s.ID, i); !have(id) {
				absent = append(absent, Problem{Section: id, Kind: KindMissing})
			}
		}
		if len(absent) < len(s.Items) && (s.RelevantOnly || s.Instruction != "") {
			continue
		}
		out = append(out, absent...)
	}
	return out
}

func find(s briefing.Script, id string) (briefing.ScriptSection, bool) {
	for _, x := range s.Sections {
		if x.ID == id {
			return x, true
		}
	}
	return briefing.ScriptSection{}, false
}

// notes are the show notes: what was said, with each section's links from
// the facts (never links the model wrote); a story's, its own.
func notes(f briefing.Facts, s briefing.Script) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Briefing for %s\n", f.Covers.Format("Monday 2 January 2006"))
	for _, sec := range s.Sections {
		fmt.Fprintf(&b, "\n%s\n%s\n", sec.Title, sec.Text)
		if _, it, ok := f.Story(sec.ID); ok {
			if it.URL != "" {
				fmt.Fprintf(&b, "- %s %s\n", firstLine(it), it.URL)
			}
			continue
		}
		for _, fs := range f.Sections {
			if fs.ID != sec.ID || briefing.HasStories(fs) {
				continue
			}
			for _, it := range fs.Items {
				if it.URL != "" {
					fmt.Fprintf(&b, "- %s %s\n", firstLine(it), it.URL)
				}
			}
		}
	}
	return b.String()
}

func firstLine(it briefing.Item) string {
	if t := it.Fields["title"]; t != "" {
		return t
	}
	return it.Text
}

// summarise writes the article summaries for the summary-mode sections:
// one model call each, at most maxArticles in all (the rest are read by
// the main prompt from their item text). A summary that fails the fact
// check against its own article is dropped. An unavailable model is an
// error: there's no point trying the briefing.
func (w *Writer) summarise(ctx context.Context, prov Provider, f briefing.Facts) (map[string]map[int]string, error) {
	out := map[string]map[int]string{}
	left := w.Settings.maxArticles()
	for _, s := range f.Sections {
		if s.Mode != briefing.ModeSummary {
			continue
		}
		for i, it := range s.Items {
			if it.Detail == "" {
				continue
			}
			if left <= 0 || ctx.Err() != nil {
				return out, nil
			}
			left--
			title := it.Fields["title"]
			if title == "" {
				title = it.Text
			}
			res, err := prov.Generate(ctx, Request{System: summarySystem, User: summaryPrompt(title, it.Detail), MaxTokens: 200})
			if errors.Is(err, ErrUnavailable) {
				return nil, err
			}
			if err != nil {
				w.log().Warn("briefing: article summary failed", "title", title, "err", err)
				continue
			}
			sum := strings.TrimSpace(res.Text)
			fields := make([]string, 0, len(it.Fields))
			for _, v := range it.Fields {
				fields = append(fields, v)
			}
			if probs := NewSources(append(fields, it.Text, it.Detail), "").Check(s.ID, sum); len(probs) > 0 {
				w.log().Warn("briefing: article summary failed the fact check; using the item's text", "title", title, "problems", fmt.Sprint(probs), "summary", sum)
				continue
			}
			// at most its sentences and words: a model may copy out a short
			// article whole (BSA-T12)
			if b := brief(sum); b != sum {
				w.log().Debug("briefing: article summary cut", "title", title, "words", len(strings.Fields(sum)), "kept", len(strings.Fields(b)))
				sum = b
			}
			w.log().Debug("briefing: article summary", "title", title, "took", res.Elapsed, "words", len(strings.Fields(sum)))
			if out[s.ID] == nil {
				out[s.ID] = map[int]string{}
			}
			out[s.ID][i] = sum
		}
	}
	return out, nil
}
