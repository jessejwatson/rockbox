// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"syscall"
)

// HostError is a feed or episode host that failed: it answered with an
// error, or couldn't be reached. The problem is on the host's side, not
// Quaver's.
type HostError struct {
	URL string
	// Final is the address the failure happened at, when redirects led
	// elsewhere (B1-T46: episode links go through tracking redirects to a
	// CDN); "" when it's URL.
	Final  string
	Status int // the HTTP status, or 0 for a connection that failed
	Err    error
}

func (e *HostError) Error() string {
	h := e.Host()
	if f := e.FailedHost(); f != h {
		h += " (redirected to " + f + ")"
	}
	if e.Status != 0 {
		return fmt.Sprintf("%s returned HTTP %d", h, e.Status)
	}
	return fmt.Sprintf("%s: %v", h, e.Err)
}

func (e *HostError) Unwrap() error { return e.Err }

// Host is the host part of the URL.
func (e *HostError) Host() string { return hostOf(e.URL) }

// FailedHost is the host the failure happened at: Final's, or URL's.
func (e *HostError) FailedHost() string {
	if e.Final != "" {
		return hostOf(e.Final)
	}
	return e.Host()
}

func hostOf(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

// Kinds of HostError (B1-T46), so a message can say what happened rather
// than "can't reach" for everything without an HTTP status.
const (
	KindStatus  = "status"   // answered with an HTTP error
	KindNotFeed = "not-feed" // answered, but not with a feed
	KindTimeout = "timeout"  // didn't answer (or send) in time
	KindRefused = "refused"  // refused the connection
	KindDNS     = "dns"      // the name isn't known
	KindTLS     = "tls"      // its certificate isn't trusted, or no HTTPS
	KindCut     = "cut"      // the connection broke off partway
	KindConnect = "connect"  // any other connection failure
)

// Kind says what kind of failure it was.
func (e *HostError) Kind() string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var unk x509.UnknownAuthorityError
	var hn x509.HostnameError
	var inv x509.CertificateInvalidError
	var rec tls.RecordHeaderError
	var ne net.Error
	switch {
	case e.Status != 0:
		return KindStatus
	case errors.Is(e.Err, ErrNotFeed):
		return KindNotFeed
	case errors.As(e.Err, &dns):
		return KindDNS
	case errors.As(e.Err, &cert), errors.As(e.Err, &unk), errors.As(e.Err, &hn), errors.As(e.Err, &inv), errors.As(e.Err, &rec):
		return KindTLS
	case errors.Is(e.Err, syscall.ECONNREFUSED):
		return KindRefused
	case errors.Is(e.Err, ErrStalled), errors.Is(e.Err, context.DeadlineExceeded), errors.Is(e.Err, os.ErrDeadlineExceeded),
		errors.As(e.Err, &ne) && ne.Timeout():
		return KindTimeout
	case errors.Is(e.Err, ErrCut), errors.Is(e.Err, io.ErrUnexpectedEOF), errors.Is(e.Err, syscall.ECONNRESET),
		errors.Is(e.Err, syscall.EPIPE), errors.Is(e.Err, io.EOF):
		return KindCut
	}
	return KindConnect
}

// ErrStalled is a download that sent nothing for IdleTimeout (B1-T46): a
// connection gone quiet without closing.
var ErrStalled = errors.New("the host stopped sending")

// ErrCut is a download whose body ended before the length its host gave.
var ErrCut = errors.New("the download stopped partway")

// UserAgent is sent with every feed, artwork and episode request. B1-T46:
// a podcast client's, as podcast apps send (hosts and their CDNs filter
// on it); the sync package gives it the version.
var UserAgent = func() string { return "Quaver/dev (podcast client)" }

// Get fetches a URL, as a HostError when the host fails. The error says
// where the redirects led (Final).
func Get(ctx context.Context, hc *http.Client, u string) (*http.Response, error) {
	return get(ctx, hc, u, nil, nil)
}

// get is Get with mod changing the request, and keep accepting a status
// besides 2xx (the answer is returned, not a HostError).
func get(ctx context.Context, hc *http.Client, u string, mod func(*http.Request), keep func(status int) bool) (*http.Response, error) {
	if hc == nil {
		hc = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("bad URL %q: %w", u, err)
	}
	req.Header.Set("User-Agent", UserAgent())
	req.Header.Set("Accept", "*/*")
	if mod != nil {
		mod(req)
	}
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		he := &HostError{URL: u, Err: err}
		var ue *url.Error
		if errors.As(err, &ue) && ue.URL != u {
			he.Final = ue.URL
		}
		return nil, he
	}
	if resp.StatusCode/100 != 2 && (keep == nil || !keep(resp.StatusCode)) {
		resp.Body.Close()
		return nil, &HostError{URL: u, Final: finalURL(resp, u), Status: resp.StatusCode, Err: errors.New(resp.Status)}
	}
	return resp, nil
}

// finalURL is where resp came from, when redirects led away from u.
func finalURL(resp *http.Response, u string) string {
	if resp.Request != nil && resp.Request.URL != nil {
		if f := resp.Request.URL.String(); f != u {
			return f
		}
	}
	return ""
}
