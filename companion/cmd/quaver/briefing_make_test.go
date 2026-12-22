// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
	"quaver/internal/config"
	"quaver/internal/device"
)

// DB-T17: once-per-day, and a briefing made now, or made again.
func TestBriefingMake(t *testing.T) {
	for _, v := range []string{"QUAVER_CONFIG_DIR", "QUAVER_LOG_DIR", "QUAVER_CACHE_DIR"} {
		t.Setenv(v, t.TempDir())
	}
	card := t.TempDir()
	if err := config.NewDevice("Player").Save(card); err != nil {
		t.Fatal(err)
	}
	now := briefingNow
	t.Cleanup(func() { briefingNow, briefingVoices = now, nil })
	briefingNow = func() time.Time { return time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC) }
	fb := voice.Fallback(voice.Engines(t.TempDir())).Name()
	briefingVoices = func() []voice.Engine {
		return []voice.Engine{&voice.Fake{ID: voice.Kokoro, PerWord: 0.05}, &voice.Fake{ID: fb, PerWord: 0.05}}
	}
	runBriefing(t, "set", "timezone", "UTC")
	runBriefing(t, "remove", "weather")
	if out := runBriefing(t, "enable"); !strings.Contains(out, "once for each day") {
		t.Fatal(out)
	}
	runBriefing(t, "set", "once-per-day", "off")
	if c, _ := briefing.Load(); c.Once() || !strings.Contains(runBriefing(t, "list"), "made at every sync") {
		t.Fatal("not off")
	}
	runBriefing(t, "set", "once_per_day", "on")
	if err := briefingCmd(&bytes.Buffer{}, []string{"set", "once-per-day", "maybe"}); err == nil {
		t.Fatal("maybe was taken")
	}

	for _, c := range []struct{ args, want string }{
		{"make", "On the card: 2026-12-17 Daily Briefing.mp3"},
		{"make", "already made for Thu 17 Dec"},
		{"make --force", "On the card: 2026-12-17 Daily Briefing 2.mp3"},
		{"remake", "On the card: 2026-12-17 Daily Briefing 3.mp3"},
	} {
		if out := runBriefing(t, append(strings.Fields(c.args), "--device", card)...); !strings.Contains(out, c.want) {
			t.Fatalf("%s: %s", c.args, out)
		}
	}
	unlock, err := device.Lock(card)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := briefingCmd(&bytes.Buffer{}, []string{"remake", "--device", card}); err == nil || !strings.Contains(err.Error(), "being synced") {
		t.Fatal(err)
	}
}

// BSA-T07: quaver briefing set clothing_question on|off, listed only while
// the briefing is on.
func TestBriefingClothingQuestionSetting(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	if strings.Contains(runBriefing(t, "list"), "Clothing question") {
		t.Fatal("listed with the briefing off")
	}
	runBriefing(t, "enable")
	if out := runBriefing(t, "list"); !strings.Contains(out, "Clothing question: on") {
		t.Fatal(out)
	}
	runBriefing(t, "set", "clothing_question", "off")
	if c, _ := briefing.Load(); c.AskClothing() || !strings.Contains(runBriefing(t, "list"), "Clothing question: off") {
		t.Fatal("not off")
	}
	runBriefing(t, "set", "clothing-question", "on")
	if c, _ := briefing.Load(); !c.AskClothing() {
		t.Fatal("not on")
	}
	if err := briefingCmd(&bytes.Buffer{}, []string{"set", "clothing_question", "sometimes"}); err == nil {
		t.Fatal("sometimes was taken")
	}
	if err := briefingCmd(&bytes.Buffer{}, []string{"add", "news", "clothing_question"}); err == nil {
		t.Fatal("clothing_question taken as a section id")
	}
}
