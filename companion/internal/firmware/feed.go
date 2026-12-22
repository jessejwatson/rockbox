// SPDX-License-Identifier: GPL-2.0-or-later

package firmware

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	gosync "sync"
	"time"

	"quaver/internal/config"
)

// BRA-T12: GitHub's REST API allows 60 unauthenticated requests an hour per
// address, shared by everything behind it (a school's or an office's one
// public address), so update checks failed with "API rate limit exceeded".
//
// The normal path doesn't use the API: CI publishes a small static feed per
// channel as an asset of a fixed release, "feed"
// (tools/quaver-feed.sh), served from GitHub's CDN like any download:
//
//	https://github.com/<owner>/<repo>/releases/download/feed/feed-beta.json
//	https://github.com/<owner>/<repo>/releases/download/feed/feed-stable.json
//
// Its URL comes from update_feed (the API's .../releases/latest, as
// config.NormalizeFeed makes every form), so existing configs move to it
// with no change. Only when it can't be read is the API asked: with a
// GitHub token when there is one, conditionally (If-None-Match: a 304
// doesn't count against the limit), and with the last good answer kept
// for when GitHub refuses.

// FeedSchema is the static feed's format version (tools/quaver-feed.sh).
const FeedSchema = 1

// staticFeed is feed-<channel>.json.
type staticFeed struct {
	Schema  int    `json:"schema"`
	Channel string `json:"channel"`
	Tag     string `json:"tag"` // "" when the channel has no release yet
	Version string `json:"version"`
	ZipName string `json:"zip_name"`
	ZipURL  string `json:"zip_url"`
	SumsURL string `json:"sums_url"`
	Notes   string `json:"notes_url,omitempty"`
	// Newest is the newest release of any channel, for "no stable release
	// yet (the newest is the prerelease ...)".
	Newest string `json:"newest,omitempty"`
}

// apiFeedRe is update_feed in its normal form (config.NormalizeFeed).
var apiFeedRe = regexp.MustCompile(`^(https?://[^/]+)/repos/([^/]+)/([^/]+)/releases/latest/?$`)

// DownloadBase is where the feed's releases are downloaded from,
// "https://github.com/<owner>/<repo>/releases/download" for GitHub's API
// (Forgejo and Gitea serve the same path on their own host), or false when
// update_feed isn't a releases API URL.
func DownloadBase(feed string) (string, bool) {
	m := apiFeedRe.FindStringSubmatch(config.NormalizeFeed(feed))
	if m == nil {
		return "", false
	}
	host := m[1]
	if host == "https://api.github.com" {
		host = "https://github.com"
	}
	return host + "/" + m[2] + "/" + m[3] + "/releases/download", true
}

// StaticFeedURL is the CDN feed for channel, or "" when update_feed has
// none.
func StaticFeedURL(feed, channel string) string {
	base, ok := DownloadBase(feed)
	if !ok {
		return ""
	}
	if channel != config.ChannelBeta {
		channel = config.ChannelStable
	}
	return base + "/feed/feed-" + channel + ".json"
}

// NoStableError: the stable channel has no release yet.
type NoStableError struct{ Newest string }

func (e *NoStableError) Error() string {
	s := "no stable release yet"
	if e.Newest != "" {
		s += " (the newest release is the prerelease " + e.Newest + ")"
	}
	return s + ": use the beta channel (channel: beta in " + config.Path() + ", or brew install quaver-beta)"
}

// fromStatic reads the CDN feed. An error means: ask the API instead,
// except a NoStableError, which is the answer.
func fromStatic(ctx context.Context, hc *http.Client, feed, channel string) (*Release, error) {
	u := StaticFeedURL(feed, channel)
	if u == "" {
		return nil, errors.New("no static feed for " + feed)
	}
	var sf staticFeed
	if err := getJSON(ctx, hc, u, &sf); err != nil {
		return nil, err
	}
	if sf.Schema != FeedSchema {
		return nil, fmt.Errorf("%s: schema %d, this quaver reads %d", u, sf.Schema, FeedSchema)
	}
	if sf.Tag == "" {
		if channel == config.ChannelBeta {
			return nil, fmt.Errorf("%s: no release", u)
		}
		return nil, &NoStableError{Newest: sf.Newest}
	}
	if !semverRe.MatchString(sf.Tag) || !zipRe.MatchString(sf.ZipName) || sf.ZipURL == "" || sf.SumsURL == "" {
		return nil, fmt.Errorf("%s: incomplete release %q", u, sf.Tag)
	}
	return &Release{Tag: sf.Tag, ZipName: sf.ZipName, ZipURL: sf.ZipURL, SumsURL: sf.SumsURL}, nil
}

// RateLimitError: GitHub refused the API request for its rate limit.
type RateLimitError struct {
	URL   string
	Reset time.Time // zero when GitHub didn't say
}

func (e *RateLimitError) Error() string {
	when := "later"
	if !e.Reset.IsZero() {
		when = "after " + e.Reset.Local().Format("15:04")
	}
	return "GitHub is limiting update checks from this network; try again " + when +
		", or install a downloaded zip with quaver install --zip"
}

// RetryAt is when to ask again after err: the rate limit's reset, or zero.
func RetryAt(err error) time.Time {
	var rl *RateLimitError
	if errors.As(err, &rl) {
		return rl.Reset
	}
	return time.Time{}
}

// rateLimited reads a refusal for the rate limit (403 or 429 with no
// requests left, or GitHub's message), or nil.
func rateLimited(u string, resp *http.Response, message string) *RateLimitError {
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusTooManyRequests {
		return nil
	}
	if resp.Header.Get("X-RateLimit-Remaining") != "0" && !strings.Contains(strings.ToLower(message), "rate limit") &&
		resp.StatusCode != http.StatusTooManyRequests {
		return nil
	}
	e := &RateLimitError{URL: u}
	if s, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && s > 0 {
		e.Reset = time.Unix(s, 0)
	} else if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s >= 0 {
		e.Reset = now().Add(time.Duration(s) * time.Second)
	}
	return e
}

// now is the clock (tests).
var now = time.Now

// apiHosts' /repos/ URLs get the token, the conditional requests and the
// cache: GitHub's API (tests add their server). Never the downloads.
var apiHosts = map[string]bool{"api.github.com": true}

// githubToken is sent to the API when there is one: it raises the limit to
// 5,000 requests an hour. From the environment, else `gh auth token`. Never
// required, stored or logged.
var githubToken = func() string {
	for _, k := range []string{"QUAVER_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN", "HOMEBREW_GITHUB_API_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ghAuthToken()
}

var (
	ghOnce  gosync.Once
	ghToken string
)

// ghAuthToken is `gh auth token` (the GitHub CLI's login), asked once per
// process, or "".
func ghAuthToken() string {
	ghOnce.Do(func() {
		gh, err := exec.LookPath("gh")
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, gh, "auth", "token").Output()
		if err == nil {
			ghToken = strings.TrimSpace(string(out))
		}
	})
	return ghToken
}

// APICachePath is the API answers kept, with their ETags.
var APICachePath = func() string { return filepath.Join(config.Dir(), "feed-cache.json") }

type apiCacheEntry struct {
	ETag string          `json:"etag"`
	Body json.RawMessage `json:"body"`
	Got  time.Time       `json:"got"`
}

var apiCacheMu gosync.Mutex

func loadAPICache() map[string]apiCacheEntry {
	m := map[string]apiCacheEntry{}
	if b, err := os.ReadFile(APICachePath()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func cachedAPI(u string) (apiCacheEntry, bool) {
	apiCacheMu.Lock()
	defer apiCacheMu.Unlock()
	e, ok := loadAPICache()[u]
	return e, ok && len(e.Body) > 0
}

func saveAPI(u string, e apiCacheEntry) {
	apiCacheMu.Lock()
	defer apiCacheMu.Unlock()
	m := loadAPICache()
	m[u] = e
	if b, err := json.Marshal(m); err == nil {
		os.MkdirAll(filepath.Dir(APICachePath()), 0o755)
		config.WriteAtomic(APICachePath(), b, 0o644)
	}
}

// getJSON reads url's JSON into v. For the API: the token, If-None-Match
// with the cached answer's ETag (a 304 is that answer), and on a rate-limit
// refusal the cached answer if there is one, else a RateLimitError.
func getJSON(ctx context.Context, hc *http.Client, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	api := false
	if pu, perr := url.Parse(u); perr == nil && apiHosts[pu.Host] && strings.HasPrefix(pu.Path, "/repos/") {
		api = true
	}
	var cached apiCacheEntry
	haveCache := false
	if api {
		if tok := githubToken(); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if cached, haveCache = cachedAPI(u); haveCache && cached.ETag != "" {
			req.Header.Set("If-None-Match", cached.ETag)
		}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	decode := func(b []byte) error {
		if err := json.Unmarshal(b, v); err != nil {
			return fmt.Errorf("update feed %s: %w", u, err)
		}
		return nil
	}
	switch {
	case resp.StatusCode == http.StatusOK:
		b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return fmt.Errorf("update feed %s: %w", u, err)
		}
		if err := decode(b); err != nil {
			return err
		}
		if api {
			saveAPI(u, apiCacheEntry{ETag: resp.Header.Get("ETag"), Body: b, Got: now()})
		}
		return nil
	case resp.StatusCode == http.StatusNotModified && haveCache:
		return decode(cached.Body)
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
	if api {
		if rl := rateLimited(u, resp, body.Message); rl != nil {
			if haveCache { // the last good answer
				return decode(cached.Body)
			}
			return rl
		}
	}
	return &HTTPError{URL: u, Status: resp.StatusCode, Message: body.Message}
}

// SumsURL is the SHA256SUMS of the release a firmware zip came from, from
// its name (quaver-<version>-erosq.zip; a browser's " (1)" ignored), or ""
// when the name or update_feed doesn't say.
func SumsURL(feed, zipName string) string {
	base, ok := DownloadBase(feed)
	if !ok {
		return ""
	}
	v, ok := zipVersion(zipName)
	if !ok {
		return ""
	}
	return base + "/v" + v + "/SHA256SUMS"
}

var zipVersionRe = regexp.MustCompile(`^quaver-(.+)-erosq\.zip$`)

// zipVersion is the version in a firmware zip's name.
func zipVersion(name string) (string, bool) {
	m := zipVersionRe.FindStringSubmatch(ReleaseName(name))
	if m == nil || !semverRe.MatchString("v"+m[1]) {
		return "", false
	}
	return m[1], true
}

// browserCopyRe is the " (1)" or "(1)" a browser adds to a second download
// of the same name, before the extension if there is one.
var browserCopyRe = regexp.MustCompile(`^(.+?) ?\(\d+\)(\.[A-Za-z]+)?$`)

// ReleaseName is a downloaded file's name as the release has it, without a
// browser's " (1)": "quaver-0.2.0-erosq (1).zip" is quaver-0.2.0-erosq.zip,
// "SHA256SUMS (1)" is SHA256SUMS.
func ReleaseName(name string) string {
	return browserCopyRe.ReplaceAllString(name, "$1$2")
}

// listsZip says sumsPath has a checksum for the firmware zip named name.
func listsZip(sumsPath, name string) bool {
	b, err := os.ReadFile(sumsPath)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		if _, file, ok := sumsLine(line); ok && file == name {
			return true
		}
	}
	return false
}

// FindSums is the checksums file for a downloaded firmware zip: of the
// SHA256SUMS files next to it (a browser saves a second one as
// "SHA256SUMS (1)"), the newest that lists it, or "".
func FindSums(zipPath string) string {
	name := ReleaseName(filepath.Base(zipPath))
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(zipPath), "SHA256SUMS*"))
	best, bestTime := "", time.Time{}
	for _, m := range matches {
		fi, err := os.Stat(m)
		if err != nil || fi.IsDir() || fi.Size() > 1<<20 {
			continue
		}
		if listsZip(m, name) && (best == "" || fi.ModTime().After(bestTime)) {
			best, bestTime = m, fi.ModTime()
		}
	}
	return best
}

// LocalSums finds the checksums for a downloaded firmware zip when none was
// named (BRA-T12): FindSums, else the release's own SHA256SUMS fetched from
// its download URL (from the zip's name and update_feed, not the API) into
// dir. The error says which URL to download.
func LocalSums(ctx context.Context, hc *http.Client, feed, zipPath, dir string) (string, error) {
	if s := FindSums(zipPath); s != "" {
		return s, nil
	}
	name := ReleaseName(filepath.Base(zipPath))
	here := filepath.Dir(absPath(zipPath))
	// what the plain SHA256SUMS there is, if there's one: "the SHA256SUMS
	// of another release"
	why := "no SHA256SUMS next to " + zipPath + " lists " + name
	if plain := filepath.Join(here, "SHA256SUMS"); fileExists(plain) {
		why = Verify(zipPath, plain).Error()
	}
	u := SumsURL(feed, name)
	if u == "" {
		return "", fmt.Errorf("%s. Download the SHA256SUMS from the same release as the zip into %s, or name it with --sums",
			why, here)
	}
	dest := filepath.Join(dir, "SHA256SUMS")
	err := fetch(ctx, hc, u, dest, nil)
	if err == nil && !listsZip(dest, name) {
		err = errors.New("it doesn't list " + name)
	}
	if err != nil {
		return "", fmt.Errorf("%s, and the release's couldn't be used (%v). Download it from %s into %s, or name it with --sums",
			why, err, u, here)
	}
	return dest, nil
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}
