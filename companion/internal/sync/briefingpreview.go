// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/after"
	"quaver/internal/briefing/ai"
	"quaver/internal/device"
)

// DB-T12: the TUI's "Preview pick" and its playlist chooser, for the card
// at a mount. Read only: nothing is written to the card and it isn't
// locked (state.json is only read).

// AfterPreview is the pick that would play after the briefing now.
type AfterPreview struct {
	Pick after.Pick
	// Model is the AI model asked ("" if none was).
	Model string
	// Rules says why the rules picked when the AI would have ("" if it
	// didn't, or the settings ask for the rules): it isn't set up, or its
	// answer wasn't usable (and why).
	Rules string
}

// PreviewAfter makes the after-the-briefing pick (cfg's after:) from
// what's on the card at mount, as a briefing made now outside a sync
// would: the card's songs, episodes and playlists, without what a sync
// learns from the server (play counts, genres) or the day's facts.
func PreviewAfter(ctx context.Context, mount string, cfg *briefing.Config, now time.Time) (AfterPreview, error) {
	var out AfterPreview
	set, err := after.Load(cfg)
	if err != nil {
		return out, err
	}
	if set.Mode == after.ModeNone {
		return out, nil
	}
	s, err := previewSession(mount)
	if err != nil {
		return out, err
	}
	in := after.Context{Profile: cfg.Profile, Now: now, BriefingShow: BriefingShow}
	if loc, err := cfg.Location(); err == nil {
		in.Now = now.In(loc)
		in.Facts = briefing.Facts{Covers: briefing.CoversDay(now, loc, cfg.Cutoff()), Location: loc.String()}
	}
	var prov ai.Provider
	if set.Mode != after.ModePlaylist && set.Pick != "rules" {
		if prov = afterProvider(cfg); prov == nil {
			if cfg.Writer.Kind == "ai" {
				out.Rules = "the AI writer isn't set up (quaver briefing setup)"
			} else {
				out.Rules = "the writer isn't AI"
			}
		}
	}
	warn := &warnings{}
	out.Pick, err = after.Choose(ctx, set, s.afterCandidates(), in, prov, slog.New(warn))
	if prov != nil {
		out.Model = prov.Name()
		if !strings.HasPrefix(out.Pick.By, "ai:") {
			out.Rules = "the AI's pick wasn't usable"
			if warn.err != "" {
				out.Rules += ": " + warn.err
			}
		}
	}
	return out, err
}

// CardPlaylists are the names of the playlists on the card at mount, as
// the player has them.
func CardPlaylists(mount string) ([]string, error) {
	s, err := previewSession(mount)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, p := range s.afterCandidates().Playlists {
		names = append(names, p.Name)
	}
	return names, nil
}

// previewSession is a read-only session on the card at mount.
func previewSession(mount string) (*Session, error) {
	st, ld, err := device.LoadStateFrom(mount)
	if err != nil {
		return nil, err
	}
	if ld.Damaged != nil {
		return nil, fmt.Errorf("the card's state.json is damaged (%v): sync the card first", ld.Damaged)
	}
	deps := Deps{}
	deps.defaults()
	return &Session{Mount: mount, Deps: deps, State: st, started: deps.Now()}, nil
}

// warnings is a slog.Handler keeping the last warning's err.
type warnings struct{ err string }

func (w *warnings) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelWarn }
func (w *warnings) Handle(_ context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "err" {
			w.err = a.Value.String()
		}
		return true
	})
	return nil
}
func (w *warnings) WithAttrs([]slog.Attr) slog.Handler { return w }
func (w *warnings) WithGroup(string) slog.Handler      { return w }
