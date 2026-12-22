// SPDX-License-Identifier: GPL-2.0-or-later

// Package sync plans and runs a library sync onto a mounted card.
package sync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	gosync "sync"
	"time"

	"quaver/internal/art"
	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/firmware"
	"quaver/internal/keychain"
	"quaver/internal/known"
	"quaver/internal/lyrics"
	"quaver/internal/playlist"
	"quaver/internal/podcast"
	"quaver/internal/scrobble"
	"quaver/internal/sounds"
	"quaver/internal/subsonic"
	"quaver/internal/tags"
	"quaver/internal/usbstatus"
)

// Workers is the number of parallel downloads.
const Workers = 4

// Event reports progress.
type Event struct {
	Phase      string // upload | plan | remove | download | art | lyrics | playlists | done
	File       string
	Done       int
	Total      int
	Bytes      int64
	TotalBytes int64
	Err        string `json:",omitempty"` // a download that failed (File)
	Song       string `json:",omitempty"` // a download's song, "Artist – Title" (B1-T16)
	// Percent is a firmware install's progress ×100 (0..10000), with its
	// step in File (B1-T53: PhaseFirmware; File "" while checking); and
	// the Daily Briefing's (DB-T15: PhaseBriefing, its stage in File).
	Percent int `json:",omitempty"`
	// Overall is the whole sync's percent ×100 when the event was sent
	// (DB-T15, Status.Percent): what quaver sync prints; 0 before it's
	// known.
	Overall int `json:",omitempty"`
}

// Deps are injectable dependencies.
type Deps struct {
	Log       *slog.Logger
	Now       func() time.Time
	FreeSpace func(string) (uint64, error)
	Progress  func(Event)
	Notify    func(title, msg string)
	Eject     func(mount string) error
	// UpdateFirmware updates the card's firmware before the plan (B1-T21:
	// firmware.Auto.Run); nil when auto_update_firmware is off.
	UpdateFirmware firmware.UpdateFunc
	// Podcasts are the subscriptions and where episodes come from (B1-T40:
	// PodcastsFromConfig, PodcastsFromDisk); nil leaves the card's
	// episodes as they are.
	Podcasts *PodcastDeps
	// Cards, if set, is this computer's list of cards (B1-T54): settings
	// saved for the card while it was unplugged are written to it before
	// the plan (a dry run plans with them, writing nothing), and the
	// sync's result is recorded.
	Cards *known.Registry
	// Briefing is the Daily Briefing's config (DB-T01): if on, one is
	// made after the podcasts (briefing.Run). nil: none. BriefingEnv, if
	// set, is its sources' environment (tests point it at fakes).
	Briefing    *briefing.Config
	BriefingEnv func() *briefing.Env
	// BriefingVoices are the speech engines the briefing may use (DB-T03);
	// nil: voice.Engines(voice.TTSDir()). Tests pass fakes.
	BriefingVoices func() []voice.Engine
	// BriefingReady is a briefing prepared ahead of time for the day
	// covers ("YYYY-MM-DD", in the briefing's zone; DB-T07's schedule): its
	// dir (briefing.Prepare's) and true if there's one, and the sync
	// delivers it instead of making one. nil, or false: made at the sync.
	BriefingReady func(covers string) (dir string, ok bool)
	// BriefingSchedule, if set, is the scheduled briefing (DB-T07): with a
	// run due within briefing.HoldFor, the sync holds the card for it
	// (unmounted, not ejected) rather than ejecting it.
	BriefingSchedule *briefing.Scheduler
	// Unmount unmounts a held card without ejecting it, and returns its
	// device (default device.Unmount).
	Unmount func(mount string) (string, error)
}

func (d *Deps) defaults() {
	if d.Log == nil {
		d.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.FreeSpace == nil {
		d.FreeSpace = device.FreeSpace
	}
	if d.Progress == nil {
		d.Progress = func(Event) {}
	}
	if d.Notify == nil {
		d.Notify = device.Notify
	}
	if d.Eject == nil {
		d.Eject = device.Eject
	}
	if d.Unmount == nil {
		d.Unmount = device.Unmount
	}
}

// Result summarises a sync.
type Result struct {
	Added, Replaced, Removed, Failed int
	Bytes                            int64
	Scrobbles                        scrobble.Result
	Starred, Unstarred               int
	// Playlists is how many server playlists the player's edits updated or
	// created (B1-T13).
	Playlists int
	// Episodes and EpisodesRemoved are the podcast episodes added and
	// removed (B1-T40); Tip is a one-line hint for the CLI and the
	// terminal UI (CacheTip), never a notification.
	Episodes, EpisodesRemoved int
	Tip                       string `json:",omitempty"`
	// Sounds and SoundsRemoved are the sounds copied and removed (SFS-T02).
	Sounds, SoundsRemoved int
	// PodcastNote says why no podcast episodes were planned despite
	// subscriptions (B1-T45: Plan.PodcastNote).
	PodcastNote string `json:",omitempty"`
	// PlayerKept says the player settings queued on this computer that
	// the player had changed since, so its newer values were kept
	// (USA-T12: "Kept the player's newer Theme (Orbit)"), or "".
	PlayerKept string `json:",omitempty"`
	// Warnings are problems that didn't fail the sync or a song: a
	// playlist edit the server refused, kept on the player (B1-T13).
	Warnings []*Problem `json:",omitempty"`
	// Firmware is the version installed before the sync (B1-T21), or "";
	// FirmwareFrom the card's version before it. FirmwareSkipped is why
	// an automatic update didn't happen (B1-T24), or "".
	Firmware        string `json:",omitempty"`
	FirmwareFrom    string `json:",omitempty"`
	FirmwareSkipped string `json:",omitempty"`
	Took            time.Duration
	// Problems are the downloads that failed, by problem (B1-T12), most
	// first: each with its cause, count, first example and next step.
	Problems []*Problem `json:",omitempty"`
}

func (r *Result) String() string {
	s := fmt.Sprintf("added %d, replaced %d, removed %d, downloaded %s, scrobbled %d, starred %d, unstarred %d, playlists updated %d in %s",
		r.Added, r.Replaced, r.Removed, HumanBytes(r.Bytes), r.Scrobbles.Submitted, r.Starred, r.Unstarred, r.Playlists, r.Took.Round(time.Second))
	if r.Episodes > 0 || r.EpisodesRemoved > 0 {
		s += fmt.Sprintf(", podcast episodes added %d, removed %d", r.Episodes, r.EpisodesRemoved)
	}
	if r.Sounds > 0 || r.SoundsRemoved > 0 {
		s += fmt.Sprintf(", sounds added %d, removed %d", r.Sounds, r.SoundsRemoved)
	}
	if r.Failed > 0 {
		s += fmt.Sprintf(" (%d failed", r.Failed)
		for i, p := range r.Problems {
			switch {
			case len(r.Problems) == 1:
				s += ": " + strings.ToLower(p.Cause.Label())
			case i == 0:
				s += fmt.Sprintf(": %d %s", p.Count, strings.ToLower(p.Cause.Label()))
			default:
				s += fmt.Sprintf(", %d %s", p.Count, strings.ToLower(p.Cause.Label()))
			}
		}
		s += ")"
	}
	return s
}

// moreWarnings is " (and N more warnings)" for the warnings after the
// first shown ones, or "": a notification has room for one problem.
func (r *Result) moreWarnings(shown int) string {
	switch n := len(r.Warnings) - shown; {
	case n <= 0:
		return ""
	case n == 1 && shown == 0:
		return " (and 1 warning)"
	case n == 1:
		return " (and 1 more warning)"
	case shown == 0:
		return fmt.Sprintf(" (and %d warnings)", n)
	default:
		return fmt.Sprintf(" (and %d more warnings)", n)
	}
}

// Problem is the main problem of a sync that finished with failed
// downloads (the one with the most), or nil.
func (r *Result) Problem() *Problem {
	if r == nil || len(r.Problems) == 0 {
		return nil
	}
	return r.Problems[0]
}

// Session is one sync run on one card.
type Session struct {
	Mount  string
	Dev    *config.Device
	State  *device.State
	Client *subsonic.Client
	DryRun bool
	Deps
	Plan   *Plan
	Result Result

	unlock func()
	// the sounds there are, read for the plan (SFS-T02), and whether the
	// person's folder could be read
	soundList  []sounds.Sound
	soundOwnOK bool
	status     *statusWriter // nil in a dry run
	fwDone     bool          // the firmware update ran (once per sync: B1-T24)
	favSongs   []subsonic.Song
	// refused are the server playlists (by id) that wouldn't take the
	// player's edits: their files and bases are left as they are (B1-T13)
	refused map[string]bool
	// kept are songs in those playlists' files: not removed from the card,
	// though the plan doesn't want them, so the files stay whole
	kept map[string]bool
	// unliked are songs liked on the player that the server didn't star
	// (B1-T17): they stay in the card's Favourites.m3u8 but out of the
	// base, so the next sync tries again
	unliked map[string]bool
	// favOther are lines in the card's Favourites.m3u8 that aren't songs
	// Quaver synced: kept in the file (B1-T17)
	favOther  []string
	started   time.Time
	mu        gosync.Mutex
	saved     time.Time
	evMu      gosync.Mutex // guards lastEv (see pause.go)
	lastEv    Event
	ctl       *control      // pause, resume, stop (control.go); nil in a dry run
	closed    chan struct{} // closed by Close
	watching  chan struct{} // closed when watch returns
	fetched   map[*Item]bool
	dlDone    int   // downloads finished, across pauses
	dlBytes   int64 // bytes downloaded, across pauses
	removed   []string
	scrobbled map[string]bool // play-log entries submitted (scrobble.ProcessResume)
	tmpDir    string          // this session's own folder in .quaver/tmp (see tmp.go)
	attempted int             // downloads that ended (done or failed), across pauses
	stopFor   *Problem        // the problem that stopped the downloads early
	// podcasts (B1-T40): the player's marks as read at the plan, the card
	// paths of the episodes removed, and the episodes downloaded from
	// their hosts
	podMarks        *podcast.State
	removedEpisodes []string
	podDownloaded   int
	briefingDone    bool   // the briefing was made (or failed, or kept) this sync
	learned         bool   // the briefing log was learned from (BSA-T05)
	briefingForce   bool   // made again whatever is on the card (DB-T17: MakeBriefing)
	briefingQuiet   bool   // its stages aren't said (a kept one's pick)
	afterSum        string // the settings of the last pick (BriefingState.After)
	// DB-T15: the briefing's expected stages (Session.estimate), and its
	// tracker while it's made
	briefStages []briefStage
	brTrack     *briefingTracker
	brProgress  func(Event)    // Progress without the tracker's lock
	podCache    *podcast.Cache // podcasts.cache on (B1-T42), as at the plan
	// rebuild: state.json and its backup were both damaged (B1-T71); this
	// sync rebuilds the state by adopting the files already on the card
	rebuild bool
}

// where is what Classify needs to know about this session.
func (s *Session) where() Where {
	w := Where{Mount: s.Mount, Log: LogPath()}
	if s.Client != nil {
		w.Name, w.Server = s.Client.ServerName(), config.HideLogin(s.Client.BaseURL)
	}
	return w
}

// problemErr gives err its problem (see ProblemError): a pause, a stop or
// a locked card stays as it is.
func (s *Session) problemErr(err error) error {
	if err == nil || ProblemOf(err) != nil || errors.Is(err, device.ErrLocked) {
		return err
	}
	if p := Classify(err, s.where()); p != nil {
		return &ProblemError{Problem: p, Err: err}
	}
	return err
}

// ClientFor builds a client for a device from the computer config and keychain.
func ClientFor(cfg *config.Config, ks keychain.Store, dev *config.Device) (*subsonic.Client, error) {
	srv := cfg.FindServer(dev.Server, dev.Username)
	if srv == nil {
		return nil, fmt.Errorf("no server profile for %s (%s): add it with the terminal UI", dev.Server, dev.Username)
	}
	sec, err := ks.Get(keychain.Account(srv.Username, srv.URL))
	if err != nil {
		return nil, fmt.Errorf("no saved credential for %s@%s: sign in from the terminal UI (%w)", srv.Username, config.HideLogin(srv.URL), err)
	}
	c := subsonic.New(srv.URL, srv.Username)
	if sec.Kind == keychain.KindAPIKey {
		c.APIKey = sec.Value
	} else {
		c.Password = sec.Value
	}
	return c, nil
}

// Open locks the card (unless dry run), loads device.yaml and state.json and checks the server.
// An error says whose side the problem is on (ProblemOf).
func Open(ctx context.Context, mount string, c *subsonic.Client, deps Deps, dryRun bool) (_ *Session, err error) {
	deps.defaults()
	s := &Session{Mount: mount, Client: c, DryRun: dryRun, Deps: deps, unlock: func() {}, started: deps.Now(),
		closed: make(chan struct{}), fetched: map[*Item]bool{}}
	defer func() { err = s.problemErr(err) }()
	dev, devFrom, err := config.LoadDeviceFrom(mount)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", mount, err)
	}
	s.Dev = dev
	if !dryRun {
		un, err := device.Lock(mount)
		if err != nil {
			return nil, err
		}
		s.unlock = un
		// publish progress for other processes (see Status)
		s.status = newStatusWriter(dev.ID, mount, s.Now)
		s.status.usb = openUSB(mount, s.Log)
		s.status.start()
		progress := s.Progress
		s.Progress = func(e Event) {
			e.Overall = s.status.event(e)
			progress(e)
		}
		s.pausable()
		s.ctl = newControl(s)
	}
	ok := false
	defer func() {
		if !ok {
			s.finishStatus(nil, err)
			if s.Cards != nil && !dryRun {
				s.Cards.Synced(mount, dev.ID, config.HideLogins(Summary(nil, s.problemErr(err))), true)
			}
			s.end()
		}
	}()
	if devFrom != config.DevicePath(mount) {
		if err := s.restoreDevice(); err != nil {
			return nil, err
		}
	}
	if err := s.applySaved(); err != nil {
		return nil, err
	}
	if !dryRun {
		// Only now: watch reads s.Dev, which applySaved replaces. A pause or
		// stop asked for meanwhile is seen at its first look (B1-T73).
		s.watching = make(chan struct{})
		go func() { defer close(s.watching); s.watch() }()
	}
	if err := s.loadState(); err != nil {
		return nil, err
	}
	if s.State.DeviceID != "" && s.State.DeviceID != dev.ID {
		s.Log.Warn("state.json belongs to a different device id; continuing", "state", s.State.DeviceID, "device", dev.ID)
	}
	if err := s.step(ctx, func(ctx context.Context) error {
		if err := c.Ping(ctx); err != nil {
			return fmt.Errorf("server %s: %w", dev.Server, err)
		}
		_, err := c.Extensions(ctx)
		return err
	}); err != nil {
		return nil, err
	}
	ok = true
	return s, nil
}

// applySaved writes the settings this computer saved for the card while it
// was unplugged (B1-T54) before the plan; a dry run only plans with them.
func (s *Session) applySaved() error {
	if s.Cards == nil {
		return nil
	}
	if s.DryRun {
		c, err := s.Cards.Get(s.Dev.ID)
		if err != nil || c == nil || !c.HasPending() {
			return nil
		}
		d, _, err := known.Merge(c, s.Dev)
		if err != nil {
			return err
		}
		s.Dev = d
		if c.Pending != nil && len(c.Pending.Fields) > 0 {
			s.Log.Info("dry run: planned with device settings saved on this computer", "fields", strings.Join(c.Pending.Fields, ","))
		}
		return nil
	}
	a, err := s.Cards.Apply(s.Mount, s.Log)
	if err != nil {
		return err
	}
	if len(a.Kept) > 0 {
		s.Result.PlayerKept = known.KeptSummary(a.Kept)
	}
	dev, err := config.LoadDevice(s.Mount)
	if err != nil {
		return fmt.Errorf("%s: %w", s.Mount, err)
	}
	s.Dev = dev
	return nil
}

// end releases the lock and the session's watchers (once).
func (s *Session) end() {
	select {
	case <-s.closed:
	default:
		close(s.closed)
		if s.watching != nil {
			<-s.watching
		}
		s.removeTmp()
	}
	s.unlock()
	s.unlock = func() {}
}

// Close releases the lock. A session closed without Finish (cancelled at
// the plan, or a failed Prepare) is published as ended.
func (s *Session) Close() {
	s.finishStatus(nil, errNotRun)
	s.end()
}

// publishPlan publishes the plan (stage planned).
func (s *Session) publishPlan() {
	if s.status == nil {
		return
	}
	in := s.Plan.Info(s.RemovePath, &s.Result)
	s.status.stage(StagePlanned, "", &in)
}

// Status is what the session publishes (see Status); ok is false in a dry
// run, which publishes nothing.
func (s *Session) Status() (st Status, ok bool) {
	if s.status == nil {
		return Status{}, false
	}
	return s.status.snapshot(), true
}

// finishStatus marks the published status finished (first call wins).
func (s *Session) finishStatus(r *Result, err error) {
	if s.status != nil {
		s.status.setFirmware(&s.Result)
		s.status.finish(r, s.problemErr(err))
	}
}

// Prepare uploads scrobbles and favourites, then builds the plan and checks space.
// A pause interrupts any of these at once; each is redone after the resume.
func (s *Session) Prepare(ctx context.Context) (err error) {
	defer s.enter()()
	defer func() { err = s.problemErr(err) }()
	if err := s.step(ctx, s.updateFirmware); err != nil {
		return err
	}
	if s.rebuild {
		// B1-T71: the merges below map the card's paths to songs with the
		// state: the songs on the card are adopted first. The plays wait
		// for the plan, which adopts the episodes (a podcast's play is
		// told from a song's by the state).
		if err := s.step(ctx, s.adoptCard); err != nil {
			return err
		}
	} else if err := s.step(ctx, s.uploadPlays); err != nil {
		return err
	}
	if s.Dev.Favourites {
		if err := s.step(ctx, s.mergeFavourites); err != nil {
			return err
		}
	}
	if s.Dev.Playlists.Mode != "none" {
		if err := s.step(ctx, s.mergePlaylists); err != nil {
			return err
		}
	}
	if err := s.step(ctx, s.plan); err != nil {
		return err
	}
	if s.rebuild { // the plays, once the plan adopted the episodes (see upload)
		return s.step(ctx, s.uploadPlays)
	}
	return nil
}

// uploadPlays sends the player's plays (scrobbles).
func (s *Session) uploadPlays(ctx context.Context) error {
	s.Progress(Event{Phase: "upload"})
	if s.scrobbled == nil {
		s.scrobbled = map[string]bool{}
	}
	res, err := scrobble.ProcessResume(ctx, s.Mount, s.State, s.Client, s.Log, s.Now(), s.DryRun, s.scrobbled)
	// a redone upload sends only what's left, and counts the rest again
	res.Submitted += s.Result.Scrobbles.Submitted
	s.Result.Scrobbles = res
	return err
}

// plan builds the plan and checks space.
func (s *Session) plan(ctx context.Context) error {
	s.Progress(Event{Phase: "plan"})
	wanted, pls, refs, err := s.buildWanted(ctx)
	if err != nil {
		return err
	}
	p := &Plan{Wanted: wanted, Playlists: pls, PlaylistIDs: refs, Reserve: uint64(s.Dev.ReserveMB) << 20}
	for _, f := range s.favSongs {
		p.Favourites = append(p.Favourites, f.ID)
	}
	if p.Free, err = s.FreeSpace(s.Mount); err != nil {
		return err
	}
	s.assignPaths(wanted)
	s.adoptSongs(wanted)
	if err := s.planPodcasts(ctx, p); err != nil { // before the fill, which takes what room is left
		return err
	}
	s.listSounds()
	s.diff(p)
	if err := s.fill(ctx, p); err != nil {
		return err
	}
	s.assignPaths(p.Wanted)
	s.adoptSongs(p.Wanted) // the fill's
	s.diff(p)
	if !p.Fits() {
		s.dropFill(p)
	}
	s.Plan = p
	s.publishPlan()
	s.Log.Info("plan", "wanted", len(p.Wanted), "add", len(p.Add), "replace", len(p.Replace), "remove", len(p.Remove),
		"state_songs", len(s.State.Songs), "why", p.Why())
	if !p.Fits() {
		return fmt.Errorf("%w: need %s more but only %s is free after the %d MB reserve. Deselect some music or lower reserve_mb",
			ErrNoSpace, HumanBytes(p.Need()), HumanBytes(int64(p.Free)-int64(p.Reserve)), s.Dev.ReserveMB)
	}
	return nil
}

func (s *Session) pathIndex() map[string]string {
	m := make(map[string]string, len(s.State.Songs))
	for id, st := range s.State.Songs {
		m[strings.ToLower(st.Path)] = id
	}
	return m
}

// saveState writes state.json, throttled unless force.
func (s *Session) saveState(force bool) {
	if !force && time.Since(s.saved) < 3*time.Second {
		return
	}
	if err := s.State.Save(s.Mount); err != nil {
		s.Log.Error("save state", "err", err)
	}
	s.saved = time.Now()
}

func (s *Session) abs(p string) string { return filepath.Join(s.Mount, filepath.FromSlash(p)) }

// removeManaged deletes a managed file (and its lyrics), pruning empty folders.
func (s *Session) removeManaged(st device.SongState) {
	for _, p := range []string{st.Path, st.Lyrics} {
		if p == "" || p == "-" {
			continue
		}
		if err := os.Remove(s.abs(p)); err != nil && !os.IsNotExist(err) {
			s.Log.Warn("remove", "path", p, "err", err)
		}
	}
}

func (s *Session) pruneDirs(rel string) {
	for d := path.Dir(rel); d != "." && d != "Music" && strings.HasPrefix(d, "Music/"); d = path.Dir(d) {
		if os.Remove(s.abs(d)) != nil {
			return
		}
	}
}

// Execute applies the plan, and publishes its result (see Status).
func (s *Session) Execute(ctx context.Context) (*Result, error) {
	defer s.enter()()
	if s.status != nil && !s.DryRun {
		s.status.setEstimate(s.estimate(LoadTimings())) // DB-T15
		s.status.stage(StageRunning, "", nil)
	}
	r, err := s.execute(ctx)
	err = s.problemErr(err)
	s.finishStatus(r, err)
	return r, err
}

func (s *Session) execute(ctx context.Context) (*Result, error) {
	if s.DryRun {
		return nil, errors.New("dry run: nothing executed")
	}
	p := s.Plan
	r := &s.Result
	if err := s.step(ctx, func(context.Context) error { return nil }); err != nil { // paused at the plan
		return r, err
	}
	if err := s.makeTmp(); err != nil {
		return nil, err
	}
	s.State.DeviceID, s.State.Server, s.State.Version = s.Dev.ID, config.HideLogin(s.Dev.Server), 1
	s.hideLogins()

	// Each step is interrupted at once by a pause or a stop, and redone
	// (skipping what's done) after a resume. state.json is saved after each.
	steps := []func(context.Context) error{
		func(ctx context.Context) error { return s.remove(ctx, p.Remove) }, // 6. remove
		func(context.Context) error { return s.finishPodcasts() },
		func(context.Context) error { s.removeSounds(); return nil }, // Sleep & Focus Sounds (SFS-T02)
		func(ctx context.Context) error { // 7. download: the songs, then the episodes
			var jobs, eps []*Item
			for _, it := range append(append([]*Item{}, p.Add...), p.Replace...) {
				if it.Episode != nil {
					eps = append(eps, it)
				} else {
					jobs = append(jobs, it)
				}
			}
			t0, b0 := s.Now(), s.Result.Bytes
			err := s.download(ctx, append(jobs, eps...))
			s.recordRate(s.Result.Bytes-b0, s.Now().Sub(t0)) // DB-T15
			return err
		},
		s.art,             // 8. art
		s.podcastArt,      // the shows' covers
		s.podcastText,     // their show.txt and the episodes' notes (B1-T59)
		s.podcastChapters, // the episodes' chapters (B1-T61)
		s.makeBriefing,    // the Daily Briefing (DB-T01), after the podcasts
		s.copySounds,      // Sleep & Focus Sounds (SFS-T02)
		s.lyrics,          // 9. lyrics
		func(context.Context) error { return s.playlists() },     // 10. playlists
		func(context.Context) error { s.kidsMode(); return nil }, // Kids Mode's kids.cfg (KM-T03), after what's on the card is
	}
	for _, fn := range steps {
		err := s.step(ctx, fn)
		s.saveState(true)
		if err != nil {
			return r, err
		}
	}
	// 11. commit
	s.State.LastSync = s.Now().UTC()
	s.State.TranscodeProfile = ProfileName(s.Dev)
	if err := s.State.Save(s.Mount); err != nil {
		return r, err
	}
	s.removeTmp()
	s.recordPodcastCache()
	if s.podDownloaded > 0 && s.podCache == nil { // B1-T42: no tip with the cache on
		r.Tip = CacheTip
	}
	r.PodcastNote = p.PodcastNote
	r.Took = s.Now().Sub(s.started)
	s.Progress(Event{Phase: "done"})
	s.Log.Info("sync done", "result", r.String())
	return r, nil
}

// remove deletes the files the plan removes (skipping those already gone).
func (s *Session) remove(ctx context.Context, ids []string) error {
	for i, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if isEpisode(id) {
			if st, ok := s.State.Podcasts[strings.TrimPrefix(id, podPrefix)]; ok {
				s.Progress(Event{Phase: "remove", File: st.Path, Done: i, Total: len(ids)})
				s.removeEpisode(strings.TrimPrefix(id, podPrefix))
			}
			continue
		}
		st, ok := s.State.Songs[id]
		if !ok {
			continue // removed before a pause
		}
		s.Progress(Event{Phase: "remove", File: st.Path, Done: i, Total: len(ids)})
		s.removeManaged(st)
		s.mu.Lock()
		delete(s.State.Songs, id)
		s.mu.Unlock()
		s.removed = append(s.removed, st.Path)
		s.Result.Removed++
	}
	s.cleanupArt()
	for _, rel := range s.removed {
		s.pruneDirs(rel)
	}
	return nil
}

// cleanupArt removes cover.jpg for albums with no managed songs left.
func (s *Session) cleanupArt() {
	live := map[string]bool{}
	for _, st := range s.State.Songs {
		live[st.AlbumID] = true
	}
	for id, p := range s.State.AlbumsArt {
		if !live[id] {
			os.Remove(s.abs(p))
			delete(s.State.AlbumsArt, id)
			s.pruneDirs(p)
		}
	}
}

// download fetches the jobs with Workers in parallel. A pause cancels ctx:
// downloads in flight stop at once and their partial files are deleted; the
// finished ones are remembered, so a redone download only fetches the rest.
func (s *Session) download(outer context.Context, all []*Item) error {
	// a problem that fails most downloads stops them early (see failed)
	ctx, stopEarly := context.WithCancel(outer)
	defer stopEarly()
	s.stopFor = nil
	total := int64(0)
	var jobs []*Item
	for _, j := range all {
		total += j.EstSize
		if !s.fetched[j] {
			jobs = append(jobs, j)
		}
	}
	ch := make(chan *Item)
	var wg gosync.WaitGroup
	for w := 0; w < Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range ch {
				n, err := s.fetch(ctx, it)
				s.mu.Lock()
				ev := Event{Phase: "download", File: it.Path, Total: len(all), Song: songTitle(it.Song)}
				switch {
				case err == nil:
					s.fetched[it] = true
					s.dlDone++
					s.dlBytes += n
					s.Result.Bytes += n
					s.saveState(false)
				case ctx.Err() == nil:
					s.fetched[it] = true // failed: not retried after a pause either
					s.dlDone++
					p := s.failed(it, err)
					ev.Err = p.Short()
					if s.stopFor != nil {
						stopEarly()
					}
				}
				if err == nil {
					s.attempted++
				}
				ev.Done, ev.Bytes, ev.TotalBytes = s.dlDone, s.dlBytes, total
				if err == nil || ctx.Err() == nil {
					s.Progress(ev)
				}
				s.mu.Unlock()
			}
		}()
	}
	for _, it := range jobs {
		select {
		case ch <- it:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
	}
	close(ch)
	wg.Wait()
	if s.stopFor != nil && outer.Err() == nil {
		p := *s.stopFor
		s.Log.Error(string(p.Cause)+" problem: sync stopped early", "count", p.Count, "of", s.attempted, "example", p.Example, "detail", p.Detail)
		return &ProblemError{Problem: &p, Err: errors.New("stopped early: " + p.Message)}
	}
	return outer.Err()
}

// StopAfter is how many downloads must fail with the same problem, and
// StopShare the share of the downloads so far, before a sync stops early
// with one summary instead of failing every song the same way. A full,
// read-only or removed card stops it at the first.
var (
	StopAfter = 10
	StopShare = 0.8
)

// failed records a failed download under its problem (call with s.mu held);
// it sets s.stopFor when the downloads should stop early.
func (s *Session) failed(it *Item, err error) *Problem {
	s.attempted++
	s.Result.Failed++
	p := Classify(err, s.where())
	if p == nil {
		p = &Problem{Cause: CauseBug, Message: err.Error(), key: "bug|" + err.Error()}
	}
	var agg *Problem
	for _, q := range s.Result.Problems {
		if q.key == p.key {
			agg = q
			break
		}
	}
	if agg == nil {
		c := *p
		c.Count, c.Example = 0, it.Path
		agg = &c
		s.Result.Problems = append(s.Result.Problems, agg)
	}
	agg.Count++
	sort.SliceStable(s.Result.Problems, func(i, j int) bool { return s.Result.Problems[i].Count > s.Result.Problems[j].Count })
	s.Log.Error(string(p.Cause)+" problem: download failed", "id", it.Song.ID, "path", it.Path, "detail", p.Detail, "err", err)
	switch {
	case p.key == "card|full" || p.key == "card|readonly" || p.key == "card|removed":
	case p.Cause == CauseFeed: // a podcast host: its episodes fail, the rest carries on (B1-T40)
		return p
	case p.Cause != CauseBug && agg.Count >= StopAfter && float64(agg.Count) >= StopShare*float64(s.attempted):
	default:
		return p
	}
	if s.stopFor == nil {
		agg.Stopped = true
		s.stopFor = agg
	}
	return p
}

// fetch downloads one item to tmp, then renames it into place and records it.
func (s *Session) fetch(ctx context.Context, it *Item) (int64, error) {
	if it.Episode != nil {
		return s.fetchEpisode(ctx, it)
	}
	final := s.abs(it.Path)
	s.mu.Lock()
	old, had := s.State.Songs[it.Song.ID]
	s.mu.Unlock()
	// resume: a previous run renamed the file but didn't record it
	if !had && it.Format == "" {
		if fi, err := os.Stat(final); err == nil && fi.Size() == it.Song.Size {
			s.record(it, fi.Size(), had, old)
			return 0, nil
		}
	}
	var rc io.ReadCloser
	var err error
	if it.Format == "" {
		rc, err = s.Client.Download(ctx, it.Song.ID)
	} else {
		rc, err = s.Client.Stream(ctx, it.Song.ID, it.Format, s.Dev.Transcode.Bitrate)
	}
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	tmp := filepath.Join(s.tmpDir, CleanPart(it.Song.ID)+".part")
	f, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, rc)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if it.Format != "" && tags.Supported(it.Format) {
		if ok, terr := tags.HasBasic(tmp, it.Format); terr == nil && !ok {
			s.Log.Info("transcode dropped tags; writing them", "id", it.Song.ID)
			so := it.Song
			if werr := tags.Write(tmp, it.Format, tags.Meta{Artist: so.Artist, AlbumArtist: so.AlbumArtist, Album: so.Album,
				Title: so.Title, Track: so.Track, Disc: so.DiscNumber, Year: so.Year}); werr != nil {
				s.Log.Warn("tag write failed", "id", so.ID, "err", werr)
			}
		}
		if fi, err := os.Stat(tmp); err == nil {
			n = fi.Size()
		}
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return 0, err
	}
	if err := config.RenameReplace(tmp, final); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if !it.Song.Created.IsZero() {
		_ = os.Chtimes(final, it.Song.Created, it.Song.Created)
	}
	s.record(it, n, had, old)
	return n, nil
}

func (s *Session) record(it *Item, size int64, had bool, old device.SongState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lrc := ""
	if had {
		switch {
		case old.Path != it.Path:
			s.removeManaged(old)
			s.pruneDirs(old.Path)
		default:
			lrc = old.Lyrics // same path: the .lrc still matches
		}
		s.Result.Replaced++
	} else {
		s.Result.Added++
	}
	so := it.Song
	s.State.Songs[so.ID] = device.SongState{Path: it.Path, Size: size, Suffix: it.Ext, SrcSize: so.Size, SrcSuffix: so.Suffix,
		Profile: it.Profile, Artist: so.Artist, AlbumArtist: so.AlbumArtist, Album: so.Album, Title: so.Title, AlbumID: so.AlbumID, Source: it.Source, Lyrics: lrc}
}

func (s *Session) art(ctx context.Context) error {
	if s.Dev.ArtSize <= 0 {
		return nil
	}
	albums := map[string]*Item{}
	for id, st := range s.State.Songs {
		if it, ok := s.Plan.Wanted[id]; ok && albums[st.AlbumID] == nil && st.AlbumID != "" {
			albums[st.AlbumID] = it
		}
	}
	ids := make([]string, 0, len(albums))
	for id := range albums {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i, id := range ids {
		it := albums[id]
		if ctx.Err() != nil { // paused or stopped: redone (skipping what's done) after a resume
			return ctx.Err()
		}
		dest := path.Join(path.Dir(s.State.Songs[it.Song.ID].Path), "cover.jpg")
		if old, ok := s.State.AlbumsArt[id]; ok && old == dest && exists(s.abs(dest)) {
			continue
		}
		s.Progress(Event{Phase: "art", File: dest, Done: i, Total: len(ids)})
		cover := it.Song.CoverArt
		if cover == "" {
			cover = id
		}
		if err := art.Fetch(ctx, s.Client, cover, s.Dev.ArtSize, s.abs(dest)); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.Log.Warn("cover art", "album", id, "err", err)
			continue
		}
		if old, ok := s.State.AlbumsArt[id]; ok && old != dest {
			os.Remove(s.abs(old))
			s.pruneDirs(old)
		}
		s.State.AlbumsArt[id] = dest
	}
	return nil
}

func (s *Session) lyrics(ctx context.Context) error {
	if !s.Dev.Lyrics || !s.Client.HasExtension("songLyrics") {
		return nil
	}
	var ids []string
	for id, st := range s.State.Songs {
		if st.Lyrics == "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for i, id := range ids {
		if ctx.Err() != nil { // paused or stopped: redone (skipping what's done) after a resume
			return ctx.Err()
		}
		st := s.State.Songs[id]
		s.Progress(Event{Phase: "lyrics", File: st.Path, Done: i, Total: len(ids)})
		ls, err := s.Client.Lyrics(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.Log.Warn("lyrics", "id", id, "err", err)
			continue
		}
		st.Lyrics = "-"
		if l := lyrics.Pick(ls); l != nil {
			lrc := strings.TrimSuffix(st.Path, path.Ext(st.Path)) + ".lrc"
			if err := config.WriteAtomic(s.abs(lrc), []byte(lyrics.LRC(l)), 0o644); err != nil {
				return err
			}
			st.Lyrics = lrc
		}
		s.State.Songs[id] = st
		s.saveState(false)
	}
	return nil
}

func playlistFile(name string) string { return playlist.SafeName(name) }

// onCard is the ids that are on the card (and so in its playlist files):
// a base, so a song not downloaded isn't taken as removed on the player.
func (s *Session) onCard(ids []string) []string {
	out := []string{}
	for _, id := range ids {
		if _, ok := s.State.Songs[id]; ok {
			out = append(out, id)
		}
	}
	return out
}

func (s *Session) entries(ids []string) []playlist.Entry {
	var out []playlist.Entry
	for _, id := range ids {
		st, ok := s.State.Songs[id]
		if !ok {
			continue
		}
		e := playlist.Entry{Path: st.Path, Artist: st.Artist, Title: st.Title}
		if it, ok := s.Plan.Wanted[id]; ok {
			e.Duration = it.Song.Duration
		}
		out = append(out, e)
	}
	return out
}

func (s *Session) playlists() error {
	s.Progress(Event{Phase: "playlists"})
	keep := map[string]bool{}
	bases := map[string]device.PlaylistBase{}
	for id := range s.refused {
		if b, ok := s.State.PlaylistBases[id]; ok {
			keep[b.File] = true // the player's edits are in its file
			bases[id] = b
		}
	}
	for file, ids := range s.Plan.Playlists {
		if ref, ok := s.Plan.PlaylistIDs[file]; ok && s.refused[ref.ID] {
			keep[file] = true
			if _, ok := bases[ref.ID]; !ok {
				// no base yet (the first sync after upgrading): the file stays
				// as the player left it, and the next sync tries again
				s.State.Playlists[file] = path.Join(playlist.Dir, file)
			}
			continue
		}
		rel := path.Join(playlist.Dir, file)
		if err := playlist.Write(s.abs(rel), s.entries(ids)); err != nil {
			return err
		}
		s.State.Playlists[file] = rel
		keep[file] = true
		if ref, ok := s.Plan.PlaylistIDs[file]; ok {
			b := s.State.PlaylistBases[ref.ID]
			b.Name, b.File, b.Songs = ref.Name, file, s.onCard(ids)
			bases[ref.ID] = b
		}
	}
	// a playlist no longer synced (deleted on the server, or deselected)
	// drops its base: if it comes back, the server's list is the base again
	s.State.PlaylistBases = bases
	for file, rel := range s.State.Playlists {
		if !keep[file] {
			os.Remove(s.abs(rel))
			delete(s.State.Playlists, file)
		}
	}
	if s.Dev.Favourites {
		ents := s.entries(append(slices.Clone(s.Plan.Favourites), s.unconfirmed()...))
		for _, p := range s.favOther {
			ents = append(ents, playlist.Entry{Path: p, Title: path.Base(p)})
		}
		if err := playlist.Write(s.abs(path.Join(playlist.Dir, playlist.FavouritesFile)), ents); err != nil {
			return err
		}
		s.State.FavouritesBase = s.onCard(s.Plan.Favourites)
	}
	return nil
}

// Finish notifies and ejects if configured.
func (s *Session) Finish(notify bool, res *Result, err error) {
	s.finishStatus(res, err)
	if s.Cards != nil && !s.DryRun {
		if e := s.Cards.Synced(s.Mount, s.Dev.ID, config.HideLogins(Summary(res, err)), err != nil || (res != nil && res.Failed > 0)); e != nil {
			s.Log.Warn("cards.yaml: couldn't record the sync", "err", e)
		}
	}
	name := s.Dev.Name
	if name == "" {
		name = filepath.Base(s.Mount)
	}
	if notify {
		// a firmware update (B1-T21) is told whatever happened next
		fw := ""
		if n := s.Result.FirmwareOutcome(); n != "" {
			fw = " " + n
		}
		switch {
		case errors.Is(err, ErrStopped):
			s.Notify("Quaver sync stopped", name+": progress is saved; the next sync carries on from there"+fw)
		case err != nil:
			title := "Quaver sync failed"
			if p := ProblemOf(err); p != nil {
				title += ": " + strings.ToLower(p.Cause.Label())
			}
			s.Notify(title, name+": "+err.Error()+fw)
		case res.Problem() != nil:
			s.Notify(fmt.Sprintf("Quaver sync done, %d failed", res.Failed), name+": "+res.Problem().Summary()+res.moreWarnings(0)+fw)
		case len(res.Warnings) > 0:
			s.Notify("Quaver sync done, with a warning", name+": "+res.Warnings[0].Summary()+res.moreWarnings(1)+fw)
		case s.Result.Firmware != "":
			s.Notify("Quaver sync done, firmware updated", name+":"+fw+" Sync: "+res.String())
		case res.PlayerKept != "":
			s.Notify("Quaver sync done", name+": "+res.String()+". "+res.PlayerKept+"."+fw)
		default:
			s.Notify("Quaver sync done", name+": "+res.String()+fw)
		}
	}
	if err == nil && s.Dev.EjectWhenDone {
		release, ok := s.claimEject() // never while a firmware install runs
		if !ok {
			return
		}
		defer release()
		s.unlock()
		s.unlock = func() {}
		if s.hold() {
			return
		}
		// the USB status block says "finished" (finishStatus, above:
		// written, flushed and closed) before the card goes; the player
		// stays on its USB screen, safe to unplug (B1-T72)
		switch e := s.Eject(s.Mount); {
		case errors.Is(e, device.ErrNotEjected):
			s.Log.Warn("card unmounted, but not ejected: the player asks to eject it on the computer, though it's safe to unplug", "err", e)
		case e != nil:
			s.Log.Warn("eject failed", "err", e)
		default:
			s.Log.Info("card ejected: the player stays on its USB screen, safe to unplug", "mount", s.Mount)
		}
	}
}

// hold holds the card for a scheduled briefing due within
// briefing.HoldFor (DB-T07): the status block says so (Held, with the
// time), then the card is unmounted (flushed, safe to unplug) but not
// ejected, so the scheduler can mount it again at the time and eject it
// after the delivery. The firmware takes an eject but not a load: an
// ejected card can't be written again until it's plugged in again.
func (s *Session) hold() bool {
	sch := s.Deps.BriefingSchedule
	if sch == nil {
		return false
	}
	sch.Release(s.Dev.ID) // a card held before and plugged in again
	next := sch.Next()
	if next.IsZero() || next.Sub(s.Now()) > briefing.HoldFor {
		return false
	}
	at := next.Format("15:04")
	if b, _, _, err := usbstatus.Read(usbstatus.Path(s.Mount)); err == nil && b.State == usbstatus.Done {
		// the time first: the player shows the first HH:MM, and a long
		// message (a firmware update, failures) is cut at the end
		b.State, b.Message = usbstatus.Held, short("Briefing at "+at+". "+b.Message)
		usbstatus.Open(s.Mount).Finish(b)
	}
	dev, err := s.Unmount(s.Mount)
	if err != nil {
		s.Log.Warn("card not held for the scheduled briefing: ejected instead (the briefing goes on it when it's plugged in again)", "err", err)
		return false
	}
	sch.Hold(s.Dev.ID, dev)
	s.Log.Info("card unmounted (safe to unplug), not ejected: the scheduled briefing at "+at+" mounts it again, then ejects it",
		"mount", s.Mount, "dev", dev)
	return true
}

// Summary is one line on how a sync ended, for the list of cards (B1-T54).
func Summary(res *Result, err error) string {
	switch {
	case errors.Is(err, ErrStopped):
		return "stopped; the next sync carries on"
	case err != nil:
		msg := err.Error()
		if p := ProblemOf(err); p != nil {
			msg = p.Cause.Label()
		}
		if len(msg) > 80 {
			msg = msg[:77] + "…"
		}
		return "failed: " + msg
	case res == nil:
		return "done"
	}
	out := fmt.Sprintf("added %d, removed %d", res.Added+res.Replaced, res.Removed)
	if res.Episodes > 0 {
		out += fmt.Sprintf(", %d episode%s", res.Episodes, map[bool]string{true: "", false: "s"}[res.Episodes == 1])
	}
	if res.Failed > 0 {
		out += fmt.Sprintf(", %d failed", res.Failed)
	}
	if n := len(res.Warnings); n > 0 {
		out += fmt.Sprintf(", %d warning%s", n, map[bool]string{true: "", false: "s"}[n == 1])
	}
	return out
}

// NewLogger opens the log file (append) and returns a logger that also writes to extra.
func NewLogger(extra io.Writer) (*slog.Logger, func(), error) {
	dir := config.LogDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "quaver.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, nil, err
	}
	var w io.Writer = f
	if extra != nil {
		w = io.MultiWriter(f, extra)
	}
	w = config.HideLoginsIn(w) // SET-T01: a paid feed's token, in whatever error has the URL
	return slog.New(slog.NewTextHandler(w, nil)), func() { f.Close() }, nil
}

// LogPath is the main log file.
func LogPath() string { return filepath.Join(config.LogDir(), "quaver.log") }
