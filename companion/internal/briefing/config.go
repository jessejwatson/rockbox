// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"quaver/internal/briefing/learn"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/config"
)

// Config is ~/.config/quaver/briefing.yaml: the briefing's own file, apart
// from config.yaml, so it can be synced with the card's settings (DB-T8).
// Every section has a stable id.
type Config struct {
	// Enabled makes a briefing at a sync (off by default).
	Enabled bool `yaml:"enabled"`
	// OncePerDay makes only one for each day it covers: a sync whose day's
	// is on the card makes no other (DB-T17). nil is true; false makes one
	// at every sync.
	OncePerDay *bool `yaml:"once_per_day,omitempty"`
	// Timezone is the IANA zone the briefing's day and times are in
	// ("Australia/Sydney"); "" is this computer's.
	Timezone string `yaml:"timezone,omitempty"`
	// CutoffHour: a briefing made at or after this hour (local) covers
	// tomorrow, before it today. nil is DefaultCutoffHour.
	CutoffHour *int `yaml:"cutoff_hour,omitempty"`
	// NewsAllNew says every story new since the last briefing, from every
	// news feed (BSA-T06): not ranked by what the user listens to, no
	// max_items, and news isn't cut for length (max_words), so the
	// briefing grows. Off by default: the learned ranking.
	NewsAllNew bool `yaml:"news_all_new,omitempty"`
	// Sections are the briefing's parts, in the order they're said.
	Sections []SectionConfig `yaml:"sections"`
	// Profile is "About me" and the rest the writer knows of the user.
	Profile Profile `yaml:"profile"`
	// Writer chooses and configures the writer (DB-T2).
	Writer WriterConfig `yaml:"writer,omitempty"`
	// Voice chooses and configures the voice (DB-T3).
	Voice VoiceConfig `yaml:"voice,omitempty"`
	// After is what happens to a briefing once played (DB-T5), and
	// Schedule when one is made besides at sync (DB-T7): their tasks
	// decode them (Settings.Decode).
	After    Settings `yaml:"after,omitempty"`
	Schedule Settings `yaml:"schedule,omitempty"`
	// ClothingQuestion: the player asks whether the day's clothing advice
	// was right, and the answers tune it (BSA-T07). nil is on.
	ClothingQuestion *bool `yaml:"clothing_question,omitempty"`
}

// DefaultCutoffHour is the hour from which a briefing covers tomorrow.
const DefaultCutoffHour = 18

// SectionConfig is one section: the common fields, then each kind's own
// (unused ones are left out of the file).
type SectionConfig struct {
	ID      string `yaml:"id"`
	Kind    string `yaml:"kind"`
	Enabled bool   `yaml:"enabled"`
	// Title is the section's heading; "" is the kind's (DefaultTitle).
	Title string `yaml:"title,omitempty"`
	// Instruction is the user's rule for the writer, in plain English.
	Instruction string `yaml:"instruction,omitempty"`

	// weather: a place by name (looked up: Open-Meteo's geocoding), or
	// Lat and Lon.
	Place string   `yaml:"place,omitempty"`
	Lat   *float64 `yaml:"lat,omitempty"`
	Lon   *float64 `yaml:"lon,omitempty"`

	// calendar: ICS (iCalendar) URLs, webcal:// too.
	Calendars []string `yaml:"calendars,omitempty"`

	// news and instapaper: the feed (RSS or Atom; Instapaper's is the
	// unread list's RSS), how much of each item (ModeHeadlines, ...),
	// at most MaxItems (0: DefaultMaxItems), items about Skip topics left
	// out (any word or phrase in the title or description), and
	// RelevantOnly (the writer keeps only what matters to the user).
	URL          string   `yaml:"url,omitempty"`
	Mode         string   `yaml:"mode,omitempty"`
	MaxItems     int      `yaml:"max_items,omitempty"`
	Skip         []string `yaml:"skip,omitempty"`
	RelevantOnly bool     `yaml:"relevant_only,omitempty"`

	// new-on-card: what to say about this sync's new episodes and albums
	// (both when neither is set).
	Episodes *bool `yaml:"episodes,omitempty"`
	Albums   *bool `yaml:"albums,omitempty"`

	// url (DB-T06): URL above is a JSON document, whose Fields to say are
	// chosen, or a feed, used as news is (Mode, MaxItems, Skip). Headers
	// are the names of the request headers sent; their values are secrets,
	// kept in the keychain (HeaderAccount), never in this file.
	Fields  []FieldConfig `yaml:"fields,omitempty"`
	Headers []string      `yaml:"headers,omitempty"`

	// command (DB-T06): the program and its arguments, run as they are;
	// with Shell, a line for /bin/sh. LocalOnly sections: never on a card.
	Command []string `yaml:"command,omitempty"`
	Shell   bool     `yaml:"shell,omitempty"`

	// url and command: the longest it may take ("20s"; 0: the default,
	// DefaultURLTimeout or DefaultCommandTimeout).
	Timeout time.Duration `yaml:"timeout,omitempty"`
}

// FieldConfig is a value a url section takes from its JSON: where it is
// (parsePath: "current.temp", "items[].title") and what to call it ("" to
// say the value alone).
type FieldConfig struct {
	Label string `yaml:"label,omitempty"`
	Path  string `yaml:"path"`
}

// MaxTimeout is the longest Timeout a section may have.
const MaxTimeout = 5 * time.Minute

// LocalOnly reports whether the section belongs to this computer alone.
// A command section is never written to a card, and one found on a card
// must never be taken from it: a card could then run programs here (DB-T8).
func (sc SectionConfig) LocalOnly() bool { return sc.Kind == KindCommand }

// DefaultMaxItems is a news or Instapaper section's items when not set.
const DefaultMaxItems = 5

// DefaultTitle is a kind's heading.
func DefaultTitle(kind string) string {
	switch kind {
	case KindWeather:
		return "Weather"
	case KindCalendar:
		return "Your day"
	case KindNews:
		return "News"
	case KindInstapaper:
		return "From your reading list"
	case KindNewOnCard:
		return "New on your player"
	case KindURL:
		return "Update"
	case KindCommand:
		return "From your computer"
	}
	return kind
}

// TitleOr is the section's title, or its kind's.
func (sc SectionConfig) TitleOr() string {
	if sc.Title != "" {
		return sc.Title
	}
	return DefaultTitle(sc.Kind)
}

// WriterConfig chooses the writer: Kind "template" (the default, "") or
// "ai". The AI writer's settings (model, endpoint, ...) are the rest of
// the map: DB-T2 decodes them into its own type (Settings.Decode).
type WriterConfig struct {
	Kind     string   `yaml:"kind,omitempty"`
	Settings Settings `yaml:",inline"`
}

// VoiceConfig chooses the voice: ID (VoiceID passed to Voice.Speak), the
// engine and its settings in the rest of the map (DB-T3 decodes them).
type VoiceConfig struct {
	ID       string   `yaml:"id,omitempty"`
	Settings Settings `yaml:",inline"`
}

// Settings are a part's settings that its own task types (DB-T2, DB-T3,
// DB-T5, DB-T7): kept as they are in the file, decoded with Decode.
type Settings map[string]any

// Decode decodes the settings into v (a pointer to a struct with yaml
// tags), as if they were its YAML.
func (s Settings) Decode(v any) error {
	b, err := yaml.Marshal(map[string]any(s))
	if err != nil {
		return err
	}
	return yaml.Unmarshal(b, v)
}

// Encode replaces the settings with v's fields (a struct with yaml tags).
func (s *Settings) Encode(v any) error {
	b, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	m := Settings{}
	if err := yaml.Unmarshal(b, &m); err != nil {
		return err
	}
	*s = m
	return nil
}

// Env is what sources need besides their section's config.
type Env struct {
	HTTP *http.Client
	// Loc is the briefing's time zone.
	Loc *time.Location
	Log *slog.Logger
	// NewOnCard is this sync's new episodes and albums (the sync sets it).
	NewOnCard NewOnCard
	// AfterWrite, if set, runs once the script is written and before the
	// episode is made: the sync picks what plays after the briefing there
	// and adds "Up next: …" to the notes (DB-T05).
	AfterWrite func(ctx context.Context, f Facts, s *Script)
	// Geocode, weather and the rest default to the real services; tests
	// point them at fakes (BaseURLs).
	URLs BaseURLs
	// Secrets has the url sections' header values (HeaderAccount); nil is
	// the system's (keychain.Default).
	Secrets SecretStore
	// Produce, if set, makes the episode for this call (the sync sets it
	// to its session's: speaking, the files, state.json, progress); it
	// comes before the package's Produce.
	Produce func(ctx context.Context, f Facts, s Script) error
	// Mount is the card the briefing is for ("" when made away from it:
	// scheduled ahead, a preview); its preferences.json ranks the news
	// (BSA-T06), else this computer's copy of the last card's.
	Mount string
	// News, if set, is the news preferences to use in place of Mount's
	// (tests).
	News *learn.NewsView

	// set by GatherFor: news is chosen across feeds there (chooseNews),
	// news_all_new, and the briefing's time
	gathering bool
	allNew    bool
	now       time.Time
	// Stage, if set, is told where the briefing is (DB-T15, for the
	// sync's progress): StageSources with how many sources are done of
	// how many, then StageWriting.
	Stage func(stage string, done, total int)
	// Comfort is the temperatures the advice uses; zero: LearnedComfort's
	// (BSA-T07), else the defaults.
	Comfort Comfort
	// Advised, if set, is told the briefing's clothing advice once it's
	// written: the day it covers (YYYY-MM-DD) and the sentence, "" if it
	// gave none (BSA-T07: the sync asks the player about it).
	Advised func(day, clothing string)
}

// The stages Env.Stage is told of (DB-T15).
const (
	StageSources = "sources"
	StageWriting = "writing"
)

// stage tells env.Stage, if set.
func (env *Env) stage(stage string, done, total int) {
	if env.Stage != nil {
		env.Stage(stage, done, total)
	}
}

// BaseURLs are the services' addresses (tests replace them).
type BaseURLs struct {
	Geocoding string // https://geocoding-api.open-meteo.com
	Forecast  string // https://api.open-meteo.com
}

// NewOnCard is what a sync put on the card.
type NewOnCard struct {
	Episodes []NewEpisode `json:"episodes,omitempty"`
	Albums   []NewAlbum   `json:"albums,omitempty"`
}

// NewEpisode is a podcast episode a sync added.
type NewEpisode struct {
	Show, Title string
	Published   time.Time
}

// NewAlbum is an album a sync added songs of.
type NewAlbum struct {
	Artist, Album string
	Songs         int
}

// Path is briefing.yaml in the config folder.
func Path() string { return filepath.Join(config.Dir(), "briefing.yaml") }

// Load reads briefing.yaml; a missing file is DefaultConfig.
func Load() (*Config, error) {
	b, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return nil, err
	}
	c := &Config{}
	if err := yaml.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("briefing.yaml: %w", err)
	}
	return c, c.Validate()
}

// Save writes briefing.yaml.
func (c *Config) Save() error {
	if err := c.Validate(); err != nil {
		return err
	}
	b, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if err := config.WriteAtomic(Path(), b, c.perm(b)); err != nil {
		return err
	}
	config.Saved() // the changes get their time, for the card (DB-T08)
	return nil
}

// perm is briefing.yaml's mode: only the user may read it once it has a
// private link or a login, or this computer has a vault (SET-T04), which
// brings them. One that's private already stays so.
func (c *Config) perm(b []byte) os.FileMode {
	private := config.HideLogins(string(b)) != string(b)
	for _, s := range c.Sections {
		private = private || len(s.Calendars) > 0 || s.Kind == KindInstapaper && s.URL != ""
	}
	if fi, err := os.Stat(Path()); err == nil && fi.Mode().Perm()&0o077 == 0 {
		private = true
	}
	if _, err := os.Stat(filepath.Join(config.Dir(), "vault.json")); err == nil { // cardsettings.LocalVaultPath
		private = true
	}
	if private {
		return 0o600
	}
	return 0o644
}

// DefaultConfig is a new briefing: off, with weather, the calendar (no
// URL yet: skipped until one is added) and what's new on the card.
func DefaultConfig() *Config {
	return &Config{Sections: []SectionConfig{
		{ID: "weather", Kind: KindWeather, Enabled: true},
		{ID: "new-on-card", Kind: KindNewOnCard, Enabled: true},
	}}
}

// AskClothing says the player asks about the clothing advice
// (ClothingQuestion).
func (c *Config) AskClothing() bool { return c.ClothingQuestion == nil || *c.ClothingQuestion }

// SetAskClothing sets ClothingQuestion, always written out.
func (c *Config) SetAskClothing(on bool) { c.ClothingQuestion = &on }

// Once says only one briefing is made for each day (OncePerDay).
func (c *Config) Once() bool { return c.OncePerDay == nil || *c.OncePerDay }

// SetOnce sets OncePerDay. Always written out, so a change back to the
// default travels with the card's settings too.
func (c *Config) SetOnce(on bool) { c.OncePerDay = &on }

// Cutoff is the cutoff hour.
func (c *Config) Cutoff() int {
	if c.CutoffHour == nil {
		return DefaultCutoffHour
	}
	return *c.CutoffHour
}

// Location is the briefing's time zone: timezone, else this computer's,
// by its IANA name when one is found (SystemZone), else time.Local.
func (c *Config) Location() (*time.Location, error) {
	if c.Timezone == "" {
		if name := SystemZone(); name != "" {
			if l, err := time.LoadLocation(name); err == nil {
				return l, nil
			}
		}
		return time.Local, nil
	}
	return time.LoadLocation(c.Timezone)
}

// CoversDay is the day a briefing made at now covers, at midnight in loc:
// tomorrow from the cutoff hour, else today.
func CoversDay(now time.Time, loc *time.Location, cutoff int) time.Time {
	t := now.In(loc)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	if t.Hour() >= cutoff {
		day = day.AddDate(0, 0, 1)
	}
	return day
}

// Section is the section with the id, or nil.
func (c *Config) Section(id string) *SectionConfig {
	for i := range c.Sections {
		if c.Sections[i].ID == id {
			return &c.Sections[i]
		}
	}
	return nil
}

// NewID is a new section's id: its kind, then kind-2, kind-3, ...
func (c *Config) NewID(kind string) string {
	id := kind
	for n := 2; c.Section(id) != nil; n++ {
		id = fmt.Sprintf("%s-%d", kind, n)
	}
	return id
}

// Validate checks the config.
func (c *Config) Validate() error {
	if c.CutoffHour != nil && (*c.CutoffHour < 0 || *c.CutoffHour > 24) {
		return fmt.Errorf("briefing.yaml: cutoff_hour must be 0 to 24")
	}
	if _, err := c.Location(); err != nil {
		return fmt.Errorf("briefing.yaml: timezone: %w", err)
	}
	seen := map[string]bool{}
	for _, s := range c.Sections {
		switch {
		case s.ID == "":
			return fmt.Errorf("briefing.yaml: a %s section has no id", s.Kind)
		case seen[s.ID]:
			return fmt.Errorf("briefing.yaml: two sections have the id %q", s.ID)
		case !validKind(s.Kind):
			return fmt.Errorf("briefing.yaml: section %s: kind must be one of %s", s.ID, strings.Join(Kinds, ", "))
		}
		seen[s.ID] = true
		if s.Timeout < 0 || s.Timeout > MaxTimeout {
			return fmt.Errorf("briefing.yaml: section %s: timeout must be at most %s", s.ID, MaxTimeout)
		}
		switch s.Mode {
		case "", ModeHeadlines, ModeOneSentence, ModeSummary:
		default:
			return fmt.Errorf("briefing.yaml: section %s: mode must be %s, %s or %s", s.ID, ModeHeadlines, ModeOneSentence, ModeSummary)
		}
	}
	return nil
}

func validKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}
