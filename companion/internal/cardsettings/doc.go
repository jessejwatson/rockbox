// SPDX-License-Identifier: GPL-2.0-or-later

// Package cardsettings carries the companion's settings between computers
// on the card (DB-T08): podcast subscriptions, the briefing, servers and
// preferences. Passwords and other secrets go in the card's vault, if the
// user has made one (SET-T01: package vault), and nowhere else. Each setting is one item with
// the time and computer of its last change, in .quaver/settings.json on
// the card and settings-sync.json in the config folder. When they meet,
// the newer change of each item wins and both get the result.
//
//   - doc.go: the document and its merge (pure)
//   - items.go: config.yaml and briefing.yaml as items, and back
//   - private.go: what's secret, and what never leaves this computer
//   - store.go: reading, stamping, merging and writing
//   - secrets.go: the settings that go in the vault
//   - vault.go: the vault's side of a merge, and its commands
package cardsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"quaver/internal/config"
)

// Version is the document's format. A newer one is left alone.
const Version = 1

// TombstoneAge is how long a deleted item is remembered.
const TombstoneAge = 90 * 24 * time.Hour

// maxSize is more than any settings file: a bigger one isn't ours.
const maxSize = 4 << 20

// Item is one setting: its value or, deleted, a tombstone.
type Item struct {
	Value     json.RawMessage `json:"value,omitempty"`
	Deleted   bool            `json:"deleted,omitempty"`
	UpdatedAt time.Time       `json:"updated_at"`
	UpdatedBy string          `json:"updated_by"`
	// Created identifies the item's first version: two computers that each
	// add a section get the same id (news-2) for different sections.
	Created string `json:"created,omitempty"`
	// Held are fields left out because they're private (a calendar's URL):
	// another computer asks for them.
	Held []string `json:"held,omitempty"`
}

// Doc is settings.json.
type Doc struct {
	Version int             `json:"version"`
	Items   map[string]Item `json:"items"`
	// Computers are the computers' names, by id.
	Computers map[string]string `json:"computers,omitempty"`
}

func newDoc() *Doc {
	return &Doc{Version: Version, Items: map[string]Item{}, Computers: map[string]string{}}
}

// newer says x wins over y: the later change; at the same time, the higher
// computer id; from one computer (a copied config folder), the value, so
// that every computer picks the same one.
func newer(x, y Item) bool {
	if !x.UpdatedAt.Equal(y.UpdatedAt) {
		return x.UpdatedAt.After(y.UpdatedAt)
	}
	if x.UpdatedBy != y.UpdatedBy {
		return x.UpdatedBy > y.UpdatedBy
	}
	if x.Deleted != y.Deleted {
		return x.Deleted
	}
	return bytes.Compare(x.Value, y.Value) > 0
}

// sameValue says two items have the same setting, whoever set it.
func sameValue(x, y Item) bool { return x.Deleted == y.Deleted && bytes.Equal(x.Value, y.Value) }

// merge takes the newer of each item. The order of a and b, and of
// several merges, makes no difference.
func merge(a, b *Doc) *Doc {
	out := newDoc()
	for _, d := range []*Doc{a, b} {
		for k, it := range d.Items {
			if old, ok := out.Items[k]; !ok || newer(it, old) {
				out.Items[k] = it
			}
		}
		for id, n := range d.Computers {
			if n > out.Computers[id] {
				out.Computers[id] = n
			}
		}
	}
	return out
}

// expire forgets tombstones older than TombstoneAge.
func (d *Doc) expire(now time.Time) {
	for k, it := range d.Items {
		if it.Deleted && now.Sub(it.UpdatedAt) > TombstoneAge {
			delete(d.Items, k)
		}
	}
}

// canon is v as JSON with sorted keys, a struct's too: equal values are
// equal bytes.
func canon(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if v, err = decode(b); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// decode is a JSON value with whole numbers as int64, as YAML has them.
func decode(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return numbers(v), nil
}

func numbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		f, _ := v.Float64()
		return f
	case map[string]any:
		for k, x := range v {
			v[k] = numbers(x)
		}
	case []any:
		for i, x := range v {
			v[i] = numbers(x)
		}
	}
	return v
}

// Path is the settings file on a card.
func Path(mount string) string { return filepath.Join(mount, ".quaver", "settings.json") }

// ErrNewer is a card written by a companion with a newer format.
var ErrNewer = errors.New("the settings on this card are from a newer quaver: upgrade this one to share them")

var errDamaged = errors.New("settings.json is damaged")

// parse reads a document, dropping items this computer wouldn't have
// written: the card may have been edited, or by anyone.
func parse(b []byte) (*Doc, error) {
	return parseWith(b, func(k string, v any) (any, bool) {
		v, _, ok := share(k, v)
		return v, ok
	})
}

// parseWith is parse with another rule for which items to take.
func parseWith(b []byte, take func(key string, v any) (any, bool)) (*Doc, error) {
	d := newDoc()
	if err := json.Unmarshal(b, d); err != nil {
		return nil, errDamaged // not err: it may quote what's there
	}
	if d.Version > Version {
		return nil, ErrNewer
	}
	if d.Version < 1 || d.Items == nil {
		return nil, errDamaged
	}
	if d.Computers == nil {
		d.Computers = map[string]string{}
	}
	for k, it := range d.Items {
		if it.UpdatedAt.IsZero() {
			delete(d.Items, k)
			continue
		}
		if it.Deleted {
			if ownRemoval(k) { // a card removes no servers
				delete(d.Items, k)
				continue
			}
			it.Value, it.Held = nil, nil
			d.Items[k] = it
			continue
		}
		v, err := decode(it.Value)
		if err != nil {
			delete(d.Items, k)
			continue
		}
		v, ok := take(k, v)
		if !ok {
			delete(d.Items, k)
			continue
		}
		if it.Value, err = canon(v); err != nil {
			delete(d.Items, k)
			continue
		}
		d.Items[k] = it
	}
	return d, nil
}

// readCard reads a card's document, from its backup if it's damaged
// (B1-T71); nil if the card has none that's readable.
func readCard(mount string) (*Doc, error) {
	for _, p := range []string{Path(mount), config.BackupPath(Path(mount))} {
		if fi, err := os.Stat(p); err != nil || fi.Size() > maxSize {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		d, err := parse(b)
		if err == nil || errors.Is(err, ErrNewer) {
			return d, err
		}
	}
	return nil, nil
}

func encode(d *Doc) ([]byte, error) {
	b, err := json.MarshalIndent(d, "", " ")
	return append(b, '\n'), err
}

// writeCard writes d to the card if it isn't what's there. purge also
// removes the backup, which has what was just taken off the card.
func writeCard(mount string, d *Doc, purge bool) (bool, error) {
	b, err := encode(d)
	if err != nil {
		return false, err
	}
	p := Path(mount)
	wrote := false
	if old, err := os.ReadFile(p); err != nil || !bytes.Equal(old, b) {
		if err := config.WriteBackup(p, b, 0o644, func(old []byte) bool { _, err := parse(old); return err == nil }); err != nil {
			return false, err
		}
		wrote = true
	}
	if purge {
		if err := os.Remove(config.BackupPath(p)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return wrote, err
		}
		config.SyncDir(filepath.Dir(p))
	}
	return wrote, nil
}
