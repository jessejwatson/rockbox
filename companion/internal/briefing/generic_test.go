// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"quaver/internal/keychain"
)

// DB-T06: the url and command sections.

func texts(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Text)
	}
	return out
}

func TestJSONPaths(t *testing.T) {
	const doc = `{
  "current": {"temp": 21.50, "ok": true, "none": null, "tags": ["wet", "windy"], "odd.key": {"a b": "found"}},
  "items": [{"title": "One\n <x>", "n": 1}, {"title": "Two"}, {"n": 3}],
  "nested": [[1, 2], [3]],
  "leagues": [
    {"name": "A", "games": [{"h": "Cats", "s": 3}, {"h": "Dogs", "s": 0}], "news": [{"t": "Cup"}]},
    {"name": "B", "games": []},
    {"name": "C", "games": [{"h": "Emus", "s": 12345678901234567890}]}],
  "empty": [], "nil": null
}`
	f := func(s ...string) (out []FieldConfig) {
		for _, x := range s {
			label, path, ok := strings.Cut(x, "=")
			if !ok {
				label, path = "", x
			}
			out = append(out, FieldConfig{Label: label, Path: path})
		}
		return out
	}
	v, err := decodeJSON([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		fields []FieldConfig
		want   []string
		err    string
	}{
		{f("Temperature=current.temp"), []string{"Temperature: 21.50."}, ""},
		{f("$.current.ok", "current.tags"), []string{"true, wet, windy."}, ""},
		{f(`current["odd.key"]["a b"]`), []string{"found."}, ""},
		{f("items[].title", "Number=items[].n"), []string{"One <x>, Number: 1.", "Two.", "Number: 3."}, ""},
		{f("items[0].title"), []string{"One <x>."}, ""},
		{f("items[-1].n"), []string{"3."}, ""},
		{f("items[*].n"), []string{"1.", "3."}, ""},
		{f("nested[][]"), []string{"1.", "2.", "3."}, ""},
		{f("current.tags[]"), []string{"wet.", "windy."}, ""},
		// an outer list's field joins the items inside it
		{f("leagues[].name", "leagues[].games[].h", "leagues[].games[].s"),
			[]string{"A, Cats, 3.", "A, Dogs, 0.", "C, Emus, 12345678901234567890."}, ""},
		// two lists, and a value in none: each their own items
		{f("leagues[].news[].t", "current.temp", "items[].n"), []string{"Cup.", "21.50.", "1.", "3."}, ""},
		{f("empty[].x"), nil, ""},
		{f("nil[].x"), nil, ""},
		{f("current.nope"), nil, "nothing to say at current.nope (the JSON is an object with: current, empty, items"},
		{f("current.none"), nil, "nothing to say"},
		{f("current"), nil, "nothing to say"},
		{f("current[].x"), nil, "nothing to say"},
		{f("items[9].title"), nil, "nothing to say"},
		{f("a=current.temp", "a=current.ok"), nil, "two fields"},
		{nil, nil, "choose its fields"},
		{f("items[x]"), nil, "use [] for every element"},
		{f("items[0"), nil, "without its ]"},
		{f(`items["a]`), nil, "without its"},
		{f("a..b"), nil, "empty part"},
		{f("a."), nil, "empty part"},
		{f("a[]b"), nil, "needs a ."},
		{f(""), nil, "is empty"},
	} {
		items, _, err := pickItems(v, c.fields, 0)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%v: error %v, want %q", c.fields, err, c.err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(texts(items), c.want) {
			t.Errorf("%v: %q %v, want %q", c.fields, texts(items), err, c.want)
		}
	}
	// Fields' names: the label, the last key, or the path if that's taken
	items, missing, err := pickItems(v, f("Home=leagues[].games[].h", "leagues[].name", "leagues[].games[].name", "leagues[].games[].s"), 1)
	if err != nil || len(items) != 1 || !reflect.DeepEqual(items[0].Fields, map[string]string{"Home": "Cats", "name": "A", "s": "3"}) ||
		!reflect.DeepEqual(missing, []string{"leagues[].games[].name"}) {
		t.Errorf("%+v %v %v", items, missing, err)
	}
}

// secrets is the real store, over memory: Stored's env bypass is used.
func secrets(t *testing.T) *keychain.Auto {
	return &keychain.Auto{Keyring: &keychain.Memory{}, File: &keychain.File{Path: filepath.Join(t.TempDir(), "s")},
		Getenv: func(k string) string {
			if k == keychain.EnvPassword {
				return "the-music-password"
			}
			return ""
		}}
}

func day(t *testing.T) time.Time {
	loc, err := time.LoadLocation("Australia/Sydney")
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(2026, 12, 18, 0, 0, 0, 0, loc)
}

func fetch(t *testing.T, s Source, sc SectionConfig, env *Env) (Section, error) {
	t.Helper()
	if env == nil {
		env = &Env{}
	}
	env.Log = slog.New(slog.DiscardHandler)
	return s.Fetch(context.Background(), sc, env, day(t))
}

func TestURLHeaders(t *testing.T) {
	var elsewhere http.Header
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere = r.Header.Clone()
		w.Write([]byte(`{"v": 1}`))
	}))
	defer other.Close()
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, other.URL, http.StatusFound)
		case "/here":
			http.Redirect(w, r, "/", http.StatusFound)
		default:
			w.Write([]byte("\xef\xbb\xbf" + `{"v": 1}`))
		}
	}))
	defer srv.Close()
	store := secrets(t)
	env := &Env{Secrets: store}
	sc := SectionConfig{ID: "url", Kind: KindURL, URL: srv.URL + "/here?key=hunter2", Headers: []string{"x-api-key", "Authorization"},
		Fields: []FieldConfig{{Path: "v"}}}

	// No value here: said so, with nothing sent, above all not the music
	// server's password from the environment.
	_, err := fetch(t, URLSource{}, sc, env)
	if err == nil || !strings.Contains(err.Error(), "quaver briefing header url x-api-key") || got != nil {
		t.Fatalf("%v, sent %v", err, got)
	}
	for _, h := range sc.Headers {
		acc, _ := HeaderAccount(sc, h)
		store.Set(acc, keychain.Secret{Kind: keychain.KindPassword, Value: "tok:" + h})
	}
	sec, err := fetch(t, URLSource{}, sc, env)
	if err != nil || len(sec.Items) != 1 || got.Get("X-Api-Key") != "tok:x-api-key" || got.Get("Authorization") != "tok:Authorization" {
		t.Fatalf("%+v %v %v", sec, err, got)
	}
	// A redirect to another host doesn't take them along.
	sc.URL = srv.URL + "/away"
	if _, err := fetch(t, URLSource{}, sc, env); err != nil {
		t.Fatal(err)
	}
	if elsewhere.Get("X-Api-Key") != "" || elsewhere.Get("Authorization") != "" {
		t.Fatalf("the other host got %v", elsewhere)
	}
	// Nor does the section pointed at another host.
	elsewhere, sc.URL = nil, other.URL
	if _, err := fetch(t, URLSource{}, sc, env); err == nil || elsewhere != nil {
		t.Fatalf("%v, sent %v", err, elsewhere)
	}
}

func TestURLFeedAndFailures(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss":
			w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>Club</title>
<item><title>Training moved</title><link>http://x/1</link></item><item><title>Golf day</title></item><item><title>AGM?</title></item></channel></rss>`))
		case "/atom":
			w.Write([]byte(`<feed xmlns="http://www.w3.org/2005/Atom"><title>Blog</title><entry><title>Post</title><link href="http://x/2"/></entry></feed>`))
		case "/html":
			w.Write([]byte(`<html><body>Log in</body></html>`))
		case "/text":
			w.Write([]byte(`hello`))
		case "/500":
			w.WriteHeader(500)
		case "/big":
			b := []byte(strings.Repeat(" ", 1<<20))
			for range 9 {
				w.Write(b)
			}
		case "/slow":
			select {
			case <-stop:
			case <-r.Context().Done():
			}
		case "/stall":
			w.Write([]byte(`{"a":`))
			w.(http.Flusher).Flush()
			<-stop
		}
	}))
	defer srv.Close()
	defer close(stop)
	sc := SectionConfig{ID: "club", Kind: KindURL, URL: srv.URL + "/rss", Skip: []string{"golf"}}
	sec, err := fetch(t, URLSource{}, sc, nil)
	if err != nil || sec.Title != "Club" || !reflect.DeepEqual(texts(sec.Items), []string{"Training moved", "AGM?"}) ||
		sec.Items[0].URL != "http://x/1" || sec.Items[0].Fields["source"] != "Club" {
		t.Fatalf("%+v %v", sec, err)
	}
	sc.URL, sc.Title = srv.URL+"/atom", "Mine"
	if sec, err = fetch(t, URLSource{}, sc, nil); err != nil || sec.Title != "Mine" || len(sec.Items) != 1 {
		t.Fatalf("%+v %v", sec, err)
	}
	for path, want := range map[string]string{
		"/html": "not a feed", "/text": "neither JSON nor a feed", "/500": "HTTP 500", "/big": "more than 8 MB",
		"/slow": "didn't answer in 100ms", "/stall": "didn't answer in 100ms",
	} {
		sc := SectionConfig{ID: "u", Kind: KindURL, URL: srv.URL + path + "?key=hunter2", Fields: []FieldConfig{{Path: "a"}}}
		if strings.HasPrefix(path, "/s") {
			sc.Timeout = 100 * time.Millisecond
		}
		_, err := fetch(t, URLSource{}, sc, nil)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", path, err)
		}
	}
	// connection errors and bad addresses don't repeat the key either
	for _, u := range []string{"http://127.0.0.1:1/?key=hunter2", "ftp://x/?key=hunter2", "http://x/%zz?key=hunter2", ""} {
		_, err := fetch(t, URLSource{}, SectionConfig{ID: "u", Kind: KindURL, URL: u, Timeout: 2 * time.Second}, nil)
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: %v", u, err)
		}
	}
}

func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "my script.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCommand(t *testing.T) {
	t.Setenv("QUAVER_PASSWORD", "the-music-password")
	run := func(sc SectionConfig) (Section, error) {
		sc.ID, sc.Kind = "cmd", KindCommand
		return fetch(t, CommandSource{}, sc, nil)
	}
	// plain text, the arguments as they are, the environment
	p := script(t, `printf '\033[32mDisk 40%% full\033[0m\r\n\n'
echo "$1"
echo "$QUAVER_BRIEFING_DATE $QUAVER_BRIEFING_TIMEZONE $QUAVER_BRIEFING_SECTION [$QUAVER_PASSWORD]"
echo noise >&2`)
	sec, err := run(SectionConfig{Command: []string{p, "$(whoami); a  b"}})
	want := []string{"Disk 40% full.", "$(whoami); a b.", "2026-12-18 Australia/Sydney cmd []."}
	if err != nil || sec.Title != "From your computer" || !reflect.DeepEqual(texts(sec.Items), want) {
		t.Fatalf("%+v %v", sec, err)
	}
	// shell: only when asked for
	if sec, err = run(SectionConfig{Command: []string{"echo a | tr a b"}, Shell: true}); err != nil || texts(sec.Items)[0] != "b." {
		t.Fatalf("%+v %v", sec, err)
	}
	if _, err = run(SectionConfig{Command: []string{"echo a | tr a b"}}); err == nil || !strings.Contains(err.Error(), "isn't on this computer") {
		t.Fatal(err)
	}
	// nothing printed: nothing to say, no error
	if sec, err = run(SectionConfig{Command: []string{"true"}}); err != nil || len(sec.Items) != 0 {
		t.Fatalf("%+v %v", sec, err)
	}
	// max_items, and its default
	seq := []string{"seq", "100"}
	if sec, _ = run(SectionConfig{Command: seq}); len(sec.Items) != DefaultCommandItems {
		t.Fatal(len(sec.Items))
	}
	if sec, _ = run(SectionConfig{Command: seq, MaxItems: 3}); len(sec.Items) != 3 {
		t.Fatal(len(sec.Items))
	}
	// failures
	plain := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(plain, []byte("x"), 0o644)
	for _, c := range []struct {
		sc   SectionConfig
		want string
	}{
		{SectionConfig{}, "no command"},
		{SectionConfig{Command: []string{script(t, "echo fine; echo first >&2; echo no route >&2; exit 3")}}, "(exit status 3): no route"},
		{SectionConfig{Command: []string{plain}}, "chmod +x"},
		{SectionConfig{Command: []string{"/no/such"}}, "isn't on this computer"},
		{SectionConfig{Command: []string{"yes"}}, "more than 1 MB"},
	} {
		if _, err := run(c.sc); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.sc.Command, err, c.want)
		}
	}
}

// A timeout ends the command and what it started; a command that finished
// isn't held up by something it left running.
func TestCommandTimeout(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "mark")
	p := script(t, `(sleep 1; touch "$1") & wait`)
	start := time.Now()
	_, err := fetch(t, CommandSource{}, SectionConfig{ID: "c", Command: []string{p, mark}, Timeout: 200 * time.Millisecond}, nil)
	if err == nil || !strings.Contains(err.Error(), "didn't finish in 200ms") || time.Since(start) > 900*time.Millisecond {
		t.Fatalf("%v after %s", err, time.Since(start))
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("what the command started ran on")
	}
	start = time.Now()
	sec, err := fetch(t, CommandSource{}, SectionConfig{ID: "c", Command: []string{script(t, "echo done; sleep 5 &")}}, nil)
	if err != nil || len(sec.Items) != 1 || time.Since(start) > 4*time.Second {
		t.Fatalf("%+v %v after %s", sec, err, time.Since(start))
	}
}

func TestCommandJSON(t *testing.T) {
	d := day(t)
	title, items, err := parseOutput([]byte(` {"title": "Home server", "extra": 1, "items": [
 {"text": "Backup\n finished!", "time": "02:10", "fields": {"size_gb": 41.0, "ok": true, "none": null}},
 {"text": "Cert renews", "time": "2026-12-18T05:00:00Z"}, {"text": "Plain"}]}`), d)
	if err != nil || title != "Home server" || !reflect.DeepEqual(texts(items), []string{"Backup finished!", "Cert renews.", "Plain."}) ||
		!items[0].Time.Equal(d.Add(2*time.Hour+10*time.Minute)) || items[1].Time.Hour() != 16 || !items[2].Time.IsZero() ||
		!reflect.DeepEqual(items[0].Fields, map[string]string{"size_gb": "41.0", "ok": "true"}) {
		t.Fatalf("%q %+v %v", title, items, err)
	}
	if _, items, err = parseOutput([]byte(`{"items": []}`), d); err != nil || items != nil {
		t.Fatal(items, err)
	}
	for out, want := range map[string]string{
		`{"items": [`:                                "isn't JSON",
		`{"items": []} trailing`:                     "isn't JSON",
		`{"title": "x"}`:                             `no "items"`,
		`{"items": "x"}`:                             "isn't a list",
		`{"items": ["x"]}`:                           "item 1 isn't an object",
		`{"items": [{"text": "a"}, {"t": 1}]}`:       `item 2 has no "text"`,
		`{"items": [{"text": "a", "time": 5}]}`:      "isn't text",
		`{"items": [{"text": "a", "time": "noon"}]}`: `the time "noon"`,
		`{"items": [{"text": "a", "fields": []}]}`:   "aren't an object",
	} {
		if _, _, err := parseOutput([]byte(out), d); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", out, err, want)
		}
	}
}

// Both kinds feed the briefing, and a failing one is a warning.
func TestGatherGeneric(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"games": [{"home": "Sydney", "score": "3-1"}]}`))
	}))
	defer srv.Close()
	cfg := &Config{Timezone: "Australia/Sydney", Sections: []SectionConfig{
		{ID: "scores", Kind: KindURL, Enabled: true, Title: "Scores", URL: srv.URL,
			Fields: []FieldConfig{{Label: "Home", Path: "games[].home"}, {Label: "Score", Path: "games[].score"}}},
		{ID: "bad", Kind: KindCommand, Enabled: true, Command: []string{"false"}},
		{ID: "server", Kind: KindCommand, Enabled: true, Title: "Server", Command: []string{"printf", "All up\\nDisk fine"}},
	}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	f, s, err := Make(context.Background(), cfg, &Env{}, TemplateWriter{}, time.Now())
	if err != nil || len(f.Sections) != 2 || len(f.Warnings) != 1 || !strings.Contains(f.Warnings[0], "(bad)") {
		t.Fatalf("%+v %v", f, err)
	}
	var said string
	for _, sec := range s.Sections {
		said += sec.Text + "\n"
	}
	if !strings.Contains(said, "Home: Sydney, Score: 3-1.\n") || !strings.Contains(said, "All up. Disk fine.\n") {
		t.Fatal(said)
	}
	if !cfg.Sections[1].LocalOnly() || cfg.Sections[0].LocalOnly() {
		t.Fatal("LocalOnly")
	}
	cfg.Sections[0].Timeout = time.Hour
	if cfg.Validate() == nil {
		t.Fatal("an hour's timeout")
	}
}

// Summary mode: an article that arrives at once keeps its text (the item
// was stored over it; -race sees it too).
func TestFeedSummaryRace(t *testing.T) {
	body := "<html><body><article><p>" + strings.Repeat("The whole story. ", 40) + "</p></article></body></html>"
	env := &Env{HTTP: &http.Client{Transport: instant(body)}}
	feed := `<rss><channel><title>F</title>` + strings.Repeat(`<item><title>T</title><link>http://x/a</link><description>Short.</description></item>`, 50) + `</channel></rss>`
	for range 20 {
		sec, err := FeedSection(context.Background(), SectionConfig{ID: "u", Kind: KindURL, Mode: ModeSummary, MaxItems: 50}, env, []byte(feed))
		if err != nil {
			t.Fatal(err)
		}
		for i, it := range sec.Items {
			if !strings.Contains(it.Detail, "whole story") {
				t.Fatalf("item %d lost its article: %q", i, it.Detail)
			}
		}
	}
}

// instant answers every request with the same page, without a network.
type instant string

func (s instant) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(string(s)))}, nil
}
