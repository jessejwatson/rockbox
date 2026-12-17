// SPDX-License-Identifier: GPL-2.0-or-later

package config

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

// This file keeps the programs that share config.yaml (the agent, terminal
// UIs, the CLI) from undoing each other's changes (DB-T08). A card's
// settings can change the file at any time, so a terminal UI that has been
// open for an hour must not write its old copy over them: it would look
// like an edit made now, and travel to every other computer.

// OnSave, if set, is called after Save wrote config.yaml, with the config
// folder locked (cardsettings stamps the edit with its time). It must not
// call Save or Lock.
var OnSave func()

// Saved tells OnSave that another settings file in the config folder was
// written (briefing.yaml). The caller holds no lock.
func Saved() {
	if OnSave == nil {
		return
	}
	if unlock, err := Lock(); err == nil {
		defer unlock()
		OnSave()
	}
}

// Lock serialises the writers of the config folder's settings with an flock.
func Lock() (unlock func(), err error) { return LockFile("settings.lock") }

// LockFile is Lock with a lock file of its own in the config folder.
func LockFile(name string) (unlock func(), err error) {
	p := filepath.Join(Dir(), name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// clone is a deep copy of the settings (without what it was loaded as).
func (c *Config) clone() *Config {
	out := *c
	out.loaded = nil
	out.Servers = slices.Clone(c.Servers)
	out.Agent.WatchPaths = slices.Clone(c.Agent.WatchPaths)
	out.Podcasts.Subscriptions = slices.Clone(c.Podcasts.Subscriptions)
	for _, p := range []**bool{&out.UpdateCheck, &out.SyncSettings, &out.SyncAbout} {
		if *p != nil {
			v := **p
			*p = &v
		}
	}
	return &out
}

// Save writes the computer config: the changes made to c since it was
// loaded, onto the file as it is now.
func (c *Config) Save() error {
	unlock, err := Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := c.SaveLocked(); err != nil {
		return err
	}
	if OnSave != nil {
		OnSave()
	}
	return nil
}

// SaveLocked is Save for a caller that holds Lock; it doesn't call OnSave.
func (c *Config) SaveLocked() error {
	out := c
	if c.loaded != nil {
		// a file damaged meanwhile is replaced, as before
		if cur, err := Load(); err == nil {
			out = merge3(c, c.loaded, cur)
		}
	}
	if err := out.SaveTo(Path()); err != nil {
		return err
	}
	if c.loaded != nil {
		c.adopt(out)
	}
	return nil
}

// Reload takes in what other programs changed in config.yaml since c was
// loaded, keeping changes made to c but not saved yet. A config that
// wasn't loaded from the file (a test's) is left as it is.
func (c *Config) Reload() (changed bool, err error) {
	if c.loaded == nil {
		return false, nil
	}
	cur, err := Load()
	if err != nil || same(cur, c.loaded) {
		return false, err
	}
	out := merge3(c, c.loaded, cur)
	base := cur.clone()
	c.adopt(out)
	c.loaded = base
	return true, nil
}

// FromFile says c was loaded from config.yaml (or its absence).
func (c *Config) FromFile() bool { return c.loaded != nil }

// Current is the config as the file has it now, for a program that loaded
// c long ago; c itself if it didn't come from the file or can't be read.
func (c *Config) Current() *Config {
	if c.loaded != nil {
		if cur, err := Load(); err == nil {
			return cur
		}
	}
	return c
}

func (c *Config) adopt(o *Config) {
	n := o.clone()
	n.loaded = o.clone()
	*c = *n
}

func samePtr(a, b *bool) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// same compares what's saved in the file.
func same(a, b *Config) bool {
	return slices.Equal(a.Servers, b.Servers) && a.UpdateFeed == b.UpdateFeed && a.Channel == b.Channel &&
		a.AutoUpdateFirmware == b.AutoUpdateFirmware && samePtr(a.UpdateCheck, b.UpdateCheck) &&
		samePtr(a.SyncSettings, b.SyncSettings) && samePtr(a.SyncAbout, b.SyncAbout) &&
		a.Agent.AutoSync == b.Agent.AutoSync && a.Agent.AutoMount == b.Agent.AutoMount && a.Agent.Notify == b.Agent.Notify &&
		slices.Equal(a.Agent.WatchPaths, b.Agent.WatchPaths) &&
		slices.Equal(a.Podcasts.Subscriptions, b.Podcasts.Subscriptions) && a.Podcasts.Cache == b.Podcasts.Cache && a.Sounds == b.Sounds
}

func pick[T comparable](mine, base, cur T) T {
	if mine != base {
		return mine
	}
	return cur
}

func pickPtr(mine, base, cur *bool) *bool {
	if !samePtr(mine, base) {
		return mine
	}
	return cur
}

// ServerKey and FeedKey identify a server and a podcast in a list.
func ServerKey(s Server) string { return feedKey(s.URL) + "|" + s.Username }

// FeedKey is a feed URL's identity (SameFeed compares it).
func FeedKey(u string) string { return feedKey(u) }

// merge3 applies the changes from base to mine onto cur.
func merge3(mine, base, cur *Config) *Config {
	out := cur.clone()
	out.Servers = mergeList(mine.Servers, base.Servers, cur.Servers, ServerKey)
	out.Podcasts.Subscriptions = mergeList(mine.Podcasts.Subscriptions, base.Podcasts.Subscriptions, cur.Podcasts.Subscriptions,
		func(s Subscription) string { return feedKey(s.FeedURL) })
	out.Podcasts.Cache = pick(mine.Podcasts.Cache, base.Podcasts.Cache, cur.Podcasts.Cache)
	out.Sounds = pick(mine.Sounds, base.Sounds, cur.Sounds)
	if mine.UpdateFeed != base.UpdateFeed {
		out.UpdateFeed, out.FeedNote = mine.UpdateFeed, mine.FeedNote
	}
	out.Channel = pick(mine.Channel, base.Channel, cur.Channel)
	out.AutoUpdateFirmware = pick(mine.AutoUpdateFirmware, base.AutoUpdateFirmware, cur.AutoUpdateFirmware)
	out.UpdateCheck = pickPtr(mine.UpdateCheck, base.UpdateCheck, cur.UpdateCheck)
	out.SyncSettings = pickPtr(mine.SyncSettings, base.SyncSettings, cur.SyncSettings)
	out.SyncAbout = pickPtr(mine.SyncAbout, base.SyncAbout, cur.SyncAbout)
	out.Agent.AutoSync = pick(mine.Agent.AutoSync, base.Agent.AutoSync, cur.Agent.AutoSync)
	out.Agent.AutoMount = pick(mine.Agent.AutoMount, base.Agent.AutoMount, cur.Agent.AutoMount)
	out.Agent.Notify = pick(mine.Agent.Notify, base.Agent.Notify, cur.Agent.Notify)
	if !slices.Equal(mine.Agent.WatchPaths, base.Agent.WatchPaths) {
		out.Agent.WatchPaths = slices.Clone(mine.Agent.WatchPaths)
	}
	return out
}

// mergeList applies the items added, changed and removed from base to mine
// onto cur. Without changes in cur it is mine, in mine's order.
func mergeList[T comparable](mine, base, cur []T, key func(T) string) []T {
	if slices.Equal(base, cur) {
		return slices.Clone(mine)
	}
	index := func(l []T) map[string]T {
		m := map[string]T{}
		for _, x := range l {
			m[key(x)] = x
		}
		return m
	}
	m, b := index(mine), index(base)
	var out []T
	in := map[string]bool{}
	for _, x := range cur {
		k := key(x)
		old, had := b[k]
		now, have := m[k]
		switch {
		case had && !have: // removed here
			continue
		case have && (!had || now != old): // changed here
			x = now
		}
		in[k] = true
		out = append(out, x)
	}
	for _, x := range mine {
		if _, had := b[key(x)]; !had && !in[key(x)] {
			out = append(out, x) // added here
		} else if old := b[key(x)]; had && old != x && !in[key(x)] {
			out = append(out, x) // changed here, removed there: the change is kept
		}
	}
	return out
}
