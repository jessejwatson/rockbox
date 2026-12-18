// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withPack serves file as sounds-v1/rain.flac, and makes the built-in list
// have it (with want's SHA-256, if given).
func withPack(t *testing.T, file []byte, want []byte) (hits *int) {
	t.Helper()
	t.Setenv("QUAVER_CACHE_DIR", t.TempDir())
	hits = new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		if r.URL.Path != "/sounds-v1/rain.flac" {
			http.NotFound(w, r)
			return
		}
		w.Write(file)
	}))
	t.Cleanup(srv.Close)
	if want == nil {
		want = file
	}
	sum := sha256.Sum256(want)
	b, _ := json.Marshal(natureManifest{Release: "sounds-v1", Sounds: []natureSound{{
		ID: "rain", Title: "Rain", File: "rain.flac", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(want)),
		Credit: `"Rain" by someone, CC0 1.0`,
	}}})
	oldJSON, oldURL := natureJSON, PackURL
	natureJSON, PackURL = b, srv.URL+"/"
	t.Cleanup(func() { natureJSON, PackURL = oldJSON, oldURL })
	return hits
}

func onlySound(t *testing.T) Sound {
	t.Helper()
	ss, err := Pack()
	if err != nil || len(ss) != 1 {
		t.Fatal(ss, err)
	}
	return ss[0]
}

func TestPackDownloads(t *testing.T) {
	file := []byte(strings.Repeat("fLaC rain ", 5000))
	hits := withPack(t, file, nil)
	s := onlySound(t)
	if s.ID != "rain" || s.Name != "Rain" || s.Group != Nature || s.Ext != ".flac" || s.Size != int64(len(file)) || s.Cached || len(s.Version) != 64 || s.Credit == "" {
		t.Fatalf("%+v", s)
	}
	var last int64
	path, err := s.File(context.Background(), func(done, total int64) {
		if total != int64(len(file)) || done < last {
			t.Fatal(done, total)
		}
		last = done
	})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != string(file) || last != int64(len(file)) {
		t.Fatal("not the file", last)
	}
	if filepath.Dir(path) != filepath.Join(CacheDir(), "nature") {
		t.Fatal(path)
	}
	// cached now: listed so, and not downloaded again
	s = onlySound(t)
	if !s.Cached {
		t.Fatal("not cached")
	}
	if p, err := s.File(context.Background(), nil); err != nil || p != path || *hits != 1 {
		t.Fatal(p, err, *hits)
	}
}

func TestPackWrongFile(t *testing.T) {
	withPack(t, []byte("not the pack's file"), []byte("the pack's file, 25 bytes"))
	_, err := onlySound(t).File(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "isn't the nature pack's") {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(CacheDir(), "nature")); len(left) != 0 || onlySound(t).Cached {
		t.Fatal("left in the cache:", left)
	}
}

// A download cancelled part of the way, or once every byte is in (the body
// may already be buffered, so the transport never sees the cancel), stops
// with the context's error and leaves nothing in the cache.
func TestPackCancelled(t *testing.T) {
	for _, tc := range []struct {
		name string
		when func(done, total int64) bool
	}{
		{"at the start", func(done, total int64) bool { return true }},
		{"when all is in", func(done, total int64) bool { return done == total }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withPack(t, []byte(strings.Repeat("x", 1<<20)), nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			_, err := onlySound(t).File(ctx, func(done, total int64) {
				if tc.when(done, total) {
					cancel()
				}
			})
			if !errors.Is(err, context.Canceled) {
				t.Fatal("not stopped:", err)
			}
			if left, _ := os.ReadDir(filepath.Join(CacheDir(), "nature")); len(left) != 0 || onlySound(t).Cached {
				t.Fatal("left in the cache:", left)
			}
		})
	}
}

func TestPackNotFound(t *testing.T) {
	withPack(t, nil, []byte("x"))
	PackURL += "elsewhere/"
	if _, err := onlySound(t).File(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatal(err)
	}
}

func TestBuiltInPack(t *testing.T) {
	if _, err := parseNature(natureJSON); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"release": "sounds-v1", "sounds": [{"id": "Rain", "title": "Rain", "file": "rain.flac", "sha256": "` + strings.Repeat("a", 64) + `", "size": 1}]}`,
		`{"release": "sounds-v1", "sounds": [{"id": "rain", "title": "Rain", "file": "../rain.flac", "sha256": "` + strings.Repeat("a", 64) + `", "size": 1}]}`,
		`{"release": "sounds-v1", "sounds": [{"id": "rain", "title": "Rain", "file": "rain.flac", "sha256": "abc", "size": 1}]}`,
		`{"release": "../x", "sounds": [{"id": "rain", "title": "Rain", "file": "rain.flac", "sha256": "` + strings.Repeat("a", 64) + `", "size": 1}]}`,
	} {
		if _, err := parseNature([]byte(bad)); err == nil {
			t.Error("taken:", bad)
		}
	}
}
