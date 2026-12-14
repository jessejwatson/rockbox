// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// release writes quaver-<v>-erosq.zip and its SHA256SUMS (as the release
// script does: "<sha256>  <name>", the companion's line too) into dir.
func release(t *testing.T, dir, v string) (zipName string) {
	t.Helper()
	zipName = "quaver-" + v + "-erosq.zip"
	f, err := os.Create(filepath.Join(dir, zipName))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{".rockbox/quaver.version": v + "+abc1234\n", ".rockbox/rockbox.erosq": "fw " + v} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	f.Close()
	b, _ := os.ReadFile(filepath.Join(dir, zipName))
	sum := sha256.Sum256(b)
	os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(fmt.Sprintf("%s  %s\n%s  quaver-companion-%s.tar.gz\n",
		hex.EncodeToString(sum[:]), zipName, strings.Repeat("0", 64), v)), 0o644)
	return zipName
}

// B1-T23: `quaver install --zip <zip> --force CARD` with a relative --zip,
// run from the zip's folder (the user's command) and from another folder,
// with SHA256SUMS next to the zip, installs it.
func TestInstallZipRelative(t *testing.T) {
	card, _ := installEnv(t, "", "")
	top := t.TempDir()
	rel := filepath.Join(top, "fresh")
	os.MkdirAll(rel, 0o755)
	zipName := release(t, rel, "0.2.0-beta.117")
	for _, c := range []struct{ cwd, zip string }{
		{rel, zipName},                         // the user's command, in the folder
		{top, filepath.Join("fresh", zipName)}, // from the folder above
		{rel, "./" + zipName},
	} {
		os.WriteFile(filepath.Join(card, ".rockbox", "quaver.version"), []byte("0.1.0+aaa\n"), 0o644)
		t.Chdir(c.cwd)
		if err := installCmd([]string{"--zip", c.zip, "--force", card}); err != nil {
			t.Fatalf("from %s, --zip %s: %v", c.cwd, c.zip, err)
		}
		if v := cardVersion(t, card); v != "0.2.0-beta.117+abc1234" {
			t.Fatalf("from %s: card has %q", c.cwd, v)
		}
	}
}

// A SHA256SUMS that doesn't list the zip (another release's, saved under the
// same name) fails, and the error names the full path of the SHA256SUMS
// read and what it lists, so the cause shows at once.
func TestInstallZipOtherReleasesSums(t *testing.T) {
	card, _ := installEnv(t, "", "")
	dir := t.TempDir()
	zipName := release(t, dir, "0.2.0-beta.117")
	old := t.TempDir()
	release(t, old, "0.2.0-beta.108")
	b, _ := os.ReadFile(filepath.Join(old, "SHA256SUMS"))
	os.WriteFile(filepath.Join(dir, "SHA256SUMS"), b, 0o644)
	t.Chdir(dir)
	err := installCmd([]string{"--zip", zipName, "--force", card})
	want := zipName + " is not listed in " + filepath.Join(dir, "SHA256SUMS") +
		", which lists quaver-0.2.0-beta.108-erosq.zip, quaver-companion-0.2.0-beta.108.tar.gz: it's the SHA256SUMS of another release"
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("got %v\nwant %s…", err, want)
	}
	if v := cardVersion(t, card); v != "0.1.0+62f4940aab" {
		t.Fatalf("installed anyway: %s", v)
	}
	// a missing zip says so, with its full path
	err = installCmd([]string{"--zip", "nope.zip", "--force", card})
	if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, "nope.zip")) {
		t.Fatalf("missing zip: %v", err)
	}
}
