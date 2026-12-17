// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/device"
)

// The noises' files: the loop exactly, made once and kept.
func TestGeneratedFiles(t *testing.T) {
	t.Setenv("QUAVER_CACHE_DIR", t.TempDir())
	old := Seconds
	Seconds = 6
	defer func() { Seconds = old }()
	stale := filepath.Join(CacheDir(), "generated", "brown-1.flac")
	os.MkdirAll(filepath.Dir(stale), 0o755)
	os.WriteFile(stale, []byte("x"), 0o644)

	all, errs := List("")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := all[1].File(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	for i, s := range all[:4] {
		if s.Cached || s.Size == 0 || s.Group != Generated || s.Credit != "Made by Quaver" {
			t.Errorf("before it's made: %+v", s)
		}
		p, err := s.File(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		x, comments := decodeFLAC(t, b)
		want, _ := Noises[i].Samples(6)
		if !slices.Equal(x, want) || !slices.Equal(comments, []string{"TITLE=" + s.Name, "ARTIST=Sounds"}) {
			t.Errorf("%s: not the loop, or its tags are %q", s.ID, comments)
		}
		was, _ := os.Stat(p)
		if _, err := s.File(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if now, _ := os.Stat(p); !now.ModTime().Equal(was.ModTime()) {
			t.Errorf("%s was made again", s.ID)
		}
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("an old version's file is left")
	}
	if all, _ = List(""); !all[0].Cached {
		t.Error("not listed as cached")
	}
}

func TestFolder(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"Sea.flac", "tape.OPUS", "song.mp3", ".hidden.flac", "._Sea.flac", "cover.jpg", "README"} {
		os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "empty.flac"), nil, 0o644)
	os.Mkdir(filepath.Join(dir, "more.flac"), 0o755)
	all, errs := List(dir)
	var got []string
	for _, s := range all {
		if s.Group == Yours {
			got = append(got, s.CardName()+s.Ext+" "+s.Note)
		}
	}
	want := []string{"50 Sea.flac ", "50 song.mp3 " + noteLossy, "50 tape.opus " + noteOpus}
	if !slices.Equal(got, want) || len(errs) > 0 {
		t.Errorf("%q %v", got, errs)
	}
	if all, errs := List(filepath.Join(dir, "none")); len(errs) != 1 || len(all) < 4 {
		t.Errorf("a folder that isn't there: %d sounds, %v", len(all), errs)
	}
	if _, err := CheckFolder(filepath.Join(dir, "README")); err == nil {
		t.Error("a file taken as a folder")
	}
	t.Setenv("HOME", dir)
	os.Mkdir(filepath.Join(dir, "Sounds"), 0o755)
	if p, err := CheckFolder("~/Sounds"); err != nil || p != filepath.Join(dir, "Sounds") {
		t.Errorf("%q %v", p, err)
	}
}

func TestChoose(t *testing.T) {
	all := []Sound{{ID: "brown"}, {ID: "yours:a.flac", Group: Yours}, {ID: "yours:b.flac", Group: Yours}}
	items := []string{"brown", AllYours}
	if !Chosen(items, "yours:later.flac") || Chosen(items, "pink") {
		t.Error("Chosen")
	}
	for _, c := range []struct {
		items []string
		id    string
		on    bool
		want  []string
	}{
		{items, "brown", true, items},
		{items, "brown", false, []string{AllYours}},
		{items, "pink", true, []string{"brown", AllYours, "pink"}},
		{items, "yours:a.flac", false, []string{"brown", "yours:b.flac"}},
		{items, AllYours, false, []string{"brown"}},
		{[]string{"yours:a.flac", "brown"}, AllYours, false, []string{"yours:a.flac", "brown"}},
	} {
		if got := Choose(c.items, all, c.id, c.on); !slices.Equal(got, c.want) {
			t.Errorf("%q, %s %v: %q, want %q", c.items, c.id, c.on, got, c.want)
		}
	}
	if !slices.Equal(items, []string{"brown", AllYours}) {
		t.Error("the items given were changed")
	}
}

func TestFind(t *testing.T) {
	all := []Sound{{ID: "white", Name: "White noise"}, {ID: "pink", Name: "Pink noise"}, {ID: "yours:My Rain.mp3", Name: "My Rain"}}
	for in, want := range map[string]string{"WHITE": "white", "pink noise": "pink", "rain": "yours:My Rain.mp3", "my rain.mp3": "yours:My Rain.mp3"} {
		if s, err := Find(all, in); err != nil || s.ID != want {
			t.Errorf("%q: %q %v", in, s.ID, err)
		}
	}
	if _, err := Find(all, "noise"); err == nil || !strings.Contains(err.Error(), "White noise, Pink noise") {
		t.Errorf("two matches: %v", err)
	}
	if _, err := Find(all, ""); err == nil {
		t.Error("an empty name found something")
	}
}

func TestForCard(t *testing.T) {
	all := []Sound{{ID: "brown", Name: "Brown noise", Size: 10}, {ID: "fan", Name: "Fan", Size: 5}, {ID: "yours:a.flac", Group: Yours, Size: 3, Cached: true}}
	set := config.DeviceSounds{Enabled: true, Items: []string{"brown", AllYours, "rain"}}
	es := ForCard(set, all, map[string]device.SoundState{"brown": {Size: 11}, "yours:z.mp3": {Name: "z", Size: 100, From: "mac-mini"}, "rain": {Name: "Rain", Size: 7}})
	var ids []string
	for _, e := range es {
		ids = append(ids, e.ID)
	}
	if !slices.Equal(ids, []string{"brown", "fan", "rain", "yours:a.flac", "yours:z.mp3"}) {
		t.Fatalf("%q", ids)
	}
	if !es[0].OnCard || es[1].Chosen || es[1].OnCard || es[3].OnCard || !es[4].Chosen || es[4].Elsewhere != "mac-mini" {
		t.Errorf("%+v", es)
	}
	if n, size := Total(es); n != 4 || size != 11+7+3+100 {
		t.Errorf("%d sounds, %d bytes", n, size)
	}
}

func TestTurnAndAddYours(t *testing.T) {
	var set config.DeviceSounds
	if AddYours(&set) {
		t.Error("the folder turned Sounds on")
	}
	Turn(&set, true)
	if !set.Enabled || !slices.Equal(set.Items, []string{"brown", "pink", "white", "fan", AllYours}) || AddYours(&set) {
		t.Errorf("%+v", set)
	}
	set.Items = []string{"pink"}
	Turn(&set, false)
	Turn(&set, true)
	if !slices.Equal(set.Items, []string{"pink"}) {
		t.Errorf("off and on lost the choice: %q", set.Items)
	}
	if !AddYours(&set) || !Chosen(set.Items, "yours:x.flac") {
		t.Errorf("%q", set.Items)
	}
}

func TestPlayer(t *testing.T) {
	has := func(names ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			if slices.Contains(names, n) {
				return "/bin/" + n, nil
			}
			return "", errors.New("none")
		}
	}
	for _, c := range []struct {
		goos, path string
		has        []string
		want       string
	}{
		{"darwin", "x.flac", []string{"afplay", "ffplay"}, "/bin/afplay x.flac"},
		{"linux", "x.flac", []string{"aplay", "paplay"}, "/bin/paplay x.flac"},
		{"linux", "x.flac", []string{"aplay"}, ""},
		{"linux", "x.WAV", []string{"aplay"}, "/bin/aplay -q x.WAV"},
	} {
		if got := strings.Join(player(c.goos, c.path, has(c.has...)), " "); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}
