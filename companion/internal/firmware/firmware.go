// SPDX-License-Identifier: GPL-2.0-or-later

// Package firmware installs or updates the Quaver .rockbox folder on a card.
package firmware

import (
	"archive/zip"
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

// releaseDoc is one release in the GitHub/Forgejo/Gitea releases API.
type releaseDoc struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func (d releaseDoc) release() (*Release, error) {
	r := &Release{Tag: d.TagName}
	for _, a := range d.Assets {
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

// HTTPError is a non-200 answer from the update feed.
type HTTPError struct {
	URL     string
	Status  int
	Message string // GitHub's "message" field, if any (e.g. rate limits)
}

func (e *HTTPError) Error() string {
	s := fmt.Sprintf("update feed %s: HTTP %d", e.URL, e.Status)
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// githubToken is sent to api.github.com when set: it raises the API rate
// limit (60 requests an hour per address without it).
func githubToken() string {
	for _, k := range []string{"QUAVER_GITHUB_TOKEN", "GITHUB_TOKEN", "HOMEBREW_GITHUB_API_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func getJSON(ctx context.Context, hc *http.Client, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if tok := githubToken(); tok != "" && req.URL.Host == "api.github.com" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var body struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
		return &HTTPError{URL: url, Status: resp.StatusCode, Message: body.Message}
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return fmt.Errorf("update feed %s: %w", url, err)
	}
	return nil
}

var errNoFeed = errors.New("no update_feed configured (set it in ~/.config/quaver/config.yaml)")

// Latest reads a Forgejo/Gitea/GitHub "latest release" JSON document (the
// stable channel: GitHub's /releases/latest skips drafts and prereleases).
func Latest(ctx context.Context, hc *http.Client, feed string) (*Release, error) {
	if feed == "" {
		return nil, errNoFeed
	}
	var doc releaseDoc
	if err := getJSON(ctx, hc, feed, &doc); err != nil {
		return nil, err
	}
	return doc.release()
}

// ForChannel returns the release to install for channel ("stable" or
// "beta"). Beta lists the repo's releases (derived from a feed ending in
// /releases/latest) and takes the newest non-draft one by semver,
// prerelease or not, that has the firmware zip and SHA256SUMS.
func ForChannel(ctx context.Context, hc *http.Client, feed, channel string) (*Release, error) {
	if channel != config.ChannelBeta {
		rel, err := Latest(ctx, hc, feed)
		var he *HTTPError
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			// GitHub answers 404 when there is no stable release yet.
			if pre, perr := newest(ctx, hc, feed); perr == nil {
				return nil, fmt.Errorf("no stable release yet (the newest release is the prerelease %s): "+
					"use the beta channel (channel: beta in %s, or brew install quaver-beta)", pre.Tag, config.Path())
			}
		}
		return rel, err
	}
	return newest(ctx, hc, feed)
}

// newest is the newest non-draft release with firmware, prerelease or not.
func newest(ctx context.Context, hc *http.Client, feed string) (*Release, error) {
	if feed == "" {
		return nil, errNoFeed
	}
	base, ok := strings.CutSuffix(strings.TrimRight(feed, "/"), "/releases/latest")
	if !ok {
		return nil, fmt.Errorf("the beta channel needs update_feed to end in /releases/latest (got %s)", feed)
	}
	var docs []releaseDoc
	if err := getJSON(ctx, hc, base+"/releases?per_page=30", &docs); err != nil {
		return nil, err
	}
	var best *Release
	for _, d := range docs {
		if d.Draft || !semverRe.MatchString(d.TagName) {
			continue
		}
		r, err := d.release()
		if err != nil {
			continue // assets still uploading, or not a firmware release
		}
		if best == nil || Compare(r.Tag, best.Tag) > 0 {
			best = r
		}
	}
	if best == nil {
		return nil, errors.New("no beta or stable release with firmware found")
	}
	return best, nil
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

// Verify checks zipPath against a SHA256SUMS file. Both are resolved to
// absolute paths first, so an error names exactly the files read.
// SHA256SUMS lines are "<sha256>  <name>" (sha256sum, shasum; "*<name>" in
// binary mode) or "SHA256 (<name>) = <sha256>" (shasum --tag); a name with
// a folder ("dist/<zip>", "./<zip>") matches on its last element.
func Verify(zipPath, sumsPath string) error {
	zipPath, sumsPath = absPath(zipPath), absPath(sumsPath)
	b, err := os.ReadFile(sumsPath)
	if err != nil {
		return fmt.Errorf("read the checksums: %w", err) // the error names the path
	}
	name := filepath.Base(zipPath)
	want := ""
	var listed []string
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		hash, file, ok := sumsLine(line)
		if !ok {
			continue
		}
		listed = append(listed, file)
		if file == name {
			want = strings.ToLower(hash)
		}
	}
	if want == "" {
		return notListed(name, sumsPath, listed)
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
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s (from %s)", zipPath, got, want, sumsPath)
	}
	return nil
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// sumsLine reads one line of a SHA256SUMS file: the hash and the file's
// name (its last path element).
func sumsLine(line string) (hash, file string, ok bool) {
	line = strings.TrimSpace(line)
	if rest, found := strings.CutPrefix(line, "SHA256 ("); found { // shasum --tag
		file, hash, ok = strings.Cut(rest, ") = ")
	} else if i := strings.IndexAny(line, " \t"); i > 0 {
		hash, file, ok = line[:i], strings.TrimPrefix(strings.TrimLeft(line[i:], " \t"), "*"), true
	}
	if !ok || len(hash) != 64 || file == "" {
		return "", "", false
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return "", "", false
	}
	return strings.TrimSpace(hash), path.Base(filepath.ToSlash(file)), true
}

// notListed says which SHA256SUMS was read and what it lists instead, so a
// file from another release (or not a checksum file at all) shows at once.
func notListed(name, sumsPath string, listed []string) error {
	msg := fmt.Sprintf("%s is not listed in %s", name, sumsPath)
	switch {
	case len(listed) == 0:
		msg += ": it has no checksums (is it a SHA256SUMS file?)"
	default:
		other := ""
		for _, f := range listed {
			if strings.HasPrefix(f, "quaver-") && strings.HasSuffix(f, "-erosq.zip") {
				other = f
			}
		}
		msg += ", which lists " + strings.Join(listed, ", ")
		if other != "" {
			msg += ": it's the SHA256SUMS of another release. Download the one from the same release as the zip"
		}
	}
	return errors.New(msg)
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
// a temporary folder on the computer, overwrites only the files in the zip
// (keeping the user's config, database and bookmarks) and writes
// quaver.version last.
//
// It writes only under .rockbox/ on the card, never .quaver/ or the music, so
// it can run while a library sync is paused (see sync.HoldForInstall): the
// sync writes .quaver/, Music/ and Playlists/, and its scrobble upload only
// trims .rockbox/playback*.log, which Install never replaces.
func Install(mount, zipPath, version string) (int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	tmp, err := os.MkdirTemp("", "quaver-fw-extract")
	if err != nil {
		return 0, err
	}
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
	ca, pa := parse(a)
	cb, pb := parse(b)
	for i := 0; i < 3; i++ {
		if ca[i] != cb[i] {
			if ca[i] < cb[i] {
				return -1
			}
			return 1
		}
	}
	return comparePre(pa, pb)
}

// semverRe loosely matches a release tag: v?MAJOR.MINOR[.PATCH][-pre][+build].
var semverRe = regexp.MustCompile(`^v?\d+\.\d+(\.\d+)?(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

func parse(v string) (core [3]int, pre []string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	v, _, _ = strings.Cut(v, "+")
	v, p, hasPre := strings.Cut(v, "-")
	for i, s := range strings.SplitN(v, ".", 3) {
		core[i], _ = strconv.Atoi(s)
	}
	if hasPre {
		pre = strings.Split(p, ".")
	}
	return core, pre
}

// comparePre orders prerelease identifiers per semver §11: a release (no
// prerelease) is newer than any prerelease; numeric identifiers compare
// numerically (beta.10 > beta.9) and sort before alphanumeric ones.
func comparePre(a, b []string) int {
	switch {
	case len(a) == 0 && len(b) == 0:
		return 0
	case len(a) == 0:
		return 1
	case len(b) == 0:
		return -1
	}
	for i := 0; i < len(a) && i < len(b); i++ {
		na, ea := strconv.Atoi(a[i])
		nb, eb := strconv.Atoi(b[i])
		var c int
		switch {
		case ea == nil && eb == nil:
			c = cmpInt(na, nb)
		case ea == nil:
			c = -1
		case eb == nil:
			c = 1
		default:
			c = strings.Compare(a[i], b[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmpInt(len(a), len(b))
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
