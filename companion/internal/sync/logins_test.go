// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/known"
)

// SET-T01: a paid feed's login is in config.yaml (and the vault), and not in
// anything else a sync writes: the card, cards.yaml, the log. An older
// quaver left it in device.yaml and state.json: the next sync takes it out,
// and the show's episodes stay.
func TestFeedLoginsHidden(t *testing.T) {
	e := newPodEnv(t)
	logs := t.TempDir()
	t.Setenv("QUAVER_LOG_DIR", logs)
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	paid, broken := e.pods.FeedURL("a")+"?auth=SECRET1", strings.Replace(e.pods.FeedURL("gone"), "://", "://me:SECRET2@", 1)
	e.subs = []config.Subscription{{Title: "Show A", FeedURL: paid}, {Title: broken, FeedURL: broken}, {Title: "Show B", FeedURL: e.pods.FeedURL("b")}}
	e.dev.Podcasts.Shows, e.dev.Podcasts.Selected = "selected", []string{paid, broken}
	e.save()
	// as the older one wrote it
	raw, err := os.ReadFile(config.DevicePath(e.card))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("SECRET")) {
		t.Fatal("Save wrote a login")
	}
	raw = bytes.ReplaceAll(raw, []byte(config.HideLogin(paid)), []byte(paid))
	raw = bytes.ReplaceAll(raw, []byte(config.HideLogin(broken)), []byte(broken))
	if bytes.Count(raw, []byte("SECRET")) != 2 {
		t.Fatalf("the test's device.yaml:\n%s", raw)
	}
	for _, p := range []string{config.DevicePath(e.card), config.BackupPath(config.DevicePath(e.card))} {
		if err := os.WriteFile(p, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	reg := &known.Registry{Path: filepath.Join(config.Dir(), "cards.yaml")}
	run := func() *Result {
		t.Helper()
		log, done, err := NewLogger(nil)
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		if _, err := reg.Seen(e.card); err != nil {
			t.Fatal(err)
		}
		d := e.env.deps()
		d.Podcasts, d.Log, d.Cards = e.deps(), log, reg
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
		if len(r.Warnings) != 1 || strings.Contains(r.Warnings[0].Message+r.Warnings[0].Next+r.Warnings[0].Detail, "SECRET") {
			t.Errorf("warnings %+v", r.Warnings)
		}
		return r
	}
	run()
	want := strings.Join(e.podFiles(), "\n")
	if !strings.Contains(want, pA5) || strings.Contains(want, "Show B") {
		t.Fatalf("on the card:\n%s", want)
	}
	st, err := device.LoadState(e.card)
	if err != nil {
		t.Fatal(err)
	}
	for k, x := range st.Podcasts {
		x.FeedURL = paid
		st.Podcasts[k] = x
	}
	if err := st.Save(e.card); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second replaces state.json's backup
		if r := run(); r.Added > 0 {
			t.Errorf("downloaded again: %+v", r)
		}
	}
	if got := strings.Join(e.podFiles(), "\n"); got != want {
		t.Errorf("on the card now:\n%s", got)
	}
	for _, dir := range []string{e.card, logs, config.Dir()} {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, _ := os.ReadFile(p)
			if i := bytes.Index(b, []byte("SECRET")); i >= 0 || strings.Contains(p, "SECRET") {
				t.Errorf("%s: …%s…", p, b[max(0, i-100):min(len(b), max(i, 0)+10)])
			}
			return nil
		})
	}
}
