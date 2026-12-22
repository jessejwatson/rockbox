// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
//	/Podcasts/Daily Briefing/<YYYY-MM-DD> Daily Briefing.stories.json  the chapters that are news stories (BSA-T03)
//
// It's recorded in state.json (State.Briefing), and only those files are
// ever changed: a new briefing replaces the one before (one on the card).
// A new day's file has a new name, so the player shows it as New, and
// podcasts.state keeps its position like any episode's. One is made for each
// day (DB-T17, briefingonce.go). Made again for the same day, it replaces
// that day's file, unless what's said and the voice are the same (then it
// isn't spoken again, unless the user asked for a new one). Any failure is a warning: the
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

func init() {
	briefing.Prepare = PrepareBriefing
	briefing.Deliver = DeliverBriefing
}

// briefingEngines are the speech engines PrepareBriefing may use.
var briefingEngines = func() []voice.Engine { return voice.Engines(voice.TTSDir()) }

// MakeBriefing makes a briefing now and puts it on the card at mount,
// outside a sync (the sync itself uses makeBriefing): the card is locked
// as a sync locks it, and its state.json is read and saved. deps gives the
// log, the time, progress and the voices; env the sources' environment
// (nil for the defaults; there's nothing new on the card). force makes a
// new one even if the day's is there, in its place; without it that's
// briefing.ErrMade, and one prepared ahead of time is put on the card, as
// at a sync (DB-T17). The error is the briefing's, or why the card can't
// take it.
func MakeBriefing(ctx context.Context, mount string, cfg *briefing.Config, deps Deps, env *briefing.Env, force bool) error {
	if cfg == nil {
		return errors.New("no briefing config")
	}
	return onCard(mount, deps, func(s *Session) error {
		s.briefingForce = force
		day := s.briefingToday(cfg)
		if day.ready != "" && s.deliverReady(ctx, cfg, day.ready) {
			return nil
		}
		if day.made {
			return fmt.Errorf("%w for %s", briefing.ErrMade, day.covers.Format("Mon 2 Jan"))
		}
		if env == nil {
			env = &briefing.Env{}
		}
		env.Log = s.Log
		env.Produce = func(ctx context.Context, f briefing.Facts, sc briefing.Script) error {
			return s.produceBriefing(ctx, f, sc, cfg)
		}
		env.AfterWrite = s.afterWrite(cfg) // DB-T05: what plays after it
		env.Stage = s.briefStage           // DB-T15
		return briefing.Run(ctx, cfg, env, mount, s.Now())
	})
}

// prepareNow is when PrepareBriefing makes one (tests set it).
var prepareNow = time.Now

// PrepareBriefing is briefing.Prepare: the script spoken into dir, off
// the card (DB-T07's schedule makes it ahead of time).
func PrepareBriefing(ctx context.Context, f briefing.Facts, sc briefing.Script, cfg *briefing.Config, dir string, log *slog.Logger) error {
	if cfg == nil {
		return errors.New("no briefing config")
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	p, err := planBriefing(briefingEngines(), f, sc, cfg, log)
	if err != nil {
		return err
	}
	_, err = p.prepare(ctx, dir, prepareNow(), nil)
	if err == nil {
		log.Info("briefing: prepared", "dir", dir, "covers", p.covers, "engine", p.ch.Engine.Name(), "voice", p.ch.Voice)
	}
	return err
}

// DeliverBriefing is briefing.Deliver: the briefing prepared in dir put on
// the card at mount, which it locks (device.ErrLocked if a sync is
// running). What was said and how is in dir; cfg chooses what plays
// after it (DB-T05), picked now that the card's contents are known.
func DeliverBriefing(ctx context.Context, mount, dir string, cfg *briefing.Config, log *slog.Logger) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return onCard(mount, Deps{Log: log}, func(s *Session) error {
		if rec, err := briefing.ReadPrepared(dir); err == nil && cfg != nil && cfg.Once() && s.briefingOnCard(rec.Covers) &&
			!s.briefingSame(s.State.Briefing.Path, rec.Sum) { // DB-T17
			loc, err := cfg.Location()
			if err != nil {
				return err
			}
			if day, err := time.ParseInLocation("2006-01-02", rec.Covers, loc); err != nil || !s.morningRun(dir, day) {
				return briefing.ErrMade
			}
		}
		if err := s.deliverBriefing(dir); err != nil {
			return err
		}
		if cfg != nil {
			s.afterDelivered(ctx, cfg) // DB-T05
		}
		return nil
	})
}

// onCard runs do with a session on the card at mount outside a sync: the
// card locked as a sync locks it, its state.json read, and saved after
// (whatever do returns).
func onCard(mount string, deps Deps, do func(*Session) error) error {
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
	err = do(s)
	if serr := s.State.Save(mount); serr != nil && err == nil {
		err = serr
	}
	return err
}

// produceBriefing speaks the script and puts the episode on the card
// (briefing.Env.Produce): prepared in a work folder, then delivered.
func (s *Session) produceBriefing(ctx context.Context, f briefing.Facts, sc briefing.Script, cfg *briefing.Config) error {
	p, err := planBriefing(s.voices(), f, sc, cfg, s.Log)
	if err != nil {
		return err
	}
	dest := s.briefingDest(p.covers)
	if s.briefingSame(dest, p.sum) {
		s.Log.Info("briefing: the same as the one on the card; not spoken again", "path", dest)
		s.mu.Lock()
		s.State.Briefing.After = s.afterSum
		s.mu.Unlock()
		return nil
	}
	if err := s.briefingFree(dest); err != nil {
		return err
	}
	work, err := voice.WorkDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	dir := filepath.Join(work, "prepared")
	if _, err := p.prepare(ctx, dir, s.Now(), func(done, total int) {
		if done >= total { // all spoken: the MP3 is made next (voice.Render)
			s.briefStage(BriefStageEncode, 0, 0)
			return
		}
		s.briefStage(BriefStageVoice, done, total)
	}); err != nil {
		return err
	}
	s.briefStage(BriefStageCopy, 0, 0) // DB-T15
	return s.deliverBriefing(dir)
}

// briefingPlan is what a briefing will say, and how.
type briefingPlan struct {
	log      *slog.Logger
	ch       voice.Choice
	sections []voice.Section
	ids      []string // the sections' script ids
	f        briefing.Facts
	notes    string
	covers   string // YYYY-MM-DD
	sum      string
}

func planBriefing(engines []voice.Engine, f briefing.Facts, sc briefing.Script, cfg *briefing.Config, log *slog.Logger) (*briefingPlan, error) {
	vc, err := voice.ConfigOf(cfg.Voice)
	if err != nil {
		log.Warn("briefing: the voice settings can't be read; the default voice speaks", "err", err)
	}
	ch, err := voice.Choose(engines, vc)
	if err != nil {
		return nil, fmt.Errorf("no voice to speak it: %w", err)
	}
	if ch.Warning != "" {
		log.Warn("briefing: "+ch.Warning, "configured", vc.EngineName())
	}
	sections, ids := voice.SectionsWithIDs(sc)
	p := &briefingPlan{log: log, ch: ch, sections: sections, ids: ids, f: f, notes: sc.Notes, covers: f.Covers.Format("2006-01-02")}
	from := make([]int, len(sections))
	for i := range from {
		from[i] = i
	}
	sum := sc.Notes
	if st := p.stories(from); len(st) > 0 { // what they're about too (a briefing without stories keeps its sum)
		b, _ := json.Marshal(st)
		sum += "\x00" + string(b)
	}
	p.sum = briefingSum(ch, sections, sum)
	return p, nil
}

// BriefingStory is one news story's chapter, in the episode's stories
// sidecar (BSA-T03): what was said in it, for news learning to read with
// the player's log (a skip of chapter N is a skip of that story).
type BriefingStory struct {
	Chapter    int      `json:"chapter"`              // its index in the .chapters file, from 0
	Section    string   `json:"section"`              // the briefing section's id ("news-2")
	Feed       string   `json:"feed"`                 // the feed's URL
	Source     string   `json:"source,omitempty"`     // the feed's title
	Title      string   `json:"title"`                // the headline, whole
	URL        string   `json:"url,omitempty"`        // the article
	Categories []string `json:"categories,omitempty"` // the item's RSS <category> values
	Published  string   `json:"published,omitempty"`  // RFC 3339, if the feed says
}

// stories are the chapters that are news stories; from is each chapter's
// index in p.sections (voice.Episode.ChapterSections).
func (p *briefingPlan) stories(from []int) []BriefingStory {
	var out []BriefingStory
	for ch, i := range from {
		if i < 0 || i >= len(p.ids) {
			continue
		}
		sec, it, ok := p.f.Story(p.ids[i])
		if !ok {
			continue
		}
		out = append(out, BriefingStory{Chapter: ch, Section: sec.ID, Feed: sec.Feed, Source: it.Fields["source"],
			Title: or(it.Fields["title"], it.Text), URL: it.URL, Categories: it.Categories, Published: it.Fields["published"]})
	}
	return out
}

// StoriesPath is the stories sidecar of the briefing episode at p: its
// name with .stories.json for the audio extension ("" if too long).
func StoriesPath(p string) string {
	n := strings.TrimSuffix(p, path.Ext(p)) + ".stories.json"
	if len(n) > MaxPath {
		return ""
	}
	return n
}

// The files of a prepared dir, besides briefing.PreparedFile.
const (
	preparedAudio    = "briefing.mp3"
	preparedChapters = "briefing.chapters"
	preparedNotes    = "briefing.txt"
	preparedStories  = "briefing.stories.json"
)

// prepare speaks the plan into dir (briefing.Prepare's files), its
// record written last.
func (p *briefingPlan) prepare(ctx context.Context, dir string, now time.Time, progress func(done, total int)) (*briefing.Prepared, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// not ready until it's all there again
	for _, n := range []string{briefing.PreparedFile, preparedChapters, preparedNotes, preparedStories} {
		if err := os.Remove(filepath.Join(dir, n)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	work, err := voice.WorkDir()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	tags := voice.Tags{Title: BriefingShow + " " + p.covers, Artist: "Quaver", Album: BriefingShow, Date: p.covers, Genre: "Podcast"}
	ep, err := voice.Render(ctx, p.ch, p.sections, tags, work, filepath.Join(dir, preparedAudio), progress)
	if err != nil {
		return nil, err
	}
	if ep.Warning != "" && p.log != nil {
		p.log.Warn("briefing: " + ep.Warning)
	}
	text := podcast.EpisodeText(&podcast.Episode{Title: BriefingShow, Published: p.f.Covers, Duration: ep.Duration, Notes: p.notes})
	if text != "" {
		if err := config.WriteAtomic(filepath.Join(dir, preparedNotes), []byte(text), 0o644); err != nil {
			return nil, err
		}
	}
	if len(ep.Chapters) > 1 {
		if err := config.WriteAtomic(filepath.Join(dir, preparedChapters), []byte(podcast.ChaptersText(ep.Chapters)), 0o644); err != nil {
			return nil, err
		}
	}
	if st := p.stories(ep.ChapterSections); len(st) > 0 {
		b, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := config.WriteAtomic(filepath.Join(dir, preparedStories), append(b, '\n'), 0o644); err != nil {
			return nil, err
		}
	}
	rec := &briefing.Prepared{Covers: p.covers, Made: now.UTC(), Sum: p.sum, Engine: ep.Engine, Voice: ep.Voice,
		DurationMS: ep.Duration.Milliseconds()}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := config.WriteAtomic(filepath.Join(dir, briefing.PreparedFile), append(b, '\n'), 0o644); err != nil {
		return nil, err
	}
	return rec, nil
}

// briefingSame: the briefing at dest with sum is the one on the card, whole.
func (s *Session) briefingSame(dest, sum string) bool {
	old := s.State.Briefing
	return old != nil && old.Path == dest && old.Sum == sum && s.briefingOnCard(old.Covers)
}

// briefingFree: dest is Quaver's to write (not a file it didn't write).
func (s *Session) briefingFree(dest string) error {
	if old := s.State.Briefing; (old == nil || old.Path != dest) && exists(s.abs(dest)) {
		return fmt.Errorf("a file Quaver didn't write is at %s; left as it is", dest)
	}
	return nil
}

// deliverBriefing puts the briefing prepared in dir on the card and
// records it in the session's state: the audio renamed into place from
// this session's tmp folder, the sidecars by the audio's name (as an
// episode's), the show's cover, and the one before removed.
func (s *Session) deliverBriefing(dir string) error {
	rec, err := briefing.ReadPrepared(dir)
	if err != nil {
		return fmt.Errorf("no briefing prepared in %s: %w", dir, err)
	}
	dest := s.briefingDest(rec.Covers)
	if s.briefingSame(dest, rec.Sum) {
		s.Log.Info("briefing: the same as the one on the card; not copied again", "path", dest)
		return nil
	}
	if err := s.briefingFree(dest); err != nil {
		return err
	}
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
	size, err := copyFile(filepath.Join(dir, preparedAudio), part)
	if err != nil {
		return err
	}
	if err := config.RenameReplace(part, s.abs(dest)); err != nil {
		os.Remove(part)
		return err
	}
	old := s.State.Briefing
	st := &device.BriefingState{Path: dest, Size: size, Covers: rec.Covers, Made: rec.Made, Sum: rec.Sum,
		Engine: rec.Engine, Voice: rec.Voice, After: s.afterSum}
	if old != nil {
		st.Cover = old.Cover
	}
	stories := "" // not in state.json: by the audio's name, like the others (StoriesPath)
	for _, sc := range []struct {
		from, to, what string
		into           *string
	}{
		{preparedNotes, NotesPath(dest), "the show notes", &st.Notes},
		{preparedChapters, ChaptersPath(dest), "the chapters", &st.Chapters},
		{preparedStories, StoriesPath(dest), "the stories", &stories},
	} {
		b, err := os.ReadFile(filepath.Join(dir, sc.from))
		if errors.Is(err, fs.ErrNotExist) || sc.to == "" {
			continue
		}
		if err == nil {
			err = config.WriteAtomic(s.abs(sc.to), b, 0o644)
		}
		if err != nil {
			s.Log.Warn("briefing: "+sc.what+" weren't written", "path", sc.to, "err", err)
			continue
		}
		*sc.into = sc.to
	}
	st.Cover = s.briefingCover(st.Cover)

	s.mu.Lock()
	s.State.Briefing = st
	s.mu.Unlock()
	if old != nil { // the one before, but not what this one just wrote
		for _, p := range []string{old.Path, old.Notes, old.Chapters, StoriesPath(old.Path)} {
			if p != "" && p != st.Path && p != st.Notes && p != st.Chapters && p != stories {
				os.Remove(s.abs(p))
			}
		}
	}
	if p := StoriesPath(dest); stories == "" && p != "" && old != nil && old.Path == dest { // made again without stories: not the last one's
		if err := os.Remove(s.abs(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.Log.Warn("briefing: an old stories sidecar wasn't removed", "path", p, "err", err)
		}
	}
	s.Log.Info("briefing: on the card", "path", dest, "duration", (time.Duration(rec.DurationMS) * time.Millisecond).Round(time.Second).String(),
		"engine", rec.Engine, "voice", rec.Voice, "bytes", size)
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
