// SPDX-License-Identifier: GPL-2.0-or-later

// Package config loads and saves the computer config (~/.config/quaver/config.yaml)
// and the per-card device config (.quaver/device.yaml).
package config

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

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
	AutoSync bool `yaml:"auto_sync"`
	// AutoMount: on Linux, the agent mounts a card that nothing mounted
	// (a server without a desktop) with udisks (B1-T55). Default on.
	AutoMount  bool     `yaml:"auto_mount"`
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
	// Podcasts are the shows this computer subscribes to (B1-T39); each
	// card's device.yaml says which of them it takes.
	Podcasts Podcasts `yaml:"podcasts"`
	// Sounds is where this computer's own sounds are (SFS-T02); each
	// card's device.yaml says which sounds it takes.
	Sounds Sounds `yaml:"sounds,omitempty"`

	// SyncSettings: the settings that aren't secret or this computer's own
	// travel on the card (DB-T08: cardsettings). Unset means on. SyncAbout:
	// the briefing's "About me" travels too; unset means on. Both are this
	// computer's: they never travel themselves.
	SyncSettings *bool `yaml:"sync_settings_to_card,omitempty"`
	SyncAbout    *bool `yaml:"sync_about_to_card,omitempty"`

	// loaded is the file as it was read, to save only what changed since
	// (Save); nil if the config didn't come from Load.
	loaded *Config

	// FeedNote says how UpdateFeed was chosen (for diagnostics), e.g.
	// "build default" or "config.yaml (migrated from …)". Not saved.
	FeedNote string `yaml:"-"`
}

func feedKey(u string) string {
	u = NormURL(u)
	if i := strings.Index(u, "://"); i > 0 {
		rest := u[i+3:]
		host, path := rest, ""
		if j := strings.IndexAny(rest, "/?#"); j >= 0 {
			host, path = rest[:j], rest[j:]
		}
		return strings.ToLower(u[:i]) + "://" + strings.ToLower(host) + path
	}
	return u
}

// Subscription is one podcast show (an RSS feed).
type Subscription struct {
	Title   string `yaml:"title"`
	FeedURL string `yaml:"feed_url"`
}

// Podcasts is the computer's podcast config (B1-T39).
type Podcasts struct {
	Subscriptions []Subscription `yaml:"subscriptions"`
	// Cache: the agent checks the feeds about hourly and downloads new
	// episodes to this computer, so a sync copies them from there.
	Cache bool `yaml:"cache"`
}

// FindSubscription returns the subscription whose feed URL or title (any
// case) is s, or -1.
func (p *Podcasts) FindSubscription(s string) int {
	s = strings.TrimSpace(s)
	for i, x := range p.Subscriptions {
		if SameFeed(x.FeedURL, s) {
			return i
		}
	}
	for i, x := range p.Subscriptions {
		if strings.EqualFold(strings.TrimSpace(x.Title), s) {
			return i
		}
	}
	return -1
}

// Subscribe adds a show; false if its feed is already subscribed.
func (p *Podcasts) Subscribe(title, feedURL string) bool {
	feedURL = strings.TrimSpace(feedURL)
	for _, x := range p.Subscriptions {
		if SameFeed(x.FeedURL, feedURL) {
			return false
		}
	}
	p.Subscriptions = append(p.Subscriptions, Subscription{Title: strings.TrimSpace(title), FeedURL: feedURL})
	return true
}

// Unsubscribe removes the show whose feed URL or title is s (as
// FindSubscription matches it) and returns it; false if there's none.
func (p *Podcasts) Unsubscribe(s string) (Subscription, bool) {
	i := p.FindSubscription(s)
	if i < 0 {
		return Subscription{}, false
	}
	x := p.Subscriptions[i]
	p.Subscriptions = append(p.Subscriptions[:i:i], p.Subscriptions[i+1:]...)
	return x, true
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
	return &Config{UpdateFeed: DefaultUpdateFeed, FeedNote: "build default", Agent: Agent{AutoSync: true, AutoMount: true, Notify: true}}
}

// UpdateCheckOn says the newer-quaver notice is on (B1-T22).
func (c *Config) UpdateCheckOn() bool { return c.UpdateCheck == nil || *c.UpdateCheck }

// SyncSettingsOn says settings travel on the card (DB-T08).
func (c *Config) SyncSettingsOn() bool { return c.SyncSettings == nil || *c.SyncSettings }

// SyncAboutOn says the briefing's "About me" travels with them.
func (c *Config) SyncAboutOn() bool { return c.SyncAbout == nil || *c.SyncAbout }

// Load reads the computer config; a missing file yields defaults.
func Load() (*Config, error) {
	c, err := LoadFrom(Path())
	if err == nil {
		c.loaded = c.clone()
	}
	return c, err
}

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

// SaveTo writes the computer config to path. The update feed is left out
// when it is the build's default.
func (c *Config) SaveTo(path string) error {
	out := *c
	if NormalizeFeed(out.UpdateFeed) == NormalizeFeed(DefaultUpdateFeed) {
		out.UpdateFeed = ""
	}
	b, err := yaml.Marshal(&out)
	if err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	if HideLogins(string(b)) != string(b) {
		perm = 0o600 // a feed's or server's login
	}
	return WriteAtomic(path, b, perm)
}

// FindServer returns the profile matching url (and username if non-empty).
func (c *Config) FindServer(url, username string) *Server {
	for i := range c.Servers {
		s := &c.Servers[i]
		if (NormURL(s.URL) == NormURL(url) || loginHidden(url) && SameFeed(s.URL, url)) && (username == "" || s.Username == username) {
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

// MaxPodcastKeep is the most episodes per show a card keeps.
const MaxPodcastKeep = 50

// DevicePodcasts is a card's podcast settings (B1-T39).
type DevicePodcasts struct {
	Enabled  bool     `yaml:"enabled"`
	Shows    string   `yaml:"shows"`    // all | selected
	Selected []string `yaml:"selected"` // feed URLs, when shows is selected
	Keep     int      `yaml:"keep"`     // the newest N episodes of each show
	// RemovePlayed deletes episodes finished on the player at the next
	// sync; off, they stay until they're no longer among the newest Keep.
	RemovePlayed bool `yaml:"remove_played"`
}

// Wants reports whether the card takes a show (by feed URL).
func (p *DevicePodcasts) Wants(feedURL string) bool {
	if !p.Enabled {
		return false
	}
	if p.Shows != "selected" {
		return true
	}
	for _, u := range p.Selected {
		if SameFeed(u, feedURL) {
			return true
		}
	}
	return false
}

// Sounds are this computer's settings for Sleep & Focus Sounds (SFS-T02).
// A folder's path means nothing on another computer, so it never travels.
type Sounds struct {
	ExtraDir string `yaml:"extra_dir,omitempty"` // the person's own sounds; "" for none
}

// DeviceSounds is a card's Sleep & Focus Sounds (SFS-T02).
type DeviceSounds struct {
	Enabled bool     `yaml:"enabled"`
	Items   []string `yaml:"items"` // sounds' ids (internal/sounds)
}

// Device is .quaver/device.yaml.
type Device struct {
	ID            string         `yaml:"id"`
	Name          string         `yaml:"name"`
	Server        string         `yaml:"server"`
	Username      string         `yaml:"username"`
	Libraries     []string       `yaml:"libraries"`
	Playlists     Playlists      `yaml:"playlists"`
	Favourites    bool           `yaml:"favourites"`
	Transcode     Transcode      `yaml:"transcode"`
	Fill          Fill           `yaml:"fill"`
	ArtSize       int            `yaml:"art_size"`
	Lyrics        bool           `yaml:"lyrics"`
	ReserveMB     int            `yaml:"reserve_mb"`
	EjectWhenDone bool           `yaml:"eject_when_done"`
	Podcasts      DevicePodcasts `yaml:"podcasts"`
	Sounds        DeviceSounds   `yaml:"sounds"`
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
		Podcasts:      DevicePodcasts{Enabled: true, Shows: "all", Selected: []string{}, Keep: 2, RemovePlayed: true},
		Sounds:        DeviceSounds{Items: []string{}},
	}
}

// DevicePath is the device.yaml path on a mounted card.
func DevicePath(mount string) string { return filepath.Join(mount, ".quaver", "device.yaml") }

// LoadDevice reads .quaver/device.yaml from a mount. A damaged one (B1-T71:
// empty, cut short or garbled when the card was unplugged mid-write) is
// read from its backup, device.yaml.bak, if that's good.
func LoadDevice(mount string) (*Device, error) {
	d, _, err := LoadDeviceFrom(mount)
	return d, err
}

// LoadDeviceFrom is LoadDevice that says which copy it read: DevicePath,
// or its BackupPath when device.yaml is damaged.
func LoadDeviceFrom(mount string) (*Device, string, error) {
	p := DevicePath(mount)
	b, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return nil, p, err
	}
	d, perr := parseDevice(b)
	if err == nil && perr == nil && d.ID != "" {
		return d, p, d.Validate()
	}
	// missing (between the two renames of a save), damaged, or without
	// its id (every device.yaml Quaver writes has one, so the backup is
	// better, if there is one): the backup
	if bb, berr := os.ReadFile(BackupPath(p)); berr == nil {
		if bd, err := parseDevice(bb); err == nil && bd.ID != "" {
			return bd, BackupPath(p), bd.Validate()
		}
	}
	switch {
	case err != nil:
		return nil, p, err // missing: not set up
	case perr != nil:
		return nil, p, perr
	}
	d.ID = NewID() // written by hand
	return d, p, d.Validate()
}

// ErrDamagedDevice is a device.yaml that can't be read: empty (or only
// NULs: FAT's clusters of a file cut short), or not YAML (garbled, or a
// mistake made editing it by hand).
var ErrDamagedDevice = errors.New("device.yaml is damaged (empty, cut short or not valid YAML)")

// parseDevice reads a device.yaml's bytes (ID "" if it has none).
func parseDevice(b []byte) (*Device, error) {
	if len(bytes.Trim(b, "\x00 \t\r\n")) == 0 {
		return nil, ErrDamagedDevice
	}
	d := NewDevice("")
	d.ID = ""
	if err := yaml.Unmarshal(b, d); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDamagedDevice, err)
	}
	return d, nil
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
	switch d.Podcasts.Shows {
	case "all", "selected":
	default:
		return fmt.Errorf("device.yaml: podcasts.shows must be all or selected")
	}
	if d.Podcasts.Keep < 1 || d.Podcasts.Keep > MaxPodcastKeep {
		return fmt.Errorf("device.yaml: podcasts.keep must be 1 to %d", MaxPodcastKeep)
	}
	for _, u := range d.Podcasts.Selected {
		if k := feedKey(u); !strings.HasPrefix(k, "http://") && !strings.HasPrefix(k, "https://") {
			return fmt.Errorf("device.yaml: podcasts.selected has %q, which isn't a feed URL", u)
		}
	}
	return nil
}

// HideDeviceLogins rewrites a card's device.yaml if an older quaver left a
// URL's login in it, or in its backup.
func HideDeviceLogins(mount string) error {
	p := DevicePath(mount)
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	if HideLogins(string(b)) != string(b) {
		d, err := parseDevice(b)
		if err != nil || d.ID == "" {
			return err
		}
		if err := writeYAML(p, d); err != nil {
			return err
		}
	}
	if b, err = os.ReadFile(BackupPath(p)); err == nil && HideLogins(string(b)) != string(b) {
		return os.Remove(BackupPath(p))
	}
	return nil
}

// SaveDevice writes .quaver/device.yaml on a mount, keeping the copy
// before as device.yaml.bak (B1-T71) unless that one is damaged.
func (d *Device) Save(mount string) error {
	b, err := yaml.Marshal(d)
	if err != nil {
		return err
	}
	return WriteBackup(DevicePath(mount), b, 0o644, func(old []byte) bool { o, err := parseDevice(old); return err == nil && o.ID != "" })
}

func writeYAML(path string, v any) error {
	b, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	return WriteAtomic(path, b, 0o644)
}

// WriteAtomic writes data to a temp file, fsyncs it and renames it into
// place, then fsyncs the folder so the rename is on the disk too (B1-T71: a
// card unplugged without ejecting kept a half-written state.json).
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
		err = SyncFile(f)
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
		return err
	}
	SyncDir(filepath.Dir(path))
	return nil
}

// SyncFile flushes a file to the disk: fsync (F_FULLFSYNC on macOS, which
// Go's Sync uses there: a plain fsync leaves it in the drive's cache).
// Tests replace it to see the calls.
var SyncFile = func(f *os.File) error { return f.Sync() }

// SyncDir flushes a folder's entries (a rename, a new file) to the disk,
// where the OS can: Linux (vfat implements fsync on folders) and macOS do.
// Windows can't open a folder to flush it, and some drivers (FUSE, exFAT
// on older kernels) answer EINVAL or ENOTSUP: the file itself is already
// flushed, so that's no reason to fail a write that succeeded. Tests
// replace it to see the calls.
var SyncDir = func(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	d.Close()
}

// BackupPath is where WriteBackup keeps a file's previous copy.
func BackupPath(path string) string { return path + ".bak" }

// WriteBackup is WriteAtomic that first keeps the file's current copy as
// path.bak (B1-T71), replacing the one before: a reader finds a good copy
// in one or the other whenever the write stops. good, if set, says whether
// the current copy is worth keeping: a damaged one doesn't replace the
// backup. Without it the caller knows the file is good (it loaded it, or
// moved a damaged one aside).
func WriteBackup(path string, data []byte, perm os.FileMode, good func([]byte) bool) error {
	if _, err := os.Stat(path); err == nil {
		keep := true
		if good != nil {
			b, err := os.ReadFile(path)
			keep = err == nil && good(b)
		}
		if keep {
			if err := RenameReplace(path, BackupPath(path)); err != nil {
				return err
			}
		}
	}
	return WriteAtomic(path, data, perm)
}

// MoveAside renames a damaged file to path.broken-<time>, keeping it for a
// look but out of the way, and returns its new name.
func MoveAside(path string, now time.Time) (string, error) {
	to := path + ".broken-" + now.UTC().Format("20060102T150405Z")
	if err := RenameReplace(path, to); err != nil {
		return "", err
	}
	SyncDir(filepath.Dir(path))
	return to, nil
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
