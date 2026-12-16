// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/usbstatus"
)

// Prepare makes a briefing's episode files (spoken audio, chapters,
// notes) in dir, a folder the scheduler owns, with no card needed. It
// writes PreparedFile last: a dir is ready only once it's there (DB-T03
// sets it). nil: dir has the facts and the script only.
var Prepare func(ctx context.Context, f Facts, s Script, cfg *Config, dir string, log *slog.Logger) error

// Deliver puts a prepared briefing (dir, from Prepare) on the card at
// mount: its files and state.json. It takes the card's lock itself
// (device.ErrLocked: a sync has it), and does nothing if the card has it
// already (DB-T03 sets it). nil: no voice in this version, so a scheduled
// briefing is made but never delivered.
var Deliver func(ctx context.Context, mount, dir string, cfg *Config, log *slog.Logger) error

// PreparedFile is what Prepare writes last in a ready briefing's folder.
const PreparedFile = "prepared.json"

// Ready is a scheduled briefing made and kept to deliver: to the cards
// plugged in at the time, and to others as they're plugged in, while it's
// still for that day.
type Ready struct {
	Covers string    `json:"covers"` // the day, 2006-01-02
	Dir    string    `json:"dir"`    // its files (Prepare's)
	Made   time.Time `json:"made"`
	Writer string    `json:"writer"`
	// Delivered are the cards (device ids) it was put on.
	Delivered []string `json:"delivered,omitempty"`
}

// Held is a card a sync left unmounted (not ejected) for the next run,
// which mounts it again (DB-T07).
type Held struct {
	ID    string    `json:"id"`  // its device id
	Dev   string    `json:"dev"` // /dev/sdb1, /dev/disk4s1
	Since time.Time `json:"since"`
	// LastTry is the last time it was mounted again for a delivery that
	// failed.
	LastTry time.Time `json:"last_try,omitempty"`
}

// scheduleState is the scheduler's record (briefing/schedule.json).
type scheduleState struct {
	LastRun time.Time `json:"last_run,omitempty"` // the run last made (its time)
	// a run that failed: tried again every RetryEvery while it's due
	FailedRun time.Time `json:"failed_run,omitempty"`
	LastTry   time.Time `json:"last_try,omitempty"`
	LastErr   string    `json:"last_err,omitempty"`
	Ready     *Ready    `json:"ready,omitempty"`
	Held      []Held    `json:"held,omitempty"`
}

// Scheduler makes the scheduled briefing (DB-T07) and delivers it. The
// agent calls Tick as it looks for cards (every few seconds): it compares
// the wall clock with the schedule each time, so a run missed while the
// computer slept is made when it wakes, within CatchUp.
type Scheduler struct {
	Load func() (*Config, error) // default Load
	Env  func() *Env             // the sources' environment; default a new Env
	Now  func() time.Time
	Dir  string // the state and the ready briefings; default config.Dir()/briefing
	Log  *slog.Logger
	// DeviceID is a card's id (default: its device.yaml's).
	DeviceID func(mount string) string
	// Eject ejects a card after a delivery, as after a sync (the card's
	// eject when done): nil, not ejected.
	Eject func(mount string) error
	// MountAgain mounts a held card again (default device.MountAgain),
	// and Unmount unmounts it again when its delivery failed (default
	// device.Unmount).
	MountAgain func(dev string) (string, error)
	Unmount    func(mount string) (string, error)
	// RetryEvery is the wait before trying a failed run, or a held card's
	// delivery, again (default 5 minutes).
	RetryEvery time.Duration

	mu sync.Mutex

	qmu   sync.Mutex
	quiet map[string]string // device id → mount: mounted again for a delivery
	next  time.Time         // the next run, as the last Tick saw it
}

var stateMu sync.Mutex // the state file, between a Tick and a sync

func (s *Scheduler) defaults() {
	if s.Load == nil {
		s.Load = Load
	}
	if s.Env == nil {
		s.Env = func() *Env { return &Env{} }
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.Dir == "" {
		s.Dir = filepath.Join(config.Dir(), "briefing")
	}
	if s.Log == nil {
		s.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if s.DeviceID == nil {
		s.DeviceID = func(mount string) string {
			if d, err := config.LoadDevice(mount); err == nil {
				return d.ID
			}
			return ""
		}
	}
	if s.MountAgain == nil {
		s.MountAgain = device.MountAgain
	}
	if s.Unmount == nil {
		s.Unmount = device.Unmount
	}
	if s.RetryEvery == 0 {
		s.RetryEvery = 5 * time.Minute
	}
}

func (s *Scheduler) statePath() string { return filepath.Join(s.Dir, "schedule.json") }

func (s *Scheduler) load() scheduleState {
	var st scheduleState
	if b, err := os.ReadFile(s.statePath()); err == nil {
		if json.Unmarshal(b, &st) != nil {
			s.Log.Warn("briefing: schedule.json unreadable; starting again", "path", s.statePath())
			st = scheduleState{}
		}
	}
	return st
}

func (s *Scheduler) save(st scheduleState) {
	b, _ := json.MarshalIndent(st, "", "  ")
	err := os.MkdirAll(s.Dir, 0o755)
	if err == nil {
		err = config.WriteAtomic(s.statePath(), b, 0o644)
	}
	if err != nil {
		s.Log.Warn("briefing: schedule state not saved", "err", err)
	}
}

// update changes the state file under its lock.
func (s *Scheduler) update(f func(*scheduleState)) scheduleState {
	stateMu.Lock()
	defer stateMu.Unlock()
	st := s.load()
	f(&st)
	s.save(st)
	return st
}

func (s *Scheduler) state() scheduleState {
	stateMu.Lock()
	defer stateMu.Unlock()
	return s.load()
}

// Next is the next scheduled run (zero: none, or the briefing is off).
func (s *Scheduler) Next() time.Time {
	s.defaults()
	cfg, err := s.Load()
	if err != nil || !cfg.Enabled {
		return time.Time{}
	}
	sched, err := cfg.ScheduleOf()
	loc, lerr := cfg.Location()
	if err != nil || lerr != nil {
		return time.Time{}
	}
	return sched.Next(s.Now(), loc)
}

// NextSeen is the next run as the last Tick saw it, without reading
// anything (for the USB status block, DB-T09); zero: none, or no Tick
// yet.
func (s *Scheduler) NextSeen() time.Time {
	s.qmu.Lock()
	defer s.qmu.Unlock()
	return s.next
}

// Hold records a card a sync left unmounted, not ejected, for the next
// run (DB-T07): the run mounts it again (its device, dev), delivers the
// briefing and ejects it.
func (s *Scheduler) Hold(id, dev string) {
	s.defaults()
	s.update(func(st *scheduleState) {
		st.Held = slices.DeleteFunc(st.Held, func(h Held) bool { return h.ID == id || h.Dev == dev })
		st.Held = append(st.Held, Held{ID: id, Dev: dev, Since: s.Now()})
	})
}

// Release forgets a held card: it was plugged in again.
func (s *Scheduler) Release(id string) {
	s.defaults()
	if !slices.ContainsFunc(s.state().Held, func(h Held) bool { return h.ID == id }) {
		return
	}
	s.update(func(st *scheduleState) {
		st.Held = slices.DeleteFunc(st.Held, func(h Held) bool { return h.ID == id })
	})
}

// Quiet reports a card mounted again for a delivery: the agent doesn't
// sync it (agent.Agent.Quiet).
func (s *Scheduler) Quiet(mount string) bool {
	s.qmu.Lock()
	n := len(s.quiet)
	s.qmu.Unlock()
	if n == 0 {
		return false
	}
	s.defaults()
	id := s.DeviceID(mount)
	s.qmu.Lock()
	defer s.qmu.Unlock()
	_, ok := s.quiet[id]
	return ok && id != ""
}

func (s *Scheduler) setQuiet(id, mount string) {
	s.qmu.Lock()
	defer s.qmu.Unlock()
	if s.quiet == nil {
		s.quiet = map[string]string{}
	}
	s.quiet[id] = mount
}

// unquiet forgets the cards mounted again that are gone (ejected).
func (s *Scheduler) unquiet() {
	s.qmu.Lock()
	defer s.qmu.Unlock()
	for id, m := range s.quiet {
		if m == "" {
			continue
		}
		if _, err := os.Stat(config.DevicePath(m)); err != nil {
			delete(s.quiet, id)
		}
	}
}

// Tick makes the run that's due, if any, then delivers a ready briefing
// to the cards held for it (mounted again) and to the cards given
// (plugged in and idle: synced since they were plugged in, no sync
// running). One at a time.
func (s *Scheduler) Tick(ctx context.Context, idle []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.defaults()
	s.unquiet()
	cfg, err := s.Load()
	if err != nil {
		return // the sync says so; nothing scheduled meanwhile
	}
	sched, err := cfg.ScheduleOf()
	if err != nil {
		s.Log.Warn("briefing: schedule not used", "err", err)
		return
	}
	loc, err := cfg.Location()
	if err != nil {
		return
	}
	now := s.Now()
	st := s.state()
	if cfg.Enabled {
		if at, ok := sched.Due(now, st.LastRun, loc); ok && (!st.FailedRun.Equal(at) || now.Sub(st.LastTry) >= s.RetryEvery) {
			st = s.run(ctx, cfg, st, at, now)
		}
	}
	next := time.Time{}
	if cfg.Enabled {
		next = sched.Next(now, loc)
	}
	s.qmu.Lock()
	s.next = next
	s.qmu.Unlock()
	if r := st.Ready; r != nil && s.current(r, now, loc) && Deliver != nil {
		for _, h := range st.Held {
			if !slices.Contains(r.Delivered, h.ID) && now.Sub(h.LastTry) >= s.RetryEvery {
				s.deliverHeld(ctx, cfg, h)
			}
		}
		for _, m := range idle {
			s.deliver(ctx, cfg, m)
		}
	}
	s.expireHeld(now)
	s.cleanup(now, loc)
}

// run makes the briefing for the run at `at` (covering its day) and keeps
// it ready.
func (s *Scheduler) run(ctx context.Context, cfg *Config, st scheduleState, at, now time.Time) scheduleState {
	if late := now.Sub(at); late > time.Minute {
		s.Log.Info("briefing: making the scheduled briefing late (the computer was asleep or off)", "at", at.Format("15:04"), "late", late.Round(time.Minute).String())
	} else {
		s.Log.Info("briefing: making the scheduled briefing", "at", at.Format("15:04"))
	}
	r, err := s.make(ctx, cfg, at, now)
	if err != nil {
		s.Log.Warn("briefing: the scheduled briefing failed; trying again in a while", "err", err, "retry", s.RetryEvery.String())
		return s.update(func(st *scheduleState) { st.FailedRun, st.LastTry, st.LastErr = at, now, err.Error() })
	}
	st = s.update(func(st *scheduleState) {
		if st.Ready != nil && st.Ready.Dir != r.Dir {
			os.RemoveAll(st.Ready.Dir)
		}
		st.LastRun, st.FailedRun, st.LastErr, st.Ready = at, time.Time{}, "", r
	})
	s.Log.Info("briefing: scheduled briefing ready", "covers", r.Covers, "writer", r.Writer, "dir", r.Dir)
	return st
}

func (s *Scheduler) make(ctx context.Context, cfg *Config, at, now time.Time) (*Ready, error) {
	w, err := WriterFor(cfg, "")
	if err != nil {
		s.Log.Warn("briefing: the template writer stands in", "err", err)
		w = TemplateWriter{}
	}
	env := s.Env()
	if env.Log == nil {
		env.Log = s.Log
	}
	f, sc, err := MakeFor(ctx, cfg, env, w, now, at)
	if err != nil {
		return nil, err
	}
	day := f.Covers.Format("2006-01-02")
	dir := filepath.Join(s.Dir, "ready", day+"-"+strconv.FormatInt(now.Unix(), 10))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := writeJSON(filepath.Join(dir, "facts.json"), f); err != nil {
		return nil, err
	}
	if err := writeJSON(filepath.Join(dir, "script.json"), sc); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "script.txt"), []byte(sc.Text()+"\n"), 0o644); err != nil {
		return nil, err
	}
	if Prepare != nil {
		err := Prepare(ctx, f, sc, cfg, dir, s.Log)
		if _, serr := os.Stat(filepath.Join(dir, PreparedFile)); err == nil && serr != nil {
			err = errors.New(PreparedFile + " wasn't written")
		}
		if err != nil {
			os.RemoveAll(dir)
			return nil, fmt.Errorf("the episode: %w", err)
		}
	}
	return &Ready{Covers: day, Dir: dir, Made: now, Writer: sc.Writer}, nil
}

// current reports whether a ready briefing is still for today or later.
func (s *Scheduler) current(r *Ready, now time.Time, loc *time.Location) bool {
	return r.Covers >= now.In(loc).Format("2006-01-02")
}

// deliverHeld mounts a held card again, delivers the briefing and ejects
// it. A card that isn't there any more (unplugged, or another in its
// place) is forgotten; a delivery that fails is tried again in
// RetryEvery, the card unmounted meanwhile.
func (s *Scheduler) deliverHeld(ctx context.Context, cfg *Config, h Held) {
	s.setQuiet(h.ID, "") // before it's mounted: the agent mustn't sync it
	mount, err := s.MountAgain(h.Dev)
	if err != nil {
		s.Log.Info("briefing: the held card isn't there to mount again (unplugged?); it gets the briefing when it's plugged in", "dev", h.Dev, "err", err)
		s.qmu.Lock()
		delete(s.quiet, h.ID)
		s.qmu.Unlock()
		s.Release(h.ID)
		return
	}
	s.setQuiet(h.ID, mount)
	if id := s.DeviceID(mount); id != h.ID {
		s.Log.Warn("briefing: another card is on the held card's device; unmounted again", "dev", h.Dev, "mount", mount)
		if _, err := s.Unmount(mount); err != nil {
			s.Log.Warn("briefing: not unmounted", "mount", mount, "err", err)
		}
		s.Release(h.ID)
		return
	}
	s.Log.Info("briefing: the held card mounted again for the scheduled briefing", "mount", mount)
	if !s.deliver(ctx, cfg, mount) {
		now := s.Now()
		s.update(func(st *scheduleState) {
			for i := range st.Held {
				if st.Held[i].ID == h.ID {
					st.Held[i].LastTry = now
				}
			}
		})
		if _, err := s.Unmount(mount); err != nil {
			s.Log.Warn("briefing: the held card not unmounted again", "mount", mount, "err", err)
		}
		return
	}
	s.Release(h.ID)
}

// expireHeld forgets held cards after HoldFor and CatchUp: they stay
// unmounted, safe to unplug, and get a briefing at their next sync.
func (s *Scheduler) expireHeld(now time.Time) {
	st := s.state()
	if !slices.ContainsFunc(st.Held, func(h Held) bool { return now.Sub(h.Since) > HoldFor+CatchUp }) {
		return
	}
	s.update(func(st *scheduleState) {
		st.Held = slices.DeleteFunc(st.Held, func(h Held) bool { return now.Sub(h.Since) > HoldFor+CatchUp })
	})
}

// deliver puts the ready briefing on a card that doesn't have it, says so
// on its USB status block, then ejects it. It reports whether the card
// has it.
func (s *Scheduler) deliver(ctx context.Context, cfg *Config, mount string) bool {
	id := s.DeviceID(mount)
	r := s.state().Ready
	if r == nil || id == "" {
		return false
	}
	if slices.Contains(r.Delivered, id) {
		return true
	}
	if err := Deliver(ctx, mount, r.Dir, cfg, s.Log); err != nil {
		if !errors.Is(err, device.ErrLocked) { // a sync has it: next time
			s.Log.Warn("briefing: scheduled briefing not delivered", "mount", mount, "err", err)
		}
		return false
	}
	s.update(func(st *scheduleState) {
		if st.Ready != nil && st.Ready.Dir == r.Dir && !slices.Contains(st.Ready.Delivered, id) {
			st.Ready.Delivered = append(st.Ready.Delivered, id)
		}
	})
	s.Log.Info("briefing: scheduled briefing delivered", "mount", mount, "covers", r.Covers)
	if b, _, _, err := usbstatus.Read(usbstatus.Path(mount)); err == nil {
		b.State, b.Kind, b.Percent, b.Title = usbstatus.Done, usbstatus.KindSync, 10000, ""
		b.Message = "Daily Briefing for " + r.Covers + " added"
		usbstatus.Open(mount).Finish(b)
	}
	if s.Eject != nil {
		if err := s.Eject(mount); err != nil {
			s.Log.Info("briefing: card not ejected after the delivery", "mount", mount, "err", err)
		}
	}
	return true
}

// ReadyFor is the folder of a scheduled briefing ready for the day covers
// ("2006-01-02"), for a sync to deliver rather than make another
// (sync.Deps.BriefingReady).
func (s *Scheduler) ReadyFor(covers string) (string, bool) {
	s.defaults()
	r := s.state().Ready
	if r == nil || r.Covers != covers || Deliver == nil {
		return "", false
	}
	return r.Dir, true
}

// cleanup removes ready briefings for days gone (and folders no longer
// recorded).
func (s *Scheduler) cleanup(now time.Time, loc *time.Location) {
	stateMu.Lock()
	defer stateMu.Unlock()
	st := s.load()
	keep := ""
	if st.Ready != nil {
		if s.current(st.Ready, now, loc) {
			keep = st.Ready.Dir
		} else {
			os.RemoveAll(st.Ready.Dir)
			st.Ready = nil
			s.save(st)
		}
	}
	es, _ := os.ReadDir(filepath.Join(s.Dir, "ready"))
	for _, e := range es {
		if p := filepath.Join(s.Dir, "ready", e.Name()); p != keep {
			os.RemoveAll(p)
		}
	}
}

// Status is the scheduler's state in words, for `quaver agent status`
// and `quaver briefing schedule`.
func (s *Scheduler) Status() []string {
	s.defaults()
	var out []string
	cfg, err := s.Load()
	if err != nil {
		return []string{"briefing.yaml: " + err.Error()}
	}
	sched, _ := cfg.ScheduleOf()
	switch next := s.Next(); {
	case !cfg.Enabled:
		out = append(out, "Scheduled briefing: off (the Daily Briefing is off)")
	case !sched.On():
		out = append(out, "Scheduled briefing: off (quaver briefing schedule 05:30 to make one each morning)")
	default:
		out = append(out, fmt.Sprintf("Scheduled briefing: %s; next %s", sched, next.Format("Mon 2 Jan 15:04")))
	}
	st := s.state()
	if r := st.Ready; r != nil {
		line := fmt.Sprintf("Ready: the briefing for %s, made %s", r.Covers, r.Made.Local().Format("Mon 15:04"))
		if len(r.Delivered) > 0 {
			line += fmt.Sprintf(", on %d card%s", len(r.Delivered), map[bool]string{true: "", false: "s"}[len(r.Delivered) == 1])
		} else {
			line += ", on no card yet: delivered when one is plugged in today"
		}
		out = append(out, line)
	}
	if n := len(st.Held); n > 0 {
		out = append(out, fmt.Sprintf("Held: %d card%s unmounted (safe to unplug) until the next run, which mounts %s again, delivers and ejects",
			n, map[bool]string{true: "", false: "s"}[n == 1], map[bool]string{true: "it", false: "them"}[n == 1]))
	}
	if st.LastErr != "" && !st.FailedRun.IsZero() {
		out = append(out, fmt.Sprintf("Last scheduled run (%s) failed: %s", st.FailedRun.Local().Format("Mon 15:04"), st.LastErr))
	}
	if Deliver == nil && cfg.Enabled && sched.On() {
		out = append(out, "No voice in this version yet: scheduled briefings are made but not put on the card.")
	}
	return out
}

func writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

func readJSON(p string, v any) error {
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
