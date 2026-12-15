// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// dropper is a host like Megaphone's (B1-T46): /ep redirects to the CDN's
// /cdn/ep, which drops the connection partway through for its first drops
// answers, as the user's syncs saw ("unexpected EOF").
type dropper struct {
	*httptest.Server
	body     []byte
	cutAt    int  // bytes sent before a drop
	noRanges bool // ignore Range (send it all)
	mu       sync.Mutex
	drops    int      // answers still to drop
	ranges   []string // Range headers seen at the CDN
	agents   []string // User-Agents seen
	gets     int      // CDN answers started
}

func newDropper(t *testing.T, size, cutAt, drops int) *dropper {
	d := &dropper{body: make([]byte, size), cutAt: cutAt, drops: drops}
	for i := range d.body {
		d.body[i] = byte(i * 7)
	}
	d.Server = httptest.NewServer(http.HandlerFunc(d.serve))
	t.Cleanup(d.Close)
	saved := RetryWait
	RetryWait = func(int) time.Duration { return 0 }
	t.Cleanup(func() { RetryWait = saved })
	return d
}

func (d *dropper) serve(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	d.agents = append(d.agents, r.UserAgent())
	d.mu.Unlock()
	if r.URL.Path == "/ep.mp3" {
		http.Redirect(w, r, "/cdn/ep.mp3?key=signed", http.StatusFound)
		return
	}
	d.mu.Lock()
	d.gets++
	d.ranges = append(d.ranges, r.Header.Get("Range"))
	drop := d.drops > 0
	if drop {
		d.drops--
	}
	d.mu.Unlock()
	start := 0
	if rg := r.Header.Get("Range"); rg != "" && !d.noRanges {
		start, _ = strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
	}
	part := d.body[start:]
	conn, buf, err := w.(http.Hijacker).Hijack()
	if err != nil {
		panic(err)
	}
	defer conn.Close()
	status := "200 OK"
	head := fmt.Sprintf("Content-Length: %d\r\nAccept-Ranges: bytes\r\n", len(part))
	if start > 0 {
		status = "206 Partial Content"
		head += fmt.Sprintf("Content-Range: bytes %d-%d/%d\r\n", start, len(d.body)-1, len(d.body))
	}
	fmt.Fprintf(buf, "HTTP/1.1 %s\r\nContent-Type: audio/mpeg\r\n%sConnection: close\r\n\r\n", status, head)
	if drop {
		part = part[:min(d.cutAt, len(part))]
	}
	buf.Write(part)
	buf.Flush()
}

// B1-T46: a connection that drops partway is resumed from where it
// stopped, through the redirect, and the file is whole.
func TestDownloadResumesDroppedConnection(t *testing.T) {
	d := newDropper(t, 100_000, 30_000, 2)
	dst := filepath.Join(t.TempDir(), "ep.part")
	n, err := DownloadTo(context.Background(), nil, d.URL+"/ep.mp3", dst)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	if n != int64(len(d.body)) || !bytes.Equal(got, d.body) {
		t.Fatalf("n %d, file %d bytes, same %v", n, len(got), bytes.Equal(got, d.body))
	}
	if want := []string{"", "bytes=30000-", "bytes=60000-"}; fmt.Sprint(d.ranges) != fmt.Sprint(want) {
		t.Fatalf("ranges %q, want %q", d.ranges, want)
	}
	for _, ua := range d.agents {
		if !strings.HasPrefix(ua, "Quaver/") || !strings.Contains(ua, "(podcast client)") || strings.Contains(ua, "http") {
			t.Fatalf("User-Agent %q", ua)
		}
	}
}

// A host that ignores Range sends it all again: the download starts over,
// and the file is still whole.
func TestDownloadRestartsWithoutRanges(t *testing.T) {
	d := newDropper(t, 50_000, 20_000, 1)
	d.noRanges = true
	dst := filepath.Join(t.TempDir(), "ep.part")
	n, err := DownloadTo(context.Background(), nil, d.URL+"/ep.mp3", dst)
	got, _ := os.ReadFile(dst)
	if err != nil || n != int64(len(d.body)) || !bytes.Equal(got, d.body) {
		t.Fatalf("n %d err %v, file %d bytes", n, err, len(got))
	}
}

// A connection that keeps dropping with nothing sent fails after Retries
// resumes, as a cut (not "can't reach"), naming where the redirect led, and
// leaves no file.
func TestDownloadKeepsDropping(t *testing.T) {
	d := newDropper(t, 100_000, 0, 100)
	dst := filepath.Join(t.TempDir(), "ep.part")
	_, err := DownloadTo(context.Background(), nil, d.URL+"/ep.mp3", dst)
	var he *HostError
	if !errors.As(err, &he) || he.Kind() != KindCut || !strings.Contains(he.Final, "/cdn/ep.mp3") {
		t.Fatalf("%#v", err)
	}
	if d.gets != Retries+1 || !strings.Contains(err.Error(), fmt.Sprintf("tried %d times", Retries+1)) {
		t.Fatalf("%d answers: %v", d.gets, err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("left a file")
	}
}

// The kinds of host failure (B1-T46): each says what happened.
func TestHostErrorKinds(t *testing.T) {
	refused := httptest.NewServer(http.NotFoundHandler())
	addr := refused.URL
	refused.Close() // nothing listens there now
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer slow.Close()
	forbidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer forbidden.Close()
	for _, c := range []struct {
		name, url string
		hc        *http.Client
		kind      string
	}{
		{"refused", addr, nil, KindRefused},
		{"timeout", slow.URL, &http.Client{Timeout: 50 * time.Millisecond}, KindTimeout},
		{"403", forbidden.URL, nil, KindStatus},
		// no proxy: a proxy (the sandbox's) answers for any host
		{"dns", "http://quaver-no-such-host.invalid/x", &http.Client{Transport: &http.Transport{}}, KindDNS},
	} {
		_, err := Get(context.Background(), c.hc, c.url)
		var he *HostError
		if !errors.As(err, &he) || he.Kind() != c.kind {
			t.Errorf("%s: %v (%T)", c.name, err, err)
		}
	}
}

// B1-T46: a sync that wants an episode the agent is downloading just now
// waits for it and takes the cached file, rather than downloading it too
// (the user's sync and agent fetched the same episode at once, and
// Megaphone's CDN dropped both). One not cached at all is downloaded into
// the cache, once.
func TestCacheFetchWaitsForAgentsDownload(t *testing.T) {
	d := newDropper(t, 40_000, 0, 0)
	savedPoll := BusyPoll
	BusyPoll = 5 * time.Millisecond
	t.Cleanup(func() { BusyPoll = savedPoll })
	c := &Cache{Dir: t.TempDir()}
	feed := d.URL + "/feed"
	e := Episode{GUID: "g1", URL: d.URL + "/ep.mp3", Type: "audio/mpeg"}
	key := Key(feed, e.GUID)

	// the agent has the episode's lock: downloading it
	agent, err := c.lock(key, true)
	if err != nil {
		t.Fatal(err)
	}
	type got struct {
		path       string
		downloaded bool
		err        error
	}
	done := make(chan got, 1)
	go func() {
		p, rel, dl, err := c.Fetch(context.Background(), nil, feed, e)
		if err == nil {
			rel()
		}
		done <- got{p, dl, err}
	}()
	time.Sleep(50 * time.Millisecond)
	select {
	case g := <-done:
		t.Fatalf("didn't wait for the agent: %+v", g)
	default:
	}
	if _, err := c.download(context.Background(), nil, feed, e); err != nil { // the agent's download
		t.Fatal(err)
	}
	agent()
	g := <-done
	if g.err != nil || g.downloaded || d.gets != 1 {
		t.Fatalf("%+v, %d downloads", g, d.gets)
	}
	if b, _ := os.ReadFile(g.path); !bytes.Equal(b, d.body) {
		t.Fatal("not the episode")
	}

	// not cached, nobody downloading: downloaded into the cache once
	e2 := Episode{GUID: "g2", URL: d.URL + "/ep.mp3", Type: "audio/mpeg"}
	p, rel, dl, err := c.Fetch(context.Background(), nil, feed, e2)
	if err != nil || !dl || d.gets != 2 || !c.whole(Key(feed, "g2")) {
		t.Fatal(p, dl, err, d.gets)
	}
	rel()
	// a host failure comes back as one (the sync shows it), with no file
	d.mu.Lock()
	d.drops = 100
	d.mu.Unlock()
	e3 := Episode{GUID: "g3", URL: d.URL + "/ep.mp3", Type: "audio/mpeg"}
	var he *HostError
	if _, _, _, err := c.Fetch(context.Background(), nil, feed, e3); !errors.As(err, &he) || he.Kind() != KindCut || c.Has(Key(feed, "g3")) {
		t.Fatal(err)
	}
}

// Review of #93 (4): a resume that makes progress starts the retry budget
// again, so a long episode on a flaky link gets there.
func TestDownloadProgressResetsRetries(t *testing.T) {
	d := newDropper(t, 60_000, 10_000, 100) // every answer drops after 10 KB
	dst := filepath.Join(t.TempDir(), "ep.part")
	n, err := DownloadTo(context.Background(), nil, d.URL+"/ep.mp3", dst)
	got, _ := os.ReadFile(dst)
	if err != nil || n != 60_000 || !bytes.Equal(got, d.body) || d.gets != 6 {
		t.Fatalf("n %d err %v, %d answers", n, err, d.gets)
	}
}

// Review of #93 (1): a 206 to a plain GET, without a Content-Range, is the
// file (as a 200 is), not a hot loop of requests.
func TestDownload206ToPlainGet(t *testing.T) {
	quick(t)
	var hits int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		w.WriteHeader(http.StatusPartialContent)
		w.Write([]byte("abc"))
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "ep.part")
	n, err := DownloadTo(context.Background(), nil, srv.URL, dst)
	if b, _ := os.ReadFile(dst); err != nil || n != 3 || string(b) != "abc" || hits != 1 {
		t.Fatalf("n %d err %v, %d requests", n, err, hits)
	}
}

// adServer is a host that inserts ads (Megaphone, Art19, Acast): each
// version of the episode differs, with its own ETag and length. The first
// answer is version A, cut at 400 bytes; then the host has version B.
// honour: it answers If-Range as HTTP says (200 with B when it doesn't
// match); else it sends B's range anyway.
func adServer(t *testing.T, honour bool) (*httptest.Server, []byte, *[]string) {
	quick(t)
	a, b := bytes.Repeat([]byte("A"), 1000), bytes.Repeat([]byte("B"), 1500)
	var mu sync.Mutex
	var ifRange []string
	first := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		f := first
		first = false
		ifRange = append(ifRange, r.Header.Get("If-Range"))
		mu.Unlock()
		if f {
			conn, buf, _ := w.(http.Hijacker).Hijack()
			fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nETag: \"a\"\r\nContent-Length: %d\r\nAccept-Ranges: bytes\r\nConnection: close\r\n\r\n", len(a))
			buf.Write(a[:400])
			buf.Flush()
			conn.Close()
			return
		}
		w.Header().Set("ETag", `"b"`)
		if honour || r.Header.Get("Range") == "" {
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b)) // If-Range "a" isn't "b": all of B
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 400-%d/%d", len(b)-1, len(b)))
		w.Header().Set("Content-Length", fmt.Sprint(len(b)-400))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(b[400:])
	}))
	t.Cleanup(srv.Close)
	return srv, b, &ifRange
}

// Review of #93 (2): a resume never splices two versions of the episode
// (400 bytes of A and 1,100 of B, as Pam reproduced). It asks If-Range with
// the first answer's ETag; a host that changed the file sends it all again,
// and one that sends another version's range anyway is caught by its total.
func TestDownloadNeverSplicesVersions(t *testing.T) {
	for _, honour := range []bool{true, false} {
		srv, b, ifRange := adServer(t, honour)
		dst := filepath.Join(t.TempDir(), "ep.part")
		n, err := DownloadTo(context.Background(), nil, srv.URL, dst)
		got, _ := os.ReadFile(dst)
		if err != nil || n != int64(len(b)) || !bytes.Equal(got, b) {
			t.Fatalf("honour %v: n %d err %v, file %q…", honour, n, err, got[:min(len(got), 410)][395:])
		}
		if (*ifRange)[1] != `"a"` {
			t.Fatalf("If-Range %q", *ifRange)
		}
	}
}

// Review of #93 (3): a host that goes quiet without closing is a drop after
// IdleTimeout, resumed; one that stays quiet fails as a timeout, rather
// than hanging the sync.
func TestDownloadStalls(t *testing.T) {
	quick(t)
	saved := IdleTimeout
	IdleTimeout = 50 * time.Millisecond
	t.Cleanup(func() { IdleTimeout = saved })
	body := bytes.Repeat([]byte("x"), 1000)
	var mu sync.Mutex
	stalls := 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		stall := stalls > 0
		stalls--
		mu.Unlock()
		if stall {
			w.Header().Set("ETag", `"x"`)
			w.Header().Set("Content-Length", "1000")
			w.Write(body[:3])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.Header().Set("ETag", `"x"`)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "ep.part")
	if n, err := DownloadTo(context.Background(), nil, srv.URL, dst); err != nil || n != 1000 {
		t.Fatal(n, err)
	}
	mu.Lock()
	stalls = 1000
	mu.Unlock()
	t0 := time.Now()
	_, err := DownloadTo(context.Background(), nil, srv.URL, dst)
	var he *HostError
	if !errors.As(err, &he) || he.Kind() != KindTimeout || !errors.Is(err, ErrStalled) || time.Since(t0) > 5*time.Second {
		t.Fatalf("%v after %s", err, time.Since(t0))
	}
}

// Review of #93 (5): a file of unknown length (chunked) that drops after
// its last byte is whole when the resume's 416 says it's that long.
func TestDownload416AtEnd(t *testing.T) {
	quick(t)
	body := bytes.Repeat([]byte("z"), 500)
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		first := n == 1
		mu.Unlock()
		if first { // chunked, all of it, then the connection drops before the last chunk
			conn, buf, _ := w.(http.Hijacker).Hijack()
			fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nETag: \"z\"\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n%x\r\n%s\r\n", len(body), body)
			buf.Flush()
			conn.Close()
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(body)))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "ep.part")
	got, err := DownloadTo(context.Background(), nil, srv.URL, dst)
	if b, _ := os.ReadFile(dst); err != nil || got != 500 || !bytes.Equal(b, body) || n != 2 {
		t.Fatal(got, err, n)
	}
}

// Review of #93 (3): a sync waiting behind the agent's download stops
// waiting once that download's file stops growing for CacheWait.
func TestCacheFetchGivesUpOnStalledAgent(t *testing.T) {
	sp, sw := BusyPoll, CacheWait
	BusyPoll, CacheWait = 5*time.Millisecond, 60*time.Millisecond
	t.Cleanup(func() { BusyPoll, CacheWait = sp, sw })
	c := &Cache{Dir: t.TempDir()}
	e := Episode{GUID: "g", URL: "http://127.0.0.1:1/ep.mp3", Type: "audio/mpeg"}
	key := Key("feed", e.GUID)
	rel, err := c.lock(key, true) // the agent, stuck
	if err != nil {
		t.Fatal(err)
	}
	defer rel()
	os.WriteFile(c.File(key, e.Ext())+".part", []byte("abc"), 0o644)
	t0 := time.Now()
	if _, _, _, err := c.Fetch(context.Background(), nil, "feed", e); !errors.Is(err, ErrCacheStalled) || time.Since(t0) > 2*time.Second {
		t.Fatalf("%v after %s", err, time.Since(t0))
	}
}

// A 206 to a plain GET that starts past 0 isn't the file: it fails (after
// the retries), and nothing is kept.
func TestDownload206NotFromStart(t *testing.T) {
	quick(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes 400-499/500")
		w.WriteHeader(http.StatusPartialContent)
		w.Write(bytes.Repeat([]byte("q"), 100))
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "ep.part")
	if n, err := DownloadTo(context.Background(), nil, srv.URL, dst); err == nil || !strings.Contains(err.Error(), "not from its start") {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("left a file")
	}
}

// quick makes retries instant for a test.
func quick(t *testing.T) {
	saved := RetryWait
	RetryWait = func(int) time.Duration { return 0 }
	t.Cleanup(func() { RetryWait = saved })
}
