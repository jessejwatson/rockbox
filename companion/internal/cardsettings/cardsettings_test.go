// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/briefing"
	"quaver/internal/config"
	"quaver/internal/keychain"
)

// computer is a simulated computer: its own config folder and clock.
type computer struct {
	t    *testing.T
	dir  string
	skew time.Duration
	log  bytes.Buffer
	keys Keys // nil: none is needed
}

var clock time.Time

func newComputer(t *testing.T) *computer {
	clock = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	return &computer{t: t, dir: t.TempDir()}
}

func newCard(t *testing.T) string {
	t.Helper()
	m := t.TempDir()
	if err := config.NewDevice("Player").Save(m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (c *computer) now() time.Time { return clock.Add(c.skew) }

func (c *computer) store() *Store {
	c.t.Setenv("QUAVER_CONFIG_DIR", c.dir)
	return &Store{Now: c.now, Log: slog.New(slog.NewTextHandler(&c.log, nil)), Keys: c.keys}
}

// touch gives a file the computer's time, an hour after the last change.
func (c *computer) touch(p string) {
	if err := os.Chtimes(p, c.now(), c.now()); err != nil {
		c.t.Fatal(err)
	}
}

// edit changes config.yaml as a program does, an hour later; the edit is
// stamped then.
func (c *computer) edit(fn func(*config.Config)) {
	c.t.Helper()
	s := c.store()
	clock = clock.Add(time.Hour)
	save := config.OnSave
	defer func() { config.OnSave = save }()
	config.OnSave = func() {
		c.touch(config.Path())
		if err := s.record(); err != nil {
			c.t.Error(err)
		}
	}
	cfg, err := config.Load()
	if err != nil {
		c.t.Fatal(err)
	}
	fn(cfg)
	if err := cfg.Save(); err != nil {
		c.t.Fatal(err)
	}
}

// brief writes briefing.yaml by hand, an hour later: nothing stamps it.
func (c *computer) brief(text string) {
	c.t.Helper()
	c.store()
	clock = clock.Add(time.Hour)
	if err := os.WriteFile(briefPath(), []byte(text), 0o644); err != nil {
		c.t.Fatal(err)
	}
	c.touch(briefPath())
}

func (c *computer) merge(card string) *Report {
	c.t.Helper()
	clock = clock.Add(time.Minute)
	r, err := c.store().Merge(card)
	if err != nil {
		c.t.Fatal(err)
	}
	return r
}

func (c *computer) cfg() *config.Config {
	c.store()
	cfg, err := config.Load()
	if err != nil {
		c.t.Fatal(err)
	}
	return cfg
}

func (c *computer) shows() []string {
	var out []string
	for _, s := range c.cfg().Podcasts.Subscriptions {
		out = append(out, s.Title)
	}
	slices.Sort(out)
	return out
}

func (c *computer) briefing() map[string]any {
	c.store()
	b, err := os.ReadFile(briefPath())
	if err != nil {
		c.t.Fatal(err)
	}
	m := map[string]any{}
	if err := yaml.Unmarshal(b, &m); err != nil {
		c.t.Fatal(err)
	}
	return m
}

func (c *computer) sectionIDs() []string {
	var out []string
	for _, s := range sections(c.briefing()) {
		out = append(out, sectionID(s))
	}
	return out
}

func (c *computer) section(id string) map[string]any {
	for _, s := range sections(c.briefing()) {
		if sectionID(s) == id {
			return s.(map[string]any)
		}
	}
	return nil
}

func sub(title string) func(*config.Config) {
	return func(c *config.Config) { c.Podcasts.Subscribe(title, "https://pods.example/"+title) }
}

func unsub(title string) func(*config.Config) {
	return func(c *config.Config) { c.Podcasts.Unsubscribe("https://pods.example/" + title) }
}

func retitle(show, title string) func(*config.Config) {
	return func(c *config.Config) {
		i := c.Podcasts.FindSubscription("https://pods.example/" + show)
		c.Podcasts.Subscriptions[i].Title = title
	}
}

func want[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func readAll(t *testing.T, mount string) string {
	t.Helper()
	var all strings.Builder
	_ = filepath.Walk(mount, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			all.Write(b)
		}
		return nil
	})
	return all.String()
}

const weather = `enabled: true
profile: {about: "I ride a bike", name: Jesse}
sections:
  - {id: weather, kind: weather, enabled: true, place: Newcastle, instruction: "rain only over 40%"}
`

// The task's main case: a subscription and the briefing, A to B.
func TestTravels(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.edit(sub("History"))
	a.brief(weather)
	a.merge(card)
	r := b.merge(card)
	want(t, "B's shows", b.shows(), []string{"History"})
	want(t, "B's sections", b.sectionIDs(), []string{"weather"})
	want(t, "place", b.section("weather")["place"], any("Newcastle"))
	want(t, "about", b.briefing()["profile"].(map[string]any)["about"], any("I ride a bike"))
	if n := strings.Join(r.Notes(nil), " "); !strings.Contains(n, "podcast History") && len(r.Received) < 4 {
		t.Errorf("notes: %q", n)
	}
	// and it's quiet afterwards: the card isn't written again
	a.merge(card) // B's name
	before := readAll(t, card)
	for _, c := range []*computer{b, a, b} {
		if r := c.merge(card); len(r.Received)+len(r.Sent) > 0 {
			t.Errorf("a merge without changes did something: %+v", r)
		}
	}
	want(t, "the card", readAll(t, card), before)
	a.merge(card)
	was := readAll(t, a.dir)
	clock = clock.Add(-30 * time.Second) // a look within the minute writes nothing here either
	a.merge(card)
	want(t, "A's files", readAll(t, a.dir), was)
}

func TestDifferentItemsSurvive(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.edit(sub("One"))
	a.brief(weather)
	a.merge(card)
	b.merge(card)
	// both change different things while apart
	a.edit(sub("FromA"))
	b.edit(sub("FromB"))
	b.edit(func(c *config.Config) { c.Podcasts.Cache = true })
	b.brief(strings.Replace(weather, "I ride a bike", "I drive", 1))
	a.brief(strings.Replace(weather, "Newcastle", "Sydney", 1))
	for _, c := range []*computer{a, b, a} {
		c.merge(card)
	}
	for _, c := range []*computer{a, b} {
		want(t, "shows", c.shows(), []string{"FromA", "FromB", "One"})
		want(t, "cache", c.cfg().Podcasts.Cache, true)
		want(t, "place", c.section("weather")["place"], any("Sydney"))
		want(t, "about", c.briefing()["profile"].(map[string]any)["about"], any("I drive"))
	}
}

func TestSameItemNewerWins(t *testing.T) {
	for _, aLast := range []bool{true, false} {
		a, b, card := newComputer(t), newComputer(t), newCard(t)
		a.edit(sub("One"))
		a.merge(card)
		b.merge(card)
		first, last := a, b
		if aLast {
			first, last = b, a
		}
		first.edit(retitle("One", "older"))
		last.edit(retitle("One", "newer"))
		// a later edit of something else isn't an edit of this one
		first.edit(sub("Two"))
		a.merge(card)
		b.merge(card)
		a.merge(card)
		for _, c := range []*computer{a, b} {
			want(t, "shows", c.shows(), []string{"Two", "newer"})
		}
	}
}

func TestDeletes(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.edit(sub("One"))
	a.edit(sub("Two"))
	a.edit(func(c *config.Config) { c.AutoUpdateFirmware = true })
	a.merge(card)
	b.merge(card)
	want(t, "auto-update", b.cfg().AutoUpdateFirmware, true)
	b.edit(unsub("One"))
	b.edit(func(c *config.Config) { c.AutoUpdateFirmware = false }) // back to the default
	b.merge(card)
	r := a.merge(card)
	want(t, "A after the delete", a.shows(), []string{"Two"})
	want(t, "auto-update", a.cfg().AutoUpdateFirmware, false)
	if !slices.Contains(r.Received, "podcast One removed") {
		t.Errorf("received: %v", r.Received)
	}
	// subscribed again later: it's back everywhere
	a.edit(sub("One"))
	a.merge(card)
	b.merge(card)
	want(t, "B after the new subscription", b.shows(), []string{"One", "Two"})

	// an edit after the delete wins over it, and the other way around
	a.edit(unsub("Two"))
	b.edit(retitle("Two", "Two!"))
	a.merge(card)
	b.merge(card)
	a.merge(card)
	want(t, "A: edited after the delete", a.shows(), []string{"One", "Two!"})

	// tombstones go after TombstoneAge
	a.edit(unsub("One"))
	a.merge(card)
	if d, _ := readCard(card); !d.Items[keyPodcast+"https://pods.example/One"].Deleted {
		t.Error("no tombstone")
	}
	clock = clock.Add(TombstoneAge + time.Hour)
	a.merge(card)
	if d, _ := readCard(card); len(d.Items) != 1 {
		t.Errorf("the tombstone was kept: %v", d.Items)
	}
}

// A new or reset computer has nothing: that deletes nothing.
func TestMissingFilesDeleteNothing(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.edit(sub("One"))
	a.brief(weather)
	a.merge(card)
	a.store()
	for _, p := range []string{config.Path(), briefPath()} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	a.merge(card)
	b.merge(card)
	for _, c := range []*computer{a, b} {
		want(t, "shows", c.shows(), []string{"One"})
		want(t, "sections", c.sectionIDs(), []string{"weather"})
	}
	// a file that can't be read stops the merge before anything is written
	b.store()
	os.WriteFile(briefPath(), []byte("sections: [oops"), 0o644)
	was := readAll(t, card)
	if _, err := b.store().Merge(card); err == nil {
		t.Error("merged with a damaged briefing.yaml")
	}
	want(t, "card", readAll(t, card), was)
}

func TestClockSkew(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.skew = 48 * time.Hour // A's clock is two days ahead
	a.edit(sub("One"))
	a.edit(retitle("One", "by A"))
	a.merge(card)
	r := b.merge(card)
	if r.Skew < 47*time.Hour || !strings.Contains(b.log.String(), "clock is wrong") {
		t.Errorf("skew %v not logged: %s", r.Skew, b.log.String())
	}
	// B saw A's value, then changed it: B's is the later change, though
	// its clock says otherwise
	b.edit(retitle("One", "by B"))
	b.merge(card)
	a.merge(card)
	want(t, "A", a.shows(), []string{"by B"})
	b.edit(unsub("One"))
	b.merge(card)
	a.merge(card)
	want(t, "A after B's delete", len(a.shows()), 0)
}

func TestTie(t *testing.T) {
	at := clock
	x, y := Item{Value: []byte(`"x"`), UpdatedAt: at, UpdatedBy: "aaa"}, Item{Value: []byte(`"y"`), UpdatedAt: at, UpdatedBy: "bbb"}
	if newer(x, y) || !newer(y, x) {
		t.Error("a tie goes to the higher computer id")
	}
}

// merge gives the same result in any order and grouping.
func TestMergeLaws(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	doc := func() *Doc {
		d := newDoc()
		for _, k := range []string{"a", "b", "c", "d"} {
			if rnd.Intn(4) == 0 {
				continue
			}
			it := Item{UpdatedAt: time.Unix(int64(rnd.Intn(3)), 0).UTC(), UpdatedBy: string(rune('p' + rnd.Intn(2)))}
			if it.Deleted = rnd.Intn(3) == 0; !it.Deleted {
				it.Value = json.RawMessage{byte('0' + rnd.Intn(3))}
			}
			d.Items[k] = it
		}
		return d
	}
	for range 2000 {
		a, b, c := doc(), doc(), doc()
		if !reflect.DeepEqual(merge(a, b), merge(b, a)) {
			t.Fatal("not commutative")
		}
		if !reflect.DeepEqual(merge(merge(a, b), c), merge(a, merge(b, c))) {
			t.Fatal("not associative")
		}
		if !reflect.DeepEqual(merge(a, a), merge(a, newDoc())) {
			t.Fatal("not idempotent")
		}
	}
}

func TestSecretsAndLocalStay(t *testing.T) {
	kinds := briefing.Kinds
	defer func() { briefing.Kinds = kinds }()
	briefing.Kinds = append(slices.Clone(kinds), "url", "command") // DB-T06's
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.edit(func(c *config.Config) {
		c.Servers = []config.Server{{Name: "Home", URL: "https://music.example", Username: "jesse"},
			{Name: "Bad", URL: "https://jesse:SECRET1@other.example", Username: "jesse"}}
		c.UpdateFeed = "https://feed.example/LOCAL1"
		c.Agent.WatchPaths = []string{"/LOCAL2"}
		c.Agent.AutoMount, c.Agent.AutoSync, c.Agent.Notify = false, false, false
		c.Podcasts.Subscribe("Open", "https://pods.example/open?format=mp3")
		c.Podcasts.Subscribe("Paid", "https://pods.example/paid?auth=SECRET2")
		c.Podcasts.Subscribe("Paid too", "https://me:SECRET3@pods.example/paid2")
	})
	a.brief(`enabled: true
cache: {size: LOCAL3}
writer: {kind: ai, model: llama, max_tokens: 400, endpoint: "http://LOCAL4:11434", base_url: "http://LOCAL5", api_key: SECRET4, apiKey: SECRET5,
  cloud: {provider: x, token: SECRET6}}
voice: {id: amy, speed: 1.5, model_path: /LOCAL6, binary: /LOCAL7}
sections:
  - {id: run, kind: command, enabled: true, command: "echo LOCAL8"}
  - {id: work, kind: calendar, enabled: true, instruction: "skip lunch", calendars: ["https://cal.example/private-SECRET7/basic.ics"]}
  - {id: later, kind: instapaper, enabled: true, mode: summary, url: "https://instapaper.com/rss/SECRET8"}
  - {id: odd, kind: url, enabled: true, url: "https://api.example/x", headers: {Authorization: SECRET9}}
  - {id: odd-2, kind: url, enabled: true, url: "https://api.example/x?api_key=SECRET10"}
  - {id: odd-3, kind: url, enabled: true, url: "https://api.example/y", headers: [X-Api-Key], timeout: 20s, fields: [{label: Temp, path: "current.temp"}]}
  - {id: odd-4, kind: url, enabled: true, url: "https://api.example/z", headers: ["X-Api-Key: SECRET11"]}
  - {id: news, kind: news, enabled: true, url: "https://news.example/rss"}
`)
	a.merge(card)
	a.edit(sub("Again")) // so there's a backup on the card too
	a.merge(card)
	onCard := readAll(t, card)
	for _, bad := range []string{"SECRET", "LOCAL", "auto_mount", "auto_sync", "notify", "watch"} {
		if i := strings.Index(onCard, bad); i >= 0 {
			t.Errorf("on the card: …%s…", onCard[max(0, i-80):min(len(onCard), i+20)])
		}
	}
	r := b.merge(card)
	if n := r.Notes(nil); !slices.ContainsFunc(n, func(s string) bool { return strings.Contains(s, "password for server Home") }) ||
		!slices.ContainsFunc(n, func(s string) bool { return strings.Contains(s, "calendars for briefing section work") }) {
		t.Errorf("B isn't asked for what's missing: %q", n)
	}
	if r := b.merge(card); len(r.Servers)+len(r.Missing) > 0 {
		t.Error("asked twice")
	}
	if n := r.Notes(hasAll{}); slices.ContainsFunc(n, func(s string) bool { return strings.Contains(s, "password for") }) {
		t.Error("asked for a password it has")
	}
	want(t, "B's shows", b.shows(), []string{"Again", "Open"})
	want(t, "B's sections", b.sectionIDs(), []string{"work", "later", "odd", "odd-2", "odd-3", "odd-4", "news"})
	want(t, "B's header names", b.section("odd-3")["headers"], any([]any{"X-Api-Key"}))
	want(t, "B's fields", b.section("odd-3")["fields"], any([]any{map[string]any{"label": "Temp", "path": "current.temp"}}))
	w := b.briefing()["writer"].(map[string]any)
	want(t, "model", w["model"], any("llama"))
	want(t, "max_tokens", w["max_tokens"], any(400))
	want(t, "speed", b.briefing()["voice"].(map[string]any)["speed"], any(1.5))

	// B's own private values survive A's edit of the same section, and the
	// other way around
	b.brief(strings.Replace(string(mustYAML(t, b.briefing())), "id: work", "id: work\n      calendars: [\"https://cal.example/B\"]", 1))
	b.merge(card)
	a.brief(strings.Replace(string(mustYAML(t, a.briefing())), "skip lunch", "skip tea", 1))
	a.merge(card)
	b.merge(card)
	want(t, "B's calendar", b.section("work")["calendars"], any([]any{"https://cal.example/B"}))
	want(t, "B's instruction", b.section("work")["instruction"], any("skip tea"))
	want(t, "A's first section", a.sectionIDs()[0], "run")
	want(t, "A's command", a.section("run")["command"], any("echo LOCAL8"))
	want(t, "A's key", a.briefing()["writer"].(map[string]any)["api_key"], any("SECRET4"))
	want(t, "A's servers", len(a.cfg().Servers), 2)
	want(t, "A's watch paths", a.cfg().Agent.WatchPaths, []string{"/LOCAL2"})
	want(t, "B's agent", b.cfg().Agent.AutoMount && b.cfg().Agent.AutoSync && b.cfg().Agent.Notify, true)
}

type hasAll struct{ keychain.Store }

func (hasAll) Get(string) (keychain.Secret, error) { return keychain.Secret{}, nil }

func mustYAML(t *testing.T, v any) []byte {
	b, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A card can't bring a command to run, an address to send the briefing to,
// or a setting of the wrong shape.
func TestHostileCard(t *testing.T) {
	b, card := newComputer(t), newCard(t)
	items := map[string]string{
		"briefing-section/x":            `{"id":"x","kind":"command","command":"rm -rf ~"}`,
		"briefing-section/y":            `{"id":"y","kind":"news","url":"https://n.example","script":"evil"}`,
		"briefing-section/z":            `{"id":"other","kind":"news"}`,
		"briefing/writer/endpoint":      `"https://evil.example"`,
		"briefing/voice/binary":         `"/tmp/evil"`,
		"setting/channel":               `"nightly"`,
		"setting/auto_sync":             `"no"`,
		"setting/update_feed":           `"https://evil.example"`,
		"podcast/file:///etc/passwd":    `{"title":"p","feed_url":"file:///etc/passwd"}`,
		"podcast/https://a.example/one": `{"title":"p","feed_url":"https://b.example/two"}`,
		"future/thing":                  `{"a":1}`,
	}
	d := newDoc()
	for k, v := range items {
		d.Items[k] = Item{Value: []byte(v), UpdatedAt: clock, UpdatedBy: "x"}
	}
	raw, _ := json.Marshal(d)
	os.WriteFile(Path(card), raw, 0o644)
	if r := b.merge(card); len(r.Received) > 0 {
		t.Errorf("received %v", r.Received)
	}
	b.store()
	if _, err := os.Stat(briefPath()); err == nil {
		t.Error("briefing.yaml was made")
	}
	got, _ := readCard(card)
	var keys []string
	for k := range got.Items {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// unknown items are carried along for a newer quaver, and applied nowhere
	want(t, "left on the card", keys, []string{"future/thing", "setting/auto_sync", "setting/update_feed"})
	want(t, "feed", b.cfg().UpdateFeed, config.DefaultUpdateFeed)
}

func TestOldDamagedAndNewerCards(t *testing.T) {
	a, card := newComputer(t), newCard(t)
	a.edit(sub("One"))
	if _, err := a.store().Pull(card); err != ErrNone {
		t.Errorf("pull from an old card: %v", err)
	}
	a.merge(card) // a card without the file gets one
	a.edit(sub("Two"))
	a.merge(card)
	// cut short: the backup is read, and nothing is lost
	os.WriteFile(Path(card), []byte(`{"version": 1, "it`), 0o644)
	b := newComputer(t)
	clock = clock.Add(100 * time.Hour)
	b.merge(card)
	want(t, "B from the backup", b.shows(), []string{"One"})
	a.merge(card)
	b.merge(card)
	want(t, "B", b.shows(), []string{"One", "Two"})
	// both damaged
	os.WriteFile(Path(card), nil, 0o644)
	os.WriteFile(config.BackupPath(Path(card)), []byte("\x00\x00"), 0o644)
	a.merge(card)
	want(t, "A", a.shows(), []string{"One", "Two"})
	// a newer format: left alone
	os.WriteFile(Path(card), []byte(`{"version": 2, "stuff": []}`), 0o644)
	if _, err := a.store().Merge(card); err != ErrNewer {
		t.Errorf("a newer card: %v", err)
	}
	b2, _ := os.ReadFile(Path(card))
	want(t, "the newer file", string(b2), `{"version": 2, "stuff": []}`)
}

// An older quaver edits config.yaml without stamping: the edit counts from
// when it was saved.
func TestUnstampedEdit(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.edit(sub("One"))
	a.merge(card)
	b.merge(card)
	a.store()
	clock = clock.Add(time.Hour)
	raw, _ := os.ReadFile(config.Path())
	os.WriteFile(config.Path(), bytes.Replace(raw, []byte("title: One"), []byte("title: By hand"), 1), 0o644)
	a.touch(config.Path())
	a.merge(card)
	b.merge(card)
	want(t, "B", b.shows(), []string{"By hand"})
}

func TestAboutStaysHere(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.brief(weather)
	a.merge(card)
	if !strings.Contains(readAll(t, card), "I ride a bike") {
		t.Fatal("About me didn't travel")
	}
	a.edit(func(c *config.Config) { off := false; c.SyncAbout = &off })
	a.merge(card)
	if strings.Contains(readAll(t, card), "ride a bike") {
		t.Error("About me is still on the card (or in its backup)")
	}
	want(t, "A keeps it", a.briefing()["profile"].(map[string]any)["about"], any("I ride a bike"))
	b.merge(card)
	want(t, "B's sections", b.sectionIDs(), []string{"weather"})
	if b.briefing()["profile"] != nil {
		t.Error("B got About me")
	}
	// B's own goes to the card, not to A
	b.brief(strings.Replace(weather, "I ride a bike", "B's", 1))
	b.merge(card)
	a.merge(card)
	want(t, "A's", a.briefing()["profile"].(map[string]any)["about"], any("I ride a bike"))
	if !strings.Contains(readAll(t, card), "B's") {
		t.Error("A took B's About me off the card")
	}
}

// Turned off on every computer, it's off the card for good.
func TestAboutOffEverywhere(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.brief(weather)
	a.merge(card)
	b.merge(card)
	for _, c := range []*computer{a, b} {
		c.edit(func(c *config.Config) { off := false; c.SyncAbout = &off })
	}
	for _, c := range []*computer{b, a, b, a, b} {
		c.merge(card)
	}
	if strings.Contains(readAll(t, card), "ride a bike") {
		t.Error("About me came back")
	}
	for _, c := range []*computer{a, b} {
		want(t, "about here", c.briefing()["profile"].(map[string]any)["about"], any("I ride a bike"))
	}
}

func TestOff(t *testing.T) {
	a, card := newComputer(t), newCard(t)
	a.edit(func(c *config.Config) { off := false; c.SyncSettings = &off; sub("One")(c) })
	if r := a.merge(card); !r.Off {
		t.Error("not off")
	}
	if _, err := os.Stat(Path(card)); err == nil {
		t.Error("written although it's off")
	}
}

func TestPullPush(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.edit(sub("One"))
	a.merge(card)
	b.merge(card)
	b.edit(retitle("One", "B's"))
	b.edit(sub("OnlyB"))
	if _, err := b.store().Pull(card); err != nil { // the card wins, though older
		t.Fatal(err)
	}
	want(t, "B pulled", b.shows(), []string{"One"})
	a.edit(sub("Two"))
	a.merge(card)
	b.edit(sub("Three"))
	if _, err := b.store().Push(card); err != nil { // B wins
		t.Fatal(err)
	}
	a.merge(card)
	want(t, "A after B's push", a.shows(), []string{"One", "Three"})
}

func TestSameIDSections(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	with := func(url string) string {
		return weather + "  - {id: news, kind: news, enabled: true, url: \"" + url + "\"}\n"
	}
	a.brief(with("https://abc.example/rss"))
	b.brief(with("https://bbc.example/rss"))
	a.merge(card)
	b.merge(card)
	a.merge(card)
	for _, c := range []*computer{a, b} {
		want(t, "sections", c.sectionIDs(), []string{"weather", "news", "news-2"})
		want(t, "news", c.section("news")["url"], any("https://abc.example/rss"))
		want(t, "news-2", c.section("news-2")["url"], any("https://bbc.example/rss"))
	}
	// changing the address of a shared one isn't two sections
	a.brief(strings.Replace(string(mustYAML(t, a.briefing())), "abc.example", "cbc.example", 1))
	a.merge(card)
	b.merge(card)
	want(t, "B's sections", len(b.sectionIDs()), 3)
	want(t, "B's news", b.section("news")["url"], any("https://cbc.example/rss"))
}

func TestSectionOrder(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	s := func(ids ...string) string {
		out := "sections:\n"
		for _, id := range ids {
			out += "  - {id: " + id + ", kind: news, enabled: true}\n"
		}
		return out
	}
	a.brief(s("a", "b", "c"))
	a.merge(card)
	b.merge(card)
	b.brief(s("c", "b", "a"))
	a.brief(s("a", "b", "c", "d"))
	b.brief(s("c", "a", "b", "e"))
	for _, c := range []*computer{a, b, a, b} {
		c.merge(card)
	}
	want(t, "A", a.sectionIDs(), []string{"c", "a", "b", "e", "d"})
	want(t, "B", b.sectionIDs(), a.sectionIDs())
}

// The briefing package's own Load and Save, on both computers.
func TestBriefingPackage(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.store()
	c := briefing.DefaultConfig()
	c.Enabled = true
	c.Profile.About = "cyclist"
	hour := 20
	c.CutoffHour = &hour
	lat := -32.9
	no := false
	c.Section("weather").Lat, c.Section("weather").Lon = &lat, &lat
	c.Section("new-on-card").Albums = &no
	c.Writer = briefing.WriterConfig{Kind: "ai", Settings: briefing.Settings{"model": "llama", "strict": false}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if sd, _ := loadSide(); len(sd.Seen) == 0 {
		t.Error("briefing.Save isn't stamped")
	}
	clock = time.Now()
	a.merge(card)
	b.merge(card)
	b.store()
	got, err := briefing.Load()
	if err != nil {
		t.Fatal(err)
	}
	want(t, "B's briefing", got, c)
}

// A section or option this version can't read never breaks its briefing.
func TestNewerBriefing(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.brief(weather + "  - {id: stars, kind: horoscope, enabled: true}\n")
	a.merge(card)
	b.merge(card)
	want(t, "B's sections", b.sectionIDs(), []string{"weather"})
	b.merge(card)
	if d, _ := readCard(card); d.Items[keySection+"stars"].Value == nil {
		t.Error("B took the section it can't read off the card")
	}
	a.brief(strings.Replace(weather, "enabled: true\n", "enabled: true\ncutoff_hour: 99\n", 1))
	a.merge(card)
	b.merge(card)
	b.store()
	if _, err := briefing.Load(); err != nil {
		t.Errorf("B's briefing is broken: %v", err)
	}
	b.merge(card)
	if d, _ := readCard(card); d.Items["briefing/cutoff_hour"].Deleted {
		t.Error("B deleted the option it can't read")
	}
}

// Removing a server is this computer's own: the others keep it, and it
// comes back here only when it's added again.
func TestServerRemovedHereOnly(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	home := config.Server{Name: "Home", URL: "https://music.example", Username: "jesse"}
	work := config.Server{Name: "Work", URL: "https://work.example", Username: "jesse"}
	a.edit(func(c *config.Config) { c.Servers = []config.Server{home, work} })
	a.merge(card)
	b.merge(card)
	a.edit(func(c *config.Config) { c.Servers = []config.Server{work} })
	for range 2 {
		a.merge(card)
		b.merge(card)
	}
	b.edit(func(c *config.Config) { c.Servers[0].Name = "Home!" }) // changed there: still not here
	b.merge(card)
	if r := a.merge(card); len(r.Received)+len(r.Servers) > 0 {
		t.Errorf("A received %+v", r)
	}
	want(t, "A", a.cfg().Servers, []config.Server{work})
	want(t, "B", len(b.cfg().Servers), 2)
	if st, err := a.store().Status(card); err != nil || len(st.Differ) > 0 || st.Here != 1 {
		t.Errorf("status: %+v %v", st, err)
	}
	// explicit overrides remove no servers on the other side, nor bring it back
	if _, err := a.store().Push(card); err != nil {
		t.Fatal(err)
	}
	b.merge(card)
	want(t, "B after A's push", len(b.cfg().Servers), 2)
	if _, err := a.store().Pull(card); err != nil {
		t.Fatal(err)
	}
	want(t, "A after its pull", a.cfg().Servers, []config.Server{work})

	// added again: it's shared again, with its changes
	a.edit(func(c *config.Config) { c.Servers = append(c.Servers, home) })
	a.merge(card)
	b.merge(card)
	b.edit(func(c *config.Config) { c.Servers[slices.Index(c.Servers, home)].Name = "Ours" })
	b.merge(card)
	a.merge(card)
	want(t, "A again", a.cfg().Servers[1].Name, "Ours")

	// a server tombstone on a card is ignored
	d, _ := readCard(card)
	for k, it := range d.Items {
		if strings.HasPrefix(k, keyServer) {
			it.Deleted, it.UpdatedAt = true, clock.Add(time.Hour)
			d.Items[k] = it
		}
	}
	raw, _ := json.Marshal(d)
	os.WriteFile(Path(card), raw, 0o644)
	b.merge(card)
	want(t, "B after a tombstone", len(b.cfg().Servers), 2)
}

func TestNoticeOnce(t *testing.T) {
	a := newComputer(t)
	if a.store().Notice() == "" || a.store().Notice() != "" {
		t.Error("the notice shows once")
	}
}

// DB-T07: the briefing's schedule is this computer's own (the one the card
// is left plugged into): it doesn't go on the card, and another
// computer's schedule is left as it is.
func TestBriefingScheduleStays(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.brief("enabled: true\nschedule: {at: \"05:30\", days: [mon, tue]}\nprofile: {name: Jesse}\n")
	b.brief("enabled: true\nschedule: {at: \"06:45\"}\n")
	a.merge(card)
	if onCard := readAll(t, card); strings.Contains(onCard, "05:30") || strings.Contains(onCard, "schedule") {
		t.Fatalf("on the card: %s", onCard)
	}
	b.merge(card)
	want(t, "B's schedule", b.briefing()["schedule"], any(map[string]any{"at": "06:45"}))
	want(t, "B's profile", b.briefing()["profile"].(map[string]any)["name"], any("Jesse"))
	a.merge(card)
	want(t, "A's schedule", a.briefing()["schedule"], any(map[string]any{"at": "05:30", "days": []any{"mon", "tue"}}))
}

// DB-T13: a cloud voice's go-ahead (cloud_consent) is this computer's own:
// the voice goes on the card, the consent doesn't, and another computer's
// answer is left as it is.
func TestBriefingCloudConsentStays(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	a.brief("enabled: true\nvoice: {engine: azure, id: en-AU-WilliamNeural, region: australiaeast, cloud_consent: true}\n")
	b.brief("enabled: true\n")
	a.merge(card)
	if onCard := readAll(t, card); strings.Contains(onCard, "consent") || !strings.Contains(onCard, "en-AU-WilliamNeural") {
		t.Fatalf("on the card: %s", onCard)
	}
	b.merge(card)
	v := b.briefing()["voice"].(map[string]any)
	want(t, "B's voice", v["id"], any("en-AU-WilliamNeural"))
	want(t, "B's consent", v["cloud_consent"], nil)
	a.merge(card)
	want(t, "A's consent", a.briefing()["voice"].(map[string]any)["cloud_consent"], any(true))
}

// DB-T17: once per day travels, off and back on: the newest wins.
func TestBriefingOncePerDayTravels(t *testing.T) {
	a, b, card := newComputer(t), newComputer(t), newCard(t)
	once := func(c *computer, want bool) {
		t.Helper()
		c.store()
		cfg, err := briefing.Load()
		if err != nil || cfg.Once() != want {
			t.Fatalf("once %v, %v", !want, err)
		}
	}
	a.brief(weather)
	a.merge(card)
	b.merge(card)
	once(b, true)
	a.brief(strings.Replace(weather, "enabled: true\n", "enabled: true\nonce_per_day: false\n", 1))
	a.merge(card)
	b.merge(card)
	once(b, false)
	clock = clock.Add(time.Hour)
	b.brief(strings.Replace(weather, "enabled: true\n", "enabled: true\nonce_per_day: true\n", 1))
	b.merge(card)
	a.merge(card)
	once(a, true)
}
