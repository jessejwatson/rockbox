// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing/voice"
	"quaver/internal/usbstatus"
)

// The tests' timings.json (and status files) go in a folder of their own,
// not this computer's log folder, and so does what they'd keep in its
// config folder (BSA-T07's comfort copy, from a sync that learns).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "quaver-sync-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("QUAVER_LOG_DIR", dir)
	os.Setenv("QUAVER_CONFIG_DIR", filepath.Join(dir, "config"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// syncClock is a fake clock (podcastcache_test's) at the morning of a sync.
func syncClock() *clock { return &clock{t: time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)} }

// The estimate is the median of the recent runs that match: the writing
// stage the writer's, the voice and encoding the engine's; defaults
// before any.
func TestBriefingEstimate(t *testing.T) {
	stage := func(st []briefStage, name string) float64 {
		for _, s := range st {
			if s.name == name {
				return s.est
			}
		}
		return -1
	}
	var none Timings
	st := none.BriefingEstimate("ai", voice.Kokoro, false)
	if len(st) != len(briefStagesMade) || stage(st, BriefStageWriting) != 90 || stage(st, BriefStageVoice) != 120 {
		t.Fatalf("defaults: %+v", st)
	}
	if st := none.BriefingEstimate("template", voice.Piper, false); stage(st, BriefStageWriting) != 1 || stage(st, BriefStageVoice) != 30 {
		t.Fatalf("defaults: %+v", st)
	}
	// prepared ahead of time: only copied, and what plays after
	if st := none.BriefingEstimate("ai", voice.Kokoro, true); len(st) != 2 || stage(st, BriefStageVoice) != -1 || stagesTotal(st) > 10 {
		t.Fatalf("ready: %+v", st)
	}

	tm := Timings{Briefings: []BriefingRun{
		{Writer: "ai", Engine: voice.Kokoro, Stages: map[string]float64{"writing": 40, "voice": 200, "sources": 2}},
		{Writer: "ai", Engine: voice.Kokoro, Stages: map[string]float64{"writing": 60, "voice": 300, "sources": 4}},
		{Writer: "ai", Engine: voice.Kokoro, Stages: map[string]float64{"writing": 50, "voice": 250, "sources": 3}},
		{Writer: "template", Engine: voice.Piper, Stages: map[string]float64{"writing": 0.5, "voice": 20, "sources": 9}},
	}}
	st = tm.BriefingEstimate("ai", voice.Kokoro, false)
	if stage(st, BriefStageWriting) != 50 || stage(st, BriefStageVoice) != 250 || stage(st, BriefStageSources) != 3.5 {
		t.Fatalf("%+v", st)
	}
	st = tm.BriefingEstimate("template", voice.Piper, false)
	if stage(st, BriefStageWriting) != 0.5 || stage(st, BriefStageVoice) != 20 || stage(st, BriefStageEncode) != 10 {
		t.Fatalf("%+v", st)
	}
	if r := (Timings{DownloadRates: []float64{1, 2, 100, 4, 5, 6}}).DownloadRate(); r != 5 {
		t.Fatal(r) // the last 5's median
	}
}

// The tracker moves on a fake clock: through each stage by its steps and
// the time against its estimate, never back, never to 100% before end.
func TestBriefingTracker(t *testing.T) {
	c := syncClock()
	var events []Event
	stages := []briefStage{{BriefStageSources, 10}, {BriefStageWriting, 40}, {BriefStageVoice, 40}, {BriefStageCopy, 10}}
	tr := newBriefingTracker(stages, c.Now, func(e Event) { events = append(events, e) })
	last := -1
	check := func(want string) Event {
		t.Helper()
		tr.publish()
		e := events[len(events)-1]
		if e.Percent < last || e.Percent >= 10000 {
			t.Fatalf("%d after %d: %+v", e.Percent, last, e)
		}
		if want != "" && e.File != want {
			t.Fatalf("%q, want %q", e.File, want)
		}
		last = e.Percent
		return e
	}
	tr.stage(BriefStageSources, 0, 2)
	check("gathering 1 of 2")
	c.add(2 * time.Second)
	tr.stage(BriefStageSources, 1, 2)
	if e := check("gathering 2 of 2"); e.Percent != 500 {
		t.Fatal(e.Percent) // 1 of 2 of the first tenth
	}
	tr.stage(BriefStageWriting, 0, 0)
	if e := check("writing…"); e.Percent != 1000 {
		t.Fatal(e.Percent) // the sources' share
	}
	// one AI call: by time, 90% of its share at the estimate
	c.add(20 * time.Second)
	if e := check("writing…"); e.Percent != 1000+2000 {
		t.Fatal(e.Percent)
	}
	c.add(16 * time.Second)
	if e := check("writing…"); e.Percent != 1000+3600 {
		t.Fatal(e.Percent)
	}
	// it takes far longer than expected: still moving, never its end
	prev := last
	for range 10 {
		c.add(30 * time.Second)
		check("writing…")
	}
	if last <= prev || last >= 1000+4000 {
		t.Fatal(last)
	}
	// the voice, section by section
	tr.stage(BriefStageVoice, 0, 4)
	if e := check("voice 1 of 4"); e.Percent != 5000 {
		t.Fatal(e.Percent)
	}
	c.add(5 * time.Second)
	if e := check("voice 1 of 4"); e.Percent != 5000+500 {
		t.Fatal(e.Percent) // half a section's time
	}
	tr.stage(BriefStageVoice, 1, 4)
	if e := check("voice 2 of 4"); e.Percent != 6000 {
		t.Fatal(e.Percent)
	}
	tr.stage(BriefStageWriting, 0, 0) // a stage gone by: only said
	check("voice 2 of 4")
	tr.stage(BriefStageCopy, 0, 0)
	if e := check("copying to the player…"); e.Percent != 9000 {
		t.Fatal(e.Percent)
	}
	c.add(time.Hour)
	if e := check(""); e.Percent != 9900 {
		t.Fatal(e.Percent) // the cap
	}
	took := tr.end(true)
	if e := events[len(events)-1]; e.Percent != 10000 {
		t.Fatal(e)
	}
	if took[BriefStageSources] != 2 || took[BriefStageWriting] != 336 || took[BriefStageVoice] != 5 || took[BriefStageCopy] != 3600 {
		t.Fatalf("%v", took)
	}
}

func TestFill(t *testing.T) {
	prev := -1.0
	for x := 0.0; x < 20; x += 0.05 {
		f := fill(x*10, 10)
		if f < prev || f >= 0.99 {
			t.Fatalf("fill(%v) = %v after %v", x, f, prev)
		}
		prev = f
	}
	if f := fill(5, 10); math.Abs(f-0.5) > 1e-9 {
		t.Fatal(f)
	}
}

// The whole sync's percent: the downloads and the briefing share it by
// their estimates; it never goes back and is 100% only at the end.
func TestOverallPercent(t *testing.T) {
	c := syncClock()
	w := newStatusWriter("dev", t.TempDir(), c.Now)
	w.after = func(time.Duration, func()) {}
	w.start()
	in := PlanInfo{Add: 10, AddBytes: 1000}
	w.stage(StagePlanned, "", &in)
	// downloads 60 s, briefing 120 s (two-thirds), the rest 7.2 s
	w.setEstimate(&Estimate{Download: 60, Briefing: 120})
	w.stage(StageRunning, "", nil)
	total := 60 + 120 + 7.2
	want := func(p int, f float64) {
		t.Helper()
		if math.Abs(float64(p)-f*10000) > 2 {
			t.Fatalf("%d, want %.0f", p, f*10000)
		}
	}
	last := 0
	ev := func(e Event) int {
		t.Helper()
		c.add(time.Second) // past StatusEvery: written each time
		p := w.event(e)
		if p < last || p >= 10000 {
			t.Fatalf("%+v: %d after %d", e, p, last)
		}
		if st := w.snapshot(); st.Percent != p {
			t.Fatal(st.Percent, p)
		}
		last = p
		return p
	}
	want(ev(Event{Phase: "download", Done: 5, Total: 10, Bytes: 500, TotalBytes: 1000}), 30/total)
	want(ev(Event{Phase: "download", Done: 10, Total: 10, Bytes: 1000, TotalBytes: 1000}), 60/total)
	want(ev(Event{Phase: "art", Done: 1, Total: 2}), (60+1.8)/total)
	want(ev(Event{Phase: PhaseBriefing, File: "writing…"}), (60+3.6)/total)
	want(ev(Event{Phase: PhaseBriefing, File: "voice 1 of 4", Percent: 5000}), (60+3.6+60)/total)
	// the player's block: the stage under the heading, no song title
	b := usbBlock(&w.st, w.dl)
	if b.Message != "Making your Daily Briefing: voice 1 of 4" || b.Title != "" || int(b.Percent) != last {
		t.Fatalf("%+v", b)
	}
	if line := w.st.ProgressLine(); !strings.HasSuffix(line, fmt.Sprintf("(%d%%)", last/100)) {
		t.Fatal(line)
	}
	want(ev(Event{Phase: PhaseBriefing, File: "done", Percent: 10000}), (60+3.6+120)/total)
	ev(Event{Phase: "lyrics", Done: 1, Total: 1})
	ev(Event{Phase: "playlists"})
	if p := ev(Event{Phase: "done"}); p != RunningMax {
		t.Fatal(p)
	}
	// a removal of the next step's (a resume) doesn't take it back
	ev(Event{Phase: "remove", Done: 1, Total: 1})
	w.finish(&Result{}, nil)
	if st := w.snapshot(); st.Percent != 10000 {
		t.Fatal(st.Percent)
	}
	st := w.snapshot()
	if b := usbFinal(&st, w.dl, nil); b.Percent != 10000 {
		t.Fatal(b.Percent)
	}
}

// A sync with a briefing, on a fake clock that moves with every look at
// it: the percent the player shows only goes up, moves through the
// briefing with its stage under the heading, and is 100% only at the end.
// The briefing's stages are recorded for the next sync's estimate. -v
// prints the trace.
func TestSyncBriefingProgress(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	b := newBriefingEnv(t)
	usb := usbCard(t, b.env, time.Millisecond)
	c := syncClock()
	d := b.deps()
	d.Now = func() time.Time { c.add(200 * time.Millisecond); return c.Now() }
	d.Briefing = b.cfg
	d.BriefingVoices = func() []voice.Engine { return []voice.Engine{b.engine, b.fb} }
	d.Progress = func(e Event) { b.events = append(b.events, e) }
	s, err := Open(context.Background(), b.card, b.srv.Client(), d, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	if err != nil {
		t.Fatal(err)
	}
	blocks, _ := usb.all()
	last, briefing, stages := 0, 0, map[string]bool{}
	for i, blk := range blocks {
		t.Logf("%5.1f%%  %-8v %s", float64(blk.Percent)/100, blk.State, blk.Message)
		if blk.State != usbstatus.Syncing && blk.State != usbstatus.Done {
			continue
		}
		if int(blk.Percent) < last {
			t.Fatalf("block %d: %d after %d", i, blk.Percent, last)
		}
		if blk.Percent == 10000 && (blk.State != usbstatus.Done || i != len(blocks)-1) {
			t.Fatalf("block %d: 100%% before the end: %+v", i, blk)
		}
		last = int(blk.Percent)
		if strings.HasPrefix(blk.Message, BriefingMaking) {
			briefing++
			if blk.Title != "" {
				t.Fatalf("%+v", blk)
			}
			stages[strings.TrimPrefix(blk.Message, BriefingMaking+": ")] = true
		}
	}
	if last != 10000 || briefing == 0 {
		t.Fatalf("last %d, %d briefing blocks: %v", last, briefing, stages)
	}
	// every stage said (the blocks are written at most every
	// usbstatus.Every, so some may be skipped; the events are all there)
	said := map[string]bool{}
	for _, e := range b.events {
		if e.Phase == PhaseBriefing {
			said[strings.Fields(e.File + " x")[0]] = true
		}
	}
	for _, w := range []string{"gathering", "writing…", "choosing", "voice", "encoding…", "copying"} {
		if !said[w] {
			t.Fatalf("%q not said: %v", w, said)
		}
	}
	// the CLI's percent with each event: the same, going up
	lastOverall := 0
	for _, e := range b.events {
		if e.Overall < lastOverall || e.Overall >= 10000 {
			t.Fatalf("%+v after %d", e, lastOverall)
		}
		lastOverall = e.Overall
	}
	tm := LoadTimings()
	if len(tm.Briefings) != 1 || tm.Briefings[0].Writer != "template" || tm.Briefings[0].Engine != voice.Kokoro ||
		tm.Briefings[0].Stages[BriefStageVoice] <= 0 || tm.Briefings[0].Stages[BriefStageWriting] <= 0 {
		t.Fatalf("%+v", tm)
	}
}

// Sleep & Focus Sounds (SFS-T02), after the briefing, have their share:
// the percent moves through them, not after.
func TestOverallPercentSounds(t *testing.T) {
	st := &Status{Stage: StageRunning, Estimate: &Estimate{Download: 10, Briefing: 10, Sounds: 20}}
	at := func(e Event) int { st.Event = e; return overallPercent(st, Event{Bytes: 1, TotalBytes: 1}) }
	total := 10 + 10 + 20 + 2.0 // the rest: at least 2 s
	before := at(Event{Phase: PhaseBriefing, Percent: 10000})
	half := at(Event{Phase: PhaseSounds, Done: 1, Total: 2})
	after := at(Event{Phase: "lyrics"})
	if math.Abs(float64(before)-21/total*10000) > 2 || math.Abs(float64(half)-31/total*10000) > 2 || after <= half {
		t.Fatal(before, half, after)
	}
}
