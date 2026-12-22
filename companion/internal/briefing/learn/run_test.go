// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// only these learners, for one test
func onlyLearners(t *testing.T, ls map[string]Learner) {
	t.Helper()
	learnersMu.Lock()
	saved := learners
	learners = ls
	learnersMu.Unlock()
	t.Cleanup(func() {
		learnersMu.Lock()
		learners = saved
		learnersMu.Unlock()
	})
}

const someLog = LogHeader + "\nweather\tsunny\n"

func TestRunWithoutLearnersTouchesNothing(t *testing.T) {
	onlyLearners(t, map[string]Learner{})
	dir := t.TempDir()
	path := writeLog(t, dir, someLog)
	r, err := Run(dir, t0)
	if err != nil || r.Saved || r.Consumed {
		t.Fatalf("%+v %v", r, err)
	}
	if b, _ := os.ReadFile(path); string(b) != someLog {
		t.Error("the log was emptied with no learner to learn from it")
	}
	if _, err := os.Stat(filepath.Join(dir, PrefsPath)); !os.IsNotExist(err) {
		t.Error("preferences.json written with no learner")
	}
}

func TestRunLearnsSavesThenConsumes(t *testing.T) {
	var order []string
	var seen *Log
	onlyLearners(t, map[string]Learner{
		"b-news": func(l *Log, p *Preferences, now time.Time) error {
			order = append(order, "b-news")
			seen = l
			p.News.Bump("science", 1, "listened", now)
			return nil
		},
		"a-fails": func(*Log, *Preferences, time.Time) error {
			order = append(order, "a-fails")
			return errors.New("no idea")
		},
		"c-panics": func(*Log, *Preferences, time.Time) error {
			order = append(order, "c-panics")
			panic("oops")
		},
	})
	dir := t.TempDir()
	path := writeLog(t, dir, someLog)
	r, err := Run(dir, t0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, ",") != "a-fails,b-news,c-panics" {
		t.Errorf("ran %v, want name order", order)
	}
	if len(r.Failed) != 2 || !strings.Contains(r.Failed[0], "no idea") || !strings.Contains(r.Failed[1], "panic: oops") {
		t.Errorf("failed %v", r.Failed)
	}
	if seen == nil || seen.Skipped != 1 || r.Skipped != 1 || !r.Saved || !r.Consumed {
		t.Errorf("report %+v, log seen %+v", r, seen)
	}
	p, _, err := Load(dir)
	if err != nil || p.News["science"] == nil || p.News["science"].Value != 1 {
		t.Errorf("not saved: %+v %v", p, err)
	}
	if b, _ := os.ReadFile(path); string(b) != LogHeader+"\n" {
		t.Errorf("log after: %q", b)
	}
}

func TestRunKeepsTheLogWhenTheSaveFails(t *testing.T) {
	onlyLearners(t, map[string]Learner{"x": func(*Log, *Preferences, time.Time) error { return nil }})
	dir := t.TempDir()
	path := writeLog(t, dir, someLog)
	// a folder where the file goes: the rename can't replace it
	os.MkdirAll(filepath.Join(dir, PrefsPath, "in-the-way"), 0o755)
	r, err := Run(dir, t0)
	if err == nil || r.Saved || r.Consumed {
		t.Fatalf("%+v %v", r, err)
	}
	if b, _ := os.ReadFile(path); string(b) != someLog {
		t.Error("the log was emptied though nothing was saved")
	}
}

func TestRunLeavesANewerStoreAndTheLog(t *testing.T) {
	ran := false
	onlyLearners(t, map[string]Learner{"x": func(*Log, *Preferences, time.Time) error { ran = true; return nil }})
	dir := t.TempDir()
	path := writeLog(t, dir, someLog)
	pp := filepath.Join(dir, PrefsPath)
	os.WriteFile(pp, []byte(`{"version": 9}`), 0o644)
	if _, err := Run(dir, t0); !IsNewer(err) {
		t.Fatalf("err %v", err)
	}
	if ran {
		t.Error("a learner ran against a newer store")
	}
	if b, _ := os.ReadFile(path); string(b) != someLog {
		t.Error("the log was emptied")
	}
	if b, _ := os.ReadFile(pp); string(b) != `{"version": 9}` {
		t.Error("the newer store was changed")
	}
}

func TestRunRecoversADamagedStore(t *testing.T) {
	onlyLearners(t, map[string]Learner{"x": func(_ *Log, p *Preferences, now time.Time) error {
		p.Music.Bump("jazz", 1, "", now)
		return nil
	}})
	dir := t.TempDir()
	writeLog(t, dir, someLog)
	pp := filepath.Join(dir, PrefsPath)
	os.WriteFile(pp, []byte(`{broken`), 0o644)
	r, err := Run(dir, t0)
	if err != nil || r.Recovered == nil || !r.Saved {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := os.Stat(pp + ".bak"); err != nil {
		t.Error("no .bak")
	}
	if p, rec, err := Load(dir); err != nil || rec != nil || p.Music["jazz"] == nil {
		t.Errorf("%+v %v %v", p, rec, err)
	}
}
