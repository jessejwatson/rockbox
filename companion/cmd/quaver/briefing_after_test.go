// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"strings"
	"testing"

	"quaver/internal/briefing/after"
)

func TestBriefingAfterCmd(t *testing.T) {
	cfg, _ := fakeBriefing(t)
	var out strings.Builder
	if err := briefingCmd(&out, []string{"after"}); err != nil || !strings.Contains(out.String(), "nothing") {
		t.Fatalf("%v %q", err, out.String())
	}
	out.Reset()
	if err := briefingCmd(&out, []string{"after", "music", "--rules", "upbeat on weekdays", "--length", "12 songs"}); err != nil {
		t.Fatal(err)
	}
	s, err := after.Load(cfg)
	if err != nil || s.Mode != after.ModeMusic || s.Rules != "upbeat on weekdays" || s.Length != "12 songs" {
		t.Fatalf("%+v %v", s, err)
	}
	if !strings.Contains(out.String(), "picked by the rules") || !strings.Contains(out.String(), "rules are for the AI") {
		t.Errorf("output %q", out.String())
	}
	// Changing the mode keeps the rules.
	briefingCmd(&out, []string{"after", "playlist", "Morning"})
	if s, _ := after.Load(cfg); s.Mode != after.ModePlaylist || s.Playlist != "Morning" || s.Rules != "upbeat on weekdays" {
		t.Errorf("%+v", s)
	}
	briefingCmd(&out, []string{"after", "podcast"})
	if s, _ := after.Load(cfg); s.Pick != "rules" {
		t.Errorf("podcast pick %q", s.Pick)
	}
	for _, bad := range [][]string{{"after", "radio"}, {"after", "music", "--length", "lots"}, {"after", "playlist"}} {
		if err := briefingCmd(&out, bad); err == nil {
			t.Errorf("%v worked", bad)
		}
	}
	if s, _ := after.Load(cfg); s.Mode != after.ModePodcast {
		t.Errorf("a bad command changed the mode: %+v", s)
	}
}
