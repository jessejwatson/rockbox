// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/podcast"
)

// PodcastCacheCheck is the agent's podcast cache check (B1-T42), at its
// start and about hourly: with podcasts.cache on, it records the cards
// plugged in, reads the feeds, downloads the episodes some card wants and
// trims the rest; with it off, it empties the cache.
type PodcastCacheCheck struct {
	Config func() (*config.Config, error) // config.Load by default
	Cache  *podcast.Cache                 // podcast.OpenCache() by default
	HTTP   *http.Client
	Log    *slog.Logger
}

// Run checks once; mounts are the Quaver cards plugged in now.
func (pc *PodcastCacheCheck) Run(ctx context.Context, mounts []string) {
	log := pc.Log
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	load := pc.Config
	if load == nil {
		load = config.Load
	}
	c := pc.Cache
	if c == nil {
		c = podcast.OpenCache()
	}
	cfg, err := load()
	if err != nil {
		log.Warn("podcast cache: can't read config.yaml", "err", err)
		return
	}
	if !cfg.Podcasts.Cache {
		if _, err := os.Stat(c.Dir); err == nil { // turned off: nothing is kept
			if n, err := c.Trim(true); err != nil {
				log.Warn("podcast cache: emptying", "err", err)
			} else if n > 0 {
				log.Info("podcast cache off: removed the cached episodes", "episodes", n, "dir", c.Dir)
			}
		}
		return
	}
	for _, m := range mounts {
		dev, err := config.LoadDevice(m)
		if err != nil {
			continue
		}
		st, err := device.LoadState(m)
		if err != nil {
			continue
		}
		RecordCacheCard(c, dev, st, log)
	}
	if len(cfg.Podcasts.Subscriptions) == 0 {
		if _, err := c.Trim(false); err != nil {
			log.Warn("podcast cache trim", "err", err)
		}
		return
	}
	log.Info("podcast cache: checking the feeds", "shows", len(cfg.Podcasts.Subscriptions), "dir", c.Dir)
	r, err := c.Refresh(ctx, pc.HTTP, cfg.Podcasts.Subscriptions, log)
	switch {
	case ctx.Err() != nil:
	case err != nil:
		log.Warn("podcast cache refresh", "err", err)
	default:
		log.Info("podcast cache checked", "feeds", r.Feeds, "failed", r.Failed, "downloaded", r.Downloaded,
			"bytes", r.Bytes, "busy", r.Busy, "trimmed", r.Trimmed)
	}
}
