// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// The 18:00 rule: from the cutoff hour, the briefing covers tomorrow.
func TestCoversDay(t *testing.T) {
	syd, _ := time.LoadLocation("Australia/Sydney")
	for _, c := range []struct {
		now    string
		cutoff int
		want   string
	}{
		{"2026-12-17T17:59:00+11:00", 18, "2026-12-17"},
		{"2026-12-17T18:00:00+11:00", 18, "2026-12-18"},
		{"2026-12-17T23:30:00+11:00", 18, "2026-12-18"},
		{"2026-12-17T00:10:00+11:00", 18, "2026-12-17"},
		{"2026-12-31T19:00:00+11:00", 18, "2027-01-01"},
		{"2026-12-17T16:00:00+11:00", 15, "2026-12-18"},
		{"2026-12-17T23:00:00+11:00", 24, "2026-12-17"}, // 24: always today
		{"2026-12-17T07:00:00Z", 18, "2026-12-18"},      // 18:00 in Sydney
	} {
		now, _ := time.Parse(time.RFC3339, c.now)
		got := CoversDay(now, syd, c.cutoff)
		if got.Format("2006-01-02") != c.want || got.Hour() != 0 || got.Location() != syd {
			t.Errorf("%s cutoff %d: %s", c.now, c.cutoff, got)
		}
	}
}

// The writer's and voice's own settings round-trip through the file.
func TestConfigSettings(t *testing.T) {
	in := `enabled: true
cutoff_hour: 17
sections:
  - {id: weather, kind: weather, enabled: true, place: Newcastle}
writer:
  kind: ai
  model: llama3.2
  endpoint: http://localhost:11434
voice:
  id: amy
  engine: piper
`
	var c Config
	if err := yaml.Unmarshal([]byte(in), &c); err != nil {
		t.Fatal(err)
	}
	var ai struct {
		Model    string `yaml:"model"`
		Endpoint string `yaml:"endpoint"`
	}
	if err := c.Writer.Settings.Decode(&ai); err != nil || c.Writer.Kind != "ai" || ai.Model != "llama3.2" || c.Voice.ID != "amy" ||
		c.Voice.Settings["engine"] != "piper" || c.Cutoff() != 17 {
		t.Fatalf("%+v %+v %v", c, ai, err)
	}
	ai.Model = "qwen2.5"
	c.Writer.Settings.Encode(ai)
	b, _ := yaml.Marshal(&c)
	if !strings.Contains(string(b), "model: qwen2.5") || !strings.Contains(string(b), "kind: ai") {
		t.Fatal(string(b))
	}
	if c.NewID("weather") != "weather-2" || c.NewID("news") != "news" {
		t.Fatal(c.NewID("weather"))
	}
}
