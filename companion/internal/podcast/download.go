// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// B1-T46: CDNs such as Megaphone's drop long downloads now and then, or go
// quiet without closing. A download is resumed where it stopped:
//
//   - Retries tries in a row that make no progress fail it; a try that
//     makes progress resets that count. MaxTries bounds all of them.
//   - RetryWait is the wait before the i-th (0-based) try in a row.
//   - IdleTimeout without a byte is a drop (ErrStalled), resumed like one.
var (
	Retries     = 4
	MaxTries    = 30
	RetryWait   = func(i int) time.Duration { return time.Duration(1<<i) * 2 * time.Second }
	IdleTimeout = 60 * time.Second
)

// DownloadTo downloads u to dst (B1-T40). A failure on the host's side (an
// HTTP error, the connection, a body cut short) is a *HostError; dst is
// removed on any failure. B1-T46: a connection that drops partway is
// resumed from where it stopped, only into the same file: hosts that insert
// ads (Megaphone, Art19, Acast) can send another version of the episode at
// each request, and a resume must never splice two together.
func DownloadTo(ctx context.Context, hc *http.Client, u, dst string) (int64, error) {
	f, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	d := &dl{u: u, f: f, hc: hc, total: -1}
	n, err := d.run(ctx)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, err
	}
	return n, nil
}

// dl is one download into f.
type dl struct {
	u     string
	f     *os.File
	hc    *http.Client
	n     int64  // bytes in f
	total int64  // the file's whole length, -1 if not known
	ifr   string // the version f holds (strong ETag, else Last-Modified), for If-Range
}

func (d *dl) run(ctx context.Context) (int64, error) {
	var last error // the last failure
	for try, stuck := 0, 0; ; try++ {
		if try > 0 {
			if stuck > Retries || try >= MaxTries {
				return 0, retried(last, try)
			}
			if err := wait(ctx, RetryWait(max(stuck-1, 0))); err != nil {
				return 0, err
			}
		}
		before := d.n
		done, err := d.attempt(ctx)
		if done {
			return d.n, nil
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		var he *HostError
		var re *restartError
		switch {
		case !errors.As(err, &he): // writing f (this computer's side), or a bad URL
			return 0, err
		case errors.As(err, &re), he.Kind() == KindCut, he.Kind() == KindTimeout:
		default:
			return 0, retried(err, try) // the host's answer: no point asking again
		}
		last = err
		if d.n > before {
			stuck = 0 // progress: the budget starts again
		}
		stuck++
	}
}

// attempt asks for the rest of the file (all of it if f is empty) and
// writes what comes. done: f is whole.
func (d *dl) attempt(ctx context.Context) (done bool, err error) {
	actx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := newIdle(IdleTimeout, cancel)
	defer idle.stop()
	if d.n > 0 && d.ifr == "" && d.total < 0 {
		// nothing to tell this version of the file from another: start over
		if err := d.truncate(); err != nil {
			return false, err
		}
	}
	resume := d.n > 0
	resp, err := get(actx, d.hc, d.u, func(r *http.Request) {
		if resume {
			r.Header.Set("Range", fmt.Sprintf("bytes=%d-", d.n))
			if d.ifr != "" { // the host sends it all (200) if the file has changed
				r.Header.Set("If-Range", d.ifr)
			}
		}
	}, func(status int) bool { return resume && status == http.StatusRequestedRangeNotSatisfiable })
	if err != nil {
		return false, d.stalled(err, idle, nil)
	}
	defer resp.Body.Close()
	final := finalURL(resp, d.u)
	cut := func(format string, a ...any) error {
		return &HostError{URL: d.u, Final: final, Err: fmt.Errorf("%w"+format, append([]any{ErrCut}, a...)...)}
	}
	switch {
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		// nothing after byte n: whole, if the host says the file is n long
		if _, _, size, ok := contentRange(resp); ok && size == d.n && (d.total < 0 || d.total == d.n) {
			return true, nil
		}
		return false, d.restart(final, "it refused the rest (HTTP 416)")
	case resume && resp.StatusCode == http.StatusPartialContent:
		start, _, size, ok := contentRange(resp)
		switch {
		case !ok || start != d.n:
			return false, d.restart(final, "it sent another part than asked")
		case d.total >= 0 && size != d.total:
			return false, d.restart(final, "it sent another version of the file")
		case strongETag(resp) != "" && strings.HasPrefix(d.ifr, `"`) && strongETag(resp) != d.ifr:
			return false, d.restart(final, "it sent another version of the file")
		}
		if size >= 0 {
			d.total = size
		}
	default: // the whole file: a first answer, a 200 to a resume (the file changed, or no ranges), or a 206 to a plain GET
		if resume {
			if err := d.truncate(); err != nil {
				return false, err
			}
		}
		d.total = resp.ContentLength
		if resp.StatusCode == http.StatusPartialContent {
			// to a plain GET: the file, if it starts at 0 (or says nothing)
			start, _, size, ok := contentRange(resp)
			if ok && start != 0 {
				return false, d.restart(final, "it sent part of the file, not from its start")
			}
			if ok && size >= 0 {
				d.total = size
			}
		}
		d.ifr = strongETag(resp)
		if d.ifr == "" {
			d.ifr = resp.Header.Get("Last-Modified")
		}
	}
	m, err := io.Copy(d.f, idle.reader(resp.Body))
	d.n += m
	var pe *os.PathError
	switch {
	case err != nil && errors.As(err, &pe):
		return false, err
	case err != nil:
		return false, d.stalled(&HostError{URL: d.u, Final: final, Err: fmt.Errorf("%w (%v)", ErrCut, err)}, idle, err)
	case d.total >= 0 && d.n < d.total:
		return false, cut(": at %d of %d bytes", d.n, d.total)
	case d.total >= 0 && d.n > d.total:
		return false, d.restart(final, "it sent more than the file's length")
	}
	return true, nil
}

// stalled is err, as ErrStalled when the idle timer ended the attempt.
func (d *dl) stalled(err error, idle *idleTimer, cause error) error {
	if !idle.fired() {
		return err
	}
	var he *HostError
	final := ""
	if errors.As(err, &he) {
		final = he.Final
	}
	return &HostError{URL: d.u, Final: final, Err: fmt.Errorf("%w for %s", ErrStalled, IdleTimeout)}
}

// restart empties f, so the next try asks for the whole file again.
func (d *dl) restart(final, why string) error {
	if err := d.truncate(); err != nil {
		return err
	}
	return &HostError{URL: d.u, Final: final, Err: &restartError{why}}
}

func (d *dl) truncate() error {
	if err := d.f.Truncate(0); err != nil {
		return err
	}
	if _, err := d.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	d.n, d.total, d.ifr = 0, -1, ""
	return nil
}

type restartError struct{ why string }

func (e *restartError) Error() string { return "resuming failed: " + e.why + "; starting over" }

// contentRange reads Content-Range: "bytes 100-199/200", "bytes 100-199/*"
// (size -1) or "bytes */200" (start and end -1).
func contentRange(resp *http.Response) (start, end, size int64, ok bool) {
	cr, found := strings.CutPrefix(strings.TrimSpace(resp.Header.Get("Content-Range")), "bytes ")
	if !found {
		return 0, 0, 0, false
	}
	rng, sz, found := strings.Cut(cr, "/")
	if !found {
		return 0, 0, 0, false
	}
	size = -1
	if sz != "*" {
		v, err := strconv.ParseInt(sz, 10, 64)
		if err != nil || v < 0 {
			return 0, 0, 0, false
		}
		size = v
	}
	if rng == "*" {
		return -1, -1, size, size >= 0
	}
	a, b, found := strings.Cut(rng, "-")
	s, err1 := strconv.ParseInt(a, 10, 64)
	e, err2 := strconv.ParseInt(b, 10, 64)
	if !found || err1 != nil || err2 != nil || s < 0 || e < s || size >= 0 && e >= size {
		return 0, 0, 0, false
	}
	return s, e, size, true
}

// strongETag is the answer's ETag, if strong (a weak one can't be used
// with If-Range).
func strongETag(resp *http.Response) string {
	if t := strings.TrimSpace(resp.Header.Get("ETag")); strings.HasPrefix(t, `"`) {
		return t
	}
	return ""
}

// retried notes the tries in a HostError's message.
func retried(err error, tries int) error {
	var he *HostError
	if tries > 0 && errors.As(err, &he) && he.Status == 0 {
		he.Err = fmt.Errorf("%w (tried %d times)", he.Err, tries)
	}
	return err
}

func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// idleTimer cancels an attempt that gets nothing for d: no answer, or no
// byte of the body.
type idleTimer struct {
	d    time.Duration
	t    *time.Timer
	mu   sync.Mutex
	gone bool
}

func newIdle(d time.Duration, cancel func()) *idleTimer {
	it := &idleTimer{d: d}
	it.t = time.AfterFunc(d, func() {
		it.mu.Lock()
		it.gone = true
		it.mu.Unlock()
		cancel()
	})
	return it
}

func (it *idleTimer) stop() { it.t.Stop() }

func (it *idleTimer) fired() bool {
	it.mu.Lock()
	defer it.mu.Unlock()
	return it.gone
}

func (it *idleTimer) reader(r io.Reader) io.Reader { return idleReader{r, it} }

type idleReader struct {
	r  io.Reader
	it *idleTimer
}

func (r idleReader) Read(b []byte) (int, error) {
	n, err := r.r.Read(b)
	if n > 0 {
		r.it.t.Reset(r.it.d)
	}
	return n, err
}
