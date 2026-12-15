// SPDX-License-Identifier: GPL-2.0-or-later
package scrobble

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"quaver/internal/device"
	"quaver/internal/subsonic"
)

// recorder is an API that records every call.
type recorder struct {
	scrobbled []string
	searched  []string
}

func (r *recorder) Scrobble(_ context.Context, id string, _ time.Time) error {
	r.scrobbled = append(r.scrobbled, id)
	return nil
}

func (r *recorder) Search(_ context.Context, q string, _ int) ([]subsonic.Song, error) {
	r.searched = append(r.searched, q)
	return nil, nil
}

// Plays of anything under /Podcasts are never scrobbled, and never go
// through the server search fallback (B1-T40): from the play log (by path,
// whatever its case) and from the Audioscrobbler log (by the episode's
// title or, untagged, its file name).
func TestPodcastsNeverScrobbled(t *testing.T) {
	m := t.TempDir()
	os.MkdirAll(filepath.Join(m, ".rockbox"), 0o755)
	os.WriteFile(filepath.Join(m, PlaybackLog), []byte(
		"1700000000:3000000:3600000:/Podcasts/Show A/2024-05-01 Episode One.mp3\n"+
			"1700000100:3000000:3600000:/podcasts/Show B/2024-05-02 Unknown To Quaver.mp3\n"+
			"1700000200:150000:200000:/Music/Alpha/First (2019)/01-01 Song s1.flac\n"), 0o644)
	os.WriteFile(filepath.Join(m, LogName), []byte("#AUDIOSCROBBLER/1.1\n#TZ/UTC\n"+
		"Show A Host\tShow A\tEpisode One\t\t3600\tL\t1700000300\t\n"+
		"<Untagged>\t\t2024-05-01 Episode One.mp3\t-1\t3600\tL\t1700000400\t\n"+
		"Somebody\tSomewhere\tNot On The Card\t1\t200\tL\t1700000500\t\n"), 0o644)
	st, _ := device.LoadState(m)
	st.Songs["s1"] = device.SongState{Path: "Music/Alpha/First (2019)/01-01 Song s1.flac"}
	st.Podcasts["k1"] = device.EpisodeState{Path: "Podcasts/Show A/2024-05-01 Episode One.mp3", Title: "Episode One", Show: "Show A"}
	api := &recorder{}
	res, err := Process(context.Background(), m, st, api, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Unix(1800000000, 0), false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Podcasts != 4 || res.Submitted != 1 || res.Unmatched != 1 {
		t.Fatalf("%+v", res)
	}
	if len(api.scrobbled) != 1 || api.scrobbled[0] != "s1" {
		t.Fatalf("scrobbled %v", api.scrobbled)
	}
	// only the song that isn't on the card is searched for
	if len(api.searched) != 1 || api.searched[0] != "Somebody Not On The Card" {
		t.Fatalf("searched %v", api.searched)
	}
	ix := NewIndex(st)
	if ix.Match(context.Background(), api, Entry{Artist: "Show A Host", Title: "Episode One"}) != "" || len(api.searched) != 1 {
		t.Fatal("Match looked up a podcast episode")
	}
}
