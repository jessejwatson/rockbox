// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"quaver/internal/keychain"
)

// Limits of a url section (DB-T06).
const (
	DefaultURLTimeout = 15 * time.Second
	maxURLBody        = 8 << 20
)

// SecretStore is where the url sections' header values are.
type SecretStore interface {
	// Stored reads a secret; keychain.ErrNotFound when there's none.
	Stored(account string) (keychain.Secret, error)
	Set(account string, s keychain.Secret) error
	Delete(account string) error
}

func (e *Env) secrets() SecretStore {
	if e.Secrets == nil {
		return keychain.Default
	}
	return e.Secrets
}

// HeaderAccount is the keychain account of a url section's header value.
// It names the address's origin, so a token is only ever sent to the host
// it was given for: a section whose url changes host (edited, or merged
// from a card, DB-T8) needs its headers set again.
func HeaderAccount(sc SectionConfig, header string) (string, error) {
	u, err := parseURL(sc.URL)
	if err != nil {
		return "", err
	}
	return "briefing:" + sc.ID + ":" + http.CanonicalHeaderKey(header) + "@" + origin(u), nil
}

func origin(u *url.URL) string { return strings.ToLower(u.Scheme + "://" + u.Host) }

// parseURL checks a url section's address. Its errors don't repeat the
// address: it may have a key in it.
func parseURL(s string) (*url.URL, error) {
	if s == "" {
		return nil, errors.New("no url is set")
	}
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return nil, errors.New("the url isn't an http:// or https:// address")
	}
	return u, nil
}

// URLSource is the generic url source: a JSON document, the config's
// Fields picked from it (pickItems), or an RSS or Atom feed, used as News
// uses one. Which it is, is seen from the body.
//
// Fields (JSON): each value by its label, or by its last key without one.
// Fields (feed): News's.
type URLSource struct{}

// Fetch fetches the address.
func (URLSource) Fetch(ctx context.Context, sc SectionConfig, env *Env, covers time.Time) (Section, error) {
	sec := Section{ID: sc.ID, Kind: sc.Kind, Title: sc.TitleOr(), Instruction: sc.Instruction, RelevantOnly: sc.RelevantOnly}
	b, err := fetchURL(ctx, sc, env)
	if err != nil {
		return sec, err
	}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	if bytes.HasPrefix(b, []byte("<")) {
		return FeedSection(ctx, sc, env, b)
	}
	doc, err := decodeJSON(b)
	if err != nil {
		return sec, fmt.Errorf("the answer is neither JSON nor a feed: %w", err)
	}
	max := sc.MaxItems
	if max <= 0 {
		max = DefaultMaxItems
	}
	items, missing, err := pickItems(doc, sc.Fields, max)
	if err != nil {
		return sec, err
	}
	if len(missing) > 0 && len(items) > 0 && env.Log != nil {
		env.Log.Warn("briefing: some fields weren't in the JSON", "section", sc.ID, "paths", missing)
	}
	sec.Items = items
	return sec, nil
}

// fetchURL gets the section's address with its headers. Its errors name
// the host only, never the whole address or a header's value.
func fetchURL(ctx context.Context, sc SectionConfig, env *Env) ([]byte, error) {
	u, err := parseURL(sc.URL)
	if err != nil {
		return nil, err
	}
	timeout := sc.Timeout
	if timeout <= 0 {
		timeout = DefaultURLTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("the url can't be used")
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json, application/rss+xml, application/atom+xml, application/xml;q=0.9, */*;q=0.8")
	for _, h := range sc.Headers {
		acc, err := HeaderAccount(sc, h)
		if err != nil {
			return nil, err
		}
		s, err := env.secrets().Stored(acc)
		if errors.Is(err, keychain.ErrNotFound) {
			return nil, fmt.Errorf("the value of its header %s for %s isn't on this computer: quaver briefing header %s %s", h, u.Host, sc.ID, h)
		}
		if err != nil {
			return nil, fmt.Errorf("its header %s can't be read: %w", h, err)
		}
		req.Header.Set(h, s.Value)
	}

	var c http.Client
	if env.HTTP != nil {
		c = *env.HTTP
	}
	c.Timeout = 0 // ctx has the section's
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if origin(r.URL) != origin(u) { // net/http only holds back Authorization and cookies
			for _, h := range sc.Headers {
				r.Header.Del(h)
			}
		}
		return nil
	}
	fail := func(err error) error {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("%s didn't answer in %s", u.Host, timeout)
		}
		var ue *url.Error
		if errors.As(err, &ue) { // it prints the address
			err = ue.Err
		}
		return fmt.Errorf("%s: %w", u.Host, err)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("%s answered HTTP %s", u.Host, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxURLBody+1))
	if err != nil {
		return nil, fail(err)
	}
	if len(b) > maxURLBody {
		return nil, fmt.Errorf("%s sent more than %d MB", u.Host, maxURLBody>>20)
	}
	return b, nil
}

// CheckURL checks a url section's address and paths, for a new section;
// in briefing.yaml a mistake only leaves the section out (Fetch).
func (sc SectionConfig) CheckURL() error {
	if _, err := parseURL(sc.URL); err != nil {
		return err
	}
	if len(sc.Fields) == 0 {
		return nil // a feed
	}
	_, err := parseFields(sc.Fields)
	return err
}

// ForgetHeaders deletes a removed section's header values.
func ForgetHeaders(sc SectionConfig, store SecretStore) {
	for _, h := range sc.Headers {
		if acc, err := HeaderAccount(sc, h); err == nil {
			_ = store.Delete(acc)
		}
	}
}
