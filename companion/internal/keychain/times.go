// SPDX-License-Identifier: GPL-2.0-or-later

package keychain

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"time"

	"quaver/internal/config"
)

// When each credential was last set or removed on this computer (SET-T01):
// when two computers have different ones, the newer wins. The keyring can't
// say, so the times are in a file beside it. It has nothing of the
// credentials themselves, not even a hash, which a short password could be
// guessed from. One changed by something else (an older quaver, the
// keyring's own app) has no new time here; whoever merges sees that its
// value differs from the one it last saw.

// TimesName is the times' file, in the config folder.
const TimesName = "secret-times.json"

// removedAge is how long a removal is remembered.
const removedAge = 90 * 24 * time.Hour

// change is a credential's last change.
type change struct {
	At      time.Time `json:"at"`
	Deleted bool      `json:"deleted,omitempty"`
}

// TimesPath is the times' file.
func TimesPath() string { return filepath.Join(config.Dir(), TimesName) }

// readTimes is the times; a Memory keyring (a test's) has its own.
func (a *Auto) readTimes() map[string]change {
	if mem, ok := a.Keyring.(*Memory); ok {
		mem.mu.Lock()
		defer mem.mu.Unlock()
		return maps.Clone(mem.times)
	}
	m := map[string]change{}
	if b, err := os.ReadFile(TimesPath()); err == nil && json.Unmarshal(b, &m) != nil || m == nil {
		return map[string]change{} // damaged: the times aren't known
	}
	return m
}

// note records a change, or with nil forgets the account. A failure isn't
// the caller's: the credential is stored, and its value shows the change.
func (a *Auto) note(account string, c *change) {
	if mem, ok := a.Keyring.(*Memory); ok {
		mem.mu.Lock()
		defer mem.mu.Unlock()
		if mem.times == nil {
			mem.times = map[string]change{}
		}
		if delete(mem.times, account); c != nil {
			mem.times[account] = *c
		}
		return
	}
	unlock, err := config.LockFile("secret-times.lock")
	if err != nil {
		return
	}
	defer unlock()
	m := a.readTimes()
	if c == nil {
		if _, ok := m[account]; !ok {
			return
		}
		delete(m, account)
	} else {
		m[account] = *c
	}
	for k, x := range m {
		if x.Deleted && time.Since(x.At) > removedAge {
			delete(m, k)
		}
	}
	if b, err := json.MarshalIndent(m, "", " "); err == nil {
		_ = config.WriteAtomic(TimesPath(), append(b, '\n'), 0o600)
	}
}

// Changed is when a credential was last set here, or removed (the zero time
// if that's not known).
func (a *Auto) Changed(account string) (at time.Time, deleted bool) {
	c := a.readTimes()[account]
	return c.At, c.Deleted
}
