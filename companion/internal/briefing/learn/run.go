// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"errors"
	"fmt"
	"sort"
	gosync "sync"
	"time"
)

// A Learner learns from the briefing log into the preferences: news
// (BSA-T06), comfort (BSA-T07), music (BSA-T08). It changes p in place
// and should only read the entries it knows. An error is logged; the
// other learners still run and the preferences are still saved.
type Learner func(log *Log, p *Preferences, now time.Time) error

var (
	learnersMu gosync.Mutex
	learners   = map[string]Learner{}
)

// Register adds a learner under its name, from the learning task's init;
// a second one with the same name replaces it (and nil removes it, for
// tests). Learners run in name order.
func Register(name string, fn Learner) {
	learnersMu.Lock()
	defer learnersMu.Unlock()
	if fn == nil {
		delete(learners, name)
		return
	}
	learners[name] = fn
}

func registered() ([]string, []Learner) {
	learnersMu.Lock()
	defer learnersMu.Unlock()
	names := make([]string, 0, len(learners))
	for n := range learners {
		names = append(names, n)
	}
	sort.Strings(names)
	fns := make([]Learner, len(names))
	for i, n := range names {
		fns[i] = learners[n]
	}
	return names, fns
}

// Report is what Run did, for the sync's log.
type Report struct {
	Entries   int      // log entries read
	Skipped   int      // log lines skipped (bad, or a kind nobody knows)
	Learners  []string // the learners that ran
	Failed    []string // those that returned an error or panicked
	Recovered error    // preferences.json was damaged and started afresh
	Saved     bool     // preferences.json was written
	Consumed  bool     // the log was emptied
}

// Run is the sync's hook, once per sync (sync/briefinglearn.go): it reads
// the briefing log and the preferences, runs every registered learner,
// saves the preferences, then empties the log, in that order, so a sync
// cut short at any point learns each entry once and loses none:
//   - no learners registered: nothing is read or changed, and the log
//     waits for the first learner;
//   - preferences.json from a newer companion: nothing is changed;
//   - the save fails: the log is kept, to learn from again next time.
func Run(mount string, now time.Time) (Report, error) {
	var r Report
	names, fns := registered()
	if len(fns) == 0 {
		return r, nil
	}
	log, err := ReadLog(mount)
	if err != nil {
		return r, fmt.Errorf("briefing log: %w", err)
	}
	r.Entries, r.Skipped = log.Len(), log.Skipped
	p, recovered, err := Load(mount)
	if err != nil {
		return r, err
	}
	r.Recovered = recovered
	for i, fn := range fns {
		r.Learners = append(r.Learners, names[i])
		if err := call(fn, log, p, now); err != nil {
			r.Failed = append(r.Failed, fmt.Sprintf("%s: %v", names[i], err))
		}
	}
	if err := p.Save(mount); err != nil {
		return r, fmt.Errorf("preferences: %w", err)
	}
	r.Saved = true
	if err := Consume(mount, log); err != nil {
		return r, fmt.Errorf("briefing log: %w", err)
	}
	r.Consumed = true
	return r, nil
}

// call runs one learner; a panic is its error, not the sync's
func call(fn Learner, log *Log, p *Preferences, now time.Time) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return fn(log, p, now)
}

// IsNewer says whether err is Load's ErrNewer.
func IsNewer(err error) bool { return errors.Is(err, ErrNewer) }
