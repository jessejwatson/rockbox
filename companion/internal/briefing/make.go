// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"quaver/internal/briefing/learn"
	"sort"
	"strings"
	gosync "sync"
	"time"
)

// NewOnCardSource is the new-on-card source: what this sync put on the
// card (Env.NewOnCard), episodes then albums.
//
// Fields: an episode's show, episode, published (2006-01-02); an album's
// artist, album, songs.
type NewOnCardSource struct{}

func (NewOnCardSource) Fetch(ctx context.Context, sc SectionConfig, env *Env, covers time.Time) (Section, error) {
	sec := Section{ID: sc.ID, Kind: sc.Kind, Title: sc.TitleOr(), Instruction: sc.Instruction}
	both := sc.Episodes == nil && sc.Albums == nil
	if both || sc.Episodes != nil && *sc.Episodes {
		eps := append([]NewEpisode(nil), env.NewOnCard.Episodes...)
		sort.SliceStable(eps, func(i, j int) bool { return eps[i].Show < eps[j].Show })
		for _, e := range eps {
			f := map[string]string{"show": e.Show, "episode": e.Title}
			if !e.Published.IsZero() {
				f["published"] = e.Published.Format("2006-01-02")
			}
			sec.Items = append(sec.Items, Item{Text: "A new episode of " + e.Show + ": " + e.Title + ".", Fields: f, Time: e.Published})
		}
	}
	if both || sc.Albums != nil && *sc.Albums {
		for _, a := range env.NewOnCard.Albums {
			f := map[string]string{"artist": a.Artist, "album": a.Album, "songs": fmt.Sprint(a.Songs)}
			sec.Items = append(sec.Items, Item{Text: "New music: " + a.Album + " by " + a.Artist + ".", Fields: f})
		}
	}
	return sec, nil
}

// Sources are the sources by kind.
var Sources = map[string]Source{
	KindWeather:    Weather{},
	KindCalendar:   Calendar{},
	KindNews:       News{},
	KindInstapaper: News{},
	KindNewOnCard:  NewOnCardSource{},
	KindURL:        URLSource{},
	KindCommand:    CommandSource{},
}

// SourceTimeout is the longest one source may take.
var SourceTimeout = 45 * time.Second

// Gather fetches the enabled sections' facts for a briefing made at now.
// Sources run at once; one that fails is a warning (Facts.Warnings, and
// the log), its section left out. A section with nothing to say (no
// events, nothing new) is kept: the writer says so, or drops it.
func Gather(ctx context.Context, cfg *Config, env *Env, now time.Time) (Facts, error) {
	return GatherFor(ctx, cfg, env, now, time.Time{})
}

// GatherFor is Gather for a given day (midnight in the briefing's zone; a
// scheduled run's own day), zero: by the cutoff hour.
func GatherFor(ctx context.Context, cfg *Config, env *Env, now, covers time.Time) (Facts, error) {
	loc, err := cfg.Location()
	if err != nil {
		return Facts{}, err
	}
	if env.Loc == nil {
		env.Loc = loc
	}
	if env.Log == nil {
		env.Log = slog.New(slog.DiscardHandler)
	}
	if env.HTTP == nil {
		env.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if covers.IsZero() {
		covers = CoversDay(now, loc, cfg.Cutoff())
	} else {
		covers = CoversDay(covers, loc, 24) // midnight that day
	}
	f := Facts{Generated: now, Covers: covers, Location: loc.String(), AllNew: cfg.NewsAllNew}
	// BSA-T06: news is chosen once every feed is in, by what's been learned
	env.now, env.allNew, env.gathering = now, cfg.NewsAllNew, true
	defer func() { env.gathering = false }()
	if env.News == nil {
		env.News = loadNews(env, now)
	}
	type result struct {
		sec Section
		err error
	}
	var enabled []SectionConfig
	for _, sc := range cfg.Sections {
		if sc.Enabled {
			enabled = append(enabled, sc)
		}
		if sc.Kind == KindWeather && f.Place == "" {
			f.Place = sc.Place
		}
	}
	res := make([]result, len(enabled))
	var wg gosync.WaitGroup
	var mu gosync.Mutex
	fetched := 0
	env.stage(StageSources, 0, len(enabled))
	for i, sc := range enabled {
		src, ok := Sources[sc.Kind]
		if !ok {
			res[i].err = fmt.Errorf("no source for kind %q", sc.Kind)
			continue
		}
		wg.Add(1)
		go func(i int, sc SectionConfig) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil { // a source's bug: that section only
					res[i].err = fmt.Errorf("source failed: %v", r)
				}
			}()
			sctx, cancel := context.WithTimeout(ctx, max(SourceTimeout, sc.Timeout+5*time.Second)) // a section's own timeout ends it first
			defer cancel()
			res[i].sec, res[i].err = src.Fetch(sctx, sc, env, covers)
			mu.Lock() // DB-T15: told in order, one at a time
			fetched++
			env.stage(StageSources, fetched, len(enabled))
			mu.Unlock()
		}(i, sc)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return f, ctx.Err()
	}
	var taken []Item
	for i := range res {
		if res[i].err == nil && enabled[i].Kind == KindNews {
			taken = append(taken, chooseNews(env, enabled[i], &res[i].sec, taken)...)
			fetchArticles(ctx, env, &res[i].sec)
		}
	}
	for i, r := range res {
		if r.err != nil {
			w := fmt.Sprintf("%s (%s): %v", enabled[i].TitleOr(), enabled[i].ID, r.err)
			f.Warnings = append(f.Warnings, w)
			if f.Failed == nil {
				f.Failed = map[string]string{}
			}
			f.Failed[enabled[i].ID] = r.err.Error()
			env.Log.Warn("briefing: a section left out", "section", enabled[i].ID, "kind", enabled[i].Kind, "err", r.err)
			continue
		}
		f.Sections = append(f.Sections, r.sec)
	}
	return f, nil
}

// loadNews is the news preferences for a briefing (BSA-T06): the card's
// (Env.Mount), saved as this computer's copy, or, away from the card or
// when it can't be read, the copy of the last card's.
func loadNews(env *Env, now time.Time) *learn.NewsView {
	if env.Mount != "" {
		p, recovered, err := learn.Load(env.Mount)
		if recovered != nil {
			env.Log.Warn("briefing: the news preferences", "problem", recovered)
		}
		if err == nil {
			if err := p.SaveCopy(); err != nil {
				env.Log.Warn("briefing: the copy of the news preferences wasn't saved", "err", err)
			}
			return p.NewsView(now)
		}
		env.Log.Warn("briefing: the card's news preferences can't be read; this computer's copy is used", "err", err)
	}
	return learn.LoadCopy().NewsView(now)
}

// LearnedComfort is the comfort learned from the clothing question's
// answers (BSA-T07, learn/comfort.go): from preferences.json on the card at
// mount, or, with mount "" or a card whose file can't be read, this
// computer's copy of the last card's (loadNews saves it). Zero fields are
// the defaults. Run and MakeFor use it when Env.Comfort is unset.
func LearnedComfort(mount string, now time.Time) Comfort {
	if mount != "" {
		// a file it had to recover from (unreadable) has lost what was
		// learned: the copy still has it
		if p, recovered, err := learn.Load(mount); err == nil && recovered == nil {
			return Comfort(learn.ComfortOf(p, now))
		}
	}
	return Comfort(learn.ComfortOf(learn.LoadCopy(), now))
}

// newsView is the news preferences chooseNews uses: none (nothing
// learned, nothing told) outside a briefing's Gather unless Env.News is
// set.
func (env *Env) newsView() *learn.NewsView {
	if env.News != nil {
		return env.News
	}
	return (*learn.Preferences)(nil).NewsView(env.newsNow())
}

func (env *Env) newsNow() time.Time {
	if env.now.IsZero() {
		return time.Now()
	}
	return env.now
}

// setInterest gives a story its learned score, the AI writer's hint.
func setInterest(it *Item, score float64) { it.Interest = score }

// NewAIWriter makes the AI writer from the config (DB-T2 sets it in its
// package's init); nil: only the template writer.
var NewAIWriter func(WriterConfig) (Writer, error)

// WriterFor is the config's writer: the AI writer (falling back to the
// template's when it fails), or the template writer. kind overrides the
// config's ("template", "ai"; "" the config's).
func WriterFor(cfg *Config, kind string) (Writer, error) {
	if kind == "" {
		kind = cfg.Writer.Kind
	}
	switch kind {
	case "", "template":
		return TemplateWriter{}, nil
	case "ai":
		if NewAIWriter == nil {
			return nil, errors.New("the AI writer isn't in this version of quaver; use the template writer")
		}
		w, err := NewAIWriter(cfg.Writer)
		if err != nil {
			return nil, err
		}
		return fallback{w}, nil
	}
	return nil, fmt.Errorf("unknown writer %q (template or ai)", kind)
}

// fallback is a writer that the template writer stands in for when it
// fails.
type fallback struct{ Writer }

func (f fallback) Write(ctx context.Context, facts Facts, p Profile, o Options) (Script, error) {
	s, err := f.Writer.Write(ctx, facts, p, o)
	if err == nil || ctx.Err() != nil {
		return s, err
	}
	t, terr := TemplateWriter{}.Write(ctx, facts, p, o)
	if terr != nil {
		return s, err
	}
	t.Writer = "template (the AI writer failed: " + err.Error() + ")"
	return t, nil
}

// Produce makes the episode from a script and puts it on the card (DB-T3
// sets it in its package's init): the voice, the chapters, the show
// notes. nil: the sync logs the script and stops there.
var Produce func(ctx context.Context, mount string, f Facts, s Script, cfg *Config, log *slog.Logger) error

// Make is a briefing's facts and script, made at now.
func Make(ctx context.Context, cfg *Config, env *Env, w Writer, now time.Time) (Facts, Script, error) {
	return MakeFor(ctx, cfg, env, w, now, time.Time{})
}

// MakeFor is Make for a given day (GatherFor).
func MakeFor(ctx context.Context, cfg *Config, env *Env, w Writer, now, covers time.Time) (Facts, Script, error) {
	f, err := GatherFor(ctx, cfg, env, now, covers)
	if err != nil {
		return f, Script{}, err
	}
	env.stage(StageWriting, 0, 0)
	if env.Comfort == (Comfort{}) {
		env.Comfort = LearnedComfort("", now) // no card here: this computer's copy
	}
	s, err := w.Write(ctx, f, cfg.Profile, Options{Now: now, Writer: cfg.Writer, Comfort: env.Comfort})
	return f, s, err
}

// Run makes the briefing at a sync (after the podcasts) and hands it to
// Produce for the card at mount: the config's writer, the template
// writer if that can't be made. A source that fails is a warning (the
// log); the error is the briefing's, which the sync logs as a warning.
func Run(ctx context.Context, cfg *Config, env *Env, mount string, now time.Time) error {
	if env.Log == nil {
		env.Log = slog.New(slog.DiscardHandler)
	}
	if env.Mount == "" {
		env.Mount = mount // its preferences rank the news (BSA-T06)
	}
	w, err := WriterFor(cfg, "")
	if err != nil {
		env.Log.Warn("briefing: the template writer stands in", "err", err)
		w = TemplateWriter{}
	}
	if env.Comfort == (Comfort{}) {
		env.Comfort = LearnedComfort(mount, now) // BSA-T07: the card's
	}
	f, s, err := Make(ctx, cfg, env, w, now)
	if err != nil {
		return err
	}
	if env.Advised != nil {
		env.Advised(f.Covers.Format("2006-01-02"), ClothingAdvice(f, cfg.Profile, env.Comfort, now))
	}
	words := 0
	for _, sec := range s.Sections {
		words += len(strings.Fields(sec.Text))
	}
	env.Log.Info("briefing: written", "covers", f.Covers.Format("2006-01-02"), "sections", len(f.Sections),
		"left_out", len(f.Warnings), "writer", s.Writer, "words", words)
	if env.AfterWrite != nil {
		env.AfterWrite(ctx, f, &s)
	}
	if env.Produce != nil {
		return env.Produce(ctx, f, s)
	}
	if Produce == nil {
		env.Log.Info("briefing: no voice in this version; the script is not put on the card", "script", s.Text())
		return nil
	}
	return Produce(ctx, mount, f, s, cfg, env.Log)
}

// Text is the script's spoken text, section by section.
func (s Script) Text() string {
	var parts []string
	for _, sec := range s.Sections {
		parts = append(parts, sec.Text)
	}
	return strings.Join(parts, "\n\n")
}
