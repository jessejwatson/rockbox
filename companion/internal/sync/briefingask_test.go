// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
)

// askEnv is a card, a voice and the fake Open-Meteo, for the clothing
// question (BSA-T07).
type askEnv struct {
	*briefingEnv
	world *e2eWorld
}

func newAskEnv(t *testing.T) *askEnv {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	a := &askEnv{briefingEnv: newBriefingEnv(t), world: newE2EWorld(t)}
	a.cfg = &briefing.Config{Enabled: true, Timezone: "Australia/Sydney", Sections: []briefing.SectionConfig{
		{ID: "weather", Kind: briefing.KindWeather, Enabled: true, Place: "Newcastle"},
	}}
	a.cfg.SetOnce(false) // a new one at each sync
	// the fake's day is 18.5 degrees at 7am, 25.5 by 9pm: no jacket at
	// the default 18, a jacket under 20
	a.cfg.Profile.Clothing = "a jacket if under 20"
	return a
}

func (a *askEnv) sync() {
	a.t.Helper()
	d := a.deps()
	d.Now = func() time.Time { return a.now }
	d.Briefing = a.cfg
	d.BriefingVoices = func() []voice.Engine { return []voice.Engine{a.engine, a.fb} }
	d.BriefingEnv = func() *briefing.Env {
		return &briefing.Env{HTTP: a.world.Client(), URLs: briefing.BaseURLs{Geocoding: a.world.URL, Forecast: a.world.URL}}
	}
	s, err := Open(context.Background(), a.card, a.srv.Client(), d, false)
	if err != nil {
		a.t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		a.t.Fatal(err)
	}
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	if err != nil {
		a.t.Fatal(err)
	}
}

// ask is the card's question's fields, nil if there's none.
func (a *askEnv) ask() []string {
	a.t.Helper()
	b, err := os.ReadFile(filepath.Join(a.card, AskPath))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		a.t.Fatal(err)
	}
	if !strings.HasSuffix(string(b), "\n") || strings.Count(string(b), "\n") != 1 {
		a.t.Fatalf("not one line: %q", b)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\t")
}

func (a *askEnv) putAsk(day string) {
	a.t.Helper()
	path := filepath.Join(a.card, AskPath)
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte("clothing\t"+day+"\tTake a jacket.\n"), 0o644); err != nil {
		a.t.Fatal(err)
	}
}

// The three conditions: clothing advice, the briefing on, the question on.
func TestSyncAsksAboutClothing(t *testing.T) {
	a := newAskEnv(t)
	a.sync()
	f := a.ask()
	if len(f) != 3 || f[0] != "clothing" || f[1] != "2026-12-18" || !strings.HasPrefix(f[2], "Take a jacket") {
		t.Fatalf("question %q", f)
	}

	// the question off: none
	a.cfg.SetAskClothing(false)
	a.sync()
	if f := a.ask(); f != nil {
		t.Fatalf("question off, but %q", f)
	}

	// on again, but no clothing advice: none
	a.cfg.SetAskClothing(true)
	a.sync()
	if a.ask() == nil {
		t.Fatal("asked nothing")
	}
	a.cfg.Profile.Clothing = ""
	a.sync()
	if f := a.ask(); f != nil {
		t.Fatalf("no advice, but %q", f)
	}

	// the briefing off: none
	a.cfg.Profile.Clothing = "a jacket if under 20"
	a.sync()
	a.cfg.Enabled = false
	a.sync()
	if f := a.ask(); f != nil {
		t.Fatalf("briefing off, but %q", f)
	}
}

// A question still waiting about an earlier day is kept (the answer is
// about a day they've lived), unless it's stale; one about the same day
// is replaced.
func TestSyncKeepsAPendingQuestion(t *testing.T) {
	a := newAskEnv(t)
	a.putAsk("2026-12-17")
	a.sync()
	if f := a.ask(); len(f) != 3 || f[1] != "2026-12-17" {
		t.Fatalf("the pending question went: %q", f)
	}
	// even when the new briefing has no advice
	a.cfg.Profile.Clothing = ""
	a.sync()
	if f := a.ask(); len(f) != 3 || f[1] != "2026-12-17" {
		t.Fatalf("the pending question went: %q", f)
	}
	a.cfg.Profile.Clothing = "a jacket if under 20"
	a.putAsk("2026-12-10") // stale
	a.sync()
	if f := a.ask(); len(f) != 3 || f[1] != "2026-12-18" {
		t.Fatalf("stale question kept: %q", f)
	}
	a.putAsk("2026-12-18") // the same day, from an earlier briefing
	a.cfg.Profile.Clothing = ""
	a.sync()
	if f := a.ask(); f != nil {
		t.Fatalf("same day's question kept: %q", f)
	}
}

// Nothing changes on the card in a dry run.
func TestSyncAskDryRun(t *testing.T) {
	a := newAskEnv(t)
	s := &Session{DryRun: true, Mount: a.card}
	s.setAsk("2026-12-18", "Take a jacket.")
	if a.ask() != nil {
		t.Fatal("written in a dry run")
	}
	a.putAsk("2026-12-18")
	s.removeAsk()
	if a.ask() == nil {
		t.Fatal("removed in a dry run")
	}
}
