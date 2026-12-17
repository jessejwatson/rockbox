// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// NewVoice makes the configured voice (DB-T03 sets it in its package's
// init), for the TUI's "play a sample" and the episode. nil: no voices in
// this version.
var NewVoice func(VoiceConfig) (Voice, error)

// Voices lists the voices that can be chosen for the config's engine
// (DB-T03 sets it): each one's ID (VoiceConfig.ID) and a label ("Amy,
// English (US), local"). nil, or an empty list: the ID is typed in.
var Voices func(ctx context.Context, vc VoiceConfig) ([]VoiceChoice, error)

// VoiceChoice is one voice to choose from.
type VoiceChoice struct {
	ID, Label string
	// Engine is the voice's engine (VoiceConfig's engine setting); "" the
	// configured one.
	Engine string
	// Accent (en-GB, en-AU…) and Gender (male, female), "" if unknown.
	Accent, Gender string
	// Cloud, for a voice that sends the script away to be spoken, is what
	// the user agrees to first ("" for a local voice).
	Cloud string
}

// SampleText is what "play a sample" says.
const SampleText = "Good morning. Here's your briefing for today. Expect a top of 24 degrees, with a light breeze."

// DB-T07: a briefing made ahead of time (the schedule) is made in two
// steps. Prepare speaks it into a folder off the card; Deliver puts that
// folder's briefing on a card when one is there. Both are set by the sync
// package's init (DB-T03); nil: no voice in this version.

// Prepare speaks the script with the config's voice into dir (made if
// need be): briefing.mp3, briefing.chapters and briefing.txt (the last
// two if there's anything in them), then prepared.json (Prepared) last,
// so a dir with prepared.json is ready. A dir prepared before is
// overwritten.
var Prepare func(ctx context.Context, f Facts, s Script, cfg *Config, dir string, log *slog.Logger) error

// Deliver puts the briefing prepared in dir on the card at mount, as a
// sync does (the same files, folder and rules; recorded in its
// state.json). It takes the card's lock itself: device.ErrLocked if a sync
// holds it. The same briefing (the same day, script and voice) already on
// the card isn't copied again. ErrMade: the card has another for that day,
// which stays (DB-T17).
var Deliver func(ctx context.Context, mount, dir string, cfg *Config, log *slog.Logger) error

// ErrMade says the day's briefing is on the card, so no other was made or
// put on it (Config.Once, DB-T17).
var ErrMade = errors.New("already made")

// PreparedFile is the name of a prepared dir's record, written last.
const PreparedFile = "prepared.json"

// Prepared is what's in a prepared dir (its PreparedFile).
type Prepared struct {
	Covers     string    `json:"covers"` // the day it's about, "YYYY-MM-DD", in the briefing's zone
	Made       time.Time `json:"made"`   // when it was spoken
	Sum        string    `json:"sum"`    // of what's said and how: the same sum, the same briefing
	Engine     string    `json:"engine"` // the voice that spoke it
	Voice      string    `json:"voice"`
	DurationMS int64     `json:"duration_ms"` // the audio's length
}

// ReadPrepared reads dir's PreparedFile: an error (fs.ErrNotExist) if the
// dir isn't ready.
func ReadPrepared(dir string) (Prepared, error) {
	var p Prepared
	b, err := os.ReadFile(filepath.Join(dir, PreparedFile))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("%s: %w", filepath.Join(dir, PreparedFile), err)
	}
	if _, err := time.Parse("2006-01-02", p.Covers); err != nil {
		return p, fmt.Errorf("%s: covers %q: %w", filepath.Join(dir, PreparedFile), p.Covers, err)
	}
	return p, nil
}
