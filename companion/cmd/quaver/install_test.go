// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
)

// fakeReleases is a GitHub API like the real repo's (BRA-T05): only
// prereleases and one draft, so /releases/latest is a 404. Each release has
// a real firmware zip and SHA256SUMS.
func fakeReleases(t *testing.T) (feed string) {
	t.Helper()
	tags := []struct {
		tag        string
		draft, pre bool
	}{
		{"v0.1.0-test1", true, false},
		{"v0.2.0-beta.9", false, true},
		{"v0.2.0-beta.20", false, true},
		{"v0.2.0-beta.18", false, true},
	}
	zips := map[string][]byte{}
	for _, r := range tags {
		v := strings.TrimPrefix(r.tag, "v")
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, body := range map[string]string{
			".rockbox/quaver.version": v + "+abc1234\n",
			".rockbox/rockbox.erosq":  "firmware " + v,
		} {
			w, _ := zw.Create(name)
			w.Write([]byte(body))
		}
		zw.Close()
		zips[v] = buf.Bytes()
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		doc := func(tag string, draft, pre bool) map[string]any {
			v := strings.TrimPrefix(tag, "v")
			dl := srv.URL + "/download/" + tag + "/"
			return map[string]any{"tag_name": tag, "draft": draft, "prerelease": pre, "assets": []map[string]string{
				{"name": "quaver-companion-" + v + ".tar.gz", "browser_download_url": dl + "c.tar.gz"},
				{"name": "quaver-" + v + "-erosq.zip", "browser_download_url": dl + "quaver-" + v + "-erosq.zip"},
				{"name": "SHA256SUMS", "browser_download_url": dl + "SHA256SUMS"},
			}}
		}
		p := r.URL.Path
		switch {
		case p == "/repos/o/r/releases":
			var out []map[string]any
			for _, x := range tags {
				out = append(out, doc(x.tag, x.draft, x.pre))
			}
			json.NewEncoder(w).Encode(out)
		case p == "/repos/o/r/releases/latest":
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"message":"Not Found"}`))
		case strings.HasPrefix(p, "/download/"):
			parts := strings.Split(strings.TrimPrefix(p, "/download/"), "/")
			v := strings.TrimPrefix(parts[0], "v")
			z := zips[v]
			switch parts[1] {
			case "SHA256SUMS":
				sum := sha256.Sum256(z)
				fmt.Fprintf(w, "%s  quaver-%s-erosq.zip\n%s  quaver-companion-%s.tar.gz\n",
					hex.EncodeToString(sum[:]), v, strings.Repeat("0", 64), v)
			case "quaver-" + v + "-erosq.zip":
				w.Write(z)
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/repos/o/r/releases/latest"
}

// installEnv sets up a quaver-beta build, a config dir with the given
// config.yaml ("" = none) and a card on the 0.1.0 test build.
func installEnv(t *testing.T, feed, cfgYAML string) (card string, out *bytes.Buffer) {
	t.Helper()
	oldFeed, oldCh, oldOut := config.DefaultUpdateFeed, config.DefaultChannel, installOut
	t.Cleanup(func() { config.DefaultUpdateFeed, config.DefaultChannel, installOut = oldFeed, oldCh, oldOut })
	config.DefaultUpdateFeed, config.DefaultChannel = feed, config.ChannelBeta
	dir := t.TempDir()
	t.Setenv("QUAVER_CONFIG_DIR", dir)
	if cfgYAML != "" {
		os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfgYAML), 0o644)
	}
	card = t.TempDir()
	os.MkdirAll(filepath.Join(card, ".rockbox"), 0o755)
	os.WriteFile(filepath.Join(card, ".rockbox", "quaver.version"), []byte("0.1.0+62f4940aab\n"), 0o644)
	out = &bytes.Buffer{}
	installOut = out
	return card, out
}

func cardVersion(t *testing.T, card string) string {
	b, _ := os.ReadFile(filepath.Join(card, ".rockbox", "quaver.version"))
	return strings.TrimSpace(string(b))
}

// From a config written by an older build, a card on 0.1.0+sha updates to
// the newest beta (0.2.0-beta.20, not the draft or a lower beta).
func TestInstallUpdatesOldCardToNewestBeta(t *testing.T) {
	feed := fakeReleases(t)
	base := strings.TrimSuffix(feed, "/latest")
	for name, cfg := range map[string]string{
		"no config": "",
		// written by builds before update_feed was omitted: the default, pinned
		"old build, default feed": "servers:\n- name: Home\n  url: https://m.example\n  username: j\nupdate_feed: " + feed + "\nagent:\n  auto_sync: true\n  notify: true\n",
		// pointed at the 0.1.0 test release (draft) or the release list
		"old build, test release feed":  "update_feed: " + base + "/tags/v0.1.0-test1\n",
		"old build, releases list feed": "update_feed: " + base + "\n",
		"old build, draft id feed":      "update_feed: " + base + "/987654\n",
		"empty feed":                    "update_feed: \"\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			card, out := installEnv(t, feed, cfg)
			if err := run([]string{"install", card}); err != nil {
				t.Fatalf("install: %v\n%s", err, out)
			}
			if v := cardVersion(t, card); v != "0.2.0-beta.20+abc1234" {
				t.Fatalf("card has %s\n%s", v, out)
			}
			for _, want := range []string{
				"Channel: beta (build default)", "Update feed: " + feed,
				"Installed firmware: 0.1.0+62f4940aab", "Chosen release: 0.2.0-beta.20 (quaver-0.2.0-beta.20-erosq.zip)",
				"Installed 0.2.0-beta.20+abc1234",
			} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
			// second run: nothing to do, the card is not touched
			out.Reset()
			os.WriteFile(filepath.Join(card, ".rockbox", "rockbox.erosq"), []byte("mine"), 0o644)
			if err := run([]string{"install", card}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "Nothing to do") || !strings.Contains(out.String(), "Installed firmware: 0.2.0-beta.20+abc1234") {
				t.Fatalf("second run:\n%s", out)
			}
			if b, _ := os.ReadFile(filepath.Join(card, ".rockbox", "rockbox.erosq")); string(b) != "mine" {
				t.Fatal("up-to-date card was rewritten")
			}
			// --force reinstalls
			out.Reset()
			if err := run([]string{"install", card, "--force"}); err != nil || !strings.Contains(out.String(), "Installed 0.2.0-beta.20") {
				t.Fatalf("--force: %v\n%s", err, out)
			}
		})
	}
}

// channel: stable in config.yaml while there is no stable release: the error
// says why and what to do, and the report shows where the channel came from.
func TestInstallStableChannelWithoutStableRelease(t *testing.T) {
	feed := fakeReleases(t)
	card, out := installEnv(t, feed, "channel: stable\n")
	err := run([]string{"install", card})
	if err == nil || !strings.Contains(err.Error(), "no stable release yet") || !strings.Contains(err.Error(), "v0.2.0-beta.20") {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{"Channel: stable (config.yaml)", "Update feed: " + feed, "Installed firmware: 0.1.0+62f4940aab", "Chosen release: none"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if v := cardVersion(t, card); v != "0.1.0+62f4940aab" {
		t.Fatalf("card changed: %s", v)
	}
}
