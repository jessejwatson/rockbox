// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/briefing/ai"
	"quaver/internal/briefing/voice"
	"quaver/internal/config"
	"quaver/internal/profile"
	"quaver/internal/vault"
)

// Profiles (SET-T02): a computer's own settings, in the vault on the card.
// This file reads and writes them here; internal/profile has the rules.

// keyProfiles starts the keys of the profiles' items. They're only ever
// taken from a vault: settings.json can be edited by anyone with the card.
const keyProfiles = profile.Prefix

// ErrProfilesOff: this computer's settings don't travel at all.
var ErrProfilesOff = errors.New("profiles are on the player with the other settings, and those don't travel: turn that on with quaver config set sync_settings_to_card on")

// ErrProfileChanged: the profile isn't what was shown before enabling it.
var ErrProfileChanged = errors.New("the profile was changed on another computer meanwhile: look at it again")

// ErrNoProfiles: there's no vault for them.
var ErrNoProfiles = errors.New("this computer's own settings are only here: to keep them on the player too, encrypted, choose a passphrase with quaver vault create")

// profileRules are private.go's: what isn't for settings.json, and isn't a
// secret that the vault has already.
var profileRules = profile.Rules{
	Field: func(k string, v any) bool {
		return privateField("", k, v) && !travels("", k, v)
	},
	Section: func(s any) bool {
		_, isMap := s.(map[string]any)
		return isMap && localSection(s)
	},
}

// ProfileStatePath is which profile this computer uses. It never travels.
func ProfileStatePath() string { return filepath.Join(config.Dir(), "profile.json") }

func loadProfileState() (*profile.State, error) {
	st := &profile.State{}
	b, err := os.ReadFile(ProfileStatePath())
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(b, st) != nil {
		return &profile.State{}, nil // damaged: a new profile with what it has
	}
	for k, v := range st.Seen { // indented in the file
		if x, err := decode(v); err == nil {
			st.Seen[k], _ = json.Marshal(x)
		}
	}
	for k, h := range st.Held {
		if x, err := decode(h.Here); err == nil {
			h.Here, _ = json.Marshal(x)
			st.Held[k] = h
		}
	}
	return st, nil
}

// saveProfileState writes it for its owner only: it has their commands.
func saveProfileState(st *profile.State) error {
	b, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	return config.WriteAtomic(ProfileStatePath(), append(b, '\n'), 0o600)
}

// consentMoved turns off a go-ahead to a cloud provider when the card's
// settings brought another one (old is the briefing before them). It
// returns how to agree to each again.
func (o *own) consentMoved(old []byte) ([]string, error) {
	var was map[string]any
	if err := yaml.Unmarshal(old, &was); err != nil {
		return nil, err
	}
	var out []string
	for _, p := range profile.Moved(o.st, was, o.f.brief) { // a local one sends nothing: nothing to ask
		m, _ := o.f.brief[p].(map[string]any)
		to, _ := m[map[string]string{"writer": "provider", "voice": "engine"}[p]].(string)
		if p == "writer" && to != "" && to != ai.ProviderLocal || p == "voice" && voice.IsCloud(to) {
			out = append(out, p+" cloud "+to)
		}
	}
	return out, nil
}

// own is this computer with its files, during an exchange.
type own struct {
	f   *files
	st  *profile.State
	was []byte // st as it was read, and its Seen
	saw profile.Values
	// before is the profile it used then
	before string
	c      profile.Computer
	met    profile.Met
}

func (s *Store) own(f *files, id string) (*own, error) {
	st, err := loadProfileState()
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	if host == "" {
		host = "computer " + id[:min(4, len(id))]
	}
	return &own{f: f, st: st, was: stateBytes(st), saw: st.Seen, before: st.Enabled,
		c: profile.Computer{ID: id, Name: host, Now: s.now(), Edited: func(name string) time.Time {
			key := name
			if strings.HasPrefix(name, "section/") {
				key = keyBrief
			}
			return s.changedAt(f, key)
		}}}, nil
}

func (o *own) read() profile.Values {
	return profile.Read(o.f.cfg, o.f.brief, profileRules, o.st.Seen)
}

// apply puts a profile's values in the files (in memory). A briefing that
// this version can't use (a newer quaver's) isn't: it stays as it is, and
// the profile's is tried again next time.
func (o *own) apply(v profile.Values) {
	old, ok := o.f.brief, o.f.briefingOK() == nil
	o.f.brief = profile.Apply(v, o.f.cfg, o.f.brief, profileRules)
	if ok && o.f.briefingOK() != nil {
		o.f.brief, o.st.Seen = old, nil
		return
	}
	profile.Settle(o.st, o.read())
}

// profileItems takes the profiles' items out of a vault's document.
func profileItems(d *Doc) profile.Items {
	out := profile.Items{}
	for k, it := range d.Items {
		if strings.HasPrefix(k, keyProfiles) {
			out[k] = profile.Item{Value: it.Value, Deleted: it.Deleted, UpdatedAt: it.UpdatedAt, UpdatedBy: it.UpdatedBy}
		}
	}
	return out
}

func putProfileItems(d *Doc, items profile.Items) {
	for k, it := range items {
		d.Items[k] = Item{Value: it.Value, Deleted: it.Deleted, UpdatedAt: it.UpdatedAt, UpdatedBy: it.UpdatedBy}
	}
}

// meet brings this computer and the profiles in d together, then does fn.
func (o *own) meet(d *Doc, fn func(*own, profile.Items) error) error {
	items := profileItems(d)
	o.met = profile.Meet(items, o.st, o.read(), o.c)
	o.apply(o.met.Values)
	if fn != nil {
		if err := fn(o, items); err != nil {
			return err
		}
	}
	putProfileItems(d, items)
	return nil
}

// begin is before the settings files are written: what's on the way to end,
// in case it stops between. With another profile, the next exchange takes
// its values again, and doesn't take the old files for edits to it. With a
// consent that's put on hold, it isn't taken for one turned off here.
func (o *own) begin() error {
	half := *o.st
	half.Seen = o.saw
	if o.st.Enabled != o.before {
		half.Seen = nil
	} else if len(o.st.Held) == 0 || bytes.Equal(o.was, stateBytes(&half)) {
		return nil
	}
	return saveProfileState(&half)
}

// end is after them, and after this computer's copy of the vault: what was
// seen is in it.
func (o *own) end() error {
	if bytes.Equal(o.was, stateBytes(o.st)) {
		return nil
	}
	return saveProfileState(o.st)
}

func stateBytes(st *profile.State) []byte { b, _ := json.Marshal(st); return b }

// profileEdits gives the edits made to this computer's own settings their
// time, in its copy of the vault (record).
func (s *Store) profileEdits(d *Doc, f *files, computer string) (*own, error) {
	o, err := s.own(f, computer)
	if err != nil || o.st.Enabled == "" || o.st.Seen == nil {
		return nil, err
	}
	items := profileItems(d)
	profile.Edits(items, o.st, o.read(), o.c)
	putProfileItems(d, items)
	return o, nil
}

// Profiles is what this computer and the player have, after they met.
type Profiles struct {
	List     []profile.Profile
	Enabled  string // this computer's
	Computer string // its id
	Waiting  []string
}

// with merges with the card, and runs fn on the profiles before anything
// is written. It needs an open vault.
func (s *Store) with(mount string, fn func(*own, profile.Items) error) (*Profiles, error) {
	out := &Profiles{}
	_, err := s.exchange(mount, modeMerge, request{profiles: func(o *own, items profile.Items) error {
		if fn != nil {
			if err := fn(o, items); err != nil {
				return err
			}
		}
		*out = Profiles{List: profile.List(items), Enabled: o.st.Enabled, Computer: o.c.ID, Waiting: o.met.Waiting}
		return nil
	}})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// profilesNeed is why the vault in this state has no profiles to show.
func profilesNeed(st vault.State) error {
	switch st {
	case vault.Open:
		return nil
	case vault.Locked:
		return fmt.Errorf("the profiles are in the card's vault, and it's locked here: quaver vault unlock")
	case vault.Damaged:
		return vault.ErrDamaged
	case vault.Newer:
		return vault.ErrNewer
	}
	return ErrNoProfiles
}

// waiting says that changes from another computer need an OK.
func waiting(name string, keys []string) string {
	var what []string
	for _, k := range keys {
		w := "sending the briefing to a cloud provider"
		if k == profile.UpdateFeed {
			w = "where updates come from"
		}
		if !slices.Contains(what, w) {
			what = append(what, w)
		}
	}
	return fmt.Sprintf("This computer's profile, %s, has changes that wait for your OK here: %s. To see them and agree: quaver profile enable %q",
		name, strings.Join(what, ", "), name)
}

// WaitingNote is that for what was listed; "" if nothing waits.
func (p *Profiles) WaitingNote() string {
	for _, x := range p.List {
		if x.ID == p.Enabled && len(p.Waiting) > 0 {
			return waiting(x.Name, p.Waiting)
		}
	}
	return ""
}

// Profiles lists them.
func (s *Store) Profiles(mount string) (*Profiles, error) { return s.with(mount, nil) }

// Offer is what enabling a profile would do here.
type Offer struct {
	Profile profile.Profile
	// Current: it's the one this computer uses; Changes is then what waits
	// for an OK.
	Current bool
	Changes []profile.Change
	// Missing are its folders and programs that aren't on this computer.
	Missing []string
	// Others are the other computers that use it, and Scheduled says it
	// makes briefings by itself: each of them would.
	Others    []string
	Scheduled bool
}

// Offer looks at a profile by name or id. It enables nothing.
func (s *Store) Offer(mount string, name string) (*Offer, error) {
	var out *Offer
	_, err := s.with(mount, func(o *own, items profile.Items) error {
		p, err := profile.Find(items, name)
		if err != nil {
			return err
		}
		out = &Offer{Profile: p, Current: p.ID == o.st.Enabled, Changes: profile.Preview(o.read(), p.Values),
			Missing: profile.Missing(p.Values), Others: p.Others(o.c.ID), Scheduled: profile.Scheduled(p.Values)}
		return nil
	})
	return out, err
}

// Enable makes the offered profile this computer's, or, when it is already,
// agrees to what waits in it. It's refused if the profile isn't what the
// offer showed.
func (s *Store) Enable(mount string, offer *Offer) (*Profiles, error) {
	return s.with(mount, func(o *own, items profile.Items) error {
		p, err := profile.Find(items, offer.Profile.ID)
		if err != nil {
			return err
		}
		if !p.Values.Equal(offer.Profile.Values) {
			return ErrProfileChanged
		}
		old := o.st.Enabled
		vals, err := profile.Enable(items, o.st, p.ID, o.c)
		if err != nil {
			return err
		}
		o.apply(vals)
		if old != p.ID {
			o.dropBlank(items, old)
		}
		return nil
	})
}

// dropBlank removes the profile this computer leaves if it says nothing: a
// new or wiped computer gets one at its first meeting, before anyone can
// choose the old one.
func (o *own) dropBlank(items profile.Items, id string) {
	p, err := profile.Find(items, id)
	if err == nil && len(p.UsedBy) == 0 && p.Values.Equal(profile.Read(config.Defaults(), nil, profileRules, nil)) {
		profile.Delete(items, o.c, id)
	}
}

// NewProfile makes a profile with this computer's settings and uses it
// from now on: nothing changes here, and edits no longer go to the one
// before.
func (s *Store) NewProfile(mount string, name string) (*Profiles, error) {
	return s.with(mount, func(o *own, items profile.Items) error {
		if err := freeName(items, name, ""); err != nil {
			return err
		}
		vals, err := profile.Enable(items, o.st, profile.New(items, o.c, name, o.read()), o.c)
		if err == nil {
			o.apply(vals)
		}
		return err
	})
}

// CopyProfile copies one under a new name; it isn't enabled.
func (s *Store) CopyProfile(mount string, from, name string) (*Profiles, error) {
	return s.with(mount, func(o *own, items profile.Items) error {
		p, err := profile.Find(items, from)
		if err != nil {
			return err
		}
		if err := freeName(items, name, ""); err != nil {
			return err
		}
		profile.New(items, o.c, name, p.Values)
		return nil
	})
}

// RenameProfile names one.
func (s *Store) RenameProfile(mount string, from, name string) (*Profiles, error) {
	return s.with(mount, func(o *own, items profile.Items) error {
		p, err := profile.Find(items, from)
		if err != nil {
			return err
		}
		if err := freeName(items, name, p.ID); err != nil {
			return err
		}
		profile.Rename(items, o.c, p.ID, name)
		if p.ID == o.st.Enabled {
			o.st.Name = name
		}
		return nil
	})
}

// DeleteProfile deletes one this computer doesn't use. Another computer
// that does keeps its settings, in a new profile.
func (s *Store) DeleteProfile(mount string, name string) (*Profiles, error) {
	return s.with(mount, func(o *own, items profile.Items) error {
		p, err := profile.Find(items, name)
		if err != nil {
			return err
		}
		if p.ID == o.st.Enabled {
			return fmt.Errorf("this computer uses %s: enable another profile first, or make one with quaver profile new", p.Name)
		}
		profile.Delete(items, o.c, p.ID)
		return nil
	})
}

// freeName checks a name someone typed; computers with the same name get
// the same one by themselves, and are told apart by id.
func freeName(items profile.Items, name, not string) error {
	if strings.TrimSpace(name) == "" || len(name) > 60 || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return errors.New("a profile's name is up to 60 characters, on one line")
	}
	for _, p := range profile.List(items) {
		if p.ID != not && strings.EqualFold(p.Name, name) {
			return fmt.Errorf("there's a profile %s already", p.Name)
		}
	}
	return nil
}
