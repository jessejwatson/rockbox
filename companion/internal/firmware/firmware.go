// SPDX-License-Identifier: GPL-2.0-or-later

// Package firmware installs or updates the Quaver .rockbox folder on a card.
package firmware

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"quaver/internal/config"
)

// Release is the latest release from the update feed.
type Release struct {
	Tag     string
	ZipName string
	ZipURL  string
	SumsURL string
}

var zipRe = regexp.MustCompile(`^quaver-.*-erosq\.zip$`)

// Latest reads a Forgejo/Gitea/GitHub "latest release" JSON document.
func Latest(ctx context.Context, hc *http.Client, feed string) (*Release, error) {
	if feed == "" {
		return nil, errors.New("no update_feed configured (set it in ~/.config/quaver/config.yaml)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("update feed: HTTP %d", resp.StatusCode)
	}
	var doc struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("update feed: %w", err)
	}
	r := &Release{Tag: doc.TagName}
	for _, a := range doc.Assets {
		switch {
		case zipRe.MatchString(a.Name):
			r.ZipName, r.ZipURL = a.Name, a.URL
		case a.Name == "SHA256SUMS":
			r.SumsURL = a.URL
		}
	}
	if r.ZipURL == "" || r.SumsURL == "" {
		return nil, fmt.Errorf("release %s has no quaver-*-erosq.zip or SHA256SUMS asset", r.Tag)
	}
	return r, nil
}

func fetch(ctx context.Context, hc *http.Client, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Download fetches the release zip and SHA256SUMS into dir.
func Download(ctx context.Context, hc *http.Client, r *Release, dir string) (zipPath, sumsPath string, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	zipPath, sumsPath = filepath.Join(dir, r.ZipName), filepath.Join(dir, "SHA256SUMS")
	if err := fetch(ctx, hc, r.ZipURL, zipPath); err != nil {
		return "", "", err
	}
	return zipPath, sumsPath, fetch(ctx, hc, r.SumsURL, sumsPath)
}

// Verify checks zipPath against a SHA256SUMS file.
func Verify(zipPath, sumsPath string) error {
	f, err := os.Open(sumsPath)
	if err != nil {
		return err
	}
	defer f.Close()
	want := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fl := strings.Fields(sc.Text())
		if len(fl) == 2 && strings.TrimPrefix(fl[1], "*") == filepath.Base(zipPath) {
			want = strings.ToLower(fl[0])
		}
	}
	if want == "" {
		return fmt.Errorf("%s is not listed in SHA256SUMS", filepath.Base(zipPath))
	}
	z, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	defer z.Close()
	h := sha256.New()
	if _, err := io.Copy(h, z); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", filepath.Base(zipPath), got, want)
	}
	return nil
}

// protected files in .rockbox are never overwritten if the card already has them.
func protected(rel string) bool {
	base := strings.ToLower(path.Base(rel))
	switch {
	case base == "config.cfg", base == "fixed.cfg", base == "tagnavi_user.config", base == "tagnavi_custom.config",
		strings.HasSuffix(base, ".tcd"), strings.HasSuffix(base, ".bmark"), strings.HasPrefix(base, "playback") && strings.HasSuffix(base, ".log"),
		base == "quaver.version":
		return true
	}
	return false
}

// VersionFile is the card-relative version file.
const VersionFile = ".rockbox/quaver.version"

// Install verifies nothing itself: call Verify first. It extracts the zip to
// .quaver/tmp/fw/, overwrites only the files in the zip (keeping the user's
// config, database and bookmarks) and writes quaver.version last.
func Install(mount, zipPath, version string) (int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	tmp := filepath.Join(mount, ".quaver", "tmp", "fw")
	os.RemoveAll(tmp)
	defer os.RemoveAll(tmp)
	var files []string
	for _, f := range zr.File {
		name := path.Clean(strings.ReplaceAll(f.Name, `\`, "/"))
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") || name == ".." || !strings.HasPrefix(name, ".rockbox/") {
			return 0, fmt.Errorf("unexpected path in firmware zip: %q", f.Name)
		}
		if err := extract(f, filepath.Join(tmp, filepath.FromSlash(name))); err != nil {
			return 0, err
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		return 0, errors.New("firmware zip has no .rockbox files")
	}
	sort.Strings(files)
	n := 0
	hasVersion := false
	for _, rel := range files {
		if rel == VersionFile {
			hasVersion = true
			continue
		}
		dst := filepath.Join(mount, filepath.FromSlash(rel))
		if protected(rel) {
			if _, err := os.Stat(dst); err == nil {
				continue
			}
		}
		if err := copyFile(filepath.Join(tmp, filepath.FromSlash(rel)), dst); err != nil {
			return n, err
		}
		n++
	}
	ver := []byte(strings.TrimSpace(version) + "\n")
	if hasVersion {
		if ver, err = os.ReadFile(filepath.Join(tmp, filepath.FromSlash(VersionFile))); err != nil {
			return n, err
		}
	}
	if strings.TrimSpace(string(ver)) == "" {
		return n, errors.New("no version: the zip lacks quaver.version and none was given")
	}
	return n, config.WriteAtomic(filepath.Join(mount, filepath.FromSlash(VersionFile)), ver, 0o644)
}

func extract(f *zip.File, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return config.WriteAtomic(dst, b, 0o644)
}

// Compare compares versions like "1.2.3+abc" or "v1.2.3"; returns -1, 0 or 1.
func Compare(a, b string) int {
	pa, pb := parse(a), parse(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parse(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	v, _, _ = strings.Cut(v, "+")
	v, _, _ = strings.Cut(v, "-")
	var out [3]int
	for i, p := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}
