// SPDX-License-Identifier: GPL-2.0-or-later
package firmware

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// releaseZip is a fake release: n files under .rockbox (a few large, the
// rest small, as codecs, plugins and fonts are), with random contents so
// the zip is about as big as what it holds.
func releaseZip(t *testing.T, dir string, n int) string {
	t.Helper()
	p := filepath.Join(dir, "quaver-1.1.0-erosq.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	add := func(name string, size int) {
		b := make([]byte, size)
		rand.Read(b)
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write(b)
	}
	add(".rockbox/rockbox.erosq", 900<<10)
	add(".rockbox/config.cfg", 300)
	for i := range n {
		add(fmt.Sprintf(".rockbox/codecs/c%03d.codec", i), 1<<10+i*97)
	}
	fw, _ := w.Create(VersionFile)
	fw.Write([]byte("1.1.0+abc\n"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

// fakeCard is a card with Quaver 1.0.0 and the user's own config.
func fakeCard(t *testing.T) string {
	card := t.TempDir()
	rb := filepath.Join(card, ".rockbox")
	os.MkdirAll(rb, 0o755)
	os.WriteFile(filepath.Join(rb, "config.cfg"), []byte("user"), 0o644)
	os.WriteFile(filepath.Join(card, VersionFile), []byte("1.0.0\n"), 0o644)
	return card
}

// checkProgress checks a job's reports: the bar never goes back, it's 1
// only at the end, the steps come in order, and the counts add up.
func checkProgress(t *testing.T, ps []Progress, download bool, files int) {
	t.Helper()
	if len(ps) < 10 {
		t.Fatalf("only %d reports", len(ps))
	}
	order := []string{StepDownload, StepChecksum, StepExtract, StepCopy, StepVerify, StepDone}
	if !download {
		order = order[1:]
	}
	step := 0
	for i, p := range ps {
		if i > 0 && p.Fraction < ps[i-1].Fraction {
			t.Fatalf("report %d went back: %.4f after %.4f (%+v)", i, p.Fraction, ps[i-1].Fraction, p)
		}
		if p.Fraction >= 1 && i != len(ps)-1 {
			t.Fatalf("report %d of %d is at 100%%: %+v", i, len(ps), p)
		}
		for step < len(order) && order[step] != p.Step {
			step++
		}
		if step == len(order) {
			t.Fatalf("report %d: step %q out of order", i, p.Step)
		}
		if p.Text == "" || !strings.HasPrefix(p.Text, p.Step) {
			t.Fatalf("report %d: text %q for %q", i, p.Text, p.Step)
		}
	}
	end := ps[len(ps)-1]
	if end.Step != StepDone || end.Fraction != 1 || end.Percent() != 10000 || end.Files != files {
		t.Fatalf("the end: %+v", end)
	}
	// smooth: no step of the bar over 15% between two reports
	for i := 1; i < len(ps); i++ {
		if d := ps[i].Fraction - ps[i-1].Fraction; d > 0.15 {
			t.Fatalf("a jump of %.0f%% at %+v (after %+v)", d*100, ps[i], ps[i-1])
		}
	}
	// every step has its share of the bar
	first := map[string]float64{}
	for _, p := range ps {
		if _, ok := first[p.Step]; !ok {
			first[p.Step] = p.Fraction
		}
	}
	if download && (first[StepCopy] < 0.2 || first[StepCopy] > 0.8) {
		t.Fatalf("the copy starts at %.0f%%: %v", first[StepCopy]*100, first)
	}
}

// B1-T53: a local zip (quaver install --zip): checksum, extract, copy and
// read-back, from 0 to exactly 100% at the end.
func TestInstallProgressLocalZip(t *testing.T) {
	dir := t.TempDir()
	z := releaseZip(t, dir, 120)
	s := sums(t, z, false)
	card := fakeCard(t)
	var ps []Progress
	j := NewJob(func(p Progress) { ps = append(ps, p) })
	if err := j.Verify(z, s); err != nil {
		t.Fatal(err)
	}
	n, err := j.Install(card, z, "")
	if err != nil {
		t.Fatal(err)
	}
	if n != 121 { // config.cfg is the user's: kept
		t.Fatal(n)
	}
	checkProgress(t, ps, false, n)
	if read(filepath.Join(card, ".rockbox", "config.cfg")) != "user" || read(filepath.Join(card, VersionFile)) != "1.1.0+abc\n" {
		t.Fatal("card")
	}
	// the copy's counts
	var last Progress
	for _, p := range ps {
		if p.Step == StepCopy {
			if p.FilesTotal != 121 || p.Files < last.Files || p.Text != fmt.Sprintf("Copying %d of 121 files", p.Files) {
				t.Fatalf("%+v", p)
			}
			last = p
		}
	}
	if last.Files != 121 {
		t.Fatalf("the copy ended at %+v", last)
	}
}

// B1-T53: from the update feed: the download's bytes first, then the rest;
// the bar never goes back when the zip's real contents replace the
// estimate made from its size.
func TestInstallProgressDownload(t *testing.T) {
	for _, small := range []bool{false, true} {
		t.Run(fmt.Sprint("few files ", small), func(t *testing.T) {
			src := t.TempDir()
			n := 300
			if small {
				n = 3 // the estimate (twice the zip) is far off: mostly one big file
			}
			z := releaseZip(t, src, n)
			s := sums(t, z, false)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/zip":
					http.ServeFile(w, r, z)
				case "/sums":
					http.ServeFile(w, r, s)
				}
			}))
			defer srv.Close()
			rel := &Release{Tag: "v1.1.0", ZipName: filepath.Base(z), ZipURL: srv.URL + "/zip", SumsURL: srv.URL + "/sums"}
			card := fakeCard(t)
			var ps []Progress
			j := NewJob(func(p Progress) { ps = append(ps, p) })
			zp, sp, err := j.Download(context.Background(), srv.Client(), rel, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := j.Verify(zp, sp); err != nil {
				t.Fatal(err)
			}
			files, err := j.Install(card, zp, "1.1.0")
			if err != nil {
				t.Fatal(err)
			}
			checkProgress(t, ps, true, files)
			fi, _ := os.Stat(z)
			for _, p := range ps {
				if p.Step == StepDownload && (p.BytesTotal != fi.Size() || !strings.Contains(p.Text, " of ")) {
					t.Fatalf("%+v", p)
				}
			}
			if j.Last().Fraction != 1 {
				t.Fatal(j.Last())
			}
		})
	}
}

// A copy that doesn't read back the same isn't installed: quaver.version
// stays the old one, and the bar never reaches 100%.
func TestInstallReadBackFails(t *testing.T) {
	dir := t.TempDir()
	z := releaseZip(t, dir, 5)
	card := fakeCard(t)
	old := copyFile
	t.Cleanup(func() { copyFile = old })
	copyFile = func(src, dst string, got func(int64)) error {
		if err := old(src, dst, got); err != nil {
			return err
		}
		if strings.HasSuffix(dst, "c002.codec") { // the card mangles it
			return os.WriteFile(dst, []byte("garbage"), 0o644)
		}
		return nil
	}
	var ps []Progress
	j := NewJob(func(p Progress) { ps = append(ps, p) })
	_, err := j.Install(card, z, "")
	if err == nil || !strings.Contains(err.Error(), "c002.codec on the card isn't what was copied") {
		t.Fatal(err)
	}
	if read(filepath.Join(card, VersionFile)) != "1.0.0\n" {
		t.Fatal("the version was written")
	}
	if end := ps[len(ps)-1]; end.Fraction >= 1 || end.Step != StepVerify {
		t.Fatalf("%+v", end)
	}
}

// Install without a job (the old API) still works, and a nil job is safe.
func TestInstallWithoutJob(t *testing.T) {
	dir := t.TempDir()
	z := releaseZip(t, dir, 4)
	card := fakeCard(t)
	if _, err := Install(card, z, ""); err != nil {
		t.Fatal(err)
	}
	if NewJob(nil) != nil || (*Job)(nil).Last() != (Progress{}) {
		t.Fatal("nil job")
	}
}
