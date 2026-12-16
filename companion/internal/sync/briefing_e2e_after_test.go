// SPDX-License-Identifier: GPL-2.0-or-later

// DB-T05 (#128): untag when what plays after the briefing is on quaver-beta.
//go:build briefing_after

package sync

import (
	"os"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing/after"
)

// What plays after the briefing: /.quaver/briefing-next.m3u8 lists only
// files on the card, and the notes say what's up next. Turned off, the
// list goes.
func TestBriefingEndToEndAfter(t *testing.T) {
	e := newE2E(t)
	if err := e.cfg.After.Encode(after.Settings{Mode: after.ModeMusic, Pick: "rules", Length: "2 albums"}); err != nil {
		t.Fatal(err)
	}
	e.sync(time.Date(2026, 12, 17, 6, 30, 0, 0, e2eZone))
	list := e.read(after.File)
	var n int
	for l := range strings.Lines(list) {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		n++
		if !strings.HasPrefix(l, "/") || !e.exists(strings.TrimPrefix(l, "/")) {
			t.Errorf("%q isn't on the card", l)
		}
		if strings.Contains(l, "Daily Briefing") {
			t.Errorf("the briefing plays after itself: %q", l)
		}
	}
	if n == 0 || !strings.HasPrefix(list, "#QUAVER-KIND:music\n") {
		t.Fatalf("%q\n%s", list, e.logs)
	}
	if notes := e.read(e.state().Briefing.Notes); !strings.Contains(notes, "Up next: ") {
		t.Errorf("notes:\n%s", notes)
	}

	e.cfg.Enabled = false
	e.sync(time.Date(2026, 12, 18, 6, 30, 0, 0, e2eZone))
	if _, err := os.Stat(e.card + "/" + after.File); !os.IsNotExist(err) {
		t.Errorf("the list is still there: %v", err)
	}
}
