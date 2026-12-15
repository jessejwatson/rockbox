// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/agent"
)

// fakeHost runs a service command's commands: systemctl, loginctl, brew.
type fakeHost struct {
	calls    []string
	linger   string // loginctl's Linger
	lingerOK bool   // enable-linger allowed without root
	brew     string // brew --prefix ("" no brew)
	started  bool
	failCtl  bool
}

func (h *fakeHost) svc(t *testing.T, out *bytes.Buffer, exe string) *svc {
	env := map[string]string{"QUAVER_PASSWORD_FILE": "/home/me/.config/quaver/pw file"}
	return &svc{out: out, goos: "linux", user: "me", uid: 1000, exe: exe, unitDir: filepath.Join(t.TempDir(), "systemd", "user"),
		wait: 200 * time.Millisecond, getenv: func(k string) string { return env[k] },
		lookPath: func(n string) (string, error) {
			if n == "brew" && h.brew != "" {
				return "/home/linuxbrew/.linuxbrew/bin/brew", nil
			}
			return "", errors.New("not found")
		},
		running: func() *agent.Info {
			if h.started {
				return &agent.Info{PID: 4242, Version: "1.2.3"}
			}
			return nil
		},
		run: func(env []string, name string, args ...string) ([]byte, error) {
			c := strings.TrimSpace(strings.Join(env, " ") + " " + filepath.Base(name) + " " + strings.Join(args, " "))
			h.calls = append(h.calls, c)
			switch {
			case name == "loginctl" && args[0] == "show-user":
				return []byte(h.linger + "\n"), nil
			case name == "loginctl" && args[0] == "enable-linger":
				if !h.lingerOK {
					return []byte("Could not enable linger: Access denied"), errors.New("exit status 1")
				}
				h.linger = "yes"
			case name == "systemctl" && h.failCtl:
				return []byte("Failed to connect to bus: No medium found"), errors.New("exit status 1")
			case name == "systemctl" && args[1] == "restart":
				h.started = true
			case strings.HasSuffix(name, "brew") && args[0] == "--prefix":
				return []byte(h.brew + "\n"), nil
			case strings.HasSuffix(name, "brew") && args[0] == "services" && args[1] == "start":
				h.started = true
			}
			return nil, nil
		}}
}

// B1-T55: quaver agent install on a server without Homebrew: lingering,
// the unit, enabled and started, and the agent checked.
func TestAgentInstallSystemd(t *testing.T) {
	h := &fakeHost{linger: "no", lingerOK: true}
	var out bytes.Buffer
	s := h.svc(t, &out, "/home/me/.local/bin/quaver")
	if err := s.install(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	want := []string{
		"loginctl show-user me --property=Linger --value",
		"loginctl enable-linger me",
		"XDG_RUNTIME_DIR=/run/user/1000 systemctl --user daemon-reload",
		"XDG_RUNTIME_DIR=/run/user/1000 systemctl --user enable quaver-agent.service",
		"XDG_RUNTIME_DIR=/run/user/1000 systemctl --user restart quaver-agent.service",
	}
	if strings.Join(h.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s", strings.Join(h.calls, "\n"))
	}
	unit, err := os.ReadFile(filepath.Join(s.unitDir, UnitName))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"ExecStart=/home/me/.local/bin/quaver agent\n", "Restart=always\n", "WantedBy=default.target\n",
		`Environment="QUAVER_PASSWORD_FILE=/home/me/.config/quaver/pw file"` + "\n"} {
		if !strings.Contains(string(unit), w) {
			t.Fatalf("unit lacks %q:\n%s", w, unit)
		}
	}
	if o := out.String(); !strings.Contains(o, "Turned lingering on") || !strings.Contains(o, "The agent is running (pid 4242") {
		t.Fatal(o)
	}

	// uninstall: stopped, the unit removed, lingering left
	h.calls = nil
	out.Reset()
	if err := s.uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.unitDir, UnitName)); !os.IsNotExist(err) {
		t.Fatal("unit left")
	}
	if !strings.Contains(strings.Join(h.calls, "\n"), "systemctl --user disable --now quaver-agent.service") ||
		!strings.Contains(out.String(), "loginctl disable-linger me") {
		t.Fatalf("%q\n%s", h.calls, out.String())
	}
}

// Lingering needs root on this system: the exact sudo command, and the
// install carries on.
func TestAgentInstallLingerNeedsRoot(t *testing.T) {
	h := &fakeHost{linger: "no"}
	var out bytes.Buffer
	s := h.svc(t, &out, "/usr/local/bin/quaver")
	if err := s.install(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  sudo loginctl enable-linger me\n") {
		t.Fatal(out.String())
	}
}

// From Homebrew: brew services runs it (its unit), with lingering.
func TestAgentInstallBrew(t *testing.T) {
	h := &fakeHost{linger: "yes", brew: "/home/linuxbrew/.linuxbrew"}
	var out bytes.Buffer
	s := h.svc(t, &out, "/home/linuxbrew/.linuxbrew/bin/quaver")
	if err := s.install(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	calls := strings.Join(h.calls, "\n")
	if !strings.Contains(calls, "brew services start quaver") || strings.Contains(calls, "systemctl") {
		t.Fatal(calls)
	}
	if _, err := os.Stat(filepath.Join(s.unitDir, UnitName)); !os.IsNotExist(err) {
		t.Fatal("wrote a unit as well")
	}
}

// The user's service manager isn't reachable: what to do.
func TestAgentInstallNoUserManager(t *testing.T) {
	h := &fakeHost{linger: "yes", failCtl: true}
	var out bytes.Buffer
	err := h.svc(t, &out, "/usr/local/bin/quaver").install()
	if err == nil || !strings.Contains(err.Error(), "No medium found") || !strings.Contains(err.Error(), "sudo loginctl enable-linger me") {
		t.Fatal(err)
	}
}

// The agent never starts: where to look.
func TestAgentInstallNotRunning(t *testing.T) {
	h := &fakeHost{linger: "yes"}
	var out bytes.Buffer
	s := h.svc(t, &out, "/usr/local/bin/quaver")
	s.run = func([]string, string, ...string) ([]byte, error) { return []byte("yes"), nil } // never starts
	if err := s.install(); err == nil || !strings.Contains(err.Error(), "journalctl --user -u quaver-agent.service") {
		t.Fatal(err)
	}
}

func TestAgentStatus(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	h := &fakeHost{linger: "yes", started: true}
	var out bytes.Buffer
	s := h.svc(t, &out, "/usr/local/bin/quaver")
	if err := s.status(); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"Agent: running, pid 4242", "Service: not installed", "Lingering: yes",
		"Auto-mount: on, but udisksctl isn't installed", "Credentials: ", "Notifications: none"} {
		if !strings.Contains(out.String(), w) {
			t.Fatalf("no %q in\n%s", w, out.String())
		}
	}
}

func TestSystemdQuote(t *testing.T) {
	if systemdQuote("/usr/bin/quaver") != "/usr/bin/quaver" || systemdQuote(`a b"c`) != `"a b\"c"` {
		t.Fatal(systemdQuote(`a b"c`))
	}
}
