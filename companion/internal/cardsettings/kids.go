// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"encoding/json"
	"strings"
	"time"

	"quaver/internal/kids"
)

// Kids Mode's settings (KM-T03), from kids.yaml: each allowed item is one,
// so items added on two computers (or the player: kids-edits.txt is
// merged into kids.yaml first) all stay. An item's time is when it was
// allowed or removed, not when the file was saved: the player's edits
// keep theirs.
const (
	keyKids       = "kids/"
	keyKidsItem   = keyKids + "item/" // + kind:path
	keyKidsVolume = keyKids + "volume_max"
	keyKidsDaily  = keyKids + "daily_minutes"
	keyKidsBed    = keyKids + "bedtime"
	keyKidsPIN    = keyKids + "pin"
)

func fromKids(key string) bool { return strings.HasPrefix(key, keyKids) }

// shareKids is share for a Kids Mode item: v if it's a setting the player
// can use (a card can be edited by anyone), else not ok. done is false for
// an item this version doesn't know (a newer companion's).
func shareKids(key string, v any) (out any, ok, done bool) {
	switch {
	case strings.HasPrefix(key, keyKidsItem):
		var it kids.Item
		ok = as(v, &it) && it.Valid() && key == keyKidsItem+it.Key()
		return kids.Item{Kind: it.Kind, Name: it.Name}, ok, true
	case key == keyKidsVolume:
		var n int
		ok = as(v, &n) && (&kids.Settings{VolumeMax: &n}).Validate() == nil
		return n, ok, true
	case key == keyKidsDaily:
		var n int
		ok = as(v, &n) && n > 0 && (&kids.Settings{DailyMinutes: n}).Validate() == nil
		return n, ok, true
	case key == keyKidsBed:
		var b kids.Bedtime
		ok = as(v, &b) && (&kids.Settings{Bedtime: &b}).Validate() == nil
		return b, ok, true
	case key == keyKidsPIN:
		var p kids.PIN
		ok = as(v, &p) && p.Valid()
		return p, ok, true
	}
	return nil, false, false
}

// kidsItems are kids.yaml's settings as items.
func (f *files) kidsItems(add func(string, any)) {
	s := f.kids
	if s == nil {
		return
	}
	for _, it := range s.Allowed {
		add(keyKidsItem+it.Key(), kids.Item{Kind: it.Kind, Name: it.Name})
	}
	if s.VolumeMax != nil {
		add(keyKidsVolume, *s.VolumeMax)
	}
	if s.DailyMinutes > 0 {
		add(keyKidsDaily, s.DailyMinutes)
	}
	if s.Bedtime != nil {
		add(keyKidsBed, *s.Bedtime)
	}
	if s.PIN != nil {
		add(keyKidsPIN, *s.PIN)
	}
}

// kidsAt is when a Kids Mode item was allowed or removed here, or the PIN
// set; zero for the other settings, which take the file's time.
func (f *files) kidsAt(key string) time.Time {
	if f.kids != nil && key == keyKidsPIN && f.kids.PIN != nil {
		return f.kids.PIN.At
	}
	if f.kids == nil || !strings.HasPrefix(key, keyKidsItem) {
		return time.Time{}
	}
	k, p, _ := strings.Cut(strings.TrimPrefix(key, keyKidsItem), ":")
	return f.kids.ChangedAt(kids.Kind(k), p)
}

// applyKids puts a Kids Mode item in kids.yaml (in memory): v is nil for
// one that's deleted (the default).
func (f *files) applyKids(key string, v any, it Item) {
	if f.kids == nil {
		if v == nil {
			return
		}
		f.kids = &kids.Settings{}
	}
	s := f.kids
	switch {
	case strings.HasPrefix(key, keyKidsItem):
		k, name, _ := strings.Cut(strings.TrimPrefix(key, keyKidsItem), ":") // the name in lower case
		var x kids.Item
		if v != nil && as(v, &x) {
			name = x.Name // as it was written
		}
		s.Adopt(kids.Item{Kind: kids.Kind(k), Name: name, At: it.UpdatedAt}, v != nil)
	case key == keyKidsVolume:
		s.VolumeMax = nil
		var n int
		if v != nil && as(v, &n) {
			s.VolumeMax = &n
		}
	case key == keyKidsDaily:
		s.DailyMinutes = 0
		if v != nil {
			as(v, &s.DailyMinutes)
		}
	case key == keyKidsBed:
		s.Bedtime = nil
		var b kids.Bedtime
		if v != nil && as(v, &b) {
			s.Bedtime = &b
		}
	case key == keyKidsPIN:
		s.PIN = nil
		var p kids.PIN
		if v != nil && as(v, &p) {
			p.At = it.UpdatedAt // weighed against the player's (kids.ApplyEdits)
			s.PIN = &p
		}
	}
}

// kidsLabel is a Kids Mode item for people: "Kids Mode album Abbey Road".
func kidsLabel(key string, v []byte) string {
	if strings.HasPrefix(key, keyKidsItem) {
		var it kids.Item
		k, name, _ := strings.Cut(strings.TrimPrefix(key, keyKidsItem), ":")
		if json.Unmarshal(v, &it) != nil || it.Name == "" {
			it.Kind, it.Name = kids.Kind(k), name
		}
		if it.All() { // "Kids Mode all sounds", "all mixes" (SM-T10)
			return "Kids Mode " + it.Label()
		}
		return "Kids Mode " + string(it.Kind) + " " + it.Label()
	}
	switch key {
	case keyKidsVolume:
		return "Kids Mode volume limit"
	case keyKidsDaily:
		return "Kids Mode daily limit"
	case keyKidsBed:
		return "Kids Mode bedtime"
	case keyKidsPIN:
		return "Kids Mode PIN"
	}
	return "Kids Mode " + strings.TrimPrefix(key, keyKids)
}
