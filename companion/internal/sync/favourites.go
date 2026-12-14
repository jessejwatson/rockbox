// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"quaver/internal/playlist"
	"quaver/internal/subsonic"
)

// mergeFavourites merges the card's Favourites.m3u8 (likes on the player)
// with the server's starred songs, both ways.
//
// B1-T17: a star is checked. Navidrome answers "ok" to star for an id it
// doesn't have, so a star can be counted and never take effect; the
// starred songs are read again, and a song the server didn't star is a
// warning, not a count. It stays liked on the card but out of the base, so
// the next sync tries again. Every star and unstar is logged, and so is a
// line that isn't a synced song.
func (s *Session) mergeFavourites(ctx context.Context) error {
	var devIDs []string
	file := filepath.Join(s.Mount, playlist.Dir, playlist.FavouritesFile)
	paths, err := playlist.Read(file)
	s.favOther = nil
	if err == nil {
		ix := s.pathIndex()
		devIDs = []string{}
		for _, p := range paths {
			if id, ok := ix[strings.ToLower(p)]; ok {
				devIDs = append(devIDs, id)
			} else {
				s.otherLike(p)
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	starred, err := s.Client.Starred(ctx)
	if err != nil {
		return err
	}
	byID := map[string]subsonic.Song{}
	var srvIDs []string
	for _, x := range starred {
		srvIDs = append(srvIDs, x.ID)
		byID[x.ID] = x
	}
	final, star, unstar := playlist.Merge(s.State.FavouritesBase, devIDs, srvIDs)
	if s.DryRun {
		s.Result.Starred += len(star)
		s.Result.Unstarred += len(unstar)
		s.favSongs = pick(final, byID)
		return nil
	}
	for _, id := range star {
		s.Log.Info("favourites: liked on the player: starring", "id", id, "song", s.songName(id), "path", s.State.Songs[id].Path)
		if err := s.Client.Star(ctx, id); err != nil {
			return fmt.Errorf("star %s: %w", s.songName(id), err)
		}
	}
	for _, id := range unstar {
		s.Log.Info("favourites: unliked on the player: unstarring", "id", id, "song", s.songName(id), "path", s.State.Songs[id].Path)
		if err := s.Client.Unstar(ctx, id); err != nil {
			return fmt.Errorf("unstar %s: %w", s.songName(id), err)
		}
	}
	if len(star)+len(unstar) > 0 {
		// what the server did, not what it was asked
		if starred, err = s.Client.Starred(ctx); err != nil {
			return err
		}
		byID = map[string]subsonic.Song{}
		for _, x := range starred {
			byID[x.ID] = x
		}
	}
	for _, id := range star {
		if _, ok := byID[id]; ok {
			s.Result.Starred++ // added up: a redone merge has nothing left to send
			delete(s.unliked, id)
			continue
		}
		s.notStarred(id)
	}
	for _, id := range unstar {
		if _, ok := byID[id]; !ok {
			s.Result.Unstarred++
		} else {
			s.Log.Warn("favourites: unstarred, but the server still has it starred: it stays a favourite", "id", id, "song", s.songName(id))
			final = append(final, id) // the server wins
		}
	}
	s.favSongs = pick(final, byID)
	return nil
}

// notStarred records a song liked on the player that the server didn't
// star: a warning, and kept liked on the card for the next sync.
func (s *Session) notStarred(id string) {
	name := s.songName(id)
	s.Log.Warn("server problem: favourites: the server answered ok but didn't star the song; it stays liked on the player",
		"id", id, "song", name, "path", s.State.Songs[id].Path)
	if s.unliked == nil {
		s.unliked = map[string]bool{}
	}
	s.unliked[id] = true
	if s.kept == nil {
		s.kept = map[string]bool{}
	}
	s.kept[id] = true // on the card while it's liked there
	w := &Problem{Cause: CauseServer, Message: s.serverName() + " didn't star '" + name + "', liked on the player",
		Detail: "song id " + id,
		Next: "It stays liked on the player, and each sync tries again. Check that Quaver signs in to " + s.serverName() +
			" as your own user (Servers), and that the song is in its library.",
		key: "server|star|" + id}
	for _, x := range s.Result.Warnings { // a merge redone after a pause
		if x.key == w.key {
			return
		}
	}
	s.Result.Warnings = append(s.Result.Warnings, w)
}

// otherLike records a line in the card's Favourites.m3u8 that isn't a song
// Quaver synced (a file put on the card another way, or a path that
// doesn't match the one Quaver wrote): it can't be starred, so it's a
// warning. It stays in the file while the file is on the card, so the
// player keeps showing it liked.
func (s *Session) otherLike(p string) {
	if _, err := os.Stat(s.abs(p)); err != nil {
		s.Log.Warn("favourites: a liked song isn't on the card any more: left out", "path", p)
		return
	}
	s.Log.Warn("favourites: a liked song isn't one Quaver synced: not starred, kept on the player", "path", p)
	s.favOther = append(s.favOther, p)
	var w *Problem
	for _, x := range s.Result.Warnings {
		if x.key == "card|favourites-other" {
			w = x
		}
	}
	if w == nil {
		w = &Problem{Cause: CauseCard, key: "card|favourites-other", Example: p,
			Next: "Only songs Quaver put on the card can be starred in " + s.serverName() +
				". They stay liked on the player. If Quaver did put it there, please report it, with the log."}
		s.Result.Warnings = append(s.Result.Warnings, w)
	}
	n := len(s.favOther)
	w.Message = "1 song liked on the player isn't one Quaver synced, so it can't be starred"
	if n > 1 {
		w.Message = fmt.Sprintf("%d songs liked on the player aren't ones Quaver synced, so they can't be starred", n)
	}
	w.Detail = "first " + w.Example
}

// unconfirmed is the songs liked on the player that the server didn't
// star, in order: written to the card's Favourites.m3u8, not to the base.
func (s *Session) unconfirmed() []string {
	out := make([]string, 0, len(s.unliked))
	for id := range s.unliked {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// songName is "Artist – Title" of a song on the card, or its id.
func (s *Session) songName(id string) string {
	st, ok := s.State.Songs[id]
	if !ok {
		return id
	}
	return songTitle(subsonic.Song{Artist: st.Artist, Title: st.Title})
}

// pick is the songs of ids the server has, in order.
func pick(ids []string, byID map[string]subsonic.Song) []subsonic.Song {
	var out []subsonic.Song
	for _, id := range ids {
		if x, ok := byID[id]; ok {
			out = append(out, x)
		}
	}
	return out
}
