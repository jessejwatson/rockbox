// SPDX-License-Identifier: GPL-2.0-or-later

package kids

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func soundCard(t *testing.T, files ...string) string {
	t.Helper()
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	card := t.TempDir()
	for _, d := range []string{".quaver", "Sounds/More"} {
		must(t, os.MkdirAll(filepath.Join(card, d), 0o755))
	}
	for _, f := range files {
		must(t, os.WriteFile(filepath.Join(card, "Sounds", f), []byte("x"), 0o644))
	}
	return card
}

// The card's sounds by the names the player shows; files that share one
// are one item.
func TestSoundsAvailable(t *testing.T) {
	card := soundCard(t, "01 Brown noise.flac", "50 Rain.mp3", "50 Rain.flac", "50 01 Sea.wav", "Own.WMA", "credits.txt", "._50 Rain.mp3", "7 Up.flac")
	its, err := Available(card)
	must(t, err)
	var got []string
	for _, it := range its {
		got = append(got, string(it.Kind)+" "+it.Name)
	}
	if s := strings.Join(got, "|"); s != "sound 01 Sea|sound 7 Up|sound Brown noise|sound Own|sound Rain" {
		t.Errorf("%s", s)
	}
}

// kids.cfg has the allowed sounds that are on the card, and "allow sounds"
// whatever is.
func TestSoundsCfg(t *testing.T) {
	card := soundCard(t, "01 Brown noise.flac")
	s := &Settings{}
	must(t, s.Allow(Sound, "brown NOISE"))
	must(t, s.Allow(Sound, "Fan"))
	avail, err := Available(card)
	must(t, err)
	b, _ := s.Cfg(3, OnCard(avail))
	if !strings.Contains(string(b), "\nallow sound brown NOISE\n") || strings.Contains(string(b), "Fan") || strings.Contains(string(b), "allow sounds") {
		t.Errorf("by name:\n%s", b)
	}
	must(t, s.Allow(Sound, AllSounds))
	if b, _ = s.Cfg(4, OnCard(nil)); !strings.HasSuffix(string(b), "\nallow sounds\n") {
		t.Errorf("all, with none on the card:\n%s", b)
	}
	if !s.AllowsSound("Whatever comes") {
		t.Error("all doesn't allow one")
	}
	for _, n := range []string{"a/b", "..", "", `a\b`} {
		if s.Allow(Sound, n) == nil {
			t.Errorf("%q was allowed", n)
		}
	}
}

// The player's edits of sounds merge as any item's, by the generation.
func TestSoundsEdits(t *testing.T) {
	edits, bad, err := ParseEdits(strings.NewReader("100 3 + allow sound Brown noise\n" +
		"101 3 + allow sounds\r\n" + "102 3 - allow sound Fan\n" + "103 + allow sound Rain\n" +
		"104 3 + allow sounds Rain\n" + "105 3 + allow sound\n" + "106 3 * allow sounds\n"))
	if err != nil || bad != 3 || len(edits) != 4 {
		t.Fatalf("%d bad, %v: %+v", bad, err, edits)
	}
	if e := edits[1]; !e.Add || e.Gen != 3 || e.Item != (Item{Kind: Sound, Name: AllSounds}) {
		t.Fatalf("all: %+v", e)
	}
	wrote := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	written := func(g int) (time.Time, bool) { return wrote, g == 3 }
	s := &Settings{Allowed: []Item{{Kind: Sound, Name: "Fan", At: wrote.Add(-time.Hour)}}}
	if !s.ApplyEdits(edits, written, wrote.Add(time.Hour)) || !s.Allows(Sound, "brown noise") || !s.Allows(Sound, AllSounds) || s.Allows(Sound, "Fan") || !s.Allows(Sound, "Rain") {
		t.Fatalf("%+v", s.Allowed)
	}
	// taken out on a computer since the player's kids.cfg: that stays
	s = &Settings{Removed: []Item{{Kind: Sound, Name: AllSounds, At: wrote.Add(time.Minute)}}}
	s.ApplyEdits(edits[1:2], written, wrote.Add(time.Hour))
	if s.Allows(Sound, AllSounds) {
		t.Error("an older edit on the player won")
	}
}

// Written, read and written again: nothing changes, so no new generation.
func TestSoundsOnTheCard(t *testing.T) {
	card := soundCard(t, "01 Brown noise.flac")
	must(t, Update(func(s *Settings) error { return s.Allow(Sound, AllSounds) }))
	for range 2 {
		avail, _ := Available(card)
		must(t, Sync(card, avail, nil, nil))
	}
	b, _ := os.ReadFile(CfgPath(card))
	if !strings.Contains(string(b), "\ngeneration 1\n") || !strings.Contains(string(b), "\nallow sounds\n") {
		t.Fatalf("%s", b)
	}
	must(t, os.WriteFile(EditsPath(card), []byte("100 1 - allow sounds\n101 1 + allow sound Brown noise\n"), 0o644))
	avail, _ := Available(card)
	must(t, Sync(card, avail, nil, nil))
	b, _ = os.ReadFile(CfgPath(card))
	if strings.Contains(string(b), "allow sounds") || !strings.Contains(string(b), "\nallow sound Brown noise\n") || !strings.Contains(string(b), "\ngeneration 2\n") {
		t.Fatalf("after the player's edits:\n%s", b)
	}
}
