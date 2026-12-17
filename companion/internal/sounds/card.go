// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"slices"
	"sort"
	"strings"

	"quaver/internal/config"
	"quaver/internal/device"
)

// Entry is a sound in a card's list.
type Entry struct {
	Sound
	Chosen bool
	OnCard bool
	// Elsewhere is the computer it came from, for one on the card that
	// this computer doesn't have: "" if it does.
	Elsewhere string
}

// ForCard are the sounds for a card: all there are, and the ones only on
// it (put there by another computer), which can still be taken off. on are
// those in its state.json; nil for a card that isn't plugged in.
func ForCard(set config.DeviceSounds, all []Sound, on map[string]device.SoundState) []Entry {
	var out []Entry
	for _, s := range all {
		st, there := on[s.ID]
		e := Entry{Sound: s, Chosen: Chosen(set.Items, s.ID), OnCard: there}
		if there && !s.Cached {
			e.Size = st.Size
		}
		out = append(out, e)
	}
	var rest []Entry
	for id, st := range on {
		if slices.ContainsFunc(all, func(s Sound) bool { return s.ID == id }) {
			continue
		}
		e := Entry{Sound: Sound{ID: id, Name: st.Name, Size: st.Size}, Chosen: Chosen(set.Items, id), OnCard: true, Elsewhere: st.From}
		if strings.HasPrefix(id, YoursPrefix) {
			e.Group = Yours
		} else {
			e.Group, e.Elsewhere = Nature, "another version of quaver"
		}
		rest = append(rest, e)
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i].ID < rest[j].ID })
	out = append(out, rest...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out
}

// Total is how many of them are chosen, and their size.
func Total(es []Entry) (n int, size int64) {
	for _, e := range es {
		if e.Chosen {
			n++
			size += e.Size
		}
	}
	return n, size
}

// Turn turns a card's sounds on or off. The first time, the default ones
// are chosen; off keeps the choice.
func Turn(set *config.DeviceSounds, on bool) {
	if set.Enabled = on; on && len(set.Items) == 0 {
		set.Items = Default()
	}
}

// AddYours chooses everything in the person's folder, for a card with
// Sounds on that has none of it chosen: the folder was just set. It
// reports whether that changed anything.
func AddYours(set *config.DeviceSounds) bool {
	if !set.Enabled || slices.ContainsFunc(set.Items, func(x string) bool { return x == AllYours || strings.HasPrefix(x, YoursPrefix) }) {
		return false
	}
	set.Items = append(set.Items, AllYours)
	return true
}
