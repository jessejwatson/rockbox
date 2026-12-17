// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/usbstatus"
)

func TestBriefingScheduleCmd(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	old := agentRunning
	agentRunning = func() bool { return false }
	defer func() { agentRunning = old }()
	if out := runBriefing(t, "schedule"); !strings.Contains(out, "Scheduled briefing: off (the Daily Briefing is off)") {
		t.Fatal(out)
	}
	runBriefing(t, "enable")
	out := runBriefing(t, "schedule", "5:30", "--days", "mon-fri")
	for _, want := range []string{"made at 05:30 on mon, tue, wed, thu, fri", "Scheduled briefing: 05:30 on mon, tue, wed, thu, fri; next ", "the agent makes it, and it isn't running"} {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(want)) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	c, _ := briefing.Load()
	if s, _ := c.ScheduleOf(); s.At != "05:30" || len(s.Days) != 5 {
		t.Fatal(s)
	}
	var buf bytes.Buffer
	for _, bad := range [][]string{{"schedule", "25:00"}, {"schedule", "05:30", "--days", "someday"}, {"schedule", "05:30", "extra"}} {
		if err := briefingCmd(&buf, bad); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
	runBriefing(t, "schedule", "off")
	if c, _ := briefing.Load(); c.Schedule != nil {
		t.Fatal(c.Schedule)
	}
	if out := runBriefing(t, "help"); !strings.Contains(out, "quaver briefing schedule") {
		t.Fatal(out)
	}
}

// Every status block says when the next scheduled briefing is, for the
// player's Battery Care (DB-T09).
func TestBriefingOnCard(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	defer func() { usbstatus.NextBriefing = nil }()
	block := func() time.Duration {
		t.Helper()
		briefingOnCard() // as a new program: nothing remembered
		m := t.TempDir()
		p := usbstatus.Path(m)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, usbstatus.FileSize), 0o644); err != nil {
			t.Fatal(err)
		}
		usbstatus.Open(m).Finish(usbstatus.Block{State: usbstatus.Done})
		b, _, _, err := usbstatus.Read(p)
		if err != nil {
			t.Fatal(err)
		}
		return b.Next
	}
	if d := block(); d != usbstatus.NoNext {
		t.Fatal("no schedule:", d)
	}
	runBriefing(t, "enable")
	runBriefing(t, "schedule", "5:30")
	want := time.Until(briefingScheduler(nil).Next())
	if d := block(); d <= 0 || d > 25*time.Hour || (d-want).Abs() > 5*time.Second {
		t.Fatalf("scheduled: %v, want about %v", d, want)
	}
	runBriefing(t, "schedule", "off")
	if d := block(); d != usbstatus.NoNext {
		t.Fatal("turned off:", d)
	}
}
