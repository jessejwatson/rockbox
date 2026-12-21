// SPDX-License-Identifier: GPL-2.0-or-later

package firmware

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
)

// B1-T21: with auto_update_firmware on, a sync first installs a newer
// firmware from the update channel, as quaver install does without
// --force: the same channel and feed, the SHA256SUMS check, and never the
// same release again or an older one.

// B1-T24: the feed is asked at every sync (once per plug-in): betas come
// out several times an hour, so an answer kept for an hour missed them.
// Only a failed check is kept, for RetryAfter: plugging in again meanwhile
// (an offline computer, a refusing feed) doesn't ask again.
var RetryAfter = 5 * time.Minute

// Update is what an automatic update did.
type Update struct {
	From      string // the card's firmware before ("" unknown)
	Latest    string // the newest release on the channel ("" not known)
	Installed string // the version installed, "" if nothing was
	Cached    bool   // the feed wasn't asked: its last check failed recently
	// Skipped is why the update didn't happen, for the notification and
	// sync status ("" when it ran, or the card is up to date)
	Skipped string
}

// Update stages, in AutoError.Stage.
const (
	StageCheck    = "check"
	StageDownload = "download"
	StageVerify   = "verify"
	StageInstall  = "install"
)

// AutoError is an automatic update that failed: Stage says where.
type AutoError struct {
	Stage   string
	Version string // the release it was installing ("" at the check)
	Err     error
}

func (e *AutoError) Error() string {
	if e.Version == "" {
		return "firmware " + e.Stage + ": " + e.Err.Error()
	}
	return "firmware " + e.Version + " " + e.Stage + ": " + e.Err.Error()
}

func (e *AutoError) Unwrap() error { return e.Err }

// Auto updates a card's firmware before a sync.
type Auto struct {
	HTTP    *http.Client
	Feed    string
	Channel string
	Cache   string // the last check (JSON); "" never caches
	Now     func() time.Time
	Log     *slog.Logger
	// Progress hears the install's progress (B1-T53), once there's one
	// to make; nil hears nothing.
	Progress func(Progress)
}

// NewAuto is the automatic update for cfg, or nil when it's off.
func NewAuto(cfg *config.Config, log *slog.Logger) *Auto {
	if !cfg.AutoUpdateFirmware {
		return nil
	}
	return &Auto{
		HTTP:    &http.Client{Timeout: 10 * time.Minute},
		Feed:    cfg.UpdateFeed,
		Channel: cfg.EffectiveChannel(),
		Cache:   CachePath(),
		Now:     time.Now,
		Log:     log,
	}
}

// CachePath is where the last feed check is kept.
func CachePath() string { return filepath.Join(config.Dir(), "firmware-check.json") }

// checkCache is the last feed check: its answer, or its error.
type checkCache struct {
	Checked time.Time `json:"checked"`
	Feed    string    `json:"feed"`
	Channel string    `json:"channel"`
	Release *Release  `json:"release,omitempty"`
	Err     string    `json:"error,omitempty"`
	// RetryAt is GitHub's rate-limit reset when it refused (BRA-T12): not
	// asked again before it, if that's later than RetryAfter
	RetryAt time.Time `json:"retry_at,omitzero"`
}

// next is when a failed check may be asked again.
func (c *checkCache) next() time.Time {
	t := c.Checked.Add(RetryAfter)
	if c.RetryAt.After(t) {
		t = c.RetryAt
	}
	return t
}

func (a *Auto) log() *slog.Logger {
	if a.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return a.Log
}

// latest is the newest release on the channel, from the feed. Within
// RetryAfter of a failed check (for the same feed and channel) the feed
// isn't asked: rel and err are nil, and failed is that check (it was
// reported then).
func (a *Auto) latest(ctx context.Context) (rel *Release, failed *checkCache, err error) {
	now := a.Now()
	if a.Cache != "" {
		var c checkCache
		if b, rerr := os.ReadFile(a.Cache); rerr == nil && json.Unmarshal(b, &c) == nil && c.Err != "" &&
			c.Feed == a.Feed && c.Channel == a.Channel && !now.Before(c.Checked) && now.Before(c.next()) {
			a.log().Info("firmware: the last check failed; not asking the feed again yet",
				"checked", c.Checked, "err", c.Err, "next", c.next())
			return nil, &c, nil
		}
	}
	rel, err = ForChannel(ctx, a.HTTP, a.Feed, a.Channel)
	if ctx.Err() != nil {
		return nil, nil, ctx.Err() // a pause or a stop: not a check
	}
	if a.Cache != "" {
		c := checkCache{Checked: now, Feed: a.Feed, Channel: a.Channel, Release: rel}
		if err != nil {
			c.Release, c.Err, c.RetryAt = nil, err.Error(), RetryAt(err)
		}
		if b, merr := json.Marshal(c); merr == nil {
			if werr := config.WriteAtomic(a.Cache, b, 0o644); werr != nil {
				a.log().Warn("firmware: can't save the check", "err", werr)
			}
		}
	}
	return rel, nil, err
}

// Run installs a newer firmware on the card at mount, if there's one. It
// writes only under .rockbox/ (see Install), so the sync that calls it
// can carry on afterwards. A card whose firmware version is unknown is
// left alone: quaver install puts Quaver on a card.
func (a *Auto) Run(ctx context.Context, mount string) (*Update, error) {
	up := &Update{From: device.FirmwareVersion(mount)}
	if up.From == "" { // not worth asking the feed
		up.Skipped = "the card's firmware version is unknown (no .rockbox/quaver.version), so it isn't updated " +
			"automatically. Install Quaver once with: quaver install " + mount
		a.log().Info("firmware: the card's version is unknown; not updating it automatically")
		return up, nil
	}
	rel, failed, err := a.latest(ctx)
	if failed != nil {
		up.Cached = true
		up.Skipped = "the check for new firmware at " + failed.Checked.Local().Format("15:04") + " failed (" +
			failed.Err + "); Quaver asks again at a sync from " + failed.next().Local().Format("15:04")
		return up, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return up, err
		}
		return up, &AutoError{Stage: StageCheck, Err: err}
	}
	if rel == nil {
		return up, nil
	}
	up.Latest = strings.TrimPrefix(rel.Tag, "v")
	if Compare(up.From, rel.Tag) >= 0 {
		a.log().Info("firmware: up to date", "card", up.From, "latest", up.Latest)
		return up, nil
	}
	a.log().Info("firmware: updating", "from", up.From, "to", up.Latest, "channel", a.Channel)
	dir, err := os.MkdirTemp("", "quaver-fw")
	if err != nil {
		return up, &AutoError{Stage: StageDownload, Version: up.Latest, Err: err}
	}
	defer os.RemoveAll(dir)
	job := NewJob(a.Progress)
	zipPath, sumsPath, err := job.Download(ctx, a.HTTP, rel, dir)
	if err != nil {
		if ctx.Err() != nil {
			return up, ctx.Err()
		}
		return up, &AutoError{Stage: StageDownload, Version: up.Latest, Err: err}
	}
	if err := job.Verify(zipPath, sumsPath); err != nil {
		return up, &AutoError{Stage: StageVerify, Version: up.Latest, Err: err}
	}
	n, err := job.Install(mount, zipPath, up.Latest)
	if err != nil {
		return up, &AutoError{Stage: StageInstall, Version: up.Latest, Err: fmt.Errorf("after %d files: %w", n, err)}
	}
	up.Installed = device.FirmwareVersion(mount)
	a.log().Info("firmware: updated", "from", up.From, "to", up.Installed, "files", n)
	return up, nil
}

// Update is Run as an UpdateFunc: with progress as its Progress.
func (a *Auto) Update(ctx context.Context, mount string, progress func(Progress)) (*Update, error) {
	a.Progress = progress
	return a.Run(ctx, mount)
}

// UpdateFunc updates a card's firmware, telling progress how an install
// goes (B1-T53; progress may be nil).
type UpdateFunc func(ctx context.Context, mount string, progress func(Progress)) (*Update, error)

// Hook is sync.Deps.UpdateFirmware: it reads config.yaml at each sync, so
// turning auto_update_firmware on or off applies to a running agent too.
func Hook(log *slog.Logger) UpdateFunc {
	return func(ctx context.Context, mount string, progress func(Progress)) (*Update, error) {
		cfg, err := config.Load()
		if err != nil {
			return nil, &AutoError{Stage: StageCheck, Err: err}
		}
		a := NewAuto(cfg, log)
		if a == nil {
			return nil, nil
		}
		return a.Update(ctx, mount, progress)
	}
}

// LastCheck is the last feed check an automatic update made (for quaver
// sync status): when, the newest release it found, or its error (the feed
// is asked again from checked + RetryAfter).
func LastCheck() (checked time.Time, latest, errText string, ok bool) {
	b, err := os.ReadFile(CachePath())
	if err != nil {
		return time.Time{}, "", "", false
	}
	var c checkCache
	if json.Unmarshal(b, &c) != nil {
		return time.Time{}, "", "", false
	}
	if c.Release != nil {
		latest = strings.TrimPrefix(c.Release.Tag, "v")
	}
	return c.Checked, latest, c.Err, true
}
