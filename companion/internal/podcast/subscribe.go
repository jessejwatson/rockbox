// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"quaver/internal/config"
)

// Subscribe adds the show at feedURL to p (B1-T39), reading the feed first
// to check it and to get its title. Already subscribed: its title, false,
// and the feed isn't read. The caller saves the config.
func Subscribe(ctx context.Context, hc *http.Client, p *config.Podcasts, feedURL string) (title string, added bool, err error) {
	feedURL = strings.TrimSpace(feedURL)
	if !strings.HasPrefix(strings.ToLower(feedURL), "http://") && !strings.HasPrefix(strings.ToLower(feedURL), "https://") {
		return "", false, fmt.Errorf("%q isn't a feed address (http:// or https://)", feedURL)
	}
	if i := p.FindSubscription(feedURL); i >= 0 {
		return p.Subscriptions[i].Title, false, nil
	}
	f, err := Fetch(ctx, hc, feedURL)
	if err != nil {
		return "", false, fmt.Errorf("couldn't read the feed: %w", err)
	}
	title = f.Title
	if title == "" {
		title = feedURL
	}
	return title, p.Subscribe(title, feedURL), nil
}

// Import adds the shows in an OPML file's outlines to p and returns the
// ones it added (the others were subscribed already). The feeds aren't
// read. The caller saves the config.
func Import(p *config.Podcasts, shows []Show) []Show {
	var added []Show
	for _, s := range shows {
		title := s.Title
		if title == "" {
			title = s.FeedURL
		}
		if p.Subscribe(title, s.FeedURL) {
			added = append(added, s)
		}
	}
	return added
}
