// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/briefing"
)

func runBriefing(t *testing.T, args ...string) string {
	t.Helper()
	var b bytes.Buffer
	if err := briefingCmd(&b, args); err != nil {
		t.Fatalf("briefing %v: %v\n%s", args, err, b.String())
	}
	return b.String()
}

// add, move, set, remove and list: briefing.yaml keeps the ids and order.
func TestBriefingEdit(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	runBriefing(t, "enable")
	runBriefing(t, "add", "news", "--url", "https://example.com/rss", "--mode", "summary", "--max", "3", "--skip", "sport, celebrity", "--relevant")
	runBriefing(t, "add", "news", "--url", "https://example.com/2", "--at", "1")
	runBriefing(t, "add", "calendar", "--calendar", "https://a/1.ics", "--calendar", "webcal://b/2.ics", "--id", "work")
	runBriefing(t, "add", "instapaper", "--url", "https://www.instapaper.com/rss/1/x", "--disabled")
	runBriefing(t, "move", "work", "1")
	runBriefing(t, "set", "news", "instruction", "skip anything about the stock market")
	runBriefing(t, "set", "weather", "place", "Newcastle,", "Australia")
	runBriefing(t, "set", "cutoff_hour", "17")
	runBriefing(t, "set", "profile", "commute", "bike")
	runBriefing(t, "about", "--text", "I teach maths.")
	runBriefing(t, "remove", "new-on-card")

	cfg, err := briefing.Load()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range cfg.Sections {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "work,news-2,weather,news,instapaper" || !cfg.Enabled || cfg.Cutoff() != 17 ||
		cfg.Profile.About != "I teach maths." || cfg.Profile.Commute != "bike" {
		t.Fatalf("%v %+v", ids, cfg)
	}
	n := cfg.Section("news")
	if n.Mode != "summary" || n.MaxItems != 3 || strings.Join(n.Skip, "|") != "sport|celebrity" || !n.RelevantOnly ||
		n.Instruction != "skip anything about the stock market" || cfg.Section("weather").Place != "Newcastle, Australia" ||
		len(cfg.Section("work").Calendars) != 2 || cfg.Section("instapaper").Enabled {
		t.Fatalf("%+v", cfg.Sections)
	}
	out := runBriefing(t, "list")
	for _, want := range []string{"Daily Briefing: on", "Covers today until 17:00", "1  work", "only if relevant", `news: "skip anything about the stock market"`} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
	// the file: per-item ids, readable
	b, _ := os.ReadFile(filepath.Join(os.Getenv("QUAVER_CONFIG_DIR"), "briefing.yaml"))
	if !strings.Contains(string(b), "- id: work\n      kind: calendar\n") {
		t.Fatal(string(b))
	}
	// mistakes
	var buf bytes.Buffer
	for _, args := range [][]string{{"remove", "nope"}, {"move", "news", "0"}, {"add", "radio"}, {"add", "news", "--id", "news"},
		{"set", "news", "colour", "red"}, {"set", "news", "mode", "everything"}, {"set", "timezone", "Mars/Base"}, {"add", "weather", "--lat", "1"}} {
		if err := briefingCmd(&buf, args); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	runBriefing(t, "disable")
	if c, _ := briefing.Load(); c.Enabled || briefingForSync() != nil {
		t.Fatal("still on")
	}
}

// about opens $EDITOR on the text; # lines are left out.
func TestBriefingAboutEditor(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	ed := filepath.Join(t.TempDir(), "ed.sh")
	os.WriteFile(ed, []byte("#!/bin/sh\necho 'I ride to work.' >> \"$1\"\n"), 0o755)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", ed)
	runBriefing(t, "about", "--text", "I teach maths.")
	runBriefing(t, "about")
	if out := runBriefing(t, "about", "--show"); out != "I teach maths.\nI ride to work.\n" {
		t.Fatalf("%q", out)
	}
}

// preview prints the facts and the template's script; the 18:00 rule.
func TestBriefingPreview(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/search":
			w.Write([]byte(`{"results":[{"name":"Newcastle","latitude":-32.9,"longitude":151.8,"country":"Australia"}]}`))
		case "/v1/forecast":
			day := r.URL.Query().Get("start_date")
			fmt.Fprintf(w, `{"hourly":{"time":["%[1]sT09:00"],"temperature_2m":[20],"precipitation_probability":[10],"wind_speed_10m":[5],"uv_index":[4],"weather_code":[0]},
				"daily":{"time":["%[1]s"],"weather_code":[0],"temperature_2m_max":[25],"temperature_2m_min":[14],"precipitation_probability_max":[0],
				"precipitation_sum":[0],"wind_speed_10m_max":[12],"uv_index_max":[8],"sunrise":["%[1]sT05:40"],"sunset":["%[1]sT20:00"]}}`, day)
		case "/cal.ics":
			w.Write([]byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:1\r\nSUMMARY:Standup\r\nDTSTART;TZID=Australia/Sydney:20261201T090000\r\nDURATION:PT15M\r\nRRULE:FREQ=DAILY\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"))
		case "/rss":
			w.Write([]byte(`<rss><channel><title>Wire</title><item><title>Big news</title><link>http://x/1</link><description>It happened today. More soon.</description></item></channel></rss>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := briefingEnv
	briefingEnv = func() *briefing.Env {
		return &briefing.Env{HTTP: srv.Client(), URLs: briefing.BaseURLs{Geocoding: srv.URL, Forecast: srv.URL}}
	}
	defer func() { briefingEnv = old }()
	runBriefing(t, "set", "timezone", "Australia/Sydney")
	runBriefing(t, "set", "weather", "place", "Newcastle")
	runBriefing(t, "add", "calendar", "--calendar", srv.URL+"/cal.ics")
	runBriefing(t, "add", "news", "--url", srv.URL+"/rss", "--mode", "one-sentence")
	runBriefing(t, "add", "instapaper", "--url", srv.URL+"/missing")

	out := runBriefing(t, "preview", "--at", "2026-12-17 18:30")
	for _, want := range []string{
		"Covers Friday 18 December 2026 (Australia/Sydney), made 2026-12-17 18:30",
		"  - In Newcastle: clear, 14 to 25 degrees. No rain expected.",
		"  - 9am to 9:15am: Standup.",
		"  - Big news. It happened today.",
		"warning: left out From your reading list (instapaper): HTTP 404",
		"=== Script (template writer) ===",
		"Good evening. Here's your briefing for tomorrow, Friday 18 December.",
		"You have one event tomorrow. 9am to 9:15am: Standup.",
		"=== Show notes ===",
		"The briefing is off",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("preview lacks %q:\n%s", want, out)
		}
	}
	// before the cutoff: today; JSON
	out = runBriefing(t, "preview", "--at", "2026-12-17 17:59", "--json")
	var j struct {
		Facts  briefing.Facts
		Script briefing.Script
	}
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		t.Fatal(err, out)
	}
	if j.Facts.Covers.Format("2006-01-02") != "2026-12-17" || !strings.Contains(j.Script.Sections[0].Text, "for today") || j.Script.Writer != "template" {
		t.Fatalf("%+v", j)
	}
	// The AI writer (DB-T02) is built in. Without a model it falls back to
	// the template and says why (its own tests cover a running model).
	var buf bytes.Buffer
	if err := briefingCmd(&buf, []string{"preview", "--writer", "ai", "--json"}); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(buf.Bytes(), &j); err != nil {
		t.Fatal(err, buf.String())
	}
	if !strings.HasPrefix(j.Script.Writer, "ai:") && !strings.HasPrefix(j.Script.Writer, "template (the AI writer failed") {
		t.Fatalf("writer %q", j.Script.Writer)
	}
}

// Commands and add kinds registered from other files.
func TestBriefingRegistered(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	briefingCommands["hello"] = func(w io.Writer, args []string) error { fmt.Fprintln(w, "hi", args); return nil }
	help := briefingHelp
	briefingHelp = append(briefingHelp, "  quaver briefing hello")
	briefingAddKinds["thing"] = func(fs *flag.FlagSet, sc *briefing.SectionConfig) func() error {
		fs.StringVar(&sc.URL, "where", "", "")
		return func() error {
			if sc.URL == "" {
				return errors.New("--where is needed")
			}
			return nil
		}
	}
	defer func() {
		delete(briefingCommands, "hello")
		delete(briefingAddKinds, "thing")
		briefingHelp = help
	}()
	if out := runBriefing(t, "hello", "x"); out != "hi [x]\n" {
		t.Fatal(out)
	}
	if out := runBriefing(t, "help"); !strings.Contains(out, "quaver briefing hello") {
		t.Fatal(out)
	}
	var buf bytes.Buffer
	if err := briefingCmd(&buf, []string{"add", "thing"}); err == nil {
		t.Fatal("no error")
	}
	// (the kind itself isn't valid until the briefing package knows it)
	if err := briefingCmd(&buf, []string{"add", "thing", "--where", "x"}); err == nil || !strings.Contains(err.Error(), "kind must be one of") {
		t.Fatal(err)
	}
}

// add fills in the only section of its kind that isn't set up (the
// default weather with no place), rather than adding weather-2.
func TestBriefingAddFillsTheUnsetSection(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	runBriefing(t, "set", "weather", "instruction", "rain only")
	out := runBriefing(t, "add", "weather", "--place", "Newcastle, Australia")
	if !strings.Contains(out, "Filled in the weather section") {
		t.Fatal(out)
	}
	c, _ := briefing.Load()
	if len(c.Sections) != 2 || c.Sections[0].ID != "weather" || c.Sections[0].Place != "Newcastle, Australia" || c.Sections[0].Instruction != "rain only" {
		t.Fatalf("%+v", c.Sections)
	}
	// set up now: a second one is added
	runBriefing(t, "add", "weather", "--place", "Sydney")
	// an explicit id: added
	runBriefing(t, "add", "news", "--id", "world")
	runBriefing(t, "add", "news", "--url", "https://x/rss") // world isn't set up and is the only news: filled
	c, _ = briefing.Load()
	var ids []string
	for _, s := range c.Sections {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "weather,new-on-card,weather-2,world" || c.Section("world").URL != "https://x/rss" {
		t.Fatal(ids)
	}
}
