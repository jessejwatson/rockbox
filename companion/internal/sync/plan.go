// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/subsonic"
)

// Item is a wanted song.
type Item struct {
	Song    subsonic.Song
	Source  string // library | playlist | favourite | fill
	Path    string
	Format  string // "" for original, else the stream format
	Ext     string
	Profile string
	EstSize int64
	Reason  string // why it's in Add or Replace (see diff)
}

// Plan is the result of planning.
type Plan struct {
	Wanted      map[string]*Item
	Add         []*Item
	Replace     []*Item
	Remove      []string
	AddBytes    int64
	RemoveBytes int64
	Playlists   map[string][]string // file name -> song ids
	Favourites  []string            // favourite song ids (merged)
	FillDropped int
	Free        uint64
	Reserve     uint64
	Reasons     map[string]int // Add/Replace counts by Item.Reason
}

// ErrNoSpace is returned when the plan doesn't fit.
var ErrNoSpace = errors.New("not enough space on the card")

var lossless = map[string]bool{"flac": true, "wav": true, "aiff": true, "aif": true, "alac": true, "ape": true, "wv": true, "dsf": true}

func isLossless(s subsonic.Song) bool {
	suf := strings.ToLower(s.Suffix)
	return lossless[suf] || (suf == "m4a" && (strings.Contains(strings.ToLower(s.ContentType), "alac") || s.BitRate > 500))
}

// profileFor decides how a song is fetched.
func profileFor(d *config.Device, s subsonic.Song) (format, ext, profile string, est int64) {
	t := d.Transcode
	if t.Format == "original" || (t.LosslessOnly && !isLossless(s)) {
		return "", strings.ToLower(s.Suffix), "original", s.Size
	}
	return t.Format, t.Format, fmt.Sprintf("%s-%d", t.Format, t.Bitrate), int64(float64(t.Bitrate) * 1000 / 8 * float64(s.Duration) * 1.05)
}

// ProfileName summarises the transcode setting.
func ProfileName(d *config.Device) string {
	if d.Transcode.Format == "original" {
		return "original"
	}
	p := fmt.Sprintf("%s-%d", d.Transcode.Format, d.Transcode.Bitrate)
	if d.Transcode.LosslessOnly {
		p += "-lossless-only"
	}
	return p
}

func (s *Session) newItem(song subsonic.Song, source string) *Item {
	f, ext, prof, est := profileFor(s.Dev, song)
	if ext == "" {
		ext = "bin"
	}
	return &Item{Song: song, Source: source, Format: f, Ext: ext, Profile: prof, EstSize: est}
}

// buildWanted collects library, playlist, favourite songs.
func (s *Session) buildWanted(ctx context.Context) (map[string]*Item, map[string][]string, error) {
	c := s.Client
	wanted := map[string]*Item{}
	addSong := func(song subsonic.Song, source string) {
		if _, ok := wanted[song.ID]; !ok && song.ID != "" {
			wanted[song.ID] = s.newItem(song, source)
		}
	}
	for _, lib := range s.Dev.Libraries {
		songs, err := c.LibrarySongs(ctx, lib)
		if err != nil {
			return nil, nil, fmt.Errorf("library %s: %w", lib, err)
		}
		for _, song := range songs {
			addSong(song, "library")
		}
	}
	pls := map[string][]string{}
	if s.Dev.Playlists.Mode != "none" {
		all, err := c.Playlists(ctx)
		if err != nil {
			return nil, nil, err
		}
		inc := map[string]bool{}
		for _, n := range s.Dev.Playlists.Include {
			inc[strings.ToLower(n)] = true
		}
		for _, p := range all {
			if s.Dev.Playlists.Mode == "selected" && !inc[strings.ToLower(p.Name)] {
				continue
			}
			full, err := c.Playlist(ctx, p.ID)
			if err != nil {
				return nil, nil, fmt.Errorf("playlist %s: %w", p.Name, err)
			}
			var ids []string
			for _, e := range full.Entry {
				addSong(e, "playlist")
				ids = append(ids, e.ID)
			}
			pls[playlistFile(p.Name)] = ids
		}
	}
	for _, song := range s.favSongs {
		addSong(song, "favourite")
	}
	return wanted, pls, nil
}

// assignPaths gives each item a unique (case-insensitive) path, preferring
// the path already on the card for unchanged songs.
func (s *Session) assignPaths(wanted map[string]*Item) {
	ids := make([]string, 0, len(wanted))
	for id := range wanted {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	used := map[string]bool{}
	for _, id := range ids {
		it := wanted[id]
		p := SongPath(it.Song, it.Ext)
		if used[strings.ToLower(p)] {
			p = withSuffix(p, CleanPart(truncRunes(id, 8)))
		}
		used[strings.ToLower(p)] = true
		it.Path = p
	}
}

// Reasons a song is (re)downloaded, in the order diff checks them.
const (
	ReasonNew     = "not in state.json"
	ReasonSize    = "size changed on the server"
	ReasonSuffix  = "format changed on the server"
	ReasonProfile = "transcode setting changed"
	ReasonPath    = "path changed"
	ReasonMissing = "file missing on the card"
)

// replaceReason says why a song already in state.json must be fetched again,
// or "" if the copy on the card is up to date.
func (s *Session) replaceReason(old device.SongState, it *Item) string {
	switch {
	case old.SrcSize != it.Song.Size:
		return ReasonSize
	case !strings.EqualFold(old.SrcSuffix, it.Song.Suffix):
		return ReasonSuffix
	case old.Profile != it.Profile:
		return ReasonProfile
	case old.Path != it.Path:
		return ReasonPath
	case !exists(s.abs(old.Path)):
		return ReasonMissing
	}
	return ""
}

// diff fills Add, Replace and Remove.
func (s *Session) diff(p *Plan) {
	p.Add, p.Replace, p.Remove, p.AddBytes, p.RemoveBytes = nil, nil, nil, 0, 0
	p.Reasons = map[string]int{}
	ids := make([]string, 0, len(p.Wanted))
	for id := range p.Wanted {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		it := p.Wanted[id]
		old, ok := s.State.Songs[id]
		if !ok {
			it.Reason = ReasonNew
			p.Reasons[it.Reason]++
			p.Add = append(p.Add, it)
			p.AddBytes += it.EstSize
			continue
		}
		if it.Reason = s.replaceReason(old, it); it.Reason != "" {
			p.Reasons[it.Reason]++
			p.Replace = append(p.Replace, it)
			p.AddBytes += it.EstSize
			p.RemoveBytes += old.Size
		}
	}
	for id, old := range s.State.Songs {
		if _, ok := p.Wanted[id]; !ok {
			p.Remove = append(p.Remove, id)
			p.RemoveBytes += old.Size
		}
	}
	sort.Strings(p.Remove)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// Need returns the net bytes the plan needs.
func (p *Plan) Need() int64 { return p.AddBytes - p.RemoveBytes }

// Fits reports whether the plan fits in free space minus the reserve.
func (p *Plan) Fits() bool { return int64(p.Free)-int64(p.Reserve) >= p.Need() }

// dropFill removes fill picks from the plan (newest-added first).
func (s *Session) dropFill(p *Plan) {
	for id, it := range p.Wanted {
		if it.Source == "fill" {
			delete(p.Wanted, id)
			p.FillDropped++
		}
	}
	s.diff(p)
}

// fill picks whole albums until max_gb or the space limit.
func (s *Session) fill(ctx context.Context, p *Plan) error {
	f := s.Dev.Fill
	if !f.Enabled || f.MaxGB <= 0 {
		return nil
	}
	budget := int64(f.MaxGB * (1 << 30))
	if room := int64(p.Free) - int64(p.Reserve) - p.Need(); room < budget {
		budget = room
	}
	if budget <= 0 {
		return nil
	}
	prevFill := map[string]bool{}
	for _, st := range s.State.Songs {
		if st.Source == "fill" {
			prevFill[st.AlbumID] = true
		}
	}
	selected := map[string]bool{}
	for _, l := range s.Dev.Libraries {
		selected[l] = true
	}
	folders, err := s.Client.MusicFolders(ctx)
	if err != nil {
		return err
	}
	typ := "newest"
	if f.Source == "random" {
		typ = "random"
	}
	var used int64
	misses := 0
	var deferred []subsonic.Album // previously-filled albums, used last for random rotation
	take := func(a subsonic.Album) (bool, error) {
		full, err := s.Client.Album(ctx, a.ID)
		if err != nil {
			return false, err
		}
		var items []*Item
		var size int64
		for _, song := range full.Song {
			if _, ok := p.Wanted[song.ID]; ok {
				return true, nil // album partly selected already: skip
			}
			it := s.newItem(song, "fill")
			items = append(items, it)
			size += it.EstSize
		}
		if used+size > budget {
			misses++
			return misses < 50, nil // try a few smaller albums, then stop
		}
		used += size
		for _, it := range items {
			p.Wanted[it.Song.ID] = it
		}
		return used < budget, nil
	}
	for _, fo := range folders {
		if selected[string(fo.ID)] {
			continue
		}
		err := s.Client.EachAlbum(ctx, typ, string(fo.ID), func(a subsonic.Album) (bool, error) {
			if typ == "random" && prevFill[a.ID] {
				deferred = append(deferred, a)
				return true, nil
			}
			return take(a)
		})
		if err != nil {
			return err
		}
	}
	for _, a := range deferred {
		if more, err := take(a); err != nil || !more {
			return err
		}
	}
	return nil
}

// Summary is a human-readable plan summary.
func (p *Plan) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Songs wanted: %d\n", len(p.Wanted))
	fmt.Fprintf(&b, "Add: %d   Replace: %d   Remove: %d\n", len(p.Add), len(p.Replace), len(p.Remove))
	fmt.Fprintf(&b, "Download: %s   Free after: %s (reserve %s)\n", HumanBytes(p.AddBytes), HumanBytes(int64(p.Free)-p.Need()), HumanBytes(int64(p.Reserve)))
	fmt.Fprintf(&b, "Playlists: %d   Favourites: %d\n", len(p.Playlists), len(p.Favourites))
	if p.FillDropped > 0 {
		fmt.Fprintf(&b, "Dropped %d fill songs to make room\n", p.FillDropped)
	}
	if why := p.Why(); why != "" {
		fmt.Fprintf(&b, "Why: %s\n", why)
	}
	return b.String()
}

// Why lists the reasons for the adds and replaces, most common first.
func (p *Plan) Why() string {
	type rc struct {
		r string
		n int
	}
	var l []rc
	for r, n := range p.Reasons {
		l = append(l, rc{r, n})
	}
	sort.Slice(l, func(i, j int) bool { return l[i].n > l[j].n || (l[i].n == l[j].n && l[i].r < l[j].r) })
	parts := make([]string, len(l))
	for i, x := range l {
		parts[i] = fmt.Sprintf("%d %s", x.n, x.r)
	}
	return strings.Join(parts, ", ")
}

// HumanBytes formats a byte count.
func HumanBytes(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	s := fmt.Sprintf("%.1f %s", f, units[i])
	if i == 0 {
		s = fmt.Sprintf("%d B", n)
	}
	if neg {
		return "-" + s
	}
	return s
}
