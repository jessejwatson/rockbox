// SPDX-License-Identifier: GPL-2.0-or-later
package playlist

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestRenderAndRead(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, Dir, "Gym.m3u8")
	err := Write(f, []Entry{{Path: "Music/Björk/Post (1995)/01-01 Army.flac", Duration: 200, Artist: "Björk", Title: "Army"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	s := string(b)
	if !strings.HasPrefix(s, "#EXTM3U\n#EXTINF:200,Björk - Army\n../Music/Björk/") {
		t.Fatal(s)
	}
	os.WriteFile(f, []byte(s+"/Music/Abs/x.mp3\r\nMusic\\Win\\y.mp3\n../../escape.mp3\n"), 0o644)
	got, _ := Read(f)
	want := []string{"Music/Björk/Post (1995)/01-01 Army.flac", "Music/Abs/x.mp3", "Playlists/Music/Win/y.mp3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestSafeName(t *testing.T) {
	if SafeName("Road/Trip?") != "Road_Trip_.m3u8" || SafeName("favourites") != "favourites (server).m3u8" {
		t.Fatal(SafeName("Road/Trip?"))
	}
}

func TestMerge(t *testing.T) {
	cases := []struct {
		base, dev, srv      []string
		final, star, unstar []string
	}{
		// device add + server add
		{[]string{"a"}, []string{"a", "b"}, []string{"a", "c"}, []string{"a", "b", "c"}, []string{"b"}, nil},
		// device removes a, server unchanged
		{[]string{"a", "b"}, []string{"b"}, []string{"a", "b"}, []string{"b"}, nil, []string{"a"}},
		// server removes, device unchanged
		{[]string{"a", "b"}, []string{"a", "b"}, []string{"b"}, []string{"b"}, nil, nil},
		// both remove the same
		{[]string{"a"}, []string{}, []string{}, []string{}, nil, nil},
		// missing device file: no device changes
		{[]string{"a"}, nil, []string{"a", "z"}, []string{"a", "z"}, nil, nil},
		// first sync: empty base, device has songs, server has songs
		{nil, []string{"d"}, []string{"s"}, []string{"d", "s"}, []string{"d"}, nil},
	}
	for i, c := range cases {
		f, s, u := Merge(c.base, c.dev, c.srv)
		if !eq(f, c.final) || !eq(s, c.star) || !eq(u, c.unstar) {
			t.Errorf("case %d: got %v %v %v", i, f, s, u)
		}
	}
}

func eq(a, b []string) bool { return len(a) == len(b) && (len(a) == 0 || reflect.DeepEqual(a, b)) }

func TestMergeList(t *testing.T) {
	base := []string{"a", "b", "c"}
	cases := []struct {
		name                 string
		base, device, server []string
		final, add           []string
		remove               []int
	}{
		{"no change", base, base, base, base, nil, nil},
		{"device adds", base, []string{"a", "b", "c", "d"}, base, []string{"a", "b", "c", "d"}, []string{"d"}, nil},
		{"device removes", base, []string{"a", "c"}, base, []string{"a", "c"}, nil, []int{1}},
		{"device reorders: nothing to send", base, []string{"c", "a", "b"}, base, base, nil, nil},
		{"both edit", base, []string{"a", "c", "x"}, []string{"a", "b", "c", "y"},
			[]string{"a", "c", "y", "x"}, []string{"x"}, []int{1}},
		{"server removed what the device kept", base, base, []string{"a", "c"}, []string{"a", "c"}, nil, nil},
		{"both add the same", base, []string{"a", "b", "c", "z"}, []string{"a", "b", "c", "z"},
			[]string{"a", "b", "c", "z"}, nil, nil},
		{"device removes a song the server has twice", base, []string{"a", "c"}, []string{"a", "b", "c", "b"},
			[]string{"a", "c"}, nil, []int{1, 3}},
		{"device adds a song twice", base, []string{"a", "b", "c", "d", "d"}, base, []string{"a", "b", "c", "d"}, []string{"d"}, nil},
		{"no base: only additions", nil, []string{"a", "d"}, base, []string{"a", "b", "c", "d"}, []string{"d"}, nil},
		// B1-T18, deliberate: the server removed b and added it again (now at
		// the end) since the base; the device's removal still wins
		{"device removes a song the server re-added", base, []string{"a", "c"}, []string{"a", "c", "b"},
			[]string{"a", "c"}, nil, []int{2}},
		{"device removes, the server edited other songs", base, []string{"a", "c"}, []string{"a", "b", "c", "y"},
			[]string{"a", "c", "y"}, nil, []int{1}},
	}
	for _, c := range cases {
		m := MergeList(c.base, c.device, c.server)
		if !slices.Equal(m.Final, c.final) || !slices.Equal(m.Add, c.add) || !slices.Equal(m.Remove, c.remove) {
			t.Errorf("%s: %+v", c.name, m)
		}
		if m.Changed() != (len(c.add)+len(c.remove) > 0) {
			t.Errorf("%s: changed", c.name)
		}
	}
}
