// SPDX-License-Identifier: GPL-2.0-or-later
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
)

// TestRealOllama compares local models on the sample briefing with a real
// Ollama (off unless asked for):
//
//	QUAVER_TEST_OLLAMA_MODELS=qwen2.5:3b,llama3.2:3b go test ./internal/briefing/ai -run RealOllama -v -timeout 2h
//
// QUAVER_TEST_OLLAMA_URL is Ollama's address (DefaultOllamaURL),
// QUAVER_TEST_OLLAMA_THREADS the CPU threads it may use (4 stands in for a
// small server; not taskset, whose fewer cores than Ollama's threads stall
// it), and QUAVER_TEST_OLLAMA_OUT a folder for each model's script. Each model is
// pulled if missing, then writes the briefing twice: cold (the model
// loaded first) and warm. The table: the times, the words, retries, and
// the sections the fact check gave to the template. The timeout is 30m, not
// the writer's 3m, so a slow model is timed rather than cut off.
// "template sections" are the sections
// (not stories) the template said because the model's failed twice,
// "story fallbacks" the news stories (the log's "sections" ids).
func TestRealOllama(t *testing.T) {
	models := os.Getenv("QUAVER_TEST_OLLAMA_MODELS")
	if models == "" {
		t.Skip("set QUAVER_TEST_OLLAMA_MODELS to compare models with a real Ollama")
	}
	url := os.Getenv("QUAVER_TEST_OLLAMA_URL")
	out := os.Getenv("QUAVER_TEST_OLLAMA_OUT")
	threads, _ := strconv.Atoi(os.Getenv("QUAVER_TEST_OLLAMA_THREADS"))
	now := time.Date(2026, 12, 18, 5, 30, 0, 0, time.Local)
	f, p := SampleFacts(now)
	var rows []string
	for _, model := range strings.Split(models, ",") {
		model = strings.TrimSpace(model)
		o := &Ollama{URL: url, Model: model, Threads: threads}
		ctx := context.Background()
		if ok, err := o.Installed(ctx); err != nil {
			t.Fatal(err)
		} else if !ok {
			start := time.Now()
			if err := o.Pull(ctx, nil); err != nil {
				t.Errorf("%s: pull: %v", model, err)
				continue
			}
			t.Logf("%s: pulled in %v", model, time.Since(start).Round(time.Second))
		}
		for _, run := range []string{"cold", "warm"} {
			var logs bytes.Buffer
			w := &Writer{Settings: Settings{Provider: ProviderLocal, URL: url, Model: model, Timeout: "30m"}, Provider: o,
				Log: slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
			start := time.Now()
			s, err := w.Write(ctx, f, p, briefing.Options{Now: now})
			took := time.Since(start)
			if err != nil {
				t.Errorf("%s %s: %v", model, run, err)
				continue
			}
			retries, template, calls, tokens, filled := 0, 0, 0, 0, 0
			stories := map[string]bool{}
			var gen time.Duration
			for l := range strings.Lines(logs.String()) {
				var e map[string]any
				json.Unmarshal([]byte(l), &e)
				switch msg, _ := e["msg"].(string); {
				case strings.Contains(msg, "asking again"):
					retries++
				case strings.Contains(msg, "using the template for sections"):
					ids, _ := e["sections"].([]any)
					for _, id := range ids {
						if _, _, story := briefing.ParseStoryID(fmt.Sprint(id)); story {
							stories[fmt.Sprint(id)] = true
						} else {
							template++
						}
					}
				case msg == "briefing: filled in what the model left out": // BSA-T16
					f, _ := e["filled"].([]any)
					filled += len(f)
				case msg == "briefing: AI reply":
					calls++
					n, _ := e["tokens"].(float64)
					tokens += int(n)
					d, _ := e["took"].(float64)
					gen += time.Duration(d)
				}
			}
			words := 0
			for _, sec := range s.Sections {
				words += len(strings.Fields(sec.Text))
			}
			tps := 0.0
			if gen > 0 {
				tps = float64(tokens) / gen.Seconds()
			}
			rows = append(rows, fmt.Sprintf("| %s | %s | %.0f s | %d | %d | %.1f | %d | %d | %d | %d | %d |", model, run, took.Seconds(), calls, tokens, tps, words, retries, template, len(stories), filled))
			if out != "" {
				name := strings.NewReplacer(":", "_", "/", "_").Replace(model) + "-" + run + ".txt"
				os.WriteFile(filepath.Join(out, name), []byte(s.Text()+"\n\n-- "+s.Writer+"\n"+logs.String()), 0o644)
			}
		}
	}
	t.Log("\n| model | run | took | calls | tokens out | tokens/s | words | retries | template sections | story fallbacks | filled |\n|---|---|---|---|---|---|---|---|---|---|---|\n" + strings.Join(rows, "\n"))
}
