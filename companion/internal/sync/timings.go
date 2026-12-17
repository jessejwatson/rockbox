// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"quaver/internal/config"
)

// DB-T15: how long things took on this computer, for the sync's progress.
// The percent is shared between the downloads and the Daily Briefing by how
// long each is expected to take: the downloads by their bytes over the
// recent download rate, the briefing by its stages' recent durations (with
// defaults per writer and voice engine until there are some). Kept in
// config.LogDir()/timings.json; best effort: a missing or damaged file is
// the defaults.

// The briefing's stages, in order (BriefingStageText says them).
const (
	BriefStageSources = "sources" // briefing.StageSources: n of N fetched
	BriefStageWriting = "writing" // briefing.StageWriting: the writer
	BriefStageAfter   = "after"   // what plays after it (DB-T05)
	BriefStageVoice   = "voice"   // speaking, section n of N
	BriefStageEncode  = "encode"  // the MP3
	BriefStageCopy    = "copy"    // onto the card
)

// briefStagesMade are a briefing made at the sync; briefStagesReady one
// prepared ahead of time (DB-T07): only copied, then what plays after it.
var (
	briefStagesMade  = []string{BriefStageSources, BriefStageWriting, BriefStageAfter, BriefStageVoice, BriefStageEncode, BriefStageCopy}
	briefStagesReady = []string{BriefStageCopy, BriefStageAfter}
)

// DefaultDownloadRate is the download rate (bytes/s) until a sync has
// measured one: transcoding on the server, then writing the card.
const DefaultDownloadRate = 3 << 20

// keepTimings is how many runs timings.json keeps; estimates use the
// latest matching ones.
const (
	keepTimings = 10
	useTimings  = 5
)

// Timings is timings.json.
type Timings struct {
	DownloadRates []float64     `json:"download_rates,omitempty"` // bytes/s, oldest first
	Briefings     []BriefingRun `json:"briefings,omitempty"`      // oldest first
}

// BriefingRun is one briefing's stage durations, in seconds. Only the
// stages it went through are there.
type BriefingRun struct {
	At     time.Time          `json:"at"`
	Writer string             `json:"writer"` // template | ai
	Engine string             `json:"engine"` // the voice engine
	Stages map[string]float64 `json:"stages"`
}

// TimingsPath is config.LogDir()/timings.json.
func TimingsPath() string { return filepath.Join(config.LogDir(), "timings.json") }

// LoadTimings reads timings.json; a missing or damaged one is empty.
func LoadTimings() Timings {
	var t Timings
	if b, err := os.ReadFile(TimingsPath()); err == nil {
		_ = json.Unmarshal(b, &t)
	}
	return t
}

// saveTimings changes timings.json with f (read again first, so two
// syncs of two cards don't lose each other's runs).
var saveTimings = func(f func(*Timings)) {
	t := LoadTimings()
	f(&t)
	if n := len(t.DownloadRates) - keepTimings; n > 0 {
		t.DownloadRates = t.DownloadRates[n:]
	}
	if n := len(t.Briefings) - keepTimings; n > 0 {
		t.Briefings = t.Briefings[n:]
	}
	if b, err := json.Marshal(t); err == nil {
		_ = os.MkdirAll(config.LogDir(), 0o755)
		_ = config.WriteAtomic(TimingsPath(), b, 0o644)
	}
}

// DownloadRate is the median of the recent download rates, or
// DefaultDownloadRate.
func (t Timings) DownloadRate() float64 {
	rs := t.DownloadRates[max(len(t.DownloadRates)-useTimings, 0):]
	if len(rs) == 0 {
		return DefaultDownloadRate
	}
	return median(rs)
}

// briefStage is a stage and how long it's expected to take (seconds).
type briefStage struct {
	name string
	est  float64
}

// BriefingEstimate is the stages of a briefing made with writer and engine
// (ready: one prepared ahead of time), each with the median of its recent
// durations: the writing stage from runs with the same writer, the voice
// and encoding from runs with the same engine, the rest from any. A stage
// no run has is its default.
func (t Timings) BriefingEstimate(writer, engine string, ready bool) []briefStage {
	names := briefStagesMade
	if ready {
		names = briefStagesReady
	}
	out := make([]briefStage, 0, len(names))
	for _, n := range names {
		var ds []float64
		for i := len(t.Briefings) - 1; i >= 0 && len(ds) < useTimings; i-- {
			r := t.Briefings[i]
			d, ok := r.Stages[n]
			switch {
			case !ok:
				continue
			case n == BriefStageWriting && r.Writer != writer:
				continue
			case (n == BriefStageVoice || n == BriefStageEncode) && r.Engine != engine:
				continue
			}
			ds = append(ds, d)
		}
		est := defaultStage(n, writer, engine)
		if len(ds) > 0 {
			est = median(ds)
		}
		out = append(out, briefStage{n, est})
	}
	return out
}

// defaultStage is a stage's duration before any run has one: seconds on
// an ordinary laptop's CPU. The AI writer is a local model's (a cloud one
// is quicker); Kokoro speaks on the CPU, Piper is lighter, the system
// voices quicker still.
func defaultStage(stage, writer, engine string) float64 {
	switch stage {
	case BriefStageSources:
		return 5
	case BriefStageWriting:
		if writer == "ai" {
			return 90
		}
		return 1
	case BriefStageAfter:
		return 2
	case BriefStageVoice:
		switch engine {
		case "kokoro":
			return 120
		case "piper":
			return 30
		case "say", "espeak-ng":
			return 15
		}
		return 60 // a cloud voice, or one not known
	case BriefStageEncode:
		return 10
	case BriefStageCopy:
		return 3
	}
	return 5
}

func median(xs []float64) float64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	if n := len(s); n%2 == 1 {
		return s[n/2]
	} else {
		return (s[n/2-1] + s[n/2]) / 2
	}
}

// stagesTotal is the stages' expected total (seconds).
func stagesTotal(st []briefStage) float64 {
	sum := 0.0
	for _, s := range st {
		sum += s.est
	}
	return sum
}
