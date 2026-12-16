// SPDX-License-Identifier: GPL-2.0-or-later

// Package after picks what plays after the Daily Briefing (DB-T05): music,
// a podcast episode or a playlist, from what's on the card after the sync.
// The AI writer's model picks when it's set up (DB-T02); otherwise, or if
// its answer isn't usable, simple rules do. The pick goes on the card as
// /.quaver/briefing-next.m3u8, which the player continues into when the
// briefing ends (DB-T10):
//
//	#QUAVER-KIND:music
//	/Music/Artist/Album/01 Song.mp3
//	/Music/Artist/Album/02 Song.mp3
//
// UTF-8, one absolute card path per line, in order; # lines are comments
// except the optional first-line kind. Written fresh at each sync; missing
// or empty means "do nothing after the briefing".
package after

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/config"
)

// File is the pick on the card, from its root.
const File = ".quaver/briefing-next.m3u8"

// The modes (Settings.Mode).
const (
	ModeNone     = "none"
	ModeMusic    = "music"
	ModePodcast  = "podcast"
	ModePlaylist = "playlist"
)

// The kinds in the file's first line.
const (
	KindMusic   = "music"
	KindPodcast = "podcast"
)

// Settings are briefing.yaml's after: map.
//
//	after:
//	  mode: music              # none (default) | music | podcast | playlist
//	  rules: upbeat on weekdays; prefer albums I haven't played lately
//	  length: one album        # one album | 3 albums | 12 songs | 45 minutes
//	  playlist: Morning        # mode playlist: the playlist's name
//	  pick: ai                 # ai (default when the AI writer is set up) | rules
type Settings struct {
	Mode     string `yaml:"mode,omitempty"`
	Rules    string `yaml:"rules,omitempty"`
	Length   string `yaml:"length,omitempty"`
	Playlist string `yaml:"playlist,omitempty"`
	// Pick is "rules" to never ask the AI ("" or "ai": the AI when the
	// writer is AI). For podcasts the rule is the newest unplayed episode.
	Pick string `yaml:"pick,omitempty"`
}

// Load reads the after: settings.
func Load(cfg *briefing.Config) (Settings, error) {
	var s Settings
	if cfg != nil && cfg.After != nil {
		if err := cfg.After.Decode(&s); err != nil {
			return s, fmt.Errorf("briefing.yaml after: %w", err)
		}
	}
	switch s.Mode {
	case "":
		s.Mode = ModeNone
	case ModeNone, ModeMusic, ModePodcast, ModePlaylist:
	default:
		return s, fmt.Errorf("briefing.yaml after: unknown mode %q (none, music, podcast or playlist)", s.Mode)
	}
	if _, err := ParseLength(s.Length); err != nil {
		return s, fmt.Errorf("briefing.yaml after: %w", err)
	}
	if s.Pick != "" && s.Pick != "ai" && s.Pick != "rules" {
		return s, fmt.Errorf("briefing.yaml after: pick %q (ai or rules)", s.Pick)
	}
	if s.Mode == ModePlaylist && strings.TrimSpace(s.Playlist) == "" {
		return s, fmt.Errorf("briefing.yaml after: mode playlist needs a playlist name")
	}
	return s, nil
}

// Pick is what plays after the briefing.
type Pick struct {
	Kind  string   // KindMusic or KindPodcast; "" for nothing
	Paths []string // card paths from /, in order
	// Label says what it is, for the notes ("Up next: …").
	Label string
	// By says who picked: "ai:<model>" or "rules".
	By string
	// Reason is the AI's one-line reason, if any (logged).
	Reason string
}

// Empty reports whether nothing plays after.
func (p Pick) Empty() bool { return len(p.Paths) == 0 }

// NoteLine is the pick's line for the briefing's show notes.
func (p Pick) NoteLine() string {
	if p.Empty() {
		return ""
	}
	return "Up next: " + p.Label
}

// Contents is the file's text.
func (p Pick) Contents() string {
	if p.Empty() {
		return ""
	}
	var b strings.Builder
	if p.Kind != "" {
		b.WriteString("#QUAVER-KIND:" + p.Kind + "\n")
	}
	for _, path := range p.Paths {
		b.WriteString("/" + strings.TrimLeft(path, "/") + "\n")
	}
	return b.String()
}

// Write puts the pick on the card at mount, replacing the last one. An
// empty pick removes the file (the player then does nothing after).
func Write(mount string, p Pick) error {
	path := filepath.Join(mount, filepath.FromSlash(File))
	if p.Empty() {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return config.WriteAtomic(path, []byte(p.Contents()), 0o644)
}

// Length is how much to play.
type Length struct {
	Albums  int
	Songs   int
	Minutes int
}

// ParseLength reads "one album", "2 albums", "12 songs", "45 minutes",
// "an hour", "1h30m". "" is one album (and one episode for a podcast).
func ParseLength(s string) (Length, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" {
		return Length{Albums: 1}, nil
	}
	if d, err := time.ParseDuration(strings.ReplaceAll(t, " ", "")); err == nil && d > 0 {
		return Length{Minutes: int(d.Minutes() + 0.5)}, nil
	}
	f := strings.Fields(t)
	n, unit := 1, f[len(f)-1]
	if len(f) >= 2 {
		w := f[len(f)-2]
		if v, ok := numberWords[w]; ok {
			n = v
		} else if _, err := fmt.Sscanf(w, "%d", &n); err != nil || n <= 0 {
			return Length{}, fmt.Errorf("length %q: say e.g. \"one album\", \"12 songs\" or \"45 minutes\"", s)
		}
	}
	switch strings.TrimSuffix(unit, "s") {
	case "album", "record":
		return Length{Albums: n}, nil
	case "song", "track", "tune":
		return Length{Songs: n}, nil
	case "minute", "min", "mins":
		return Length{Minutes: n}, nil
	case "hour", "hr":
		return Length{Minutes: 60 * n}, nil
	}
	return Length{}, fmt.Errorf("length %q: say e.g. \"one album\", \"12 songs\" or \"45 minutes\"", s)
}

var numberWords = map[string]int{"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6,
	"seven": 7, "eight": 8, "nine": 9, "ten": 10, "twelve": 12, "fifteen": 15, "twenty": 20, "thirty": 30,
	"forty": 40, "forty-five": 45, "fifty": 50, "sixty": 60, "ninety": 90}

func (l Length) String() string {
	switch {
	case l.Minutes > 0:
		return fmt.Sprintf("about %d minutes", l.Minutes)
	case l.Songs > 0:
		return fmt.Sprintf("%d songs", l.Songs)
	case l.Albums > 1:
		return fmt.Sprintf("%d albums", l.Albums)
	}
	return "one album"
}
