// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"quaver/internal/briefing/learn"
)

// BSA-T05: a learner registered with learn.Register runs once in each
// sync, with the card's briefing log and preferences; what it learns is
// saved to the card, and the log is emptied after.
func TestSyncRunsLearnersOncePerSync(t *testing.T) {
	e := newEnv(t)
	logPath := filepath.Join(e.card, learn.LogPath)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(logPath, []byte(learn.LogHeader+"\nweather\tsunny\n"), 0o644)
	calls, skipped := 0, -1
	learn.Register("sync-test", func(l *learn.Log, p *learn.Preferences, now time.Time) error {
		calls++
		skipped = l.Skipped
		p.News.Bump("science", 1, "test", now)
		return nil
	})
	t.Cleanup(func() { learn.Register("sync-test", nil) })

	e.mustSync()
	if calls != 1 || skipped != 1 {
		t.Fatalf("learner ran %d times, saw %d skipped lines; want once, 1", calls, skipped)
	}
	if b, _ := os.ReadFile(logPath); string(b) != learn.LogHeader+"\n" {
		t.Errorf("the log after the sync: %q", b)
	}
	p, _, err := learn.Load(e.card)
	if err != nil || p.News["science"] == nil {
		t.Fatalf("not saved: %+v %v", p, err)
	}
	e.mustSync()
	if calls != 2 {
		t.Errorf("learner ran %d times in two syncs", calls)
	}

	// a resumed sync runs makeBriefing again: learned only once
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.learnBriefing()
	s.learnBriefing()
	if calls != 3 {
		t.Errorf("learner ran %d times in one session's two calls", calls-2)
	}
}

func TestDryRunLearnsNothing(t *testing.T) {
	e := newEnv(t)
	logPath := filepath.Join(e.card, learn.LogPath)
	os.MkdirAll(filepath.Dir(logPath), 0o755)
	body := learn.LogHeader + "\nweather\tsunny\n"
	os.WriteFile(logPath, []byte(body), 0o644)
	calls := 0
	learn.Register("sync-test", func(*learn.Log, *learn.Preferences, time.Time) error { calls++; return nil })
	t.Cleanup(func() { learn.Register("sync-test", nil) })

	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.learnBriefing()
	if calls != 0 {
		t.Error("a dry run learned")
	}
	if b, _ := os.ReadFile(logPath); string(b) != body {
		t.Error("a dry run emptied the log")
	}
}
