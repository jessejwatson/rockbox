// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// Limits of a command section (DB-T06).
const (
	DefaultCommandTimeout = 30 * time.Second
	DefaultCommandItems   = 20 // max_items when it isn't set
	maxCommandOutput      = 1 << 20
)

// The environment variables a command gets besides this process's own.
const (
	EnvDate     = "QUAVER_BRIEFING_DATE"     // the day covered: 2026-12-18
	EnvTimezone = "QUAVER_BRIEFING_TIMEZONE" // its zone: Australia/Sydney
	EnvSection  = "QUAVER_BRIEFING_SECTION"  // the section's id
)

// CommandSource runs a program of the user's and reads its facts from its
// stdout: plain text, one item per line, or a JSON object
//
//	{"title": "Home server", "items": [
//	  {"text": "Backup finished", "time": "02:10", "fields": {"size_gb": 41}}]}
//
// where only an item's text is needed. time is "15:04" on the day covered,
// or RFC 3339. Item.Fields are the item's fields as the program gave them.
// A non-zero exit is an error, whatever was printed.
//
// Command sections only ever come from this computer's briefing.yaml:
// SectionConfig.LocalOnly.
type CommandSource struct{}

// Fetch runs the command.
func (CommandSource) Fetch(ctx context.Context, sc SectionConfig, env *Env, covers time.Time) (Section, error) {
	sec := Section{ID: sc.ID, Kind: sc.Kind, Title: sc.TitleOr(), Instruction: sc.Instruction, RelevantOnly: sc.RelevantOnly}
	out, err := runCommand(ctx, sc, covers)
	if err != nil {
		return sec, err
	}
	title, items, err := parseOutput(out, covers)
	if err != nil {
		return sec, err
	}
	if sc.Title == "" && title != "" {
		sec.Title = title
	}
	max := sc.MaxItems
	if max <= 0 {
		max = DefaultCommandItems
	}
	if len(items) > max {
		items = items[:max]
	}
	sec.Items = items
	return sec, nil
}

func runCommand(ctx context.Context, sc SectionConfig, covers time.Time) ([]byte, error) {
	argv := sc.Command
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return nil, errors.New("no command is set")
	}
	home, _ := os.UserHomeDir()
	if sc.Shell {
		argv = []string{"/bin/sh", "-c", strings.Join(argv, " ")}
	} else if rest, ok := strings.CutPrefix(argv[0], "~/"); ok && home != "" {
		argv = append([]string{filepath.Join(home, rest)}, argv[1:]...)
	}
	timeout := sc.Timeout
	if timeout <= 0 {
		timeout = DefaultCommandTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = home
	cmd.Env = commandEnv(os.Environ(), sc, covers)
	// Its own process group, so a timeout ends what it started too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = time.Second // something it left running holds stdout
	stdout, stderr := &capped{max: maxCommandOutput, fail: true}, &capped{max: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()

	var exit *exec.ExitError
	switch {
	case stdout.over:
		return nil, fmt.Errorf("the command printed more than %d MB", maxCommandOutput>>20)
	case errors.Is(ctx.Err(), context.DeadlineExceeded) && err != nil:
		return nil, fmt.Errorf("the command didn't finish in %s", timeout)
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.As(err, &exit):
		msg := fmt.Sprintf("the command failed (%s)", exit)
		if s := lastLine(stderr.buf.String()); s != "" {
			msg += ": " + s
		}
		return nil, errors.New(msg)
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("the command %s isn't on this computer", argv[0])
	case errors.Is(err, fs.ErrPermission):
		return nil, fmt.Errorf("%s can't be run: make it executable (chmod +x)", argv[0])
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		return nil, err
	}
	return stdout.buf.Bytes(), nil
}

// commandEnv is this process's environment without Quaver's own password
// (keychain.FromEnv: the script has no need of it), plus the briefing's
// variables.
func commandEnv(base []string, sc SectionConfig, covers time.Time) []string {
	var out []string
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "QUAVER_PASSWORD", "QUAVER_PASSWORD_FILE", EnvDate, EnvTimezone, EnvSection:
			continue
		}
		out = append(out, kv)
	}
	return append(out,
		EnvDate+"="+covers.Format("2006-01-02"),
		EnvTimezone+"="+zoneName(covers),
		EnvSection+"="+sc.ID)
}

// zoneName is a location's IANA name. time.Local only says "Local": its
// name is TZ's, or where /etc/localtime points; failing both, the day's
// offset ("+11:00").
func zoneName(day time.Time) string {
	loc := day.Location()
	if loc != time.Local {
		return loc.String()
	}
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" && !filepath.IsAbs(tz) {
		return tz
	}
	if p, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(p, "zoneinfo/"); ok {
			return name
		}
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil && len(bytes.TrimSpace(b)) > 0 {
		return string(bytes.TrimSpace(b))
	}
	return day.Format("-07:00")
}

// parseOutput reads a command's stdout (CommandSource).
func parseOutput(out []byte, covers time.Time) (title string, items []Item, err error) {
	out = bytes.TrimSpace(bytes.TrimPrefix(out, []byte("\xef\xbb\xbf")))
	if !bytes.HasPrefix(out, []byte("{")) {
		for _, l := range strings.Split(string(out), "\n") {
			if l = cleanText(l); l != "" {
				items = append(items, Item{Text: sentence(l)})
			}
		}
		return "", items, nil
	}
	v, err := decodeJSON(out)
	if err != nil {
		return "", nil, fmt.Errorf("the command's output starts with { but isn't JSON: %w", err)
	}
	doc := v.(map[string]any)
	list, isList := doc["items"].([]any)
	if !isList && doc["items"] != nil {
		return "", nil, errors.New(`the command's JSON: "items" isn't a list`)
	}
	if _, ok := doc["items"]; !ok {
		return "", nil, errors.New(`the command's JSON has no "items"`)
	}
	for i, e := range list {
		bad := func(why string) (string, []Item, error) {
			return "", nil, fmt.Errorf("the command's JSON: item %d %s", i+1, why)
		}
		m, ok := e.(map[string]any)
		if !ok {
			return bad("isn't an object")
		}
		text, ok := m["text"].(string)
		if !ok || cleanText(text) == "" {
			return bad(`has no "text"`)
		}
		it := Item{Text: sentence(cleanText(text))}
		switch t := m["time"].(type) {
		case nil:
		case string:
			if it.Time, err = itemTime(t, covers); err != nil {
				return bad(err.Error())
			}
		default:
			return bad(`has a "time" that isn't text`)
		}
		switch f := m["fields"].(type) {
		case nil:
		case map[string]any:
			for k, v := range f {
				if s := scalar(v); s != "" {
					if it.Fields == nil {
						it.Fields = map[string]string{}
					}
					it.Fields[cleanText(k)] = s
				}
			}
		default:
			return bad(`has "fields" that aren't an object`)
		}
		items = append(items, it)
	}
	t, _ := doc["title"].(string)
	return cleanText(t), items, nil
}

// itemTime reads an item's time: "15:04" on the day covered, or RFC 3339.
func itemTime(s string, covers time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse("15:04", s); err == nil {
		y, m, d := covers.Date()
		return time.Date(y, m, d, t.Hour(), t.Minute(), 0, 0, covers.Location()), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf(`has the time %q: use "15:04" or "2006-01-02T15:04:05+10:00"`, cleanText(s))
	}
	return t.In(covers.Location()), nil
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")

// lastLine is the last line with anything on it: where a script's error
// usually is.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return cleanText(lines[len(lines)-1])
}

// capped keeps output up to max bytes: past that it fails the write
// (which ends the command's output, and the command), or with fail off
// keeps the newest half onward and goes on.
type capped struct {
	buf  bytes.Buffer // not embedded: io.Copy would use its ReadFrom, past the limit
	max  int
	fail bool
	over bool
}

func (c *capped) Write(b []byte) (int, error) {
	n := len(b)
	if c.buf.Len()+n > c.max {
		if c.fail {
			c.over = true
			return 0, errors.New("too much output")
		}
		b = b[max(0, n-c.max/2):]
		c.buf.Next(max(0, c.buf.Len()-c.max/2))
	}
	c.buf.Write(b)
	return n, nil
}
