// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/device"
	"quaver/internal/usbstatus"
)

func sydAt(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, syd)
	if err != nil {
		panic(err)
	}
	return t
}

func TestParseDays(t *testing.T) {
	for in, want := range map[string]string{
		"mon-fri": "mon,tue,wed,thu,fri", "weekdays": "mon,tue,wed,thu,fri", "Sat-Sun": "sat,sun", "fri-mon": "mon,fri,sat,sun",
		"mon,wed,friday": "mon,wed,fri", "": "", "mon-sun": "", "all": "", "tues,thur": "tue,thu",
	} {
		got, err := ParseDays(in)
		if err != nil || strings.Join(got, ",") != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"funday", "mon-xyz", ",", "monkey", "sat,sunsomeday", "mo"} {
		if _, err := ParseDays(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// Next and Due: the days, the catch-up window, daylight saving.
func TestScheduleTimes(t *testing.T) {
	s := Schedule{At: "05:30", Days: []string{"mon", "tue", "wed", "thu", "fri"}}
	// Thursday 17 December 2026
	for now, want := range map[string]string{
		"2026-12-17 05:29": "2026-12-17 05:30",
		"2026-12-17 05:30": "2026-12-18 05:30",
		"2026-12-18 06:00": "2026-12-21 05:30", // Friday after: Monday
		"2026-12-19 12:00": "2026-12-21 05:30",
	} {
		if got := s.Next(sydAt(now), syd); !got.Equal(sydAt(want)) {
			t.Errorf("Next(%s) = %s, want %s", now, got, want)
		}
	}
	// due at the time and within two hours of it, once
	for _, c := range []struct {
		now, last, want string
	}{
		{"2026-12-17 05:29", "", ""},
		{"2026-12-17 05:30", "", "2026-12-17 05:30"},
		{"2026-12-17 07:29", "", "2026-12-17 05:30"},                 // asleep: caught up
		{"2026-12-17 07:31", "", ""},                                 // missed by too much
		{"2026-12-17 06:00", "2026-12-17 05:30", ""},                 // made
		{"2026-12-17 06:00", "2026-12-16 05:30", "2026-12-17 05:30"}, // yesterday's was made
		{"2026-12-19 05:30", "", ""},                                 // Saturday: none
		{"2026-12-21 00:30", "", ""},                                 // Monday before the time: Friday's is long gone
	} {
		var last time.Time
		if c.last != "" {
			last = sydAt(c.last)
		}
		got, ok := s.Due(sydAt(c.now), last, syd)
		if c.want == "" && ok || c.want != "" && (!ok || !got.Equal(sydAt(c.want))) {
			t.Errorf("Due(%s, last %s) = %s %v, want %q", c.now, c.last, got, ok, c.want)
		}
	}
	// 02:30 on the day clocks go forward (Sydney, 4 October 2026) is 03:30
	dst := Schedule{At: "02:30"}
	if got := dst.Next(sydAt("2026-10-04 00:00"), syd); got.Hour() != 3 || got.Day() != 4 {
		t.Fatal(got)
	}
	// off
	if !(Schedule{}).Next(sydAt("2026-12-17 05:00"), syd).IsZero() {
		t.Fatal("off has a next run")
	}
}

// briefing.yaml's schedule: round trip, other keys kept, off removes it.
func TestScheduleConfig(t *testing.T) {
	var c Config
	yaml.Unmarshal([]byte("enabled: true\nschedule:\n  at: \"06:15\"\n  days: [sat, sun]\n  window: 3h\n"), &c)
	s, err := c.ScheduleOf()
	if err != nil || s.String() != "06:15 on sat, sun" {
		t.Fatal(s, err)
	}
	c.SetSchedule(Schedule{At: "05:30"})
	b, _ := yaml.Marshal(&c)
	if !strings.Contains(string(b), "at: \"05:30\"") || strings.Contains(string(b), "days") || !strings.Contains(string(b), "window: 3h") {
		t.Fatal(string(b))
	}
	c.Schedule = Settings{"at": "25:00"}
	if _, err := c.ScheduleOf(); err == nil {
		t.Fatal("no error")
	}
	if err := c.SetSchedule(Schedule{At: "5.30"}); err == nil {
		t.Fatal("no error")
	}
	c.Schedule = Settings{"at": "off"}
	if s, _ := c.ScheduleOf(); s.On() {
		t.Fatal(s)
	}
	c.SetSchedule(Schedule{})
	if c.Schedule != nil {
		t.Fatal(c.Schedule)
	}
}

// schedFixture: a scheduler with a fake clock, a card, and fake delivery.
type schedFixture struct {
	s         *Scheduler
	now       time.Time
	card      string
	delivered []string
	ejected   []string
	locked    bool
	deliverFn func() error
}

func newSchedFixture(t *testing.T, schedule string) *schedFixture {
	t.Helper()
	f := &schedFixture{card: filepath.Join(t.TempDir(), "CARD")}
	os.MkdirAll(filepath.Join(f.card, ".quaver"), 0o755)
	cfg := &Config{Enabled: true, Timezone: "Australia/Sydney", Sections: []SectionConfig{{ID: "new-on-card", Kind: KindNewOnCard, Enabled: true}}}
	if schedule != "" {
		cfg.SetSchedule(Schedule{At: schedule})
	}
	f.s = &Scheduler{
		Load:     func() (*Config, error) { return cfg, nil },
		Now:      func() time.Time { return f.now },
		Dir:      t.TempDir(),
		DeviceID: func(m string) string { return "id-" + filepath.Base(m) },
		Eject:    func(m string) error { f.ejected = append(f.ejected, m); return nil },
	}
	Prepare = func(ctx context.Context, fa Facts, s Script, c *Config, dir string, log *slog.Logger) error {
		return os.WriteFile(filepath.Join(dir, PreparedFile), []byte(`{"covers":"`+fa.Covers.Format("2006-01-02")+`"}`), 0o644)
	}
	Deliver = func(ctx context.Context, mount, dir string, c *Config, log *slog.Logger) error {
		if f.locked {
			return device.ErrLocked
		}
		if f.deliverFn != nil {
			if err := f.deliverFn(); err != nil {
				return err
			}
		}
		var p struct{ Covers string }
		if err := readJSON(filepath.Join(dir, PreparedFile), &p); err != nil {
			return err
		}
		f.delivered = append(f.delivered, filepath.Base(mount)+" "+p.Covers)
		return nil
	}
	t.Cleanup(func() { Deliver, Prepare = nil, nil })
	return f
}

func (f *schedFixture) tick(now string, idle ...string) {
	f.now = sydAt(now)
	f.s.Tick(context.Background(), idle)
}

// A card plugged in at the time: made, delivered and ejected, once.
func TestScheduledWithACard(t *testing.T) {
	f := newSchedFixture(t, "05:30")
	f.tick("2026-12-17 05:29", f.card)
	if len(f.delivered) != 0 {
		t.Fatal(f.delivered)
	}
	if n := f.s.NextSeen(); !n.Equal(sydAt("2026-12-17 05:30")) {
		t.Fatal(n) // for the USB status block (DB-T09)
	}
	f.tick("2026-12-17 05:30", f.card)
	if strings.Join(f.delivered, "|") != "CARD 2026-12-17" || len(f.ejected) != 1 {
		t.Fatal(f.delivered, f.ejected)
	}
	if n := f.s.NextSeen(); n.Unix() != 1797532200 {
		t.Fatal(n) // 2026-12-18T05:30:00+11:00
	}
	f.tick("2026-12-17 05:31", f.card)
	f.tick("2026-12-17 09:00", f.card)
	if len(f.delivered) != 1 {
		t.Fatal("twice:", f.delivered)
	}
	if st := f.s.Status(); !strings.Contains(st[0], "05:30 every day; next Fri 18 Dec 05:30") || !strings.Contains(st[1], "on 1 card") {
		t.Fatal(st)
	}
	// the next day, a new one
	f.tick("2026-12-18 05:30", f.card)
	if len(f.delivered) != 2 || f.delivered[1] != "CARD 2026-12-18" {
		t.Fatal(f.delivered)
	}
}

// No card at the time: made anyway, delivered when one is plugged in that
// day; not the next day.
func TestScheduledCardLater(t *testing.T) {
	f := newSchedFixture(t, "05:30")
	f.tick("2026-12-17 05:30")
	st := f.s.Status()
	if len(f.delivered) != 0 || !strings.Contains(strings.Join(st, "\n"), "on no card yet") {
		t.Fatal(f.delivered, st)
	}
	// plugged in, but a sync has the card: next time
	f.locked = true
	f.tick("2026-12-17 07:00", f.card)
	if len(f.delivered) != 0 {
		t.Fatal(f.delivered)
	}
	f.locked = false
	f.tick("2026-12-17 07:01", f.card)
	if strings.Join(f.delivered, "|") != "CARD 2026-12-17" {
		t.Fatal(f.delivered)
	}
	// another card the next morning, before that day's run: yesterday's isn't delivered, and it's gone
	other := filepath.Join(filepath.Dir(f.card), "OTHER")
	os.MkdirAll(filepath.Join(other, ".quaver"), 0o755)
	f.tick("2026-12-18 05:00", other)
	if len(f.delivered) != 1 {
		t.Fatal(f.delivered)
	}
	if es, _ := os.ReadDir(filepath.Join(f.s.Dir, "ready")); len(es) != 0 {
		t.Fatal("yesterday's still kept:", es)
	}
}

// Asleep at the time: made on waking within two hours, not after.
func TestScheduledMissedRun(t *testing.T) {
	f := newSchedFixture(t, "05:30")
	f.tick("2026-12-17 05:00", f.card)
	f.tick("2026-12-17 07:15", f.card) // woke up
	if strings.Join(f.delivered, "|") != "CARD 2026-12-17" {
		t.Fatal(f.delivered)
	}
	f.tick("2026-12-18 08:00", f.card) // slept through
	if len(f.delivered) != 1 {
		t.Fatal(f.delivered)
	}
	// a new agent (restarted) doesn't make it again: the state is on disk
	f2 := &Scheduler{Load: f.s.Load, Now: f.s.Now, Dir: f.s.Dir, DeviceID: f.s.DeviceID, Eject: f.s.Eject}
	f2.Tick(context.Background(), []string{f.card})
	f.tick("2026-12-17 07:16", f.card)
	if len(f.delivered) != 1 {
		t.Fatal(f.delivered)
	}
}

// A failed run is tried again a few minutes later; a failed delivery too.
func TestScheduledRetries(t *testing.T) {
	f := newSchedFixture(t, "05:30")
	fails := 1
	Prepare = func(ctx context.Context, fa Facts, s Script, c *Config, dir string, log *slog.Logger) error {
		if fails > 0 {
			fails--
			return errors.New("no voice engine")
		}
		return os.WriteFile(filepath.Join(dir, PreparedFile), []byte(`{"covers":"2026-12-17"}`), 0o644)
	}
	f.tick("2026-12-17 05:30", f.card)
	if st := strings.Join(f.s.Status(), "\n"); len(f.delivered) != 0 || !strings.Contains(st, "failed: the episode: no voice engine") {
		t.Fatal(f.delivered, st)
	}
	f.tick("2026-12-17 05:32", f.card) // too soon
	if len(f.delivered) != 0 {
		t.Fatal(f.delivered)
	}
	f.deliverFn = func() error { return errors.New("card full") }
	f.tick("2026-12-17 05:35", f.card)
	if len(f.delivered) != 0 || len(f.ejected) != 0 {
		t.Fatal(f.delivered, f.ejected)
	}
	f.deliverFn = nil
	f.tick("2026-12-17 05:36", f.card)
	if len(f.delivered) != 1 || len(f.ejected) != 1 {
		t.Fatal(f.delivered, f.ejected)
	}
}

// A sync of a card plugged in that day delivers the ready one (ReadyFor),
// rather than making another; off, nothing is made.
func TestScheduledReadyForAndOff(t *testing.T) {
	f := newSchedFixture(t, "05:30")
	f.tick("2026-12-17 05:30")
	if dir, ok := f.s.ReadyFor("2026-12-17"); !ok || filepath.Dir(dir) != filepath.Join(f.s.Dir, "ready") {
		t.Fatal(dir, ok)
	}
	if _, ok := f.s.ReadyFor("2026-12-18"); ok {
		t.Fatal("another day's")
	}
	cfg, _ := f.s.Load()
	cfg.SetSchedule(Schedule{})
	f.tick("2026-12-18 05:30", f.card)
	if len(f.delivered) != 0 || !f.s.Next().IsZero() {
		t.Fatal("still scheduled")
	}
	cfg.SetSchedule(Schedule{At: "05:30"})
	cfg.Enabled = false
	f.tick("2026-12-19 05:30", f.card)
	if len(f.delivered) != 0 || !strings.Contains(f.s.Status()[0], "the Daily Briefing is off") {
		t.Fatal(f.delivered)
	}
}

// A card held overnight (a sync unmounted it, not ejected): mounted again
// at the time, kept from a sync (Quiet), delivered, the USB status block
// says so, and ejected. Unplugged meanwhile, it's forgotten.
func TestScheduledHeldCard(t *testing.T) {
	f := newSchedFixture(t, "05:30")
	os.WriteFile(filepath.Join(f.card, ".quaver", "usb-status.bin"), make([]byte, usbstatus.FileSize), 0o644)
	usbstatus.Open(f.card).Finish(usbstatus.Block{State: usbstatus.Held, Percent: 10000, Message: "Done: 3 added, 0 removed. Briefing at 05:30"})
	var mounts, unmounts []string
	quietSeen := false
	f.s.MountAgain = func(dev string) (string, error) {
		mounts = append(mounts, dev)
		if dev != "/dev/sdb1" {
			return "", errors.New("no such device")
		}
		return f.card, nil
	}
	f.s.Unmount = func(m string) (string, error) { unmounts = append(unmounts, m); return "/dev/sdb1", nil }
	f.deliverFn = func() error { quietSeen = f.s.Quiet(f.card); return nil }
	f.now = sydAt("2026-12-16 21:00")
	f.s.Hold("id-CARD", "/dev/sdb1")
	f.s.Hold("id-GONE", "/dev/sdc1")
	if st := strings.Join(f.s.Status(), "\n"); !strings.Contains(st, "Held: 2 cards unmounted") {
		t.Fatal(st)
	}
	f.tick("2026-12-17 05:29")
	if len(mounts) != 0 {
		t.Fatal("mounted before the run", mounts)
	}
	f.tick("2026-12-17 05:30")
	if strings.Join(f.delivered, "|") != "CARD 2026-12-17" || len(f.ejected) != 1 || !quietSeen || len(unmounts) != 0 {
		t.Fatal(f.delivered, f.ejected, quietSeen, unmounts)
	}
	if b, _, _, err := usbstatus.Read(usbstatus.Path(f.card)); err != nil || b.State != usbstatus.Done || b.Message != "Daily Briefing for 2026-12-17 added" {
		t.Fatal(b, err)
	}
	if st := f.s.state(); len(st.Held) != 0 {
		t.Fatal("still held:", st.Held) // delivered, and the other one unplugged
	}
	f.tick("2026-12-17 05:31")
	if len(mounts) != 2 {
		t.Fatal(mounts)
	}
}

// A held card whose delivery fails is unmounted again and tried again in
// a while.
func TestScheduledHeldCardRetries(t *testing.T) {
	f := newSchedFixture(t, "05:30")
	var unmounts int
	f.s.MountAgain = func(string) (string, error) { return f.card, nil }
	f.s.Unmount = func(string) (string, error) { unmounts++; return "/dev/sdb1", nil }
	f.now = sydAt("2026-12-16 21:00")
	f.s.Hold("id-CARD", "/dev/sdb1")
	f.deliverFn = func() error { return errors.New("card full") }
	f.tick("2026-12-17 05:30")
	f.tick("2026-12-17 05:31") // too soon
	if unmounts != 1 || len(f.delivered) != 0 || len(f.s.state().Held) != 1 {
		t.Fatal(unmounts, f.delivered)
	}
	f.deliverFn = nil
	f.tick("2026-12-17 05:36")
	if len(f.delivered) != 1 || len(f.ejected) != 1 || len(f.s.state().Held) != 0 {
		t.Fatal(f.delivered, f.ejected)
	}
	// a held card whose run never came is forgotten after a day and CatchUp
	f.s.Hold("id-CARD", "/dev/sdb1")
	f.tick("2026-12-18 09:00")
	if len(f.s.state().Held) != 0 {
		t.Fatal("not forgotten")
	}
}

// NextSeen without a Tick (a quaver sync, no agent) reads the schedule
// itself, rather than saying none.
func TestNextSeenWithoutATick(t *testing.T) {
	f := newSchedFixture(t, "05:30")
	f.now = sydAt("2026-12-17 21:00")
	if n := f.s.NextSeen(); !n.Equal(sydAt("2026-12-18 05:30")) {
		t.Fatal(n)
	}
	cfg, _ := f.s.Load()
	cfg.SetSchedule(Schedule{})
	f.tick("2026-12-17 21:01")
	if n := f.s.NextSeen(); !n.IsZero() {
		t.Fatal("still", n) // a Tick updates it at once
	}
}

// A card with the day's briefing already (another computer's): that's
// delivered, not an error to try again (DB-T17).
func TestScheduledCardHasIt(t *testing.T) {
	f := newSchedFixture(t, "05:30")
	tries := 0
	f.deliverFn = func() error { tries++; return ErrMade }
	f.tick("2026-12-17 05:30", f.card)
	f.tick("2026-12-17 05:40", f.card)
	if tries != 1 || len(f.ejected) != 1 || !strings.Contains(strings.Join(f.s.Status(), "\n"), "on 1 card") {
		t.Fatal(tries, f.ejected, f.s.Status())
	}
}
