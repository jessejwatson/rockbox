// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	gosync "sync"
	"sync/atomic"
	"testing"
	"time"

	"quaver/internal/device"
)

// PauseWithin is how quickly every phase must acknowledge a pause (B1-T09).
const PauseWithin = 2 * time.Second

// stall makes requests to the given endpoints hang (until the client gives
// up, or open is called) and counts them. Downloads send part of the file
// first, so a partial file is on the card when the pause comes.
type stall struct {
	mu   gosync.Mutex
	open chan struct{}
	hits atomic.Int32
	held atomic.Int32 // requests hanging now
}

func stallEndpoints(e *env, eps ...string) *stall {
	st := &stall{open: make(chan struct{})}
	h := e.srv.Config.Handler
	e.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ep := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/rest/"), ".view")
		for _, x := range eps {
			if ep != x {
				continue
			}
			st.mu.Lock()
			open := st.open
			st.mu.Unlock()
			select {
			case <-open:
			default:
				st.hits.Add(1)
				st.held.Add(1)
				if ep == "download" || ep == "stream" {
					w.Header().Set("Content-Type", "audio/octet-stream")
					w.Write(make([]byte, 700))
					w.(http.Flusher).Flush()
				}
				select {
				case <-r.Context().Done():
					st.held.Add(-1)
					return
				case <-open:
					st.held.Add(-1)
					if ep == "download" || ep == "stream" {
						return // the client got a short file: a failed download
					}
				}
			}
		}
		h.ServeHTTP(w, r)
	})
	return st
}

func (st *stall) release() {
	st.mu.Lock()
	defer st.mu.Unlock()
	select {
	case <-st.open:
	default:
		close(st.open)
	}
}

// partials lists the files (not folders) under .quaver/tmp.
func partials(e *env) []string {
	var out []string
	filepath.Walk(filepath.Join(e.card, ".quaver", "tmp"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// runSync runs a whole sync in the background; the channel gets its error.
func runSync(t *testing.T, e *env) (*Session, chan error) {
	t.Helper()
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		err := s.Prepare(context.Background())
		var r *Result
		if err == nil {
			r, err = s.Execute(context.Background())
		}
		s.Finish(false, r, err)
		s.Close()
		done <- err
	}()
	return s, done
}

func wait(t *testing.T, done chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("the sync didn't finish")
		return nil
	}
}

// A firmware install pauses the sync within PauseWithin in every phase,
// even while a request or a download in that phase hangs; the sync then
// redoes what was interrupted and completes with a correct state.json.
func TestInstallPausesEveryPhaseAtOnce(t *testing.T) {
	for _, tc := range []struct {
		phase string
		eps   []string
	}{
		{"upload", []string{"scrobble"}},
		{"plan", []string{"search3", "getAlbumList2"}},
		{"download", []string{"download", "stream"}},
		{"art", []string{"getCoverArt"}},
		{"lyrics", []string{"getLyricsBySongId"}},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			e := pauseEnv(t)
			moreSongs(e.srv, 6)
			e.dev.Lyrics = true
			e.save()
			os.WriteFile(filepath.Join(e.card, ".scrobbler.log"),
				[]byte("#AUDIOSCROBBLER/1.1\n#TZ/UTC\nAlpha\tFirst\tSong s1\t1\t200\tL\t1700000000\t\n"), 0o644)
			st := stallEndpoints(e, tc.eps...)
			defer st.release()
			_, done := runSync(t, e)
			waitFor(t, tc.phase+" to hang", func() bool { return st.hits.Load() > 0 })
			if tc.phase == "download" {
				waitFor(t, "a partial file", func() bool { return len(partials(e)) > 0 })
			}

			start := time.Now()
			release, err := HoldForInstall(context.Background(), e.card, nil)
			took := time.Since(start)
			if err != nil {
				t.Fatalf("install during %s: %v", tc.phase, err)
			}
			if took > PauseWithin {
				t.Fatalf("install during %s waited %v for the pause", tc.phase, took)
			}
			status, _ := ReadStatus(e.dev.ID)
			if status.Stage != StagePaused || status.Note != PausedFor {
				t.Fatalf("status %s %q, want paused for %s", status.Stage, status.Note, PausedFor)
			}
			if p := partials(e); len(p) > 0 {
				t.Fatalf("partial files left while paused: %v", p)
			}
			if device.ReadLock(e.card) == nil {
				t.Fatal("the paused sync let go of the card's lock")
			}
			// the pause gave up the hanging request; let the server see
			// that before the stall opens, or a loaded runner can serve
			// the abandoned scrobble too (B1-T63: 2 scrobbles, want 1)
			waitFor(t, "the server to see the paused request go", func() bool { return st.held.Load() == 0 })
			st.release()
			release()
			if err := wait(t, done); err != nil {
				t.Fatalf("sync after the install: %v", err)
			}
			state := checkCard(t, e)
			if state.LastSync.IsZero() || len(state.Songs) == 0 {
				t.Fatalf("state.json not committed: %+v", state)
			}
			if n := len(e.srv.Scrobbles); n != 1 {
				t.Fatalf("%d scrobbles submitted, want 1 (no double upload after a redo)", n)
			}
		})
	}
}

// A foreground sync showing its plan (waiting for enter) pauses at once:
// the root cause of the beta.66 "didn't pause within 1m0s".
func TestInstallPausesPlannedSession(t *testing.T) {
	e := pauseEnv(t)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	release, err := HoldForInstall(context.Background(), e.card, nil)
	if err != nil || time.Since(start) > PauseWithin {
		t.Fatalf("install while the plan is shown: %v after %v", err, time.Since(start))
	}
	release()
	waitFor(t, "the plan to show again", func() bool {
		st, _ := ReadStatus(e.dev.ID)
		return st.Stage == StagePlanned
	})
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	s.Close()
	if err != nil {
		t.Fatal(err)
	}
	checkCard(t, e)
}

// quaver sync pause holds the sync across an install; quaver sync resume
// carries it on.
func TestUserPauseOutlastsInstall(t *testing.T) {
	e := pauseEnv(t)
	moreSongs(e.srv, 6)
	st := stallEndpoints(e, "download", "stream")
	defer st.release()
	_, done := runSync(t, e)
	waitFor(t, "a download", func() bool { return st.hits.Load() > 0 })

	start := time.Now()
	status, err := RequestControl(context.Background(), e.dev.ID, ReqPause)
	if err != nil || status.Stage != StagePaused || status.Note != PausedByUser || time.Since(start) > PauseWithin {
		t.Fatalf("pause: %v, %+v after %v", err, status, time.Since(start))
	}
	release, err := HoldForInstall(context.Background(), e.card, nil)
	if err != nil {
		t.Fatalf("install while paused by the user: %v", err)
	}
	st.release()
	release()
	// The sync sees the install's claim go at its next poll and goes back to
	// the user's pause. Wait for that, not for a fixed time: a loaded CI
	// runner took over 3 polls (B1-T63).
	waitFor(t, "the status to say paused by the user again", func() bool {
		status, _ := ReadStatus(e.dev.ID)
		return status != nil && status.Stage == StagePaused && status.Note == PausedByUser
	})
	// and it stays paused: the downloads are free now, so a sync that
	// carried on would finish (this can only miss a bug, never fail a good
	// run)
	select {
	case err := <-done:
		t.Fatalf("the sync carried on after the install, though paused by the user: %v", err)
	case <-time.After(3 * PausePoll):
	}
	if status, _ := ReadStatus(e.dev.ID); status.Stage != StagePaused || status.Note != PausedByUser {
		t.Fatalf("after the install: %s %q, want still paused by the user", status.Stage, status.Note)
	}
	if _, err := RequestControl(context.Background(), e.dev.ID, ReqResume); err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	checkCard(t, e)
}

// quaver sync stop ends a hanging sync cleanly: state.json matches the
// card, no partial files, the lock released; the next sync completes it.
func TestStopEndsSyncCleanly(t *testing.T) {
	e := pauseEnv(t)
	moreSongs(e.srv, 6)
	st := stallEndpoints(e, "download", "stream")
	defer st.release()
	_, done := runSync(t, e)
	waitFor(t, "a download", func() bool { return st.hits.Load() > 0 })
	start := time.Now()
	status, err := RequestControl(context.Background(), e.dev.ID, ReqStop)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); !errors.Is(err, ErrStopped) {
		t.Fatalf("stopped sync returned %v", err)
	}
	if time.Since(start) > PauseWithin {
		t.Fatalf("stop took %v", time.Since(start))
	}
	if status == nil || !status.Finished {
		status, _ = ReadStatus(e.dev.ID)
	}
	if !status.Finished || !strings.Contains(status.Err, "stopped") {
		t.Fatalf("status after stop: %+v", status)
	}
	if device.ReadLock(e.card) != nil {
		t.Fatal("lock still held after stop")
	}
	checkCard(t, e)
	st.release()
	e.mustSync()
	checkCard(t, e)
}

// A request for an earlier sync doesn't touch the next one.
func TestControlRequestOnlyForItsSync(t *testing.T) {
	e := pauseEnv(t)
	writeControl := func(r ControlRequest) {
		b := []byte(`{"action":"` + r.Action + `","pid":` + strconv.Itoa(r.PID) + `,"started":"2020-01-01T00:00:00Z","time":"` + time.Now().Format(time.RFC3339Nano) + `"}`)
		os.MkdirAll(filepath.Dir(ControlPath(e.dev.ID)), 0o755)
		os.WriteFile(ControlPath(e.dev.ID), b, 0o644)
	}
	writeControl(ControlRequest{Action: ReqStop, PID: os.Getpid()})
	e.mustSync()
	checkCard(t, e)
}

// B1-T09: a sync never deletes partial files it doesn't own. beta.66 emptied
// .quaver/tmp at the start and end of every sync, so a second sync on the
// card failed the first one's downloads ("no such file or directory").
func TestTmpOnlyOwnAndDeadSessionsCleaned(t *testing.T) {
	e := pauseEnv(t)
	host, _ := os.Hostname()
	live := exec.Command("sleep", "30")
	if err := live.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { live.Process.Kill(); live.Wait() }()
	root := filepath.Join(e.card, ".quaver", "tmp")
	mk := func(name string, age time.Duration) string {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if strings.HasSuffix(name, ".part") {
			os.WriteFile(p, []byte("x"), 0o644)
		} else {
			os.MkdirAll(p, 0o755)
			os.WriteFile(filepath.Join(p, "a.part"), []byte("x"), 0o644)
			os.Chtimes(filepath.Join(p, "a.part"), time.Now().Add(-age), time.Now().Add(-age))
		}
		os.Chtimes(p, time.Now().Add(-age), time.Now().Add(-age))
		return p
	}
	keep := []string{
		mk(tmpName(host, live.Process.Pid, time.Now()), 2*time.Hour), // a live sync here, however old
		mk(tmpName("other-mac", 4242, time.Now()), time.Hour),        // another computer's, recent
		mk("legacy-fresh.part", time.Minute),                         // an older version writing now
	}
	gone := []string{
		mk(tmpName(host, deadPID(t), time.Now()), time.Minute),   // a dead sync here
		mk(tmpName("other-mac", 4243, time.Now()), 48*time.Hour), // another computer's, abandoned
		mk("legacy-old.part", time.Hour),                         // an older version's leftover
	}
	e.mustSync()
	for _, p := range keep {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("removed %s: %v", filepath.Base(p), err)
		}
	}
	for _, p := range gone {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("left %s", filepath.Base(p))
		}
	}
	for _, x := range []struct {
		name string
		ok   bool
	}{{"my-mac-2-123-1700000000", true}, {"h-1-2", true}, {"x-y", false}, {"h-0-2", false}, {"h-p-2", false}} {
		if _, _, ok := parseTmpName(x.name); ok != x.ok {
			t.Errorf("parseTmpName(%q) ok = %v", x.name, ok)
		}
	}
}
