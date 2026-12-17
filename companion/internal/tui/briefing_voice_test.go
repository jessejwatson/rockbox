// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"strings"
	"testing"

	"quaver/internal/briefing"
)

// DB-T13: the picker lists every engine's voices with engine, accent and
// gender; a filters by accent, m by gender; a cloud voice is chosen only
// once its notice is agreed to (on this computer).
func TestBriefingVoicePicker(t *testing.T) {
	m, _ := newBriefingModel(t)
	const notice = "each briefing's script is sent to Microsoft to be spoken"
	briefing.Voices = func(context.Context, briefing.VoiceConfig) ([]briefing.VoiceChoice, error) {
		return []briefing.VoiceChoice{
			{ID: "af_heart", Label: "Heart (US English, female)", Engine: "kokoro", Accent: "en-US", Gender: "female"},
			{ID: "bm_george", Label: "George (British English, male)", Engine: "kokoro", Accent: "en-GB", Gender: "male"},
			{ID: "bf_emma", Label: "Emma (British English, female)", Engine: "kokoro", Accent: "en-GB", Gender: "female"},
			{ID: "Lee (Premium)", Label: "Lee (Premium) (Australian English, male)", Engine: "say", Accent: "en-AU", Gender: "male"},
			{ID: "en-AU-WilliamNeural", Label: "William (Australian English, male), not set up", Engine: "azure", Accent: "en-AU",
				Gender: "male", Cloud: notice},
		}, nil
	}
	defer func() { briefing.Voices = nil }()

	open := func() {
		toRow(t, m, "Voice")
		bpress(t, m, "enter")
	}
	open()
	v := capture(t, m, "16-voice-picker")
	for _, s := range []string{"bm_george", "kokoro", "en-GB", "male", "Lee (Premium)", "say", "azure", "☁ cloud", "Showing all accents, men and women: 5 voices", "Manage Voices"} {
		if !strings.Contains(v, s) {
			t.Fatalf("no %q in\n%s", s, v)
		}
	}
	bpress(t, m, "a") // en-GB
	if v := capture(t, m, "16-voice-picker-gb"); !strings.Contains(v, "Showing en-GB, men and women: 2 voices") || strings.Contains(v, "af_heart") {
		t.Fatal(v)
	}
	bpress(t, m, "m") // British men
	if v := capture(t, m, "16-voice-picker-gb-men"); !strings.Contains(v, "en-GB, men: 1 voices") || !strings.Contains(v, "bm_george") || strings.Contains(v, "bf_emma") {
		t.Fatal(v)
	}
	bpress(t, m, "down", "enter")
	if vc := m.top().(*briefingScreen).cfg.Voice; vc.ID != "bm_george" || settingStr(vc.Settings, "engine") != "" {
		t.Fatalf("%+v", vc) // kokoro: the default engine, left unset
	}

	// Lee: say's
	open()
	bpress(t, m, "a", "a") // en-AU
	bpress(t, m, "home", "down", "enter")
	if vc := m.top().(*briefingScreen).cfg.Voice; vc.ID != "Lee (Premium)" || settingStr(vc.Settings, "engine") != "say" {
		t.Fatalf("%+v", vc)
	}

	// William: asked first; not agreed, nothing changes
	open()
	bpress(t, m, "a", "a", "home", "down", "down")
	if v := capture(t, m, "16-voice-picker-cloud"); !strings.Contains(v, notice) {
		t.Fatal(v)
	}
	bpress(t, m, "enter")
	if v := capture(t, m, "16-voice-consent"); !strings.Contains(v, notice) || !strings.Contains(v, "quaver briefing voice cloud azure") ||
		!strings.Contains(v, "each computer that uses it is asked again") {
		t.Fatal(v)
	}
	bpress(t, m, "n")
	bpress(t, m, "esc")
	if vc := m.top().(*briefingScreen).cfg.Voice; vc.ID != "Lee (Premium)" || vc.Settings["cloud_consent"] != nil {
		t.Fatalf("%+v", vc)
	}
	open()
	bpress(t, m, "a", "a", "home", "down", "down", "enter", "y")
	s, ok := m.top().(*briefingScreen)
	if !ok || s.cfg.Voice.ID != "en-AU-WilliamNeural" || settingStr(s.cfg.Voice.Settings, "engine") != "azure" ||
		s.cfg.Voice.Settings["cloud_consent"] != true || !strings.Contains(m.status, "quaver briefing voice cloud azure") {
		t.Fatalf("%T %+v %q", m.top(), s, m.status)
	}
	bpress(t, m, "w")
	if vc := loadBriefing(t).Voice; vc.ID != "en-AU-WilliamNeural" || vc.Settings["engine"] != "azure" || vc.Settings["cloud_consent"] != true {
		t.Fatalf("%+v", vc)
	}
	// agreed already: chosen straight away
	open()
	bpress(t, m, "a", "a", "home", "down", "down", "enter")
	if _, ok := m.top().(*briefingScreen); !ok {
		t.Fatalf("%T", m.top())
	}
}
