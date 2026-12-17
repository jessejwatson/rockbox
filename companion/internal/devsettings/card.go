// SPDX-License-Identifier: GPL-2.0-or-later
package devsettings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"quaver/internal/scrobble"

	"quaver/internal/config"
)

// Paths on the card.
func ConfigPath(mount string) string  { return filepath.Join(mount, ".rockbox", "config.cfg") }
func ResumePath(mount string) string  { return filepath.Join(mount, ".rockbox", ".resume.cfg") }
func PendingPath(mount string) string { return filepath.Join(mount, ".quaver", "pending-settings.cfg") }
func AppliedPath(mount string) string {
	return filepath.Join(mount, ".quaver", "settings-applied.json")
}

// resumeSettings are the sound settings the player keeps in .resume.cfg
// rather than config.cfg (SYSTEM_STATUS_SOUND and F_SOUNDSETTING status
// items in apps/settings_list.c).
var resumeSettings = []string{"volume", "pitch", "speed"}

// State is a card's settings: what the player saved, and what is queued.
type State struct {
	Current File // config.cfg, with volume from .resume.cfg
	Pending File // pending-settings.cfg: not applied yet
}

// saved is the file the player saved last: it writes its settings to
// config.cfg.new and .resume.cfg.new, and renames them over config.cfg and
// .resume.cfg only at its next boot (apps/settings.c), so a .new file is
// newer than the one it replaces, and whole (USA-T12).
func saved(path string) string {
	if _, err := os.Stat(path + ".new"); err == nil {
		return path + ".new"
	}
	return path
}

// Read loads a card's settings.
func Read(mount string) (*State, error) {
	cur, err := Load(saved(ConfigPath(mount)))
	if err != nil {
		return nil, err
	}
	res, err := Load(saved(ResumePath(mount)))
	if err != nil {
		return nil, err
	}
	for _, n := range resumeSettings {
		if v, ok := res.Get(n); ok {
			cur.Set(n, v)
		}
	}
	pend, err := Load(PendingPath(mount))
	if err != nil {
		return nil, err
	}
	return &State{Current: cur, Pending: pend}, nil
}

// Effective is the card's settings once the pending file is applied.
func (s *State) Effective() File { return s.Current.Overlay(s.Pending) }

// Value returns a setting's value after pending changes, whether it comes
// from the pending file, and whether either file has it.
func (s *State) Value(name string) (value string, pending, set bool) {
	if v, ok := s.Pending.Get(name); ok {
		return v, true, true
	}
	v, ok := s.Current.Get(name)
	return v, false, ok
}

// Queue validates changes and adds them to the card's pending file. Nothing
// is written unless every change is valid. A change back to the value the
// player already has drops it from the pending file.
func Queue(mount string, changes File) error {
	s, err := Read(mount)
	if err != nil {
		return err
	}
	for _, c := range changes {
		v, err := Validate(c.Name, c.Value)
		if err != nil {
			return err
		}
		if cur, ok := s.Current.Get(c.Name); ok && cur == v {
			s.Pending.Delete(c.Name)
			continue
		}
		s.Pending.Set(c.Name, v)
	}
	return writePending(mount, s.Pending)
}

// Discard drops queued changes (all of them when names is empty).
func Discard(mount string, names ...string) error {
	s, err := Read(mount)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		s.Pending = nil
	}
	for _, n := range names {
		s.Pending.Delete(n)
	}
	return writePending(mount, s.Pending)
}

func writePending(mount string, f File) error {
	if len(f) == 0 {
		if err := os.Remove(PendingPath(mount)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return config.WriteAtomic(PendingPath(mount), f.Bytes(
		"Quaver companion: settings for the player to apply on its next boot",
		"or when USB is unplugged. It deletes this file once they're applied."), 0o644)
}

// Rejection is a setting the player didn't apply, and why.
type Rejection struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Applied is settings-applied.json: what the player did with the last
// pending file.
type Applied struct {
	Time     time.Time   `json:"time"`
	Applied  []string    `json:"applied"`
	Rejected []Rejection `json:"rejected"`
}

// UnmarshalJSON accepts time as RFC 3339 or as the player's Unix seconds.
// The player's clock is local time with no zone (as in the play log), so
// its seconds are local wall-clock seconds: shifted by this computer's zone,
// as scrobble.Time does. A clock that looks wrong gives a zero time.
func (a *Applied) UnmarshalJSON(b []byte) error {
	var raw struct {
		Time     json.RawMessage `json:"time"`
		Applied  []string        `json:"applied"`
		Rejected []Rejection     `json:"rejected"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	a.Applied, a.Rejected = raw.Applied, raw.Rejected
	t := bytes.TrimSpace(raw.Time)
	switch {
	case len(t) == 0 || string(t) == "null":
		a.Time = time.Time{}
	case t[0] == '"':
		return json.Unmarshal(t, &a.Time)
	default:
		n, err := strconv.ParseInt(string(t), 10, 64)
		if err != nil {
			return fmt.Errorf("time: %w", err)
		}
		a.Time, _ = scrobble.Time(n, false, time.Now())
	}
	return nil
}

// ReadApplied reads the player's last result; nil if there is none.
func ReadApplied(mount string) (*Applied, error) {
	b, err := os.ReadFile(AppliedPath(mount))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var a Applied
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("settings-applied.json: %w", err)
	}
	return &a, nil
}

// Summary is one line about an Applied result.
func (a *Applied) Summary() string {
	when := "at an unknown time"
	if !a.Time.IsZero() {
		when = a.Time.Local().Format("2 Jan 15:04")
	}
	s := fmt.Sprintf("The player applied %d setting%s (%s)", len(a.Applied), plural(len(a.Applied)), when)
	if len(a.Rejected) > 0 {
		s += fmt.Sprintf(" and rejected %d", len(a.Rejected))
	}
	return s + "."
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Export writes the card's settings, with pending changes, as a .cfg file.
func Export(mount, path, title string) (int, error) {
	s, err := Read(mount)
	if err != nil {
		return 0, err
	}
	return WriteExport(s.Effective(), path, title)
}

// WriteExport writes settings as an export (B1-T54: also from this
// computer's copy of an unplugged card).
func WriteExport(f File, path, title string) (int, error) {
	return len(f), config.WriteAtomic(path, f.Bytes(
		"Quaver player settings: "+title+", "+time.Now().Format("2006-01-02 15:04"),
		"Import with: quaver settings import <this file>"), 0o644)
}

// Skipped is a line of an imported file that wasn't queued.
type Skipped struct {
	Name, Reason string
}

// Import queues the settings in a .cfg file (an export, or any Rockbox .cfg
// such as a theme). Names the player doesn't know and invalid values are
// skipped and listed; the rest are queued together.
func Import(mount, path string) (queued int, skipped []Skipped, err error) {
	ok, skipped, err := Collect(path)
	if err != nil {
		return 0, skipped, err
	}
	return len(ok), skipped, Queue(mount, ok)
}

// Collect reads the settings of a .cfg file that the player can use, and
// lists the lines it skipped (Import, without queueing them).
func Collect(path string) (ok File, skipped []Skipped, err error) {
	f, err := Load(path)
	if err != nil {
		return nil, nil, err
	}
	if f == nil {
		if _, serr := os.Stat(path); serr != nil {
			return nil, nil, serr
		}
	}
	for _, e := range f {
		name, err := Resolve(e.Name)
		if err != nil {
			skipped = append(skipped, Skipped{e.Name, "the player has no such setting"})
			continue
		}
		v, err := Validate(name, e.Value)
		if err != nil {
			skipped = append(skipped, Skipped{e.Name, err.Error()})
			continue
		}
		ok.Set(name, v)
	}
	if len(ok) == 0 {
		return nil, skipped, fmt.Errorf("%s has no settings the player can use", path)
	}
	return ok, skipped, nil
}

// ProfilePath is the Mac-side copy of a device's settings, in the
// companion's config directory, by device id.
func ProfilePath(deviceID string) string {
	return filepath.Join(config.Dir(), "profiles", deviceID+".cfg")
}

// SaveProfile keeps a copy of the card's settings (with pending changes)
// on this computer.
func SaveProfile(mount string, dev *config.Device) (string, int, error) {
	p := ProfilePath(dev.ID)
	n, err := Export(mount, p, dev.Name)
	return p, n, err
}

// RestoreProfile queues the saved copy back onto the card.
func RestoreProfile(mount string, dev *config.Device) (int, []Skipped, error) {
	p := ProfilePath(dev.ID)
	if _, err := os.Stat(p); err != nil {
		return 0, nil, fmt.Errorf("no saved settings for %s on this computer (save them first)", dev.Name)
	}
	return Import(mount, p)
}
