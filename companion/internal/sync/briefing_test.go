// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"quaver/internal/briefing"
)

// DB-T01: the briefing is made after the podcasts, with what the sync put
// on the card; a failing source or episode maker never fails the sync.
func TestSyncMakesTheBriefing(t *testing.T) {
	e := newEnv(t)
	type made struct {
		mount string
		f     briefing.Facts
		s     briefing.Script
	}
	var got []made
	produceErr := error(nil)
	briefing.Produce = func(ctx context.Context, mount string, f briefing.Facts, s briefing.Script, cfg *briefing.Config, log *slog.Logger) error {
		got = append(got, made{mount, f, s})
		return produceErr
	}
	defer func() { briefing.Produce = nil }()
	d := e.deps()
	d.Briefing = &briefing.Config{Enabled: true, Sections: []briefing.SectionConfig{
		{ID: "weather", Kind: briefing.KindWeather, Enabled: true}, // no place: left out
		{ID: "new-on-card", Kind: briefing.KindNewOnCard, Enabled: true},
	}}
	sync := func() {
		t.Helper()
		s, err := Open(context.Background(), e.card, e.srv.Client(), d, false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.Prepare(context.Background()); err != nil {
			t.Fatal(err)
		}
		r, err := s.Execute(context.Background())
		s.Finish(false, r, err)
		if err != nil {
			t.Fatal(err)
		}
	}
	sync()
	if len(got) != 1 || got[0].mount != e.card {
		t.Fatalf("made %d briefings", len(got))
	}
	f := got[0].f
	if len(f.Sections) != 1 || f.Sections[0].ID != "new-on-card" || len(f.Warnings) != 1 || len(f.Sections[0].Items) == 0 {
		t.Fatalf("%+v", f)
	}
	for _, it := range f.Sections[0].Items {
		if it.Fields["album"] == "" || it.Fields["songs"] == "" || it.Fields["songs"] == "0" {
			t.Fatalf("%+v", it)
		}
	}
	// nothing new the second time; the episode maker failing is a warning
	produceErr = errors.New("no voice")
	sync()
	if len(got) != 2 || len(got[1].f.Sections[0].Items) != 0 {
		t.Fatalf("%+v", got)
	}
	// off: none
	d.Briefing.Enabled = false
	sync()
	d.Briefing = nil
	sync()
	if len(got) != 2 {
		t.Fatalf("made %d", len(got))
	}
}
