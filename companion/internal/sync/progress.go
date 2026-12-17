// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"fmt"
	"math"
	gosync "sync"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
)

// DB-T15: the whole sync's percent (Status.Percent), the same on the
// player's USB screen, the TUI and quaver sync. It's shared by expected
// time (Estimate): the downloads (their bytes over the recent rate), the
// Daily Briefing (its stages' recent durations, see Timings) and a little
// for the rest (cover art, notes and chapters before the briefing, lyrics
// and playlists after). It only goes up, and stays under 100% until the
// sync is done: only the final status says 100%.
//
// Inside the briefing each stage moves on its own measure (sources n of N,
// voice section n of N) and, between those, by the time it has taken
// against its estimate: up to 90% of its share at the estimate, then
// closer and closer to its end, but never there until the stage really
// ends (briefingTracker). So the percent never sits still for long.

// Estimate is how long the sync's parts are expected to take, in seconds.
type Estimate struct {
	Download float64 `json:"download"`
	Briefing float64 `json:"briefing"`
	Sounds   float64 `json:"sounds,omitempty"` // Sleep & Focus Sounds to copy (SFS-T02), after the briefing
}

// secsPerSound is a sound's guess: made (a noise, encoded) or downloaded,
// then copied.
const secsPerSound = 5.0

// restShare is the part of the whole for everything besides the downloads
// and the briefing, at least restMin seconds: half before the briefing,
// half after.
const (
	restShare = 0.04
	restMin   = 2.0
)

// secsPerFile is a download's guess when the plan doesn't know its size.
const secsPerFile = 3.0

// RunningMax is the most a running sync's percent (×100) says.
const RunningMax = 9900

// overallPercent is the whole sync's percent ×100 (0..RunningMax) for the
// status st and the last download event dl; -1 without an estimate.
func overallPercent(st *Status, dl Event) int {
	est := st.Estimate
	if est == nil || st.Stage == StagePreparing || st.Stage == StagePlanned {
		return -1
	}
	d, b, so := max(est.Download, 0), max(est.Briefing, 0), max(est.Sounds, 0)
	r := max((d+b+so)*restShare, restMin)
	r1, r2 := r/2, r/2
	e := st.Event
	frac := func(done, total int) float64 {
		if total <= 0 {
			return 0
		}
		return min(float64(done)/float64(total), 1)
	}
	var fd, f1, fb, fs, f2 float64
	switch e.Phase {
	case "", "remove", PhasePaused:
	case "download":
		fd = downloadFrac(st, dl)
	case "art", "notes", "chapters":
		fd, f1 = 1, frac(e.Done, e.Total)
	case PhaseBriefing:
		fd, f1, fb = 1, 1, min(max(float64(e.Percent)/10000, 0), 1)
	case PhaseSounds:
		fd, f1, fb, fs = 1, 1, 1, frac(e.Done, e.Total)
	case "lyrics":
		fd, f1, fb, fs, f2 = 1, 1, 1, 1, frac(e.Done, e.Total)*0.8
	case "playlists":
		fd, f1, fb, fs, f2 = 1, 1, 1, 1, 0.8
	case "done":
		fd, f1, fb, fs, f2 = 1, 1, 1, 1, 1
	default:
		return -1 // not a running sync's phase
	}
	if e.Phase == "download" || e.Phase == "remove" || e.Phase == "" {
		fd = max(fd, downloadFrac(st, dl)) // a removal after some downloads (a resume)
	}
	p := (d*fd + r1*f1 + b*fb + so*fs + r2*f2) / (d + r + b + so)
	return min(int(p*10000), RunningMax)
}

// downloadFrac is how much of the downloads is done: by bytes, or by files
// without their sizes.
func downloadFrac(st *Status, dl Event) float64 {
	bd, bt, fdone, ftotal := dl.Bytes, dl.TotalBytes, dl.Done, dl.Total
	if dl.Total == 0 && st.Plan != nil {
		bt, ftotal = st.Plan.AddBytes, st.Plan.Add+st.Plan.Replace
	}
	switch {
	case bt > 0:
		return min(float64(max(bd, 0))/float64(bt), 1)
	case ftotal > 0:
		return min(float64(max(fdone, 0))/float64(ftotal), 1)
	}
	return 0
}

// estimate is the sync's Estimate, from the plan and this computer's
// timings; the briefing's stages are kept for its tracker.
func (s *Session) estimate(t Timings) *Estimate {
	est := &Estimate{}
	if p := s.Plan; p != nil {
		if b := p.AddBytes; b > 0 {
			est.Download = float64(b) / t.DownloadRate()
		} else if n := len(p.Add) + len(p.Replace); n > 0 {
			est.Download = float64(n) * secsPerFile // sizes not known
		}
		est.Sounds = float64(len(p.SoundsAdd)) * secsPerSound
	}
	s.briefStages = nil
	cfg := s.Deps.Briefing
	if cfg == nil || !cfg.Enabled || s.briefingDone {
		return est
	}
	vc, _ := voice.ConfigOf(cfg.Voice)
	s.briefStages = t.BriefingEstimate(writerKind(cfg), vc.EngineName(), s.briefingReady(cfg))
	est.Briefing = stagesTotal(s.briefStages)
	return est
}

// writerKind is the config's writer: template or ai.
func writerKind(cfg *briefing.Config) string {
	if cfg.Writer.Kind == "ai" {
		return "ai"
	}
	return "template"
}

// briefingReady reports whether a briefing prepared ahead of time is
// there for the day this sync's would cover (deliverReady puts it on).
func (s *Session) briefingReady(cfg *briefing.Config) bool {
	if s.Deps.BriefingReady == nil {
		return false
	}
	loc, err := cfg.Location()
	if err != nil {
		return false
	}
	_, ok := s.Deps.BriefingReady(briefing.CoversDay(s.Now(), loc, cfg.Cutoff()).Format("2006-01-02"))
	return ok
}

// BriefingStageText is what the screens say of a briefing stage:
// "voice 3 of 7", "writing…".
func BriefingStageText(stage string, done, total int) string {
	switch stage {
	case BriefStageSources:
		if total > 0 {
			return fmt.Sprintf("gathering %d of %d", min(done+1, total), total)
		}
		return "gathering…"
	case BriefStageWriting:
		return BriefingWriting
	case BriefStageAfter:
		return "choosing what plays after…"
	case BriefStageVoice:
		if total > 0 {
			return fmt.Sprintf("voice %d of %d", min(done+1, total), total)
		}
		return "speaking…"
	case BriefStageEncode:
		return "encoding…"
	case BriefStageCopy:
		return "copying to the player…"
	}
	return stage
}

// TrackerEvery is how often the briefing's progress is published while
// nothing else happens, so the percent moves during a long stage.
var TrackerEvery = time.Second

// briefingTracker follows a briefing's stages for the sync's progress
// (see the top of this file), and records how long they took.
type briefingTracker struct {
	mu     gosync.Mutex
	now    func() time.Time
	pub    func(Event)
	stages []briefStage
	idx    int       // the current stage; -1 before the first
	start  time.Time // the current stage's
	step   time.Time // the current step's (done changed)
	done   int
	total  int
	took   map[string]float64
	last   float64 // the fraction published last: it only goes up
	stop   chan struct{}
	exited chan struct{} // closed when run's goroutine returns
	ended  bool
}

func newBriefingTracker(stages []briefStage, now func() time.Time, pub func(Event)) *briefingTracker {
	return &briefingTracker{now: now, pub: pub, stages: stages, idx: -1, took: map[string]float64{}}
}

// run publishes the progress every TrackerEvery until end.
func (t *briefingTracker) run() {
	t.stop, t.exited = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(t.exited)
		tk := time.NewTicker(TrackerEvery)
		defer tk.Stop()
		for {
			select {
			case <-t.stop:
				return
			case <-tk.C:
				t.publish()
			}
		}
	}()
}

// stage says the briefing is at stage, with done of total steps (0, 0
// without steps). A stage later in the list ends the ones before it; one
// not in the list, or before the current one, is only said.
func (t *briefingTracker) stage(name string, done, total int) {
	t.mu.Lock()
	now := t.now()
	i := t.index(name)
	switch {
	case t.ended:
	case i >= 0 && i == t.idx:
		if done != t.done || total != t.total {
			t.done, t.total, t.step = done, total, now
		}
	case i > t.idx:
		t.endStage(now)
		t.idx, t.start, t.step, t.done, t.total = i, now, now, done, total
	}
	t.mu.Unlock()
	t.publish()
}

// restage starts again with other stages (a prepared briefing that
// couldn't be copied is made); the fraction doesn't go back.
func (t *briefingTracker) restage(stages []briefStage) {
	t.mu.Lock()
	t.stages, t.idx, t.done, t.total = stages, -1, 0, 0
	t.took = map[string]float64{}
	t.mu.Unlock()
}

func (t *briefingTracker) index(name string) int {
	for i, s := range t.stages {
		if s.name == name {
			return i
		}
	}
	return -1
}

// endStage records the current stage's time.
func (t *briefingTracker) endStage(now time.Time) {
	if t.idx >= 0 && t.idx < len(t.stages) {
		t.took[t.stages[t.idx].name] = now.Sub(t.start).Seconds()
	}
}

// fraction is how much of the briefing is done (0..1, under 1 until end).
func (t *briefingTracker) fraction(now time.Time) float64 {
	total := stagesTotal(t.stages)
	if t.ended {
		return 1
	}
	if t.idx < 0 || total <= 0 {
		return 0
	}
	acc := 0.0
	for _, s := range t.stages[:t.idx] {
		acc += s.est
	}
	est := t.stages[t.idx].est
	var f float64
	if t.total > 0 {
		f = (float64(min(t.done, t.total)) + fill(now.Sub(t.step).Seconds(), est/float64(t.total))) / float64(t.total)
	} else {
		f = fill(now.Sub(t.start).Seconds(), est)
	}
	return min((acc+est*min(f, 0.99))/total, 0.99)
}

// fill is how far a step of the expected length est is after elapsed
// seconds: linear up to 90% at 90% of est, then closer and closer to 99%
// (so it keeps moving when a step takes longer than expected).
func fill(elapsed, est float64) float64 {
	if est <= 0 {
		return 0.99
	}
	x := max(elapsed, 0) / est
	if x <= 0.9 {
		return x
	}
	return 0.9 + 0.09*(1-math.Exp(-(x-0.9)))
}

// publish sends the progress now.
func (t *briefingTracker) publish() {
	t.mu.Lock()
	f := max(t.fraction(t.now()), t.last)
	t.last = f
	e := Event{Phase: PhaseBriefing, Percent: int(f * 10000)}
	if t.idx >= 0 && t.idx < len(t.stages) && !t.ended {
		e.File, e.Done, e.Total = BriefingStageText(t.stages[t.idx].name, t.done, t.total), t.done, t.total
	} else if t.ended {
		e.File = "done"
	}
	pub := t.pub
	t.mu.Unlock()
	if pub != nil {
		pub(e)
	}
}

// end stops the tracker, waiting for run's goroutine to return, and
// returns the stages' times: those it went through to the end. A briefing
// done (or failed: the sync carries on without it) says so; one paused
// (final false) says nothing more, as it's made again after the resume.
func (t *briefingTracker) end(final bool) map[string]float64 {
	t.mu.Lock()
	if t.ended {
		t.mu.Unlock()
		return t.took
	}
	t.endStage(t.now())
	t.ended = true
	stop, exited := t.stop, t.exited
	t.mu.Unlock()
	if stop != nil {
		close(stop)
		<-exited
	}
	if final {
		t.publish()
	}
	return t.took
}
