// SPDX-License-Identifier: GPL-2.0-or-later

package kids

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mixCard is a card with the player's mixes.cfg (SM-T02's format).
func mixCard(t *testing.T, cfg string) string {
	t.Helper()
	card := soundCard(t, "01 Fire.flac")
	if cfg != "" {
		must(t, os.WriteFile(filepath.Join(card, ".quaver", MixesFile), []byte(cfg), 0o644))
	}
	return card
}

// SM-T10: the mixes' names as the player reads them: escapes, comments,
// a BOM, CRLF, a line without a name.
func TestMixNames(t *testing.T) {
	card := mixCard(t, "\ufeff# Quaver mixes: name|file:level|file:level... (docs/quaver/DESIGN.md)\r\n"+
		"Rainy Cabin|01 Fire.flac:60|Gone rain.flac:80\r\n"+
		`a\|b\:c\\d \#1 Café|01 Fire.flac:100`+"\n"+
		"\n|01 Fire.flac:10\nNo layers\n"+`\#hash|x:1`+"\n")
	got, err := MixNames(card)
	must(t, err)
	if s := strings.Join(got, "/"); s != `Rainy Cabin/a|b:c\d #1 Café/No layers/#hash` {
		t.Errorf("%q", s)
	}
	if got, err := MixNames(soundCard(t)); err != nil || got != nil {
		t.Errorf("no file: %v %v", got, err)
	}
}

// The card's saved mixes are items, after its sounds; a renamed or deleted
// mix isn't on the card, so kids.cfg leaves it out (not removed: it comes
// back if the name does).
func TestMixesAvailableAndCfg(t *testing.T) {
	card := mixCard(t, "Rainy Cabin|01 Fire.flac:60\nCafé/Bar|01 Fire.flac:10\n")
	its, err := Available(card)
	must(t, err)
	var got []string
	for _, it := range its {
		got = append(got, string(it.Kind)+" "+it.Name)
	}
	if s := strings.Join(got, "|"); s != "sound Fire|mix Café/Bar|mix Rainy Cabin" {
		t.Errorf("%s", s)
	}
	s := &Settings{}
	must(t, s.Allow(Mix, "rainy cabin"))
	must(t, s.Allow(Mix, "Gone"))
	must(t, s.Allow(Mix, "Café/Bar"))
	b, _ := s.Cfg(3, OnCard(its))
	if !strings.Contains(string(b), "\nallow mix rainy cabin\nallow mix Café/Bar\n") || strings.Contains(string(b), "Gone") ||
		strings.Contains(string(b), "allow mixes") {
		t.Errorf("by name:\n%s", b)
	}
	must(t, s.Allow(Mix, AllMixes))
	if b, _ = s.Cfg(4, OnCard(nil)); !strings.Contains(string(b), "\nallow mixes\n") {
		t.Errorf("all:\n%s", b)
	}
	if !s.AllowsMix("Whatever comes") || s.AllowsSound("Fire") || !s.AllowsAll(Mix, "x") {
		t.Error("all mixes")
	}
	if (Item{Kind: Mix, Name: AllMixes}).Label() != "all mixes" || !(Item{Kind: Mix, Name: AllMixes}).All() {
		t.Error("label")
	}
	if s.Allow(Mix, "") == nil || s.Allow(Mix, " ") == nil {
		t.Error("no name allowed")
	}
}

// The player's edits of mixes merge as any item's: "allow mix <name>" and
// "allow mixes".
func TestMixesEdits(t *testing.T) {
	edits, bad, err := ParseEdits(strings.NewReader("100 3 + allow mix Rainy Cabin\n" +
		"101 3 + allow mixes\r\n" + "102 3 - allow mix Fan\n" + "103 3 + allow mixes Rain\n" + "104 3 + allow mix\n"))
	if err != nil || bad != 2 || len(edits) != 3 {
		t.Fatalf("%d bad, %v: %+v", bad, err, edits)
	}
	if e := edits[1]; !e.Add || e.Item != (Item{Kind: Mix, Name: AllMixes}) {
		t.Fatalf("all: %+v", e)
	}
	wrote := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	written := func(g int) (time.Time, bool) { return wrote, g == 3 }
	s := &Settings{Allowed: []Item{{Kind: Mix, Name: "Fan", At: wrote.Add(-time.Hour)}}}
	if !s.ApplyEdits(edits, written, wrote.Add(time.Hour)) || !s.Allows(Mix, "rainy cabin") ||
		!s.Allows(Mix, AllMixes) || s.Allows(Mix, "Fan") || s.Allows(Sound, AllSounds) {
		t.Fatalf("%+v", s.Allowed)
	}
	for _, k := range []string{"mix", "mixes", "Mixes"} {
		if got, err := ParseKind(k); err != nil || got != Mix {
			t.Errorf("%s: %v %v", k, got, err)
		}
	}
}

// Both ways through the card: allowed here, then the player's remove of
// all and add of one.
func TestMixesOnTheCard(t *testing.T) {
	card := mixCard(t, "Rainy Cabin|01 Fire.flac:60\nNight|01 Fire.flac:20\n")
	must(t, Update(func(s *Settings) error { return s.Allow(Mix, AllMixes) }))
	avail, _ := Available(card)
	must(t, Sync(card, avail, nil, nil))
	b, _ := os.ReadFile(CfgPath(card))
	if !strings.Contains(string(b), "\nallow mixes\n") {
		t.Fatalf("%s", b)
	}
	must(t, os.WriteFile(EditsPath(card), []byte("100 1 - allow mixes\n101 1 + allow mix Night\n"), 0o644))
	avail, _ = Available(card)
	must(t, Sync(card, avail, nil, nil))
	b, _ = os.ReadFile(CfgPath(card))
	if strings.Contains(string(b), "allow mixes") || !strings.Contains(string(b), "\nallow mix Night\n") {
		t.Fatalf("after the player's edits:\n%s", b)
	}
	s, err := Load()
	must(t, err)
	if !s.Allows(Mix, "Night") || s.Allows(Mix, AllMixes) {
		t.Errorf("this computer: %+v", s.Allowed)
	}
}
