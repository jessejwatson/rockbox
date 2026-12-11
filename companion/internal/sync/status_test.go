// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time      { return c.t }
func (c *fakeClock) add(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *fakeClock               { return &fakeClock{time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)} }
func countWrites(w *statusWriter) *int {
	n := 0
	w.write = func(string, []byte) error { n++; return nil }
	return &n
}
func statusAt(t *testing.T, id string) *Status {
	t.Helper()
	st, err := ReadStatus(id)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestStatusWriterThrottles(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	clk := newClock()
	w := newStatusWriter("dev", "/card", clk.now)
	n := countWrites(w)
	var timers []func()
	w.after = func(_ time.Duration, f func()) { timers = append(timers, f) }
	w.event(Event{Phase: "download", Done: 1}) // first event of a phase: written
	for i := 2; i < 10; i++ {
		clk.add(10 * time.Millisecond)
		w.event(Event{Phase: "download", Done: i})
	}
	if *n != 1 || len(timers) != 1 {
		t.Fatalf("%d writes and %d trailing writes within %v, want 1 and 1", *n, len(timers), StatusEvery)
	}
	clk.add(StatusEvery)
	timers[0]() // the trailing write publishes the latest event
	if *n != 2 || w.st.Event.Done != 9 {
		t.Fatalf("trailing write: %d writes, event %+v", *n, w.st.Event)
	}
	clk.add(StatusEvery)
	w.event(Event{Phase: "download", Done: 10}) // the window has passed: written now
	if *n != 3 {
		t.Fatalf("no write after %v: %d", StatusEvery, *n)
	}
	w.event(Event{Phase: "art"}) // a new phase is always written
	if *n != 4 {
		t.Fatalf("phase change not written: %d", *n)
	}
	if w.st.Event.Phase != "art" {
		t.Fatalf("latest event not kept: %+v", w.st.Event)
	}
}

func TestStatusWriterFinish(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	clk := newClock()
	w := newStatusWriter("dev1", "/card", clk.now)
	w.start()
	st := statusAt(t, "dev1")
	if st == nil || st.Finished || st.PID != os.Getpid() || st.Mount != "/card" || !st.Live(clk.now()) {
		t.Fatalf("start: %+v", st)
	}
	w.event(Event{Phase: "download", Done: 3, Total: 5})
	w.finish(&Result{Added: 5}, nil)
	w.finish(nil, errors.New("later")) // ignored
	w.event(Event{Phase: "lyrics"})    // ignored
	st = statusAt(t, "dev1")
	if !st.Finished || st.Result == nil || st.Result.Added != 5 || st.Err != "" || st.Event.Phase != "download" || st.Live(clk.now()) {
		t.Fatalf("finish: %+v", st)
	}
	w2 := newStatusWriter("dev2", "/card", clk.now)
	w2.start()
	w2.finish(nil, errors.New("server down"))
	if st := statusAt(t, "dev2"); !st.Finished || st.Err != "server down" || st.Result != nil {
		t.Fatalf("finish with error: %+v", st)
	}
}

func TestReadStatusMissingAndCorrupt(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	if st, err := ReadStatus("nope"); st != nil || err != nil {
		t.Fatalf("missing: %+v %v", st, err)
	}
	os.WriteFile(StatusPath("bad"), []byte("{not json"), 0o644)
	if st, err := ReadStatus("bad"); st != nil || err == nil {
		t.Fatalf("corrupt: %+v %v", st, err)
	}
	if filepath.Dir(StatusPath("x/../y")) != os.Getenv("QUAVER_LOG_DIR") {
		t.Fatal("device id escapes the log dir:", StatusPath("x/../y"))
	}
}

func TestStatusLive(t *testing.T) {
	now := time.Now()
	host, _ := os.Hostname()
	cases := []struct {
		name string
		st   *Status
		want bool
	}{
		{"nil", nil, false},
		{"finished", &Status{Host: host, PID: os.Getpid(), Finished: true}, false},
		{"this host, alive", &Status{Host: host, PID: os.Getpid(), Updated: now.Add(-time.Hour)}, true},
		{"this host, dead pid", &Status{Host: host, PID: 1 << 22, Updated: now}, false},
		{"other host, fresh", &Status{Host: "elsewhere", PID: 1, Updated: now.Add(-time.Second)}, true},
		{"other host, stale", &Status{Host: "elsewhere", PID: 1, Updated: now.Add(-StatusStale - time.Second)}, false},
	}
	for _, c := range cases {
		if got := c.st.Live(now); got != c.want {
			t.Errorf("%s: Live = %v, want %v", c.name, got, c.want)
		}
	}
}

// A real sync publishes live progress while downloading, then its result.
func TestSyncPublishesStatus(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	var mid *Status
	e.srv.OnFile = func(string) bool {
		if mid == nil {
			mid, _ = ReadStatus(e.dev.ID)
		}
		return true
	}
	r := e.mustSync()
	if mid == nil || !mid.Live(time.Now()) || mid.Mount != e.card {
		t.Fatalf("no live status during the sync: %+v", mid)
	}
	st := statusAt(t, e.dev.ID)
	if !st.Finished || st.Result == nil || st.Result.Added != r.Added || st.Err != "" {
		t.Fatalf("final status: %+v", st)
	}
	// a dry run publishes nothing
	os.Remove(StatusPath(e.dev.ID))
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), true)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if st := statusAt(t, e.dev.ID); st != nil {
		t.Fatalf("dry run wrote a status: %+v", st)
	}
}
