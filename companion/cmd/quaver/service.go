// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"quaver/internal/agent"
	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/keychain"
)

// B1-T55: `quaver agent install|uninstall|status` runs the agent as a
// service that keeps running without anyone logged in: on Linux a systemd
// user unit (brew services' when quaver came from Homebrew, else Quaver's
// own) with lingering on, so it starts at boot and stays after logout (a
// headless server). On macOS it's brew services.

// UnitName is Quaver's own systemd user unit.
const UnitName = "quaver-agent.service"

// svc is what the service commands use (fields replaced in tests).
type svc struct {
	out      io.Writer
	goos     string
	run      func(env []string, name string, args ...string) ([]byte, error)
	lookPath func(string) (string, error)
	getenv   func(string) string
	exe      string // the quaver the unit runs
	user     string
	uid      int
	unitDir  string // ~/.config/systemd/user
	running  func() *agent.Info
	wait     time.Duration // for the agent to start
	// mount looks at the USB disks for status (B1-T70); nil: not listed
	mount func(*config.Config) *device.LocalMount
}

func newSvc(out io.Writer) *svc {
	s := &svc{out: out, goos: runtime.GOOS, lookPath: exec.LookPath, getenv: os.Getenv, running: agent.Read,
		wait: 15 * time.Second, uid: os.Getuid(), mount: localMount}
	s.run = func(env []string, name string, args ...string) ([]byte, error) {
		c := exec.Command(name, args...)
		c.Env = append(os.Environ(), env...)
		return c.CombinedOutput()
	}
	if u, err := user.Current(); err == nil {
		s.user = u.Username
	}
	s.user = or(s.getenv("USER"), s.user)
	s.exe = servicePath(s.lookPath)
	home, _ := os.UserHomeDir()
	s.unitDir = filepath.Join(or(s.getenv("XDG_CONFIG_HOME"), filepath.Join(home, ".config")), "systemd", "user")
	return s
}

// servicePath is the quaver to run: as it was started when that's a full
// path or found on PATH (a symlink stays one, so an upgrade that replaces
// its target is picked up), else the executable.
func servicePath(lookPath func(string) (string, error)) string {
	if len(os.Args) > 0 {
		if filepath.IsAbs(os.Args[0]) {
			return os.Args[0]
		}
		if !strings.Contains(os.Args[0], "/") {
			if p, err := lookPath(os.Args[0]); err == nil {
				if a, err := filepath.Abs(p); err == nil {
					return a
				}
			}
		}
	}
	p, _ := os.Executable()
	return p
}

func agentServiceCmd(args []string) error {
	if len(args) == 0 {
		return agentCmd()
	}
	s := newSvc(os.Stdout)
	switch args[0] {
	case "install":
		return s.install()
	case "uninstall":
		return s.uninstall()
	case "status":
		return s.status()
	}
	return fmt.Errorf("usage: quaver agent [install|uninstall|status]")
}

// brew reports whether quaver came from Homebrew: then brew services runs it.
func (s *svc) brew() (string, bool) {
	b, err := s.lookPath("brew")
	if err != nil {
		return "", false
	}
	out, err := s.run(nil, b, "--prefix")
	prefix := strings.TrimSpace(string(out))
	if err != nil || prefix == "" {
		return "", false
	}
	return b, strings.HasPrefix(s.exe, strings.TrimRight(prefix, "/")+"/")
}

// userEnv is the environment systemctl --user and loginctl need over SSH
// or from a service: the user's runtime folder (its bus is there).
func (s *svc) userEnv() []string {
	if s.getenv("XDG_RUNTIME_DIR") != "" {
		return nil
	}
	return []string{"XDG_RUNTIME_DIR=/run/user/" + strconv.Itoa(s.uid)}
}

func (s *svc) systemctl(args ...string) ([]byte, error) {
	return s.run(s.userEnv(), "systemctl", append([]string{"--user"}, args...)...)
}

// unit is Quaver's systemd user unit.
func (s *svc) unit() string {
	var b strings.Builder
	b.WriteString("# Written by quaver agent install (B1-T55). quaver agent uninstall removes it.\n")
	b.WriteString("[Unit]\nDescription=Quaver sync agent: syncs the player when it's plugged in\n")
	b.WriteString("Documentation=https://github.com/jessejwatson/rockbox/blob/quaver/docs/quaver/INSTALL.md\n\n")
	b.WriteString("[Service]\n")
	fmt.Fprintf(&b, "ExecStart=%s agent\n", systemdQuote(s.exe))
	// an upgrade or a quaver of another version ends the agent (status
	// 75): it's started again, as the installed version
	b.WriteString("Restart=always\nRestartSec=5\n")
	for _, k := range []string{keychain.EnvPasswordFile, "QUAVER_CONFIG_DIR", "QUAVER_LOG_DIR"} {
		if v := s.getenv(k); v != "" {
			fmt.Fprintf(&b, "Environment=%s\n", systemdQuote(k+"="+v))
		}
	}
	b.WriteString("\n[Install]\nWantedBy=default.target\n")
	return b.String()
}

// systemdQuote quotes a word for a unit file when it needs it.
func systemdQuote(s string) string {
	if !strings.ContainsAny(s, " \t\"'\\") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func (s *svc) install() error {
	if s.goos == "darwin" {
		return s.brewServices("start")
	}
	if s.goos != "linux" {
		return fmt.Errorf("quaver agent install is for Linux and macOS")
	}
	fmt.Fprintf(s.out, "Installing the sync agent as a service for %s, running %s\n", s.user, s.exe)
	// lingering first: it starts the user's service manager, which
	// systemctl --user needs over SSH
	s.linger()
	if b, ok := s.brew(); ok {
		if out, err := s.run(s.userEnv(), b, "services", "start", control.ServiceName()); err != nil {
			return fmt.Errorf("brew services start %s: %v\n%s", control.ServiceName(), err, out)
		}
		fmt.Fprintf(s.out, "Started with brew services (%s).\n", control.ServiceName())
	} else {
		p := filepath.Join(s.unitDir, UnitName)
		if err := os.MkdirAll(s.unitDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(s.unit()), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(s.out, "Wrote %s\n", p)
		for _, args := range [][]string{{"daemon-reload"}, {"enable", UnitName}, {"restart", UnitName}} {
			if out, err := s.systemctl(args...); err != nil {
				return fmt.Errorf("systemctl --user %s: %v: %s\n%s", strings.Join(args, " "), err, strings.TrimSpace(string(out)),
					"The user's service manager isn't reachable. Log in again (or run: sudo loginctl enable-linger "+s.user+
						"), then run quaver agent install again.")
			}
		}
		fmt.Fprintf(s.out, "Enabled and started %s.\n", UnitName)
	}
	return s.checkRunning()
}

// linger makes the user's services start at boot and stay after logout.
func (s *svc) linger() {
	out, _ := s.run(nil, "loginctl", "show-user", s.user, "--property=Linger", "--value")
	if strings.TrimSpace(string(out)) == "yes" {
		fmt.Fprintln(s.out, "Lingering is on: the agent runs from boot, without anyone logged in.")
		return
	}
	if out, err := s.run(nil, "loginctl", "enable-linger", s.user); err != nil {
		fmt.Fprintf(s.out, "Couldn't turn lingering on (%s). Without it the agent stops when you log out. Run:\n"+
			"  sudo loginctl enable-linger %s\n", strings.TrimSpace(string(out)), s.user)
		return
	}
	fmt.Fprintln(s.out, "Turned lingering on: the agent runs from boot, without anyone logged in.")
}

// checkRunning waits for the agent to start and says so, or what to look at.
func (s *svc) checkRunning() error {
	deadline := time.Now().Add(s.wait)
	for {
		if a := s.running(); a != nil {
			fmt.Fprintf(s.out, "The agent is running (pid %d, quaver %s). It syncs the player when it's plugged in.\n", a.PID, or(a.Version, "?"))
			return nil
		}
		if !time.Now().Before(deadline) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("the agent didn't start. See: systemctl --user status %s, and journalctl --user -u %s", s.unitShown(), s.unitShown())
}

func (s *svc) unitShown() string {
	if _, ok := s.brew(); ok {
		return "homebrew." + control.ServiceName()
	}
	return UnitName
}

func (s *svc) brewServices(verb string) error {
	b, err := s.lookPath("brew")
	if err != nil {
		return errors.New("brew not found: install quaver with Homebrew, then run quaver agent install")
	}
	if out, err := s.run(nil, b, "services", verb, control.ServiceName()); err != nil {
		return fmt.Errorf("brew services %s %s: %v\n%s", verb, control.ServiceName(), err, out)
	}
	fmt.Fprintf(s.out, "brew services %s %s: done.\n", verb, control.ServiceName())
	if verb == "start" {
		return s.checkRunning()
	}
	return nil
}

func (s *svc) uninstall() error {
	if s.goos == "darwin" {
		return s.brewServices("stop")
	}
	if b, ok := s.brew(); ok {
		if out, err := s.run(s.userEnv(), b, "services", "stop", control.ServiceName()); err != nil {
			return fmt.Errorf("brew services stop %s: %v\n%s", control.ServiceName(), err, out)
		}
		fmt.Fprintf(s.out, "Stopped brew services' %s.\n", control.ServiceName())
	}
	p := filepath.Join(s.unitDir, UnitName)
	if _, err := os.Stat(p); err == nil {
		if out, err := s.systemctl("disable", "--now", UnitName); err != nil {
			fmt.Fprintf(s.out, "systemctl --user disable --now %s: %v: %s\n", UnitName, err, strings.TrimSpace(string(out)))
		}
		if err := os.Remove(p); err != nil {
			return err
		}
		_, _ = s.systemctl("daemon-reload")
		fmt.Fprintf(s.out, "Stopped the agent and removed %s.\n", p)
	}
	fmt.Fprintf(s.out, "Lingering is left as it is (turn it off with: loginctl disable-linger %s).\n", s.user)
	return nil
}

// usbDisks lists the USB disks plugged in and why each isn't a card here
// (B1-T70). Without the agent, auto-mount mounts them first, as the
// terminal UI would: what udisks says is the reason.
func (s *svc) usbDisks(cfg *config.Config) {
	if cfg == nil {
		cfg = config.Defaults()
	}
	l := s.mount(cfg)
	if l.M == nil {
		return
	}
	if l.Mounts() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		l.Scan(ctx)
		cancel()
	}
	ds, err := l.M.Disks()
	switch {
	case err != nil:
		fmt.Fprintf(s.out, "USB disks: can't list them (%v)\n", err)
		return
	case len(ds) == 0:
		fmt.Fprintln(s.out, "USB disks: none plugged in. Plug in the player and turn on USB mode on it (lsblk lists it once it's seen)")
		return
	}
	fmt.Fprintln(s.out, "USB disks:")
	roots := append(device.Roots(cfg.Agent.WatchPaths), l.Roots()...)
	for _, d := range ds {
		fmt.Fprintln(s.out, "  "+l.Line(d, roots))
	}
}

func (s *svc) status() error {
	w := s.out
	if a := s.running(); a != nil {
		fmt.Fprintf(w, "Agent: running, pid %d, quaver %s, since %s\n", a.PID, or(a.Version, "?"), a.Started.Local().Format("2006-01-02 15:04"))
	} else {
		fmt.Fprintln(w, "Agent: not running")
	}
	if s.goos == "linux" {
		if _, ok := s.brew(); ok {
			fmt.Fprintf(w, "Service: brew services (%s)\n", control.ServiceName())
		} else if _, err := os.Stat(filepath.Join(s.unitDir, UnitName)); err == nil {
			active, _ := s.systemctl("is-active", UnitName)
			enabled, _ := s.systemctl("is-enabled", UnitName)
			fmt.Fprintf(w, "Service: %s: %s, %s\n", UnitName, strings.TrimSpace(string(active)), strings.TrimSpace(string(enabled)))
		} else {
			fmt.Fprintln(w, "Service: not installed (quaver agent install)")
		}
		ling, _ := s.run(nil, "loginctl", "show-user", s.user, "--property=Linger", "--value")
		fmt.Fprintf(w, "Lingering: %s\n", or(strings.TrimSpace(string(ling)), "unknown"))
		cfg, _ := config.Load()
		switch {
		case cfg != nil && !cfg.Agent.AutoMount:
			fmt.Fprintln(w, "Auto-mount: off (agent.auto_mount in config.yaml)")
		default:
			if _, err := s.lookPath("udisksctl"); err != nil {
				fmt.Fprintln(w, "Auto-mount: on, but udisksctl isn't installed (sudo apt install udisks2)")
			} else {
				fmt.Fprintln(w, "Auto-mount: on (udisksctl)")
			}
		}
		if s.mount != nil {
			s.usbDisks(cfg)
		}
	}
	for _, l := range briefingScheduler(nil).Status() { // DB-T07
		fmt.Fprintln(w, l)
	}
	fmt.Fprintf(w, "Credentials: %s\n", keychain.Default.Where())
	if s.goos == "linux" && !device.HasDesktop(s.getenv, func(p string) bool { _, err := os.Stat(p); return err == nil }) {
		fmt.Fprintln(w, "Notifications: none (no desktop); the log has everything")
	}
	return nil
}
