// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestStatusRecentRing(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	clk := newClock()
	w := newStatusWriter("dev", "/card", clk.now)
	countWrites(w)
	w.after = func(time.Duration, func()) {}
	w.event(Event{Phase: "plan"}) // no file: not an item
	for i := 1; i <= RecentItems+7; i++ {
		e := Event{Phase: "download", File: fmt.Sprintf("f%d", i), Done: i}
		if i == RecentItems+5 {
			e.Err = "boom"
		}
		w.event(e)
	}
	st := w.snapshot()
	if len(st.Recent) != RecentItems || st.Recent[0].File != "f8" || st.Recent[RecentItems-1].File != fmt.Sprintf("f%d", RecentItems+7) {
		t.Fatalf("ring: %d items, first %+v", len(st.Recent), st.Recent[0])
	}
	if st.Recent[RecentItems-3].Err != "boom" {
		t.Fatalf("failure not kept: %+v", st.Recent[RecentItems-3])
	}
	st.Recent[0].File = "changed" // a snapshot is a copy
	if w.snapshot().Recent[0].File != "f8" {
		t.Fatal("snapshot shares the ring")
	}
}

// However big the plan and however long the paths, the status stays small.
func TestStatusSizeBound(t *testing.T) {
	long := strings.Repeat("x", MaxPath)
	p := &Plan{Wanted: map[string]*Item{}, Reasons: map[string]int{ReasonNew: 5000, ReasonPath: 5000}}
	for i := 0; i < 5000; i++ {
		it := &Item{Path: long, Source: "library", EstSize: 1 << 20}
		p.Wanted[fmt.Sprint(i)] = it
		p.Add = append(p.Add, it)
		p.Replace = append(p.Replace, it)
		p.Remove = append(p.Remove, fmt.Sprint("r", i))
	}
	in := p.Info(func(string) string { return long }, &Result{})
	st := Status{DeviceID: "d", Mount: "/Volumes/" + long, Stage: StageRunning, Plan: &in,
		Event: Event{Phase: "download", File: long, Err: long}, Result: &Result{}, Err: long}
	for i := 0; i < RecentItems; i++ {
		st.Recent = append(st.Recent, Activity{Phase: "download", File: long, Err: strings.Repeat("e", 300)})
	}
	b, _ := json.Marshal(st)
	if len(b) > 32<<10 {
		t.Fatalf("status is %d bytes for a plan of %d songs", len(b), len(p.Wanted))
	}
	if len(in.AddPaths) != PlanItems || len(in.RemovePaths) != PlanItems || in.Add != 5000 {
		t.Fatalf("plan not capped: %d %d %d", len(in.AddPaths), len(in.RemovePaths), in.Add)
	}
	t.Logf("worst case: %d bytes", len(b))
}

// The published plan reads the same as Plan.Summary, and a real sync goes
// preparing -> planned -> running -> done.
func TestSyncPublishesPlanAndStages(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if st, _ := s.Status(); st.Stage != StagePreparing {
		t.Fatalf("after Open: %q", st.Stage)
	}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := statusAt(t, e.dev.ID)
	if st.Stage != StagePlanned || st.Plan == nil || st.Plan.Summary() != s.Plan.Summary() || st.Plan.Sources["library"] == 0 || len(st.Plan.AddPaths) != len(s.Plan.Add) {
		t.Fatalf("planned: %+v\n%s\nvs\n%s", st.Plan, st.Plan.Summary(), s.Plan.Summary())
	}
	var running *Status
	e.srv.OnFile = func(id string) bool {
		if running == nil {
			running, _ = ReadStatus(e.dev.ID)
		}
		return id != "s2" // one failure
	}
	r, _ := s.Execute(context.Background())
	if running == nil || running.Stage != StageRunning || running.Running.IsZero() {
		t.Fatalf("running: %+v", running)
	}
	st = statusAt(t, e.dev.ID)
	failed := 0
	for _, a := range st.Recent {
		if a.Err != "" {
			failed++
		}
	}
	if st.Stage != StageDone || r.Failed != 1 || failed != 1 || len(st.Recent) != len(s.Plan.Add) {
		t.Fatalf("done: stage %q failed %d/%d recent %+v", st.Stage, r.Failed, failed, st.Recent)
	}
}

// A paused stage and its note are published, and resuming keeps the run's start.
func TestPublishStagePaused(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.PublishStage(StageRunning, "")
	started := statusAt(t, e.dev.ID).Running
	s.PublishStage(StagePaused, "firmware update")
	if st := statusAt(t, e.dev.ID); st.Stage != StagePaused || st.Note != "firmware update" {
		t.Fatalf("paused: %q %q", st.Stage, st.Note)
	}
	s.PublishStage(StageRunning, "")
	if st := statusAt(t, e.dev.ID); st.Stage != StageRunning || st.Note != "" || !st.Running.Equal(started) {
		t.Fatalf("resumed: %+v", st)
	}
}

// B1-T08 pauses with Event{Phase: "paused", File: why}: the stage and note
// are published at once, the progress is kept, and the next event resumes.
func TestStatusPausedEvent(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	clk := newClock()
	w := newStatusWriter("dev", "/card", clk.now)
	n := countWrites(w)
	w.after = func(time.Duration, func()) {}
	w.stage(StageRunning, "", nil)
	w.event(Event{Phase: "download", File: "a", Done: 1, Total: 3})
	before := *n
	w.event(Event{Phase: PhasePaused, File: "firmware update"}) // within StatusEvery: still written
	st := w.snapshot()
	if *n != before+1 || st.Stage != StagePaused || st.Note != "firmware update" || st.Event.Done != 1 || len(st.Recent) != 1 {
		t.Fatalf("paused: writes %d->%d %+v", before, *n, st)
	}
	w.event(Event{Phase: PhasePaused, File: "firmware update"}) // still paused
	w.event(Event{Phase: "download", File: "b", Done: 2, Total: 3})
	st = w.snapshot()
	if st.Stage != StageRunning || st.Note != "" || st.Event.Done != 2 || *n != before+3 {
		t.Fatalf("resumed: writes %d %+v", *n, st)
	}
	// a pause while preparing goes back to preparing
	w2 := newStatusWriter("dev2", "/card", clk.now)
	countWrites(w2)
	w2.event(Event{Phase: "upload"})
	w2.event(Event{Phase: PhasePaused, File: "firmware update"})
	w2.event(Event{Phase: "plan"})
	if st := w2.snapshot(); st.Stage != StagePreparing || st.Event.Phase != "plan" {
		t.Fatalf("resumed while preparing: %+v", st)
	}
}

// B1-T08 calls PublishStage(StagePaused) as well as sending the pause
// event, in either order: then in-flight download events don't unpause the
// status (the installer waits for StagePaused); PublishStage(StageRunning) does.
func TestPublishStagePauseIsSticky(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	for _, eventFirst := range []bool{true, false} {
		clk := newClock()
		w := newStatusWriter("dev", "/card", clk.now)
		countWrites(w)
		w.after = func(time.Duration, func()) {}
		w.stage(StageRunning, "", nil)
		w.event(Event{Phase: "download", File: "a", Done: 1})
		pause := Event{Phase: PhasePaused, File: "firmware update"}
		if eventFirst {
			w.event(pause)
			w.stage(StagePaused, "firmware update", nil)
		} else {
			w.stage(StagePaused, "firmware update", nil)
			w.event(pause)
		}
		w.event(Event{Phase: "download", File: "b", Done: 2}) // finished while pausing
		if st := w.snapshot(); st.Stage != StagePaused || st.Note != "firmware update" || st.Event.Done != 2 {
			t.Fatalf("eventFirst=%v: unpaused by an in-flight download: %+v", eventFirst, st)
		}
		w.stage(StageRunning, "", nil)
		if st := w.snapshot(); st.Stage != StageRunning || st.Note != "" {
			t.Fatalf("eventFirst=%v: not resumed: %+v", eventFirst, st)
		}
	}
}
