// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"quaver/internal/agent"
)

// fakeInstall puts a quaver at path that says version (a new file, as
// brew upgrade makes).
func fakeInstall(t *testing.T, path, version string) {
	t.Helper()
	script := "#!/bin/sh\n[ \"$1\" = version ] && echo 'quaver " + version + " (channel beta)'\n"
	if err := os.WriteFile(path+".new", []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
}

// TestHelperAgent is the child process of TestAgentProcessRestartsAfterUpgrade:
// `quaver agent` as version 1.0, launched from $QUAVER_TEST_AGENT_BIN.
func TestHelperAgent(t *testing.T) {
	bin := os.Getenv("QUAVER_TEST_AGENT_BIN")
	if bin == "" {
		t.Skip("child process of TestAgentProcessRestartsAfterUpgrade")
	}
	Version = "1.0"
	agentLaunchPath = func() string { return bin }
	agent.DefaultUpgradeEvery = 50 * time.Millisecond
	os.Exit(exitCode(run([]string{"agent"})))
}

// B1-T20: the agent process, when another version is installed, exits with
// exitRestart (so brew services' systemd unit, Restart=on-failure,
// restarts it too, not only launchd's KeepAlive). Stopped (SIGTERM: brew
// services stop), it exits 0, which systemd leaves stopped.
func TestAgentProcessRestartsAfterUpgrade(t *testing.T) {
	for _, upgrade := range []bool{true, false} {
		dir := t.TempDir()
		bin := filepath.Join(dir, "quaver")
		fakeInstall(t, bin, "1.0")
		logDir := t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperAgent$")
		cmd.Env = append(os.Environ(), "QUAVER_TEST_AGENT_BIN="+bin, "QUAVER_LOG_DIR="+logDir,
			"QUAVER_CONFIG_DIR="+t.TempDir())
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		deadline := time.Now().Add(10 * time.Second)
		for { // started (its log line comes after its signal handler)
			if b, err := os.ReadFile(filepath.Join(logDir, "quaver.log")); err == nil && strings.Contains(string(b), `msg="agent started"`) {
				break
			}
			if time.Now().After(deadline) {
				cmd.Process.Kill()
				t.Fatal("the agent didn't start")
			}
			time.Sleep(10 * time.Millisecond)
		}
		if upgrade {
			fakeInstall(t, bin, "1.1")
		} else {
			cmd.Process.Signal(syscall.SIGTERM)
		}
		var err error
		select {
		case err = <-done:
		case <-time.After(15 * time.Second): // the agent polls every 3 s
			cmd.Process.Kill()
			t.Fatalf("upgrade %v: the agent didn't exit", upgrade)
		}
		var ee *exec.ExitError
		switch {
		case upgrade && (!errors.As(err, &ee) || ee.ExitCode() != exitRestart):
			t.Fatalf("after an upgrade: %v, want exit status %d", err, exitRestart)
		case !upgrade && err != nil:
			t.Fatalf("stopped: %v, want exit status 0", err)
		}
		if _, err := os.Stat(filepath.Join(logDir, "agent.pid")); !os.IsNotExist(err) {
			t.Fatalf("upgrade %v: the pid file is left: %v", upgrade, err)
		}
	}
}
