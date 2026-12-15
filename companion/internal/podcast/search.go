// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Searcher finds shows by name (B1-T39). The terms go to the directory's
// owner: Apple, for ITunes.
type Searcher interface {
	Search(ctx context.Context, terms string) ([]Show, error)
}

// ITunesURL is Apple's iTunes Search API (no key needed).
const ITunesURL = "https://itunes.apple.com/search"

// ITunes searches Apple's podcast directory.
type ITunes struct {
	BaseURL string // ITunesURL; a fake server in tests
	HTTP    *http.Client
	Limit   int // results, 25 by default
}

// Search returns the shows that have a feed, in Apple's order.
func (it *ITunes) Search(ctx context.Context, terms string) ([]Show, error) {
	terms = strings.TrimSpace(terms)
	if terms == "" {
		return nil, nil
	}
	base := it.BaseURL
	if base == "" {
		base = ITunesURL
	}
	limit := it.Limit
	if limit <= 0 {
		limit = 25
	}
	q := url.Values{"media": {"podcast"}, "entity": {"podcast"}, "term": {terms}, "limit": {fmt.Sprint(limit)}}
	resp, err := Get(ctx, it.HTTP, base+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var doc struct {
		Results []struct {
			CollectionName string `json:"collectionName"`
			ArtistName     string `json:"artistName"`
			FeedURL        string `json:"feedUrl"`
			ArtworkURL600  string `json:"artworkUrl600"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&doc); err != nil {
		return nil, &HostError{URL: base, Err: fmt.Errorf("unreadable answer: %w", err)}
	}
	var out []Show
	for _, r := range doc.Results {
		if strings.TrimSpace(r.FeedURL) == "" {
			continue // Apple-only shows have no public feed
		}
		out = append(out, Show{Title: clean(r.CollectionName), Author: clean(r.ArtistName),
			FeedURL: strings.TrimSpace(r.FeedURL), Artwork: r.ArtworkURL600})
	}
	return out, nil
}
