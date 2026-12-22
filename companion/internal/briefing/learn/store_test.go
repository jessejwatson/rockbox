// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestDecayHalvesEachHalfLife(t *testing.T) {
	s := Scores{}
	s.Bump("politics", 8, "listened", t0)
	for _, c := range []struct {
		after time.Duration
		want  float64
	}{{0, 8}, {HalfLife, 4}, {2 * HalfLife, 2}, {HalfLife / 2, 8 / math.Sqrt2}, {-time.Hour, 8}} {
		if got, _ := s.Get("politics", t0.Add(c.after)); !near(got, c.want) {
			t.Errorf("after %v: %v, want %v", c.after, got, c.want)
		}
	}
	if _, ok := s.Get("sport", t0); ok {
		t.Error("an unknown key is known")
	}
}

func TestBumpDecaysThenAdds(t *testing.T) {
	s := Scores{}
	s.Bump("science", 4, "listened", t0)
	s.Bump("science", -1, "skipped", t0.Add(HalfLife))
	sc := s["science"]
	if !near(sc.Value, 1) || sc.N != 2 || !sc.Updated.Equal(t0.Add(HalfLife)) || sc.Reason != "skipped" {
		t.Errorf("score %+v, want 4 halved, less 1: 1, n 2, skipped", *sc)
	}
}

func TestManualWins(t *testing.T) {
	s := Scores{}
	s.Bump("sport", 3, "listened", t0)
	s.Manual("sport", -10, t0)
	if s.Bump("sport", 5, "listened", t0.Add(time.Hour)) || s.Set("sport", 7, "x", t0.Add(time.Hour)) {
		t.Error("learning changed a manual score")
	}
	if v, _ := s.Get("sport", t0.Add(10*HalfLife)); v != -10 {
		t.Errorf("manual value %v, want -10, not decayed", v)
	}
	s.Unset("sport")
	if !s.Bump("sport", 1, "listened", t0) {
		t.Error("an unset key can't be learned again")
	}
}

func TestSetDoesNotDecay(t *testing.T) {
	s := Scores{}
	s.Set("jacket_below_c", 14, "too cold at 15", t0)
	s.Set("jacket_below_c", 15, "too cold at 16", t0.Add(HalfLife))
	if sc := s["jacket_below_c"]; sc.Value != 15 || sc.N != 2 {
		t.Errorf("%+v", *sc)
	}
}

func TestReset(t *testing.T) {
	p := New()
	p.News.Manual("sport", 1, t0)
	p.Comfort.Set("jacket_below_c", 14, "", t0)
	p.Music.Bump("jazz", 1, "", t0)
	p.SeenStories = []string{"a"}
	if err := p.Reset(SectionNews); err != nil || len(p.News) != 0 || len(p.Comfort) != 1 {
		t.Fatalf("news reset: %v %v", err, p)
	}
	if err := p.Reset(SectionSeen); err != nil || p.SeenStories != nil {
		t.Fatal("seen stories not reset")
	}
	if err := p.Reset(SectionAll); err != nil || len(p.Comfort)+len(p.Music) != 0 || p.Version != Version {
		t.Fatalf("all: %v %+v", err, p)
	}
	if p.Reset("weather") == nil {
		t.Error("an unknown section reset")
	}
}

func TestSaveLoadRoundTripKeepsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	p := New()
	p.News.Bump("science", 2.5, "listened twice", t0)
	p.News.Manual("sport", -5, t0)
	p.Comfort.Set("jacket_below_c", 13, "too cold at 14", t0)
	p.Comfort.Set("layers_swing_c", 8, "", t0)
	p.Music.Bump("artist:Nils Frahm", 1, "played to the end", t0)
	p.SeenStories = []string{"abc", "def"}
	p.other = map[string]json.RawMessage{"weather": json.RawMessage(`{"later":true}`)}
	if err := p.Save(dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, PrefsPath))
	for _, want := range []string{`"version": 1`, `"news": {`, `"scores": {`, `"jacket_below_c": {`, `"manual": true`, `"seen_stories": [`, `"weather": {`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("file has no %s:\n%s", want, b)
		}
	}
	q, rec, err := Load(dir)
	if err != nil || rec != nil {
		t.Fatal(err, rec)
	}
	if q.News["science"].Value != 2.5 || !q.News["sport"].Manual || q.Comfort["jacket_below_c"].Value != 13 ||
		q.Music["artist:Nils Frahm"].N != 1 || len(q.SeenStories) != 2 || !q.News["science"].Updated.Equal(t0) {
		t.Errorf("loaded %+v", q)
	}
	var compact bytes.Buffer
	json.Compact(&compact, q.other["weather"])
	if compact.String() != `{"later":true}` {
		t.Errorf("an unknown field was lost: %s", q.other["weather"])
	}
}

func TestLoadMissingIsEmpty(t *testing.T) {
	p, rec, err := Load(t.TempDir())
	if err != nil || rec != nil || p.Version != Version || p.News == nil || p.Comfort == nil || p.Music == nil {
		t.Fatalf("%+v %v %v", p, rec, err)
	}
}

func TestDamagedFileKeptAsBakAndStartsFresh(t *testing.T) {
	for name, body := range map[string]string{
		"not json":   `{"version": 1, "news": {`,
		"wrong type": `{"version": 1, "news": {"scores": {"sport": {"value": "high"}}}}`,
		"no version": `{"news": {"scores": {}}}`,
		"not object": `[1, 2]`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, PrefsPath)
			os.MkdirAll(filepath.Dir(path), 0o755)
			os.WriteFile(path, []byte(body), 0o644)
			p, rec, err := Load(dir)
			if err != nil || rec == nil || len(p.News) != 0 {
				t.Fatalf("%+v %v %v", p, rec, err)
			}
			if b, _ := os.ReadFile(path + ".bak"); string(b) != body {
				t.Errorf(".bak is %q", b)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Error("the damaged file is still in place")
			}
			p.News.Bump("x", 1, "", t0)
			if err := p.Save(dir); err != nil {
				t.Fatal(err)
			}
			if _, rec, err := Load(dir); err != nil || rec != nil {
				t.Errorf("after the save: %v %v", rec, err)
			}
		})
	}
}

func TestNewerVersionUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, PrefsPath)
	os.MkdirAll(filepath.Dir(path), 0o755)
	body := `{"version": 2, "news": {"scores": {}}, "brand_new": 1}`
	os.WriteFile(path, []byte(body), 0o644)
	if _, _, err := Load(dir); !IsNewer(err) {
		t.Fatalf("err %v, want ErrNewer", err)
	}
	if b, _ := os.ReadFile(path); string(b) != body {
		t.Error("a newer file was changed")
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Error("a newer file was put aside as damaged")
	}
}
