// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"math"
	"time"
)

// The comfort learner (BSA-T07): the clothing question's answers move the
// temperatures the briefing's clothing advice is worked out from
// (briefing.Comfort). "Too cold" means the advice let them dress too
// lightly: a jacket from a warmer temperature, and dressing light only
// when it's hotter. "Too warm" is the other way. "Right" changes nothing
// but counts, for the TUI's confidence. A value set by the person
// (Score.Manual) is never changed, and the profile's own "a jacket if under
// 15" still wins in Advise.

// The comfort keys learned, in preferences.json's "comfort" section.
const (
	KeyJacketBelow = "jacket_below_c"
	KeyHotAt       = "hot_at_c"
)

// briefing.Comfort's other keys, with the same names (BSA-T09's screen
// can set them). Nothing learns them; a value there is used as it is.
const (
	KeyLayersSwing = "layers_swing_c"
	KeyUVHighAt    = "uv_high_at"
	KeyRainPct     = "rain_pct"
)

// ComfortStep is how far one answer moves a temperature, in °C.
const ComfortStep = 1.0

// The bounds the learned temperatures stay within, in °C. Dressing light
// always starts at least ComfortGap above the jacket temperature.
const (
	JacketMin  = 10.0
	JacketMax  = 26.0
	HotMin     = 22.0
	HotMax     = 38.0
	ComfortGap = 6.0
)

// Where a learned temperature starts from: briefing.DefaultComfort's
// (briefing's tests check they agree; this package can't import it).
const (
	DefaultJacketC = 18.0
	DefaultHotC    = 30.0
)

// Comfort is briefing.Comfort's fields, as the preferences give them (zero:
// the default), for briefing to convert: briefing.Comfort(learn.ComfortOf(p,
// now)). Same names, types and order.
type Comfort struct {
	JacketBelowC float64
	LayersSwingC float64
	HotAtC       float64
	UVHighAt     float64
	RainPct      float64
}

func init() {
	Register("comfort", learnComfort, KindClothing)
}

// learnComfort is the learner: each day's last answer, oldest first. Away
// from the card, a briefing reads the comfort from this computer's copy of
// the preferences (BSA-T06's SaveCopy).
func learnComfort(log *Log, p *Preferences, now time.Time) error {
	for _, c := range lastPerDay(log.Clothing) {
		applyAnswer(p.Comfort, c, now)
	}
	return nil
}

// lastPerDay is each day's last answer, by day (a question answered twice,
// on two players, counts once).
func lastPerDay(cs []Clothing) []Clothing {
	idx := map[string]int{}
	var out []Clothing
	for _, c := range cs {
		if i, ok := idx[c.Day]; ok {
			out[i] = c
			continue
		}
		idx[c.Day] = len(out)
		out = append(out, c)
	}
	return out
}

func applyAnswer(s Scores, c Clothing, now time.Time) {
	jacket := valueOr(s, KeyJacketBelow, DefaultJacketC)
	hot := valueOr(s, KeyHotAt, DefaultHotC)
	var step float64
	var reason string
	switch c.Answer {
	case TooCold:
		step, reason = ComfortStep, "too cold on "+c.Day
	case TooWarm:
		step, reason = -ComfortStep, "too warm on "+c.Day
	case Right:
		reason = "right on " + c.Day
	default:
		return
	}
	nj := clamp(jacket+step, JacketMin, JacketMax)
	nh := clamp(hot+step, HotMin, HotMax)
	if s.isManual(KeyJacketBelow) {
		nj = jacket
	}
	if s.isManual(KeyHotAt) {
		nh = hot
	}
	// keep the gap: move the other one if one stopped at a bound
	if nh < nj+ComfortGap {
		if !s.isManual(KeyHotAt) {
			nh = math.Min(nj+ComfortGap, HotMax)
		}
		if nh < nj+ComfortGap && !s.isManual(KeyJacketBelow) {
			nj = nh - ComfortGap
		}
	}
	s.Set(KeyJacketBelow, nj, reason, now)
	s.Set(KeyHotAt, nh, reason, now)
}

func (s Scores) isManual(key string) bool {
	sc, ok := s[key]
	return ok && sc != nil && sc.Manual
}

func valueOr(s Scores, key string, def float64) float64 {
	if sc, ok := s[key]; ok && sc != nil {
		return sc.Value // comfort temperatures don't fade (Set)
	}
	return def
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// ComfortOf is the comfort the preferences give (zero fields are the
// defaults).
func ComfortOf(p *Preferences, now time.Time) Comfort {
	var c Comfort
	if p == nil {
		return c
	}
	// a learned value stays in bounds; one the person set is theirs
	get := func(key string, lo, hi float64) float64 {
		sc, ok := p.Comfort[key]
		switch {
		case !ok || sc == nil:
			return 0
		case sc.Manual:
			return sc.Value
		}
		return clamp(sc.Value, lo, hi)
	}
	asSet := func(key string) float64 {
		if sc, ok := p.Comfort[key]; ok && sc != nil && sc.Value > 0 {
			return sc.Value
		}
		return 0 // the default
	}
	c.JacketBelowC = get(KeyJacketBelow, JacketMin, JacketMax)
	c.HotAtC = get(KeyHotAt, HotMin, HotMax)
	c.LayersSwingC = asSet(KeyLayersSwing)
	c.UVHighAt = asSet(KeyUVHighAt)
	c.RainPct = asSet(KeyRainPct)
	return c
}
