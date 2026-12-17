// SPDX-License-Identifier: GPL-2.0-or-later

// Package profile keeps a computer's own settings (what it syncs by itself,
// its folders, its briefing schedule, the programs it runs) as a profile
// that another computer can enable (SET-T02).
//
//   - values.go: config.yaml's and briefing.yaml's computer-specific
//     settings as values, and back
//   - profile.go: profiles as items, and what happens when a computer and
//     the player meet
//   - preview.go: what enabling a profile brings, in words
//
// It reads and writes no files: cardsettings does, and the items are in the
// encrypted vault on the card.
package profile

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"quaver/internal/config"
)

// The values' names. A briefing part's own setting is "briefing/writer/url";
// the schedule is one value, so its time and days never mix.
const (
	AutoSync   = "agent/auto_sync"
	AutoMount  = "agent/auto_mount"
	Notify     = "agent/notify"
	WatchPaths = "agent/watch_paths"
	SoundsDir  = "sounds/extra_dir"
	Schedule   = "briefing/schedule"
	// UpdateFeed is where updates come from; "" is this build's own.
	UpdateFeed = "update_feed"
	// The go-aheads to send the briefing's text to a cloud provider. The
	// value is a consent: it counts for the provider it was given for.
	WriterConsent = "briefing/writer/cloud_consent"
	VoiceConsent  = "briefing/voice/cloud_consent"

	briefPrefix   = "briefing/"
	sectionPrefix = "section/" // + the section's id: one that runs a program
)

// Values are a computer's own settings, by name, as canonical JSON. One
// that isn't there isn't known (a profile from an older quaver): what the
// computer has stays. A section that isn't there is removed.
type Values map[string]json.RawMessage

// Rules say which of briefing.yaml's settings are a computer's own.
type Rules struct {
	// Field: a setting in one of the briefing's parts (writer, voice, ...).
	Field func(name string, v any) bool
	// Section: a section (one that runs a program).
	Section func(section any) bool
}

// section is a section's value: where it goes, after which other section.
type section struct {
	After   string         `json:"after"`
	Section map[string]any `json:"section"`
}

// consent is a go-ahead and the provider and address it was given for.
type consent struct {
	For string `json:"for"`
}

// target is the provider and address that a briefing part's text goes to.
func target(brief map[string]any, part string) string {
	m, _ := brief[part].(map[string]any)
	keys := []string{"provider", "url"}
	if part == "voice" {
		keys = []string{"engine", "region"}
	}
	var out []string
	for _, k := range keys {
		if s, _ := m[k].(string); strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return strings.Join(out, " ")
}

func (v Values) set(name string, x any) {
	if b, err := json.Marshal(x); err == nil {
		v[name] = b
	}
}

// plain is a value as YAML has it (JSON is YAML; whole numbers stay whole).
func plain(b json.RawMessage) (any, error) {
	var v any
	err := yaml.Unmarshal(b, &v)
	return v, err
}

func sectionID(s any) string {
	m, _ := s.(map[string]any)
	id, _ := m["id"].(string)
	return id
}

// parts are the briefing's parts with settings of their own. The schedule
// is a value by itself, and sections are handled one by one.
func parts(brief map[string]any) []string {
	var out []string
	for name, v := range brief {
		if _, ok := v.(map[string]any); ok && name != "schedule" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// Read takes the computer's own settings from its files. seen are the
// values last applied (State.Seen): a section whose neighbour isn't on this
// computer keeps the place it has in them, so that reading it back isn't
// taken for moving it.
func Read(cfg *config.Config, brief map[string]any, r Rules, seen Values) Values {
	v := Values{}
	v.set(AutoSync, cfg.Agent.AutoSync)
	v.set(AutoMount, cfg.Agent.AutoMount)
	v.set(Notify, cfg.Agent.Notify)
	v.set(WatchPaths, append([]string{}, cfg.Agent.WatchPaths...))
	v.set(SoundsDir, cfg.Sounds.ExtraDir)
	feed := config.NormalizeFeed(cfg.UpdateFeed)
	if feed == config.NormalizeFeed(config.DefaultUpdateFeed) {
		feed = ""
	}
	v.set(UpdateFeed, feed)
	sched, _ := brief["schedule"].(map[string]any)
	if sched == nil {
		sched = map[string]any{}
	}
	v.set(Schedule, sched)
	for _, p := range parts(brief) {
		for k, x := range brief[p].(map[string]any) {
			name := briefPrefix + p + "/" + k
			switch {
			case name == WriterConsent || name == VoiceConsent:
				if x == true { // off is the same as not there
					v.set(name, consent{For: target(brief, p)})
				}
			case r.Field(k, x):
				v.set(name, x)
			}
		}
	}
	prev := ""
	l, _ := brief["sections"].([]any)
	here := map[string]bool{"": true}
	for _, s := range l {
		here[sectionID(s)] = true
	}
	for _, s := range l {
		id := sectionID(s)
		if id != "" && r.Section(s) {
			after := prev
			var was section
			if json.Unmarshal(seen[sectionPrefix+id], &was) == nil && !here[was.After] {
				after = was.After
			}
			v.set(sectionPrefix+id, section{After: after, Section: s.(map[string]any)})
		}
		prev = id
	}
	return v
}

// Apply puts a profile's values in the files (in memory), and returns the
// briefing, which it makes if there was none and v needs one.
func Apply(v Values, cfg *config.Config, brief map[string]any, r Rules) map[string]any {
	get := func(name string, to any) {
		if b, ok := v[name]; ok {
			_ = json.Unmarshal(b, to)
		}
	}
	get(AutoSync, &cfg.Agent.AutoSync)
	get(AutoMount, &cfg.Agent.AutoMount)
	get(Notify, &cfg.Agent.Notify)
	if _, ok := v[WatchPaths]; ok {
		var l []string
		get(WatchPaths, &l)
		if !slices.Equal(l, cfg.Agent.WatchPaths) {
			cfg.Agent.WatchPaths = l
		}
	}
	get(SoundsDir, &cfg.Sounds.ExtraDir)
	if b, ok := v[UpdateFeed]; ok {
		var feed string
		if json.Unmarshal(b, &feed) == nil {
			if feed == "" {
				feed = config.DefaultUpdateFeed
			}
			if config.NormalizeFeed(feed) != config.NormalizeFeed(cfg.UpdateFeed) {
				cfg.UpdateFeed = feed
			}
		}
	}

	out := map[string]any{}
	for k, x := range brief {
		out[k] = x
	}
	if b, ok := v[Schedule]; ok {
		x, err := plain(b)
		if m, isMap := x.(map[string]any); err == nil && isMap && len(m) > 0 {
			out["schedule"] = m
		} else if err == nil {
			delete(out, "schedule")
		}
	}
	// a part's own settings: the profile's, and none it doesn't have
	for _, p := range parts(out) {
		m := map[string]any{}
		for k, x := range out[p].(map[string]any) {
			if n := briefPrefix + p + "/" + k; !r.Field(k, x) && n != WriterConsent && n != VoiceConsent {
				m[k] = x
			}
		}
		if out[p] = m; len(m) == 0 && len(brief[p].(map[string]any)) > 0 {
			delete(out, p) // nothing but the settings of the profile before
		}
	}
	for name, b := range v {
		p, k, ok := strings.Cut(strings.TrimPrefix(name, briefPrefix), "/")
		if !strings.HasPrefix(name, briefPrefix) || !ok || name == WriterConsent || name == VoiceConsent {
			continue
		}
		x, err := plain(b)
		if err != nil || !r.Field(k, x) {
			continue
		}
		m, _ := out[p].(map[string]any)
		if m == nil {
			m = map[string]any{}
		}
		m[k] = x
		out[p] = m
	}
	for name, p := range map[string]string{WriterConsent: "writer", VoiceConsent: "voice"} {
		if m, _ := out[p].(map[string]any); m != nil && v.consents(name, out, p) {
			m["cloud_consent"] = true
		}
	}
	old, _ := brief["sections"].([]any)
	if l := applySections(v, old, r); len(l) > 0 || old != nil {
		out["sections"] = l
	}
	if len(out) == 0 {
		return brief
	}
	return out
}

// consents says v has a go-ahead for the provider the briefing uses.
func (v Values) consents(name string, brief map[string]any, part string) bool {
	var c consent
	b, ok := v[name]
	return ok && json.Unmarshal(b, &c) == nil && c.For == target(brief, part)
}

// applySections replaces the sections that are a computer's own with v's,
// each after the section it followed. One whose neighbour isn't here goes
// last; one whose id a shared section has is left out (ids are unique).
func applySections(v Values, old []any, r Rules) []any {
	l := []any{}
	used := map[string]bool{}
	for _, s := range old {
		if !r.Section(s) || sectionID(s) == "" {
			l = append(l, s)
			used[sectionID(s)] = true
		}
	}
	var todo []section
	for name, b := range v {
		id, ok := strings.CutPrefix(name, sectionPrefix)
		if !ok || used[id] {
			continue
		}
		x, err := plain(b)
		m, _ := x.(map[string]any)
		s, _ := m["section"].(map[string]any)
		if err != nil || sectionID(s) != id || !r.Section(s) {
			continue
		}
		after, _ := m["after"].(string)
		todo = append(todo, section{after, s})
	}
	sort.Slice(todo, func(i, j int) bool { return sectionID(todo[i].Section) > sectionID(todo[j].Section) })
	for len(todo) > 0 {
		var rest []section
		for _, s := range todo {
			at := 0
			if s.After != "" {
				if at = slices.IndexFunc(l, func(x any) bool { return sectionID(x) == s.After }) + 1; at == 0 {
					rest = append(rest, s)
					continue
				}
			}
			l = slices.Insert(l, at, any(s.Section))
		}
		if len(rest) == len(todo) {
			for i := len(rest) - 1; i >= 0; i-- {
				l = append(l, rest[i].Section)
			}
			break
		}
		todo = rest
	}
	return l
}

// Equal says two computers' own settings are the same.
func (v Values) Equal(o Values) bool {
	if len(v) != len(o) {
		return false
	}
	for k, b := range v {
		if c, ok := o[k]; !ok || !bytes.Equal(b, c) {
			return false
		}
	}
	return true
}
