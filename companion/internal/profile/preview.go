// SPDX-License-Identifier: GPL-2.0-or-later

package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Kind groups what a profile brings, the most serious first.
type Kind int

const (
	Updates  Kind = iota // what's installed on the player and here
	Programs             // it runs a program here
	Away                 // it sends what the briefing has somewhere
	Timed                // it makes briefings by itself
	Folders
	Other
)

func (k Kind) String() string {
	return [...]string{"Where updates come from", "Programs it runs", "Where the briefing is sent", "Briefing schedule", "Folders", "Other settings"}[k]
}

// Change is one setting that enabling a profile changes here.
type Change struct {
	Kind     Kind
	Name     string // the value's
	Label    string // for people
	From, To string // "" is none
}

func (c Change) String() string {
	none := func(s string) string {
		if s == "" {
			return "none"
		}
		return s
	}
	return fmt.Sprintf("%s: %s (now %s)", c.Label, none(c.To), none(c.From))
}

// Preview is what changes here if a computer with the settings cur gets
// next: what runs a program, sends something away or makes briefings by
// itself comes first.
func Preview(cur, next Values) []Change {
	var out []Change
	for k := range union(cur, next) {
		a, b := cur[k], next[k]
		if b == nil && !strings.HasPrefix(k, sectionPrefix) && !strings.HasPrefix(k, briefPrefix) {
			continue // the profile doesn't have it: it stays
		}
		c := Change{Name: k, From: words(k, a), To: words(k, b)}
		c.Kind, c.Label = describe(k, a, b)
		if bytes.Equal(a, b) || c.From == c.To && c.Kind != Programs {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ValueLabel is a value's name for people.
func ValueLabel(name string) string { _, l := describe(name, nil, nil); return l }

func describe(name string, a, b json.RawMessage) (Kind, string) {
	if id, ok := strings.CutPrefix(name, sectionPrefix); ok {
		for _, v := range []json.RawMessage{b, a} {
			var s section
			if json.Unmarshal(v, &s) == nil {
				if t, _ := s.Section["title"].(string); t != "" {
					id = t
				}
				break
			}
		}
		return Programs, "Briefing section " + printable(id)
	}
	switch name {
	case UpdateFeed:
		return Updates, "Firmware and companion updates would be installed from"
	case AutoSync:
		return Other, "Sync when the player is plugged in"
	case AutoMount:
		return Other, "Mount the card by itself"
	case Notify:
		return Other, "Notifications"
	case WatchPaths:
		return Folders, "Where to look for cards"
	case SoundsDir:
		return Folders, "Your own sounds"
	case Schedule:
		return Timed, "Make the briefing"
	}
	p, k, _ := strings.Cut(strings.TrimPrefix(name, briefPrefix), "/")
	label := "Briefing " + p + " " + strings.ReplaceAll(k, "_", " ")
	switch {
	case k == "cloud_consent" && p == "voice":
		return Away, "Send the script to the cloud voice"
	case k == "cloud_consent":
		return Away, "Send the facts and About me to the cloud writer"
	case strings.Contains(k, "url"):
		return Away, label
	}
	return Other, label
}

// words is a value for people; "" is none.
func words(name string, b json.RawMessage) string {
	if b == nil {
		return ""
	}
	if strings.HasPrefix(name, sectionPrefix) {
		return program(b)
	}
	v, err := plain(b)
	if err != nil {
		return ""
	}
	if name == WriterConsent || name == VoiceConsent {
		var c consent
		_ = json.Unmarshal(b, &c)
		return "yes, to " + c.For
	}
	if name == UpdateFeed && v == "" {
		return "Quaver's own releases"
	}
	switch v := v.(type) {
	case bool:
		if v {
			return "on"
		}
		return "off"
	case []any:
		return join(v, ", ")
	case map[string]any:
		if name != Schedule || v["at"] == nil {
			return ""
		}
		days, _ := v["days"].([]any)
		if len(days) == 0 {
			return fmt.Sprintf("at %v every day", v["at"])
		}
		return fmt.Sprintf("at %v on %s", v["at"], join(days, ", "))
	case nil:
		return ""
	}
	return printable(fmt.Sprint(v))
}

// printable is s without what could hide or fake a line on a terminal:
// another computer wrote it.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}

func join(l []any, sep string) string {
	s := make([]string, len(l))
	for i, x := range l {
		s[i] = fmt.Sprint(x)
	}
	return strings.Join(s, sep)
}

// program is the whole command line of a section, quoted so that nothing
// in it hides, how it's run, and whether it's on.
func program(b json.RawMessage) string {
	var s section
	if json.Unmarshal(b, &s) != nil {
		return ""
	}
	l, _ := s.Section["command"].([]any)
	q := make([]string, len(l))
	for i, x := range l {
		q[i] = fmt.Sprint(x)
		if q[i] == "" || strings.ContainsFunc(q[i], func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`"'\`, r) }) {
			q[i] = fmt.Sprintf("%q", q[i])
		}
	}
	out := strings.Join(q, " ")
	if s.Section["shell"] == true {
		out += " (in a shell)"
	}
	more := s.runs() // all that asks for an OK shows
	for _, k := range []string{"id", "kind", "command", "shell"} {
		delete(more, k)
	}
	for _, k := range slices.Sorted(maps.Keys(more)) {
		out += printable(fmt.Sprintf(" (%s: %v)", k, more[k]))
	}
	if s.Section["enabled"] != true {
		out += " (off)"
	}
	return out
}

// Missing are the folders and programs of v that this computer doesn't
// have, in words. They're kept: it's only said.
func Missing(v Values) []string {
	var out []string
	var dir string
	if _ = json.Unmarshal(v[SoundsDir], &dir); dir != "" && !isDir(dir) {
		out = append(out, "your own sounds' folder isn't on this computer: "+dir)
	}
	var watch []string
	_ = json.Unmarshal(v[WatchPaths], &watch)
	for _, p := range watch { // a card's own folder is only there with the card
		if !isDir(p) && !isDir(filepath.Dir(filepath.Clean(p))) {
			out = append(out, "a folder to look for cards in isn't on this computer: "+p)
		}
	}
	var names []string
	for k := range v {
		if strings.HasPrefix(k, sectionPrefix) {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	for _, k := range names {
		var s section
		_ = json.Unmarshal(v[k], &s)
		l, _ := s.Section["command"].([]any)
		if len(l) == 0 || s.Section["shell"] == true {
			continue // a shell line: can't tell
		}
		if p, _ := l[0].(string); p != "" {
			if _, err := exec.LookPath(p); err != nil {
				_, label := describe(k, nil, v[k])
				out = append(out, label+"'s program isn't on this computer: "+p)
			}
		}
	}
	return out
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// Scheduled says v makes briefings by itself.
func Scheduled(v Values) bool { return words(Schedule, v[Schedule]) != "" }
