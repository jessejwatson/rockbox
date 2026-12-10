// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/subsonic"
	qsync "quaver/internal/sync"
)

type folderInfo struct {
	subsonic.MusicFolder
	Size  int64
	Songs int
}

type serverDataMsg struct {
	folders   []folderInfo
	playlists []subsonic.Playlist
	err       error
}

// setting is one editable row.
type setting struct {
	section string
	label   string
	value   func() string
	change  func(delta int) // ←/→ (−1/+1), space/enter (0)
}

type settings struct {
	list
	mount     string
	dev       *config.Device
	folders   []folderInfo
	playlists []subsonic.Playlist
	loading   bool
	dirty     bool
}

func newSettings(m *Model, mount string) *settings {
	s := &settings{mount: mount}
	d, err := config.LoadDevice(mount)
	if err != nil {
		m.fail(err)
		d = config.NewDevice("")
	}
	s.dev = d
	if d.Server == "" && len(m.env.Cfg.Servers) > 0 {
		d.Server, d.Username = m.env.Cfg.Servers[0].URL, m.env.Cfg.Servers[0].Username
		s.dirty = true
	}
	return s
}

func (s *settings) title() string { return "Device settings" }
func (s *settings) keys() string {
	return "↑/↓ move · space toggle · ←/→ change · ctrl+s or w save · r reload from server"
}

func (s *settings) init(m *Model) tea.Cmd { return s.load(m) }

func (s *settings) load(m *Model) tea.Cmd {
	if s.dev.Server == "" {
		return nil
	}
	s.loading = true
	dev := *s.dev
	env := m.env
	return func() tea.Msg {
		c, err := env.ClientFor(&dev)
		if err != nil {
			return serverDataMsg{err: err}
		}
		ctx := context.Background()
		fs, err := c.MusicFolders(ctx)
		if err != nil {
			return serverDataMsg{err: err}
		}
		var out []folderInfo
		for _, f := range fs {
			fi := folderInfo{MusicFolder: f}
			if songs, err := c.LibrarySongs(ctx, string(f.ID)); err == nil {
				fi.Songs = len(songs)
				for _, x := range songs {
					fi.Size += x.Size
				}
			}
			out = append(out, fi)
		}
		pls, err := c.Playlists(ctx)
		return serverDataMsg{folders: out, playlists: pls, err: err}
	}
}

func cycle(opts []string, cur string, d int) string {
	i := slices.Index(opts, cur)
	if d == 0 {
		d = 1
	}
	return opts[((i+d)%len(opts)+len(opts))%len(opts)]
}

func toggleIn(xs []string, x string) []string {
	if i := slices.IndexFunc(xs, func(y string) bool { return strings.EqualFold(y, x) }); i >= 0 {
		return append(xs[:i:i], xs[i+1:]...)
	}
	return append(xs, x)
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (s *settings) rows(m *Model) []setting {
	d := s.dev
	var rs []setting
	add := func(sec, label string, v func() string, c func(int)) {
		rs = append(rs, setting{sec, label, v, func(x int) { c(x); s.dirty = true }})
	}
	add("Device", "Name", func() string { return d.Name }, func(int) {})
	add("Device", "Server", func() string {
		if srv := m.env.Cfg.FindServer(d.Server, d.Username); srv != nil {
			return srv.Name + " (" + srv.Username + ")"
		}
		if d.Server == "" {
			return "none: add one under Servers"
		}
		return d.Server + " (no profile on this computer)"
	}, func(x int) {
		srvs := m.env.Cfg.Servers
		if len(srvs) == 0 {
			return
		}
		i := slices.IndexFunc(srvs, func(v config.Server) bool { return config.NormURL(v.URL) == config.NormURL(d.Server) && v.Username == d.Username })
		if x == 0 {
			x = 1
		}
		i = ((i+x)%len(srvs) + len(srvs)) % len(srvs)
		d.Server, d.Username = srvs[i].URL, srvs[i].Username
	})
	for _, f := range s.folders {
		f := f
		add("Libraries", "", func() string {
			return fmt.Sprintf("%s %s  %s · %d songs", check(slices.Contains(d.Libraries, string(f.ID))), f.Name, qsync.HumanBytes(f.Size), f.Songs)
		}, func(int) { d.Libraries = toggleIn(d.Libraries, string(f.ID)) })
	}
	add("Playlists", "Mode", func() string { return d.Playlists.Mode }, func(x int) {
		d.Playlists.Mode = cycle([]string{"all", "selected", "none"}, d.Playlists.Mode, x)
	})
	if d.Playlists.Mode == "selected" {
		for _, p := range s.playlists {
			p := p
			add("Playlists", "", func() string {
				sel := slices.ContainsFunc(d.Playlists.Include, func(n string) bool { return strings.EqualFold(n, p.Name) })
				return fmt.Sprintf("%s %s · %d songs", check(sel), p.Name, p.SongCount)
			}, func(int) { d.Playlists.Include = toggleIn(d.Playlists.Include, p.Name) })
		}
	}
	add("Sync", "Favourites (two-way)", func() string { return onOff(d.Favourites) }, func(int) { d.Favourites = !d.Favourites })
	add("Sync", "Transcode", func() string { return d.Transcode.Format }, func(x int) {
		d.Transcode.Format = cycle([]string{"original", "opus", "mp3"}, d.Transcode.Format, x)
	})
	if d.Transcode.Format != "original" {
		add("Sync", "Bitrate (kbps)", func() string { return fmt.Sprint(d.Transcode.Bitrate) }, func(x int) {
			opts := []string{"96", "128", "160", "192", "256", "320"}
			v := cycle(opts, fmt.Sprint(d.Transcode.Bitrate), x)
			fmt.Sscan(v, &d.Transcode.Bitrate)
		})
		add("Sync", "Transcode lossless only", func() string { return onOff(d.Transcode.LosslessOnly) }, func(int) { d.Transcode.LosslessOnly = !d.Transcode.LosslessOnly })
	}
	add("Sync", "Fill free space", func() string { return onOff(d.Fill.Enabled) }, func(int) { d.Fill.Enabled = !d.Fill.Enabled })
	if d.Fill.Enabled {
		add("Sync", "Fill source", func() string { return d.Fill.Source }, func(x int) { d.Fill.Source = cycle([]string{"recent", "random"}, d.Fill.Source, x) })
		add("Sync", "Fill limit (GB)", func() string { return fmt.Sprint(d.Fill.MaxGB) }, func(x int) { d.Fill.MaxGB = max(d.Fill.MaxGB+float64(x*5), 0) })
	}
	add("Sync", "Lyrics", func() string { return onOff(d.Lyrics) }, func(int) { d.Lyrics = !d.Lyrics })
	add("Sync", "Album art size (px)", func() string { return fmt.Sprint(d.ArtSize) }, func(x int) { d.ArtSize = max(d.ArtSize+x*20, 0) })
	add("Sync", "Keep free (MB)", func() string { return fmt.Sprint(d.ReserveMB) }, func(x int) { d.ReserveMB = max(d.ReserveMB+x*100, 0) })
	add("Sync", "Eject when done", func() string { return onOff(d.EjectWhenDone) }, func(int) { d.EjectWhenDone = !d.EjectWhenDone })
	return rs
}

func (s *settings) update(m *Model, msg tea.Msg) tea.Cmd {
	rs := s.rows(m)
	s.n = len(rs)
	switch msg := msg.(type) {
	case serverDataMsg:
		s.loading = false
		if msg.err != nil {
			m.fail(msg.err)
		}
		s.folders, s.playlists = msg.folders, msg.playlists
	case tea.KeyMsg:
		if s.move(msg) {
			return nil
		}
		if s.cursor >= len(rs) {
			return nil
		}
		r := rs[s.cursor]
		switch msg.String() {
		case " ", "enter":
			r.change(0)
		case "left", "h":
			r.change(-1)
		case "right", "l":
			r.change(1)
		case "r":
			return s.load(m)
		case "ctrl+s", "w":
			if err := s.dev.Validate(); err != nil {
				m.fail(err)
				return nil
			}
			if err := s.dev.Save(s.mount); err != nil {
				m.fail(err)
				return nil
			}
			s.dirty = false
			m.status = "Saved device.yaml."
		}
		if r.label == "Server" {
			return s.load(m)
		}
	}
	return nil
}

func (s *settings) view(m *Model) string {
	var b strings.Builder
	sec := ""
	for i, r := range s.rows(m) {
		if r.section != sec {
			sec = r.section
			b.WriteString(sSection.Render(sec) + "\n")
		}
		line := r.value()
		if r.label != "" {
			line = fmt.Sprintf("%-26s %s", r.label, line)
		}
		b.WriteString(row(i == s.cursor, line))
		if r.section == "Libraries" && len(s.folders) == 0 && s.loading {
			b.WriteString(sDim.Render("  loading libraries…") + "\n")
		}
	}
	if s.loading {
		b.WriteString("\n" + sDim.Render("  Loading libraries and playlists from the server…") + "\n")
	}
	if s.dirty {
		b.WriteString("\n" + sAccent.Render("  Unsaved changes: press ctrl+s or w to save") + "\n")
	}
	return b.String()
}
