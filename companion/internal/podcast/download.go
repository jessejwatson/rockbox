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
	"time"
)

// Retries is how many times a download whose connection dropped partway is
// resumed (B1-T46: CDNs such as Megaphone's drop long downloads now and
// then); RetryWait is the wait before the i-th (0-based) resume.
var (
	Retries   = 4
	RetryWait = func(i int) time.Duration { return time.Duration(1<<i) * 2 * time.Second }
)

// DownloadTo downloads u to dst (B1-T40). A failure on the host's side (an
// HTTP error, the connection, a body cut short) is a *HostError; dst is
// removed on any failure. B1-T46: a connection that drops partway is
// resumed from where it stopped (a Range request; from the start if the
// host doesn't do ranges), up to Retries times.
func DownloadTo(ctx context.Context, hc *http.Client, u, dst string) (int64, error) {
	f, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	n, err := download(ctx, hc, u, f)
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

// download writes u's body to f, resuming after a dropped connection.
func download(ctx context.Context, hc *http.Client, u string, f *os.File) (int64, error) {
	var n, total int64 = 0, -1 // bytes in f; the whole length, if known
	for try := 0; ; try++ {
		resp, err := getFrom(ctx, hc, u, n)
		if err != nil {
			var he *HostError
			if try < Retries && errors.As(err, &he) && he.Kind() == KindCut && ctx.Err() == nil {
				if err := wait(ctx, RetryWait(try)); err != nil {
					return 0, err
				}
				continue // dropped before the answer: ask again
			}
			if try > 0 {
				err = retried(err, try)
			}
			return 0, err
		}
		start, whole := resumeAt(resp, n)
		if start != n { // the host sent it all again, or a range we didn't ask for: start over
			if err := restart(f); err != nil {
				resp.Body.Close()
				return 0, err
			}
			n = 0
			if start < 0 {
				resp.Body.Close()
				continue // ask for all of it (n is 0 now); this isn't a failed try
			}
		}
		if whole >= 0 {
			total = whole
		}
		m, err := io.Copy(f, resp.Body)
		resp.Body.Close()
		n += m
		var pe *os.PathError
		switch {
		case err != nil && errors.As(err, &pe): // writing f: this computer's side
			return 0, err
		case err != nil && ctx.Err() != nil:
			return 0, ctx.Err()
		case err != nil:
			err = &HostError{URL: u, Final: finalURL(resp, u), Err: fmt.Errorf("%w (%v)", ErrCut, err)}
		case total >= 0 && n < total:
			err = &HostError{URL: u, Final: finalURL(resp, u), Err: fmt.Errorf("%w: at %d of %d bytes", ErrCut, n, total)}
		default:
			return n, nil
		}
		if try >= Retries {
			return 0, retried(err, try)
		}
		if err := wait(ctx, RetryWait(try)); err != nil {
			return 0, err
		}
	}
}

// getFrom gets u from byte from on (all of it for 0).
func getFrom(ctx context.Context, hc *http.Client, u string, from int64) (*http.Response, error) {
	if from == 0 {
		return Get(ctx, hc, u)
	}
	return get(ctx, hc, u, func(r *http.Request) { r.Header.Set("Range", fmt.Sprintf("bytes=%d-", from)) })
}

// resumeAt is where resp's body starts in the file, and the file's whole
// length (-1 if not known). A 206 that starts at want carries on; anything
// else is the whole file from 0.
func resumeAt(resp *http.Response, want int64) (start, whole int64) {
	if resp.StatusCode == http.StatusPartialContent {
		// Content-Range: bytes 100-199/200 (or /*)
		cr := strings.TrimPrefix(resp.Header.Get("Content-Range"), "bytes ")
		rng, size, _ := strings.Cut(cr, "/")
		first, _, _ := strings.Cut(rng, "-")
		s, err := strconv.ParseInt(first, 10, 64)
		if err == nil && s == want {
			whole = -1
			if t, err := strconv.ParseInt(size, 10, 64); err == nil {
				whole = t
			}
			return s, whole
		}
		// a range we didn't ask for: not safe to splice
		return -1, -1
	}
	return 0, resp.ContentLength
}

func restart(f *os.File) error {
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err := f.Seek(0, io.SeekStart)
	return err
}

// retried notes the tries in a HostError's message.
func retried(err error, tries int) error {
	var he *HostError
	if errors.As(err, &he) && he.Status == 0 {
		he.Err = fmt.Errorf("%w (tried %d times)", he.Err, tries+1)
	}
	return err
}

func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
