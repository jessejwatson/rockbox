// SPDX-License-Identifier: GPL-2.0-or-later
package firmware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"quaver/internal/config"
)

// cdnAPI is GitHub as BRA-T12 sees it: the static feeds on the "CDN"
// (/o/r/releases/download/...) and the REST API (/repos/o/r/...), counting
// what each is asked.
type cdnAPI struct {
	*httptest.Server
	mu         gosync.Mutex
	static     map[string]string // channel -> feed JSON; missing: 404
	apiTag     string            // the API's newest release
	apiStatus  int               // non-zero: the API answers this
	rateReset  time.Time         // with apiStatus 403: X-RateLimit-Reset
	etag       string
	sums       map[string]string // version -> SHA256SUMS body
	cdnHits    int
	apiHits    int
	api304     int
	authHeader []string // the Authorization each request carried
}

func newCDNAPI(t *testing.T) *cdnAPI {
	t.Helper()
	c := &cdnAPI{static: map[string]string{}, sums: map[string]string{}, etag: `"v1"`}
	c.Server = httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(c.Close)
	// the API is this server, for the token, ETags and cache
	u, _ := url.Parse(c.URL)
	apiHosts[u.Host] = true
	t.Cleanup(func() { delete(apiHosts, u.Host) })
	cache := filepath.Join(t.TempDir(), "feed-cache.json")
	APICachePath = func() string { return cache }
	t.Cleanup(func() { APICachePath = func() string { return filepath.Join(config.Dir(), "feed-cache.json") } })
	saved := githubToken
	githubToken = func() string { return "" }
	t.Cleanup(func() { githubToken = saved })
	return c
}

func (c *cdnAPI) feed() string { return c.URL + "/repos/o/r/releases/latest" }

func (c *cdnAPI) release(tag string) map[string]any {
	v := strings.TrimPrefix(tag, "v")
	return map[string]any{"tag_name": tag, "assets": []map[string]string{
		{"name": "quaver-" + v + "-erosq.zip", "browser_download_url": c.URL + "/zip/" + v},
		{"name": "SHA256SUMS", "browser_download_url": c.URL + "/sums/" + v},
	}}
}

func (c *cdnAPI) serve(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.authHeader = append(c.authHeader, r.Header.Get("Authorization"))
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, "/o/r/releases/download/feed/feed-"):
		c.cdnHits++
		ch := strings.TrimSuffix(strings.TrimPrefix(p, "/o/r/releases/download/feed/feed-"), ".json")
		body, ok := c.static[ch]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	case strings.HasPrefix(p, "/o/r/releases/download/v") && strings.HasSuffix(p, "/SHA256SUMS"):
		v := strings.TrimSuffix(strings.TrimPrefix(p, "/o/r/releases/download/v"), "/SHA256SUMS")
		body, ok := c.sums[v]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	case p == "/repos/o/r/releases/latest" || p == "/repos/o/r/releases":
		c.apiHits++
		if c.apiStatus != 0 {
			if !c.rateReset.IsZero() {
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(c.rateReset.Unix(), 10))
			}
			w.WriteHeader(c.apiStatus)
			fmt.Fprint(w, `{"message": "API rate limit exceeded for 192.0.2.1."}`)
			return
		}
		if r.Header.Get("If-None-Match") == c.etag {
			c.api304++
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", c.etag)
		if p == "/repos/o/r/releases" {
			json.NewEncoder(w).Encode([]any{c.release(c.apiTag)})
			return
		}
		json.NewEncoder(w).Encode(c.release(c.apiTag))
	default:
		http.NotFound(w, r)
	}
}

func (c *cdnAPI) setStatic(channel, tag, newest string) {
	v := strings.TrimPrefix(tag, "v")
	doc := map[string]any{"schema": FeedSchema, "channel": channel, "tag": tag, "newest": newest}
	if tag != "" {
		doc["version"] = v
		doc["zip_name"] = "quaver-" + v + "-erosq.zip"
		doc["zip_url"] = c.URL + "/o/r/releases/download/" + tag + "/quaver-" + v + "-erosq.zip"
		doc["sums_url"] = c.URL + "/o/r/releases/download/" + tag + "/SHA256SUMS"
	}
	b, _ := json.Marshal(doc)
	c.mu.Lock()
	c.static[channel] = string(b)
	c.mu.Unlock()
}

func (c *cdnAPI) counts() (cdn, api, api304 int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cdnHits, c.apiHits, c.api304
}

func TestFeedURLs(t *testing.T) {
	for _, tc := range []struct{ feed, base string }{
		{"https://api.github.com/repos/jessejwatson/rockbox/releases/latest", "https://github.com/jessejwatson/rockbox/releases/download"},
		{"https://github.com/jessejwatson/rockbox/releases", "https://github.com/jessejwatson/rockbox/releases/download"},
		{"https://api.github.com/repos/o/r/releases?per_page=30", ""},
		{"http://127.0.0.1:3000/repos/o/r/releases/latest", "http://127.0.0.1:3000/o/r/releases/download"},
		{"https://example.com/feed.json", ""},
		{"", ""},
	} {
		got, ok := DownloadBase(tc.feed)
		if got != tc.base || ok != (tc.base != "") {
			t.Errorf("DownloadBase(%q) = %q, %v; want %q", tc.feed, got, ok, tc.base)
		}
	}
	api := "https://api.github.com/repos/o/r/releases/latest"
	if got := StaticFeedURL(api, config.ChannelBeta); got != "https://github.com/o/r/releases/download/feed/feed-beta.json" {
		t.Errorf("beta: %s", got)
	}
	if got := StaticFeedURL(api, ""); got != "https://github.com/o/r/releases/download/feed/feed-stable.json" {
		t.Errorf("stable: %s", got)
	}
	if got := SumsURL(api, "quaver-0.2.0-beta.574-erosq (1).zip"); got != "https://github.com/o/r/releases/download/v0.2.0-beta.574/SHA256SUMS" {
		t.Errorf("SumsURL: %s", got)
	}
	if got := SumsURL(api, "rockbox.zip"); got != "" {
		t.Errorf("SumsURL of a non-Quaver zip: %s", got)
	}
}

func TestReleaseName(t *testing.T) {
	for in, want := range map[string]string{
		"quaver-0.2.0-beta.574-erosq.zip":     "quaver-0.2.0-beta.574-erosq.zip",
		"quaver-0.2.0-beta.574-erosq (1).zip": "quaver-0.2.0-beta.574-erosq.zip",
		"quaver-0.2.0-beta.574-erosq(2).zip":  "quaver-0.2.0-beta.574-erosq.zip",
		"SHA256SUMS (1)":                      "SHA256SUMS",
		"SHA256SUMS(3)":                       "SHA256SUMS",
		"SHA256SUMS":                          "SHA256SUMS",
	} {
		if got := ReleaseName(in); got != want {
			t.Errorf("ReleaseName(%q) = %q, want %q", in, got, want)
		}
	}
}

// The normal path: the static feed only, never the API.
func TestForChannelStaticFeedNoAPI(t *testing.T) {
	c := newCDNAPI(t)
	c.setStatic(config.ChannelBeta, "v0.2.0-beta.574", "v0.2.0-beta.574")
	c.setStatic(config.ChannelStable, "v0.1.9", "v0.2.0-beta.574")
	c.apiStatus = http.StatusForbidden // would fail if asked
	ctx := context.Background()
	for ch, want := range map[string]string{config.ChannelBeta: "v0.2.0-beta.574", config.ChannelStable: "v0.1.9"} {
		rel, err := ForChannel(ctx, http.DefaultClient, c.feed(), ch)
		if err != nil {
			t.Fatalf("%s: %v", ch, err)
		}
		if rel.Tag != want || rel.ZipName != "quaver-"+want[1:]+"-erosq.zip" || !strings.HasSuffix(rel.SumsURL, "/"+want+"/SHA256SUMS") {
			t.Errorf("%s: %+v", ch, rel)
		}
	}
	if cdn, api, _ := c.counts(); cdn != 2 || api != 0 {
		t.Errorf("cdn %d api %d; want 2 and 0", cdn, api)
	}
}

func TestForChannelStaticNoStable(t *testing.T) {
	c := newCDNAPI(t)
	c.setStatic(config.ChannelStable, "", "v0.2.0-beta.20")
	_, err := ForChannel(context.Background(), http.DefaultClient, c.feed(), config.ChannelStable)
	var ns *NoStableError
	if !errors.As(err, &ns) || !strings.Contains(err.Error(), "no stable release yet") || !strings.Contains(err.Error(), "v0.2.0-beta.20") {
		t.Fatalf("err = %v", err)
	}
	if _, api, _ := c.counts(); api != 0 {
		t.Errorf("the API was asked %d times", api)
	}
}

// No static feed (not published yet, or a Forgejo): the API, with ETags.
func TestForChannelAPIFallbackETag(t *testing.T) {
	c := newCDNAPI(t)
	c.apiTag = "v0.3.0"
	ctx := context.Background()
	for i := range 2 {
		rel, err := ForChannel(ctx, http.DefaultClient, c.feed(), config.ChannelBeta)
		if err != nil || rel.Tag != "v0.3.0" {
			t.Fatalf("check %d: %v %+v", i, err, rel)
		}
	}
	if _, api, n304 := c.counts(); api != 2 || n304 != 1 {
		t.Errorf("api %d, 304s %d; want 2 and 1 (the second conditional)", api, n304)
	}
	// a bad static feed is also a fallback, not an error
	c.mu.Lock()
	c.static[config.ChannelBeta] = `{"schema": 99}`
	c.mu.Unlock()
	if rel, err := ForChannel(ctx, http.DefaultClient, c.feed(), config.ChannelBeta); err != nil || rel.Tag != "v0.3.0" {
		t.Errorf("unknown schema: %v %+v", err, rel)
	}
}

func TestRateLimitMessageAndCache(t *testing.T) {
	c := newCDNAPI(t)
	ctx := context.Background()
	reset := time.Date(2026, 12, 22, 14, 37, 0, 0, time.Local)
	c.apiStatus, c.rateReset = http.StatusForbidden, reset
	_, err := ForChannel(ctx, http.DefaultClient, c.feed(), config.ChannelBeta)
	var rl *RateLimitError
	if !errors.As(err, &rl) || !rl.Reset.Equal(reset) {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{"GitHub is limiting update checks from this network", "try again after 14:37", "quaver install --zip"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q lacks %q", err, want)
		}
	}
	if !RetryAt(err).Equal(reset) {
		t.Errorf("RetryAt = %v", RetryAt(err))
	}
	// with a last good answer cached, that answer
	c.mu.Lock()
	c.apiStatus, c.apiTag = 0, "v0.3.1"
	c.mu.Unlock()
	if rel, err := ForChannel(ctx, http.DefaultClient, c.feed(), config.ChannelBeta); err != nil || rel.Tag != "v0.3.1" {
		t.Fatalf("%v %+v", err, rel)
	}
	c.mu.Lock()
	c.apiStatus = http.StatusForbidden
	c.mu.Unlock()
	if rel, err := ForChannel(ctx, http.DefaultClient, c.feed(), config.ChannelBeta); err != nil || rel.Tag != "v0.3.1" {
		t.Errorf("rate-limited with a cache: %v %+v", err, rel)
	}
	// a 403 that isn't the rate limit stays an HTTPError
	c.mu.Lock()
	c.rateReset = time.Time{}
	c.mu.Unlock()
	resp := &http.Response{StatusCode: 403, Header: http.Header{}}
	if rateLimited("u", resp, "Resource not accessible") != nil {
		t.Error("a plain 403 read as a rate limit")
	}
	resp.StatusCode = 429
	if rateLimited("u", resp, "") == nil {
		t.Error("429 not read as a rate limit")
	}
	if !strings.Contains((&RateLimitError{}).Error(), "try again later") {
		t.Error("no reset: not 'later'")
	}
}

// The token goes to the API only, never to the CDN.
func TestTokenOnlyToAPI(t *testing.T) {
	c := newCDNAPI(t)
	githubToken = func() string { return "s3cret" }
	c.apiTag = "v0.3.0"
	if _, err := ForChannel(context.Background(), http.DefaultClient, c.feed(), config.ChannelBeta); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// the CDN (404), then the API
	if len(c.authHeader) != 2 || c.authHeader[0] != "" || c.authHeader[1] != "Bearer s3cret" {
		t.Errorf("Authorization headers: %q", c.authHeader)
	}
	b, _ := os.ReadFile(APICachePath())
	if strings.Contains(string(b), "s3cret") {
		t.Error("the token is in the cache")
	}
}

func TestAutoWaitsForRateLimitReset(t *testing.T) {
	c := newCDNAPI(t)
	c.apiStatus = http.StatusForbidden
	clock := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	c.rateReset = clock.Add(40 * time.Minute)
	a := &Auto{HTTP: http.DefaultClient, Feed: c.feed(), Channel: config.ChannelBeta,
		Cache: filepath.Join(t.TempDir(), "check.json"), Now: func() time.Time { return clock }}
	if _, _, err := a.latest(context.Background()); err == nil {
		t.Fatal("no error")
	}
	_, api0, _ := c.counts()
	for _, after := range []time.Duration{RetryAfter + time.Minute, 39 * time.Minute} {
		clock = time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local).Add(after)
		_, failed, _ := a.latest(context.Background())
		if failed == nil {
			t.Errorf("at +%v the feed was asked before the reset", after)
		}
	}
	if _, api, _ := c.counts(); api != api0 {
		t.Errorf("API asked %d more times", api-api0)
	}
	clock = clock.Add(2 * time.Minute) // past the reset
	if _, failed, _ := a.latest(context.Background()); failed != nil {
		t.Error("not asked after the reset")
	}
}

func TestSelfCheckWaitsForRateLimitReset(t *testing.T) {
	c := newCDNAPI(t)
	c.apiStatus = http.StatusForbidden
	clock := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	c.rateReset = clock.Add(3 * time.Hour)
	sc := &SelfCheck{HTTP: http.DefaultClient, Feed: c.feed(), Channel: config.ChannelBeta, Current: "0.1.0",
		Cache: filepath.Join(t.TempDir(), "u.json"), Now: func() time.Time { return clock }}
	if _, err := sc.Refresh(context.Background()); err == nil {
		t.Fatal("no error")
	}
	clock = clock.Add(2 * time.Hour) // past SelfRetryEvery, before the reset
	if sc.Stale() {
		t.Error("stale before the reset")
	}
	clock = clock.Add(90 * time.Minute)
	if !sc.Stale() {
		t.Error("not stale after the reset")
	}
}

// install --zip (BRA-T12 6): the right SHA256SUMS among several, else the
// release's own.
func TestLocalSums(t *testing.T) {
	c := newCDNAPI(t)
	dir := t.TempDir()
	zipName := "quaver-0.2.0-beta.574-erosq.zip"
	zip := filepath.Join(dir, zipName)
	os.WriteFile(zip, []byte("firmware"), 0o644)
	sum := sha256.Sum256([]byte("firmware"))
	good := hex.EncodeToString(sum[:]) + "  " + zipName + "\n"
	old := strings.Repeat("0", 64) + "  quaver-0.2.0-beta.105-erosq.zip\n"
	ctx := context.Background()
	tmp := t.TempDir()

	// only the zip downloaded, no SHA256SUMS at all: fetched from the
	// release, nothing else to do
	c.sums["0.2.0-beta.574"] = good
	if s, err := LocalSums(ctx, http.DefaultClient, c.feed(), zip, tmp); err != nil || filepath.Dir(s) != tmp {
		t.Fatalf("zip alone: %q %v", s, err)
	} else if err := Verify(zip, s); err != nil {
		t.Errorf("zip alone, verify: %v", err)
	}

	// only an old one: fetched from the release
	os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(old), 0o644)
	c.sums["0.2.0-beta.574"] = good
	s, err := LocalSums(ctx, http.DefaultClient, c.feed(), zip, tmp)
	if err != nil || filepath.Dir(s) != tmp {
		t.Fatalf("fetched: %q %v", s, err)
	}
	if err := Verify(zip, s); err != nil {
		t.Errorf("verify the fetched sums: %v", err)
	}

	// the browser's second download lists it: that one, no fetch
	delete(c.sums, "0.2.0-beta.574")
	second := filepath.Join(dir, "SHA256SUMS (1)")
	os.WriteFile(second, []byte(good), 0o644)
	if s, err := LocalSums(ctx, http.DefaultClient, c.feed(), zip, tmp); err != nil || s != second {
		t.Errorf("next to it: %q %v", s, err)
	}

	// the zip itself a second download
	zip2 := filepath.Join(dir, "quaver-0.2.0-beta.574-erosq (1).zip")
	os.WriteFile(zip2, []byte("firmware"), 0o644)
	if s, err := LocalSums(ctx, http.DefaultClient, c.feed(), zip2, tmp); err != nil || s != second {
		t.Errorf("zip (1): %q %v", s, err)
	} else if err := Verify(zip2, s); err != nil {
		t.Errorf("verify zip (1): %v", err)
	}

	// neither: the error gives the URL
	os.Remove(second)
	_, err = LocalSums(ctx, http.DefaultClient, c.feed(), zip, tmp)
	want := c.URL + "/o/r/releases/download/v0.2.0-beta.574/SHA256SUMS"
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "SHA256SUMS of another release") {
		t.Errorf("err = %v", err)
	}
}

// The CI script's feeds are what the companion reads (tools/quaver-feed.sh).
func TestFeedScriptContract(t *testing.T) {
	script, _ := filepath.Abs("../../../tools/quaver-feed.sh")
	if _, err := os.Stat(script); err != nil {
		t.Skip("tools/quaver-feed.sh not here")
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq")
	}
	c := newCDNAPI(t)
	dl := c.URL + "/o/r/releases/download/"
	rel := func(tag string, pre bool) map[string]any {
		v := strings.TrimPrefix(tag, "v")
		return map[string]any{"tag_name": tag, "prerelease": pre, "draft": false, "html_url": "https://x/" + tag,
			"assets": []map[string]string{
				{"name": "quaver-" + v + "-erosq.zip", "browser_download_url": dl + tag + "/quaver-" + v + "-erosq.zip"},
				{"name": "SHA256SUMS", "browser_download_url": dl + tag + "/SHA256SUMS"},
			}}
	}
	dir := t.TempDir()
	b, _ := json.Marshal([]any{rel("v0.2.0-beta.574", true), rel("v0.1.9", false)})
	os.WriteFile(filepath.Join(dir, "rel.json"), b, 0o644)
	if out, err := exec.Command("bash", script, filepath.Join(dir, "rel.json"), dir).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, ch := range []string{config.ChannelBeta, config.ChannelStable} {
		b, err := os.ReadFile(filepath.Join(dir, "feed-"+ch+".json"))
		if err != nil {
			t.Fatal(err)
		}
		c.mu.Lock()
		c.static[ch] = string(b)
		c.mu.Unlock()
	}
	c.apiStatus = http.StatusForbidden
	for ch, want := range map[string]string{config.ChannelBeta: "v0.2.0-beta.574", config.ChannelStable: "v0.1.9"} {
		r, err := ForChannel(context.Background(), http.DefaultClient, c.feed(), ch)
		if err != nil || r.Tag != want || r.SumsURL != dl+want+"/SHA256SUMS" {
			t.Errorf("%s: %v %+v", ch, err, r)
		}
	}
}
