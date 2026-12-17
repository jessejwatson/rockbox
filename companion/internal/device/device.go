// SPDX-License-Identifier: GPL-2.0-or-later

// Package device finds mounted cards, and manages the on-card state file and lock.
package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	gosync "sync"
	"syscall"
	"time"

	"quaver/internal/config"
)

// Card is a candidate mount.
type Card struct {
	Mount      string
	Managed    bool // has .quaver/device.yaml
	HasRockbox bool // has .rockbox/
	FSType     string
	Firmware   string // .rockbox/quaver.version, if present
}

// Roots returns the mount roots to watch on this OS.
func Roots(extra []string) []string {
	var r []string
	if runtime.GOOS == "darwin" {
		r = append(r, "/Volumes")
	} else {
		u := os.Getenv("USER")
		if cu, err := user.Current(); err == nil && u == "" {
			u = cu.Username
		}
		r = append(r, "/run/media/"+u, "/media/"+u, "/media")
	}
	return append(r, extra...)
}

// Inspect describes a mount.
func Inspect(mount string) Card {
	c := Card{Mount: mount}
	_, err := os.Stat(config.DevicePath(mount))
	c.Managed = err == nil
	if fi, err := os.Stat(filepath.Join(mount, ".rockbox")); err == nil && fi.IsDir() {
		c.HasRockbox = true
	}
	c.FSType, _ = FSType(mount)
	c.Firmware = FirmwareVersion(mount)
	return c
}

// FirmwareVersion reads .rockbox/quaver.version.
func FirmwareVersion(mount string) string {
	b, err := os.ReadFile(filepath.Join(mount, ".rockbox", "quaver.version"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Detect lists cards (managed or with .rockbox/) directly under the roots.
func Detect(roots []string) []Card {
	seen := map[string]bool{}
	var out []Card
	for _, root := range roots {
		ents, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range ents {
			m := filepath.Join(root, e.Name())
			if seen[m] {
				continue
			}
			if fi, err := os.Stat(m); err != nil || !fi.IsDir() {
				continue
			}
			seen[m] = true
			c := Inspect(m)
			if c.Managed || c.HasRockbox {
				out = append(out, c)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	return out
}

// FSWarning returns a warning and the format command if the filesystem isn't FAT32.
func FSWarning(fstype string) string {
	switch strings.ToLower(fstype) {
	case "", "vfat", "msdos", "fat32", "fat":
		return ""
	}
	cmd := "sudo mkfs.vfat -F 32 -n QUAVER /dev/sdX1   (find the device with lsblk)"
	if runtime.GOOS == "darwin" {
		cmd = "diskutil eraseDisk FAT32 QUAVER MBRFormat /dev/diskN   (find it with diskutil list)"
	}
	return fmt.Sprintf("This card is %s. Rockbox needs FAT32. Back up the card, then format it yourself with:\n  %s\nQuaver never formats cards automatically.", fstype, cmd)
}

// ---- lock ----

// ErrLocked means another sync holds the lock.
var ErrLocked = errors.New("another sync is running on this card")

// StaleAfter is how long a lock from another computer lasts without being
// refreshed before it's considered stale. A holder refreshes its lock every
// LockRefresh, so a live sync's lock never gets that old. A lock held by a
// live process on this computer is never taken over, however old (B1-T09:
// beta.66 replaced a live lock after an hour, and the second sync deleted
// .quaver/tmp under the first one's downloads).
var StaleAfter = time.Hour

// LockRefresh is how often a holder refreshes its lock's time.
var LockRefresh = 5 * time.Minute

// LockInfo is the content of the sync lock: who holds it and since when.
type LockInfo struct {
	PID   int       `json:"pid"`
	Host  string    `json:"host"`
	Time  time.Time `json:"time"`            // last refreshed (older versions: taken)
	Since time.Time `json:"since,omitempty"` // when it was taken
}

// Taken is when the lock was taken (Since, or Time for older versions).
func (li *LockInfo) Taken() time.Time {
	if !li.Since.IsZero() {
		return li.Since
	}
	return li.Time
}

// ReadLock returns the lock's holder, or nil if the card isn't locked.
// A lock without readable content reports its file time.
func ReadLock(mount string) *LockInfo {
	p := LockPath(mount)
	fi, err := os.Stat(p)
	if err != nil {
		return nil
	}
	var li LockInfo
	if b, err := os.ReadFile(p); err != nil || json.Unmarshal(b, &li) != nil || li.Time.IsZero() {
		li.Time = fi.ModTime()
	}
	return &li
}

// LockPath is .quaver/sync.lock.
func LockPath(mount string) string { return filepath.Join(mount, ".quaver", "sync.lock") }

// Lock creates the sync lock and keeps it fresh until unlock. A lock is
// replaced only if its process is gone (this computer), or it's from
// another computer and hasn't been refreshed for StaleAfter.
func Lock(mount string) (unlock func(), err error) {
	p := LockPath(mount)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	now := time.Now().UTC()
	mine := LockInfo{PID: os.Getpid(), Host: host, Time: now, Since: now}
	info, _ := json.Marshal(mine)
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			f.Write(info)
			f.Sync()
			f.Close()
			return holdLock(p, mine), nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		li := ReadLock(mount)
		if li == nil {
			continue // released meanwhile
		}
		if !replaceable(li, host) {
			return nil, fmt.Errorf("%w (pid %d on %s since %s)", ErrLocked, li.PID, li.Host, li.Taken().Local().Format(time.Kitchen))
		}
		os.Remove(p)
	}
	return nil, ErrLocked
}

// replaceable reports whether a lock may be taken over.
func replaceable(li *LockInfo, host string) bool {
	if li.Host == host && li.PID > 0 {
		return li.PID != os.Getpid() && !processAlive(li.PID) // never a live one
	}
	return time.Since(li.Time) >= StaleAfter // another computer, or no pid: by age
}

// holdLock refreshes the lock until the returned unlock, which removes it
// only if it's still ours.
func holdLock(p string, mine LockInfo) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	ours := func() bool {
		var li LockInfo
		b, err := os.ReadFile(p)
		return err == nil && json.Unmarshal(b, &li) == nil && li.PID == mine.PID && li.Host == mine.Host && li.Since.Equal(mine.Since)
	}
	every := LockRefresh // read here, not in the goroutine: tests change it (B1-T73)
	go func() {
		defer close(done)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if !ours() {
					return
				}
				li := mine
				li.Time = time.Now().UTC()
				b, _ := json.Marshal(li)
				tmp := p + ".refresh"
				if os.WriteFile(tmp, b, 0o644) == nil {
					if config.RenameReplace(tmp, p) != nil {
						os.Remove(tmp)
					}
				}
			}
		}
	}()
	var once gosync.Once
	return func() {
		once.Do(func() {
			close(stop)
			<-done
			if ours() {
				os.Remove(p)
			}
		})
	}
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// ---- state ----

// SongState is one managed song.
type SongState struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Suffix    string `json:"suffix"`
	SrcSize   int64  `json:"src_size"`
	SrcSuffix string `json:"src_suffix"`
	Profile   string `json:"profile"`
	Artist    string `json:"artist"`
	// AlbumArtist is the album artist tag (KM-T03: Kids Mode names an
	// album by it); "" before, or for a song without one.
	AlbumArtist string `json:"album_artist,omitempty"`
	Album       string `json:"album"`
	Title       string `json:"title"`
	AlbumID     string `json:"album_id"`
	Source      string `json:"source"` // library | playlist | favourite | fill
	Lyrics      string `json:"lyrics,omitempty"`
}

// State is .quaver/state.json.
type State struct {
	Version          int                  `json:"version"`
	DeviceID         string               `json:"device_id"`
	Server           string               `json:"server"`
	LastSync         time.Time            `json:"last_sync"`
	TranscodeProfile string               `json:"transcode_profile"`
	Songs            map[string]SongState `json:"songs"`
	AlbumsArt        map[string]string    `json:"albums_art"`
	Playlists        map[string]string    `json:"playlists"`
	FavouritesBase   []string             `json:"favourites_base"`
	// PlaylistBases are the server playlists as last synced, by server
	// playlist id: the base of the three-way merge that sends playlist
	// edits made on the player back to the server (B1-T13). A state from
	// before B1-T13 has none: the first sync takes the server's list as the
	// base (nothing missing from the card's file is taken as removed).
	PlaylistBases map[string]PlaylistBase `json:"playlist_bases,omitempty"`
	// Podcasts are the episodes Quaver put in /Podcasts, by episode key
	// (podcast.Key): the only files there it ever changes (B1-T40).
	Podcasts map[string]EpisodeState `json:"podcasts,omitempty"`
	// PodcastArt is each show folder's cover.jpg, by folder.
	PodcastArt map[string]ShowArt `json:"podcast_art,omitempty"`
	// PodcastText is each show folder's show.txt, by folder (B1-T59).
	PodcastText map[string]TextFile `json:"podcast_text,omitempty"`
	// PodcastsPlayed are episodes removed because they were played (by
	// key, when): not downloaded again while the feed still lists them.
	PodcastsPlayed map[string]time.Time `json:"podcasts_played,omitempty"`
	// Briefing is the Daily Briefing on the card (DB-T03), nil for none:
	// one episode in /Podcasts/Daily Briefing, replaced by the next.
	Briefing *BriefingState `json:"briefing,omitempty"`
	// Sounds are the sounds Quaver put in /Sounds, by id: with
	// credits.txt (SoundsFiles), the only files there it changes
	// (SFS-T02).
	Sounds      map[string]SoundState `json:"sounds,omitempty"`
	SoundsFiles []string              `json:"sounds_files,omitempty"`
}

// SoundState is one sound on the card.
type SoundState struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Credit  string `json:"credit"`
	// From is the computer whose own folder it came from; "" for the
	// sounds every computer has. Only that computer replaces it, or takes
	// its absence from the folder as deleted.
	From string `json:"from,omitempty"`
}

// BriefingState is the Daily Briefing episode Quaver put on the card, and
// the files beside it, each "" for none. Like an episode's, they're the
// only files there Quaver changes.
type BriefingState struct {
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	Covers   string    `json:"covers"` // the day it's about, YYYY-MM-DD
	Made     time.Time `json:"made"`
	Sum      string    `json:"sum"` // of what was said and how (a briefing the same is not spoken again)
	Notes    string    `json:"notes,omitempty"`
	Chapters string    `json:"chapters,omitempty"`
	Cover    string    `json:"cover,omitempty"`
	Engine   string    `json:"engine,omitempty"`
	Voice    string    `json:"voice,omitempty"`
	// After is a checksum of the settings what plays after it was picked
	// with (DB-T17): other settings, and a sync that keeps the briefing
	// picks again.
	After string `json:"after,omitempty"`
}

// EpisodeState is one podcast episode on the card.
type EpisodeState struct {
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Show      string    `json:"show"`
	FeedURL   string    `json:"feed_url"`
	GUID      string    `json:"guid"`
	Title     string    `json:"title"`
	Published time.Time `json:"published"`
	// Notes is the episode's show-notes sidecar (B1-T59), "" for none, and
	// NotesSum a checksum of what was written to it
	Notes    string `json:"notes,omitempty"`
	NotesSum string `json:"notes_sum,omitempty"`
	// Chapters is the episode's chapters sidecar (B1-T61), "" for none,
	// ChaptersSum a checksum of what was written to it, and ChaptersFrom
	// its source: "json <url>", "id3" or "notes".
	Chapters     string `json:"chapters,omitempty"`
	ChaptersSum  string `json:"chapters_sum,omitempty"`
	ChaptersFrom string `json:"chapters_from,omitempty"`
	// ChaptersID3 is what the audio's ID3 tag held when it was read:
	// "yes" (CHAP frames), "no", or "" not read since it was downloaded.
	ChaptersID3 string `json:"chapters_id3,omitempty"`
}

// TextFile is a text file Quaver wrote, and a checksum of its content
// (rewritten only when that changes).
type TextFile struct {
	Path string `json:"path"`
	Sum  string `json:"sum"`
}

// ShowArt is a show folder's cover.jpg and the artwork it was made from.
type ShowArt struct {
	Path  string `json:"path"`
	Image string `json:"image"`
}

// PlaylistBase is a server playlist as last synced.
type PlaylistBase struct {
	Name  string   `json:"name"`
	File  string   `json:"file"`  // in Playlists/
	Songs []string `json:"songs"` // song ids in the card's file, in order
	// Created: the player made it ("New Playlist…") and a sync created it
	// on the server, so it's synced even when only selected ones are.
	Created bool `json:"created,omitempty"`
}

// StatePath is .quaver/state.json.
func StatePath(mount string) string { return filepath.Join(mount, ".quaver", "state.json") }

// LoadState reads state.json; a missing file yields an empty state. A
// damaged one (B1-T71) is read from state.json.bak; with both damaged it's
// ErrStateDamaged.
func LoadState(mount string) (*State, error) {
	s, _, err := LoadStateFrom(mount)
	return s, err
}

// ErrStateDamaged is state.json and its backup both damaged: the sync
// rebuilds it from the files on the card.
var ErrStateDamaged = errors.New("state.json is damaged (cut short or garbled, as when a card is unplugged without ejecting it)")

// StateLoad is how LoadStateFrom read the state.
type StateLoad struct {
	// From is the file read: StatePath, its backup, or "" (neither is
	// there: a card not synced yet, or both damaged).
	From string
	// Damaged is state.json's problem when it couldn't be used, and
	// BackupDamaged the backup's.
	Damaged, BackupDamaged error
}

// LoadStateFrom reads state.json, or its backup (state.json.bak, the copy
// before the last save) when state.json is damaged or missing: a save that
// stopped between its two renames leaves only the backup. With both
// damaged, the state is empty and the error ErrStateDamaged; other errors
// (the card can't be read) are returned as they are.
func LoadStateFrom(mount string) (*State, StateLoad, error) {
	p := StatePath(mount)
	var ld StateLoad
	s, err := readState(p)
	switch {
	case err == nil:
		ld.From = p
		return s, ld, nil
	case !os.IsNotExist(err) && !errors.Is(err, errBadState):
		return nil, ld, err
	case !os.IsNotExist(err):
		ld.Damaged = err
	}
	bs, berr := readState(config.BackupPath(p))
	switch {
	case berr == nil:
		ld.From = config.BackupPath(p)
		return bs, ld, nil
	case !os.IsNotExist(berr) && !errors.Is(berr, errBadState):
		return nil, ld, berr
	case !os.IsNotExist(berr):
		ld.BackupDamaged = berr
	}
	if ld.Damaged == nil && ld.BackupDamaged == nil {
		return newState(&State{Version: 1}), ld, nil // a card not synced yet
	}
	return newState(&State{Version: 1}), ld, fmt.Errorf("%w: %v", ErrStateDamaged, firstErr(ld.Damaged, ld.BackupDamaged))
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// errBadState is a state file that isn't one: empty, cut short, garbled.
var errBadState = errors.New("not a state file")

// readState reads one state file.
func readState(p string) (*State, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	s := &State{Version: 1}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", errBadState, filepath.Base(p), err)
	}
	return newState(s), nil
}

// newState fills the maps a state file may not have.
func newState(s *State) *State {
	if s.Songs == nil {
		s.Songs = map[string]SongState{}
	}
	if s.AlbumsArt == nil {
		s.AlbumsArt = map[string]string{}
	}
	if s.Playlists == nil {
		s.Playlists = map[string]string{}
	}
	if s.PlaylistBases == nil {
		s.PlaylistBases = map[string]PlaylistBase{}
	}
	if s.Podcasts == nil {
		s.Podcasts = map[string]EpisodeState{}
	}
	if s.PodcastArt == nil {
		s.PodcastArt = map[string]ShowArt{}
	}
	if s.PodcastText == nil {
		s.PodcastText = map[string]TextFile{}
	}
	if s.PodcastsPlayed == nil {
		s.PodcastsPlayed = map[string]time.Time{}
	}
	return s
}

// Save writes state.json atomically, keeping the copy before as
// state.json.bak (B1-T71). The state.json there is good: the sync loaded
// it, or moved a damaged one aside (MoveDamagedState) before its first
// save, so it isn't read again to check (it can be megabytes).
func (s *State) Save(mount string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteBackup(StatePath(mount), b, 0o644, nil)
}

// MoveDamagedState moves the damaged state files of a load aside
// (state.json.broken-<time>), so a save never keeps one as the backup, and
// returns their new names.
func MoveDamagedState(mount string, ld StateLoad, now time.Time) ([]string, error) {
	var moved []string
	for _, f := range []struct {
		p   string
		bad error
	}{{StatePath(mount), ld.Damaged}, {config.BackupPath(StatePath(mount)), ld.BackupDamaged}} {
		if f.bad == nil {
			continue
		}
		to, err := config.MoveAside(f.p, now)
		if err != nil {
			return moved, err
		}
		moved = append(moved, to)
	}
	return moved, nil
}

// ---- notify / eject ----

// Notify shows a desktop notification, if possible.
func Notify(title, msg string) {
	switch runtime.GOOS {
	case "darwin":
		script := fmt.Sprintf("display notification %q with title %q", msg, title)
		_ = exec.Command("osascript", "-e", script).Run()
	default:
		// B1-T55: a headless server has no desktop to show it: not tried
		// without a session bus or a display, and never waited on for
		// long (notify-send waits for a notification daemon that isn't
		// there). The log has it either way.
		if !HasDesktop(os.Getenv, fileExists) {
			return
		}
		if p, err := exec.LookPath("notify-send"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), NotifyTimeout)
			defer cancel()
			_ = exec.CommandContext(ctx, p, "--expire-time=10000", title, msg).Run()
		}
	}
}

// NotifyTimeout is the longest a notification is waited for.
var NotifyTimeout = 3 * time.Second

// HasDesktop reports whether a desktop notification can be shown on
// Linux: a display (X11 or Wayland), and a D-Bus session bus (its address,
// or the user bus at $XDG_RUNTIME_DIR/bus).
func HasDesktop(getenv func(string) string, exists func(string) bool) bool {
	if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	if getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}
	rt := getenv("XDG_RUNTIME_DIR")
	return rt != "" && exists(filepath.Join(rt, "bus"))
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
