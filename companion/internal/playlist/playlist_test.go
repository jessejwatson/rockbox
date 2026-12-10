// SPDX-License-Identifier: GPL-2.0-or-later
package playlist

import (
	"os"
	"path/filepath"
	"reflect"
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
		base, dev, srv          []string
		final, star, unstar     []string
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
