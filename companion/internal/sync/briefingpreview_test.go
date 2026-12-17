// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/briefing/ai"
	"quaver/internal/device"
)

// previewCard is a card with two albums, an episode and a playlist.
func previewCard(t *testing.T) string {
	t.Helper()
	mount := t.TempDir()
	st, _, err := device.LoadStateFrom(mount)
	if err != nil {
		t.Fatal(err)
	}
	st.Songs = map[string]device.SongState{}
	for i, so := range []struct{ artist, album, title string }{
		{"Bach", "Cello Suites", "Prelude"}, {"Bach", "Cello Suites", "Allemande"},
		{"Khruangbin", "Mordechai", "First Class"}, {"Khruangbin", "Mordechai", "Time"},
	} {
		p := "Music/" + so.artist + "/" + so.album + "/0" + string(rune('1'+i%2)) + " " + so.title + ".mp3"
		writeFile(t, filepath.Join(mount, p))
		id := "s" + string(rune('0'+i))
		st.Songs[id] = device.SongState{Path: p, Artist: so.artist, Album: so.album, Title: so.title, AlbumID: so.album}
	}
	ep := "Podcasts/Show/2026-12-16 News.mp3"
	writeFile(t, filepath.Join(mount, ep))
	st.Podcasts = map[string]device.EpisodeState{"k": {Path: ep, Show: "Show", Title: "News",
		Published: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}}
	if err := st.Save(mount); err != nil {
		t.Fatal(err)
	}
	pl := filepath.Join(mount, "Playlists", "Morning.m3u8")
	os.MkdirAll(filepath.Dir(pl), 0o755)
	os.WriteFile(pl, []byte("/Music/Khruangbin/Mordechai/02 Time.mp3\n/Music/Bach/Cello Suites/01 Prelude.mp3\n"), 0o644)
	return mount
}

func writeFile(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

type previewProv struct {
	reply string
	err   error
}

func (p *previewProv) Name() string { return "tiny" }
func (p *previewProv) Cloud() bool  { return false }
func (p *previewProv) Generate(context.Context, ai.Request) (ai.Result, error) {
	return ai.Result{Text: p.reply}, p.err
}

// DB-T12's Preview pick: the pick from the card now, who made it and why,
// and nothing written.
func TestPreviewAfter(t *testing.T) {
	mount := previewCard(t)
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	oldProv := afterProvider
	defer func() { afterProvider = oldProv }()
	var prov ai.Provider
	afterProvider = func(*briefing.Config) ai.Provider { return prov }
	cfg := &briefing.Config{Timezone: "UTC", After: briefing.Settings{"mode": "music"}}
	ctx := context.Background()

	// the writer isn't AI: the rules, and why
	r, err := PreviewAfter(ctx, mount, cfg, now)
	if err != nil || r.Pick.Empty() || r.Pick.By != "rules" || r.Rules != "the writer isn't AI" || r.Model != "" {
		t.Fatalf("%+v %v", r, err)
	}
	// AI, not set up
	cfg.Writer.Kind = "ai"
	if r, err = PreviewAfter(ctx, mount, cfg, now); err != nil || r.Rules != "the AI writer isn't set up (quaver briefing setup)" {
		t.Fatalf("%+v %v", r, err)
	}
	// AI: its pick and its reason
	prov = &previewProv{reply: `{"ids":["a2"],"reason":"Something warm for a cool morning."}`}
	if r, err = PreviewAfter(ctx, mount, cfg, now); err != nil || r.Pick.By != "ai:tiny" || r.Rules != "" || r.Model != "tiny" ||
		r.Pick.Reason != "Something warm for a cool morning." || !strings.Contains(r.Pick.Paths[0], "Khruangbin") {
		t.Fatalf("%+v %v", r, err)
	}
	// AI, an answer that can't be used: the rules, and why
	prov = &previewProv{reply: "I'd play some jazz!"}
	if r, err = PreviewAfter(ctx, mount, cfg, now); err != nil || r.Pick.By != "rules" || r.Pick.Empty() ||
		!strings.HasPrefix(r.Rules, "the AI's pick wasn't usable: the reply isn't the JSON asked for") {
		t.Fatalf("%+v %v", r, err)
	}
	// AI, asked for the rules: no note
	prov = &previewProv{err: errors.New("never asked")}
	cfg.After = briefing.Settings{"mode": "podcast", "pick": "rules"}
	if r, err = PreviewAfter(ctx, mount, cfg, now); err != nil || r.Rules != "" || r.Model != "" ||
		len(r.Pick.Paths) != 1 || !strings.Contains(r.Pick.Paths[0], "News") {
		t.Fatalf("%+v %v", r, err)
	}
	// a playlist, from the card's
	names, err := CardPlaylists(mount)
	if err != nil || len(names) != 1 || names[0] != "Morning" {
		t.Fatalf("%v %v", names, err)
	}
	cfg.After = briefing.Settings{"mode": "playlist", "playlist": "Morning"}
	if r, err = PreviewAfter(ctx, mount, cfg, now); err != nil || len(r.Pick.Paths) != 2 || r.Rules != "" {
		t.Fatalf("%+v %v", r, err)
	}
	cfg.After = briefing.Settings{"mode": "playlist", "playlist": "Evening"}
	if _, err = PreviewAfter(ctx, mount, cfg, now); err == nil || !strings.Contains(err.Error(), `no playlist "Evening"`) {
		t.Fatal(err)
	}
	// nothing set
	cfg.After = nil
	if r, err = PreviewAfter(ctx, mount, cfg, now); err != nil || !r.Pick.Empty() {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(mount, ".quaver", "briefing-next.m3u8")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the preview wrote the pick:", err)
	}
}
