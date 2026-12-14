// SPDX-License-Identifier: GPL-2.0-or-later

// Package config loads and saves the computer config (~/.config/quaver/config.yaml)
// and the per-card device config (.quaver/device.yaml).
package config

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultUpdateFeed is set at build time with -ldflags "-X quaver/internal/config.DefaultUpdateFeed=...".
var DefaultUpdateFeed = ""

// Update channels.
const (
	ChannelStable = "stable"
	ChannelBeta   = "beta"
)

// DefaultChannel is set at build time with -ldflags "-X quaver/internal/config.DefaultChannel=beta"
// (the quaver-beta formula). Empty means stable.
var DefaultChannel = ""

// Server is a Navidrome / Subsonic server profile. Credentials live in the keychain.
type Server struct {
	Name     string `yaml:"name"`
	URL      string `yaml:"url"`
	Username string `yaml:"username"`
}

// Agent holds background watcher settings.
type Agent struct {
	AutoSync   bool     `yaml:"auto_sync"`
	Notify     bool     `yaml:"notify"`
	WatchPaths []string `yaml:"watch_paths"`
}

// Config is the computer-wide config.
type Config struct {
	Servers []Server `yaml:"servers"`
	// UpdateFeed is only written when it differs from the build's default
	// (DefaultUpdateFeed), so a newer build's default applies to configs
	// saved by older builds.
	UpdateFeed string `yaml:"update_feed,omitempty"`
	// Channel is the firmware update channel: stable or beta. Empty means
	// the build's default (see EffectiveChannel).
	Channel string `yaml:"channel,omitempty"`
	// AutoUpdateFirmware installs a newer firmware from the channel before
	// each sync, as quaver install does (B1-T21). Off by default.
	AutoUpdateFirmware bool `yaml:"auto_update_firmware"`
	// UpdateCheck: the CLI and TUI say when a newer quaver is available
	// (B1-T22). Unset means on; QUAVER_NO_UPDATE_CHECK=1 also turns it off.
	UpdateCheck *bool `yaml:"update_check,omitempty"`
	Agent       Agent `yaml:"agent"`

	// FeedNote says how UpdateFeed was chosen (for diagnostics), e.g.
	// "build default" or "config.yaml (migrated from …)". Not saved.
	FeedNote string `yaml:"-"`
}

// ChannelSource says where EffectiveChannel comes from (for diagnostics).
func (c *Config) ChannelSource() string {
	switch c.Channel {
	case ChannelStable, ChannelBeta:
		return "config.yaml"
	}
	return "build default"
}

// githubReleasesRe matches a GitHub(-style) releases URL in any of the forms
// older builds and hand-edited configs used: the API's /releases,
// /releases/latest, /releases/tags/<tag> or /releases/<id> (a draft), and
// the web page's /releases, /releases/latest or /releases/tag/<tag>.
var githubReleasesRe = regexp.MustCompile(`^(https?://[^/]+)/(repos/)?([^/]+)/([^/]+)/releases(/latest|/tags?/[^/]+|/\d+)?/?$`)

// NormalizeFeed turns any GitHub releases URL into the API's
// .../repos/<owner>/<repo>/releases/latest, which both channels need (beta
// derives the release list from it). Other feeds are returned unchanged.
func NormalizeFeed(feed string) string {
	f := strings.TrimSpace(feed)
	m := githubReleasesRe.FindStringSubmatch(f)
	if m == nil {
		return f
	}
	host, owner, repo := m[1], m[3], m[4]
	if m[2] == "" { // a web URL: github.com/<o>/<r>/releases...
		if !strings.HasSuffix(host, "://github.com") {
			return f
		}
		host = strings.Replace(host, "://github.com", "://api.github.com", 1)
	}
	return host + "/repos/" + owner + "/" + repo + "/releases/latest"
}

// BuildChannel is the channel this binary was built for.
func BuildChannel() string {
	if DefaultChannel == ChannelBeta {
		return ChannelBeta
	}
	return ChannelStable
}

// EffectiveChannel is the configured channel, or the build's default when
// unset or unrecognised.
func (c *Config) EffectiveChannel() string {
	switch c.Channel {
	case ChannelStable, ChannelBeta:
		return c.Channel
	}
	return BuildChannel()
}

// Dir returns the config directory (QUAVER_CONFIG_DIR overrides).
func Dir() string {
	if d := os.Getenv("QUAVER_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "quaver")
}

// LogDir returns the log directory (QUAVER_LOG_DIR overrides).
func LogDir() string {
	if d := os.Getenv("QUAVER_LOG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Logs", "quaver")
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "quaver")
	}
	return filepath.Join(home, ".local", "state", "quaver")
}

// Path is the computer config file path.
func Path() string { return filepath.Join(Dir(), "config.yaml") }

// Defaults returns a config with default values.
func Defaults() *Config {
	return &Config{UpdateFeed: DefaultUpdateFeed, FeedNote: "build default", Agent: Agent{AutoSync: true, Notify: true}}
}

// UpdateCheckOn says the newer-quaver notice is on (B1-T22).
func (c *Config) UpdateCheckOn() bool { return c.UpdateCheck == nil || *c.UpdateCheck }

// Load reads the computer config; a missing file yields defaults.
func Load() (*Config, error) { return LoadFrom(Path()) }

// LoadFrom reads a computer config from path.
func LoadFrom(path string) (*Config, error) {
	c := Defaults()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	c.UpdateFeed = ""
	if err := yaml.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	switch saved := strings.TrimSpace(c.UpdateFeed); {
	case saved == "" || saved == DefaultUpdateFeed:
		c.UpdateFeed, c.FeedNote = DefaultUpdateFeed, "build default"
	default:
		c.UpdateFeed, c.FeedNote = NormalizeFeed(saved), "config.yaml"
		if c.UpdateFeed != saved {
			c.FeedNote = "config.yaml, migrated from " + saved
		}
	}
	return c, nil
}

// Save writes the computer config.
func (c *Config) Save() error { return c.SaveTo(Path()) }

// SaveTo writes the computer config to path. The update feed is left out
// when it is the build's default.
func (c *Config) SaveTo(path string) error {
	out := *c
	if NormalizeFeed(out.UpdateFeed) == NormalizeFeed(DefaultUpdateFeed) {
		out.UpdateFeed = ""
	}
	return writeYAML(path, &out)
}

// FindServer returns the profile matching url (and username if non-empty).
func (c *Config) FindServer(url, username string) *Server {
	for i := range c.Servers {
		s := &c.Servers[i]
		if NormURL(s.URL) == NormURL(url) && (username == "" || s.Username == username) {
			return s
		}
	}
	return nil
}

// NormURL trims trailing slashes so URLs compare equal.
func NormURL(u string) string { return strings.TrimRight(strings.TrimSpace(u), "/") }

// Playlists selects which server playlists to sync.
type Playlists struct {
	Mode    string   `yaml:"mode"` // all | selected | none
	Include []string `yaml:"include"`
}

// Transcode settings.
type Transcode struct {
	Format       string `yaml:"format"` // original | opus | mp3
	Bitrate      int    `yaml:"bitrate"`
	LosslessOnly bool   `yaml:"lossless_only"`
}

// Fill settings.
type Fill struct {
	Enabled bool    `yaml:"enabled"`
	Source  string  `yaml:"source"` // recent | random
	MaxGB   float64 `yaml:"max_gb"`
}

// Device is .quaver/device.yaml.
type Device struct {
	ID            string    `yaml:"id"`
	Name          string    `yaml:"name"`
	Server        string    `yaml:"server"`
	Username      string    `yaml:"username"`
	Libraries     []string  `yaml:"libraries"`
	Playlists     Playlists `yaml:"playlists"`
	Favourites    bool      `yaml:"favourites"`
	Transcode     Transcode `yaml:"transcode"`
	Fill          Fill      `yaml:"fill"`
	ArtSize       int       `yaml:"art_size"`
	Lyrics        bool      `yaml:"lyrics"`
	ReserveMB     int       `yaml:"reserve_mb"`
	EjectWhenDone bool      `yaml:"eject_when_done"`
}

// NewDevice returns a device config with defaults and a fresh id.
func NewDevice(name string) *Device {
	return &Device{
		ID:            NewID(),
		Name:          name,
		Playlists:     Playlists{Mode: "selected"},
		Favourites:    true,
		Transcode:     Transcode{Format: "original", Bitrate: 160, LosslessOnly: true},
		Fill:          Fill{Source: "recent", MaxGB: 20},
		ArtSize:       240,
		Lyrics:        true,
		ReserveMB:     500,
		EjectWhenDone: true,
	}
}

// DevicePath is the device.yaml path on a mounted card.
func DevicePath(mount string) string { return filepath.Join(mount, ".quaver", "device.yaml") }

// LoadDevice reads .quaver/device.yaml from a mount.
func LoadDevice(mount string) (*Device, error) {
	b, err := os.ReadFile(DevicePath(mount))
	if err != nil {
		return nil, err
	}
	d := NewDevice("")
	d.ID = ""
	if err := yaml.Unmarshal(b, d); err != nil {
		return nil, fmt.Errorf("device.yaml: %w", err)
	}
	if d.ID == "" {
		d.ID = NewID()
	}
	return d, d.Validate()
}

// Validate checks enumerated values.
func (d *Device) Validate() error {
	switch d.Playlists.Mode {
	case "all", "selected", "none":
	default:
		return fmt.Errorf("device.yaml: playlists.mode must be all, selected or none")
	}
	switch d.Transcode.Format {
	case "original", "opus", "mp3":
	default:
		return fmt.Errorf("device.yaml: transcode.format must be original, opus or mp3")
	}
	switch d.Fill.Source {
	case "recent", "random":
	default:
		return fmt.Errorf("device.yaml: fill.source must be recent or random")
	}
	return nil
}

// SaveDevice writes .quaver/device.yaml on a mount.
func (d *Device) Save(mount string) error { return writeYAML(DevicePath(mount), d) }

func writeYAML(path string, v any) error {
	b, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	return WriteAtomic(path, b, 0o644)
}

// WriteAtomic writes data to a temp file, fsyncs it and renames it into place.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		// FAT has no permissions; some drivers (fusefat) don't implement chmod
		_ = os.Chmod(tmp, perm)
	}
	if err == nil {
		err = RenameReplace(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// RenameReplace renames oldpath to newpath, replacing newpath if it exists.
// Some FAT drivers refuse to rename over an existing file (EEXIST); then
// newpath is removed first, which gives up atomicity but not the data:
// oldpath is only gone once the rename succeeds.
func RenameReplace(oldpath, newpath string) error {
	err := Rename(oldpath, newpath)
	if err != nil && errors.Is(err, fs.ErrExist) {
		if rerr := os.Remove(newpath); rerr == nil || errors.Is(rerr, fs.ErrNotExist) {
			err = Rename(oldpath, newpath)
		}
	}
	return err
}

// Rename is os.Rename; tests replace it to act like a FAT driver.
var Rename = os.Rename

// NewID returns a random UUIDv4 string.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
