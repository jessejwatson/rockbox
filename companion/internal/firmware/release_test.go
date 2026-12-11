// SPDX-License-Identifier: GPL-2.0-or-later
package firmware

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstallRealRelease installs a real release built by
// tools/quaver-release.sh onto a temp card that already has user files.
// Opt-in, from companion/: QUAVER_RELEASE_DIR="$PWD/../dist" go test ./internal/firmware -run RealRelease
func TestInstallRealRelease(t *testing.T) {
	dir := os.Getenv("QUAVER_RELEASE_DIR")
	if dir == "" {
		t.Skip("QUAVER_RELEASE_DIR not set (run tools/quaver-release.sh first)")
	}
	zips, _ := filepath.Glob(filepath.Join(dir, "quaver-*-erosq.zip"))
	if len(zips) != 1 {
		t.Fatalf("want one quaver-*-erosq.zip in %s, got %v", dir, zips)
	}
	zipPath, sumsPath := zips[0], filepath.Join(dir, "SHA256SUMS")
	if err := Verify(zipPath, sumsPath); err != nil {
		t.Fatalf("Verify: %v", err)
	}

	card := t.TempDir()
	user := map[string]string{
		".rockbox/config.cfg":              "appearance: dark\n",
		".rockbox/database_0.tcd":          "db",
		".rockbox/most-recent.bmark":       "bm",
		".rockbox/playback.log":            "1:2:3:/Music/a.mp3\n",
		".rockbox/tagnavi_user.config":     "# my views\n",
		".rockbox/quaver.version":          "0.0.1+old\n",
		".rockbox/themes/quaver-light.cfg": "stale\n",
	}
	for rel, body := range user {
		p := filepath.Join(card, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	n, err := Install(card, zipPath, "")
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if n < 100 {
		t.Fatalf("installed only %d files", n)
	}
	for _, rel := range []string{".rockbox/config.cfg", ".rockbox/database_0.tcd", ".rockbox/most-recent.bmark",
		".rockbox/playback.log", ".rockbox/tagnavi_user.config"} {
		if got := read(filepath.Join(card, rel)); got != user[rel] {
			t.Errorf("%s changed: %q", rel, got)
		}
	}
	if got := read(filepath.Join(card, ".rockbox/themes/quaver-light.cfg")); got == "stale\n" {
		t.Error("themes/quaver-light.cfg was not updated")
	}
	if _, err := os.Stat(filepath.Join(card, ".rockbox/rockbox.erosq")); err != nil {
		t.Error("rockbox.erosq missing after install")
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var want string
	for _, f := range zr.File {
		if f.Name == VersionFile {
			rc, _ := f.Open()
			b := make([]byte, 64)
			k, _ := rc.Read(b)
			rc.Close()
			want = string(b[:k])
		}
	}
	got := read(filepath.Join(card, filepath.FromSlash(VersionFile)))
	if want == "" || got != want || !strings.Contains(got, "+") {
		t.Errorf("quaver.version = %q, want the zip's %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(card, ".quaver")); !os.IsNotExist(err) {
		t.Error("install wrote to .quaver/ (the sync's folder)")
	}
}
