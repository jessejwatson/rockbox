// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"quaver/internal/briefing"
	"quaver/internal/briefing/after"
)

// quaver briefing after (DB-T05): what plays after the briefing.

const briefingAfterUsage = `Usage: quaver briefing after [MODE] [--rules TEXT] [--length LENGTH] [--pick ai|rules]

  (nothing)            show what plays after the briefing
  none                 nothing: the player stops after it (the default)
  music                music from the card: the AI picks, following your
                       rules, About me and the day (or, without AI, the
                       album you've played least lately)
  podcast              a podcast episode: the newest unplayed (or the AI
                       picks, with --pick ai and the AI writer)
  playlist NAME        a playlist on the card, by name

  --rules TEXT         plain-English rules for the pick, e.g. "upbeat on
                       weekdays; never Christmas music outside December"
                       ("" clears them)
  --length LENGTH      "one album" (default), "2 albums", "12 songs",
                       "45 minutes"
  --pick ai|rules      rules: never ask the AI. Podcasts default to rules.

The pick is made at each sync, only from what's on the card, and written to
the card for the player to continue into when the briefing ends.
`

func init() {
	briefingCommands["after"] = briefingAfterCmd
	briefingHelp = append(briefingHelp,
		"  quaver briefing after [none | music | podcast | playlist NAME] [--rules TEXT] [--length L]",
		"                                  what plays after the briefing (\"after help\")")
}

func briefingAfterCmd(w io.Writer, args []string) error {
	cfg, err := briefingLoad()
	if err != nil {
		return err
	}
	cur, err := after.Load(cfg)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		showAfter(w, cfg, cur)
		return nil
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(w, briefingAfterUsage)
		return nil
	}
	s := cur
	if !strings.HasPrefix(args[0], "-") {
		s.Mode, args = args[0], args[1:]
		if s.Mode == after.ModePlaylist {
			if len(args) == 0 || strings.HasPrefix(args[0], "-") {
				return errors.New("Usage: quaver briefing after playlist NAME")
			}
			s.Playlist, args = args[0], args[1:]
		}
	}
	fs := flag.NewFlagSet("after", flag.ContinueOnError)
	fs.SetOutput(w)
	rules := fs.String("rules", s.Rules, "")
	length := fs.String("length", s.Length, "")
	pick := fs.String("pick", s.Pick, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	s.Rules, s.Length, s.Pick = strings.TrimSpace(*rules), strings.TrimSpace(*length), *pick
	if s.Mode == after.ModePodcast && s.Pick == "" {
		s.Pick = "rules" // the newest unplayed, unless asked otherwise
	}
	var m briefing.Settings
	if err := m.Encode(s); err != nil {
		return err
	}
	if _, err := after.Load(&briefing.Config{After: m}); err != nil {
		return err
	}
	cfg.After = m
	if err := briefingSave(cfg); err != nil {
		return err
	}
	showAfter(w, cfg, s)
	return nil
}

func showAfter(w io.Writer, cfg *briefing.Config, s after.Settings) {
	l, _ := after.ParseLength(s.Length)
	ai := cfg.Writer.Kind == "ai" && s.Pick != "rules"
	switch s.Mode {
	case after.ModeNone:
		fmt.Fprintln(w, "After the briefing: nothing.")
		return
	case after.ModeMusic:
		fmt.Fprintf(w, "After the briefing: music, %s", l)
		if ai {
			fmt.Fprintln(w, ", picked by the AI writer's model.")
		} else {
			fmt.Fprintln(w, ", picked by the rules (the album played least lately).")
		}
	case after.ModePodcast:
		if ai {
			fmt.Fprintln(w, "After the briefing: a podcast episode picked by the AI writer's model.")
		} else {
			fmt.Fprintln(w, "After the briefing: the newest unplayed podcast episode.")
		}
	case after.ModePlaylist:
		fmt.Fprintf(w, "After the briefing: the playlist %q.\n", s.Playlist)
	}
	if s.Rules != "" {
		fmt.Fprintf(w, "Rules: %s\n", s.Rules)
		if !ai && s.Mode != after.ModePlaylist {
			fmt.Fprintln(w, "(The rules are for the AI; without it they're not followed. \"quaver briefing writer setup\" sets it up.)")
		}
	}
}
