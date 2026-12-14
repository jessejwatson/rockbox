// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"quaver/internal/device"
	"quaver/internal/playlist"
	"quaver/internal/subsonic"
)

// B1-T13: playlist edits made on the player go back to the server.
//
// The player adds songs to a playlist's .m3u8 in Playlists/ (Add to
// Playlist) and writes new ones (New Playlist…). Before planning, each
// synced server playlist is merged three ways (the base in state.json, the
// card's file, the server) and the player's additions and removals are sent
// with updatePlaylist; a new file on the card is created on the server with
// createPlaylist. The plan then reads the playlists back from the server
// and writes the files as before, so the card follows the server's order
// with the player's additions at the end.

// syncsPlaylist reports whether this card syncs a server playlist.
func (s *Session) syncsPlaylist(p subsonic.Playlist) bool {
	switch s.Dev.Playlists.Mode {
	case "none":
		return false
	case "selected":
		if s.State.PlaylistBases[p.ID].Created {
			return true
		}
		for _, n := range s.Dev.Playlists.Include {
			if strings.EqualFold(n, p.Name) {
				return true
			}
		}
		return false
	}
	return true
}

// PlaylistError is a server's error for a playlist edit sent from the
// player: Classify says which playlist, and how to get past it.
type PlaylistError struct {
	Name    string // the playlist
	Created bool   // createPlaylist, not updatePlaylist
	Err     error
}

func (e *PlaylistError) Error() string {
	if e.Created {
		return fmt.Sprintf("create playlist %s: %v", e.Name, e.Err)
	}
	return fmt.Sprintf("update playlist %s: %v", e.Name, e.Err)
}
func (e *PlaylistError) Unwrap() error { return e.Err }

// mergePlaylists sends the player's playlist edits to the server.
func (s *Session) mergePlaylists(ctx context.Context) error {
	all, err := s.Client.Playlists(ctx)
	if err != nil {
		return err
	}
	ix := s.pathIndex()
	// the files in Playlists/ that are the companion's, not new ones
	known := map[string]bool{strings.ToLower(playlist.FavouritesFile): true}
	for file := range s.State.Playlists {
		known[strings.ToLower(file)] = true
	}
	for _, b := range s.State.PlaylistBases {
		known[strings.ToLower(b.File)] = true
	}
	servers := map[string]subsonic.Playlist{} // by file
	for _, p := range all {
		servers[strings.ToLower(playlistFile(p.Name))] = p
	}
	for _, p := range all {
		if !s.syncsPlaylist(p) {
			continue
		}
		file := playlistFile(p.Name)
		known[strings.ToLower(file)] = true
		base, has := s.State.PlaylistBases[p.ID]
		if has && base.File != "" {
			file = base.File // renamed on the server: the edits are in the old file
		}
		dev, err := s.readPlaylist(file, ix)
		if err != nil {
			return err
		}
		if dev == nil {
			continue // no file: nothing changed on the player
		}
		full, err := s.Client.Playlist(ctx, p.ID)
		if err != nil {
			return fmt.Errorf("playlist %s: %w", p.Name, err)
		}
		var srv []string
		for _, e := range full.Entry {
			srv = append(srv, e.ID)
		}
		var b []string // nil: no base yet, the server's list is the base
		if has {
			b = append([]string{}, base.Songs...)
		}
		m := playlist.MergeList(b, dev, srv)
		if !m.Changed() {
			continue
		}
		s.Log.Info("playlist edited on the player", "playlist", p.Name, "add", len(m.Add), "remove", len(m.Remove), "dry_run", s.DryRun)
		if !s.DryRun {
			if err := s.Client.UpdatePlaylist(ctx, p.ID, m.Add, m.Remove); err != nil {
				if notYours(err) {
					s.refuse(p.ID, p.Name, false, dev, err)
					continue
				}
				return &PlaylistError{Name: p.Name, Err: err}
			}
		}
		s.Result.Playlists++ // a redone merge finds nothing left to send
	}
	return s.createPlaylists(ctx, known, servers, ix)
}

// createPlaylists creates the playlists made on the player (new files in
// Playlists/) on the server; they're synced from then on.
func (s *Session) createPlaylists(ctx context.Context, known map[string]bool, servers map[string]subsonic.Playlist, ix map[string]string) error {
	ents, err := os.ReadDir(filepath.Join(s.Mount, playlist.Dir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range ents {
		file := e.Name()
		if e.IsDir() || strings.HasPrefix(file, ".") || !strings.EqualFold(path.Ext(file), ".m3u8") || known[strings.ToLower(file)] {
			continue
		}
		name := strings.TrimSuffix(file, path.Ext(file))
		if p, ok := servers[strings.ToLower(file)]; ok {
			s.Log.Warn("a playlist made on the player has the name of a server playlist this card doesn't sync: not sent",
				"file", file, "server_playlist", p.Name)
			continue
		}
		ids, err := s.readPlaylist(file, ix)
		if err != nil {
			return err
		}
		ids = unique(ids)
		if len(ids) == 0 {
			s.Log.Warn("a playlist made on the player has no synced songs: not sent", "file", file)
			continue
		}
		s.Log.Info("playlist made on the player", "playlist", name, "songs", len(ids), "dry_run", s.DryRun)
		if !s.DryRun {
			p, err := s.Client.CreatePlaylist(ctx, name, ids)
			if err != nil {
				if notYours(err) {
					s.refuse("", name, true, ids, err) // the file isn't touched: the next sync tries again
					continue
				}
				return &PlaylistError{Name: name, Created: true, Err: err}
			}
			// tracked from now on; saved at once, so it isn't created twice
			s.State.PlaylistBases[p.ID] = device.PlaylistBase{Name: p.Name, File: file, Songs: ids, Created: true}
			s.State.Playlists[file] = path.Join(playlist.Dir, file)
			s.saveState(true)
		}
		s.Result.Playlists++
	}
	return nil
}

// notYours reports whether the server refused a playlist edit because the
// user isn't allowed (Navidrome: only a playlist's owner can change it).
func notYours(err error) bool {
	var ae *subsonic.APIError
	return errors.As(err, &ae) && ae.Code == 50
}

// refuse skips a playlist the server won't let the user change: the rest
// of the sync carries on, its file and base stay as they are (so the
// player's edits aren't lost), and the result warns. Each later sync
// tries again.
func (s *Session) refuse(id, name string, created bool, songs []string, err error) {
	s.Log.Warn("server problem: playlist edit refused; the player's changes are kept", "playlist", name, "created", created, "err", err)
	if id != "" {
		if s.refused == nil {
			s.refused = map[string]bool{}
		}
		s.refused[id] = true
	}
	if s.kept == nil {
		s.kept = map[string]bool{}
	}
	for _, x := range songs {
		s.kept[x] = true
	}
	w := &Problem{Cause: CauseServer, Message: s.serverName() + " won't let you edit '" + name + "' (it isn't yours)",
		Next: "Your changes are kept on the player. Make the playlist yours in " + s.serverName() + " to send them; each sync tries again.",
		key:  "server|playlist|" + name}
	if created {
		w.Message = s.serverName() + " won't let you create the playlist '" + name + "'"
		w.Next = "It's kept on the player; each sync tries again."
	}
	for _, x := range s.Result.Warnings { // a merge redone after a pause
		if x.key == w.key {
			return
		}
	}
	s.Result.Warnings = append(s.Result.Warnings, w)
}

func (s *Session) serverName() string {
	if n := s.where().Name; n != "" {
		return n
	}
	return "the server"
}

// readPlaylist reads a playlist file in Playlists/ as song ids; nil if
// there's no file. Lines that aren't synced songs are logged and left out.
func (s *Session) readPlaylist(file string, ix map[string]string) ([]string, error) {
	paths, err := playlist.Read(s.abs(path.Join(playlist.Dir, file)))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, p := range paths {
		if id, ok := ix[strings.ToLower(p)]; ok {
			ids = append(ids, id)
		} else {
			s.Log.Warn("a playlist line isn't a synced song: left out", "file", file, "path", p)
		}
	}
	return ids, nil
}

func unique(xs []string) []string {
	seen := map[string]bool{}
	out := xs[:0:0]
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}
