// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"quaver/internal/briefing"
)

const briefingUsage = `quaver briefing: the Daily Briefing, a spoken episode made at a sync,
once for each day

  quaver briefing                 the briefing's sections and settings (list)
  quaver briefing enable|disable  make one when syncing, or don't
  quaver briefing add KIND [flags]
                                  add a section: weather, calendar, news,
                                  instapaper, new-on-card (quaver briefing add KIND -h)
  quaver briefing remove ID       remove a section
  quaver briefing move ID POS     move a section to position POS (1 is first)
  quaver briefing set ID FIELD VALUE...
                                  change a section: instruction, title, enabled,
                                  place, lat, lon, calendars, url, mode, max_items,
                                  skip, relevant_only, episodes, albums, timeout
                                  e.g. quaver briefing set weather instruction "only mention rain over 40%"
  quaver briefing set profile FIELD VALUE
                                  name, commute, commute_time, work_hours, clothing
  quaver briefing set timezone ZONE | cutoff_hour HOUR | writer template|ai
                                  from cutoff_hour (18), a briefing covers tomorrow
  quaver briefing set once-per-day on|off
                                  on (the default): one for each day it covers;
                                  off: a new one at every sync
  quaver briefing set news-all-new on|off
                                  off (the default): the stories you tend to listen
                                  to, max_items a feed; on: every new story from
                                  every feed, unranked, uncapped (it grows longer)
  quaver briefing set clothing_question on|off
                                  on (the default): the player asks whether the
                                  day's clothing advice was right, and learns
  quaver briefing about           edit "About me" in $EDITOR (--text TEXT: set it)
  quaver briefing preview [--writer template|ai] [--at TIME] [--json]
                                  fetch the facts and write the script now, and
                                  print both (no audio, nothing on the card)
`

// briefingCommands are `quaver briefing` subcommands added from other
// files: each registers itself in an init (DB-T02: setup, writer; DB-T06:
// header, test). Their usage lines go in briefingHelp. The built-in
// commands come first; a registered name can't replace one.
var briefingCommands = map[string]func(w io.Writer, args []string) error{}

// briefingHelp are registered commands' lines for `quaver briefing help`.
var briefingHelp []string

// briefingAddKinds are `add KIND`'s flags for kinds added from other files
// (DB-T06: url, command): register sets the kind's flags on fs, writing
// into sc, and returns a check run after parsing (nil: none), which also
// takes what's left in fs.Args().
var briefingAddKinds = map[string]func(fs *flag.FlagSet, sc *briefing.SectionConfig) func() error{}

// briefingSetupStep is one part's setup, which `quaver briefing setup` runs
// (DB-T03: the voice, Order 10; DB-T02: the writer, Order 20). Run prints
// what it does to w; an error is that part's, and the next steps still run.
type briefingSetupStep struct {
	Name  string // "voice", "writer"
	Order int    // the steps run lowest first
	Run   func(ctx context.Context, w io.Writer) error
}

// briefingSetupSteps are the registered setup steps: each part appends its
// own in an init.
var briefingSetupSteps []briefingSetupStep

// briefingEnv is the sources' environment (tests point it at fakes).
var briefingEnv = func() *briefing.Env { return &briefing.Env{} }

// briefingNow is the time (tests set it).
var briefingNow = time.Now

func briefingCmd(w io.Writer, args []string) error {
	cmd := "list"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Fprint(w, briefingUsage)
		for _, l := range briefingHelp {
			fmt.Fprintln(w, l)
		}
		return nil
	}
	cfg, err := briefing.Load()
	if err != nil {
		return err
	}
	save := func(msg string, a ...any) error {
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Fprintf(w, msg+"\n", a...)
		return nil
	}
	switch cmd {
	case "list", "ls":
		return briefingList(w, cfg)
	case "enable", "on":
		cfg.Enabled = true
		return save("The Daily Briefing is on: one is made " + briefingWhen(cfg) + " (quaver briefing preview to hear what it says).")
	case "disable", "off":
		cfg.Enabled = false
		return save("The Daily Briefing is off.")
	case "add":
		sc, pos, err := briefingAddFlags(w, cfg, args)
		if err != nil || sc == nil {
			return err
		}
		// the only section of the kind, never set up (the default weather
		// with no place): fill that one in, not a second (kind-2)
		if old := unsetSection(cfg, sc.Kind); old != nil && sc.ID == cfg.NewID(sc.Kind) {
			if sc.Title == "" {
				sc.Title = old.Title
			}
			if sc.Instruction == "" {
				sc.Instruction = old.Instruction
			}
			sc.ID = old.ID
			*old = *sc
			if pos > 0 {
				moveSection(cfg, sc.ID, pos)
			}
			return save("Filled in the %s section, which wasn't set up yet, rather than adding a second one. %s", sc.ID, addHint(sc))
		}
		cfg.Sections = append(cfg.Sections, *sc)
		if err := cfg.Validate(); err != nil {
			return err
		}
		if err := setHeaders(w, briefingIn, *sc, sc.Headers); err != nil { // url (DB-T06)
			return err
		}
		if pos > 0 {
			moveSection(cfg, sc.ID, pos)
		}
		return save("Added %s (%s). %s", sc.ID, sc.TitleOr(), addHint(sc))
	case "remove", "rm":
		if len(args) != 1 {
			return errors.New("usage: quaver briefing remove ID")
		}
		if cfg.Section(args[0]) == nil {
			return noSection(cfg, args[0])
		}
		gone := *cfg.Section(args[0])
		var kept []briefing.SectionConfig
		for _, s := range cfg.Sections {
			if s.ID != args[0] {
				kept = append(kept, s)
			}
		}
		cfg.Sections = kept
		if err := save("Removed %s.", args[0]); err != nil {
			return err
		}
		briefing.ForgetHeaders(gone, briefingSecrets)
		return nil
	case "move", "mv":
		if len(args) != 2 {
			return errors.New("usage: quaver briefing move ID POSITION")
		}
		pos, err := strconv.Atoi(args[1])
		if err != nil || pos < 1 {
			return fmt.Errorf("position must be 1 or more, not %q", args[1])
		}
		if cfg.Section(args[0]) == nil {
			return noSection(cfg, args[0])
		}
		moveSection(cfg, args[0], pos)
		return save("Moved %s: it's number %d of %d.", args[0], indexOf(cfg, args[0])+1, len(cfg.Sections))
	case "set":
		if err := briefingSet(cfg, args); err != nil {
			return err
		}
		return save("Saved.")
	case "about":
		fs := flag.NewFlagSet("briefing about", flag.ContinueOnError)
		fs.SetOutput(w)
		text := fs.String("text", "", "set it to this, without an editor")
		show := fs.Bool("show", false, "print it")
		if err := fs.Parse(args); err != nil {
			return err
		}
		switch {
		case *show:
			fmt.Fprintln(w, cfg.Profile.About)
			return nil
		case *text != "":
			cfg.Profile.About = strings.TrimSpace(*text)
		default:
			t, err := editText(cfg.Profile.About)
			if err != nil {
				return err
			}
			cfg.Profile.About = t
		}
		return save("Saved \"About me\" (%d words).", len(strings.Fields(cfg.Profile.About)))
	case "preview":
		return briefingPreview(w, cfg, args)
	}
	if fn, ok := briefingCommands[cmd]; ok {
		return fn(w, args)
	}
	fmt.Fprint(w, briefingUsage)
	return fmt.Errorf("unknown briefing command %q", cmd)
}

// briefingWhen is how often one is made (DB-T17).
func briefingWhen(cfg *briefing.Config) string {
	if cfg.Once() {
		return "once for each day, when syncing"
	}
	return "at every sync"
}

func briefingList(w io.Writer, cfg *briefing.Config) error {
	on := "off (quaver briefing enable)"
	if cfg.Enabled {
		on = "on: made " + briefingWhen(cfg)
		if cfg.Once() {
			on += " (quaver briefing remake for a new one now)"
		}
	}
	loc, _ := cfg.Location()
	fmt.Fprintf(w, "Daily Briefing: %s\n", on)
	fmt.Fprintf(w, "Covers today until %02d:00, then tomorrow (%s). Writer: %s.\n", cfg.Cutoff(), loc, or(cfg.Writer.Kind, "template"))
	if cfg.NewsAllNew { // BSA-T06
		fmt.Fprintln(w, "News: all new stories, from every feed (quaver briefing set news-all-new off: the ones you tend to listen to)")
	} else {
		fmt.Fprintln(w, "News: the stories you tend to listen to, each feed's max_items (news-all-new on: every new story)")
	}
	if cfg.Enabled { // BSA-T07: only while there's a briefing to ask about
		if cfg.AskClothing() {
			fmt.Fprintln(w, "Clothing question: on: the player asks if the advice was right, and learns")
		} else {
			fmt.Fprintln(w, "Clothing question: off (quaver briefing set clothing_question on)")
		}
	}
	if cfg.Profile.About == "" {
		fmt.Fprintln(w, "About me: not set (quaver briefing about)")
	} else {
		fmt.Fprintf(w, "About me: %d words\n", len(strings.Fields(cfg.Profile.About)))
	}
	fmt.Fprintf(w, "Config: %s\n\n", briefing.Path())
	if len(cfg.Sections) == 0 {
		fmt.Fprintln(w, "No sections: quaver briefing add weather")
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "#\tID\tKIND\tTITLE\tON\tSETTINGS")
	for i, s := range cfg.Sections {
		yes := "yes"
		if !s.Enabled {
			yes = "no"
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", i+1, s.ID, s.Kind, s.TitleOr(), yes, sectionSummary(s))
	}
	tw.Flush()
	for _, s := range cfg.Sections {
		if s.Instruction != "" {
			fmt.Fprintf(w, "\n%s: %q", s.ID, s.Instruction)
		}
	}
	fmt.Fprintln(w)
	return nil
}

func sectionSummary(s briefing.SectionConfig) string {
	var p []string
	switch s.Kind {
	case briefing.KindWeather:
		switch {
		case s.Lat != nil && s.Lon != nil:
			p = append(p, fmt.Sprintf("%.4f,%.4f", *s.Lat, *s.Lon))
		case s.Place != "":
			p = append(p, s.Place)
		default:
			p = append(p, "no place set")
		}
	case briefing.KindCalendar:
		if len(s.Calendars) == 0 {
			p = append(p, "no calendar set")
		} else {
			p = append(p, fmt.Sprintf("%d calendar(s)", len(s.Calendars)))
		}
	case briefing.KindNews, briefing.KindInstapaper:
		p = append(p, or(s.URL, "no feed set"))
		if s.Mode != "" {
			p = append(p, s.Mode)
		}
		if s.MaxItems > 0 {
			p = append(p, fmt.Sprintf("max %d", s.MaxItems))
		}
		if len(s.Skip) > 0 {
			p = append(p, "skip "+strings.Join(s.Skip, ", "))
		}
		if s.RelevantOnly {
			p = append(p, "only if relevant")
		}
	case briefing.KindURL, briefing.KindCommand:
		p = append(p, genericSummary(s)...)
	}
	return strings.Join(p, "; ")
}

// briefingAddFlags is `add KIND [flags]`'s section and position (0: last).
func briefingAddFlags(w io.Writer, cfg *briefing.Config, args []string) (*briefing.SectionConfig, int, error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return nil, 0, fmt.Errorf("usage: quaver briefing add KIND [flags], KIND one of %s", strings.Join(briefing.Kinds, ", "))
	}
	kind := args[0]
	sc := &briefing.SectionConfig{Kind: kind, Enabled: true}
	fs := flag.NewFlagSet("briefing add "+kind, flag.ContinueOnError)
	fs.SetOutput(w)
	id := fs.String("id", "", "the section's id (default: the kind, then kind-2, ...)")
	fs.StringVar(&sc.Title, "title", "", "its heading")
	fs.StringVar(&sc.Instruction, "instruction", "", "a rule for the writer, in plain English")
	at := fs.Int("at", 0, "its position (1 is first; default last)")
	off := fs.Bool("disabled", false, "add it switched off")
	var lat, lon float64
	var cals, skip strings.Builder
	var check func() error
	switch kind {
	case briefing.KindWeather:
		fs.StringVar(&sc.Place, "place", "", `the place, by name ("Newcastle, Australia")`)
		fs.Float64Var(&lat, "lat", 0, "or its latitude")
		fs.Float64Var(&lon, "lon", 0, "and longitude")
	case briefing.KindCalendar:
		fs.Func("calendar", "an ICS (iCalendar) URL; repeat for more", func(s string) error { cals.WriteString(s + "\n"); return nil })
	case briefing.KindNews, briefing.KindInstapaper:
		fs.StringVar(&sc.URL, "url", "", "the feed's URL (RSS or Atom; Instapaper: your unread list's RSS)")
		fs.StringVar(&sc.Mode, "mode", "", "headlines, one-sentence or summary")
		fs.IntVar(&sc.MaxItems, "max", 0, fmt.Sprintf("at most this many items (default %d)", briefing.DefaultMaxItems))
		fs.Func("skip", "leave out items about these topics (comma-separated; repeatable)", func(s string) error { skip.WriteString(s + ","); return nil })
		fs.BoolVar(&sc.RelevantOnly, "relevant", false, "only items relevant to you (the AI writer)")
	case briefing.KindNewOnCard:
		eps := fs.Bool("episodes", true, "new podcast episodes")
		albums := fs.Bool("albums", true, "new albums")
		defer func() {
			if !*eps || !*albums {
				sc.Episodes, sc.Albums = eps, albums
			}
		}()
	default:
		reg, ok := briefingAddKinds[kind]
		if !ok {
			return nil, 0, fmt.Errorf("unknown kind %q: one of %s", kind, strings.Join(briefing.Kinds, ", "))
		}
		check = reg(fs, sc)
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	if fs.NArg() > 0 && check == nil {
		return nil, 0, fmt.Errorf("unexpected %q (flags go after the kind: quaver briefing add %s -h)", fs.Arg(0), kind)
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "lat":
			sc.Lat = &lat
		case "lon":
			sc.Lon = &lon
		}
	})
	if (sc.Lat == nil) != (sc.Lon == nil) {
		return nil, 0, errors.New("give both --lat and --lon")
	}
	if check != nil {
		if err := check(); err != nil {
			return nil, 0, err
		}
	}
	sc.Calendars = lines(cals.String())
	sc.Skip = append(sc.Skip, splitList(skip.String())...)
	sc.Enabled = !*off
	sc.ID = *id
	if sc.ID == "" {
		sc.ID = cfg.NewID(kind)
	} else if err := checkID(cfg, sc.ID); err != nil {
		return nil, 0, err
	}
	return sc, *at, nil
}

// unsetSection is the kind's section if it's the only one and isn't set
// up (no place, calendar or feed), else nil.
func unsetSection(cfg *briefing.Config, kind string) *briefing.SectionConfig {
	var only *briefing.SectionConfig
	for i := range cfg.Sections {
		if cfg.Sections[i].Kind == kind {
			if only != nil {
				return nil
			}
			only = &cfg.Sections[i]
		}
	}
	if only == nil {
		return nil
	}
	switch kind {
	case briefing.KindWeather:
		if only.Place == "" && only.Lat == nil && only.Lon == nil {
			return only
		}
	case briefing.KindCalendar:
		if len(only.Calendars) == 0 {
			return only
		}
	case briefing.KindNews, briefing.KindInstapaper:
		if only.URL == "" {
			return only
		}
	}
	return nil
}

// reserved are `set`'s own words: not section ids.
var reserved = map[string]bool{"profile": true, "timezone": true, "cutoff_hour": true, "once_per_day": true, "once-per-day": true, "news_all_new": true, "news-all-new": true, "clothing_question": true, "clothing-question": true, "writer": true, "enabled": true}

func checkID(cfg *briefing.Config, id string) error {
	switch {
	case cfg.Section(id) != nil:
		return fmt.Errorf("there's already a section %q", id)
	case reserved[id]:
		return fmt.Errorf("%q can't be a section's id", id)
	case strings.ContainsAny(id, " \t/\\\"'"):
		return fmt.Errorf("an id is one word: %q", id)
	}
	return nil
}

func addHint(sc *briefing.SectionConfig) string {
	switch {
	case sc.Kind == briefing.KindWeather && sc.Place == "" && sc.Lat == nil:
		return "Set its place: quaver briefing set " + sc.ID + " place \"Newcastle, Australia\""
	case sc.Kind == briefing.KindCalendar && len(sc.Calendars) == 0:
		return "Add a calendar: quaver briefing set " + sc.ID + " calendars ICS-URL"
	case (sc.Kind == briefing.KindNews || sc.Kind == briefing.KindInstapaper) && sc.URL == "":
		return "Set its feed: quaver briefing set " + sc.ID + " url FEED-URL"
	}
	if sc.Kind == briefing.KindURL || sc.Kind == briefing.KindCommand {
		return "Try it: quaver briefing test " + sc.ID
	}
	return "Try it: quaver briefing preview"
}

func briefingSet(cfg *briefing.Config, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: quaver briefing set ID FIELD VALUE (quaver briefing help)")
	}
	key, args := args[0], args[1:]
	switch key {
	case "timezone":
		cfg.Timezone = args[0]
		if strings.EqualFold(args[0], "local") {
			cfg.Timezone = ""
		}
		return nil
	case "cutoff_hour", "cutoff":
		h, err := strconv.Atoi(args[0])
		if err != nil || h < 0 || h > 24 {
			return fmt.Errorf("cutoff_hour is an hour, 0 to 24, not %q", args[0])
		}
		cfg.CutoffHour = &h
		return nil
	case "once_per_day", "once-per-day":
		switch strings.ToLower(args[0]) {
		case "yes", "on", "true", "1":
			cfg.SetOnce(true)
		case "no", "off", "false", "0":
			cfg.SetOnce(false)
		default:
			return fmt.Errorf("once-per-day is on or off, not %q", args[0])
		}
		return nil
	case "news_all_new", "news-all-new": // BSA-T06
		switch strings.ToLower(args[0]) {
		case "yes", "on", "true", "1":
			cfg.NewsAllNew = true
		case "no", "off", "false", "0":
			cfg.NewsAllNew = false
		default:
			return fmt.Errorf("news_all_new is on or off, not %q", args[0])
		}
		return nil
	case "clothing_question", "clothing-question": // BSA-T07
		switch strings.ToLower(args[0]) {
		case "yes", "on", "true", "1":
			cfg.SetAskClothing(true)
		case "no", "off", "false", "0":
			cfg.SetAskClothing(false)
		default:
			return fmt.Errorf("clothing_question is on or off, not %q", args[0])
		}
		return nil
	case "writer":
		if args[0] != "template" && args[0] != "ai" {
			return errors.New("writer is template or ai")
		}
		cfg.Writer.Kind = args[0]
		return nil
	case "profile":
		if len(args) < 2 {
			return errors.New("usage: quaver briefing set profile FIELD VALUE")
		}
		v := strings.Join(args[1:], " ")
		p := &cfg.Profile
		switch args[0] {
		case "name":
			p.Name = v
		case "commute":
			p.Commute = v
		case "commute_time":
			p.CommuteTime = v
		case "work_hours":
			p.WorkHours = v
		case "clothing":
			p.Clothing = v
		case "about":
			p.About = v
		default:
			return fmt.Errorf("profile fields: name, commute, commute_time, work_hours, clothing, about")
		}
		return nil
	}
	sc := cfg.Section(key)
	if sc == nil {
		return noSection(cfg, key)
	}
	if len(args) < 2 && args[0] != "instruction" && args[0] != "title" {
		return fmt.Errorf("usage: quaver briefing set %s %s VALUE", key, args[0])
	}
	field, vals := args[0], args[1:]
	v := strings.Join(vals, " ")
	boolV := func() (bool, error) {
		switch strings.ToLower(v) {
		case "yes", "on", "true", "1":
			return true, nil
		case "no", "off", "false", "0":
			return false, nil
		}
		return false, fmt.Errorf("%s is yes or no", field)
	}
	var err error
	switch field {
	case "instruction":
		sc.Instruction = v
	case "title":
		sc.Title = v
	case "enabled":
		sc.Enabled, err = boolV()
	case "place":
		sc.Place, sc.Lat, sc.Lon = v, nil, nil
	case "lat", "lon":
		f, perr := strconv.ParseFloat(v, 64)
		if perr != nil {
			return fmt.Errorf("%s is a number", field)
		}
		if field == "lat" {
			sc.Lat = &f
		} else {
			sc.Lon = &f
		}
	case "calendars", "calendar":
		sc.Calendars = nil
		for _, x := range vals {
			sc.Calendars = append(sc.Calendars, splitList(x)...)
		}
	case "url":
		sc.URL = v
	case "mode":
		sc.Mode = v
	case "max_items", "max":
		sc.MaxItems, err = strconv.Atoi(v)
	case "timeout": // url, command (DB-T06)
		sc.Timeout, err = time.ParseDuration(v)
	case "skip":
		sc.Skip = splitList(strings.Join(vals, ","))
	case "relevant_only", "relevant":
		sc.RelevantOnly, err = boolV()
	case "episodes", "albums":
		b, berr := boolV()
		if berr != nil {
			return berr
		}
		if field == "episodes" {
			sc.Episodes = &b
		} else {
			sc.Albums = &b
		}
	default:
		return fmt.Errorf("unknown field %q (quaver briefing help)", field)
	}
	return err
}

func briefingPreview(w io.Writer, cfg *briefing.Config, args []string) error {
	fs := flag.NewFlagSet("briefing preview", flag.ContinueOnError)
	fs.SetOutput(w)
	writer := fs.String("writer", "", "template or ai (default: the config's)")
	at := fs.String("at", "", `as if made at this time ("2026-12-17 19:00", local)`)
	asJSON := fs.Bool("json", false, "print the facts and script as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	loc, err := cfg.Location()
	if err != nil {
		return err
	}
	now := briefingNow()
	if *at != "" {
		t, err := parseAt(*at, loc)
		if err != nil {
			return err
		}
		now = t
	}
	wr, err := briefing.WriterFor(cfg, *writer)
	if err != nil {
		return err
	}
	ctx, cancel := signalCtx()
	defer cancel()
	env := briefingEnv()
	f, s, err := briefing.Make(ctx, cfg, env, wr, now)
	if err != nil {
		return err
	}
	if *asJSON {
		e := json.NewEncoder(w)
		e.SetIndent("", "  ")
		return e.Encode(map[string]any{"facts": f, "script": s})
	}
	printFacts(w, f)
	fmt.Fprintf(w, "\n=== Script (%s writer) ===\n", s.Writer)
	words := 0
	for _, sec := range s.Sections {
		fmt.Fprintf(w, "\n[%s] %s\n%s\n", sec.ID, sec.Title, wrap(sec.Text, 78))
		words += len(strings.Fields(sec.Text))
	}
	fmt.Fprintf(w, "\n(%d words, about %s spoken)\n", words, (time.Duration(words) * time.Minute / 150).Round(time.Second))
	fmt.Fprintf(w, "\n=== Show notes ===\n%s", s.Notes)
	if !cfg.Enabled {
		fmt.Fprintln(w, "\nThe briefing is off: quaver briefing enable to make one when syncing.")
	}
	return nil
}

func printFacts(w io.Writer, f briefing.Facts) {
	fmt.Fprintf(w, "=== Facts ===\nCovers %s (%s), made %s\n", f.Covers.Format("Monday 2 January 2006"), f.Location,
		f.Generated.In(f.Covers.Location()).Format("2006-01-02 15:04"))
	for _, sec := range f.Sections {
		fmt.Fprintf(w, "\n[%s] %s (%s", sec.ID, sec.Title, sec.Kind)
		if sec.Mode != "" {
			fmt.Fprintf(w, ", %s", sec.Mode)
		}
		if sec.RelevantOnly {
			fmt.Fprint(w, ", only if relevant")
		}
		fmt.Fprintln(w, ")")
		if sec.Instruction != "" {
			fmt.Fprintf(w, "  instruction: %q\n", sec.Instruction)
		}
		if len(sec.Items) == 0 {
			if sec.Kind == briefing.KindNewOnCard {
				fmt.Fprintln(w, "  (filled in at a sync: what it put on the card)")
			} else {
				fmt.Fprintln(w, "  (nothing)")
			}
		}
		for _, it := range sec.Items {
			fmt.Fprintf(w, "  - %s\n", it.Text)
			if it.URL != "" {
				fmt.Fprintf(w, "    %s\n", it.URL)
			}
			if it.Detail != "" {
				d := strings.Join(strings.Fields(it.Detail), " ")
				if len(d) > 240 {
					d = d[:240] + "…"
				}
				fmt.Fprintf(w, "    detail (%d bytes): %s\n", len(it.Detail), d)
			}
		}
	}
	for _, warn := range f.Warnings {
		fmt.Fprintf(w, "\nwarning: left out %s\n", warn)
	}
}

func parseAt(s string, loc *time.Location) (time.Time, error) {
	for _, l := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02T15:04:05", "15:04"} {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			if l == "15:04" {
				n := briefingNow().In(loc)
				t = time.Date(n.Year(), n.Month(), n.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			}
			return t, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--at %q: use \"2006-01-02 15:04\" or \"15:04\"", s)
}

// editText edits text in $VISUAL or $EDITOR (else nano, else vi).
func editText(text string) (string, error) {
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		for _, e := range []string{"nano", "vi"} {
			if _, err := exec.LookPath(e); err == nil {
				ed = e
				break
			}
		}
	}
	if ed == "" {
		return "", errors.New("no editor: set $EDITOR, or use quaver briefing about --text \"...\"")
	}
	dir, err := os.MkdirTemp("", "quaver-about")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	p := filepath.Join(dir, "about-me.txt")
	const head = "# About me: what the briefing's writer knows of you. Lines starting with # are left out.\n" +
		"# e.g. I teach maths in Newcastle, ride to work, follow the Knights; skip celebrity news.\n"
	if err := os.WriteFile(p, []byte(head+text+"\n"), 0o600); err != nil {
		return "", err
	}
	parts := strings.Fields(ed)
	c := exec.Command(parts[0], append(parts[1:], p)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("%s: %w", ed, err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	var keep []string
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			keep = append(keep, l)
		}
	}
	return strings.TrimSpace(strings.Join(keep, "\n")), nil
}

func moveSection(cfg *briefing.Config, id string, pos int) {
	i := indexOf(cfg, id)
	s := cfg.Sections[i]
	rest := append(append([]briefing.SectionConfig{}, cfg.Sections[:i]...), cfg.Sections[i+1:]...)
	pos = min(pos, len(rest)+1)
	cfg.Sections = append(append(append([]briefing.SectionConfig{}, rest[:pos-1]...), s), rest[pos-1:]...)
}

func indexOf(cfg *briefing.Config, id string) int {
	for i, s := range cfg.Sections {
		if s.ID == id {
			return i
		}
	}
	return -1
}

func noSection(cfg *briefing.Config, id string) error {
	var ids []string
	for _, s := range cfg.Sections {
		ids = append(ids, s.ID)
	}
	return fmt.Errorf("no section %q (sections: %s)", id, strings.Join(ids, ", "))
}

func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func lines(s string) []string {
	var out []string
	for _, x := range strings.Split(s, "\n") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func wrap(s string, width int) string {
	var b strings.Builder
	n := 0
	for _, word := range strings.Fields(s) {
		if n > 0 && n+1+len(word) > width {
			b.WriteString("\n")
			n = 0
		} else if n > 0 {
			b.WriteString(" ")
			n++
		}
		b.WriteString(word)
		n += len(word)
	}
	return b.String()
}

// briefingForSync is the briefing config for a sync: nil when it's off
// or briefing.yaml can't be read (said on stderr: the sync goes on).
func briefingForSync() *briefing.Config {
	cfg, err := briefing.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "quaver: the Daily Briefing is skipped: %v\n", err)
		return nil
	}
	if !cfg.Enabled {
		return nil
	}
	return cfg
}
