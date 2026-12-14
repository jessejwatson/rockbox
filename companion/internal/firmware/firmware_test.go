// SPDX-License-Identifier: GPL-2.0-or-later
package firmware

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeZip(t *testing.T, dir string, files map[string]string) string {
	p := filepath.Join(dir, "quaver-1.1.0-erosq.zip")
	f, _ := os.Create(p)
	w := zip.NewWriter(f)
	for name, body := range files {
		fw, _ := w.Create(name)
		fw.Write([]byte(body))
	}
	w.Close()
	f.Close()
	return p
}

func sums(t *testing.T, zipPath string, corrupt bool) string {
	b, _ := os.ReadFile(zipPath)
	h := sha256.Sum256(b)
	s := hex.EncodeToString(h[:])
	if corrupt {
		s = strings.Repeat("0", 64)
	}
	p := filepath.Join(filepath.Dir(zipPath), "SHA256SUMS")
	os.WriteFile(p, []byte(fmt.Sprintf("%s  %s\nabc  other.tar.gz\n", s, filepath.Base(zipPath))), 0o644)
	return p
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

func TestInstallKeepsUserFiles(t *testing.T) {
	dl := t.TempDir()
	card := t.TempDir()
	rb := filepath.Join(card, ".rockbox")
	os.MkdirAll(rb, 0o755)
	os.WriteFile(filepath.Join(rb, "rockbox.erosq"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(rb, "config.cfg"), []byte("user"), 0o644)
	os.WriteFile(filepath.Join(rb, "database_0.tcd"), []byte("db"), 0o644)
	os.WriteFile(filepath.Join(rb, "quaver.version"), []byte("1.0.0+aaa\n"), 0o644)
	z := makeZip(t, dl, map[string]string{
		".rockbox/rockbox.erosq":          "new",
		".rockbox/config.cfg":             "default",
		".rockbox/themes/quaver-dark.cfg": "theme",
		".rockbox/quaver.version":         "1.1.0+bbb\n",
	})
	s := sums(t, z, false)
	if err := Verify(z, s); err != nil {
		t.Fatal(err)
	}
	n, err := Install(card, z, "")
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if read(filepath.Join(rb, "rockbox.erosq")) != "new" || read(filepath.Join(rb, "config.cfg")) != "user" ||
		read(filepath.Join(rb, "database_0.tcd")) != "db" || read(filepath.Join(rb, "themes/quaver-dark.cfg")) != "theme" ||
		read(filepath.Join(rb, "quaver.version")) != "1.1.0+bbb\n" {
		t.Fatal("wrong card contents")
	}
	if _, err := os.Stat(filepath.Join(card, ".quaver")); !os.IsNotExist(err) {
		t.Fatal("install wrote to .quaver/ (the sync's folder)")
	}
}

func TestVerifyMismatchAndZipSlip(t *testing.T) {
	dl := t.TempDir()
	z := makeZip(t, dl, map[string]string{".rockbox/x": "x"})
	if err := Verify(z, sums(t, z, true)); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatal(err)
	}
	bad := makeZip(t, t.TempDir(), map[string]string{"../evil": "x"})
	if _, err := Install(t.TempDir(), bad, "1"); err == nil {
		t.Fatal("zip slip accepted")
	}
}

func TestLatestAndDownload(t *testing.T) {
	dl := t.TempDir()
	z := makeZip(t, dl, map[string]string{".rockbox/rockbox.erosq": "new"})
	sp := sums(t, z, false)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			fmt.Fprintf(w, `{"tag_name":"v1.1.0","assets":[{"name":"quaver-companion-1.1.0.tar.gz","browser_download_url":"%[1]s/c"},
			{"name":"quaver-1.1.0-erosq.zip","browser_download_url":"%[1]s/zip"},{"name":"SHA256SUMS","browser_download_url":"%[1]s/sums"}]}`, srv.URL)
		case "/zip":
			http.ServeFile(w, r, z)
		case "/sums":
			http.ServeFile(w, r, sp)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rel, err := Latest(context.Background(), srv.Client(), srv.URL+"/latest")
	if err != nil || rel.Tag != "v1.1.0" {
		t.Fatal(rel, err)
	}
	zp, spp, err := Download(context.Background(), srv.Client(), rel, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(zp, spp); err != nil {
		t.Fatal(err)
	}
	card := t.TempDir()
	if _, err := Install(card, zp, "1.1.0"); err != nil {
		t.Fatal(err)
	}
	if read(filepath.Join(card, ".rockbox/quaver.version")) != "1.1.0\n" {
		t.Fatal("fallback version not written")
	}
}

func TestCompare(t *testing.T) {
	if Compare("v1.2.0", "1.10.0+abc") != -1 || Compare("1.0.0+a", "1.0.0+b") != 0 || Compare("2.0", "1.9.9") != 1 {
		t.Fatal("compare")
	}
}

// B1-T23: the SHA256SUMS forms sha256sum and shasum write (binary "*",
// --tag, a folder in the name, CRLF, a BOM) all match; relative paths are
// read from the working directory; and a SHA256SUMS that isn't the zip's
// says which file was read and what it lists.
func TestVerifySumsForms(t *testing.T) {
	dl := t.TempDir()
	z := makeZip(t, dl, map[string]string{".rockbox/x": "x"})
	b, _ := os.ReadFile(z)
	h := sha256.Sum256(b)
	sum, name := hex.EncodeToString(h[:]), filepath.Base(z)
	p := filepath.Join(dl, "SHA256SUMS")
	for _, body := range []string{
		sum + "  " + name + "\n",
		sum + " *" + name + "\n",
		strings.ToUpper(sum) + "  ./" + name + "\n",
		sum + "  dist/" + name + "\n",
		"SHA256 (" + name + ") = " + sum + "\n",
		"\ufeff" + sum + "  " + name + "\r\n" + strings.Repeat("1", 64) + "  other.tar.gz\r\n",
		"# comment\n\n" + sum + "\t" + name,
	} {
		os.WriteFile(p, []byte(body), 0o644)
		if err := Verify(z, p); err != nil {
			t.Fatalf("%q: %v", body, err)
		}
	}
	t.Chdir(dl)
	if err := Verify(name, "SHA256SUMS"); err != nil {
		t.Fatalf("relative: %v", err)
	}
	os.WriteFile(p, []byte("<html>Not Found</html>\n"), 0o644)
	if err := Verify(name, "SHA256SUMS"); err == nil || err.Error() != name+" is not listed in "+p+": it has no checksums (is it a SHA256SUMS file?)" {
		t.Fatalf("not a sums file: %v", err)
	}
	os.WriteFile(p, []byte(strings.Repeat("2", 64)+"  quaver-0.9.0-erosq.zip\n"), 0o644)
	if err := Verify(name, "SHA256SUMS"); err == nil || !strings.Contains(err.Error(), "which lists quaver-0.9.0-erosq.zip: it's the SHA256SUMS of another release") {
		t.Fatalf("another release: %v", err)
	}
	os.Remove(p)
	if err := Verify(name, "SHA256SUMS"); err == nil || !strings.Contains(err.Error(), p) {
		t.Fatalf("missing: %v", err)
	}
}
