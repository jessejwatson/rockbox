// SPDX-License-Identifier: GPL-2.0-or-later

package firmware

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"quaver/internal/config"
)

// B1-T22: the CLI and the TUI say when a newer quaver is available, with
// the brew command. The companion is released with the firmware (the same
// tag), so it asks the same feed for this build's channel. The answer is
// cached: commands only read the cache (no latency), and a stale cache is
// refreshed in the background.

// Every how often the feed is asked, and how long after a check that
// didn't get an answer (offline) another one is tried.
var (
	SelfCheckEvery = 24 * time.Hour
	SelfRetryEvery = time.Hour
	// SelfCheckTimeout bounds one check.
	SelfCheckTimeout = 5 * time.Second
)

// NoUpdateCheckEnv turns the check (and the notice) off when set to
// anything but "" or "0".
const NoUpdateCheckEnv = "QUAVER_NO_UPDATE_CHECK"

// SelfCheck is the newer-companion check of this build.
type SelfCheck struct {
	HTTP    *http.Client
	Feed    string
	Channel string // this build's channel (config.BuildChannel)
	Current string // this build's version
	Formula string // brew formula, for the command (control.ServiceName)
	Cache   string // the cache file
	Now     func() time.Time
}

// selfCache is the last check.
type selfCache struct {
	Feed      string    `json:"feed"`
	Channel   string    `json:"channel"`
	Checked   time.Time `json:"checked,omitempty"`   // the last answer
	Latest    string    `json:"latest,omitempty"`    // its newest version
	Attempted time.Time `json:"attempted,omitempty"` // the last try, answered or not
	Err       string    `json:"error,omitempty"`
	// RetryAt: GitHub's rate-limit reset when it refused (BRA-T12); not
	// asked again before it
	RetryAt time.Time `json:"retry_at,omitzero"`
	// Notified is the version the agent last told about (once per version).
	Notified string `json:"notified,omitempty"`
}

// NewSelfCheck is the check for this build, or nil when it's off: a dev
// build, no feed, QUAVER_NO_UPDATE_CHECK, or update_check: false.
func NewSelfCheck(cfg *config.Config, version, formula string) *SelfCheck {
	if v := os.Getenv(NoUpdateCheckEnv); v != "" && v != "0" {
		return nil
	}
	if cfg == nil || !cfg.UpdateCheckOn() || cfg.UpdateFeed == "" || version == "" || version == "dev" {
		return nil
	}
	return &SelfCheck{
		HTTP:    &http.Client{Timeout: SelfCheckTimeout},
		Feed:    cfg.UpdateFeed,
		Channel: config.BuildChannel(),
		Current: version,
		Formula: formula,
		Cache:   filepath.Join(config.Dir(), "update-check.json"),
		Now:     time.Now,
	}
}

func (c *SelfCheck) load() selfCache {
	var sc selfCache
	if b, err := os.ReadFile(c.Cache); err == nil {
		json.Unmarshal(b, &sc)
	}
	if sc.Feed != c.Feed || sc.Channel != c.Channel { // another question
		sc = selfCache{Feed: c.Feed, Channel: c.Channel, Notified: sc.Notified}
	}
	return sc
}

func (c *SelfCheck) save(sc selfCache) {
	if b, err := json.Marshal(sc); err == nil {
		config.WriteAtomic(c.Cache, b, 0o644)
	}
}

// within: t is set, not in the future, and less than d ago.
func (c *SelfCheck) within(t time.Time, d time.Duration) bool {
	now := c.Now()
	return !t.IsZero() && !now.Before(t) && now.Sub(t) < d
}

// Notice is the message for the cached answer: "quaver 0.2.1 is
// available: brew upgrade quaver", or "" (up to date, not known yet,
// offline).
func (c *SelfCheck) Notice() string {
	if c == nil {
		return ""
	}
	return c.notice(c.load().Latest)
}

func (c *SelfCheck) notice(latest string) string {
	if latest == "" || Compare(c.Current, latest) >= 0 {
		return ""
	}
	return "quaver " + latest + " is available: brew upgrade " + c.Formula
}

// Stale says the cache needs a refresh: no answer within SelfCheckEvery,
// and no try within SelfRetryEvery.
func (c *SelfCheck) Stale() bool {
	if c == nil {
		return false
	}
	sc := c.load()
	if !sc.RetryAt.IsZero() && c.Now().Before(sc.RetryAt) {
		return false
	}
	return !c.within(sc.Checked, SelfCheckEvery) && !c.within(sc.Attempted, SelfRetryEvery)
}

// Claim records a try now, so another command doesn't start one too
// (call it before refreshing in the background).
func (c *SelfCheck) Claim() {
	sc := c.load()
	sc.Attempted = c.Now()
	c.save(sc)
}

// Refresh asks the feed and caches the answer. It returns the notice for
// it. An error (offline, the feed refused) is cached too and not shown.
func (c *SelfCheck) Refresh(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, SelfCheckTimeout)
	defer cancel()
	rel, err := ForChannel(ctx, c.HTTP, c.Feed, c.Channel)
	sc := c.load()
	sc.Attempted = c.Now()
	if err != nil {
		sc.Err, sc.RetryAt = err.Error(), RetryAt(err)
		c.save(sc)
		return "", err
	}
	sc.Checked, sc.Latest, sc.Err, sc.RetryAt = sc.Attempted, strings.TrimPrefix(rel.Tag, "v"), "", time.Time{}
	c.save(sc)
	return c.notice(sc.Latest), nil
}

// NotifyOnce is the notice if it's for a version not told about yet, and
// records it as told (the agent's notification, once per version).
func (c *SelfCheck) NotifyOnce() string {
	if c == nil {
		return ""
	}
	sc := c.load()
	n := c.notice(sc.Latest)
	if n == "" || sc.Notified == sc.Latest {
		return ""
	}
	sc.Notified = sc.Latest
	c.save(sc)
	return n
}
