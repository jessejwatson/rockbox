// SPDX-License-Identifier: GPL-2.0-or-later
package subsonic_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"quaver/internal/subsonic"
)

// timedServer serves download/stream with a body sent in 10 chunks every
// gap (or one chunk then a stall), and answers ping after delay.
func timedServer(t *testing.T, gap time.Duration, stall bool, delay time.Duration) *subsonic.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "ping") {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"subsonic-response":{"status":"ok"}}`)
			return
		}
		w.Header().Set("Content-Type", "audio/octet-stream")
		for i := 0; i < 10; i++ {
			w.Write(make([]byte, 100))
			w.(http.Flusher).Flush()
			if stall {
				<-r.Context().Done()
				return
			}
			select {
			case <-time.After(gap):
			case <-r.Context().Done():
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	c := subsonic.New(srv.URL, "u")
	c.Password, c.Retries = "p", 0
	return c
}

// The user's "context deadline exceeded" (beta.66): a download that keeps
// sending data must not fail however long it takes, only one that stops.
func TestDownloadIdleTimeoutNotTotal(t *testing.T) {
	c := timedServer(t, 100*time.Millisecond, false, 0)
	c.APITimeout, c.IdleTimeout = 300*time.Millisecond, 300*time.Millisecond
	for _, open := range []func() (io.ReadCloser, error){
		func() (io.ReadCloser, error) { return c.Download(ctx, "1") },
		func() (io.ReadCloser, error) { return c.Stream(ctx, "1", "opus", 128) },
	} {
		rc, err := open()
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil || len(b) != 1000 {
			t.Fatalf("steady 1 s download with 300 ms idle timeout: %d bytes, %v", len(b), err)
		}
		if time.Since(start) < 800*time.Millisecond {
			t.Fatal("the test server sent too fast to prove anything")
		}
	}

	c = timedServer(t, 0, true, 0)
	c.IdleTimeout = 300 * time.Millisecond
	rc, err := c.Download(ctx, "1")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = io.ReadAll(rc)
	rc.Close()
	if !errors.Is(err, subsonic.ErrIdle) || time.Since(start) > 2*time.Second {
		t.Fatalf("stalled download: %v after %v", err, time.Since(start))
	}
}

// API calls keep a deadline.
func TestAPITimeout(t *testing.T) {
	c := timedServer(t, 0, false, 2*time.Second)
	c.APITimeout = 200 * time.Millisecond
	start := time.Now()
	if err := c.Ping(ctx); err == nil || time.Since(start) > time.Second {
		t.Fatalf("slow ping: %v after %v", err, time.Since(start))
	}
}
