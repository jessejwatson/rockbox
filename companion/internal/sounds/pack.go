// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The nature pack (SFS-T03): recordings from Freesound (CC0 or CC BY),
// made into seamless loops by tools/sounds and published as a GitHub
// release. Its manifest is built in (nature.json, written by
// `tools/sounds/pack.py build`), so the pack is listed without the network;
// a sound's file is downloaded from the release when File asks, checked
// against the manifest's SHA-256, and kept in the cache.

//go:embed nature.json
var natureJSON []byte

// PackURL is where the pack's files are downloaded from: the release's
// assets. A test may point it elsewhere.
var PackURL = "https://github.com/jessejwatson/rockbox/releases/download/"

// packClient downloads the files: no overall timeout (a file may be tens of
// megabytes on a slow line); the context stops it.
var packClient = &http.Client{}

// natureManifest is nature.json: what the pack's files are.
type natureManifest struct {
	Release string        `json:"release"` // the release's tag: sounds-v1
	Sounds  []natureSound `json:"sounds"`
}

type natureSound struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	File   string `json:"file"` // the release asset's name
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Credit string `json:"credit"`
	Note   string `json:"note,omitempty"`
}

var (
	idRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	fileRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.[a-z0-9]+$`)
	hashRE = regexp.MustCompile(`^[0-9a-f]{64}$`)
	tagRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

func parseNature(b []byte) (natureManifest, error) {
	var m natureManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("the nature pack's list: %w", err)
	}
	if len(m.Sounds) > 0 && !tagRE.MatchString(m.Release) {
		return m, fmt.Errorf("the nature pack's list: release %q", m.Release)
	}
	seen := map[string]bool{}
	for _, s := range m.Sounds {
		switch {
		case !idRE.MatchString(s.ID) || seen[s.ID]:
			return m, fmt.Errorf("the nature pack's list: id %q", s.ID)
		case !fileRE.MatchString(s.File) || !hashRE.MatchString(s.SHA256) || s.Size <= 0 || strings.TrimSpace(s.Title) == "":
			return m, fmt.Errorf("the nature pack's list: %s", s.ID)
		}
		seen[s.ID] = true
	}
	return m, nil
}

// Pack is the nature pack's sounds (Group Nature), from the built-in list:
// each is Cached once its checked file is in the cache, and File downloads
// it otherwise.
func Pack() ([]Sound, error) {
	m, err := parseNature(natureJSON)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(CacheDir(), "nature")
	var out []Sound
	for _, s := range m.Sounds {
		path := filepath.Join(dir, s.ID+"-"+s.SHA256[:16]+filepath.Ext(s.File))
		_, err := os.Stat(path)
		out = append(out, Sound{
			ID: s.ID, Name: s.Title, Group: Nature, Ext: filepath.Ext(s.File), Size: s.Size,
			Version: s.SHA256, Credit: s.Credit, Note: s.Note, Cached: err == nil,
			File: func(ctx context.Context, progress func(done, total int64)) (string, error) {
				return fetchNature(ctx, m.Release, s, path, progress)
			},
		})
	}
	return out, nil
}

// fetchNature downloads s to path unless it's there. Only a file whose
// size and SHA-256 are the manifest's is renamed into place, so a file in
// the cache under its name has been checked.
func fetchNature(ctx context.Context, release string, s natureSound, path string, progress func(done, total int64)) (string, error) {
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, PackURL+release+"/"+s.File, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "quaver")
	resp, err := packClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: %w", s.Title, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: the nature pack's download said %s", s.Title, resp.Status)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+s.ID+"-*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) // nothing half-made is left; gone once renamed
	h := sha256.New()
	w := &counter{ctx: ctx, w: io.MultiWriter(tmp, h), total: s.Size, progress: progress}
	_, err = io.Copy(w, io.LimitReader(resp.Body, s.Size+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if ctx.Err() != nil {
		// Cancelled, also when the body was in already and the copy
		// finished: the context's error, whatever the copy said.
		err = ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", s.Title, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); w.done != s.Size || got != s.SHA256 {
		return "", fmt.Errorf("%s: the downloaded file isn't the nature pack's (%d bytes, SHA-256 %s; want %d, %s)",
			s.Title, w.done, got, s.Size, s.SHA256)
	}
	if err := ctx.Err(); err != nil { // a cancelled download never reaches the cache
		return "", fmt.Errorf("%s: %w", s.Title, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

// counter counts what's written, telling progress. Once ctx is done it
// writes nothing more, so the copy stops even if the transport has the
// whole body already and never looks at ctx.
type counter struct {
	ctx         context.Context
	w           io.Writer
	done, total int64
	progress    func(done, total int64)
}

func (c *counter) Write(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.w.Write(p)
	c.done += int64(n)
	if c.progress != nil {
		c.progress(c.done, c.total)
	}
	return n, err
}
