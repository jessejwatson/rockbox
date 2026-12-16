// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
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

	// prepared ahead of time (DB-T07) and delivered at a sync: picked once
	// it's on the card, with Up next in its notes, once
	dir, _ := e.prepare(time.Date(2026, 12, 18, 0, 0, 0, 0, e2eZone), "Prepared ahead.")
	e.ready = func(string) (string, bool) { return dir, true }
	os.Remove(e.card + "/" + after.File)
	e.sync(time.Date(2026, 12, 18, 6, 30, 0, 0, e2eZone))
	st := e.state().Briefing
	if st == nil || st.Covers != "2026-12-18" || len(e.engine.Said) != 0 {
		t.Fatalf("not the prepared one: %+v\n%s", st, e.logs)
	}
	if !e.exists(after.File) || strings.Count(e.read(st.Notes), "Up next: ") != 1 {
		t.Fatalf("no pick for the prepared briefing: %q\n%s", e.read(st.Notes), e.logs)
	}
	if err := DeliverBriefing(context.Background(), e.card, dir, e.cfg, nil); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(e.read(st.Notes), "Up next: "); n != 1 {
		t.Fatalf("Up next %d times", n)
	}
	e.ready = nil

	e.cfg.Enabled = false
	e.sync(time.Date(2026, 12, 19, 6, 30, 0, 0, e2eZone))
	if _, err := os.Stat(e.card + "/" + after.File); !os.IsNotExist(err) {
		t.Errorf("the list is still there: %v", err)
	}
}
