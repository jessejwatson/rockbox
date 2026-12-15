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
	"hash/crc32"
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

// fetch downloads url to dest, telling got the bytes so far and the total
// (-1 when the host doesn't say).
func fetch(ctx context.Context, hc *http.Client, url, dest string, got func(n, total int64)) error {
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
	var body io.Reader = resp.Body
	if got != nil {
		got(0, resp.ContentLength)
		body = &counter{r: resp.Body, got: func(n int64) { got(n, resp.ContentLength) }}
	}
	if _, err := io.Copy(f, body); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// counter tells got the bytes read so far, at each read.
type counter struct {
	r   io.Reader
	n   int64
	got func(n int64)
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 && c.got != nil {
		c.n += int64(n)
		c.got(c.n)
	}
	return n, err
}

// Download fetches the release zip and SHA256SUMS into dir.
func Download(ctx context.Context, hc *http.Client, r *Release, dir string) (zipPath, sumsPath string, err error) {
	return (*Job)(nil).Download(ctx, hc, r, dir)
}

// Download is Download with the job's progress (Downloading: the zip's
// bytes).
func (j *Job) Download(ctx context.Context, hc *http.Client, r *Release, dir string) (zipPath, sumsPath string, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	zipPath, sumsPath = filepath.Join(dir, r.ZipName), filepath.Join(dir, "SHA256SUMS")
	var got func(n, total int64)
	if j != nil {
		prev := int64(0)
		got = func(n, total int64) {
			if n == 0 && total > 0 { // the size, before the first byte
				j.mu.Lock()
				j.setTotal(stDownload, float64(total), true)
				j.estimate(total, stChecksum)
				j.mu.Unlock()
			}
			text := StepDownload + " " + mb(n)
			if total > 0 {
				text = StepDownload + " " + mb(n) + " of " + mb(total)
			}
			j.advance(stDownload, float64(n-prev), Progress{Step: StepDownload, Text: text, Bytes: n, BytesTotal: max(total, 0)})
			prev = n
		}
	}
	if err := fetch(ctx, hc, r.ZipURL, zipPath, got); err != nil {
		return "", "", err
	}
	return zipPath, sumsPath, fetch(ctx, hc, r.SumsURL, sumsPath, nil)
}

// Verify checks zipPath against a SHA256SUMS file. Both are resolved to
// absolute paths first, so an error names exactly the files read.
// SHA256SUMS lines are "<sha256>  <name>" (sha256sum, shasum; "*<name>" in
// binary mode) or "SHA256 (<name>) = <sha256>" (shasum --tag); a name with
// a folder ("dist/<zip>", "./<zip>") matches on its last element.
func Verify(zipPath, sumsPath string) error { return (*Job)(nil).Verify(zipPath, sumsPath) }

// Verify is Verify with the job's progress (Checking the download). A job
// with nothing downloaded (a local zip) starts its bar here.
func (j *Job) Verify(zipPath, sumsPath string) error {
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
	var r io.Reader = z
	if j != nil {
		if fi, err := z.Stat(); err == nil {
			j.mu.Lock()
			if !j.real[stDownload] { // a zip from disk, or a download of no known size: done
				j.setTotal(stDownload, 0, true)
			}
			j.setTotal(stChecksum, float64(fi.Size()), true)
			j.estimate(fi.Size(), stExtract)
			j.mu.Unlock()
		}
		prev := int64(0)
		r = &counter{r: z, got: func(n int64) {
			j.advance(stChecksum, float64(n-prev), Progress{Step: StepChecksum, Text: StepChecksum})
			prev = n
		}}
	}
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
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
// (keeping the user's config, database and bookmarks), reads each one back
// from the card to check it (B1-T53: against the zip's CRC-32), and writes
// quaver.version last: a card whose copy failed still says its old version,
// so the next update installs it all again.
//
// It writes only under .rockbox/ on the card, never .quaver/ or the music, so
// it can run while a library sync is paused (see sync.HoldForInstall): the
// sync writes .quaver/, Music/ and Playlists/, and its scrobble upload only
// trims .rockbox/playback*.log, which Install never replaces.
func Install(mount, zipPath, version string) (int, error) {
	return (*Job)(nil).Install(mount, zipPath, version)
}

// zipped is a file of the zip to copy to the card.
type zipped struct {
	rel  string
	f    *zip.File
	copy bool // false: a protected file the card has, or quaver.version
}

// Install is Install with the job's progress (Extracting, Copying,
// Verifying, then Installed at 1).
func (j *Job) Install(mount, zipPath, version string) (int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	var files []zipped
	var extractWork, toCopy float64
	for _, f := range zr.File {
		name := path.Clean(strings.ReplaceAll(f.Name, `\`, "/"))
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") || name == ".." || !strings.HasPrefix(name, ".rockbox/") {
			return 0, fmt.Errorf("unexpected path in firmware zip: %q", f.Name)
		}
		z := zipped{rel: name, f: f, copy: name != VersionFile}
		if z.copy && protected(name) {
			if _, err := os.Stat(filepath.Join(mount, filepath.FromSlash(name))); err == nil {
				z.copy = false
			}
		}
		size := float64(f.UncompressedSize64)
		extractWork += size + float64(perFile[stExtract])
		if z.copy {
			toCopy += size
		}
		files = append(files, z)
	}
	if len(files) == 0 {
		return 0, errors.New("firmware zip has no .rockbox files")
	}
	sort.Slice(files, func(a, b int) bool { return files[a].rel < files[b].rel })
	nCopy := 0
	for _, z := range files {
		if z.copy {
			nCopy++
		}
	}
	if j != nil { // the real totals, now the zip is open
		j.mu.Lock()
		if !j.real[stChecksum] { // not verified through the job
			j.setTotal(stDownload, 0, true)
			j.setTotal(stChecksum, 0, true)
		}
		j.setTotal(stExtract, extractWork, true)
		j.setTotal(stCopy, toCopy+float64(nCopy*int(perFile[stCopy])), true)
		j.setTotal(stVerify, toCopy+float64(nCopy*int(perFile[stVerify])), true)
		j.mu.Unlock()
	}

	tmp, err := os.MkdirTemp("", "quaver-fw-extract")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	for _, z := range files {
		if err := extract(z.f, filepath.Join(tmp, filepath.FromSlash(z.rel))); err != nil {
			return 0, err
		}
		j.advance(stExtract, float64(z.f.UncompressedSize64)+float64(perFile[stExtract]), Progress{Step: StepExtract, Text: StepExtract})
	}

	n := 0
	j.advance(stCopy, 0, Progress{Step: StepCopy, Text: filesText(StepCopy, 0, nCopy), FilesTotal: nCopy})
	for _, z := range files {
		if !z.copy {
			continue
		}
		p := Progress{Step: StepCopy, Text: filesText(StepCopy, n, nCopy), Files: n, FilesTotal: nCopy}
		if err := copyFile(filepath.Join(tmp, filepath.FromSlash(z.rel)), filepath.Join(mount, filepath.FromSlash(z.rel)),
			j.bytes(stCopy, p)); err != nil {
			return n, err
		}
		n++
		j.advance(stCopy, float64(perFile[stCopy]),
			Progress{Step: StepCopy, Text: filesText(StepCopy, n, nCopy), Files: n, FilesTotal: nCopy})
	}

	checked := 0
	j.advance(stVerify, 0, Progress{Step: StepVerify, Text: filesText(StepVerify, 0, nCopy), FilesTotal: nCopy})
	for _, z := range files {
		if !z.copy {
			continue
		}
		p := Progress{Step: StepVerify, Text: filesText(StepVerify, checked, nCopy), Files: checked, FilesTotal: nCopy}
		if err := checkCopy(filepath.Join(mount, filepath.FromSlash(z.rel)), z.f, j.bytes(stVerify, p)); err != nil {
			return n, err
		}
		checked++
		j.advance(stVerify, float64(perFile[stVerify]),
			Progress{Step: StepVerify, Text: filesText(StepVerify, checked, nCopy), Files: checked, FilesTotal: nCopy})
	}

	ver := []byte(strings.TrimSpace(version) + "\n")
	for _, z := range files {
		if z.rel == VersionFile {
			if ver, err = os.ReadFile(filepath.Join(tmp, filepath.FromSlash(VersionFile))); err != nil {
				return n, err
			}
		}
	}
	if strings.TrimSpace(string(ver)) == "" {
		return n, errors.New("no version: the zip lacks quaver.version and none was given")
	}
	if err := config.WriteAtomic(filepath.Join(mount, filepath.FromSlash(VersionFile)), ver, 0o644); err != nil {
		return n, err
	}
	j.finish(Progress{Text: fmt.Sprintf("%s %s (%d files)", StepDone, strings.TrimSpace(string(ver)), n), Files: n, FilesTotal: nCopy})
	return n, nil
}

// checkCopy reads a file back from the card and checks it against the zip
// entry it was copied from. got hears the bytes read so far.
func checkCopy(dst string, f *zip.File, got func(n int64)) error {
	r, err := os.Open(dst)
	if err != nil {
		return err
	}
	defer r.Close()
	h := crc32.NewIEEE()
	n, err := io.Copy(h, &counter{r: r, got: got})
	if err != nil {
		return fmt.Errorf("read back %s: %w", dst, err)
	}
	if uint64(n) != f.UncompressedSize64 || h.Sum32() != f.CRC32 {
		return fmt.Errorf("%s on the card isn't what was copied (%d bytes, CRC %08x; the release has %d bytes, CRC %08x)",
			dst, n, h.Sum32(), f.UncompressedSize64, f.CRC32)
	}
	return nil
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

// copyFile copies an extracted file to the card (a variable for tests), as
// config.WriteAtomic does: a temporary file beside it, flushed, then
// renamed over it. got hears the bytes written so far.
var copyFile = func(src, dst string, got func(n int64)) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = io.Copy(f, &counter{r: in, got: got})
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		_ = os.Chmod(tmp, 0o644) // FAT has no permissions; some drivers refuse chmod
		err = config.RenameReplace(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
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
