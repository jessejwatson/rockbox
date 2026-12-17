// SPDX-License-Identifier: GPL-2.0-or-later

package profile

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// A program another computer puts in a shared profile, or changes or turns
// on there, isn't run here until someone here agrees. What can't make this
// computer run anything new applies at once: a section's title and place,
// turning it off and removing it.

// quietFields are a program section's fields that change neither what runs
// nor whether it does: what it's called, and what's made of its output.
// Any other one asks, so a new field does until it's listed here.
var quietFields = []string{"title", "instruction", "relevant_only", "max_items"}

// IsProgram says the value is a briefing section that runs a program.
func IsProgram(name string) bool { return strings.HasPrefix(name, sectionPrefix) }

func parseSection(b json.RawMessage) (section, bool) {
	var s section
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber() // as it was written
	return s, b != nil && d.Decode(&s) == nil && s.Section != nil
}

func (s section) on() bool { return s.Section["enabled"] == true }

// runs is what the section runs, and how: all but the quiet fields and
// whether it's on.
func (s section) runs() map[string]any {
	m := maps.Clone(s.Section)
	for _, k := range quietFields {
		delete(m, k)
	}
	delete(m, "enabled")
	return m
}

func sameProgram(a, b section) bool { return reflect.DeepEqual(a.runs(), b.runs()) }

func (s section) value() json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

// allowed is what this computer has of a program section until someone here
// agrees, when it has here and the profile theirs (nil: none), and whether
// the rest waits.
func allowed(here, theirs json.RawMessage) (json.RawMessage, bool) {
	if theirs == nil || bytes.Equal(here, theirs) {
		return theirs, false
	}
	a, hasA := parseSection(here)
	b, hasB := parseSection(theirs)
	if !hasA || !hasB {
		return here, true
	}
	if sameProgram(a, b) && (a.on() || !b.on()) {
		return theirs, false
	}
	out := section{After: b.After, Section: maps.Clone(a.Section)}
	copyFields(out.Section, b.Section, quietFields)
	if a.on() && !b.on() {
		copyFields(out.Section, b.Section, []string{"enabled"})
	}
	return out.value(), true
}

// edit puts what was edited here in a section that waits (it was left as
// was and is now) into the profile's. Not when its program was changed or
// it was removed: that decides it, and the whole section counts.
func edit(theirs, was, now json.RawMessage) (json.RawMessage, bool) {
	t, ok := parseSection(theirs)
	a, hasA := parseSection(was)
	b, hasB := parseSection(now)
	if !ok || !hasA || !hasB || !sameProgram(a, b) {
		return nil, false
	}
	if a.After != b.After {
		t.After = b.After
	}
	for _, k := range append(slices.Clone(quietFields), "enabled") {
		if !reflect.DeepEqual(a.Section[k], b.Section[k]) {
			copyFields(t.Section, b.Section, []string{k})
		}
	}
	return t.value(), true
}

func copyFields(to, from map[string]any, names []string) {
	for _, k := range names {
		if v, ok := from[k]; ok {
			to[k] = v
		} else {
			delete(to, k)
		}
	}
}
