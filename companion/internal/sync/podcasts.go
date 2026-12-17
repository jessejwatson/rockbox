// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"quaver/internal/art"
	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/podcast"
	"quaver/internal/subsonic"
)

// Podcasts (B1-T40): the shows this computer subscribes to come after the
// server's music. Each card takes the newest Keep episodes of the shows it
// wants (device.yaml podcasts), in /Podcasts/<Show>/<YYYY-MM-DD> <Title>.<ext>
// with the show's cover.jpg. Quaver changes only the files it put there
// (state.json "podcasts"). The player's /.quaver/podcasts.state says which
// were played: with remove_played on, they're removed at the next sync.
// The companion only reads that file; the player is its one writer.

// PodcastDir is the card's podcast folder.
const PodcastDir = "Podcasts"

// podPrefix marks an episode's id in a plan's items and removals.
const podPrefix = "pod:"

// CacheTip is what a sync that downloaded episodes from their hosts says
// (the CLI and the terminal UI show it; never a notification).
const CacheTip = "Tip: `quaver config set podcasts.cache true` downloads new episodes in the background so syncs are faster"

// PodcastDeps is what a session needs for podcasts. A nil Deps.Podcasts
// leaves the card's episodes as they are.
type PodcastDeps struct {
	// Subscriptions are the shows subscribed to, read at each plan.
	Subscriptions func() ([]config.Subscription, error)
	// From says where the subscriptions come from, for the log (B1-T45):
	// config.yaml's path.
	From string
	HTTP *http.Client
	// Cache is the computer's episode cache (B1-T42), read at each plan;
	// nil, or a nil cache: podcasts.cache is off.
	Cache func() *podcast.Cache
	// Source gets the episodes; nil copies them from the cache when it's
	// on and has them, else downloads them from their hosts (HostSource).
	Source EpisodeSource
}

// EpisodeSource gets an episode's audio for a sync.
type EpisodeSource interface {
	// Fetch writes the episode to dst (a temporary file that the sync
	// renames into place). fromHost says it was downloaded from the
	// episode's host just now, which is when the sync shows CacheTip. A
	// failure on the host's side is a *podcast.HostError.
	Fetch(ctx context.Context, ep EpisodeRef, dst string) (n int64, fromHost bool, err error)
}

// HostSource downloads each episode from its host.
type HostSource struct{ HTTP *http.Client }

// Fetch downloads the episode's enclosure to dst.
func (h HostSource) Fetch(ctx context.Context, ep EpisodeRef, dst string) (int64, bool, error) {
	n, err := podcast.DownloadTo(ctx, h.HTTP, ep.Episode.URL, dst)
	return n, err == nil, err
}

// CacheSource copies episodes from the computer's cache (B1-T42), and
// downloads the ones it hasn't got from their hosts.
type CacheSource struct {
	Cache *podcast.Cache
	HTTP  *http.Client
}

// Fetch copies the episode from the cache. B1-T46: one the agent is
// downloading just now is waited for, and one not cached is downloaded
// into the cache first, so the agent and a sync never fetch the same
// episode at once. A cache that fails on this computer's side (its disk),
// or an agent download that has stalled (podcast.ErrCacheStalled), falls
// back to downloading straight to the card.
func (c CacheSource) Fetch(ctx context.Context, ep EpisodeRef, dst string) (int64, bool, error) {
	src, release, downloaded, err := c.Cache.Fetch(ctx, c.HTTP, ep.FeedURL, ep.Episode)
	if err == nil {
		n, err := copyFile(src, dst)
		release()
		if err == nil || ctx.Err() != nil {
			return n, downloaded, err
		}
		return 0, false, err // writing the card: not the host's problem
	}
	var he *podcast.HostError
	if ctx.Err() != nil || errors.As(err, &he) {
		return 0, false, err
	}
	return HostSource{HTTP: c.HTTP}.Fetch(ctx, ep, dst)
}

func copyFile(src, dst string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
	}
	return n, err
}

// PodcastsFromConfig reads the subscriptions and podcasts.cache from cfg at
// each plan (the terminal UI's own config, which it edits).
func PodcastsFromConfig(cfg *config.Config) *PodcastDeps {
	return &PodcastDeps{
		From: config.Path() + " (as this quaver loaded it)",
		Subscriptions: func() ([]config.Subscription, error) {
			return append([]config.Subscription(nil), cfg.Podcasts.Subscriptions...), nil
		},
		Cache: func() *podcast.Cache {
			if cfg.Podcasts.Cache {
				return podcast.OpenCache()
			}
			return nil
		},
	}
}

// PodcastsFromDisk loads config.yaml at each plan (the agent, which runs
// for days while quaver podcast add and quaver config change the file).
func PodcastsFromDisk() *PodcastDeps {
	return &PodcastDeps{
		From: config.Path(),
		Subscriptions: func() ([]config.Subscription, error) {
			cfg, err := config.Load()
			if err != nil {
				return nil, err
			}
			return cfg.Podcasts.Subscriptions, nil
		},
		Cache: func() *podcast.Cache {
			if cfg, err := config.Load(); err == nil && cfg.Podcasts.Cache {
				return podcast.OpenCache()
			}
			return nil
		},
	}
}

func (s *Session) episodeSource() EpisodeSource {
	switch {
	case s.Podcasts.Source != nil:
		return s.Podcasts.Source
	case s.podCache != nil:
		return CacheSource{Cache: s.podCache, HTTP: s.Podcasts.HTTP}
	}
	return HostSource{HTTP: s.Podcasts.HTTP}
}

// EpisodeRef is a wanted episode: the Item's podcast half.
type EpisodeRef struct {
	Key     string
	FeedURL string
	Show    string
	Episode podcast.Episode
}

// isEpisode reports whether a plan id is an episode's.
func isEpisode(id string) bool { return strings.HasPrefix(id, podPrefix) }

// RemovePath is the card path of a plan's removal (a song or an episode).
func (s *Session) RemovePath(id string) string {
	if isEpisode(id) {
		return s.State.Podcasts[strings.TrimPrefix(id, podPrefix)].Path
	}
	return s.State.Songs[id].Path
}

// episodeDate is the file name's date: the day the feed says, or 0000-00-00.
func episodeDate(t time.Time) string {
	if t.IsZero() {
		return "0000-00-00"
	}
	return t.Format("2006-01-02")
}

// EpisodePath is Podcasts/<show dir>/<YYYY-MM-DD> <Title>.<ext>, within MaxPath bytes.
func EpisodePath(showDir string, e podcast.Episode) string {
	// B1-T46: one space where CleanPart dropped a character between two
	// ("Science | Dr." gave "Science  Dr."). Episodes already on the card
	// keep their names (their path is in the state).
	name := strings.Join(strings.Fields(CleanPart(episodeDate(e.Published)+" "+or(e.Title, "Episode"))), " ")
	ext := "." + e.Ext()
	// B1-T49: in bytes, as the player counts (see MaxPath)
	if over := len(path.Join(PodcastDir, showDir, name)+ext) - MaxPath; over > 0 {
		name = strings.TrimRight(truncBytes(name, max(len(name)-over, len(truncRunes(name, 12)))), ". ")
	}
	return path.Join(PodcastDir, showDir, name) + ext
}

// showDir is the show's folder name: the one its episodes are already in,
// else its title.
func (s *Session) showDir(feedURL, title string) string {
	for _, st := range s.State.Podcasts {
		if config.SameFeed(st.FeedURL, feedURL) {
			return path.Base(path.Dir(st.Path))
		}
	}
	return CleanPart(title)
}

// fetchFeed reads a feed (the HTTP client of the session's podcast deps).
func (s *Session) fetchFeed(ctx context.Context, feedURL string) (*podcast.Feed, error) {
	return podcast.Fetch(ctx, s.Podcasts.HTTP, feedURL)
}

// showName is a subscription for people: its title, else its feed.
func showName(sub config.Subscription) string {
	return config.HideLogins(or(sub.Title, sub.FeedURL)) // a show without a title has its feed's address as one
}

// hideLogins takes the logins of paid feeds out of what's written to the
// card (SET-T01: they go in its vault), an older quaver's included.
func (s *Session) hideLogins() {
	for k, st := range s.State.Podcasts {
		if u := config.HideLogin(st.FeedURL); u != st.FeedURL {
			st.FeedURL = u
			s.State.Podcasts[k] = st
		}
	}
	if err := config.HideDeviceLogins(s.Mount); err != nil {
		s.Log.Warn("device.yaml: couldn't take a feed's login out of it", "err", err)
	}
}

// planPodcasts collects the wanted episodes into p.Episodes. A feed that
// fails is a warning: its show is skipped (its episodes on the card stay).
func (s *Session) planPodcasts(ctx context.Context, p *Plan) error {
	p.Episodes, p.EpisodesKept, p.ShowArt, p.ShowText = map[string]*Item{}, map[string]bool{}, map[string]string{}, map[string]string{}
	marks, err := podcast.ReadState(s.Mount)
	if err != nil {
		s.Log.Warn("podcasts: can't read the player's state; nothing counts as played", "err", err)
		marks = &podcast.State{}
	}
	s.podMarks = marks
	pc := s.Dev.Podcasts
	var subs []config.Subscription
	if s.Podcasts != nil && s.Podcasts.Subscriptions != nil {
		subs, err = s.Podcasts.Subscriptions()
	}
	if s.Podcasts != nil && s.Podcasts.Cache != nil && err == nil {
		s.podCache = s.Podcasts.Cache()
	}
	if s.Podcasts == nil || s.Podcasts.Subscriptions == nil || err != nil {
		if err != nil { // without the subscriptions, nothing is removed
			s.Log.Warn("podcasts: can't read the subscriptions; the card's episodes stay", "err", err)
			p.PodcastNote = "couldn't read the subscriptions (" + err.Error() + "); the card's episodes stay"
		} else {
			s.Log.Info("podcasts: not part of this sync (no podcast settings passed to it); the card's episodes stay")
		}
		for key := range s.State.Podcasts {
			p.EpisodesKept[key] = true
		}
		return nil
	}
	n := podCounts{subs: len(subs)}
	defer func() { s.podcastsPlanned(p, pc, n) }()
	if !pc.Enabled {
		return nil // podcasts off for this card: its episodes are removed
	}
	played := func(st device.EpisodeState) bool { return marks.Played("/" + st.Path) }
	used := map[string]bool{}
	for _, st := range s.State.Podcasts {
		used[strings.ToLower(st.Path)] = true
	}
	for i, sub := range subs {
		if !pc.Wants(sub.FeedURL) {
			continue
		}
		n.wanted++
		s.Progress(Event{Phase: "podcasts", File: showName(sub), Done: i, Total: len(subs)})
		f, err := s.fetchFeed(ctx, sub.FeedURL)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.feedFailed(sub, err)
			n.failed++
			for key, st := range s.State.Podcasts {
				if config.SameFeed(st.FeedURL, sub.FeedURL) && !(pc.RemovePlayed && played(st)) {
					p.EpisodesKept[key] = true
				}
			}
			continue
		}
		if s.podCache != nil && !s.DryRun { // the cache's view of the feed, for its trim
			if err := s.podCache.NoteFeed(sub.FeedURL, f); err != nil {
				s.Log.Warn("podcast cache", "err", err)
			}
		}
		n.read++
		n.audio += len(f.Episodes)
		if len(f.Episodes) == 0 {
			s.Log.Warn("podcasts: the feed lists no episodes with audio", "show", or(f.Title, sub.Title), "feed", sub.FeedURL)
		}
		show := config.HideLogins(or(f.Title, sub.Title))
		s.feedWarned(sub, show, f)
		dir := s.showDir(sub.FeedURL, show)
		if f.Image != "" {
			p.ShowArt[path.Join(PodcastDir, dir)] = f.Image
		}
		ft := *f
		ft.Title = show
		p.ShowText[path.Join(PodcastDir, dir)] = podcast.ShowText(&ft)
		for _, e := range f.Newest(pc.Keep) {
			key := podcast.Key(sub.FeedURL, e.GUID)
			old, had := s.State.Podcasts[key]
			if !had && s.rebuild { // B1-T71: already on the card?
				probe := &Item{Path: EpisodePath(dir, e), Episode: &EpisodeRef{Key: key, FeedURL: sub.FeedURL, Show: show, Episode: e}}
				if s.adoptEpisode(probe, marks) {
					old, had = s.State.Podcasts[key], true
					used[strings.ToLower(old.Path)] = true
				}
			}
			if pc.RemovePlayed && (had && played(old) || !had && !s.State.PodcastsPlayed[key].IsZero()) {
				n.played++
				continue // finished on the player: removed, and not downloaded again
			}
			it := &Item{Song: subsonic.Song{ID: podPrefix + key, Title: e.Title, Artist: show}, Source: "podcast",
				Ext: e.Ext(), Profile: "podcast", EstSize: e.EstSize(),
				Episode: &EpisodeRef{Key: key, FeedURL: sub.FeedURL, Show: show, Episode: e}}
			if had {
				it.Path = old.Path
			} else {
				it.Path = EpisodePath(dir, e)
				// a file Quaver didn't put there (another episode's, or
				// the user's) is never replaced. One the size the feed
				// gives is this episode, from a sync that stopped
				// before it was recorded: fetchEpisode adopts it.
				if used[strings.ToLower(it.Path)] || s.foreign(it.Path, e.Length) {
					it.Path = withSuffix(it.Path, key[:6])
				}
				used[strings.ToLower(it.Path)] = true
			}
			p.Episodes[key] = it
		}
	}
	return nil
}

// foreign reports whether a file not recorded as Quaver's is at the card
// path p, unless it's size bytes (size > 0): a download a stopped sync
// renamed into place but didn't record.
func (s *Session) foreign(p string, size int64) bool {
	fi, err := os.Stat(s.abs(p))
	if err != nil {
		return false
	}
	return size <= 0 || fi.Size() != size
}

// podCounts is what the podcast plan saw, for its log line and for why it
// planned no episodes (B1-T45).
type podCounts struct{ subs, wanted, read, failed, audio, played int }

// podcastsPlanned logs what the podcast plan did, and with subscriptions
// but no episodes, says why in p.PodcastNote (the plan summary and the
// sync result show it).
func (s *Session) podcastsPlanned(p *Plan, pc config.DevicePodcasts, n podCounts) {
	var why string
	switch {
	case len(p.Episodes) > 0 || n.subs == 0:
	case !pc.Enabled:
		why = "podcasts are off for this card (podcasts.enabled in its device.yaml, or Device settings)"
	case n.wanted == 0:
		why = fmt.Sprintf("the card takes only chosen shows, and none of your %d subscriptions is chosen (Device settings, or podcasts.selected in its device.yaml)", n.subs)
	case n.read == 0:
		why = "none of the feeds could be read (see the warnings)"
	case n.audio == 0:
		why = "the feeds list no episodes with audio"
	case n.played > 0:
		why = "you've finished the newest episodes on the player (remove_played)"
	default:
		why = "no episode was planned"
	}
	p.PodcastNote = why
	if n.subs == 0 {
		s.Log.Info("podcasts: no subscriptions", "config", s.Podcasts.From, "card_episodes", len(s.State.Podcasts))
		return
	}
	s.Log.Info("podcasts planned", "config", s.Podcasts.From, "subscriptions", n.subs, "enabled", pc.Enabled, "shows", pc.Shows,
		"selected", len(pc.Selected), "keep", pc.Keep, "remove_played", pc.RemovePlayed, "taken", n.wanted, "feeds_read", n.read,
		"feeds_failed", n.failed, "feed_episodes", n.audio, "played_skipped", n.played, "episodes", len(p.Episodes), "why_none", why)
}

// feedWarned logs the problems a feed's parse got past (a feed that breaks
// off, items that couldn't be read, shared guids), and records them as one
// warning for the show (B1-T49).
func (s *Session) feedWarned(sub config.Subscription, show string, f *podcast.Feed) {
	if len(f.Warnings) == 0 {
		return
	}
	for _, w := range f.Warnings {
		s.Log.Warn("podcasts: feed read with a problem", "show", show, "feed", sub.FeedURL, "warning", w)
	}
	what := "a problem"
	if len(f.Warnings) > 1 {
		what = "problems"
	}
	w := &Problem{Cause: CauseFeed, Message: "Quaver read " + show + "'s feed, past " + what + ": " + strings.Join(f.Warnings, "; "),
		Detail: config.HideLogin(sub.FeedURL),
		Next: "The episodes it could read are synced; the next sync reads the feed again. It's on the podcast host's side, " +
			"but if the show's own app lists episodes Quaver doesn't, please report it, with the log.",
		key: "feedwarn|" + sub.FeedURL}
	for _, x := range s.Result.Warnings { // a plan redone after a pause
		if x.key == w.key {
			return
		}
	}
	s.Result.Warnings = append(s.Result.Warnings, w)
}

// feedFailed records a feed that failed as a warning (the show is skipped).
func (s *Session) feedFailed(sub config.Subscription, err error) {
	pr := podcastProblem(err, showName(sub))
	if !errors.As(err, new(*podcast.NoEpisodesError)) { // that one names the show already
		pr.Message = "couldn't read the feed of " + showName(sub) + ": " + pr.Message
	}
	pr.Next = "The show is skipped this time and its episodes on the card stay. " + pr.Next
	s.Log.Warn(string(pr.Cause)+" problem: podcast feed failed", "show", sub.Title, "feed", sub.FeedURL, "err", err)
	s.Result.Warnings = append(s.Result.Warnings, pr)
}

// diffPodcasts adds the episodes to fetch and the ones to remove to p.
func (s *Session) diffPodcasts(p *Plan) {
	keys := make([]string, 0, len(p.Episodes))
	for k := range p.Episodes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	p.EpisodesAdd, p.EpisodesRemove = 0, 0
	for _, k := range keys {
		it := p.Episodes[k]
		old, had := s.State.Podcasts[k]
		switch {
		case !had:
			it.Reason = "new episode"
		case !exists(s.abs(old.Path)):
			it.Reason = ReasonMissing
		default:
			continue
		}
		p.Reasons[it.Reason]++
		p.Add = append(p.Add, it)
		p.AddBytes += it.EstSize
		p.EpisodesAdd++
	}
	var gone []string
	for k, old := range s.State.Podcasts {
		if _, ok := p.Episodes[k]; !ok && !p.EpisodesKept[k] {
			gone = append(gone, podPrefix+k)
			p.RemoveBytes += old.Size
		}
	}
	sort.Strings(gone)
	p.Remove = append(p.Remove, gone...)
	p.EpisodesRemove = len(gone)
}

// fetchEpisode gets an episode from the source (downloads it from its host
// by default), then renames it into place and records it.
func (s *Session) fetchEpisode(ctx context.Context, it *Item) (int64, error) {
	ref := it.Episode
	final := s.abs(it.Path)
	s.mu.Lock()
	_, had := s.State.Podcasts[ref.Key]
	s.mu.Unlock()
	// resume: a previous run renamed the file but didn't record it
	if !had && ref.Episode.Length > 0 {
		if fi, err := os.Stat(final); err == nil && fi.Size() == ref.Episode.Length {
			s.recordEpisode(it, fi.Size())
			return 0, nil
		}
	}
	tmp := filepath.Join(s.tmpDir, CleanPart(ref.Key)+".part")
	n, fromHost, err := s.episodeSource().Fetch(ctx, *ref, tmp)
	if err != nil {
		os.Remove(tmp)
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, &EpisodeError{Show: ref.Show, Err: err}
	}
	if fromHost {
		s.mu.Lock()
		s.podDownloaded++
		s.mu.Unlock()
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if err := config.RenameReplace(tmp, final); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if !ref.Episode.Published.IsZero() {
		_ = os.Chtimes(final, ref.Episode.Published, ref.Episode.Published)
	}
	s.recordEpisode(it, n)
	return n, nil
}

// recordEpisode records an episode now on the card as Quaver's.
func (s *Session) recordEpisode(it *Item, size int64) {
	ref := it.Episode
	s.mu.Lock()
	defer s.mu.Unlock()
	old, had := s.State.Podcasts[ref.Key]
	if had && old.Path != it.Path {
		os.Remove(s.abs(old.Path))
		for _, p := range []string{old.Notes, old.Chapters} {
			if p != "" {
				os.Remove(s.abs(p))
			}
		}
		old.Notes, old.NotesSum, old.Chapters, old.ChaptersSum = "", "", "", ""
	}
	// the sidecars stay recorded; the chapters' sources are read again
	// (a re-download, after ad insertion, can move them: B1-T61)
	s.State.Podcasts[ref.Key] = device.EpisodeState{Path: it.Path, Size: size, Show: ref.Show, FeedURL: config.HideLogin(ref.FeedURL),
		GUID: ref.Episode.GUID, Title: ref.Episode.Title, Published: ref.Episode.Published,
		Notes: old.Notes, NotesSum: old.NotesSum, Chapters: old.Chapters, ChaptersSum: old.ChaptersSum}
	s.Result.Episodes++
}

// EpisodeError is an episode download that failed on its host's side.
type EpisodeError struct {
	Show string
	Err  error
}

func (e *EpisodeError) Error() string { return e.Show + ": " + e.Err.Error() }
func (e *EpisodeError) Unwrap() error { return e.Err }

// removeEpisode deletes an episode Quaver put on the card (call with the
// plan's removal). Played ones are remembered, so they aren't fetched again.
func (s *Session) removeEpisode(key string) {
	st, ok := s.State.Podcasts[key]
	if !ok {
		return
	}
	for _, p := range []string{st.Path, st.Notes, st.Chapters} {
		if p == "" {
			continue
		}
		if err := os.Remove(s.abs(p)); err != nil && !os.IsNotExist(err) {
			s.Log.Warn("remove", "path", p, "err", err)
		}
	}
	if s.podMarks != nil && s.podMarks.Played("/"+st.Path) {
		s.State.PodcastsPlayed[key] = s.Now().UTC()
	}
	s.mu.Lock()
	delete(s.State.Podcasts, key)
	s.mu.Unlock()
	s.removedEpisodes = append(s.removedEpisodes, st.Path)
	s.Result.EpisodesRemoved++
}

// PlayedFor is how long a removed played episode is remembered.
const PlayedFor = 400 * 24 * time.Hour

// finishPodcasts tidies after the removals: the covers and folders of
// shows with none left, and old played-episode records. The player's
// podcasts.state isn't touched: the player drops the lines of files that
// are gone.
func (s *Session) finishPodcasts() error {
	for k, t := range s.State.PodcastsPlayed {
		if s.Now().Sub(t) > PlayedFor {
			delete(s.State.PodcastsPlayed, k)
		}
	}
	live := map[string]bool{}
	for _, st := range s.State.Podcasts {
		live[path.Dir(st.Path)] = true
	}
	for dir, a := range s.State.PodcastArt {
		if !live[dir] {
			os.Remove(s.abs(a.Path))
			delete(s.State.PodcastArt, dir)
		}
	}
	for dir, f := range s.State.PodcastText {
		if !live[dir] {
			os.Remove(s.abs(f.Path))
			delete(s.State.PodcastText, dir)
		}
	}
	for _, p := range s.removedEpisodes {
		d := path.Dir(p)
		if d != PodcastDir && strings.HasPrefix(d, PodcastDir+"/") && !live[d] {
			os.Remove(s.abs(d)) // only if empty: other files there stay
		}
	}
	return nil
}

// podcastArt writes each show's cover.jpg (baseline, art_size), from the
// feed's artwork. A cover that fails is logged and skipped.
func (s *Session) podcastArt(ctx context.Context) error {
	if s.Dev.ArtSize <= 0 || s.Plan == nil {
		return nil
	}
	live := map[string]bool{}
	for _, st := range s.State.Podcasts {
		live[path.Dir(st.Path)] = true
	}
	dirs := make([]string, 0, len(live))
	for d := range live {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for i, dir := range dirs {
		img := s.Plan.ShowArt[dir]
		if img == "" {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		dest := path.Join(dir, "cover.jpg")
		if a, ok := s.State.PodcastArt[dir]; ok && a.Image == img && exists(s.abs(dest)) {
			continue
		}
		s.Progress(Event{Phase: "art", File: dest, Done: i, Total: len(dirs)})
		if err := s.fetchShowArt(ctx, img, dest); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.Log.Warn("podcast cover", "show", dir, "image", img, "err", err)
			continue
		}
		s.State.PodcastArt[dir] = device.ShowArt{Path: dest, Image: img}
	}
	return nil
}

func (s *Session) fetchShowArt(ctx context.Context, img, dest string) error {
	resp, err := podcast.Get(ctx, s.Podcasts.HTTP, img)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := art.Baseline(io.LimitReader(resp.Body, 32<<20), s.Dev.ArtSize)
	if err != nil {
		return err
	}
	return config.WriteAtomic(s.abs(dest), b, 0o644)
}

// recordPodcastCache tells the cache what this card takes, has and
// finished, and trims what no card wants any more (B1-T42).
func (s *Session) recordPodcastCache() {
	if s.podCache == nil {
		return
	}
	RecordCacheCard(s.podCache, s.Dev, s.State, s.Log)
	if n, err := s.podCache.Trim(false); err != nil {
		s.Log.Warn("podcast cache trim", "err", err)
	} else if n > 0 {
		s.Log.Info("podcast cache trimmed", "episodes", n)
	}
}

// RecordCacheCard records a card's device.yaml podcasts and the episodes
// on it and finished on it in the cache (B1-T42).
func RecordCacheCard(c *podcast.Cache, dev *config.Device, st *device.State, log *slog.Logger) {
	w := podcast.CardWants{Name: dev.Name, Podcasts: dev.Podcasts}
	for k := range st.Podcasts {
		w.Have = append(w.Have, k)
	}
	for k := range st.PodcastsPlayed {
		w.Played = append(w.Played, k)
	}
	sort.Strings(w.Have)
	sort.Strings(w.Played)
	if err := c.RecordCard(dev.ID, w); err != nil {
		log.Warn("podcast cache", "err", err)
	}
}

// podcastProblem is a podcast host's failure in plain words: the feed or
// episode host, not Quaver (B1-T40). B1-T46: it names what happened (the
// host refused, timed out, broke off…) and where (the host the redirects
// led to), with the underlying error in Detail, rather than "can't reach"
// for anything without an HTTP status.
func podcastProblem(err error, show string) *Problem {
	var he *podcast.HostError
	if errors.As(err, &he) {
		h := he.FailedHost()
		p := &Problem{Cause: CauseFeed, Detail: config.HideLogin(he.URL)}
		if he.Final != "" {
			p.Detail += " → " + config.HideLogin(he.Final)
		}
		if he.Status == 0 && he.Err != nil {
			p.Detail += ": " + config.HideLogins(he.Err.Error())
		}
		retry := "It's on the podcast host's side; the next sync tries again."
		var noEps *podcast.NoEpisodesError
		kind := he.Kind()
		switch {
		case he.Status == 404 || he.Status == 410:
			p.Message = fmt.Sprintf("%s says it isn't there (HTTP %d)", h, he.Status)
			p.Next = "The show may have moved: check its feed address (quaver podcast list), or subscribe again from a search."
		case he.Status == 401 || he.Status == 403:
			p.Message = fmt.Sprintf("%s refused the download (HTTP %d)", h, he.Status)
			p.Next = retry + " If it keeps happening, the host may be blocking Quaver: please report it, with the log."
		case he.Status == 429:
			p.Message = fmt.Sprintf("%s says there were too many requests (HTTP 429)", h)
			p.Next = retry
		case he.Status != 0:
			p.Message = fmt.Sprintf("%s returned an error (HTTP %d)", h, he.Status)
			p.Next = retry
		case kind == podcast.KindNotFeed && errors.As(err, &noEps):
			// B1-T49: a feed, but none of its items has audio to download
			p.Message = show + "'s feed has no audio episodes (" + noEpisodesWhy(noEps) + ")"
			p.Next = "Quaver downloads only episodes with audio. Check the feed address (quaver podcast list); " +
				"if the show's own app plays its episodes, please report it, with the log."
			kind += "|no-episodes|" + show // one each show, though on one host
		case kind == podcast.KindNotFeed:
			p.Message = h + " didn't send a podcast feed"
			p.Next = "Check the feed address (quaver podcast list)."
		case kind == podcast.KindTimeout:
			p.Message = h + " timed out"
			p.Next = retry
		case kind == podcast.KindRefused:
			p.Message = h + " refused the connection"
			p.Next = retry
		case kind == podcast.KindCut:
			p.Message = "the connection to " + h + " dropped partway, even after retrying"
			p.Next = "It's on the podcast host's side (or the network's); the next sync tries again."
		case kind == podcast.KindTLS:
			p.Message = h + "'s secure connection failed (its certificate isn't trusted)"
			p.Next = "Check this computer's date and time, and any network filter or VPN; the next sync tries again."
		case kind == podcast.KindDNS:
			p.Message = "can't find " + h + " (its name isn't known)"
			p.Next = "Check this computer's internet connection; the next sync tries again."
		default:
			p.Message = "can't reach " + h
			p.Next = "Check this computer's internet connection; the next sync tries again."
		}
		p.key = "feed|" + h + "|" + fmt.Sprint(he.Status) + "|" + kind
		return p
	}
	if p := fileProblem(err, Where{}); p != nil {
		return p
	}
	return &Problem{Cause: CauseBug, Message: "something unexpected went wrong in Quaver with " + show, Detail: err.Error(),
		Next: "Please report it, with the log.", Log: LogPath(), key: "bug|" + err.Error()}
}

// noEpisodesWhy is why a feed's items gave no episodes, in a few words (the
// counts are in the problem's detail).
func noEpisodesWhy(e *podcast.NoEpisodesError) string {
	switch {
	case e.Items == 0:
		if e.Tags == 1 {
			return "its item couldn't be read"
		}
		return fmt.Sprintf("none of its %d items could be read", e.Tags)
	case e.NotAudio == e.Items:
		return "its items' enclosures aren't audio, but " + or(e.Type, "something else")
	case e.NoURL == e.Items:
		return "its items' audio addresses can't be used"
	default:
		return "its items have no audio enclosures"
	}
}

// B1-T46: feed, artwork and episode requests say they're Quaver's, with
// its version, as podcast apps do (Version is set at startup, so read it
// at each request).
func init() {
	podcast.UserAgent = func() string { return "Quaver/" + Version + " (podcast client)" }
}
