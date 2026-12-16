// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/textproto"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"

	"quaver/internal/briefing"
	"quaver/internal/keychain"
)

// quaver briefing add url, add command, header and test (DB-T06).

// briefingSecrets has the url sections' header values, and briefingIn is
// where they're typed (tests replace both).
var (
	briefingSecrets briefing.SecretStore = keychain.Default
	briefingIn      io.Reader            = os.Stdin
)

func init() {
	briefingAddKinds[briefing.KindURL] = urlFlags
	briefingAddKinds[briefing.KindCommand] = commandFlags
	briefingCommands["header"] = briefingHeader
	briefingCommands["test"] = briefingTest
	briefingHelp = append(briefingHelp, `  quaver briefing add url URL [--field "LABEL=PATH"]... [--header NAME]... [flags]
                                  say values from any JSON address, or the newest
                                  items of any feed (a header's value is asked for)
  quaver briefing add command [--shell] [flags] PROGRAM [ARG]...
                                  say what a program prints (this computer only)
  quaver briefing header ID NAME  set a url section's header value on this computer
  quaver briefing test ID         fetch one section now and print its facts`)
}

func urlFlags(fs *flag.FlagSet, sc *briefing.SectionConfig) func() error {
	fs.Func("field", `a JSON value to say, PATH or "LABEL=PATH" (items[].title); repeat for more`, func(f string) error {
		// a = inside ["..."] is the path's
		label, path, ok := strings.Cut(f, "=")
		if !ok || strings.Contains(label, `["`) {
			label, path = "", f
		}
		sc.Fields = append(sc.Fields, briefing.FieldConfig{Label: strings.TrimSpace(label), Path: strings.TrimSpace(path)})
		return nil
	})
	fs.Func("header", "the name of a request header to send; its value is asked for; repeat for more", func(h string) error {
		if !validHeader(h) {
			return errors.New("give the header's name only, like Authorization: its value is asked for, so it doesn't stay in your shell's history")
		}
		sc.Headers = append(sc.Headers, h)
		return nil
	})
	fs.StringVar(&sc.Mode, "mode", "", "a feed: headlines, one-sentence or summary")
	fs.IntVar(&sc.MaxItems, "max", 0, fmt.Sprintf("at most this many items (default %d)", briefing.DefaultMaxItems))
	fs.BoolVar(&sc.RelevantOnly, "relevant", false, "only items relevant to you (the AI writer)")
	fs.DurationVar(&sc.Timeout, "timeout", 0, fmt.Sprintf("the longest it may take (default %s)", briefing.DefaultURLTimeout))
	fs.Func("skip", "leave out a feed's items about these topics (comma-separated; repeatable)", func(t string) error {
		sc.Skip = append(sc.Skip, splitList(t)...)
		return nil
	})
	return func() error {
		if rest := fs.Args(); len(rest) > 0 {
			sc.URL = rest[0]
			if err := fs.Parse(rest[1:]); err != nil { // the flags after the URL
				return err
			}
		}
		if sc.URL == "" || fs.NArg() > 0 {
			return errors.New(`usage: quaver briefing add url URL [--field "LABEL=PATH"]... [--header NAME]... (quaver briefing add url -h)`)
		}
		return sc.CheckURL()
	}
}

func commandFlags(fs *flag.FlagSet, sc *briefing.SectionConfig) func() error {
	fs.BoolVar(&sc.Shell, "shell", false, "run the command as a line of /bin/sh (pipes, $VARIABLES)")
	fs.IntVar(&sc.MaxItems, "max", 0, fmt.Sprintf("at most this many items (default %d)", briefing.DefaultCommandItems))
	fs.DurationVar(&sc.Timeout, "timeout", 0, fmt.Sprintf("the longest it may take (default %s)", briefing.DefaultCommandTimeout))
	return func() error { // the flags end at the program: what follows is its own
		rest := fs.Args()
		if len(rest) == 0 || sc.Shell && len(rest) > 1 {
			return errors.New("usage: quaver briefing add command [flags] PROGRAM [ARG]..., or add command --shell [flags] 'COMMAND LINE'")
		}
		sc.Command = rest
		if sc.Shell {
			return nil
		}
		// The sync agent runs in another folder with a shorter PATH: the
		// program is saved by its full path.
		p, err := exec.LookPath(rest[0])
		if err != nil {
			return fmt.Errorf("%s can't be run: %w", rest[0], err)
		}
		if p, err = filepath.Abs(p); err != nil {
			return err
		}
		sc.Command = append([]string{p}, rest[1:]...)
		return nil
	}
}

// genericSummary is a url or command section's settings in the list. The
// address is its host only: it may have a key in it.
func genericSummary(s briefing.SectionConfig) []string {
	var p []string
	if s.Kind == briefing.KindCommand {
		p = append(p, strings.Join(s.Command, " "))
		if s.Shell {
			p = append(p, "shell")
		}
	} else {
		host := "no address set"
		if u, err := url.Parse(s.URL); err == nil && u.Host != "" {
			host = u.Host
		}
		p = append(p, host)
		if len(s.Fields) > 0 {
			p = append(p, fmt.Sprintf("%d field(s)", len(s.Fields)))
		}
		if len(s.Headers) > 0 {
			p = append(p, "headers "+strings.Join(s.Headers, ", "))
		}
	}
	if s.MaxItems > 0 {
		p = append(p, fmt.Sprintf("max %d", s.MaxItems))
	}
	return p
}

func validHeader(h string) bool {
	return h != "" && !strings.ContainsFunc(h, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	})
}

// setHeaders asks for each header's value and stores it. From a terminal
// it isn't shown as it's typed; otherwise it's a line of in each.
func setHeaders(w io.Writer, in io.Reader, sc briefing.SectionConfig, names []string) error {
	if len(names) == 0 {
		return nil
	}
	r := bufio.NewReader(in)
	for _, h := range names {
		acc, err := briefing.HeaderAccount(sc, h)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Value of the header %s (kept in the keychain): ", h)
		var v string
		if f, ok := in.(*os.File); ok && term.IsTerminal(f.Fd()) {
			b, err := term.ReadPassword(f.Fd())
			if err != nil {
				return err
			}
			v = string(b)
		} else if v, err = r.ReadString('\n'); err != nil && err != io.EOF {
			return err
		}
		fmt.Fprintln(w)
		if v = textproto.TrimString(v); v == "" {
			return fmt.Errorf("no value for the header %s: nothing saved", h)
		}
		if err := briefingSecrets.Set(acc, keychain.Secret{Kind: keychain.KindPassword, Value: v}); err != nil {
			return err
		}
	}
	if briefingSecrets == briefing.SecretStore(keychain.Default) {
		if keychain.Default.TakeNotice() != "" {
			fmt.Fprintf(w, "No system keyring: the value is stored in %s, readable only by you.\n", keychain.FilePath())
		}
	}
	return nil
}

func briefingHeader(w io.Writer, args []string) error {
	if len(args) != 2 || !validHeader(args[1]) {
		return errors.New("usage: quaver briefing header ID NAME (the value is asked for)")
	}
	cfg, err := briefing.Load()
	if err != nil {
		return err
	}
	sc := cfg.Section(args[0])
	if sc == nil || sc.Kind != briefing.KindURL {
		return fmt.Errorf("no url section has the id %q", args[0])
	}
	if err := setHeaders(w, briefingIn, *sc, args[1:]); err != nil {
		return err
	}
	same := func(h string) bool { return strings.EqualFold(h, args[1]) }
	if !slices.ContainsFunc(sc.Headers, same) {
		sc.Headers = append(sc.Headers, args[1])
		if err := cfg.Save(); err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "Saved. Check it: quaver briefing test %s\n", sc.ID)
	return nil
}

// briefingTest fetches one section, enabled or not, and prints its facts.
func briefingTest(w io.Writer, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: quaver briefing test ID")
	}
	cfg, err := briefing.Load()
	if err != nil {
		return err
	}
	sc := cfg.Section(args[0])
	if sc == nil {
		return noSection(cfg, args[0])
	}
	ctx, cancel := signalCtx()
	defer cancel()
	env := briefingEnv()
	if env.Secrets == nil {
		env.Secrets = briefingSecrets
	}
	one := *cfg
	one.Sections = []briefing.SectionConfig{*sc}
	one.Sections[0].Enabled = true
	f, err := briefing.Gather(ctx, &one, env, briefingNow())
	if err != nil {
		return err
	}
	if len(f.Sections) == 0 {
		return errors.New(strings.Join(f.Warnings, "; "))
	}
	sec := f.Sections[0]
	fmt.Fprintf(w, "%s, for %s: %d items\n", sec.Title, f.Covers.Format("Monday 2 January"), len(sec.Items))
	for _, it := range sec.Items {
		fmt.Fprintf(w, "\n- %s\n", it.Text)
		if !it.Time.IsZero() {
			fmt.Fprintf(w, "    time: %s\n", it.Time.In(f.Covers.Location()).Format("Mon 2 Jan 15:04"))
		}
		names := make([]string, 0, len(it.Fields))
		for k := range it.Fields {
			names = append(names, k)
		}
		slices.Sort(names)
		for _, k := range names {
			fmt.Fprintf(w, "    %s = %s\n", k, it.Fields[k])
		}
		if it.URL != "" {
			fmt.Fprintf(w, "    link: %s\n", it.URL)
		}
	}
	return nil
}
