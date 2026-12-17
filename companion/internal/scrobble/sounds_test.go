// SPDX-License-Identifier: GPL-2.0-or-later
package scrobble

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"quaver/internal/device"
)

// Sounds are never scrobbled or searched for (SFS-T02), from either log; a
// song with a noise's name still is.
func TestSoundsNeverScrobbled(t *testing.T) {
	m := t.TempDir()
	os.MkdirAll(filepath.Join(m, ".rockbox"), 0o755)
	os.WriteFile(filepath.Join(m, PlaybackLog), []byte(
		"1700000000:180000:180000:/Sounds/01 Brown noise.flac\n"+
			"1700000100:180000:180000:/sounds/put there by hand.mp3\n"+
			"1700000200:150000:200000:/Music/Sounds/White noise.flac\n"), 0o644)
	os.WriteFile(filepath.Join(m, LogName), []byte("#AUDIOSCROBBLER/1.1\n#TZ/UTC\n"+
		"Sounds\t\tBrown noise\t\t180\tL\t1700000300\t\n"+
		"Quaver\t\tBrown noise\t\t180\tL\t1700000350\t\n"+ // as it was tagged before
		"<Untagged>\t\t50 My rain.mp3\t-1\t180\tL\t1700000400\t\n"+
		"Field Recordings\tRain\tMy rain\t1\t180\tL\t1700000500\t\n"+
		"Disclosure\tSettle\tBrown noise\t1\t200\tL\t1700000600\t\n"+
		"Band\tLP\tMy rain\t1\t200\tL\t1700000700\t\n"), 0o644)
	st, _ := device.LoadState(m)
	st.Songs["s1"] = device.SongState{Path: "Music/Sounds/White noise.flac"}
	st.Songs["s2"] = device.SongState{Path: "Music/x.flac", Artist: "Band", Album: "LP", Title: "My rain"}
	st.Sounds = map[string]device.SoundState{
		"brown":             {Path: "Sounds/01 Brown noise.flac", Name: "Brown noise", Credit: "Made by Quaver"},
		"yours:My rain.mp3": {Path: "Sounds/50 My rain.mp3", Name: "My rain", Credit: "Your own file"}}
	api := &recorder{}
	res, err := Process(context.Background(), m, st, api, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Unix(1800000000, 0), false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Sounds != 6 || res.Submitted != 2 || !slices.Equal(api.scrobbled, []string{"s1", "s2"}) {
		t.Fatalf("%+v, scrobbled %v", res, api.scrobbled)
	}
	if !slices.Equal(api.searched, []string{"Disclosure Brown noise"}) { // a song, only not on the card
		t.Fatalf("searched %q", api.searched)
	}
}
