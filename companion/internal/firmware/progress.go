// SPDX-License-Identifier: GPL-2.0-or-later

package firmware

import (
	"fmt"
	gosync "sync"
)

// B1-T53: an install's progress, as one bar over every step: the download
// (when there is one), the checksum check, the extract, the copy to the
// card and the read-back check. Each step's work is its bytes (plus a cost
// for each file where files are written or read one by one: on a FAT card
// a small file costs about as much as its bytes do), weighted by how slow
// a byte of it is. The totals of later steps are estimated until they're
// known (the zip's contents are known once it's downloaded): when one
// changes, the work left is spread over what's left of the bar, so it
// never goes back or jumps. It reaches 1 only when the install is done.

// Steps, in Progress.Step.
const (
	StepDownload = "Downloading"
	StepChecksum = "Checking the download"
	StepExtract  = "Extracting"
	StepCopy     = "Copying"
	StepVerify   = "Verifying"
	StepDone     = "Installed"
)

// Progress is where an install is.
type Progress struct {
	Step       string  // one of the Step constants
	Text       string  // the step with its counts: "Copying 412 of 980 files"
	Fraction   float64 // of the whole install, 0..1: never less than before, 1 only when done
	Files      int     // the files copied or checked (Copying, Verifying)
	FilesTotal int
	Bytes      int64 // the step's bytes done (Downloading: of the zip)
	BytesTotal int64 // 0 when not known
}

// Percent is the fraction ×100, rounded down: 0..10000 (the USB status
// block's unit).
func (p Progress) Percent() int { return min(int(p.Fraction*10000), 10000) }

type stage int

const (
	stDownload stage = iota
	stChecksum
	stExtract
	stCopy
	stVerify
	nStages
)

// weight is how slow a byte of each stage is, next to a byte written to
// the card.
var weight = [nStages]float64{
	stDownload: 1,
	stChecksum: 0.02,
	stExtract:  0.05,
	stCopy:     1,
	stVerify:   0.2,
}

// perFile is what a file costs in a stage besides its bytes (creating,
// renaming and flushing it on the card; opening it).
var perFile = [nStages]int64{stExtract: 4 << 10, stCopy: 32 << 10, stVerify: 4 << 10}

// unzipped is the estimate of the zip's contents from its size, until it's
// opened (the release zips hold about twice their size).
const unzipped = 2

// Job is one install with its progress. A nil Job reports nothing.
type Job struct {
	mu     gosync.Mutex
	report func(Progress)
	total  [nStages]float64 // work, estimated until real[stage]
	real   [nStages]bool
	done   [nStages]float64
	// the bar's base: the fraction and work done when a total last changed
	base, baseWork float64
	last           Progress
	sent           bool
}

// NewJob is an install that reports to report (from the goroutine doing
// the work). A nil report gives a nil Job.
func NewJob(report func(Progress)) *Job {
	if report == nil {
		return nil
	}
	return &Job{report: report}
}

func (j *Job) work(t *[nStages]float64) float64 {
	w := 0.0
	for s := range nStages {
		w += weight[s] * t[s]
	}
	return w
}

// setTotal sets a stage's work (real: known, not estimated), keeping the
// bar where it is: the work left is spread over what's left of it.
func (j *Job) setTotal(s stage, work float64, real bool) {
	if j == nil || (j.real[s] && !real) {
		return
	}
	j.base, j.baseWork = j.last.Fraction, j.work(&j.done)
	j.total[s], j.real[s] = max(work, j.done[s]), real // never less than done
}

// estimate sets the later stages from the zip's size, where they're not
// known yet.
func (j *Job) estimate(zipSize int64, from stage) {
	for s := from; s < nStages; s++ {
		w := float64(zipSize)
		if s >= stExtract {
			w *= unzipped
		}
		j.setTotal(s, w, false)
	}
}

// fraction is the bar now: the base plus the work since, over the work
// left; below 1 until done.
func (j *Job) fraction() float64 {
	done, total := j.work(&j.done), j.work(&j.total)
	f := j.base
	if left := total - j.baseWork; left > 0 {
		f += (1 - j.base) * (done - j.baseWork) / left
	}
	return min(max(f, j.last.Fraction), 0.999)
}

// emit reports p with the bar now: when the step or its text changes, or
// the bar moves by 0.1% or more.
func (j *Job) emit(p Progress) {
	p.Fraction = j.fraction()
	if j.sent && p.Step == j.last.Step && p.Text == j.last.Text && p.Fraction-j.last.Fraction < 0.001 {
		return
	}
	j.last, j.sent = p, true
	j.report(p)
}

// advance adds work done in a stage and reports p.
func (j *Job) advance(s stage, work float64, p Progress) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.done[s]+work > j.total[s] { // more than estimated: the estimate was low
		j.setTotal(s, j.done[s]+work, j.real[s])
	}
	j.done[s] += work
	j.emit(p)
}

// bytes is a file's bytes going through a stage, as they go (a counter's
// got): each read moves the bar, reported as p.
func (j *Job) bytes(s stage, p Progress) func(n int64) {
	prev := int64(0)
	return func(n int64) {
		j.advance(s, float64(n-prev), p)
		prev = n
	}
}

// finish reports the install done: the bar at 1.
func (j *Job) finish(p Progress) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	p.Step, p.Fraction = StepDone, 1
	if p.Text == "" {
		p.Text = StepDone
	}
	j.last, j.sent = p, true
	j.report(p)
}

// Last is the last progress reported.
func (j *Job) Last() Progress {
	if j == nil {
		return Progress{}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.last
}

// mb is n bytes in MB: whole from 10 MB, so the step fits the player's
// screen ("Downloading 12 of 18 MB").
func mb(n int64) string {
	if n >= 10e6 {
		return fmt.Sprintf("%d MB", n/1e6)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

func filesText(step string, n, total int) string {
	return fmt.Sprintf("%s %d of %d files", step, n, total)
}
