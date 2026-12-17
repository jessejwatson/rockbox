// SPDX-License-Identifier: GPL-2.0-or-later

package profile

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"quaver/internal/config"
)

// Item is one thing in the vault: a value, or a tombstone.
type Item struct {
	Value     json.RawMessage
	Deleted   bool
	UpdatedAt time.Time
	UpdatedBy string
}

// Prefix starts the key of every item of every profile: "profile/<id>/…".
const Prefix = "profile/"

const (
	partName  = "name"     // the profile's name: a profile without one isn't there
	partValue = "setting/" // + a value's name
	partUsed  = "used-by/" // + a computer's id: its name
)

func key(id, part string) string { return Prefix + id + "/" + part }

// Profile is one computer's own settings under a name.
type Profile struct {
	ID, Name string
	Values   Values
	// UsedBy are the names of the computers that enabled it, by id. It's
	// for the list: it enables nothing.
	UsedBy map[string]string
	// Changed is the last change of a setting or the name.
	Changed time.Time
}

// State is which profile this computer uses. It's in the config folder and
// never travels: no card can switch a profile on.
type State struct {
	Enabled string `json:"enabled,omitempty"`
	// Name is its name, for a card that doesn't have the profile yet.
	Name string `json:"name,omitempty"`
	// Seen are the values as they were at the last Meet, so an edit made
	// here since shows.
	Seen Values `json:"seen,omitempty"`
	// Held are values another computer put in the profile that wait for
	// this one's OK (Asks), and what it has meanwhile.
	Held map[string]Held `json:"held,omitempty"`
}

// Held is a value that waits: Here is what the computer keeps until then.
type Held struct {
	Here json.RawMessage `json:"here,omitempty"`
}

// Asks says another computer's change to this value is only used once
// someone here agrees: where updates are installed from, and sending the
// briefing to a cloud provider. A program asks too, for part of what can
// change in it (allowed).
func Asks(name string) bool {
	return name == UpdateFeed || name == WriterConsent || name == VoiceConsent
}

// Computer is who is asking, and when.
type Computer struct {
	ID, Name string
	Now      time.Time
	// Edited is when a value was last edited here (its file's time); nil
	// is now.
	Edited func(name string) time.Time
}

// Items are the vault's items of the profiles, changed in place. Put by
// this package, an item is always newer than the one it replaces.
type Items map[string]Item

func (c Computer) put(items Items, k string, v json.RawMessage, deleted bool) {
	old, had := items[k]
	if had && old.Deleted == deleted && bytes.Equal(old.Value, v) || !had && deleted {
		return
	}
	c.putAt(items, k, v, deleted, c.Now)
}

func (c Computer) putAt(items Items, k string, v json.RawMessage, deleted bool, at time.Time) {
	old, had := items[k]
	at = at.UTC().Truncate(time.Millisecond)
	if had && !at.After(old.UpdatedAt) { // this computer's clock is behind
		at = old.UpdatedAt.Add(time.Millisecond)
	}
	items[k] = Item{Value: v, Deleted: deleted, UpdatedAt: at, UpdatedBy: c.ID}
}

func (c Computer) putString(items Items, k, s string) {
	b, _ := json.Marshal(s)
	c.put(items, k, b, false)
}

func text(it Item) string {
	var s string
	_ = json.Unmarshal(it.Value, &s)
	return s
}

// List are the profiles, by name, then id.
func List(items Items) []Profile {
	by := map[string]*Profile{}
	for k, it := range items {
		id, part, ok := strings.Cut(strings.TrimPrefix(k, Prefix), "/")
		if ok && strings.HasPrefix(k, Prefix) && part == partName && !it.Deleted {
			by[id] = &Profile{ID: id, Name: text(it), Values: Values{}, UsedBy: map[string]string{}, Changed: it.UpdatedAt}
		}
	}
	for k, it := range items {
		id, part, _ := strings.Cut(strings.TrimPrefix(k, Prefix), "/")
		p := by[id]
		if p == nil || it.Deleted {
			continue
		}
		if name, ok := strings.CutPrefix(part, partValue); ok {
			p.Values[name] = it.Value
			if it.UpdatedAt.After(p.Changed) {
				p.Changed = it.UpdatedAt
			}
		} else if who, ok := strings.CutPrefix(part, partUsed); ok {
			p.UsedBy[who] = text(it)
		}
	}
	out := make([]Profile, 0, len(by))
	for _, p := range by {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Find is the profile with this id, start of an id (4 or more characters)
// or name, in any case. Two with the same name need the id.
func Find(items Items, s string) (Profile, error) {
	var found []Profile
	for _, p := range List(items) {
		if p.ID == s {
			return p, nil
		}
		if strings.EqualFold(p.Name, s) || len(s) >= 4 && strings.HasPrefix(p.ID, s) {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return Profile{}, fmt.Errorf("there's no profile %q: quaver profile list", s)
	case 1:
		return found[0], nil
	}
	var ids []string
	for _, p := range found {
		ids = append(ids, p.Short())
	}
	return Profile{}, fmt.Errorf("%d profiles are called %q: use the id (%s)", len(found), s, strings.Join(ids, ", "))
}

// Label is one of a profile's items for people.
func Label(k string, v json.RawMessage) string {
	if strings.HasSuffix(k, "/"+partName) && v != nil {
		return "profile " + text(Item{Value: v})
	}
	return "profile settings"
}

// Short is the start of the id, enough to name it on the command line.
func (p Profile) Short() string { return p.ID[:min(8, len(p.ID))] }

// Others are the names of the computers besides this one that use it.
func (p Profile) Others(computer string) []string {
	var out []string
	for id, n := range p.UsedBy {
		if id != computer {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// New adds a profile with these values. It isn't enabled.
func New(items Items, c Computer, name string, v Values) string {
	id := config.NewID()
	c.putString(items, key(id, partName), name)
	for k, b := range v {
		c.put(items, key(id, partValue+k), b, false)
	}
	return id
}

// Rename names a profile.
func Rename(items Items, c Computer, id, name string) { c.putString(items, key(id, partName), name) }

// Delete removes a profile. A computer that uses it keeps its settings, in
// a new profile of its own (Meet).
func Delete(items Items, c Computer, id string) {
	for k := range items {
		if strings.HasPrefix(k, key(id, "")) {
			c.put(items, k, nil, true)
		}
	}
}

// Met is what a Meet did.
type Met struct {
	// Values are the computer's settings from now on.
	Values Values
	// Changed are the values another computer changed in the profile, and
	// Waiting those of them that this one has to agree to (Enable).
	Changed, Waiting []string
	// Made: the computer got a profile of its own (its first, or because
	// the one it used was deleted: Lost).
	Made, Lost bool
}

// Meet brings this computer and the profiles together: edits made here
// since the last time go to its profile, and the profile's newer ones come
// here. cur are the settings the computer has now. It never changes which
// profile is enabled, except to give a computer without one its own.
func Meet(items Items, st *State, cur Values, c Computer) Met {
	m := Met{}
	cur = unheld(st, cur)
	name, had := items[key(st.Enabled, partName)]
	if st.Enabled == "" || had && name.Deleted {
		m.Made, m.Lost = true, st.Enabled != ""
		st.Enabled, st.Name = New(items, c, c.Name, cur), c.Name
	} else {
		if !had { // not in this vault yet, or forgotten there
			c.putString(items, key(st.Enabled, partName), cmp.Or(st.Name, c.Name))
		}
		c.edits(items, st, cur)
		if n := items[key(st.Enabled, partName)]; !n.Deleted {
			st.Name = text(n)
		}
	}
	c.putString(items, key(st.Enabled, partUsed+c.ID), c.Name)
	theirs := values(items, st.Enabled)
	m.Values = maps.Clone(theirs)
	for k := range union(cur, theirs) {
		if IsProgram(k) {
			m.program(st, k, cur[k], theirs[k])
			continue
		}
		b, differs := theirs[k], !bytes.Equal(cur[k], theirs[k])
		_, waits := st.Held[k]
		if differs && !waits && Asks(k) && (k == UpdateFeed || b != nil) {
			if st.Held == nil {
				st.Held = map[string]Held{}
			}
			h := Held{}
			if k == UpdateFeed { // a consent is off until then
				h.Here = cur[k]
			}
			st.Held[k], waits = h, true
		}
		h := st.Held[k]
		if waits && (bytes.Equal(h.Here, b) || b == nil) { // taken back
			delete(st.Held, k)
			waits = false
		}
		switch {
		case waits:
			delete(m.Values, k)
			if h.Here != nil {
				m.Values[k] = h.Here
			}
			m.Waiting = append(m.Waiting, k)
		case differs:
			m.Changed = append(m.Changed, k)
		}
	}
	sort.Strings(m.Changed)
	sort.Strings(m.Waiting)
	st.Seen = theirs
	return m
}

// program is Meet for a section that runs a program.
func (m *Met) program(st *State, k string, here, theirs json.RawMessage) {
	if h, ok := st.Held[k]; ok {
		here = h.Here
	}
	v, waits := allowed(here, theirs)
	delete(st.Held, k)
	if waits {
		if st.Held == nil {
			st.Held = map[string]Held{}
		}
		st.Held[k] = Held{Here: v}
		m.Waiting = append(m.Waiting, k)
	}
	if delete(m.Values, k); v != nil {
		m.Values[k] = v
	}
	if !bytes.Equal(here, v) {
		m.Changed = append(m.Changed, k)
	}
}

// Edits puts the edits made here in the enabled profile, with their time,
// and no more: for when a settings file was just saved. The next Meet does
// the rest.
func Edits(items Items, st *State, cur Values, c Computer) {
	if it, ok := items[key(st.Enabled, partName)]; !ok || it.Deleted {
		return
	}
	was := maps.Clone(st.Seen)
	cur = unheld(st, cur)
	c.edits(items, st, cur)
	for k := range union(cur, was) { // only what's now in the profile as it is here
		if it := items[key(st.Enabled, partValue+k)]; bytes.Equal(it.Value, cur[k]) {
			if was[k] = cur[k]; cur[k] == nil {
				delete(was, k)
			}
		}
	}
	st.Seen = was
}

func (c Computer) edits(items Items, st *State, cur Values) {
	for k := range union(cur, st.Seen) {
		c.edited(items, st, k, cur[k])
	}
}

// unheld is cur with what waits for an OK as it is in the profile: not an
// edit. What isn't as it was left was decided here, and waits no more; but
// a program that was only retitled, moved or turned on or off goes on
// waiting, with that done to the profile's.
func unheld(st *State, cur Values) Values {
	cur = maps.Clone(cur)
	held := map[string]Held{}
	for k, h := range st.Held {
		if !bytes.Equal(h.Here, cur[k]) {
			if v, ok := edit(st.Seen[k], h.Here, cur[k]); ok && IsProgram(k) {
				held[k] = Held{Here: cur[k]}
				cur[k] = v
			}
			continue
		}
		held[k] = h
		delete(cur, k)
		if b, ok := st.Seen[k]; ok {
			cur[k] = b
		}
	}
	if st.Held = held; len(held) == 0 {
		st.Held = nil
	}
	return cur
}

// edited puts a value in the enabled profile if it was edited here since the
// last Meet (now nil: removed). When another computer changed it meanwhile
// too, the later edit wins.
func (c Computer) edited(items Items, st *State, name string, now json.RawMessage) {
	k := key(st.Enabled, partValue+name)
	it, known := items[k]
	seen, ok := st.Seen[name]
	if known && (ok && bytes.Equal(seen, now) || st.Seen == nil) {
		return // not edited, or this computer's copy was lost: the profile's stays
	}
	at := c.Now
	if c.Edited != nil {
		if t := c.Edited(name); !t.IsZero() && t.Before(at) {
			at = t
		}
	}
	theirs := known && (it.Deleted || !bytes.Equal(it.Value, seen))
	if theirs && !at.After(it.UpdatedAt) || known && it.Deleted == (now == nil) && bytes.Equal(it.Value, now) || !known && now == nil {
		return
	}
	c.putAt(items, k, now, now == nil, at)
}

// Settle is called with what Read finds once the values of a Meet or an
// Enable were applied. A consent for another provider than the one used
// here wasn't: it waits, so that it isn't taken for one turned off.
func Settle(st *State, now Values) {
	for _, k := range []string{WriterConsent, VoiceConsent} {
		if _, ok := st.Seen[k]; !ok || now[k] != nil {
			continue
		}
		if st.Held == nil {
			st.Held = map[string]Held{}
		}
		st.Held[k] = Held{}
	}
}

// Moved turns off a consent whose provider changed here by something other
// than a person: the shared settings from the card. brief is the briefing
// before they were merged, now the one after (changed in place). It returns
// the parts ("writer") that have to be asked for again.
func Moved(st *State, brief, now map[string]any) []string {
	var out []string
	for name, p := range map[string]string{WriterConsent: "writer", VoiceConsent: "voice"} {
		was, _ := brief[p].(map[string]any)
		m, _ := now[p].(map[string]any)
		if was["cloud_consent"] != true || m["cloud_consent"] != true || target(brief, p) == target(now, p) {
			continue
		}
		delete(m, "cloud_consent")
		if st.Held == nil {
			st.Held = map[string]Held{}
		}
		st.Held[name] = Held{}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Enable makes a profile this computer's, or agrees to what waits in the
// one it has. Its settings until now stay in
// the profile it used: call Meet first, so that has the latest.
func Enable(items Items, st *State, id string, c Computer) (Values, error) {
	if it, ok := items[key(id, partName)]; !ok || it.Deleted {
		return nil, fmt.Errorf("there's no profile %s", id)
	}
	if st.Enabled != "" && st.Enabled != id {
		c.put(items, key(st.Enabled, partUsed+c.ID), nil, true)
	}
	st.Enabled, st.Name, st.Seen = id, text(items[key(id, partName)]), values(items, id)
	st.Held = nil
	c.putString(items, key(id, partUsed+c.ID), c.Name)
	return st.Seen, nil
}

func values(items Items, id string) Values {
	v := Values{}
	for k, it := range items {
		if name, ok := strings.CutPrefix(k, key(id, partValue)); ok && !it.Deleted {
			v[name] = it.Value
		}
	}
	return v
}

func union(a, b Values) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}
