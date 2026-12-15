// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"quaver/internal/config"
	"quaver/internal/podcast"
)

// quaver podcast (B1-T39): the shows this computer subscribes to. Each
// sync brings their newest episodes to the cards that take them
// (device.yaml podcasts).

const podcastUsage = `Usage: quaver podcast COMMAND

  search TERMS        find shows in Apple's podcast directory (the search
                      terms are sent to Apple); lists each show's feed
  add FEED-URL        subscribe to a show by its RSS feed address
  import FILE.opml    subscribe to every show in an OPML file (the export
                      of most podcast apps)
  list                the shows you subscribe to
  remove NAME-OR-URL  unsubscribe; the next sync removes its episodes

Each card takes the newest 2 episodes of every show by default; change it
in the podcasts block of the card's .quaver/device.yaml.
`

// podcastSearcher and podcastHTTP are replaced by tests.
var (
	podcastSearcher podcast.Searcher = &podcast.ITunes{}
	podcastHTTP     *http.Client
)

func podcastCmd(w io.Writer, args []string) error {
	if len(args) == 0 {
		return errors.New(podcastUsage)
	}
	cmd, args := args[0], args[1:]
	ctx, stop := signalCtx()
	defer stop()
	switch cmd {
	case "search":
		return podcastSearch(ctx, w, strings.Join(args, " "))
	case "add", "subscribe":
		if len(args) != 1 {
			return errors.New("Usage: quaver podcast add FEED-URL")
		}
		return podcastAdd(ctx, w, args[0])
	case "import":
		if len(args) != 1 {
			return errors.New("Usage: quaver podcast import FILE.opml")
		}
		return podcastImport(w, args[0])
	case "list", "ls":
		return podcastList(w)
	case "remove", "rm", "unsubscribe":
		if len(args) == 0 {
			return errors.New("Usage: quaver podcast remove NAME-OR-URL")
		}
		return podcastRemove(w, strings.Join(args, " "))
	case "help", "-h", "--help":
		fmt.Fprint(w, podcastUsage)
		return nil
	}
	return fmt.Errorf("unknown podcast command %q\n\n%s", cmd, podcastUsage)
}

func podcastSearch(ctx context.Context, w io.Writer, terms string) error {
	if strings.TrimSpace(terms) == "" {
		return errors.New("Usage: quaver podcast search TERMS")
	}
	shows, err := podcastSearcher.Search(ctx, terms)
	if err != nil {
		return fmt.Errorf("the search failed: %w", err)
	}
	if len(shows) == 0 {
		fmt.Fprintf(w, "No shows found for %q.\n", terms)
		return nil
	}
	cfg, _ := config.Load()
	for i, s := range shows {
		mark := ""
		if cfg != nil && cfg.Podcasts.FindSubscription(s.FeedURL) >= 0 {
			mark = "  (subscribed)"
		}
		fmt.Fprintf(w, "%2d. %s", i+1, s.Title)
		if s.Author != "" {
			fmt.Fprintf(w, " — %s", s.Author)
		}
		fmt.Fprintf(w, "%s\n    %s\n", mark, s.FeedURL)
	}
	fmt.Fprintln(w, "\nSubscribe with: quaver podcast add FEED-URL   (searches go to Apple's podcast directory)")
	return nil
}

func podcastAdd(ctx context.Context, w io.Writer, feedURL string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	title, added, err := podcast.Subscribe(ctx, podcastHTTP, &cfg.Podcasts, feedURL)
	if err != nil {
		return err
	}
	if !added {
		fmt.Fprintf(w, "Already subscribed to %s.\n", title)
		return nil
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Fprintf(w, "Subscribed to %s. The next sync brings its newest episodes to your player.\n", title)
	return nil
}

func podcastImport(w io.Writer, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	shows, err := podcast.ParseOPML(f)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	added := podcast.Import(&cfg.Podcasts, shows)
	for _, s := range added {
		fmt.Fprintf(w, "  + %s\n", or(s.Title, s.FeedURL))
	}
	if len(added) > 0 {
		if err := cfg.Save(); err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "Subscribed to %d of the %d shows in %s (the others were already).\n", len(added), len(shows), file)
	return nil
}

func podcastList(w io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(cfg.Podcasts.Subscriptions) == 0 {
		fmt.Fprintln(w, "No podcasts yet. Find one with: quaver podcast search TERMS")
	}
	subs := slices.Clone(cfg.Podcasts.Subscriptions)
	slices.SortStableFunc(subs, func(a, b config.Subscription) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	for _, s := range subs {
		fmt.Fprintf(w, "%s\n    %s\n", or(s.Title, "(untitled)"), s.FeedURL)
	}
	fmt.Fprintf(w, "Cache on this computer (podcasts.cache): %s\n", onOff(cfg.Podcasts.Cache))
	return nil
}

func podcastRemove(w io.Writer, which string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	s, ok := cfg.Podcasts.Unsubscribe(which)
	if !ok {
		return fmt.Errorf("no subscription called or at %q (quaver podcast list)", which)
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Fprintf(w, "Unsubscribed from %s. The next sync removes its episodes from your player.\n", or(s.Title, s.FeedURL))
	return nil
}
