// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"syscall"
	"time"

	"quaver/internal/config"
)

// Cache keeps new episodes on this computer between syncs, so a sync copies
// them instead of downloading them (podcasts.cache in config.yaml,
// B1-T42). The agent fills it about hourly (Refresh). It holds only what
// some known card still wants: an episode among the newest Keep of a show
// the card takes, that the card hasn't got and (with remove_played) hasn't
// finished. Each sync records what its card wants and has, then trims the
// rest; so does each refresh.
//
// <dir>/index.json is the cards' wants and the feeds' newest episodes;
// <dir>/<key>.<ext> are the episodes, written as .part files and renamed;
// <dir>/locks/<key> are the per-episode locks: a sync copying an episode
// holds a shared lock, the agent an exclusive one while it downloads or
// deletes it, and neither waits for the other (a sync downloads the
// episode itself instead; the agent leaves it for the next refresh).
type Cache struct {
	Dir string
	// Now is the clock (tests); time.Now by default.
	Now func() time.Time
	mu  gosync.Mutex
}

// CacheDir is the cache's folder: the user cache folder's quaver/podcasts
// (~/Library/Caches on macOS, $XDG_CACHE_HOME or ~/.cache on Linux);
// QUAVER_CACHE_DIR overrides the user cache folder.
func CacheDir() string {
	if d := os.Getenv("QUAVER_CACHE_DIR"); d != "" {
		return filepath.Join(d, "podcasts")
	}
	d, err := os.UserCacheDir()
	if err != nil {
		d = filepath.Join(os.TempDir(), "quaver-cache")
	}
	return filepath.Join(d, "quaver", "podcasts")
}

// OpenCache returns the cache in CacheDir.
func OpenCache() *Cache { return &Cache{Dir: CacheDir()} }

func (c *Cache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// CardWants is what one card takes, as last seen (its device.yaml, and the
// episodes on it and finished on it).
type CardWants struct {
	Name     string                `json:"name,omitempty"`
	Podcasts config.DevicePodcasts `json:"podcasts"`
	Have     []string              `json:"have"`             // episode keys on the card
	Played   []string              `json:"played,omitempty"` // keys finished and removed
	Updated  time.Time             `json:"updated"`
}

// CachedFile is one episode in the cache.
type CachedFile struct {
	Feed string    `json:"feed"`
	Ext  string    `json:"ext"`
	Size int64     `json:"size"`
	Got  time.Time `json:"got"`
}

type index struct {
	// Feeds are each feed's newest episode keys, newest first, as last read.
	Feeds map[string][]string   `json:"feeds"`
	Files map[string]CachedFile `json:"files"`
	Cards map[string]CardWants  `json:"cards"`
}

// FeedKeys is how many of a feed's newest episodes the index keeps.
const FeedKeys = config.MaxPodcastKeep

// CardsFor is how long a card not seen is still provided for.
const CardsFor = 60 * 24 * time.Hour

func (c *Cache) indexPath() string { return filepath.Join(c.Dir, "index.json") }

// withIndex runs fn on the index, locked against this process (mu) and
// others (index.lock), and saves it if fn says so.
func (c *Cache) withIndex(fn func(ix *index) (save bool, err error)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return err
	}
	lf, err := os.OpenFile(filepath.Join(c.Dir, "index.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	ix := &index{}
	if b, err := os.ReadFile(c.indexPath()); err == nil {
		_ = json.Unmarshal(b, ix)
	}
	if ix.Feeds == nil {
		ix.Feeds = map[string][]string{}
	}
	if ix.Files == nil {
		ix.Files = map[string]CachedFile{}
	}
	if ix.Cards == nil {
		ix.Cards = map[string]CardWants{}
	}
	save, err := fn(ix)
	if err != nil || !save {
		return err
	}
	b, err := json.MarshalIndent(ix, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteAtomic(c.indexPath(), b, 0o644)
}

// File is where an episode is (or would be) cached.
func (c *Cache) File(key, ext string) string { return filepath.Join(c.Dir, key+"."+ext) }

// errBusy: the episode is locked the other way.
var errBusy = errors.New("in use")

// lock takes an episode's lock without waiting: shared to read the file,
// exclusive to write or delete it; errBusy when the other side has it.
func (c *Cache) lock(key string, exclusive bool) (func(), error) {
	dir := filepath.Join(c.Dir, "locks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, key), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errBusy
		}
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// Open returns a cached episode's file to copy, held (the agent doesn't
// download or delete it) until release. ok is false if it isn't cached
// whole, or the agent is writing it just now.
func (c *Cache) Open(key string) (path string, release func(), ok bool) {
	var f CachedFile
	var have bool
	if err := c.withIndex(func(ix *index) (bool, error) {
		f, have = ix.Files[key]
		return false, nil
	}); err != nil || !have {
		return "", nil, false
	}
	rel, err := c.lock(key, false)
	if err != nil {
		return "", nil, false
	}
	p := c.File(key, f.Ext)
	if fi, err := os.Stat(p); err != nil || fi.Size() != f.Size {
		rel()
		return "", nil, false
	}
	return p, rel, true
}

// whole reports whether an episode is in the index and its file is whole,
// without its lock (the caller may hold it).
func (c *Cache) whole(key string) bool {
	var f CachedFile
	var have bool
	if err := c.withIndex(func(ix *index) (bool, error) {
		f, have = ix.Files[key]
		return false, nil
	}); err != nil || !have {
		return false
	}
	fi, err := os.Stat(c.File(key, f.Ext))
	return err == nil && fi.Size() == f.Size
}

// Has reports whether an episode is cached whole.
func (c *Cache) Has(key string) bool {
	_, rel, ok := c.Open(key)
	if ok {
		rel()
	}
	return ok
}

// NoteFeed records a feed's newest episodes (as just read).
func (c *Cache) NoteFeed(feedURL string, f *Feed) error {
	var keys []string
	for _, e := range f.Newest(FeedKeys) {
		keys = append(keys, Key(feedURL, e.GUID))
	}
	return c.withIndex(func(ix *index) (bool, error) {
		ix.Feeds[config.NormURL(feedURL)] = keys
		return true, nil
	})
}

// RecordCard records what a card takes and has (by its device id).
func (c *Cache) RecordCard(id string, w CardWants) error {
	if w.Updated.IsZero() {
		w.Updated = c.now().UTC()
	}
	return c.withIndex(func(ix *index) (bool, error) {
		ix.Cards[id] = w
		return true, nil
	})
}

// wanted is the episode keys some card wants and hasn't got. Cards not
// seen for CardsFor are forgotten.
func (ix *index) wanted(now time.Time) map[string]bool {
	out := map[string]bool{}
	for id, cw := range ix.Cards {
		if now.Sub(cw.Updated) > CardsFor {
			delete(ix.Cards, id)
			continue
		}
		skip := map[string]bool{}
		for _, k := range cw.Have {
			skip[k] = true
		}
		if cw.Podcasts.RemovePlayed {
			for _, k := range cw.Played {
				skip[k] = true
			}
		}
		for feed, keys := range ix.Feeds {
			if !cw.Podcasts.Wants(feed) {
				continue
			}
			for i, k := range keys {
				if i < cw.Podcasts.Keep && !skip[k] {
					out[k] = true
				}
			}
		}
	}
	return out
}

// Wanted is the episode keys some card wants and hasn't got.
func (c *Cache) Wanted() map[string]bool {
	var w map[string]bool
	_ = c.withIndex(func(ix *index) (bool, error) {
		w = ix.wanted(c.now())
		return false, nil
	})
	return w
}

// Trim deletes the cached episodes no card wants any more (all of them with
// all false), and the leftovers of interrupted downloads. An episode a
// sync is copying stays until the next trim. It returns how many it
// deleted.
func (c *Cache) Trim(all bool) (int, error) {
	n := 0
	err := c.withIndex(func(ix *index) (bool, error) {
		want := ix.wanted(c.now())
		for key, f := range ix.Files {
			if want[key] && !all {
				continue
			}
			rel, err := c.lock(key, true)
			if err != nil {
				continue // being copied: next time
			}
			err = os.Remove(c.File(key, f.Ext))
			os.Remove(filepath.Join(c.Dir, "locks", key))
			rel()
			if err != nil && !os.IsNotExist(err) {
				return true, err
			}
			delete(ix.Files, key)
			n++
		}
		if all {
			ix.Feeds = map[string][]string{}
		}
		return true, nil
	})
	parts, _ := filepath.Glob(filepath.Join(c.Dir, "*.part"))
	for _, p := range parts {
		key, _, _ := strings.Cut(filepath.Base(p), ".")
		if rel, err := c.lock(key, true); err == nil {
			os.Remove(p)
			rel()
		}
	}
	return n, err
}

// Download fetches an episode into the cache: to a .part file, renamed
// when it's whole. It doesn't start while a sync is copying the episode
// (errBusy, left for the next refresh).
func (c *Cache) Download(ctx context.Context, hc *http.Client, feedURL string, e Episode) (int64, error) {
	key := Key(feedURL, e.GUID)
	rel, err := c.lock(key, true)
	if err != nil {
		return 0, err
	}
	defer rel()
	return c.download(ctx, hc, feedURL, e)
}

// BusyPoll is how often Fetch looks again while another process (the
// agent) downloads the episode it wants; CacheWait is how long it waits
// while that download's file doesn't grow, before it gives up
// (ErrCacheStalled) and the caller downloads the episode itself.
var (
	BusyPoll  = time.Second
	CacheWait = 90 * time.Second
)

// ErrCacheStalled: another process holds the episode, and its download
// hasn't grown for CacheWait.
var ErrCacheStalled = errors.New("podcast cache: the episode's download there has stalled")

// Fetch returns an episode's cached file, held until release (B1-T46): the
// one cached, else the one another process (the agent) is downloading just
// now, once it's done, else one it downloads into the cache itself
// (downloaded true). So a sync and the agent never download the same
// episode at once: the host (Megaphone's CDN, for one) dropped both.
func (c *Cache) Fetch(ctx context.Context, hc *http.Client, feedURL string, e Episode) (path string, release func(), downloaded bool, err error) {
	key := Key(feedURL, e.GUID)
	part := c.File(key, e.Ext()) + ".part"
	tried := false
	var size int64 = -2 // the other download's size when last seen to change
	since := time.Now()
	for {
		if p, rel, ok := c.Open(key); ok {
			return p, rel, downloaded, nil
		}
		if tried { // ours, downloaded and indexed, but not there whole
			return "", nil, false, fmt.Errorf("podcast cache: %s isn't there after its download", key)
		}
		rel, err := c.lock(key, true)
		switch {
		case errors.Is(err, errBusy): // being written, or read for a copy: wait while it moves
			var now int64 = -1
			if fi, err := os.Stat(part); err == nil {
				now = fi.Size()
			}
			if now != size {
				size, since = now, time.Now()
			} else if time.Since(since) >= CacheWait {
				return "", nil, false, ErrCacheStalled
			}
			if err := wait(ctx, BusyPoll); err != nil {
				return "", nil, false, err
			}
			continue
		case err != nil:
			return "", nil, false, err
		}
		if c.whole(key) { // finished between Open and lock
			rel()
			continue
		}
		_, err = c.download(ctx, hc, feedURL, e)
		rel()
		if err != nil {
			return "", nil, false, err
		}
		downloaded, tried = true, true
	}
}

// download downloads an episode into the cache; the caller holds its
// exclusive lock.
func (c *Cache) download(ctx context.Context, hc *http.Client, feedURL string, e Episode) (int64, error) {
	key := Key(feedURL, e.GUID)
	ext := e.Ext()
	dst := c.File(key, ext)
	n, err := DownloadTo(ctx, hc, e.URL, dst+".part")
	if err != nil {
		return 0, err
	}
	if err := os.Rename(dst+".part", dst); err != nil {
		os.Remove(dst + ".part")
		return 0, err
	}
	return n, c.withIndex(func(ix *index) (bool, error) {
		ix.Files[key] = CachedFile{Feed: config.NormURL(feedURL), Ext: ext, Size: n, Got: c.now().UTC()}
		return true, nil
	})
}

// RefreshResult is what a cache refresh did.
type RefreshResult struct {
	Feeds, Failed, Downloaded, Busy, Trimmed int
	Bytes                                    int64
}

// Refresh reads every subscribed feed and downloads the new episodes some
// card wants, then trims what none wants (the agent, about hourly). A feed
// or episode that fails is logged and skipped.
func (c *Cache) Refresh(ctx context.Context, hc *http.Client, subs []config.Subscription, log *slog.Logger) (RefreshResult, error) {
	var r RefreshResult
	feeds := map[string]*Feed{}
	for _, s := range subs {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		f, err := Fetch(ctx, hc, s.FeedURL)
		if err != nil {
			if ctx.Err() != nil {
				return r, ctx.Err()
			}
			r.Failed++
			log.Warn("podcast cache: feed failed", "show", s.Title, "feed", s.FeedURL, "err", err)
			continue
		}
		r.Feeds++
		feeds[s.FeedURL] = f
		if err := c.NoteFeed(s.FeedURL, f); err != nil {
			return r, err
		}
	}
	want := c.Wanted()
	for feedURL, f := range feeds {
		for _, e := range f.Newest(FeedKeys) {
			key := Key(feedURL, e.GUID)
			if !want[key] || c.Has(key) {
				continue
			}
			n, err := c.Download(ctx, hc, feedURL, e)
			switch {
			case err == nil:
				r.Downloaded++
				r.Bytes += n
				log.Info("podcast cache: downloaded", "show", f.Title, "episode", e.Title, "bytes", n)
			case ctx.Err() != nil:
				return r, ctx.Err()
			case errors.Is(err, errBusy):
				r.Busy++
				log.Info("podcast cache: a sync is copying the episode; left for later", "show", f.Title, "episode", e.Title)
			default:
				r.Failed++
				log.Warn("podcast cache: episode failed", "show", f.Title, "episode", e.Title, "err", err)
			}
		}
	}
	n, err := c.Trim(false)
	r.Trimmed = n
	return r, err
}
