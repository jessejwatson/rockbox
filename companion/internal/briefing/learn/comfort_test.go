// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"strings"
	"testing"
	"time"
)

var ct0 = time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)

func answer(day, a string) Clothing { return Clothing{Time: ct0, Day: day, Answer: a} }

func learnAnswers(t *testing.T, p *Preferences, cs ...Clothing) {
	t.Helper()
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	if err := learnComfort(&Log{Clothing: cs}, p, ct0); err != nil {
		t.Fatal(err)
	}
}

func TestComfortAnswers(t *testing.T) {
	cases := []struct {
		name         string
		answers      []string
		jacket, hot  float64
		n            int
		reasonPrefix string
	}{
		{"too cold raises", []string{TooCold}, 19, 31, 1, "too cold"},
		{"too warm lowers", []string{TooWarm}, 17, 29, 1, "too warm"},
		{"right only counts", []string{Right}, 18, 30, 1, "right"},
		{"two days add up", []string{TooCold, TooCold}, 20, 32, 2, "too cold"},
		{"they cancel", []string{TooCold, TooWarm}, 18, 30, 2, "too warm"},
	}
	for _, c := range cases {
		p := New()
		var cs []Clothing
		for i, a := range c.answers {
			cs = append(cs, answer(time.Date(2026, 12, 20+i, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), a))
		}
		learnAnswers(t, p, cs...)
		j, h := p.Comfort[KeyJacketBelow], p.Comfort[KeyHotAt]
		if j.Value != c.jacket || h.Value != c.hot || j.N != c.n || !strings.HasPrefix(j.Reason, c.reasonPrefix) {
			t.Errorf("%s: jacket %+v hot %+v, want %v/%v n %d", c.name, j, h, c.jacket, c.hot, c.n)
		}
	}
}

func TestComfortBounds(t *testing.T) {
	p := New()
	var cold, warm []Clothing
	for i := 0; i < 40; i++ {
		day := ct0.AddDate(0, 0, -40+i).Format("2006-01-02")
		cold = append(cold, answer(day, TooCold))
		warm = append(warm, answer(day, TooWarm))
	}
	learnAnswers(t, p, cold...)
	if j, h := p.Comfort[KeyJacketBelow].Value, p.Comfort[KeyHotAt].Value; j != JacketMax || h != HotMax {
		t.Errorf("after 40 too-cold: jacket %v hot %v, want %v %v", j, h, JacketMax, HotMax)
	}
	learnAnswers(t, p, warm...)
	if j, h := p.Comfort[KeyJacketBelow].Value, p.Comfort[KeyHotAt].Value; j != JacketMin || h != HotMin {
		t.Errorf("after 40 too-warm: jacket %v hot %v, want %v %v", j, h, JacketMin, HotMin)
	}
	// the gap holds at every step
	p = New()
	for _, c := range append(cold, warm...) {
		learnAnswers(t, p, c)
		if j, h := p.Comfort[KeyJacketBelow].Value, p.Comfort[KeyHotAt].Value; h < j+ComfortGap || j < JacketMin || j > JacketMax || h < HotMin || h > HotMax {
			t.Fatalf("out of bounds: jacket %v hot %v", j, h)
		}
	}
}

func TestComfortManualWins(t *testing.T) {
	p := New()
	p.Comfort.Manual(KeyJacketBelow, 15, ct0)
	learnAnswers(t, p, answer("2026-12-22", TooCold), answer("2026-12-21", TooCold))
	if j := p.Comfort[KeyJacketBelow]; j.Value != 15 || !j.Manual {
		t.Errorf("manual jacket changed: %+v", j)
	}
	if h := p.Comfort[KeyHotAt].Value; h != 32 {
		t.Errorf("hot %v, want 32 (still learned)", h)
	}
	// a manual value outside the bounds is the person's
	p.Comfort.Manual(KeyJacketBelow, 8, ct0)
	if c := ComfortOf(p, ct0); c.JacketBelowC != 8 {
		t.Errorf("ComfortOf manual 8: %v", c.JacketBelowC)
	}
}

// briefing.Comfort's other keys, set on BSA-T09's screen, reach Advise as
// they are; with none, the defaults.
func TestComfortOtherKeys(t *testing.T) {
	p := New()
	if c := ComfortOf(p, ct0); c != (Comfort{}) {
		t.Errorf("empty: %+v, want zero (the defaults)", c)
	}
	p.Comfort.Manual(KeyLayersSwing, 8, ct0)
	p.Comfort.Manual(KeyUVHighAt, 4, ct0)
	p.Comfort.Manual(KeyRainPct, 60, ct0)
	c := ComfortOf(p, ct0)
	if c.LayersSwingC != 8 || c.UVHighAt != 4 || c.RainPct != 60 {
		t.Errorf("ComfortOf: %+v", c)
	}
	if c.JacketBelowC != 0 || c.HotAtC != 0 {
		t.Errorf("unset jacket/hot: %+v, want zero", c)
	}
}

func TestComfortLastAnswerPerDay(t *testing.T) {
	p := New()
	learnAnswers(t, p, answer("2026-12-22", TooCold), answer("2026-12-22", TooWarm))
	if j := p.Comfort[KeyJacketBelow]; j.Value != 17 || j.N != 1 {
		t.Errorf("jacket %+v, want 17 from the day's last answer only", j)
	}
}

func TestComfortUnknownAnswerIgnored(t *testing.T) {
	p := New()
	learnAnswers(t, p, answer("2026-12-22", "freezing"))
	if len(p.Comfort) != 0 {
		t.Errorf("learned from an unknown answer: %+v", p.Comfort)
	}
}
