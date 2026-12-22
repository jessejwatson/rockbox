// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/kids"
	"quaver/internal/sounds"
	qsync "quaver/internal/sync"
)

// newKidsModel opens the Kids Mode screen, with a card that has some music
// and podcasts on it.
func newKidsModel(t *testing.T) (*Model, *fixture) {
	t.Helper()
	f := newFixture(t)
	os.MkdirAll(filepath.Join(f.card, "Podcasts/Story Time"), 0o755)
	st, _ := device.LoadState(f.card)
	st.Songs["w1"] = device.SongState{Path: "Music/Justine Clarke/I Like to Sing (2005)/1.mp3", Artist: "Justine Clarke", Album: "I Like to Sing"}
	st.Songs["w2"] = device.SongState{Path: "Music/The Wiggles/Wiggle Time (1993)/1.mp3", Artist: "The Wiggles", Album: "Wiggle Time"}
	if err := st.Save(f.card); err != nil {
		t.Fatal(err)
	}
	// a compilation: each song has an artist of its own
	for i := range f.srv.Songs[:2] {
		f.srv.Songs[i].Album, f.srv.Songs[i].AlbumID, f.srv.Songs[i].AlbumArtist = "Lullabies", "al-Lullabies", "Various Artists"
		f.srv.Songs[i].Artist = []string{"Anna", "Ben"}[i]
	}
	os.MkdirAll(filepath.Join(f.card, "Playlists"), 0o755)
	os.WriteFile(filepath.Join(f.card, "Playlists", "Car Trip.m3u8"), []byte("#EXTM3U\n"), 0o644)
	f.env.Cfg.Podcasts.Subscriptions = []config.Subscription{
		{Title: "Story Time", FeedURL: "https://a.example/feed"}, {Title: "Short & Curly", FeedURL: "https://b.example/feed"}}
	m := New(f.env)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 45})
	bpress(t, m, "m")
	if _, ok := m.top().(*kidsScreen); !ok {
		t.Fatalf("m opened %T", m.top())
	}
	return m, f
}

func loadKids(t *testing.T) *kids.Settings {
	t.Helper()
	s, err := kids.Load()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func kidsRow(t *testing.T, m *Model, label string) {
	t.Helper()
	s := m.top().(*kidsScreen)
	for i, r := range s.rows(m) {
		if r.label == label {
			s.cursor = i
			return
		}
	}
	t.Fatalf("no row %q", label)
}

func contains(t *testing.T, v string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(v, w) {
			t.Fatalf("no %q in:\n%s", w, v)
		}
	}
}

// Opening the screen sets nothing up: that would take the card's Kids Mode
// from the computer that has it.
func TestKidsOpenChangesNothing(t *testing.T) {
	m, _ := newKidsModel(t)
	contains(t, capture(t, m, "1-kids-new"), "No PIN: Kids Mode can't be turned on", "none allowed", "off: as loud as the player goes", "hasn't been used on the player yet")
	if kids.There() {
		t.Fatal("kids.yaml was made by looking")
	}
	bpress(t, m, "esc")
	contains(t, plain(m.View()), "Kids Mode: not set up")
}

// Albums and artists: the card's, then the library's, ticked and saved at once.
func TestKidsMusic(t *testing.T) {
	m, f := newKidsModel(t)
	kidsRow(t, m, "Albums")
	bpress(t, m, "enter")
	contains(t, plain(m.View()), "I Like to Sing  Justine Clarke", "Lullabies  Various Artists  (not on the card)")
	bpress(t, m, "space", "/")
	typeText(t, m, "lullabies")
	bpress(t, m, "enter", "space")
	s := loadKids(t)
	if !s.Allows(kids.Album, kids.AlbumName("Justine Clarke", "I Like to Sing")) ||
		!s.Allows(kids.Album, kids.AlbumName("Various Artists", "Lullabies")) || len(s.Allowed) != 2 {
		t.Fatalf("allowed: %+v", s.Allowed)
	}
	bpress(t, m, "/", "esc")
	contains(t, capture(t, m, "2-kids-albums"), "2 allowed of")
	bpress(t, m, "esc")
	contains(t, plain(m.View()), "2 allowed")
	// the sync gives the player the library album, and it's on the card then:
	// the same item, listed once
	if r := runSync(t, f); r != "" {
		t.Fatal(r)
	}
	if b, err := os.ReadFile(kids.CfgPath(f.card)); err != nil || !strings.Contains(string(b), "allow album Various Artists\tLullabies\n") {
		t.Fatalf("kids.cfg: %v\n%s", err, b)
	}
	bpress(t, m, "enter", "/")
	typeText(t, m, "lullabies")
	if sh := m.top().(*tickPicker).shown(); len(sh) != 1 || !sh[0].onCard {
		t.Fatalf("after the sync: %+v", sh)
	}
	// untick it
	bpress(t, m, "enter", "space")
	if s := loadKids(t); len(s.Allowed) != 1 {
		t.Fatalf("not removed: %+v", s.Allowed)
	}
}

func TestKidsPlaylistsAndShows(t *testing.T) {
	m, _ := newKidsModel(t)
	kidsRow(t, m, "Playlists")
	bpress(t, m, "enter", "space", "esc")
	kidsRow(t, m, "Shows")
	bpress(t, m, "enter")
	v := capture(t, m, "3-kids-shows")
	contains(t, v, "[ ] Story Time", "[ ] Short & Curly  (not on the card)")
	if strings.Count(v, "Story Time") != 1 {
		t.Fatalf("a show on the card and subscribed to is listed twice:\n%s", v)
	}
	bpress(t, m, "space", "down", "space")
	s := loadKids(t)
	for _, it := range []kids.Item{{Kind: kids.Playlist, Name: "/Playlists/Car Trip.m3u8"}, {Kind: kids.Podcast, Name: "Story Time"}, {Kind: kids.Podcast, Name: "Short & Curly"}} {
		if !s.Allows(it.Kind, it.Name) {
			t.Errorf("%s isn't allowed: %+v", it.Name, s.Allowed)
		}
	}
}

// The library can't be read: what's on the card still can be ticked.
func TestKidsServerDown(t *testing.T) {
	m, f := newKidsModel(t)
	f.srv.Close()
	kidsRow(t, m, "Artists")
	bpress(t, m, "enter")
	contains(t, plain(m.View()), "Couldn't read all of the library", "[ ] The Wiggles")
	bpress(t, m, "space")
	if s := loadKids(t); len(s.Allowed) != 1 {
		t.Fatalf("%+v", s.Allowed)
	}
}

func TestKidsPIN(t *testing.T) {
	m, _ := newKidsModel(t)
	kidsRow(t, m, "Set PIN")
	set := func(a, b string) string {
		bpress(t, m, "enter")
		typeText(t, m, a)
		bpress(t, m, "enter")
		typeText(t, m, b)
		if v := capture(t, m, "4-kids-pin"); strings.Contains(v, b) {
			t.Fatalf("the PIN is shown:\n%s", v)
		}
		bpress(t, m, "enter")
		return plain(m.View())
	}
	contains(t, set("1234", "1235"), "aren't the same")
	if kids.There() {
		t.Fatal("a mismatch saved something")
	}
	bpress(t, m, "esc")
	contains(t, set("1234", "1234"), "PIN set", "Change PIN")
	if p := loadKids(t).PIN; !p.Matches("1234") {
		t.Fatal("another PIN was set")
	}
	contains(t, set("9876", "9876"), "PIN set")
	if p := loadKids(t).PIN; !p.Matches("9876") || p.Matches("1234") {
		t.Fatal("the PIN wasn't changed")
	}
	// too short is said before it's asked for again
	bpress(t, m, "enter")
	typeText(t, m, "12")
	bpress(t, m, "enter")
	contains(t, plain(m.View()), "a PIN is 4 digits", "New PIN")
}

func TestKidsLimits(t *testing.T) {
	m, _ := newKidsModel(t)
	vol := func() string {
		if v := loadKids(t).VolumeMax; v != nil {
			return fmt.Sprint(*v)
		}
		return "off"
	}
	typed := func(v string) string {
		bpress(t, m, "enter")
		if p, ok := m.top().(*textPrompt); ok {
			p.input.SetValue(v)
		} else {
			t.Fatalf("enter opened %T", m.top())
		}
		bpress(t, m, "enter")
		return plain(m.View())
	}
	kidsRow(t, m, "Loudest volume")
	bpress(t, m, "space")
	if vol() != "-20" {
		t.Fatal(vol())
	}
	contains(t, plain(m.View()), "stops at 72% of the player's volume range (-20 dB)")
	bpress(t, m, "left", "space", "space") // off and on again keeps it
	if vol() != "-22" {
		t.Fatal(vol())
	}
	contains(t, typed("99"), "isn't between")
	bpress(t, m, "esc")
	typed("-2")
	bpress(t, m, "right") // the loudest there is: no cap
	if vol() != "off" {
		t.Fatal(vol())
	}
	bpress(t, m, "right", "left")
	if vol() != "-2" {
		t.Fatal(vol())
	}

	kidsRow(t, m, "Listening a day")
	bpress(t, m, "space", "right")
	if n := loadKids(t).DailyMinutes; n != 75 {
		t.Fatal(n)
	}
	contains(t, plain(m.View()), "1 h 15 min")
	contains(t, typed("2000"), "isn't between")
	bpress(t, m, "esc")
	contains(t, typed("soon"), "isn't minutes")
	bpress(t, m, "esc")
	typed("10")
	bpress(t, m, "left")
	if n := loadKids(t).DailyMinutes; n != 0 {
		t.Fatal(n)
	}

	kidsRow(t, m, "Bedtime")
	bpress(t, m, "space")
	contains(t, plain(m.View()), "nothing plays from 19:30 to 06:30")
	kidsRow(t, m, "  from")
	bpress(t, m, "left", "left")
	contains(t, typed("25:00 06:30"), "isn't a time of day")
	bpress(t, m, "esc")
	contains(t, typed("19:00 19:00"), "same time")
	bpress(t, m, "esc")
	if b := loadKids(t).Bedtime; b.From != "19:00" || b.To != "06:30" {
		t.Fatal(b)
	}
	typed("23:45 00:00") // ← and → go around midnight, and over the other end
	bpress(t, m, "right")
	if b := loadKids(t).Bedtime; b.From != "00:15" {
		t.Fatal(b)
	}
	capture(t, m, "5-kids-limits")
	kidsRow(t, m, "Bedtime")
	bpress(t, m, "space")
	if loadKids(t).Bedtime != nil {
		t.Fatal("bedtime is still on")
	}
}

// A change made meanwhile (a sync, quaver kids) isn't undone by one here.
func TestKidsKeepsOtherChanges(t *testing.T) {
	m, _ := newKidsModel(t)
	if err := kids.Update(func(s *kids.Settings) error { s.DailyMinutes = 45; return s.Allow(kids.Artist, "The Wiggles") }); err != nil {
		t.Fatal(err)
	}
	kidsRow(t, m, "Loudest volume")
	bpress(t, m, "space")
	if s := loadKids(t); s.DailyMinutes != 45 || len(s.Allowed) != 1 || s.VolumeMax == nil {
		t.Fatalf("%+v", s)
	}
	contains(t, plain(m.View()), "45 min", "1 allowed")
}

func TestKidsStatus(t *testing.T) {
	m, f := newKidsModel(t)
	today := time.Now()
	f.env.Now = func() time.Time { return today }
	state := func(day time.Time) {
		os.MkdirAll(filepath.Join(f.card, ".quaver"), 0o755)
		os.WriteFile(kids.StatePath(f.card), []byte(fmt.Sprintf("quaver-kids-state 1\non 1\nvolume_limit 0\ndate %s\nused 2130\nextra 15\nbedtime_ok -\ntries 0\n", day.Format("2006-01-02"))), 0o644)
	}
	state(today)
	if err := kids.Update(func(s *kids.Settings) error {
		v := -20
		s.DailyMinutes, s.VolumeMax, s.Bedtime = 60, &v, &kids.Bedtime{From: "19:30", To: "06:30"}
		s.Allow(kids.Playlist, "/Playlists/Car Trip.m3u8")
		s.Allow(kids.Album, kids.AlbumName("Justine Clarke", "I Like to Sing"))
		s.Allow(kids.Podcast, "Story Time")
		return s.SetPIN("2468")
	}); err != nil {
		t.Fatal(err)
	}
	bpress(t, m, "r")
	contains(t, capture(t, m, "6-kids-status"), "Test H2: Kids Mode is on · 35 min used today of 1 h (and 15 min added with the PIN)", "by the next sync")
	state(today.AddDate(0, 0, -1)) // yesterday's time isn't today's
	bpress(t, m, "r")
	contains(t, plain(m.View()), "0 min used today of 1 h")
	if strings.Contains(plain(m.View()), "added with the PIN") {
		t.Fatal("yesterday's extra minutes count today")
	}
	// what another computer changed shows once the cards were merged, without r
	if err := kids.Update(func(s *kids.Settings) error { s.DailyMinutes = 45; return nil }); err != nil {
		t.Fatal(err)
	}
	m.Update(mergeCards(f.env))
	contains(t, plain(m.View()), "of 45 min")
	// an item added on the player arrives at the sync; until then it's said
	os.WriteFile(kids.EditsPath(f.card), []byte(fmt.Sprintf("%d + allow artist The Wiggles\n", today.Unix())), 0o644)
	m.Update(mergeCards(f.env))
	contains(t, plain(m.View()), "Artists            none allowed", "changes to what's allowed, not synced yet")
	if r := runSync(t, f); r != "" {
		t.Fatal(r)
	}
	bpress(t, m, "r")
	contains(t, plain(m.View()), "Artists            1 allowed")
	if strings.Contains(plain(m.View()), "not synced yet") {
		t.Fatal("the player's changes are still said to wait")
	}
}

// A kids.yaml that can't be read is said, and not written over.
func TestKidsDamagedFile(t *testing.T) {
	m, _ := newKidsModel(t)
	os.WriteFile(kids.Path(), []byte("daily_minutes: [\n"), 0o600)
	bpress(t, m, "r")
	contains(t, plain(m.View()), "kids.yaml", "Nothing can be changed here")
	kidsRow(t, m, "Listening a day")
	bpress(t, m, "space")
	if b, _ := os.ReadFile(kids.Path()); string(b) != "daily_minutes: [\n" {
		t.Fatalf("written over: %s", b)
	}
}

// runSync syncs the fixture's card; "" if it went well.
func runSync(t *testing.T, f *fixture) string {
	t.Helper()
	s, err := qsync.Open(context.Background(), f.card, f.srv.Client(), f.env.Deps, false)
	if err != nil {
		return err.Error()
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		return err.Error()
	}
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	if err != nil {
		return err.Error()
	}
	return ""
}

// SFS-T04: the sounds on the card and those this computer has, one by one
// or all at once.
func TestKidsSounds(t *testing.T) {
	t.Setenv("QUAVER_CACHE_DIR", t.TempDir())
	m, f := newKidsModel(t)
	os.MkdirAll(filepath.Join(f.card, "Sounds"), 0o755)
	for _, n := range []string{"01 Brown noise.flac", "50 Rain.mp3", "credits.txt"} {
		os.WriteFile(filepath.Join(f.card, "Sounds", n), []byte("x"), 0o644)
	}
	kidsRow(t, m, "Sounds")
	contains(t, plain(m.View()), "Allowed sounds")
	bpress(t, m, "enter")
	v := capture(t, m, "5-kids-sounds")
	pack, _ := sounds.Pack()
	n := 5 + len(pack) // the four noises and Rain
	contains(t, v, fmt.Sprintf("0 allowed of %d", n), "[ ] All sounds  also those added later", "[ ] Brown noise", "[ ] Rain", "[ ] Fan  (not on the card)")
	if strings.Count(v, "Brown noise") != 1 || strings.Contains(v, "credits") || strings.Index(v, "All sounds") > strings.Index(v, "Brown noise") {
		t.Fatalf("the list:\n%s", v)
	}
	at := func(name string) {
		t.Helper()
		p := m.top().(*tickPicker)
		for i, it := range p.shown() {
			if it.name == name {
				p.cursor = i
				return
			}
		}
		t.Fatalf("no %q in the list", name)
	}
	at("Rain")
	bpress(t, m, "space")
	at("All sounds")
	bpress(t, m, "space")
	contains(t, plain(m.View()), "[x] All sounds", "[x] Fan", fmt.Sprintf("%d allowed of %d", n, n))
	if s := loadKids(t); !s.Allows(kids.Sound, kids.AllSounds) || len(s.Allowed) != 2 {
		t.Fatalf("%+v", s.Allowed)
	}
	bpress(t, m, "esc")
	contains(t, plain(m.View()), "all sounds, also those added later")
	// the sync gives the player the one line
	if r := runSync(t, f); r != "" {
		t.Fatal(r)
	}
	if b, err := os.ReadFile(kids.CfgPath(f.card)); err != nil || !strings.Contains(string(b), "\nallow sounds\n") {
		t.Fatalf("kids.cfg: %v\n%s", err, b)
	}
	// all but one
	kidsRow(t, m, "Sounds")
	bpress(t, m, "enter")
	at("Fan")
	bpress(t, m, "space")
	contains(t, capture(t, m, "6-kids-sounds-but-one"), "[ ] All sounds", "[x] Brown noise", "[ ] Fan", fmt.Sprintf("%d allowed of %d", n-1, n))
	if s := loadKids(t); s.AllowsSound("Fan") || !s.Allows(kids.Sound, "Rain") || !s.Allows(kids.Sound, "Pink noise") {
		t.Fatalf("%+v", s.Allowed)
	}
}

// SM-T10: the mixes saved on the card, one by one or all at once; this
// computer has none of its own.
func TestKidsMixes(t *testing.T) {
	t.Setenv("QUAVER_CACHE_DIR", t.TempDir())
	m, f := newKidsModel(t)
	os.MkdirAll(filepath.Join(f.card, ".quaver"), 0o755)
	os.WriteFile(filepath.Join(f.card, ".quaver", kids.MixesFile),
		[]byte("# Quaver mixes\nRainy Cabin|01 Fire.flac:60\nNight Train|01 Fire.flac:20\n"), 0o644)
	kidsRow(t, m, "Mixes")
	contains(t, plain(m.View()), "Allowed sounds", "Mixes")
	bpress(t, m, "enter")
	v := plain(m.View())
	contains(t, v, "0 allowed of 2", "[ ] All mixes  also those saved later", "[ ] Night Train", "[ ] Rainy Cabin")
	at := func(name string) {
		t.Helper()
		p := m.top().(*tickPicker)
		for i, it := range p.shown() {
			if it.name == name {
				p.cursor = i
				return
			}
		}
		t.Fatalf("no %q in the list", name)
	}
	at("Rainy Cabin")
	bpress(t, m, "space")
	if s := loadKids(t); !s.Allows(kids.Mix, "Rainy Cabin") || len(s.Allowed) != 1 {
		t.Fatalf("%+v", s.Allowed)
	}
	at("All mixes")
	bpress(t, m, "space")
	contains(t, plain(m.View()), "[x] All mixes", "[x] Night Train", "2 allowed of 2")
	bpress(t, m, "esc")
	contains(t, plain(m.View()), "all mixes, also those saved later")
	if r := runSync(t, f); r != "" {
		t.Fatal(r)
	}
	if b, err := os.ReadFile(kids.CfgPath(f.card)); err != nil || !strings.Contains(string(b), "\nallow mixes\n") {
		t.Fatalf("kids.cfg: %v\n%s", err, b)
	}
	// all but one: the other by name
	kidsRow(t, m, "Mixes")
	bpress(t, m, "enter")
	at("Night Train")
	bpress(t, m, "space")
	contains(t, plain(m.View()), "[ ] All mixes", "[x] Rainy Cabin", "[ ] Night Train")
	if s := loadKids(t); s.AllowsMix("Night Train") || !s.Allows(kids.Mix, "Rainy Cabin") {
		t.Fatalf("%+v", s.Allowed)
	}
}
