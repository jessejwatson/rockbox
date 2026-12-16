// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"quaver/internal/art"
	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/podcast"
)

// DB-T03: the Daily Briefing's episode. The script is spoken section by
// section (voice.Render) and put in its own show folder in Podcasts:
//
//	/Podcasts/Daily Briefing/cover.jpg
//	/Podcasts/Daily Briefing/<YYYY-MM-DD> Daily Briefing.mp3   (the day it covers)
//	/Podcasts/Daily Briefing/<YYYY-MM-DD> Daily Briefing.chapters   one chapter a section (B1-T61)
//	/Podcasts/Daily Briefing/<YYYY-MM-DD> Daily Briefing.txt        the script's notes (B1-T59)
//
// It's recorded in state.json (State.Briefing), and only those files are
// ever changed: a new briefing replaces the one before (one on the card).
// A new day's file has a new name, so the player shows it as New, and
// podcasts.state keeps its position like any episode's. Made again for the
// same day, it replaces that day's file, unless what's said and the voice
// are the same (then it isn't spoken again). Any failure is a warning: the
// sync's result doesn't change.

// BriefingShow is the briefing's show: its folder in Podcasts and its
// files' names.
const BriefingShow = "Daily Briefing"

// PhaseBriefing is the progress phase while the briefing is made: File
// says what's happening (BriefingWriting, then "speaking…").
const (
	PhaseBriefing   = "briefing"
	BriefingWriting = "writing…"
)

// briefingDir is the briefing's folder on the card.
var briefingDir = path.Join(PodcastDir, BriefingShow)

// BriefingPath is the episode for the day covers (YYYY-MM-DD).
func BriefingPath(covers string) string {
	return path.Join(briefingDir, covers+" "+BriefingShow+".mp3")
}

func (s *Session) voices() []voice.Engine {
	if s.Deps.BriefingVoices != nil {
		return s.Deps.BriefingVoices()
	}
	return voice.Engines(voice.TTSDir())
}

// MakeBriefing makes a briefing now and puts it on the card at mount,
// outside a sync (DB-T07's schedule; the sync itself uses makeBriefing):
// the card is locked as a sync locks it, and its state.json is read and
// saved. deps gives the log, the time, progress and the voices; env the
// sources' environment (nil for the defaults; there's nothing new on the
// card). The error is the briefing's, or why the card can't take it.
func MakeBriefing(ctx context.Context, mount string, cfg *briefing.Config, deps Deps, env *briefing.Env) error {
	if cfg == nil {
		return errors.New("no briefing config")
	}
	deps.defaults()
	s := &Session{Mount: mount, Deps: deps, started: deps.Now()}
	dev, err := config.LoadDevice(mount)
	if err != nil {
		return fmt.Errorf("%s: %w", mount, err)
	}
	s.Dev = dev
	unlock, err := device.Lock(mount)
	if err != nil {
		return err
	}
	defer unlock()
	st, ld, err := device.LoadStateFrom(mount)
	if err != nil {
		return err
	}
	if ld.Damaged != nil {
		return fmt.Errorf("the card's state.json is damaged (%v): sync the card first", ld.Damaged)
	}
	s.State = st
	if err := s.makeTmp(); err != nil {
		return err
	}
	defer s.removeTmp()
	if env == nil {
		env = &briefing.Env{}
	}
	env.Log = s.Log
	env.Produce = func(ctx context.Context, f briefing.Facts, sc briefing.Script) error {
		return s.produceBriefing(ctx, f, sc, cfg)
	}
	s.Progress(Event{Phase: PhaseBriefing, File: BriefingWriting})
	err = briefing.Run(ctx, cfg, env, mount, s.Now())
	if serr := s.State.Save(mount); serr != nil && err == nil {
		err = serr
	}
	return err
}

// produceBriefing speaks the script and puts the episode on the card
// (briefing.Env.Produce).
func (s *Session) produceBriefing(ctx context.Context, f briefing.Facts, sc briefing.Script, cfg *briefing.Config) error {
	vc, err := voice.ConfigOf(cfg.Voice)
	if err != nil {
		s.Log.Warn("briefing: the voice settings can't be read; the default voice speaks", "err", err)
	}
	ch, err := voice.Choose(s.voices(), vc)
	if err != nil {
		return fmt.Errorf("no voice to speak it: %w", err)
	}
	if ch.Warning != "" {
		s.Log.Warn("briefing: "+ch.Warning, "configured", vc.EngineName())
	}
	sections := voice.Sections(sc)
	covers := f.Covers.Format("2006-01-02")
	dest := BriefingPath(covers)
	sum := briefingSum(ch, sections, sc.Notes)

	old := s.State.Briefing
	if old != nil && old.Path == dest && old.Sum == sum && exists(s.abs(dest)) {
		s.Log.Info("briefing: the same as the one on the card; not spoken again", "path", dest)
		return nil
	}
	if (old == nil || old.Path != dest) && exists(s.abs(dest)) {
		return fmt.Errorf("a file Quaver didn't write is at %s; left as it is", dest)
	}

	work, err := voice.WorkDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	mp3 := filepath.Join(work, "briefing.mp3")
	tags := voice.Tags{Title: BriefingShow + " " + covers, Artist: "Quaver", Album: BriefingShow, Date: covers, Genre: "Podcast"}
	ep, err := voice.Render(ctx, ch, sections, tags, work, mp3, func(done, total int) {
		s.Progress(Event{Phase: PhaseBriefing, File: "speaking…", Done: done, Total: total})
	})
	if err != nil {
		return err
	}

	// the audio, renamed into place from this session's tmp folder
	if err := os.MkdirAll(s.abs(briefingDir), 0o755); err != nil {
		return err
	}
	if s.tmpDir == "" { // made outside Execute
		if err := s.makeTmp(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(s.tmpDir, 0o755); err != nil {
		return err
	}
	part := filepath.Join(s.tmpDir, "briefing.mp3.part")
	size, err := copyFile(mp3, part)
	if err != nil {
		return err
	}
	if err := config.RenameReplace(part, s.abs(dest)); err != nil {
		os.Remove(part)
		return err
	}
	st := &device.BriefingState{Path: dest, Size: size, Covers: covers, Made: s.Now().UTC(), Sum: sum,
		Engine: ep.Engine, Voice: ep.Voice}
	if old != nil {
		st.Cover = old.Cover
	}

	// the sidecars: the same names as the audio's, as an episode's
	text := podcast.EpisodeText(&podcast.Episode{Title: BriefingShow, Published: f.Covers, Duration: ep.Duration, Notes: sc.Notes})
	if p := NotesPath(dest); p != "" && text != "" {
		if err := config.WriteAtomic(s.abs(p), []byte(text), 0o644); err != nil {
			s.Log.Warn("briefing: the show notes weren't written", "path", p, "err", err)
		} else {
			st.Notes = p
		}
	}
	if p := ChaptersPath(dest); p != "" && len(ep.Chapters) > 1 {
		if err := config.WriteAtomic(s.abs(p), []byte(podcast.ChaptersText(ep.Chapters)), 0o644); err != nil {
			s.Log.Warn("briefing: the chapters weren't written", "path", p, "err", err)
		} else {
			st.Chapters = p
		}
	}
	st.Cover = s.briefingCover(st.Cover)

	s.mu.Lock()
	s.State.Briefing = st
	s.mu.Unlock()
	if old != nil { // the one before, but not what this one just wrote
		for _, p := range []string{old.Path, old.Notes, old.Chapters} {
			if p != "" && p != st.Path && p != st.Notes && p != st.Chapters {
				os.Remove(s.abs(p))
			}
		}
	}
	s.Log.Info("briefing: on the card", "path", dest, "duration", ep.Duration.Round(1e9).String(),
		"chapters", len(ep.Chapters), "engine", ep.Engine, "voice", ep.Voice, "bytes", size)
	return nil
}

// briefingCover writes the show's cover.jpg if it isn't there, and is its
// path ("" if it couldn't be). A cover.jpg Quaver didn't write, or a
// subscribed show's in the same folder, is left as it is.
func (s *Session) briefingCover(had string) string {
	p := path.Join(briefingDir, "cover.jpg")
	if had == p && exists(s.abs(p)) {
		return p
	}
	if _, theirs := s.State.PodcastArt[briefingDir]; theirs || had != p && exists(s.abs(p)) {
		return ""
	}
	b := voice.Cover()
	if s.Dev != nil && s.Dev.ArtSize > 0 && s.Dev.ArtSize < voice.CoverSize {
		if r, err := art.Baseline(bytes.NewReader(b), s.Dev.ArtSize); err == nil {
			b = r
		}
	}
	if err := config.WriteAtomic(s.abs(p), b, 0o644); err != nil {
		s.Log.Warn("briefing: the cover wasn't written", "path", p, "err", err)
		return ""
	}
	return p
}

// briefingSum is a checksum of what's said and how.
func briefingSum(ch voice.Choice, sections []voice.Section, notes string) string {
	var b strings.Builder
	b.WriteString(ch.Engine.Name() + "\x00" + ch.Voice + "\x00" + strconv.FormatFloat(ch.Rate, 'f', 3, 64) + "\x00")
	for _, sec := range sections {
		b.WriteString(sec.Title + "\x00" + sec.Text + "\x00")
	}
	b.WriteString(notes)
	return textSum(b.String())
}
