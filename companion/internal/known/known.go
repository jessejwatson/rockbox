// SPDX-License-Identifier: GPL-2.0-or-later

// Package known is this computer's list of the cards it has seen (B1-T54):
// cards.yaml in the config directory. For each card it keeps its name, where
// it was last mounted, when it was last seen and how its last sync went, a
// copy of its device.yaml and player settings (so they can be shown while
// it's unplugged), and the changes made on this computer while it was
// unplugged, which are written to the card the next time it connects or
// syncs (Apply).
package known

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/devsettings"
)

// Setting is one player setting ("name: value" in a .cfg file).
type Setting struct {
	Name  string `yaml:"name"`
	Value string `yaml:"value"`
	// Seen is, for a setting queued here while the card was unplugged,
	// the player's value as this computer last saw it (USA-T12). A sync
	// drops the change if the player's value is no longer that: the player
	// changed it since, so the player's is the newer change.
	Seen *Seen `yaml:"seen,omitempty"`
}

// Seen is a player setting's value as last seen; Set is false when it
// wasn't in the player's files (its default).
type Seen struct {
	Value string `yaml:"value,omitempty"`
	Set   bool   `yaml:"set"`
}

// Kept is a change queued on this computer that a sync dropped, because
// the player changed the same setting after this computer last saw it
// (USA-T12).
type Kept struct {
	Name     string    `yaml:"name"`
	Player   string    `yaml:"player"`   // the player's value, kept ("" when it's the default)
	Computer string    `yaml:"computer"` // this computer's, dropped
	At       time.Time `yaml:"at"`
}

// String says it for a person: "kept the player's newer Theme (Orbit)".
func (k Kept) String() string {
	label, player := k.Name, k.Player
	if it, ok := devsettings.LookupItem(k.Name); ok {
		label = it.Title() // B1-T90: "Pomodoro › End", not "End"
		if player != "" {
			player = it.Show(player)
		}
	}
	if player == "" {
		player = "its default"
	}
	return fmt.Sprintf("kept the player's newer %s (%s)", label, player)
}

// Player is a copy of a card's player settings, as last seen.
type Player struct {
	Current []Setting `yaml:"current,omitempty"` // config.cfg, with volume from .resume.cfg
	Pending []Setting `yaml:"pending,omitempty"` // the card's pending-settings.cfg
}

// Pending are changes made on this computer while the card was unplugged.
type Pending struct {
	Since time.Time `yaml:"since"`
	// Device is device.yaml with this computer's edits; Fields are the
	// ones edited (yaml paths such as transcode.format), the only ones
	// written to the card.
	Device *config.Device `yaml:"device,omitempty"`
	Fields []string       `yaml:"fields,omitempty"`
	// Player are player settings to queue in the card's pending-settings.cfg.
	Player []Setting `yaml:"player,omitempty"`
}

func (p *Pending) empty() bool { return p == nil || (len(p.Fields) == 0 && len(p.Player) == 0) }

// Card is what this computer remembers about a card.
type Card struct {
	ID         string    `yaml:"id"` // device.yaml's id
	Name       string    `yaml:"name"`
	Mount      string    `yaml:"mount"` // where it was last mounted
	FirstSeen  time.Time `yaml:"first_seen"`
	LastSeen   time.Time `yaml:"last_seen"`
	Firmware   string    `yaml:"firmware,omitempty"`
	LastSync   time.Time `yaml:"last_sync,omitempty"`
	LastResult string    `yaml:"last_result,omitempty"` // a one-line summary
	LastFailed bool      `yaml:"last_failed,omitempty"`
	// Device and Player are copies of the card's, as last seen.
	Device  *config.Device `yaml:"device"`
	Player  Player         `yaml:"player"`
	Pending *Pending       `yaml:"pending,omitempty"`
	// Kept are the changes the last sync of player settings queued here
	// dropped, because the player's were newer (USA-T12).
	Kept []Kept `yaml:"kept,omitempty"`
}

// HasPending says whether changes wait for the card's next sync.
func (c *Card) HasPending() bool { return !c.Pending.empty() }

// PendingDevice is the device settings as they'll be after the next sync:
// the copy, with this computer's edits.
func (c *Card) PendingDevice() *config.Device {
	src := c.Device
	if c.Pending != nil && c.Pending.Device != nil {
		src = c.Pending.Device
	}
	d := *src
	d.Libraries = append([]string(nil), src.Libraries...)
	d.Playlists.Include = append([]string(nil), src.Playlists.Include...)
	d.Podcasts.Selected = append([]string{}, src.Podcasts.Selected...)
	d.Sounds.Items = append([]string{}, src.Sounds.Items...)
	return &d
}

// PlayerState is the card's player settings as last seen, with the
// card's own pending file and this computer's pending changes both shown
// as pending.
func (c *Card) PlayerState() *devsettings.State {
	s := &devsettings.State{Current: toFile(c.Player.Current), Pending: toFile(c.Player.Pending)}
	if c.Pending != nil {
		s.Pending = s.Pending.Overlay(toFile(c.Pending.Player))
	}
	return s
}

// QueuedPlayer are the player settings this computer has queued.
func (c *Card) QueuedPlayer() devsettings.File {
	if c.Pending == nil {
		return nil
	}
	return toFile(c.Pending.Player)
}

func toFile(ss []Setting) devsettings.File {
	var f devsettings.File
	for _, s := range ss {
		f.Set(s.Name, s.Value)
	}
	return f
}

func fromFile(f devsettings.File) []Setting {
	var out []Setting
	for _, e := range f {
		out = append(out, Setting{Name: e.Name, Value: e.Value})
	}
	return out
}

// file is cards.yaml.
type file struct {
	Cards []*Card `yaml:"cards"`
}

func (f *file) find(id string) *Card {
	for _, c := range f.Cards {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// Registry is cards.yaml.
type Registry struct {
	Path string
	Now  func() time.Time
	// SeenEvery is how often a connected card's last-seen time is written
	// while nothing else about it changes (default a minute).
	SeenEvery time.Duration
}

// Default is the registry in the config directory.
func Default() *Registry { return &Registry{Path: filepath.Join(config.Dir(), "cards.yaml")} }

func (r *Registry) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Registry) read() (*file, error) {
	f := &file{}
	b, err := os.ReadFile(r.Path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(b, f); err != nil {
		return nil, fmt.Errorf("%s: %w", r.Path, err)
	}
	var ok []*Card
	for _, c := range f.Cards {
		if c != nil && c.ID != "" && c.Device != nil {
			ok = append(ok, c)
		}
	}
	f.Cards = ok
	return f, nil
}

// lock serialises writers (the agent, terminal UIs and the CLI) with an
// flock beside the file.
func (r *Registry) lock() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(r.Path), 0o755); err != nil {
		return nil, err
	}
	lf, err := os.OpenFile(r.Path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		lf.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(lf.Fd()), syscall.LOCK_UN); lf.Close() }, nil
}

// update reads, changes and (when fn says so) writes the file, locked.
func (r *Registry) update(fn func(f *file) (write bool, err error)) error {
	unlock, err := r.lock()
	if err != nil {
		return err
	}
	defer unlock()
	f, err := r.read()
	if err != nil {
		return err
	}
	write, err := fn(f)
	if err != nil || !write {
		return err
	}
	sort.SliceStable(f.Cards, func(i, j int) bool { return strings.ToLower(f.Cards[i].Name) < strings.ToLower(f.Cards[j].Name) })
	b, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	return config.WriteAtomic(r.Path, append([]byte(
		"# Quaver companion: the cards this computer has seen, and settings\n"+
			"# changed while they were unplugged (written to the card at its next sync).\n"), b...), 0o644)
}

// Cards lists the known cards, by name.
func (r *Registry) Cards() ([]*Card, error) {
	f, err := r.read()
	if err != nil {
		return nil, err
	}
	sort.SliceStable(f.Cards, func(i, j int) bool { return strings.ToLower(f.Cards[i].Name) < strings.ToLower(f.Cards[j].Name) })
	return f.Cards, nil
}

// Get returns a card by id, or nil.
func (r *Registry) Get(id string) (*Card, error) {
	f, err := r.read()
	if err != nil {
		return nil, err
	}
	return f.find(id), nil
}

// Find returns the card with this id (or id prefix) or name (any case).
func (r *Registry) Find(nameOrID string) (*Card, error) {
	cs, err := r.Cards()
	if err != nil {
		return nil, err
	}
	var hits []*Card
	for _, c := range cs {
		if c.ID == nameOrID {
			return c, nil
		}
		if strings.EqualFold(c.Name, nameOrID) || (len(nameOrID) >= 4 && strings.HasPrefix(c.ID, nameOrID)) {
			hits = append(hits, c)
		}
	}
	switch len(hits) {
	case 0:
		return nil, fmt.Errorf("no card called %q on this computer (quaver cards lists them)", nameOrID)
	case 1:
		return hits[0], nil
	}
	var ids []string
	for _, c := range hits {
		ids = append(ids, c.Name+" "+c.ID)
	}
	return nil, fmt.Errorf("several cards match %q (%s): give the id", nameOrID, strings.Join(ids, ", "))
}

// Forget removes a card from this computer (never touching the card).
func (r *Registry) Forget(id string) error {
	return r.update(func(f *file) (bool, error) {
		for i, c := range f.Cards {
			if c.ID == id {
				f.Cards = append(f.Cards[:i], f.Cards[i+1:]...)
				return true, nil
			}
		}
		return false, fmt.Errorf("no card %s on this computer", id)
	})
}

// snapshot reads a mounted card's device.yaml, player settings and firmware.
func snapshot(mount string) (*config.Device, Player, string, error) {
	dev, err := config.LoadDevice(mount)
	if err != nil {
		return nil, Player{}, "", err
	}
	// an older device.yaml without an id gets a new one at every read:
	// keep the one it got, or the card would be a new card every time
	if raw, err := os.ReadFile(config.DevicePath(mount)); err == nil {
		var has struct {
			ID string `yaml:"id"`
		}
		if yaml.Unmarshal(raw, &has) == nil && has.ID == "" {
			if err := dev.Save(mount); err != nil {
				return nil, Player{}, "", err
			}
		}
	}
	var p Player
	if s, err := devsettings.Read(mount); err == nil {
		p = Player{Current: fromFile(s.Current), Pending: fromFile(s.Pending)}
	}
	return dev, p, device.FirmwareVersion(mount), nil
}

// see records a mounted card in f: a new entry, or a fresh copy.
func (r *Registry) see(f *file, mount string, now time.Time) (*Card, bool, error) {
	dev, pl, fw, err := snapshot(mount)
	if err != nil {
		return nil, false, err
	}
	c := f.find(dev.ID)
	if c == nil {
		c = &Card{ID: dev.ID, FirstSeen: now}
		f.Cards = append(f.Cards, c)
	}
	before := *c
	c.Name, c.Mount, c.Device, c.Player, c.Firmware = dev.Name, mount, dev, pl, fw
	if c.Name == "" {
		c.Name = filepath.Base(mount)
	}
	if st, err := device.LoadState(mount); err == nil && st.LastSync.After(c.LastSync) {
		c.LastSync = st.LastSync
	}
	every := r.SeenEvery
	if every == 0 {
		every = time.Minute
	}
	changed := before.Name != c.Name || before.Mount != c.Mount || before.Firmware != c.Firmware ||
		!before.LastSync.Equal(c.LastSync) || !reflect.DeepEqual(before.Device, c.Device) ||
		!reflect.DeepEqual(before.Player, c.Player) || now.Sub(before.LastSeen) >= every
	if changed {
		c.LastSeen = now
	}
	return c, changed, nil
}

// Seen records a mounted card (managed: with device.yaml) and returns it.
func (r *Registry) Seen(mount string) (*Card, error) {
	var out *Card
	err := r.update(func(f *file) (bool, error) {
		c, changed, err := r.see(f, mount, r.now())
		out = c
		return changed, err
	})
	return out, err
}

// Observe records the managed cards mounted now and writes pending
// changes to each that isn't being synced (Apply); the notes say what was
// applied, for the log or the screen.
func (r *Registry) Observe(mounts []string, log *slog.Logger) (notes []string) {
	for _, m := range mounts {
		if _, err := os.Stat(config.DevicePath(m)); err != nil {
			continue
		}
		if device.ReadLock(m) != nil { // a sync applies them itself
			if _, err := r.Seen(m); err != nil && log != nil {
				log.Warn("cards.yaml: couldn't record a card", "mount", m, "err", err)
			}
			continue
		}
		a, err := r.Apply(m, log)
		if err != nil && log != nil {
			log.Warn("cards.yaml: couldn't apply changes saved for a card", "mount", m, "err", err)
		}
		if a.Note != "" {
			notes = append(notes, a.Note)
		}
	}
	return notes
}

// Left marks cards as gone now (unplugged while watched).
func (r *Registry) Left(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return r.update(func(f *file) (bool, error) {
		w := false
		for _, id := range ids {
			if c := f.find(id); c != nil {
				c.LastSeen, w = r.now(), true
			}
		}
		return w, nil
	})
}

// Unplugged marks the card last mounted at mount as gone now.
func (r *Registry) Unplugged(mount string) error {
	return r.update(func(f *file) (bool, error) {
		w := false
		for _, c := range f.Cards {
			if c.Mount == mount {
				c.LastSeen, w = r.now(), true
			}
		}
		return w, nil
	})
}

// Synced records how a card's sync ended.
func (r *Registry) Synced(mount, id, summary string, failed bool) error {
	return r.update(func(f *file) (bool, error) {
		now := r.now()
		c, _, err := r.see(f, mount, now)
		if err != nil {
			if c = f.find(id); c == nil {
				return false, err
			}
		}
		c.LastSeen, c.LastResult, c.LastFailed = now, summary, failed
		if !failed {
			c.LastSync = now
		}
		return true, nil
	})
}

// QueueDevice saves device settings edited while the card is unplugged:
// only the fields that differ from the card's copy are written at its next
// sync. Editing every field back drops the pending device change.
func (r *Registry) QueueDevice(id string, edited *config.Device) error {
	if err := edited.Validate(); err != nil {
		return err
	}
	return r.update(func(f *file) (bool, error) {
		c := f.find(id)
		if c == nil {
			return false, fmt.Errorf("no card %s on this computer", id)
		}
		e := *edited
		e.ID = c.Device.ID
		fields, err := diffFields(c.Device, &e)
		if err != nil {
			return false, err
		}
		if c.Pending == nil {
			c.Pending = &Pending{Since: r.now()}
		}
		c.Pending.Device, c.Pending.Fields = &e, fields
		if len(fields) == 0 {
			c.Pending.Device = nil
		}
		if c.Pending.empty() {
			c.Pending = nil
		}
		if e.Name != "" && len(fields) > 0 {
			c.Name = e.Name
		} else if c.Device.Name != "" {
			c.Name = c.Device.Name
		}
		return true, nil
	})
}

// EditDevice makes one change to a card's device settings as they are now:
// in the device.yaml of the card at mount or, with mount "", among the
// changes saved here for the next sync of the card id. It returns the
// settings as changed.
func (r *Registry) EditDevice(mount, id string, fn func(*config.Device) error) (*config.Device, error) {
	if mount != "" {
		d, err := config.LoadDevice(mount)
		if err != nil {
			return nil, err
		}
		if err := fn(d); err != nil {
			return nil, err
		}
		if err := d.Validate(); err != nil {
			return nil, err
		}
		if err := d.Save(mount); err != nil {
			return nil, err
		}
		r.Seen(mount) // this computer's copy
		return d, nil
	}
	c, err := r.Get(id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("no card %s on this computer", id)
	}
	d := c.PendingDevice()
	if err := fn(d); err != nil {
		return nil, err
	}
	return d, r.QueueDevice(id, d)
}

// QueuePlayer saves player settings changed while the card is unplugged,
// validated as devsettings.Queue does. A change back to the value the
// player has drops it.
func (r *Registry) QueuePlayer(id string, changes devsettings.File) error {
	for i, ch := range changes {
		v, err := devsettings.Validate(ch.Name, ch.Value)
		if err != nil {
			return err
		}
		changes[i].Value = v
	}
	return r.update(func(f *file) (bool, error) {
		c := f.find(id)
		if c == nil {
			return false, fmt.Errorf("no card %s on this computer", id)
		}
		if c.Pending == nil {
			c.Pending = &Pending{Since: r.now()}
		}
		// what the player has, as this computer last saw it: its
		// settings, with the card's pending file over them
		seen := toFile(c.Player.Current).Overlay(toFile(c.Player.Pending))
		for _, ch := range changes {
			have, ok := seen.Get(ch.Name)
			i := slices.IndexFunc(c.Pending.Player, func(s Setting) bool { return s.Name == ch.Name })
			switch {
			case ok && have == ch.Value: // back to the player's
				if i >= 0 {
					c.Pending.Player = slices.Delete(c.Pending.Player, i, i+1)
				}
			case i >= 0:
				c.Pending.Player[i].Value = ch.Value
			default:
				c.Pending.Player = append(c.Pending.Player, Setting{Name: ch.Name, Value: ch.Value, Seen: &Seen{Value: have, Set: ok}})
			}
		}
		c.Kept = nil
		if c.Pending.empty() {
			c.Pending = nil
		}
		return true, nil
	})
}

// DiscardPlayer drops player settings this computer queued (all of them
// when names is empty). It can't drop the card's own pending file.
func (r *Registry) DiscardPlayer(id string, names ...string) error {
	return r.update(func(f *file) (bool, error) {
		c := f.find(id)
		if c == nil {
			return false, fmt.Errorf("no card %s on this computer", id)
		}
		if c.Pending == nil {
			return false, nil
		}
		if len(names) == 0 {
			c.Pending.Player = nil
		}
		c.Pending.Player = slices.DeleteFunc(c.Pending.Player, func(s Setting) bool { return slices.Contains(names, s.Name) })
		if c.Pending.empty() {
			c.Pending = nil
		}
		return true, nil
	})
}

// DiscardDevice drops device settings this computer saved for the card.
func (r *Registry) DiscardDevice(id string) error {
	return r.update(func(f *file) (bool, error) {
		c := f.find(id)
		if c == nil || c.Pending == nil {
			return false, nil
		}
		c.Pending.Device, c.Pending.Fields = nil, nil
		if c.Pending.empty() {
			c.Pending = nil
		}
		if c.Device.Name != "" {
			c.Name = c.Device.Name
		}
		return true, nil
	})
}

// Merge is the card's device.yaml with this computer's pending edits: the
// edited fields from the edit, everything else as on the card. elsewhere
// says the card's device.yaml changed since this computer's copy (another
// computer saved it), so only the edited fields won.
func Merge(c *Card, onCard *config.Device) (merged *config.Device, elsewhere bool, err error) {
	if c.Pending == nil || c.Pending.Device == nil || len(c.Pending.Fields) == 0 {
		return onCard, false, nil
	}
	base, err := toMap(c.Device)
	if err != nil {
		return nil, false, err
	}
	cur, err := toMap(onCard)
	if err != nil {
		return nil, false, err
	}
	ed, err := toMap(c.Pending.Device)
	if err != nil {
		return nil, false, err
	}
	elsewhere = !reflect.DeepEqual(base, cur)
	for _, p := range c.Pending.Fields {
		v, ok := getPath(ed, p)
		if ok {
			setPath(cur, p, v)
		}
	}
	b, err := yaml.Marshal(cur)
	if err != nil {
		return nil, false, err
	}
	d := config.NewDevice("")
	if err := yaml.Unmarshal(b, d); err != nil {
		return nil, false, err
	}
	d.ID = onCard.ID
	return d, elsewhere, d.Validate()
}

// Applied is what Apply wrote to a card.
type Applied struct {
	// Note says what was applied, and what was kept on the player ("" if
	// nothing was saved for the card).
	Note string
	// Kept are the player settings queued here that the player had changed
	// since: its newer values were kept (USA-T12).
	Kept []Kept
}

// Apply writes the changes this computer saved for a mounted card to it:
// device.yaml (the edited fields only, Merge) and the player settings
// (queued in the card's pending-settings.cfg, unless the player changed
// the same setting since: Kept), then clears them and records the card.
func (r *Registry) Apply(mount string, log *slog.Logger) (res Applied, err error) {
	var note string
	err = r.update(func(f *file) (bool, error) {
		onCard, err := config.LoadDevice(mount)
		if err != nil {
			return false, err
		}
		c := f.find(onCard.ID)
		if c != nil && c.HasPending() {
			var parts []string
			if c.Pending.Device != nil && len(c.Pending.Fields) > 0 {
				merged, elsewhere, err := Merge(c, onCard)
				if err != nil {
					return false, fmt.Errorf("device settings saved for %s: %w", c.Name, err)
				}
				if elsewhere && log != nil {
					log.Warn("device.yaml changed on the card since this computer last saw it; "+
						"the settings changed here win only for the fields edited here",
						"card", c.Name, "fields", strings.Join(c.Pending.Fields, ","))
				}
				if err := merged.Save(mount); err != nil {
					return false, err
				}
				parts = append(parts, fmt.Sprintf("%d device setting%s", len(c.Pending.Fields), plural(len(c.Pending.Fields))))
			}
			if len(c.Pending.Player) > 0 {
				queue, kept, err := newest(mount, c.Pending.Player, r.now())
				if err != nil {
					return false, fmt.Errorf("player settings saved for %s: %w", c.Name, err)
				}
				if len(queue) > 0 {
					if err := devsettings.Queue(mount, queue); err != nil {
						return false, fmt.Errorf("player settings saved for %s: %w", c.Name, err)
					}
					parts = append(parts, fmt.Sprintf("%d player setting%s", len(queue), plural(len(queue))))
				}
				c.Kept, res.Kept = kept, kept
				if len(kept) > 0 && log != nil {
					for _, k := range kept {
						log.Info("a player setting changed on the player since it was changed here: the player's is kept",
							"card", c.Name, "setting", k.Name, "player", k.Player, "dropped", k.Computer)
					}
				}
			}
			c.Pending = nil
			switch {
			case len(parts) > 0:
				note = fmt.Sprintf("Wrote the %s saved on this computer to %s.", strings.Join(parts, " and "), c.Name)
			default:
				note = fmt.Sprintf("Nothing saved on this computer was written to %s.", c.Name)
			}
			if len(res.Kept) > 0 {
				note += " " + KeptSummary(res.Kept) + "."
			}
			if log != nil {
				log.Info("applied settings saved while the card was unplugged", "card", c.Name, "mount", mount, "what", strings.Join(parts, ", "))
			}
		}
		c, changed, err := r.see(f, mount, r.now())
		_ = c
		return changed || note != "", err
	})
	res.Note = note
	return res, err
}

// newest splits the player settings queued here into those to queue on
// the card and those the player changed since this computer saw it (seen
// value rule, USA-T12: the player's clock isn't used). The player's
// settings are its config.cfg and .resume.cfg, with any pending file
// still on the card over them. A setting the player changed to the value
// queued here is neither: there's nothing to do.
func newest(mount string, queued []Setting, now time.Time) (queue devsettings.File, kept []Kept, err error) {
	st, err := devsettings.Read(mount)
	if err != nil {
		return nil, nil, err
	}
	has := st.Effective()
	for _, q := range queued {
		v, ok := has.Get(q.Name)
		switch {
		case ok && v == q.Value:
		case q.Seen != nil && (ok != q.Seen.Set || ok && v != q.Seen.Value):
			kept = append(kept, Kept{Name: q.Name, Player: v, Computer: q.Value, At: now})
		default: // unchanged on the player (or queued before USA-T12)
			queue.Set(q.Name, q.Value)
		}
	}
	return queue, kept, nil
}

// KeptSummary says the kept settings in one clause: "Kept the player's
// newer Theme (Orbit) and Shuffle (On)".
func KeptSummary(kept []Kept) string {
	var parts []string
	for i, k := range kept {
		s := k.String()
		if i > 0 {
			s = strings.TrimPrefix(s, "kept the player's newer ")
		}
		parts = append(parts, s)
	}
	s := parts[0]
	if n := len(parts); n > 1 {
		s = strings.Join(parts[:n-1], ", ") + " and " + parts[n-1]
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// ---- device.yaml fields as paths ----

func toMap(d *config.Device) (map[string]any, error) {
	b, err := yaml.Marshal(d)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	return m, yaml.Unmarshal(b, &m)
}

// flatten lists leaf paths: nested mappings are walked; anything else
// (a list, a value) is one field.
func flatten(prefix string, m map[string]any, out map[string]any) {
	for k, v := range m {
		p := k
		if prefix != "" {
			p = prefix + "." + k
		}
		if sub, ok := v.(map[string]any); ok {
			flatten(p, sub, out)
			continue
		}
		out[p] = v
	}
}

// diffFields are the paths whose values differ between a and b.
func diffFields(a, b *config.Device) ([]string, error) {
	am, err := toMap(a)
	if err != nil {
		return nil, err
	}
	bm, err := toMap(b)
	if err != nil {
		return nil, err
	}
	fa, fb := map[string]any{}, map[string]any{}
	flatten("", am, fa)
	flatten("", bm, fb)
	var out []string
	for k, v := range fb {
		if w, ok := fa[k]; !ok || !reflect.DeepEqual(v, w) {
			out = append(out, k)
		}
	}
	for k := range fa {
		if _, ok := fb[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

func getPath(m map[string]any, p string) (any, bool) {
	parts := strings.Split(p, ".")
	for i, k := range parts {
		v, ok := m[k]
		if !ok {
			return nil, false
		}
		if i == len(parts)-1 {
			return v, true
		}
		if m, ok = v.(map[string]any); !ok {
			return nil, false
		}
	}
	return nil, false
}

func setPath(m map[string]any, p string, v any) {
	parts := strings.Split(p, ".")
	for _, k := range parts[:len(parts)-1] {
		sub, ok := m[k].(map[string]any)
		if !ok {
			sub = map[string]any{}
			m[k] = sub
		}
		m = sub
	}
	m[parts[len(parts)-1]] = v
}

// FieldLabel is a field path in words, for the screen ("transcode.format"
// -> "transcode format").
func FieldLabel(p string) string {
	return strings.ReplaceAll(strings.ReplaceAll(p, ".", " "), "_", " ")
}
