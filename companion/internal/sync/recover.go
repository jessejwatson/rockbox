// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"errors"
	"os"
	"path"
	"sort"
	"strings"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/podcast"
)

// B1-T71: a card unplugged without ejecting can leave state.json cut short
// (FAT repaired by fsck, or a write that never reached the card). Saves
// are flushed (config.WriteAtomic) and keep the copy before as
// state.json.bak, which a damaged state.json is read from. With both
// damaged, the sync carries on with an empty state and rebuilds it by
// adopting what's already on the card, rather than downloading it all
// again:
//
//   - songs, at the path the plan gives them, the size the server gives
//     for an original (any size for a transcode: its planned path has the
//     transcode's extension), with their .lrc and the album's cover.jpg;
//   - episodes, at the path the plan gives them; the player's
//     podcasts.state says which were played (played=1), including those a
//     sync removed while it still lists them;
//   - playlists and favourites start without a base, as on the first sync
//     after B1-T13: nothing missing from the player's files is taken as
//     removed.
//
// The damaged files are moved aside (state.json.broken-<time>) and the
// result warns, as a card problem.

// loadState reads the card's state, from the backup or rebuilt (see above).
func (s *Session) loadState() error {
	st, ld, err := device.LoadStateFrom(s.Mount)
	switch {
	case errors.Is(err, device.ErrStateDamaged):
		s.rebuild = true
		s.Log.Warn("state.json and its backup are damaged: rebuilding it from the files on the card", "err", err)
	case err != nil:
		return err
	case ld.Damaged != nil:
		s.Log.Warn("state.json is damaged: using its backup, state.json.bak (the copy before the last save)", "err", ld.Damaged)
	}
	s.State = st
	if s.DryRun || (ld.Damaged == nil && ld.BackupDamaged == nil) {
		return nil
	}
	moved, merr := device.MoveDamagedState(s.Mount, ld, s.Now())
	if merr != nil {
		return merr // read-only (the kernel remounts a damaged FAT so): a card problem
	}
	s.Log.Info("damaged state files moved aside", "files", strings.Join(moved, ", "))
	if s.rebuild {
		var names []string
		for _, m := range moved {
			names = append(names, rel(m, s.Mount))
		}
		s.Result.Warnings = append(s.Result.Warnings, &Problem{Cause: CauseCard,
			Message: "the card's record of what Quaver put on it (.quaver/state.json) was damaged, as when the player is " +
				"unplugged without ejecting it",
			Detail: "moved aside as " + strings.Join(names, ", "),
			Next: "Nothing to do: this sync rebuilt it from the files on the card, without downloading them again. " +
				"Eject the player before unplugging it."})
	}
	return nil
}

// restoreDevice writes device.yaml back from its backup, which Open read
// because device.yaml was damaged; the damaged one is moved aside.
func (s *Session) restoreDevice() error {
	p := config.DevicePath(s.Mount)
	s.Log.Warn("device.yaml is damaged: using its backup, device.yaml.bak (the copy before the last save)")
	if s.DryRun {
		return nil
	}
	if _, err := os.Stat(p); err == nil {
		moved, err := config.MoveAside(p, s.Now())
		if err != nil {
			return err
		}
		s.Log.Info("damaged device.yaml moved aside", "file", moved)
	}
	return s.Dev.Save(s.Mount)
}

// adoptCard is the first step of a rebuild: the songs the server would
// sync (libraries, playlists, its favourites) that are on the card already
// are adopted, so the merges of the player's playlists and favourites know
// them.
func (s *Session) adoptCard(ctx context.Context) error {
	s.Progress(Event{Phase: "plan"})
	saved := s.favSongs
	defer func() { s.favSongs = saved }()
	if s.Dev.Favourites {
		starred, err := s.Client.Starred(ctx)
		if err != nil {
			return err
		}
		s.favSongs = starred
	}
	wanted, _, _, err := s.buildWanted(ctx)
	if err != nil {
		return err
	}
	s.assignPaths(wanted)
	s.adoptSongs(wanted)
	return nil
}

// adoptSongs records the wanted songs already on the card as Quaver's, in a
// rebuild: at their planned path, and the server's size for an original.
func (s *Session) adoptSongs(wanted map[string]*Item) {
	if !s.rebuild {
		return
	}
	ids := make([]string, 0, len(wanted))
	for id := range wanted {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var n, lrc, covers int
	var bytes int64
	for _, id := range ids {
		it := wanted[id]
		if _, ok := s.State.Songs[id]; ok || it.Path == "" {
			continue
		}
		fi, err := os.Stat(s.abs(it.Path))
		if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			continue
		}
		if it.Format == "" && fi.Size() != it.Song.Size {
			s.Log.Info("rebuild: a file at a song's path isn't that song (another size): downloaded again", "path", it.Path,
				"size", fi.Size(), "server_size", it.Song.Size)
			continue
		}
		so := it.Song
		st := device.SongState{Path: it.Path, Size: fi.Size(), Suffix: it.Ext, SrcSize: so.Size, SrcSuffix: so.Suffix,
			Profile: it.Profile, Artist: so.Artist, AlbumArtist: so.AlbumArtist, Album: so.Album, Title: so.Title, AlbumID: so.AlbumID, Source: it.Source}
		if l := strings.TrimSuffix(it.Path, path.Ext(it.Path)) + ".lrc"; exists(s.abs(l)) {
			st.Lyrics = l
			lrc++
		}
		if c := path.Join(path.Dir(it.Path), "cover.jpg"); so.AlbumID != "" && s.State.AlbumsArt[so.AlbumID] == "" && exists(s.abs(c)) {
			s.State.AlbumsArt[so.AlbumID] = c
			covers++
		}
		s.State.Songs[id] = st
		n++
		bytes += fi.Size()
	}
	if n > 0 {
		s.Log.Info("rebuild: songs already on the card adopted", "songs", n, "size", HumanBytes(bytes), "lyrics", lrc, "covers", covers)
	}
}

// adoptEpisode records an episode already on the card at its planned path
// as Quaver's, in a rebuild, and says whether it did. One not on the card
// that the player played (podcasts.state) was removed as played: it's
// remembered as such, so it isn't downloaded again.
func (s *Session) adoptEpisode(it *Item, marks *podcast.State) bool {
	if !s.rebuild {
		return false
	}
	ref := it.Episode
	fi, err := os.Stat(s.abs(it.Path))
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		if marks != nil && marks.Played("/"+it.Path) && s.State.PodcastsPlayed[ref.Key].IsZero() {
			s.State.PodcastsPlayed[ref.Key] = s.Now().UTC()
			s.Log.Info("rebuild: an episode played and removed before stays removed", "path", it.Path)
		}
		return false
	}
	s.State.Podcasts[ref.Key] = device.EpisodeState{Path: it.Path, Size: fi.Size(), Show: ref.Show, FeedURL: config.HideLogin(ref.FeedURL),
		GUID: ref.Episode.GUID, Title: ref.Episode.Title, Published: ref.Episode.Published}
	s.Log.Info("rebuild: episode already on the card adopted", "path", it.Path, "played", marks != nil && marks.Played("/"+it.Path))
	return true
}
