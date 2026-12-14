// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"quaver/internal/subsonic"
)

// Each cause, from the errors the client, the card and this computer give.
func TestClassify(t *testing.T) {
	card := t.TempDir()
	w := Where{Name: "Navidrome", Server: "http://nas:4533", Mount: card, Log: "/tmp/quaver.log"}
	urlErr := func(err error) error { return &url.Error{Op: "Get", URL: "http://nas:4533/rest/download", Err: err} }
	cases := []struct {
		name   string
		err    error
		cause  Cause
		has    string // in the summary
		detail string
	}{
		{"navidrome permission", fmt.Errorf("download: %w", &subsonic.APIError{Code: 0, HTTPStatus: 500,
			Message: "Internal Server Error: open /music/Alpha/01 Song.flac: permission denied"}),
			CauseServer, "Navidrome couldn't read this file", "/music/Alpha/01 Song.flac"},
		{"navidrome missing file", &subsonic.APIError{Message: "stat /music/x.flac: no such file or directory"},
			CauseServer, "missing on Navidrome's disk", "/music/x.flac"},
		{"not found", &subsonic.APIError{Code: 70, Message: "data not found"}, CauseServer, "doesn't exist", "data not found"},
		{"5xx without a body", &subsonic.HTTPError{Endpoint: "download", Status: 502}, CauseServer, "HTTP 502", ""},
		{"bad login", fmt.Errorf("server x: %w", fmt.Errorf("%w (wrong username or password)", subsonic.ErrAuth)),
			CauseLogin, "Navidrome refused the login", "wrong username or password"},
		{"not allowed", &subsonic.APIError{Code: 50, Message: "user not authorized"}, CauseLogin, "isn't allowed", "user not authorized"},
		{"refused", urlErr(&net.OpError{Op: "dial", Net: "tcp", Err: &osSyscallError{syscall.ECONNREFUSED}}),
			CauseConnect, "can't reach Navidrome at http://nas:4533", "the connection was refused"},
		{"dns", urlErr(&net.DNSError{Name: "nas", Err: "no such host", IsNotFound: true}), CauseConnect, "can't reach", "the name nas isn't known"},
		{"timeout", fmt.Errorf("ping: %w", context.DeadlineExceeded), CauseConnect, "can't reach", "it didn't answer in time"},
		{"idle", fmt.Errorf("download: %w for 2m0s", subsonic.ErrIdle), CauseConnect, "stopped sending data", "http://nas:4533"},
		{"no subsonic", &subsonic.HTTPError{Endpoint: "ping", Status: 404}, CauseConnect, "no Subsonic server at http://nas:4533", ""},
		{"card full (plan)", fmt.Errorf("%w: need 2 GB more", ErrNoSpace), CauseCard, "the card is full", "need 2 GB more"},
		{"card full (write)", &fs.PathError{Op: "write", Path: filepath.Join(card, ".quaver/tmp/s1.part"), Err: syscall.ENOSPC},
			CauseCard, "the card is full", ".quaver/tmp/s1.part"},
		{"card read-only", &fs.PathError{Op: "open", Path: filepath.Join(card, "Music/a.flac"), Err: syscall.EROFS},
			CauseCard, "read-only", "Music/a.flac"},
		{"card permission", &fs.PathError{Op: "open", Path: filepath.Join(card, "Music/a.flac"), Err: syscall.EACCES},
			CauseCard, "isn't allowed to write to the card", "Music/a.flac"},
		{"card removed", &fs.PathError{Op: "open", Path: filepath.Join(card, "Music/a.flac"), Err: syscall.ENOENT},
			CauseCard, "the card was removed", ""},
		{"mac permission", &fs.PathError{Op: "open", Path: "/Users/x/Library/Application Support/quaver/config.yaml", Err: syscall.EACCES},
			CauseMac, "on this computer", "/Users/x/Library/Application Support/quaver/config.yaml"},
		{"mac full", &fs.PathError{Op: "write", Path: "/Users/x/Library/Logs/quaver/quaver.log", Err: syscall.ENOSPC},
			CauseMac, "this computer's disk is full", "/Users/x/Library/Logs/quaver/quaver.log"},
		{"bug", errors.New("index out of range"), CauseBug, "Quaver bug", "index out of range"},
	}
	for _, c := range cases {
		p := Classify(c.err, w)
		if p == nil {
			t.Errorf("%s: no problem", c.name)
			continue
		}
		if p.Cause != c.cause || !strings.Contains(p.Summary(), c.has) || p.Detail != c.detail {
			t.Errorf("%s: cause %s detail %q\n  %s", c.name, p.Cause, p.Detail, p.Summary())
		}
		if p.Next == "" {
			t.Errorf("%s: no next step", c.name)
		}
		if (p.Cause == CauseBug) != strings.Contains(p.Summary(), w.Log) {
			t.Errorf("%s: the log path is for bugs only: %s", c.name, p.Summary())
		}
	}
	for _, err := range []error{nil, context.Canceled, fmt.Errorf("x: %w", ErrStopped)} {
		if p := Classify(err, w); p != nil {
			t.Errorf("%v: %+v", err, p)
		}
	}
	if !CauseServer.Backoff() || !CauseConnect.Backoff() || CauseCard.Backoff() || CauseBug.Backoff() || CauseBug.NotQuaver() {
		t.Error("backoff causes")
	}
}

// osSyscallError is the *os.SyscallError a refused dial wraps.
type osSyscallError struct{ errno syscall.Errno }

func (e *osSyscallError) Error() string { return "connect: " + e.errno.Error() }
func (e *osSyscallError) Unwrap() error { return e.errno }

// many adds n more songs to folder 1, so a sync has enough downloads to stop early.
func (e *env) many(n int) {
	base := e.srv.Songs[0]
	for i := range n {
		x := base
		x.ID, x.Title, x.Track = fmt.Sprintf("m%02d", i), fmt.Sprintf("Many %02d", i), i+3
		e.srv.Songs = append(e.srv.Songs, x)
	}
}

// The real case: Navidrome can't read its own files. Every download gets a
// 500 with "permission denied"; the sync stops early with one summary,
// asks for each song once, and publishes the problem.
func TestServerCantReadStopsEarly(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	e.many(40)
	e.srv.Type = "navidrome"
	e.srv.FileError = func(id string) (int, int, string) {
		return 500, 0, "Internal Server Error: open /music/Alpha/" + id + ".flac: permission denied"
	}
	r, err := e.sync(context.Background())
	p := ProblemOf(err)
	if p == nil || p.Cause != CauseServer || !p.Stopped {
		t.Fatalf("want a server problem that stopped the sync, got %v", err)
	}
	if !strings.HasPrefix(p.Detail, "/music/Alpha/") || p.Count < StopAfter || p.Example == "" {
		t.Fatalf("problem %+v", p)
	}
	for _, s := range []string{"Server problem: Navidrome couldn't read this file", "songs failed, first Music/",
		"The sync stopped early", "Check the music folder permissions on the server"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("summary lacks %q:\n%s", s, err)
		}
	}
	calls := e.srv.Calls["download"]
	// each failed song asked for once; the ones in flight when it stopped are cancelled
	if calls > StopAfter+Workers || calls < r.Failed || calls > r.Failed+Workers {
		t.Errorf("%d download calls for %d failed (each once, stopping after about %d)", calls, r.Failed, StopAfter)
	}
	st, _ := ReadStatus(e.dev.ID)
	if st == nil || st.Problem == nil || st.Problem.Cause != CauseServer || !strings.Contains(st.Outcome(), "Sync stopped: Server problem") {
		t.Fatalf("status %+v", st)
	}
}

// A few songs the server can't read: the sync finishes, and its result
// counts them under their problem.
func TestSomeServerFailuresCarryOn(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	e.many(20)
	asked := map[string]int{}
	e.srv.FileError = func(id string) (int, int, string) {
		asked[id]++
		if id == "s2" {
			return 500, 0, "Internal Server Error: open /music/s2.flac: permission denied"
		}
		return 0, 0, ""
	}
	r, err := e.sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := r.Problem()
	if r.Failed != 1 || p == nil || p.Cause != CauseServer || p.Count != 1 || p.Example != pS2 || p.Stopped {
		t.Fatalf("result %v problem %+v", r, p)
	}
	if asked["s2"] != 1 || len(asked) != r.Added+r.Failed || !strings.Contains(r.String(), "(1 failed: server problem)") {
		t.Errorf("asked %v, %s", asked, r)
	}
	st, _ := ReadStatus(e.dev.ID)
	if st == nil || st.Problem == nil || !strings.Contains(st.Outcome(), "1 song failed, first "+pS2) {
		t.Fatalf("status %+v", st)
	}
}

// The server is down: can't reach it, with its address.
func TestUnreachableServer(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	c := e.srv.Client()
	c.Retries = 0
	e.srv.Close()
	_, err := Open(context.Background(), e.card, c, e.deps(), false)
	p := ProblemOf(err)
	if p == nil || p.Cause != CauseConnect || !strings.Contains(err.Error(), "can't reach the server at "+e.srv.URL) {
		t.Fatalf("got %v", err)
	}
	st, _ := ReadStatus(e.dev.ID)
	if st == nil || st.Problem == nil || st.Problem.Cause != CauseConnect {
		t.Fatalf("status %+v", st)
	}
}

// A wrong password: a login problem, not a bug.
func TestBadLogin(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	c := e.srv.Client()
	c.Password = "wrong"
	_, err := Open(context.Background(), e.card, c, e.deps(), false)
	if p := ProblemOf(err); p == nil || p.Cause != CauseLogin || !strings.Contains(err.Error(), "Check the username and password") {
		t.Fatalf("got %v", err)
	}
}

// The card is too small for the plan: a card problem, with the next step.
func TestFullCard(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	e.free = 1<<20 + 100
	_, err := e.sync(context.Background())
	p := ProblemOf(err)
	if p == nil || p.Cause != CauseCard || !errors.Is(err, ErrNoSpace) || !strings.Contains(err.Error(), "Player card problem: the card is full") {
		t.Fatalf("got %v", err)
	}
}

// A card that fills up while downloading stops at the first failure.
func TestCardFullWhileDownloadingStops(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	e.many(20)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	full := &fs.PathError{Op: "write", Path: filepath.Join(e.card, ".quaver/tmp/x.part"), Err: syscall.ENOSPC}
	s.mu.Lock()
	p := s.failed(s.Plan.Add[0], full)
	stop := s.stopFor
	s.mu.Unlock()
	if p.Cause != CauseCard || stop == nil || !stop.Stopped {
		t.Fatalf("problem %+v stop %+v", p, stop)
	}
}
