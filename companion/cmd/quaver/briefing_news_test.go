// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"strings"
	"testing"

	"quaver/internal/briefing"
)

// BSA-T06: news-all-new is off by default; set turns it on and off, and
// list says which.
func TestBriefingNewsAllNew(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	runBriefing(t, "enable")
	if c, _ := briefing.Load(); c.NewsAllNew || !strings.Contains(runBriefing(t, "list"), "News: the stories you tend to listen to") {
		t.Fatal("on by default")
	}
	runBriefing(t, "set", "news-all-new", "on")
	if c, _ := briefing.Load(); !c.NewsAllNew || !strings.Contains(runBriefing(t, "list"), "News: all new stories, from every feed") {
		t.Fatal("not on")
	}
	runBriefing(t, "set", "news_all_new", "off")
	if c, _ := briefing.Load(); c.NewsAllNew {
		t.Fatal("not off")
	}
	if err := briefingCmd(&bytes.Buffer{}, []string{"set", "news-all-new", "sometimes"}); err == nil {
		t.Fatal("sometimes was taken")
	}
	if err := briefingCmd(&bytes.Buffer{}, []string{"add", "news", "--id", "news-all-new"}); err == nil || !strings.Contains(err.Error(), "can't be a section's id") {
		t.Fatalf("a section took the setting's name: %v", err)
	}
	if !strings.Contains(briefingUsage, "set news-all-new on|off") {
		t.Error("not in the help")
	}
}
