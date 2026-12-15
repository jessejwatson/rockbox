// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/podcast"
	"quaver/internal/subsonic"
)

// feedHost serves hand-written feeds by path, and a few bytes for any
// episode under /ep/.
func feedHost(t *testing.T, feeds map[string]string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/ep/") {
			w.Write([]byte("ID3 audio"))
			return
		}
		f, ok := feeds[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write([]byte(strings.ReplaceAll(f, "HOST", "http://"+r.Host)))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func rssItem(title, guid, enclosure string) string {
	s := "<item><title>" + title + "</title><guid>" + guid + "</guid><pubDate>Mon, 02 Jan 2026 10:00:00 GMT</pubDate>"
	if enclosure != "" {
		s += enclosure
	}
	return s + "</item>"
}

func audio(name string) string {
	return `<enclosure url="HOST/ep/` + name + `.mp3" type="audio/mpeg" length="9"/>`
}

// syncLogged syncs e with its log in log.
func (e *podEnv) syncLogged(log *lockedBuf) *Result {
	e.t.Helper()
	d := e.env.deps()
	d.Podcasts = e.deps()
	d.Log = slog.New(slog.NewTextHandler(log, nil))
	ctx := context.Background()
	s, err := Open(ctx, e.card, e.srv.Client(), d, false)
	if err != nil {
		e.t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(ctx); err != nil {
		e.t.Fatal(err)
	}
	r, err := s.Execute(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// B1-T49: a feed's parse warnings reach the log (each one) and the sync's
// result (one warning for the show), and the episodes read are synced.
func TestPodcastFeedWarnings(t *testing.T) {
	// three items with one guid (the host's show address), and the
	// document breaks off after them
	broken := `<?xml version="1.0"?><rss version="2.0"><channel><title>Broken Show</title>` +
		rssItem("One", "same", audio("1")) + rssItem("Two", "same", audio("2")) + rssItem("Three", "same", audio("3")) +
		`<item><title>Fo`
	fine := `<?xml version="1.0"?><rss version="2.0"><channel><title>Fine Show</title>` +
		rssItem("Only", "only", audio("only")) + `</channel></rss>`
	srv := feedHost(t, map[string]string{"/broken.xml": broken, "/fine.xml": fine})

	e := newPodEnv(t)
	e.subs = []config.Subscription{{Title: "Broken Show", FeedURL: srv.URL + "/broken.xml"}, {Title: "Fine Show", FeedURL: srv.URL + "/fine.xml"}}
	var log lockedBuf
	r := e.syncLogged(&log)

	if r.Episodes != 3 { // keep 2
		t.Fatalf("episodes %d, want 3 (2 from the broken feed, 1 from the fine one): %+v", r.Episodes, r)
	}
	var got []*Problem
	for _, w := range r.Warnings {
		if strings.Contains(w.Message, "feed") {
			got = append(got, w)
		}
	}
	if len(got) != 1 {
		t.Fatalf("want one warning for the broken show, got %d: %+v", len(got), r.Warnings)
	}
	w := got[0]
	if w.Cause != CauseFeed || !strings.Contains(w.Message, "Broken Show") || !strings.Contains(w.Message, "breaks off") ||
		!strings.Contains(w.Message, "guids") || w.Detail != srv.URL+"/broken.xml" {
		t.Fatalf("warning: %+v", w)
	}
	if strings.Contains(w.Message, "Fine Show") {
		t.Fatal("a fine feed warned", w.Message)
	}
	logs := log.String()
	if n := strings.Count(logs, "feed read with a problem"); n != 2 {
		t.Fatalf("want each of the feed's 2 warnings logged, got %d:\n%s", n, logs)
	}
	for _, want := range []string{"breaks off", "guids", `show="Broken Show"`} {
		if !strings.Contains(logs, want) {
			t.Fatalf("log lacks %q:\n%s", want, logs)
		}
	}

	// a second sync warns again, once
	r = e.syncLogged(&log)
	n := 0
	for _, w := range r.Warnings {
		if strings.Contains(w.Message, "Broken Show") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("second sync: %d warnings for the show: %+v", n, r.Warnings)
	}
}

// B1-T49: a feed with items but no audio says so, and why, not "didn't
// send a podcast feed".
func TestPodcastNoEpisodesMessage(t *testing.T) {
	head := `<?xml version="1.0"?><rss version="2.0"><channel><title>T</title>`
	img := `<enclosure url="HOST/cover.jpg" type="image/jpeg" length="9"/>`
	feeds := map[string]string{
		"/none.xml":   head + rssItem("A", "a", "") + rssItem("B", "b", "") + `</channel></rss>`,
		"/images.xml": head + rssItem("A", "a", img) + `</channel></rss>`,
		"/mixed.xml":  head + rssItem("A", "a", img) + rssItem("B", "b", "") + `</channel></rss>`,
	}
	srv := feedHost(t, feeds)
	cases := []struct{ feed, why string }{
		{"/none.xml", "(its items have no audio enclosures)"},
		{"/images.xml", "(its items' enclosures aren't audio, but image/jpeg)"},
		{"/mixed.xml", "(its items have no audio enclosures)"},
	}
	for _, c := range cases {
		_, err := podcast.Fetch(context.Background(), srv.Client(), srv.URL+c.feed)
		if err == nil {
			t.Fatal(c.feed, "parsed")
		}
		p := podcastProblem(err, "My Show")
		if want := "My Show's feed has no audio episodes " + c.why; p.Message != want {
			t.Errorf("%s: %q, want %q", c.feed, p.Message, want)
		}
		if p.Cause != CauseFeed || !strings.Contains(p.Next, "only episodes with audio") || !strings.Contains(p.Detail, c.feed) {
			t.Errorf("%s: %+v", c.feed, p)
		}
	}

	// through a sync: one warning, naming the show once
	e := newPodEnv(t)
	e.subs = []config.Subscription{{Title: "Pictures", FeedURL: srv.URL + "/images.xml"}}
	var log lockedBuf
	r := e.syncLogged(&log)
	if len(r.Warnings) != 1 {
		t.Fatalf("%+v", r.Warnings)
	}
	w := r.Warnings[0]
	if w.Message != "Pictures's feed has no audio episodes (its items' enclosures aren't audio, but image/jpeg)" ||
		strings.Contains(w.Message, "didn't send") || !strings.HasPrefix(w.Next, "The show is skipped") {
		t.Fatalf("%+v", w)
	}

	// a document that isn't a feed still says so
	_, err := podcast.Fetch(context.Background(), srv.Client(), srv.URL+"/nothing")
	if p := podcastProblem(err, "X"); strings.Contains(p.Message, "audio episodes") {
		t.Fatal(p.Message)
	}
	html := feedHost(t, map[string]string{"/page": "<html><body>hello</body></html>"})
	_, err = podcast.Fetch(context.Background(), html.Client(), html.URL+"/page")
	if p := podcastProblem(err, "X"); !strings.Contains(p.Message, "didn't send a podcast feed") {
		t.Fatal(p.Message)
	}
}

// B1-T49: names and paths are limited in UTF-8 bytes, as the player
// counts: a long title in a non-Latin script or with emoji is cut at a
// character, within 255 bytes a name and MAX_PATH a path.
func TestPathLimitsInBytes(t *testing.T) {
	const fatName, firmwarePath = 255, 259 // with the leading "/"; MAX_PATH 260 holds the NUL
	titles := map[string]string{
		"cjk":     strings.Repeat("日本語のポッドキャスト", 30),
		"emoji":   strings.Repeat("🎙️🎧😀", 60),
		"mixed":   strings.Repeat("Ep 🎙 第一回 ", 40),
		"accents": strings.Repeat("é", 300),
	}
	checkPath := func(what, p string) {
		t.Helper()
		if !utf8.ValidString(p) {
			t.Fatalf("%s: cut inside a character: %q", what, p)
		}
		if len("/"+withSuffix(p, "abcdefgh")) > firmwarePath {
			t.Fatalf("%s: %d bytes with a suffix: %q", what, len("/"+withSuffix(p, "abcdefgh")), p)
		}
		for _, part := range strings.Split(withSuffix(p, "abcdefgh"), "/") {
			if len(part) > fatName {
				t.Fatalf("%s: a name of %d bytes: %q", what, len(part), part)
			}
		}
	}
	for name, title := range titles {
		c := CleanPart(title)
		if len(c) > MaxPartBytes || !utf8.ValidString(c) || !strings.HasPrefix(title, c) {
			t.Fatalf("%s: CleanPart gave %d bytes: %q", name, len(c), c)
		}
		for _, show := range []string{"Show", CleanPart(title)} {
			e := podcast.Episode{Title: title, URL: "http://h/e.mp3", Type: "audio/mpeg", Published: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
			p := EpisodePath(show, e)
			checkPath(name+" episode", p)
			if !strings.HasPrefix(p, "Podcasts/"+show+"/2026-01-02 ") || !strings.HasSuffix(p, ".mp3") {
				t.Fatalf("%s: %q", name, p)
			}
		}
		s := subsonic.Song{ID: "song1", Title: title, Artist: title, AlbumArtist: title, Album: title, Year: 2020, Track: 1}
		checkPath(name+" song", SongPath(s, "flac"))
	}

	// plain ASCII is as before: 100 characters a name, 240 a path
	if c := CleanPart(strings.Repeat("a", 150)); len(c) != MaxPart {
		t.Fatal(len(c))
	}
	long := subsonic.Song{ID: "x", Title: strings.Repeat("C", 120), AlbumArtist: strings.Repeat("A", 120), Album: strings.Repeat("B", 120), Track: 1}
	if p := SongPath(long, "flac"); p != byRunes.songPath(long, "flac") || len(p) != MaxPath {
		t.Fatal(len(p), p)
	}
	if truncBytes("aé", 2) != "a" || truncBytes("é", 1) != "" || truncBytes("abc", 5) != "abc" {
		t.Fatal("truncBytes")
	}
}

// B1-T49: a song already on the card under a name the character limits
// gave keeps it (it isn't fetched again), while a new one gets the byte
// limits.
func TestSongKeepsPathFromCharacterLimits(t *testing.T) {
	title := strings.Repeat("日本語", 40) // 120 characters, 360 bytes
	s := subsonic.Song{ID: "s1", Title: title, Artist: "Artist", Album: "Album", Track: 1}
	oldP, newP := byRunes.songPath(s, "mp3"), SongPath(s, "mp3")
	if oldP == newP {
		t.Fatal("the limits gave the same path")
	}
	sess := &Session{State: &device.State{Songs: map[string]device.SongState{"s1": {Path: oldP}}}}
	wanted := map[string]*Item{"s1": {Song: s, Ext: "mp3"}, "s2": {Song: subsonic.Song{ID: "s2", Title: title + "2", Artist: "Artist", Album: "Album", Track: 2}, Ext: "mp3"}}
	sess.assignPaths(wanted)
	if wanted["s1"].Path != oldP {
		t.Fatalf("s1 moved: %q", wanted["s1"].Path)
	}
	if p := wanted["s2"].Path; len(p) > MaxPath || p != SongPath(wanted["s2"].Song, "mp3") {
		t.Fatalf("s2: %d bytes %q", len(p), p)
	}
	// a path from neither limits (the song changed) is replaced
	sess.State.Songs["s1"] = device.SongState{Path: "Music/Other/x.mp3"}
	sess.assignPaths(wanted)
	if wanted["s1"].Path != newP {
		t.Fatal(wanted["s1"].Path)
	}
}
