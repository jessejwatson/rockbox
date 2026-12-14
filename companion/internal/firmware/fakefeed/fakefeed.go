// SPDX-License-Identifier: GPL-2.0-or-later

// Package fakefeed is a fake GitHub releases feed for tests (B1-T21): one
// release with its firmware zip and SHA256SUMS, counting the requests.
package fakefeed

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	gosync "sync"
	"testing"
	"time"
)

// Feed serves /repos/o/r/releases/latest, /repos/o/r/releases, the zip and
// SHA256SUMS. Change its fields under Lock.
type Feed struct {
	*httptest.Server
	gosync.Mutex
	Tag     string // the release, e.g. "v0.3.0"
	Status  int    // answer the feed with this HTTP status (0: 200)
	Corrupt bool   // SHA256SUMS doesn't match the zip
	// Delay holds each feed answer (a slow feed).
	Delay time.Duration
	// Checks is the feed requests; Downloads the zip requests.
	Checks, Downloads int
}

// New starts a feed with one release, tag.
func New(t testing.TB, tag string) *Feed {
	f := &Feed{Tag: tag}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

// URL is the feed, as config's update_feed.
func (f *Feed) URL() string { return f.Server.URL + "/repos/o/r/releases/latest" }

// Counts is the feed and zip requests so far.
func (f *Feed) Counts() (checks, downloads int) {
	f.Lock()
	defer f.Unlock()
	return f.Checks, f.Downloads
}

// version is the tag without its v.
func (f *Feed) version() string {
	if len(f.Tag) > 0 && f.Tag[0] == 'v' {
		return f.Tag[1:]
	}
	return f.Tag
}

func (f *Feed) zipName() string { return "quaver-" + f.version() + "-erosq.zip" }

// Zip is the release's firmware: .rockbox/rockbox.erosq and quaver.version.
func (f *Feed) Zip() []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, file := range [][2]string{ // in order: the same bytes each time
		{".rockbox/rockbox.erosq", "firmware " + f.version()},
		{".rockbox/themes/quaver.cfg", "theme " + f.version()},
		{".rockbox/quaver.version", f.version() + "\n"},
	} {
		w, _ := zw.Create(file[0])
		w.Write([]byte(file[1]))
	}
	zw.Close()
	return b.Bytes()
}

func (f *Feed) serve(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	delay := f.Delay
	f.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	f.Lock()
	defer f.Unlock()
	doc := map[string]any{
		"tag_name": f.Tag,
		"assets": []map[string]string{
			{"name": f.zipName(), "browser_download_url": f.Server.URL + "/zip"},
			{"name": "SHA256SUMS", "browser_download_url": f.Server.URL + "/sums"},
		},
	}
	switch r.URL.Path {
	case "/repos/o/r/releases/latest", "/repos/o/r/releases":
		f.Checks++
		if f.Status != 0 && f.Status != 200 {
			w.WriteHeader(f.Status)
			fmt.Fprint(w, `{"message": "API rate limit exceeded"}`)
			return
		}
		if r.URL.Path == "/repos/o/r/releases" {
			json.NewEncoder(w).Encode([]any{doc})
			return
		}
		json.NewEncoder(w).Encode(doc)
	case "/zip":
		f.Downloads++
		w.Write(f.Zip())
	case "/sums":
		sum := sha256.Sum256(f.Zip())
		if f.Corrupt {
			sum[0] ^= 0xff
		}
		fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), f.zipName())
	default:
		http.NotFound(w, r)
	}
}
