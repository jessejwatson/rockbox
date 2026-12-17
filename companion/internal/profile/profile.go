// SPDX-License-Identifier: GPL-2.0-or-later

package profile

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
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
	// Changed are the values another computer changed in the profile.
	Changed []string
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
	name, had := items[key(st.Enabled, partName)]
	if st.Enabled == "" || had && name.Deleted {
		m.Made, m.Lost = true, st.Enabled != ""
		st.Enabled, st.Name = New(items, c, c.Name, cur), c.Name
	} else {
		if !had { // not in this vault yet, or forgotten there
			c.putString(items, key(st.Enabled, partName), cmp.Or(st.Name, c.Name))
		}
		for k := range union(cur, st.Seen) {
			c.edited(items, st, k, cur[k])
		}
		if n := items[key(st.Enabled, partName)]; !n.Deleted {
			st.Name = text(n)
		}
	}
	c.putString(items, key(st.Enabled, partUsed+c.ID), c.Name)
	m.Values = values(items, st.Enabled)
	for k := range union(cur, m.Values) {
		if !bytes.Equal(cur[k], m.Values[k]) {
			m.Changed = append(m.Changed, k)
		}
	}
	sort.Strings(m.Changed)
	st.Seen = m.Values
	return m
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

// Enable makes a profile this computer's. Its settings until now stay in
// the profile it used: call Meet first, so that has the latest.
func Enable(items Items, st *State, id string, c Computer) (Values, error) {
	if it, ok := items[key(id, partName)]; !ok || it.Deleted {
		return nil, fmt.Errorf("there's no profile %s", id)
	}
	if st.Enabled != "" && st.Enabled != id {
		c.put(items, key(st.Enabled, partUsed+c.ID), nil, true)
	}
	st.Enabled, st.Name, st.Seen = id, text(items[key(id, partName)]), values(items, id)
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
