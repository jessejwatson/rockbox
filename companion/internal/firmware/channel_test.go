// SPDX-License-Identifier: GPL-2.0-or-later
package firmware

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"quaver/internal/config"
)

// fakeGitHub serves /repos/o/r/releases/latest and /repos/o/r/releases with
// the given releases (newest-created first, as GitHub does).
func fakeGitHub(t *testing.T, rels []map[string]any) string {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		withAssets := func(m map[string]any) map[string]any {
			tag := strings.TrimPrefix(m["tag_name"].(string), "v")
			out := map[string]any{"assets": []map[string]string{
				{"name": "quaver-companion-" + tag + ".tar.gz", "browser_download_url": srv.URL + "/c"},
				{"name": "quaver-" + tag + "-erosq.zip", "browser_download_url": srv.URL + "/zip/" + tag},
				{"name": "SHA256SUMS", "browser_download_url": srv.URL + "/sums/" + tag},
			}}
			for k, v := range m {
				out[k] = v
			}
			return out
		}
		switch r.URL.Path {
		case "/repos/o/r/releases":
			if r.URL.Query().Get("per_page") != "30" {
				t.Errorf("per_page = %q", r.URL.Query().Get("per_page"))
			}
			var out []map[string]any
			for _, m := range rels {
				out = append(out, withAssets(m))
			}
			json.NewEncoder(w).Encode(out)
		case "/repos/o/r/releases/latest":
			// GitHub: newest non-draft, non-prerelease
			for _, m := range rels {
				if m["draft"] != true && m["prerelease"] != true {
					json.NewEncoder(w).Encode(withAssets(m))
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/repos/o/r/releases/latest"
}

func TestChannelBetaPicksPrerelease(t *testing.T) {
	feed := fakeGitHub(t, []map[string]any{
		{"tag_name": "v0.3.0-beta.1", "draft": true, "prerelease": true},
		{"tag_name": "v0.2.0-beta.2", "prerelease": true},
		{"tag_name": "v0.1.0"},
	})
	rel, err := ForChannel(context.Background(), http.DefaultClient, feed, config.ChannelBeta)
	if err != nil || rel.Tag != "v0.2.0-beta.2" {
		t.Fatalf("beta = %+v, %v", rel, err)
	}
	if !strings.HasSuffix(rel.ZipURL, "/zip/0.2.0-beta.2") || rel.ZipName != "quaver-0.2.0-beta.2-erosq.zip" {
		t.Fatalf("assets = %+v", rel)
	}
}

func TestChannelStableIgnoresPrerelease(t *testing.T) {
	feed := fakeGitHub(t, []map[string]any{
		{"tag_name": "v0.2.0-beta.2", "prerelease": true},
		{"tag_name": "v0.1.0"},
	})
	rel, err := ForChannel(context.Background(), http.DefaultClient, feed, config.ChannelStable)
	if err != nil || rel.Tag != "v0.1.0" {
		t.Fatalf("stable = %+v, %v", rel, err)
	}
}

func TestChannelBetaTakesNewerStable(t *testing.T) {
	feed := fakeGitHub(t, []map[string]any{
		{"tag_name": "v0.2.0"},
		{"tag_name": "v0.2.0-beta.3", "prerelease": true},
	})
	rel, err := ForChannel(context.Background(), http.DefaultClient, feed, config.ChannelBeta)
	if err != nil || rel.Tag != "v0.2.0" {
		t.Fatalf("beta = %+v, %v", rel, err)
	}
}

func TestChannelBetaSemverOrder(t *testing.T) {
	// listed in an order that a naive string sort or "first item" would get wrong
	feed := fakeGitHub(t, []map[string]any{
		{"tag_name": "v0.2.0-beta.9", "prerelease": true},
		{"tag_name": "v0.2.0-beta.10", "prerelease": true},
		{"tag_name": "nightly", "prerelease": true},
		{"tag_name": "v0.1.0"},
	})
	rel, err := ForChannel(context.Background(), http.DefaultClient, feed, config.ChannelBeta)
	if err != nil || rel.Tag != "v0.2.0-beta.10" {
		t.Fatalf("beta = %+v, %v", rel, err)
	}
}

func TestChannelBetaNeedsReleasesLatestFeed(t *testing.T) {
	if _, err := ForChannel(context.Background(), http.DefaultClient, "https://example.invalid/feed.json", config.ChannelBeta); err == nil {
		t.Fatal("expected an error for a feed that isn't /releases/latest")
	}
}

func TestComparePrerelease(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.2.0-beta.10", "0.2.0-beta.9", 1},
		{"v0.2.0", "0.2.0-beta.10", 1},
		{"0.2.0-alpha.1", "0.2.0-beta.1", -1},
		{"0.2.0-beta", "0.2.0-beta.1", -1},
		{"0.2.0-beta.1", "0.2.0-rc.1", -1},
		{"0.2.0-1", "0.2.0-beta", -1},
		{"0.2.0-beta.2+abc", "0.2.0-beta.2+def", 0},
		{"0.1.9", "0.2.0-beta.1", -1},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := Compare(c.b, c.a); got != -c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

func TestEffectiveChannel(t *testing.T) {
	old := config.DefaultChannel
	t.Cleanup(func() { config.DefaultChannel = old })
	for _, c := range []struct{ build, cfg, want string }{
		{"", "", "stable"}, {"beta", "", "beta"}, {"beta", "stable", "stable"},
		{"", "beta", "beta"}, {"", "nonsense", "stable"},
	} {
		config.DefaultChannel = c.build
		if got := (&config.Config{Channel: c.cfg}).EffectiveChannel(); got != c.want {
			t.Errorf("build %q cfg %q: got %s want %s", c.build, c.cfg, got, c.want)
		}
	}
}
