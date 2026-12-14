// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/firmware"
	"quaver/internal/firmware/fakefeed"
)

// B1-T22: Home says when a newer quaver is available.
func TestHomeUpdateNotice(t *testing.T) {
	fx := newFixture(t)
	f := fakefeed.New(t, "v0.2.1")
	f.Delay = 300 * time.Millisecond
	fx.env.SelfCheck = &firmware.SelfCheck{HTTP: http.DefaultClient, Feed: f.URL(), Channel: config.ChannelBeta,
		Current: "0.2.0-beta.7", Formula: "quaver-beta", Cache: filepath.Join(t.TempDir(), "update-check.json"), Now: time.Now}
	const want = "quaver 0.2.1 is available: brew upgrade quaver-beta"

	m := New(fx.env)
	start := time.Now()
	cmd := m.Init()
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("Init waited %v for the feed", time.Since(start))
	}
	if strings.Contains(m.View(), "is available") {
		t.Fatal("shown before the answer")
	}
	drive(t, m, cmd)
	if !strings.Contains(m.View(), want) {
		t.Fatalf("Home:\n%s", m.View())
	}
	// the next start shows the cached answer at once, without asking
	m2 := New(fx.env)
	if cmd := m2.Init(); !strings.Contains(m2.View(), want) {
		t.Fatalf("cached: %s", m2.View())
	} else {
		drive(t, m2, cmd)
	}
	if checks, _ := f.Counts(); checks != 1 {
		t.Fatalf("%d checks", checks)
	}
}

// Up to date or offline: nothing on Home.
func TestHomeNoUpdateNotice(t *testing.T) {
	for _, tag := range []string{"v0.2.0", ""} {
		fx := newFixture(t)
		f := fakefeed.New(t, "v0.2.0")
		if tag == "" {
			f.Close()
		}
		fx.env.SelfCheck = &firmware.SelfCheck{HTTP: http.DefaultClient, Feed: f.URL(), Channel: config.ChannelStable,
			Current: "0.2.0", Formula: "quaver", Cache: filepath.Join(t.TempDir(), "update-check.json"), Now: time.Now}
		m := New(fx.env)
		drive(t, m, m.Init())
		if strings.Contains(m.View(), "available") {
			t.Fatalf("%q: %s", tag, m.View())
		}
	}
}
