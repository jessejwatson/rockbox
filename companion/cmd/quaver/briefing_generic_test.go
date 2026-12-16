// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/keychain"
)

// quaver briefing add url, header and test (DB-T06): the token is asked
// for, sent, and never in briefing.yaml.
func TestBriefingAddURL(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	oldS, oldIn, oldNow := briefingSecrets, briefingIn, briefingNow
	defer func() { briefingSecrets, briefingIn, briefingNow = oldS, oldIn, oldNow }()
	briefingNow = func() time.Time { return time.Date(2026, 12, 17, 9, 0, 0, 0, time.Local) }
	briefingSecrets = &keychain.Auto{Keyring: &keychain.Memory{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != "s3cret" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"games": [{"home": "Sydney", "score": 3}, {"home": "Perth", "score": 1}]}`))
	}))
	defer srv.Close()
	var out bytes.Buffer
	run := func(in string, args ...string) error {
		briefingIn = strings.NewReader(in)
		return briefingCmd(&out, args)
	}
	add := func(in string, args ...string) error { return run(in, append([]string{"add", "url"}, args...)...) }

	if err := add("wrong\n", srv.URL, "--id", "scores", "--title", "Scores", "--field", "Home=games[].home", "--field", "games[].score",
		"--header", "X-Token", "--max", "1"); err != nil {
		t.Fatal(err)
	}
	if err := run("", "test", "scores"); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatal(err)
	}
	if err := run("s3cret", "header", "scores", "x-token"); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run("", "test", "scores"); err != nil {
		t.Fatal(err)
	}
	if want := "Scores, for Thursday 17 December: 1 items\n\n- Home: Sydney, 3.\n    Home = Sydney\n    score = 3\n"; out.String() != want {
		t.Fatalf("%q", out.String())
	}
	b, _ := os.ReadFile(briefing.Path())
	if strings.Contains(string(b), "s3cret") || strings.Contains(string(b), "wrong") || strings.Count(string(b), "X-Token") != 1 {
		t.Fatal(string(b))
	}

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{}, "usage"},
		{[]string{"ftp://x"}, "http://"},
		{[]string{srv.URL, "extra"}, "usage"},
		{[]string{srv.URL, "--field", "a[0"}, "without its ]"},
		{[]string{srv.URL, "--header", "X-Token: s3cret"}, "name only"},
		{[]string{srv.URL, "--header", "X-Token"}, "no value"},
		{[]string{srv.URL, "--id", "scores"}, "already a section"},
		{[]string{srv.URL, "--id", "a b"}, "one word"},
		{[]string{srv.URL, "--timeout", "1h"}, "timeout"},
	} {
		if err := add("", c.args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c.args, err)
		}
	}
	if b2, _ := os.ReadFile(briefing.Path()); !bytes.Equal(b, b2) {
		t.Fatal("a failed add changed briefing.yaml")
	}
	// the list shows the host, not the address; remove forgets the token
	out.Reset()
	if err := run("", "list"); err != nil || !strings.Contains(out.String(), "headers X-Token") || strings.Contains(out.String(), srv.URL) {
		t.Fatal(out.String(), err)
	}
	cfg, _ := briefing.Load()
	acc, _ := briefing.HeaderAccount(*cfg.Section("scores"), "X-Token")
	if err := run("", "remove", "scores"); err != nil {
		t.Fatal(err)
	}
	if s, err := briefingSecrets.Stored(acc); err == nil {
		t.Fatalf("still stored: %+v", s)
	}
}

func TestBriefingAddCommand(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("status.sh", []byte("#!/bin/sh\necho \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := briefingCmd(&out, []string{"add", "command", "--title", "Server", "./status.sh", "--title", "a b"}); err != nil {
		t.Fatal(err)
	}
	if err := briefingCmd(&out, []string{"add", "command", "--shell", "echo x | tr x y"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := briefing.Load()
	if err != nil {
		t.Fatal(err)
	}
	// saved by its full path: the agent runs in another folder
	sc := cfg.Section("command")
	if sc == nil || filepath.Base(sc.Command[0]) != "status.sh" || !filepath.IsAbs(sc.Command[0]) || cfg.Section("command-2") == nil {
		t.Fatalf("%+v", cfg.Sections)
	}
	for id, want := range map[string]string{"command": "- --title a b.\n", "command-2": "- y.\n"} {
		out.Reset()
		if err := briefingCmd(&out, []string{"test", id}); err != nil || !strings.Contains(out.String(), want) {
			t.Errorf("%s: %q %v", id, out.String(), err)
		}
	}
	for _, args := range [][]string{{}, {"--shell"}, {"--shell", "a", "b"}, {"./nope"}} {
		if err := briefingCmd(&out, append([]string{"add", "command"}, args...)); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	if err := briefingCmd(&out, []string{"test", "nope"}); err == nil || !strings.Contains(err.Error(), "command-2") {
		t.Fatal(err)
	}
}
