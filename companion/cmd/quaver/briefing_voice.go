// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
)

// DB-T03: the briefing's voice. quaver briefing voices lists the engines
// and their voices; quaver briefing voice shows and sets the one used,
// downloads it (setup) and says a sample.

func init() {
	briefingCommands["voices"] = briefingVoicesCmd
	briefingCommands["voice"] = briefingVoiceCmd
	briefingCommands["setup"] = briefingSetupCmd
	briefingSetupSteps = append(briefingSetupSteps, briefingSetupStep{Name: "voice", Order: 10, Run: voiceSetupStep})
	briefingHelp = append(briefingHelp, `  quaver briefing setup           set up each part in turn: the voice, then the writer
  quaver briefing voices [--engine ENGINE]
                                  the voices: kokoro (natural, the default), piper,
                                  say (macOS), espeak-ng (Linux)
  quaver briefing voice           the voice the briefing is spoken with
  quaver briefing voice setup [--engine kokoro|piper] [--voice ID]
                                  download the speech engine and voice (~150 MB
                                  for Kokoro) into ~/.local/share/quaver/tts
  quaver briefing voice set ENGINE [ID] [--rate R]
                                  e.g. quaver briefing voice set kokoro bf_emma --rate 1.1
  quaver briefing voice sample [ID] [--engine ENGINE] [--out FILE] [--text TEXT]
                                  say a sample: played, or written to FILE (.mp3 or .wav)`)
}

// voiceEngines are the engines (tests replace them).
var voiceEngines = func() []voice.Engine { return voice.Engines(voice.TTSDir()) }

// voiceSetup downloads an engine's files (tests replace it).
var voiceSetup = func(ctx context.Context, w io.Writer, engine, id string, force bool) error {
	last := ""
	s := &voice.Setup{Dir: voice.TTSDir(), Force: force, Progress: func(name string, done, total int64) {
		line := fmt.Sprintf("\r\033[KDownloading the %s: %s", name, humanMB(done))
		if total > 0 {
			line += fmt.Sprintf(" of %s (%d%%)", humanMB(total), done*100/total)
		}
		if line != last {
			fmt.Fprint(w, line)
			last = line
		}
	}}
	err := s.Run(ctx, engine, id)
	if last != "" {
		fmt.Fprintln(w)
	}
	return err
}

// voicePlay plays a WAV file, if this computer has a player (tests replace
// it); false if none was found.
var voicePlay = func(ctx context.Context, wav string) (bool, error) {
	var players [][]string
	if runtime.GOOS == "darwin" {
		players = [][]string{{"afplay"}}
	} else {
		players = [][]string{{"paplay"}, {"pw-play"}, {"aplay", "-q"}, {"ffplay", "-nodisp", "-autoexit", "-loglevel", "quiet"}}
	}
	for _, p := range players {
		if _, err := exec.LookPath(p[0]); err != nil {
			continue
		}
		cmd := exec.CommandContext(ctx, p[0], append(p[1:], wav)...)
		cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
		return true, cmd.Run()
	}
	return false, nil
}

func humanMB(n int64) string { return strconv.FormatFloat(float64(n)/1e6, 'f', 0, 64) + " MB" }

func briefingVoicesCmd(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("voices", flag.ContinueOnError)
	fs.SetOutput(w)
	only := fs.String("engine", "", "only this engine's voices")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := briefing.Load()
	if err != nil {
		return err
	}
	cur, _ := voice.ConfigOf(cfg.Voice)
	ctx := context.Background()
	for _, e := range voiceEngines() {
		if *only != "" && e.Name() != *only {
			continue
		}
		status := "ready"
		if err := e.Ready(); err != nil {
			status = strings.TrimPrefix(err.Error(), "voice: ")
		}
		fmt.Fprintf(w, "%s: %s\n", e.Name(), status)
		vs, err := e.Voices(ctx)
		if err != nil {
			continue
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, v := range vs {
			mark := " "
			if e.Name() == cur.EngineName() && (v.ID == cur.Voice || cur.Voice == "" && v.ID == e.DefaultVoice()) {
				mark = "*"
			}
			name := v.Name
			if !v.Installed {
				name += ", not downloaded"
			}
			fmt.Fprintf(tw, "  %s %s\t%s\n", mark, v.ID, name)
		}
		tw.Flush()
	}
	fmt.Fprintln(w, "\n* the briefing's voice. quaver briefing voice set ENGINE ID to change it; quaver briefing voice sample ID to hear one.")
	return nil
}

func briefingVoiceCmd(w io.Writer, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	cfg, err := briefing.Load()
	if err != nil {
		return err
	}
	cur, err := voice.ConfigOf(cfg.Voice)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch sub {
	case "", "show":
		return showVoice(w, cur)
	case "setup":
		fs := flag.NewFlagSet("voice setup", flag.ContinueOnError)
		fs.SetOutput(w)
		engine := fs.String("engine", "", "kokoro or piper (default: the configured one, else kokoro)")
		id := fs.String("voice", "", "the voice (Piper's are downloaded one by one)")
		force := fs.Bool("force", false, "download again what's there")
		if err := fs.Parse(args); err != nil {
			return err
		}
		e := *engine
		if e == "" {
			e = cur.EngineName()
			if e != voice.Piper {
				e = voice.Kokoro
			}
		}
		v := *id
		if v == "" && e == cur.EngineName() {
			v = cur.Voice
		}
		if err := voiceSetup(ctx, w, e, v, *force); err != nil {
			return err
		}
		fmt.Fprintf(w, "The %s voice is set up.", e)
		if e != cur.EngineName() {
			fmt.Fprintf(w, " To use it: quaver briefing voice set %s", e)
		}
		fmt.Fprintln(w)
		return nil
	case "set":
		fs := flag.NewFlagSet("voice set", flag.ContinueOnError)
		fs.SetOutput(w)
		rate := fs.Float64("rate", cur.Rate, "speaking rate, 0.5–2 (1 is normal)")
		engine, rest := "", []string(nil)
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			engine, rest = args[0], args[1:]
		}
		id := ""
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			id, rest = rest[0], rest[1:]
		}
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() > 0 {
			return fmt.Errorf("voice set: unexpected %q", fs.Arg(0))
		}
		if engine == "" {
			engine = cur.EngineName()
		} else if engine != cur.EngineName() && id == "" {
			cur.Voice = "" // another engine: its default voice
		}
		if voice.Find(voiceEngines(), engine) == nil {
			return fmt.Errorf("no engine %q: kokoro, piper, say or espeak-ng", engine)
		}
		if *rate != 0 && (*rate < 0.5 || *rate > 2) {
			return errors.New("the rate is 0.5 to 2 (1 is normal)")
		}
		nc := voice.Config{Engine: engine, Voice: cur.Voice, Rate: *rate}
		if id != "" {
			nc.Voice = id
		}
		if err := voice.SetConfig(&cfg.Voice, nc); err != nil {
			return err
		}
		if err := cfg.Save(); err != nil {
			return err
		}
		return showVoice(w, nc)
	case "sample":
		return voiceSample(ctx, w, cur, args)
	}
	return fmt.Errorf("quaver briefing voice: unknown command %q (setup, set, sample)", sub)
}

// showVoice says which voice speaks, and what speaks instead if it can't.
func showVoice(w io.Writer, c voice.Config) error {
	engines := voiceEngines()
	v := c.Voice
	if v == "" {
		if e := voice.Find(engines, c.EngineName()); e != nil {
			v = e.DefaultVoice()
		}
	}
	if v == "" {
		v = "the system's voice"
	}
	fmt.Fprintf(w, "Voice: %s, %s, rate %s\n", c.EngineName(), v, strconv.FormatFloat(c.Speed(), 'f', -1, 64))
	ch, err := voice.Choose(engines, c)
	switch {
	case err != nil:
		fmt.Fprintf(w, "It can't speak: %v\n", err)
	case ch.Warning != "":
		fmt.Fprintf(w, "Not ready: %s\n", strings.TrimPrefix(ch.Warning, "voice: "))
	default:
		fmt.Fprintln(w, "Ready.")
	}
	return nil
}

// engineOf is the engine that has the voice id: Kokoro's and Piper's are
// known; any other is taken as the configured engine's.
func engineOf(id, configured string) string {
	for _, e := range voiceEngines() {
		if e.Name() != voice.Kokoro && e.Name() != voice.Piper {
			continue
		}
		vs, _ := e.Voices(context.Background())
		for _, v := range vs {
			if v.ID == id {
				return e.Name()
			}
		}
	}
	return configured
}

func voiceSample(ctx context.Context, w io.Writer, cur voice.Config, args []string) error {
	fs := flag.NewFlagSet("voice sample", flag.ContinueOnError)
	fs.SetOutput(w)
	engine := fs.String("engine", "", "the engine (default: the voice's, else the configured one)")
	out := fs.String("out", "", "write the sample to this file (.mp3 or .wav) instead of playing it")
	text := fs.String("text", voice.SampleText, "what to say")
	rate := fs.Float64("rate", cur.Rate, "speaking rate, 0.5–2")
	id := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if id == "" && fs.NArg() > 0 {
		id = fs.Arg(0)
	}
	c := voice.Config{Engine: *engine, Voice: id, Rate: *rate}
	if c.Engine == "" {
		c.Engine = cur.EngineName()
		if id != "" {
			c.Engine = engineOf(id, c.Engine)
		}
	}
	if id == "" && c.Engine == cur.EngineName() {
		c.Voice = cur.Voice
	}
	engines := voiceEngines()
	e := voice.Find(engines, c.EngineName())
	if e == nil {
		return fmt.Errorf("no engine %q: kokoro, piper, say or espeak-ng", c.Engine)
	}
	if err := e.Ready(); err != nil { // a sample is of this voice: no fallback
		return err
	}
	if c.Voice == "" {
		c.Voice = e.DefaultVoice()
	}
	work, err := voice.WorkDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	wav := filepath.Join(work, "sample.wav")
	fmt.Fprintf(w, "Speaking with %s %s…\n", e.Name(), or(c.Voice, "(the system's voice)"))
	if err := e.Speak(ctx, *text, c.Voice, c.Speed(), wav); err != nil {
		return err
	}
	if *out == "" {
		played, err := voicePlay(ctx, wav)
		if played || err != nil {
			return err
		}
		*out = voice.SampleFile(e.Name(), c.Voice)
		fmt.Fprintln(w, "No audio player found here: writing it to a file instead.")
	}
	if strings.EqualFold(filepath.Ext(*out), ".wav") {
		p, err := voice.ReadWAV(wav)
		if err != nil {
			return err
		}
		if err := voice.WriteWAV(*out, p); err != nil {
			return err
		}
	} else {
		p, err := voice.ReadWAV(wav)
		if err != nil {
			return err
		}
		f, err := os.Create(*out)
		if err != nil {
			return err
		}
		err = voice.WriteMP3(f, voice.Resample(p, voice.SampleRate), voice.Tags{Title: "Voice sample: " + e.Name() + " " + c.Voice, Artist: "Quaver"})
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "Wrote %s\n", *out)
	return nil
}

// briefingSetupCmd is `quaver briefing setup`: every registered part's
// setup step in turn (the voice, then the writer), then a summary. A step
// that fails doesn't stop the next.
func briefingSetupCmd(w io.Writer, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("quaver briefing setup takes no arguments (quaver briefing voice setup, writer setup: one part)")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	steps := append([]briefingSetupStep(nil), briefingSetupSteps...)
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].Order < steps[j].Order })
	type result struct {
		name string
		err  error
	}
	var results []result
	for _, st := range steps {
		fmt.Fprintf(w, "== %s\n", st.Name)
		err := st.Run(ctx, w)
		if err != nil {
			fmt.Fprintf(w, "%s: %v\n", st.Name, err)
		}
		results = append(results, result{st.Name, err})
		fmt.Fprintln(w)
		if ctx.Err() != nil {
			break
		}
	}
	fmt.Fprintln(w, "Setup:")
	failed := 0
	for _, r := range results {
		if r.err != nil {
			failed++
			fmt.Fprintf(w, "  %-8s failed: %v\n", r.name, r.err)
		} else {
			fmt.Fprintf(w, "  %-8s ready\n", r.name)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d parts aren't set up", failed, len(results))
	}
	return nil
}

// voiceSetupStep sets up the configured voice: downloads Kokoro or Piper,
// or checks say or espeak-ng.
func voiceSetupStep(ctx context.Context, w io.Writer) error {
	cfg, err := briefing.Load()
	if err != nil {
		return err
	}
	c, err := voice.ConfigOf(cfg.Voice)
	if err != nil {
		return err
	}
	switch c.EngineName() {
	case voice.Kokoro, voice.Piper:
		if err := voiceSetup(ctx, w, c.EngineName(), c.Voice, false); err != nil {
			return err
		}
	default:
		e := voice.Find(voiceEngines(), c.EngineName())
		if e == nil {
			return fmt.Errorf("no engine %q: kokoro, piper, say or espeak-ng", c.Engine)
		}
		if err := e.Ready(); err != nil {
			return err
		}
	}
	return showVoice(w, c)
}
