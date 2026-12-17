// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/briefing/ai"
	"quaver/internal/briefing/voice"
	"quaver/internal/config"
	"quaver/internal/profile"
)

// Profiles (SET-T02): a computer's own settings, in the vault on the card.
// This file reads and writes them here; internal/profile has the rules.

// ProfileVault holds the profiles' items, encrypted.
type ProfileVault interface {
	// Profiles are all the profiles' items, tombstones too.
	Profiles() (profile.Items, error)
	// PutProfiles writes them, all or none.
	PutProfiles(profile.Items) error
}

// ErrProfilesOff: this computer's settings don't travel at all.
var ErrProfilesOff = errors.New("profiles are on the player with the other settings, and those don't travel: turn that on with quaver config set sync_settings_to_card on")

// ErrProfileChanged: the profile isn't what was shown before enabling it.
var ErrProfileChanged = errors.New("the profile was changed on another computer meanwhile: look at it again")

// profileRules are private.go's: what's a computer's own, but not a secret
// (those are the vault's own items).
var profileRules = profile.Rules{
	Field: func(k string, v any) bool {
		return privateField("", k, v) && !hasWord(k, secretWords) && !hasSecretURL(v)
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

// moved is the profile state after a consent was turned off, and where.
type moved struct {
	*profile.State
	parts []string
}

// consentMoved turns off a go-ahead to a cloud provider when the card's
// settings brought another one (f.brief, from old's). nil: none was.
func consentMoved(old []byte, f *files) (*moved, error) {
	var was map[string]any
	if err := yaml.Unmarshal(old, &was); err != nil {
		return nil, err
	}
	st, err := loadProfileState()
	if err != nil {
		return nil, err
	}
	parts := profile.Moved(st, was, f.brief)
	if len(parts) == 0 {
		return nil, nil
	}
	out := &moved{State: st}
	for _, p := range parts { // a local one sends nothing: nothing to ask
		m, _ := f.brief[p].(map[string]any)
		to, _ := m[map[string]string{"writer": "provider", "voice": "engine"}[p]].(string)
		if p == "writer" && to != "" && to != ai.ProviderLocal || p == "voice" && voice.IsCloud(to) {
			out.parts = append(out.parts, p+" cloud "+to)
		}
	}
	return out, nil
}

// own is this computer with its files, for one exchange of profiles. The
// caller holds config.Lock.
type own struct {
	f  *files
	st *profile.State
	c  profile.Computer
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
	return &own{f: f, st: st, c: profile.Computer{ID: id, Name: host, Now: s.now(), Edited: editedAt}}, nil
}

// editedAt is when a value's file was last written.
func editedAt(name string) time.Time {
	p := config.Path()
	if strings.HasPrefix(name, "briefing/") || strings.HasPrefix(name, "section/") {
		p = briefPath()
	}
	fi, err := os.Stat(p)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

func (o *own) read() profile.Values {
	return profile.Read(o.f.cfg, o.f.brief, profileRules, o.st.Seen)
}

func (o *own) apply(v profile.Values) {
	o.f.brief = profile.Apply(v, o.f.cfg, o.f.brief, profileRules)
	profile.Settle(o.st, o.read())
}

// save writes the files if they changed from was, then the state. A state
// without what was seen goes first: if it stops in between, the next
// exchange takes the profile's values again, and doesn't take the old
// files for edits to the new profile.
func (o *own) save(cfgWas, briefWas []byte) error {
	cfg, brief, _ := o.f.snapshot()
	if string(cfg) != string(cfgWas) || string(brief) != string(briefWas) {
		half := *o.st
		half.Seen = nil
		if err := saveProfileState(&half); err != nil {
			return err
		}
	}
	if string(cfg) != string(cfgWas) {
		if err := o.f.cfg.SaveLocked(); err != nil {
			return err
		}
	}
	if string(brief) != string(briefWas) {
		if err := o.f.writeBrief(); err != nil {
			return err
		}
	}
	return saveProfileState(o.st)
}

// Profiles is what this computer and the player have, after they met.
type Profiles struct {
	List     []profile.Profile
	Enabled  string // this computer's
	Computer string // its id
	Met      profile.Met
}

// with runs fn on the profiles after this computer and they met, and writes
// what it and the meeting changed: the vault first.
func (s *Store) with(v ProfileVault, fn func(*own, profile.Items) error) (*Profiles, error) {
	unlock, err := config.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	f, err := readFiles()
	if err != nil {
		return nil, err
	}
	if !f.cfg.SyncSettingsOn() {
		return nil, ErrProfilesOff
	}
	sd, err := loadSide()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(SidePath()); err != nil { // the computer's id has to last
		if err := sd.save(); err != nil {
			return nil, err
		}
	}
	items, err := v.Profiles()
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = profile.Items{}
	}
	o, err := s.own(f, sd.Computer)
	if err != nil {
		return nil, err
	}
	cfgWas, briefWas, _ := f.snapshot()
	met := profile.Meet(items, o.st, o.read(), o.c)
	o.apply(met.Values)
	if fn != nil {
		if err := fn(o, items); err != nil {
			return nil, err
		}
	}
	if err := v.PutProfiles(items); err != nil {
		return nil, err
	}
	if err := o.save(cfgWas, briefWas); err != nil {
		return nil, err
	}
	return &Profiles{List: profile.List(items), Enabled: o.st.Enabled, Computer: sd.Computer, Met: met}, nil
}

// Profiles lists them.
func (s *Store) Profiles(v ProfileVault) (*Profiles, error) { return s.with(v, nil) }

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
func (s *Store) Offer(v ProfileVault, name string) (*Offer, error) {
	var out *Offer
	_, err := s.with(v, func(o *own, items profile.Items) error {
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
func (s *Store) Enable(v ProfileVault, offer *Offer) (*Profiles, error) {
	return s.with(v, func(o *own, items profile.Items) error {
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
func (s *Store) NewProfile(v ProfileVault, name string) (*Profiles, error) {
	return s.with(v, func(o *own, items profile.Items) error {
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
func (s *Store) CopyProfile(v ProfileVault, from, name string) (*Profiles, error) {
	return s.with(v, func(o *own, items profile.Items) error {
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
func (s *Store) RenameProfile(v ProfileVault, from, name string) (*Profiles, error) {
	return s.with(v, func(o *own, items profile.Items) error {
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
func (s *Store) DeleteProfile(v ProfileVault, name string) (*Profiles, error) {
	return s.with(v, func(o *own, items profile.Items) error {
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
