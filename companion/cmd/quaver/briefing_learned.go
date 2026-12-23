// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"quaver/internal/briefing"
	"quaver/internal/briefing/learn"
	"quaver/internal/config"
)

// quaver briefing learned (BSA-T09): what Quaver has learned from the
// briefing and the music after it, in the card's preferences.json; and
// resetting it. The TUI's "What Quaver has learned" also changes lines.

const briefingLearnedUsage = `Usage: quaver briefing learned [reset news|clothing|music|all] [--device PATH | --card NAME]

  (nothing)        what Quaver has learned, from the card plugged in:
                   News (liked and skipped topics), Clothing (comfort
                   temperatures) and After-the-briefing music
  reset GROUP      forget a group: news, clothing or music; or all
                   (all needs --yes). What you set yourself goes too.

Quaver learns only from the Daily Briefing and the music played straight
after it, at each sync. To set a line to liked, neutral or disliked, or a
temperature by hand, use quaver → Daily Briefing → What Quaver has learned.
`

func init() {
	briefingCommands["learned"] = briefingLearnedCmd
	briefingHelp = append(briefingHelp,
		"  quaver briefing learned [reset news|clothing|music|all] [--device MOUNT | --card NAME]",
		"                                  what the briefing has learned, or forget it (\"learned help\")")
}

func briefingLearnedCmd(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("briefing learned", flag.ContinueOnError)
	fs.SetOutput(w)
	dir := fs.String("device", "", "the card's mount point (default: the card plugged in)")
	card := fs.String("card", "", "the card, by name")
	yes := fs.Bool("yes", false, "reset all without asking")
	// words and flags in any order: reset music --card X
	var words []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(w, briefingLearnedUsage)
				return nil
			}
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		words, args = append(words, fs.Arg(0)), fs.Args()[1:]
	}
	if len(words) > 0 && (words[0] == "help" || words[0] == "-h") {
		fmt.Fprint(w, briefingLearnedUsage)
		return nil
	}
	var section string
	switch {
	case len(words) == 0 || (len(words) == 1 && (words[0] == "list" || words[0] == "ls")):
	case words[0] == "reset" && len(words) == 2:
		var err error
		if section, err = learn.SectionOf(words[1]); err != nil {
			return err
		}
		if section == learn.SectionSeen {
			return fmt.Errorf("%q: news, clothing, music or all", words[1])
		}
	default:
		return errors.New(strings.SplitN(briefingLearnedUsage, "\n", 2)[0])
	}
	if section == learn.SectionAll && !*yes {
		return errors.New("reset all forgets everything the briefing has learned, and what you set yourself: add --yes to do it")
	}

	c, err := config.Load()
	if err != nil {
		return err
	}
	mount, err := pickMount(c, *dir, *card)
	if err != nil {
		return err
	}
	p, recovered, err := learn.Load(mount)
	if learn.IsNewer(err) {
		return errors.New("the card's preferences.json is from a newer Quaver: update this one to see or change it")
	}
	if err != nil {
		return err
	}
	if recovered != nil {
		fmt.Fprintf(w, "The card's preferences.json was damaged (%v): it's kept as preferences.json.bak, and learning starts afresh.\n\n", recovered)
	}
	if section == "" {
		cfg, err := briefingLoad() // for the feeds' titles; without it, their hosts
		if err != nil {
			cfg = nil
		}
		showLearned(w, p, mount, learnedView(cfg))
		return nil
	}
	if err := p.Reset(section); err != nil {
		return err
	}
	if err := p.Save(mount); err != nil {
		return err
	}
	if section == learn.SectionAll {
		fmt.Fprintln(w, "Reset: everything the briefing learned is forgotten; learning starts afresh at the next sync.")
	} else {
		fmt.Fprintf(w, "Reset %s: learning starts afresh at the next sync.\n", learnedTitle(section))
	}
	return nil
}

func learnedTitle(section string) string {
	switch section {
	case learn.SectionNews:
		return "News"
	case learn.SectionComfort:
		return "Clothing"
	case learn.SectionMusic:
		return "After-the-briefing music"
	}
	return section
}

// learnedView is how the lines are shown: the briefing's own comfort
// temperatures until one is learned or set, and each news feed's title
// in briefing.yaml, by URL (a feed:<url> key, BSA-T06).
func learnedView(cfg *briefing.Config) learn.View {
	d := briefing.DefaultComfort()
	v := learn.View{ComfortDefaults: map[string]float64{"jacket_below_c": d.JacketBelowC, "layers_swing_c": d.LayersSwingC,
		"hot_at_c": d.HotAtC, "uv_high_at": d.UVHighAt, "rain_pct": d.RainPct}, FeedNames: map[string]string{}}
	if cfg != nil {
		for _, sc := range cfg.Sections {
			if sc.URL != "" && sc.Title != "" {
				v.FeedNames[sc.URL] = sc.Title
			}
		}
	}
	return v
}

func showLearned(w io.Writer, p *learn.Preferences, mount string, view learn.View) {
	fmt.Fprintf(w, "What Quaver has learned, from the card at %s:\n", mount)
	secs := []string{learn.SectionNews, learn.SectionComfort, learn.SectionMusic}
	all := map[string][]learn.Line{}
	nameW := 34 // the longest name, 34 to 48 (BSA-T14); a longer one runs on, whole
	for _, sec := range secs {
		all[sec] = p.Lines(sec, briefingNow(), view)
		for _, l := range all[sec] {
			nameW = max(nameW, min(len([]rune(l.Name)), 48))
		}
	}
	for _, sec := range secs {
		fmt.Fprintf(w, "\n%s\n", learnedTitle(sec))
		lines := all[sec]
		if len(lines) == 0 {
			fmt.Fprintln(w, "  nothing learned yet")
		}
		for _, l := range lines {
			fmt.Fprintf(w, "  %-*s %s", nameW, l.Name, l.Text())
			if l.Reason != "" && !l.Manual {
				fmt.Fprintf(w, "  (%s)", l.Reason)
			}
			fmt.Fprintln(w)
		}
	}
	fmt.Fprintln(w, "\nLearned only from the Daily Briefing, the music played after it and the first music you choose after it. Change a line in quaver → Daily Briefing → What Quaver has learned.")
}
