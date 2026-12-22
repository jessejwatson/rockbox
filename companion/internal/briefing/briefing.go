// SPDX-License-Identifier: GPL-2.0-or-later

// Package briefing makes the Daily Briefing: a spoken episode the companion
// makes at sync and puts in the player's Podcasts. The pipeline:
//
//	sources → Facts → Writer (AI or template) → Script → Voice → episode with chapters
//
// Sources (weather, calendar, news, Instapaper, new on the card) each fetch
// one Section of Facts. A Writer turns the Facts, the user's Profile and
// each section's Instruction into a Script: what's said, section by
// section, plus show notes. A Voice speaks each section; the episode is
// the sections' audio, one chapter each (DB-T3).
//
// This file holds the contracts the parts share (DB-T01): the AI writer
// (DB-T2) and the voice and episode (DB-T3) build on them.
package briefing

import (
	"context"
	"time"
)

// Facts are what a briefing is about: everything the writer may say, and
// nothing else. Each section's items carry the exact values (Item.Fields)
// a writer's fact check compares its script against.
type Facts struct {
	// Generated is when the facts were fetched.
	Generated time.Time `json:"generated"`
	// Covers is the day the briefing is about, at midnight in Location:
	// tomorrow when made after the cutoff hour (18:00 by default), else
	// today (CoversDay).
	Covers time.Time `json:"covers"`
	// Location is the time zone the times are in ("Australia/Sydney"), and
	// Place the user's place name for the weather, if set ("Newcastle").
	Location string `json:"location"`
	Place    string `json:"place,omitempty"`
	// Sections are in the order the user set (Config.Sections), the
	// enabled ones that fetched without error.
	Sections []Section `json:"sections"`
	// Warnings are the sources that failed (a section left out), for the
	// log and the preview; never spoken.
	Warnings []string `json:"warnings,omitempty"`
	// Failed are the same failures by section id (the error alone), for
	// a per-section status (the TUI's preview).
	Failed map[string]string `json:"failed,omitempty"`
}

// Section is one part of the briefing: one source's facts.
type Section struct {
	// ID is the section's id in the config (stable: "weather", "news-2").
	ID string `json:"id"`
	// Kind is the source: KindWeather, KindCalendar, KindNews,
	// KindInstapaper, KindNewOnCard, KindURL, KindCommand.
	Kind string `json:"kind"`
	// Title is the heading, spoken and the chapter's name ("Weather").
	Title string `json:"title"`
	// Instruction is the user's plain-English rule for this section ("only
	// mention rain if it's over 40%", "skip sport"). The template writer
	// ignores it; the AI writer follows it.
	Instruction string `json:"instruction,omitempty"`
	// RelevantOnly asks the writer to keep only items relevant to the user
	// (Profile), and to drop the section if none is (news "only if
	// relevant to me").
	RelevantOnly bool `json:"relevant_only,omitempty"`
	// Mode is how much of each item to say, for news and Instapaper:
	// ModeHeadlines, ModeOneSentence or ModeSummary. "" for other kinds.
	Mode string `json:"mode,omitempty"`
	// Items are the facts, in the order to say them.
	Items []Item `json:"items"`
	// Hours are every hour of the day's weather (a weather section only),
	// for working out advice (Advise): never said or sent to the AI
	// writer, which gets the advice instead. Fields as the hours' items.
	Hours []Item `json:"hours,omitempty"`
}

// Item is one fact: an hour's weather, an event, a headline, an episode.
type Item struct {
	// Text is the fact in plain words, as the template writer would say
	// it ("Team meeting, 9:30 to 10:00, Room 4").
	Text string `json:"text"`
	// Time and End are when, if the item has a time (an event, an hour);
	// zero otherwise. In Facts.Location.
	Time time.Time `json:"time,omitempty"`
	End  time.Time `json:"end,omitempty"`
	// URL is the item's link (an article, an event's page), for the show
	// notes.
	URL string `json:"url,omitempty"`
	// Fields are the exact values the item states, by name, for the
	// writer's fact check: "max_c": "24", "start": "09:30", "title":
	// "Team meeting", "source": "ABC News". Each kind's names are in its
	// source's doc comment.
	Fields map[string]string `json:"fields,omitempty"`
	// Detail is the article's full text (news and Instapaper in
	// ModeSummary, extracted from its page), for the writer to summarise;
	// "" otherwise.
	Detail string `json:"detail,omitempty"`
}

// The section kinds (Section.Kind, SectionConfig.Kind).
const (
	KindWeather    = "weather"
	KindCalendar   = "calendar"
	KindNews       = "news"
	KindInstapaper = "instapaper"
	KindNewOnCard  = "new-on-card"
	KindURL        = "url"     // any JSON or RSS address (DB-T06)
	KindCommand    = "command" // a program of the user's, this computer only (DB-T06)
)

// Kinds are the section kinds, in the order `quaver briefing add` lists them.
var Kinds = []string{KindWeather, KindCalendar, KindNews, KindInstapaper, KindNewOnCard, KindURL, KindCommand}

// How much of each news or Instapaper item is said (Section.Mode).
const (
	ModeHeadlines   = "headlines"    // the headline only
	ModeOneSentence = "one-sentence" // the headline and one sentence (the feed's description)
	ModeSummary     = "summary"      // a summary of the article (Item.Detail)
)

// Profile is who the briefing is for: what the writer knows of the user.
type Profile struct {
	// About is the user's "About me", in their words: what they do, what
	// matters to them, what to leave out.
	About string `yaml:"about,omitempty" json:"about,omitempty"`
	// Name is what to call the user ("Jesse"), "" for none.
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
	// Commute is how and when they travel ("bike", "train"), and
	// CommuteTime when they leave ("07:45"); "" if not set.
	Commute     string `yaml:"commute,omitempty" json:"commute,omitempty"`
	CommuteTime string `yaml:"commute_time,omitempty" json:"commute_time,omitempty"`
	// WorkHours are their working hours ("08:30-17:00"), "" if not set.
	WorkHours string `yaml:"work_hours,omitempty" json:"work_hours,omitempty"`
	// Clothing asks for what to wear given the weather ("suggest a
	// jacket if under 15°C"), "" for no advice.
	Clothing string `yaml:"clothing,omitempty" json:"clothing,omitempty"`
}

// Writer turns facts into a script. The template writer (TemplateWriter)
// is always available; the AI writer (DB-T2) falls back to it.
type Writer interface {
	Write(ctx context.Context, f Facts, p Profile, o Options) (Script, error)
}

// Options are how a writer writes.
type Options struct {
	// Now is the time the briefing is made (greetings: "Good evening").
	Now time.Time
	// MaxWords is a guide to the whole script's length (0: no limit).
	MaxWords int
	// Comfort is the user's temperatures for advice (Advise); zero
	// fields are DefaultComfort's.
	Comfort Comfort
	// Writer is the writer's own config (briefing.yaml writer:), for the
	// AI writer: model, endpoint and the rest (DB-T2).
	Writer WriterConfig
}

// Script is what's said: one part per section, in order, and show notes.
type Script struct {
	// Sections are the spoken parts, one per Facts section kept (a writer
	// may drop one with nothing relevant), plus an intro and outro if the
	// writer makes them (IDs IntroID and OutroID).
	Sections []ScriptSection `json:"sections"`
	// Notes is the full text with links, for the episode's show notes
	// (B1-T59's sidecar).
	Notes string `json:"notes"`
	// Writer says which writer wrote it ("template", "ai:<model>").
	Writer string `json:"writer"`
}

// ScriptSection is one spoken part: one chapter of the episode.
type ScriptSection struct {
	ID    string `json:"id"`    // the Facts section's id, or IntroID / OutroID
	Title string `json:"title"` // the chapter's title
	Text  string `json:"text"`  // what's said, plain text, no markup
}

// The ids of the parts a writer adds around the sections.
const (
	IntroID = "intro"
	OutroID = "outro"
)

// Voice speaks text (DB-T3 implements it: a local or cloud text-to-speech).
type Voice interface {
	// Speak writes the spoken text to an audio file and returns its path
	// and length. voiceID is the config's voice (VoiceConfig.ID), "" for
	// the default.
	Speak(ctx context.Context, text, voiceID string) (path string, dur time.Duration, err error)
}

// Source fetches one kind of section.
type Source interface {
	// Fetch fetches the facts for one configured section, for the day
	// covers (midnight in the briefing's location). An error leaves the
	// section out of the briefing (a warning), never fails it.
	Fetch(ctx context.Context, sc SectionConfig, env *Env, covers time.Time) (Section, error)
}
