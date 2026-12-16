// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"quaver/internal/briefing"
	"quaver/internal/briefing/ai"
	"quaver/internal/keychain"
)

// quaver briefing writer (DB-T02): the AI writer. Local (Ollama) by
// default; a cloud provider only when chosen, after a notice of what's
// sent. `quaver briefing writer setup` checks Ollama, pulls the model and
// times a test briefing; it's also the writer's step in `quaver briefing
// setup` (DB-T03's setup registry: briefingWriterSetupStep).

func init() {
	briefingCommands["writer"] = briefingWriterCmd
	briefingSetupSteps = append(briefingSetupSteps, briefingSetupStep{Name: "writer", Order: 20, Run: briefingWriterSetupStep})
	briefingHelp = append(briefingHelp,
		"  quaver briefing writer [template | local | cloud anthropic|openai-compatible | setup]",
		"                                  choose the script's writer: the template, or AI on",
		"                                  this computer (Ollama) or in the cloud (\"writer help\")")
}

const briefingWriterUsage = `Usage: quaver briefing writer [WRITER]

  (nothing)                     show the writer in use
  setup [--model M] [--url U]   set up the local AI writer: check Ollama (or
                                say how to install it), download the model,
                                time a test briefing, then use it
  template                      the plain template writer (no AI)
  local [--model M] [--url U]   AI on this computer with Ollama (the default
                                AI writer; run "quaver briefing writer setup" first)
  cloud anthropic [--model M] [--key]
                                Claude, through Anthropic's API
  cloud openai-compatible --url BASE-URL --model M [--key]
                                any OpenAI-style API (OpenAI, OpenRouter,
                                Groq, LM Studio, ...)

A cloud writer is sent each briefing's facts and your About me; you're
asked to agree first. API keys go in the keychain (or the 0600
credentials file), never in briefing.yaml. --key asks for a new one.
`

// briefingKeys and briefingLoad/briefingSave are replaced by tests.
var (
	briefingKeys keychain.Store = keychain.Default
	briefingLoad                = briefing.Load
	briefingSave                = func(c *briefing.Config) error { return c.Save() }
	// newOllama makes the setup's Ollama client (tests point it at a fake).
	newOllama = func(s ai.Settings) *ai.Ollama { return &ai.Ollama{URL: s.URL, Model: s.Model} }
)

func briefingWriterCmd(w io.Writer, args []string) error {
	cfg, err := briefingLoad()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return showWriter(w, cfg)
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(w, briefingWriterUsage)
		return nil
	case "setup":
		ctx, stop := signalCtx()
		defer stop()
		return briefingWriterSetup(ctx, w, args[1:])
	case "template":
		cfg.Writer.Kind = "template"
		if err := briefingSave(cfg); err != nil {
			return err
		}
		fmt.Fprintln(w, "Briefings are written by the template writer (no AI).")
		return nil
	case "local":
		fs := flag.NewFlagSet("local", flag.ContinueOnError)
		fs.SetOutput(w)
		model := fs.String("model", "", "the Ollama model (default "+ai.DefaultLocalModel+")")
		url := fs.String("url", "", "Ollama's address (default "+ai.DefaultOllamaURL+")")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		s := ai.Settings{Provider: ai.ProviderLocal, Model: *model, URL: *url}
		if err := setWriter(cfg, s); err != nil {
			return err
		}
		fmt.Fprintf(w, "Briefings are written on this computer by %s with Ollama. Nothing is sent anywhere.\n", or(s.Model, ai.DefaultLocalModel))
		fmt.Fprintln(w, `Run "quaver briefing writer setup" to check Ollama and download the model.`)
		return nil
	case "cloud":
		if len(args) < 2 {
			return errors.New(briefingWriterUsage)
		}
		return writerCloud(w, cfg, args[1], args[2:])
	}
	return fmt.Errorf("unknown writer %q\n\n%s", args[0], briefingWriterUsage)
}

func showWriter(w io.Writer, cfg *briefing.Config) error {
	if cfg.Writer.Kind != "ai" {
		fmt.Fprintln(w, "Writer: template (no AI). Try \"quaver briefing writer setup\" for the AI writer.")
		return nil
	}
	s, err := ai.Load(cfg.Writer)
	if err != nil {
		return err
	}
	switch s.Provider {
	case ai.ProviderLocal:
		fmt.Fprintf(w, "Writer: AI, local: %s with Ollama at %s. Nothing leaves this computer.\n", or(s.Model, ai.DefaultLocalModel), or(s.URL, ai.DefaultOllamaURL))
	default:
		fmt.Fprintf(w, "Writer: AI, %s: %s", s.Provider, s.Model)
		if s.URL != "" {
			fmt.Fprintf(w, " at %s", s.URL)
		}
		fmt.Fprintln(w)
		if s.Cloud() {
			fmt.Fprintln(w, "Cloud: each briefing's facts and your About me are sent to this provider.")
			if !s.CloudConsent {
				fmt.Fprintln(w, "Not agreed to yet, so the template writer is used. Run \"quaver briefing writer cloud "+s.Provider+"\".")
			}
		}
		if _, err := briefingKeys.Get(s.KeyAccount()); err != nil && s.Cloud() {
			fmt.Fprintln(w, "No API key saved: add one with --key.")
		}
	}
	return nil
}

func writerCloud(w io.Writer, cfg *briefing.Config, provider string, args []string) error {
	fs := flag.NewFlagSet("cloud", flag.ContinueOnError)
	fs.SetOutput(w)
	model := fs.String("model", "", "the model")
	url := fs.String("url", "", "the API's base URL")
	newKey := fs.Bool("key", false, "ask for a new API key")
	yes := fs.Bool("yes", false, "agree to send briefings to the provider without asking")
	if err := fs.Parse(args); err != nil {
		return err
	}
	s := ai.Settings{Provider: provider, Model: *model, URL: *url}
	where := ""
	switch provider {
	case ai.ProviderAnthropic:
		s.Model = or(s.Model, ai.DefaultAnthropicModel)
		where = "Anthropic (api.anthropic.com)"
		if s.URL != "" {
			where = s.URL
		}
	case ai.ProviderOpenAI:
		if s.URL == "" || s.Model == "" {
			return errors.New("Usage: quaver briefing writer cloud openai-compatible --url BASE-URL --model MODEL [--key]")
		}
		where = s.URL
	default:
		return fmt.Errorf("unknown cloud provider %q (anthropic or openai-compatible)", provider)
	}

	if s.Cloud() {
		fmt.Fprintln(w, ai.PrivacyNotice(provider, where))
		if !*yes {
			fmt.Fprint(w, "Send your briefings to "+where+"? [y/N] ")
			if !yesLine() {
				fmt.Fprintln(w, "Nothing changed.")
				return nil
			}
		}
		s.CloudConsent = true
	}

	_, keyErr := briefingKeys.Get(s.KeyAccount())
	if *newKey || (keyErr != nil && provider == ai.ProviderAnthropic) {
		key, err := readKey(w, provider)
		if err != nil {
			return err
		}
		if key != "" {
			if err := briefingKeys.Set(s.KeyAccount(), keychain.Secret{Kind: keychain.KindAPIKey, Value: key}); err != nil {
				return fmt.Errorf("saving the API key: %w", err)
			}
			if a, ok := briefingKeys.(*keychain.Auto); ok {
				fmt.Fprintf(w, "API key saved in %s.\n", a.Where())
			}
		}
	}
	if err := setWriter(cfg, s); err != nil {
		return err
	}
	fmt.Fprintf(w, "Briefings are written by %s (%s).\n", s.Model, provider)
	return nil
}

// setWriter makes the AI writer with settings s the config's writer.
func setWriter(cfg *briefing.Config, s ai.Settings) error {
	cfg.Writer.Kind = "ai"
	if err := cfg.Writer.Settings.Encode(s); err != nil {
		return err
	}
	return briefingSave(cfg)
}

func yesLine() bool {
	line, _ := readLine()
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// readLine reads one line from stdin a byte at a time, so a second read
// (the API key after the y/N) gets its own line.
func readLine() (string, error) {
	var b strings.Builder
	one := make([]byte, 1)
	for {
		n, err := stdin.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				return b.String(), nil
			}
			b.WriteByte(one[0])
		}
		if err != nil {
			return b.String(), err
		}
	}
}

// readKey reads an API key, without echoing it when stdin is a terminal.
func readKey(w io.Writer, provider string) (string, error) {
	fmt.Fprintf(w, "%s API key (Enter to skip): ", provider)
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(f.Fd()) {
		b, err := term.ReadPassword(f.Fd())
		fmt.Fprintln(w)
		return strings.TrimSpace(string(b)), err
	}
	line, err := readLine()
	if err != nil && line == "" && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// ollamaInstall is how to install Ollama on this OS.
func ollamaInstall() string {
	switch runtime.GOOS {
	case "darwin":
		return `Install Ollama: "brew install ollama" then "brew services start ollama",
or download the app from https://ollama.com/download and open it.`
	case "windows":
		return `Install Ollama from https://ollama.com/download/windows and start it.`
	}
	return `Install Ollama:
  curl -fsSL https://ollama.com/install.sh | sh
It starts as a service ("systemctl status ollama"). Or run "ollama serve".`
}

// briefingWriterSetupStep is the writer's step for `quaver briefing setup`
// (DB-T03 runs each part's step in turn). It sets up the local AI writer
// unless a cloud writer or the template is chosen explicitly.
func briefingWriterSetupStep(ctx context.Context, w io.Writer) error {
	cfg, err := briefingLoad()
	if err != nil {
		return err
	}
	if cfg.Writer.Kind == "template" {
		fmt.Fprintln(w, "Writer: template (no AI). \"quaver briefing writer setup\" sets up the AI writer.")
		return nil
	}
	if s, err := ai.Load(cfg.Writer); err == nil && cfg.Writer.Kind == "ai" && s.Provider != ai.ProviderLocal {
		return showWriter(w, cfg)
	}
	return briefingWriterSetup(ctx, w, nil)
}

// briefingWriterSetup checks Ollama, pulls the model and times a test
// briefing, then makes the local AI writer the writer.
func briefingWriterSetup(ctx context.Context, w io.Writer, args []string) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(w)
	model := fs.String("model", "", "the Ollama model (default "+ai.DefaultLocalModel+")")
	url := fs.String("url", "", "Ollama's address (default "+ai.DefaultOllamaURL+")")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := briefingLoad()
	if err != nil {
		return err
	}
	s := ai.Settings{Provider: ai.ProviderLocal, Model: *model, URL: *url}
	if cur, err := ai.Load(cfg.Writer); err == nil && cfg.Writer.Kind == "ai" && cur.Provider == ai.ProviderLocal {
		// Keep the model and address already chosen unless overridden.
		s.Model, s.URL, s.Timeout, s.MaxWords, s.MaxArticles = or(s.Model, cur.Model), or(s.URL, cur.URL), cur.Timeout, cur.MaxWords, cur.MaxArticles
	}
	o := newOllama(s)
	name := or(s.Model, ai.DefaultLocalModel)

	fmt.Fprint(w, "Ollama: ")
	v, err := o.Version(ctx)
	if err != nil {
		fmt.Fprintln(w, "not found")
		fmt.Fprintln(w, ollamaInstall())
		fmt.Fprintln(w, `Then run "quaver briefing writer setup" again.`)
		return errors.New("Ollama isn't running at " + or(s.URL, ai.DefaultOllamaURL))
	}
	fmt.Fprintf(w, "%s at %s\n", v, or(s.URL, ai.DefaultOllamaURL))

	ok, err := o.Installed(ctx)
	if err != nil {
		return err
	}
	if !ok {
		fmt.Fprintf(w, "Downloading %s (about 2 GB for a 3B model; once only)...\n", name)
		last := ""
		err := o.Pull(ctx, func(p ai.PullProgress) {
			line := p.Status
			if p.Total > 0 {
				line = fmt.Sprintf("%s %d%%", p.Status, p.Completed*100/p.Total)
			}
			if line != last {
				fmt.Fprintf(w, "\r  %-60s", line)
				last = line
			}
		})
		fmt.Fprintln(w)
		if err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "Model: %s\n", name)

	fmt.Fprintln(w, "Writing a test briefing (a made-up day)...")
	if err := testBriefing(ctx, w, s, o); err != nil {
		return err
	}
	if err := setWriter(cfg, s); err != nil {
		return err
	}
	fmt.Fprintln(w, "\nThe AI writer is set up: briefings are written on this computer. \"quaver briefing writer template\" goes back to the plain writer.")
	return nil
}

// testBriefing writes the sample briefing with p and reports the time.
func testBriefing(ctx context.Context, w io.Writer, s ai.Settings, p ai.Provider) error {
	f, prof := ai.SampleFacts(time.Now())
	var log strings.Builder
	aw := &ai.Writer{Settings: s, Provider: p, Log: slog.New(slog.NewTextHandler(&log, nil))}
	start := time.Now()
	sc, err := aw.Write(ctx, f, prof, briefing.Options{Now: f.Generated})
	took := time.Since(start).Round(100 * time.Millisecond)
	if err != nil {
		return fmt.Errorf("the test briefing failed after %s: %w", took, err)
	}
	fmt.Fprintln(w)
	for _, sec := range sc.Sections {
		fmt.Fprintf(w, "  [%s] %s\n", sec.Title, sec.Text)
	}
	fmt.Fprintf(w, "\nTook %s.", took)
	if strings.Contains(log.String(), "template for sections") {
		fmt.Fprint(w, " Some sections failed the fact check and would use the template's words.")
	}
	fmt.Fprintln(w)
	if took > 2*time.Minute {
		fmt.Fprintln(w, "That's slow: briefings are made at sync, so it works, but a smaller model (--model qwen2.5:1.5b) would be quicker.")
	}
	return nil
}
