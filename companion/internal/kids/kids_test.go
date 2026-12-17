// SPDX-License-Identifier: GPL-2.0-or-later

package kids

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"quaver/internal/device"
)

const (
	abbey  = "The Beatles\tAbbey Road"
	potato = "The Wiggles\tHot Potato"
	story  = "Story Time"
	car    = "/Playlists/Car songs.m3u8"
)

// setup is a config folder and a card with a playlist, two albums (one
// song by a guest artist) and a show.
func setup(t *testing.T) (mount string) {
	t.Helper()
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	mount = t.TempDir()
	for _, d := range []string{".quaver", "Playlists", "Podcasts/Story Time"} {
		must(t, os.MkdirAll(filepath.Join(mount, d), 0o755))
	}
	must(t, os.WriteFile(filepath.Join(mount, "Playlists", "Car songs.m3u8"), []byte("#EXTM3U\n"), 0o644))
	st := &device.State{Songs: map[string]device.SongState{
		"s1": {Path: "Music/The Beatles/Abbey Road (1969)/01-01 Come Together.flac", Artist: "The Beatles", Album: "Abbey Road", Title: "Come Together"},
		"s2": {Path: "Music/The Wiggles/Hot Potato (2001)/01-01 Hot Potato.flac", Artist: "The Wiggles", Album: "Hot Potato", Title: "Hot Potato"},
		"s3": {Path: "Music/The Wiggles/Hot Potato (2001)/01-02 Duet.flac", Artist: "Justine Clarke", AlbumArtist: "The Wiggles", Album: "Hot Potato", Title: "Duet"},
	}}
	must(t, st.Save(mount))
	return mount
}

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func setNow(t *testing.T, s string) {
	old := Now
	Now = func() time.Time { return at(s) }
	t.Cleanup(func() { Now = old })
}

// unix is t as the player writes it: its local wall clock's seconds.
func unix(s string) string {
	t := at(s).In(time.Local)
	return strconv.FormatInt(time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC).Unix(), 10)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestItems(t *testing.T) {
	setNow(t, "2026-12-17T09:00:00Z")
	s := &Settings{}
	must(t, s.Allow(Album, AlbumName(" The Wiggles ", "Hot\tPotato")))
	if !s.Allows(Album, "the wiggles\thot potato") {
		t.Fatalf("not allowed, ignoring case: %+v", s.Allowed)
	}
	if s.Allowed[0].Name != "The Wiggles\tHot Potato" || s.Allowed[0].Label() != "Hot Potato, The Wiggles" {
		t.Errorf("name %q, label %q", s.Allowed[0].Name, s.Allowed[0].Label())
	}
	must(t, s.Allow(Album, "THE WIGGLES\tHOT POTATO"))
	if len(s.Allowed) != 1 {
		t.Errorf("the same album twice: %+v", s.Allowed)
	}
	for _, bad := range []Item{
		{Kind: Album, Name: "Hot Potato"}, // no artist
		{Kind: Album, Name: "\tHot Potato"},
		{Kind: Artist, Name: ""},
		{Kind: Podcast, Name: "Shows/Story Time"},
		{Kind: Podcast, Name: ".."},
		{Kind: Playlist, Name: "/Playlists/x.txt"},
		{Kind: Playlist, Name: "/Playlists/../../etc/x.m3u8"},
		{Kind: Artist, Name: strings.Repeat("x", MaxName+1)},
		{Kind: "song", Name: "x"},
	} {
		if err := s.Allow(bad.Kind, bad.Name); err == nil {
			t.Errorf("%s %q allowed", bad.Kind, bad.Name)
		}
	}
	// a line end in a name is a space: it can't add a line to kids.cfg
	must(t, s.Allow(Artist, "The Wiggles\nallow artist Anyone"))
	if !s.Allows(Artist, "The Wiggles allow artist Anyone") {
		t.Errorf("%+v", s.Allowed)
	}
	setNow(t, "2026-12-17T10:00:00Z")
	must(t, s.Remove(Album, potato))
	if s.Allows(Album, potato) || len(s.Removed) != 1 || !s.Removed[0].At.Equal(at("2026-12-17T10:00:00Z")) {
		t.Fatalf("not removed: %+v %+v", s.Allowed, s.Removed)
	}
	must(t, s.Remove(Album, "No One\tNothing"))
	if len(s.Removed) != 1 {
		t.Errorf("removing what isn't allowed: %+v", s.Removed)
	}
}

// The player's edits and the computer's: the later change of each item
// wins, whichever made it.
func TestApplyEdits(t *testing.T) {
	setNow(t, "2026-12-17T10:00:00Z")
	s := &Settings{}
	must(t, s.Allow(Artist, "The Beatles")) // 10:00 on the computer
	must(t, s.Allow(Podcast, story))        // 10:00
	setNow(t, "2026-12-17T11:00:00Z")
	must(t, s.Allow(Album, potato))
	must(t, s.Remove(Album, potato)) // removed at 11:00

	edits, bad, err := ParseEdits(strings.NewReader(strings.Join([]string{
		unix("2026-12-17T09:00:00Z") + " - allow artist The Beatles",                 // older than the computer's: loses
		unix("2026-12-17T10:30:00Z") + " - allow podcast Story Time",                 // newer: wins
		unix("2026-12-17T10:45:00Z") + " + allow album The Wiggles\tHot Potato",      // older than its removal: loses
		unix("2026-12-17T11:30:00Z") + " + allow playlist " + car,                    // new: wins
		unix("2026-12-17T11:30:00Z") + " - allow playlist " + car,                    // taken out the same second: in order
		unix("2026-12-17T11:31:00Z") + " + allow playlist " + car,                    // and back
		unix("2026-12-17T11:40:00Z") + " + allow playlist /playlists/CAR SONGS.m3u8", // again, in another case: no change
		unix("2026-12-17T11:45:00Z") + " + allow album Hot Potato",                   // no artist
		unix("2026-12-17T11:46:00Z") + " + allow podcast ../etc",                     // not a folder's name
		unix("2026-12-17T11:47:00Z") + " * allow album x\ty",                         // unknown
		unix("2026-12-17T11:48:00Z") + " + block artist x",                           // unknown
		"17661",                        // cut short
		"0 + allow artist The Wiggles", // no clock: counts as the sync's time
	}, "\n")))
	must(t, err)
	if bad != 5 {
		t.Errorf("bad lines %d, want 5", bad)
	}
	setNow(t, "2026-12-17T12:00:00Z")
	if !s.ApplyEdits(edits, Now()) {
		t.Fatal("nothing changed")
	}
	for _, c := range []struct {
		k    Kind
		name string
		on   bool
	}{{Artist, "The Beatles", true}, {Podcast, story, false}, {Album, potato, false}, {Playlist, car, true}, {Artist, "The Wiggles", true}} {
		if s.Allows(c.k, c.name) != c.on {
			t.Errorf("%s %q allowed %v, want %v", c.k, c.name, !c.on, c.on)
		}
	}
	if got := s.ChangedAt(Playlist, car); !got.Equal(at("2026-12-17T11:31:00Z")) {
		t.Errorf("the playlist's time %v, want its last add's", got)
	}
	if got := s.ChangedAt(Artist, "The Wiggles"); !got.Equal(at("2026-12-17T12:00:00Z")) {
		t.Errorf("an edit without a clock at %v, want the sync's", got)
	}
	if got := s.ChangedAt(Podcast, story); !got.Equal(at("2026-12-17T10:30:00Z")) {
		t.Errorf("the player's removal at %v, want its own time", got)
	}
	if s.ApplyEdits(edits, Now()) {
		t.Error("the same edits again changed something")
	}
}

// Kevin's test vectors (KM-T01, tools/quaver-kids-pin.py --check).
func TestPINHash(t *testing.T) {
	for _, v := range [][3]string{
		{"0123456789abcdef", "1234", "9e9bcfa3f86b647d"},
		{"0123456789abcdef", "0000", "7b6de6d1a99dafd2"},
		{"00000000deadbeef", "9075", "1e4d6a83c580307f"},
	} {
		if got := Hash(v[1], v[0]); got != v[2] {
			t.Errorf("Hash(%s, %s) = %s, want %s", v[1], v[0], got, v[2])
		}
		p := &PIN{Salt: v[0], Hash: v[2]}
		if !p.Matches(v[1]) || p.Matches("9999") || p.Matches("") {
			t.Errorf("Matches %v", v)
		}
	}
}

func TestPINNeverKept(t *testing.T) {
	mount := setup(t)
	const pin = "7391"
	must(t, Update(func(s *Settings) error { return s.SetPIN(pin) }))
	s, err := Load()
	must(t, err)
	if !s.PIN.Matches(pin) || len(s.PIN.Salt) != 16 || len(s.PIN.Hash) != 16 {
		t.Fatalf("the PIN doesn't match its hash: %+v", s.PIN)
	}
	if s.PIN.String() != "set" {
		t.Errorf("String %q shows more than that there's one", s.PIN.String())
	}
	avail, _ := Available(mount)
	must(t, Sync(mount, avail, nil))
	for _, p := range []string{Path(), CfgPath(mount)} {
		b, err := os.ReadFile(p)
		must(t, err)
		if bytes.Contains(b, []byte(" "+pin)) || bytes.Contains(b, []byte(": "+pin)) {
			t.Errorf("%s has the PIN:\n%s", p, b)
		}
	}
	if fi, _ := os.Stat(Path()); fi.Mode().Perm() != 0o600 {
		t.Errorf("kids.yaml is %v: only its owner should read it", fi.Mode().Perm())
	}
	for _, bad := range []string{"123", "12345", "12a4", " 123", ""} {
		if err := (&Settings{}).SetPIN(bad); err == nil {
			t.Errorf("PIN %q accepted", bad)
		}
	}
	// a new PIN (a forgotten one reset) has a new salt
	old := *s.PIN
	must(t, Update(func(s *Settings) error { return s.SetPIN(pin) }))
	s, _ = Load()
	if s.PIN.Salt == old.Salt || s.PIN.Hash == old.Hash {
		t.Error("the same salt again")
	}
}

func TestCfg(t *testing.T) {
	mount := setup(t)
	setNow(t, "2026-12-17T09:00:00Z")
	v := -20
	s := &Settings{VolumeMax: &v, DailyMinutes: 90, Bedtime: &Bedtime{From: "19:30", To: "06:30"}}
	s.PIN = &PIN{Salt: "0123456789abcdef", Hash: "9e9bcfa3f86b647d"}
	must(t, s.Allow(Podcast, story))
	must(t, s.Allow(Album, potato))
	must(t, s.Allow(Album, "Gone\tAway")) // not on the card
	must(t, s.Allow(Playlist, car))
	must(t, s.Allow(Artist, "justine clarke")) // the guest, in another case
	avail, err := Available(mount)
	must(t, err)
	b, left := s.Cfg(OnCard(avail))
	want := "quaver-kids 1\n" +
		"pin 0123456789abcdef 9e9bcfa3f86b647d\n" +
		"volume_max -20\ndaily_minutes 90\nbedtime 19:30 06:30\n" +
		"allow playlist /Playlists/Car songs.m3u8\n" +
		"allow album The Wiggles\tHot Potato\n" +
		"allow artist justine clarke\n" +
		"allow podcast Story Time\n"
	if got := stripComments(string(b)); got != want || left != 0 {
		t.Errorf("kids.cfg:\n%s\nwant:\n%s", got, want)
	}
	if !strings.HasPrefix(string(b), "quaver-kids 1\n") {
		t.Error("kids.cfg doesn't start with its version line")
	}
	// the defaults are lines left out
	if got, _ := (&Settings{}).Cfg(nil); stripComments(string(got)) != "quaver-kids 1\n" {
		t.Errorf("empty kids.cfg:\n%s", got)
	}
	// the player keeps 1,000
	big := &Settings{}
	for i := range MaxItems + 5 {
		big.Allowed = append(big.Allowed, Item{Kind: Artist, Name: "Artist " + strconv.Itoa(i)})
	}
	if b, left := big.Cfg(nil); left != 5 || strings.Count(string(b), "\nallow ") != MaxItems {
		t.Errorf("left out %d", left)
	}
}

func stripComments(s string) string {
	var out []string
	for l := range strings.Lines(s) {
		if !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "")
}

func TestSync(t *testing.T) {
	mount := setup(t)
	edits := EditsPath(mount)
	must(t, os.WriteFile(edits, []byte(unix("2026-12-17T08:00:00Z")+" + allow podcast Story Time\n"), 0o644))
	avail := func() []Item { a, err := Available(mount); must(t, err); return a }

	// Kids Mode isn't set up here: the card's is left alone
	must(t, os.WriteFile(CfgPath(mount), []byte("quaver-kids 1\nallow artist The Wiggles\n"), 0o644))
	must(t, Sync(mount, avail(), nil))
	if b, _ := os.ReadFile(CfgPath(mount)); string(b) != "quaver-kids 1\nallow artist The Wiggles\n" {
		t.Errorf("another computer's kids.cfg changed:\n%s", b)
	}
	if _, err := os.Stat(edits); err != nil {
		t.Error("the edits were removed by a computer that didn't merge them")
	}

	setNow(t, "2026-12-17T09:00:00Z")
	must(t, Update(func(s *Settings) error {
		if err := s.Allow(Album, abbey); err != nil {
			return err
		}
		return s.Allow(Album, potato)
	}))
	// Hot Potato is no longer on the card
	st, _ := device.LoadState(mount)
	delete(st.Songs, "s2")
	delete(st.Songs, "s3")
	must(t, st.Save(mount))
	must(t, Sync(mount, avail(), nil))
	b, err := os.ReadFile(CfgPath(mount))
	must(t, err)
	cfg := string(b)
	for _, l := range []string{"allow album " + abbey + "\n", "allow podcast Story Time\n"} {
		if !strings.Contains(cfg, l) {
			t.Errorf("kids.cfg hasn't %q:\n%s", l, cfg)
		}
	}
	if strings.Contains(cfg, "Hot Potato") {
		t.Errorf("an album no longer on the card is in kids.cfg:\n%s", cfg)
	}
	if _, err := os.Stat(edits); !os.IsNotExist(err) {
		t.Error("kids-edits.txt is still there after kids.cfg was written")
	}
	s, _ := Load()
	if !s.Allows(Album, potato) || !s.Allows(Podcast, story) {
		t.Errorf("the settings lost an item: %+v", s.Allowed)
	}
	if matches, _ := filepath.Glob(filepath.Join(mount, ".quaver", ".kids.cfg.tmp*")); len(matches) > 0 {
		t.Errorf("temp files left: %v", matches)
	}

	// back on the card: back in kids.cfg
	st.Songs["s2"] = device.SongState{Path: "Music/x.flac", Artist: "The Wiggles", Album: "Hot Potato"}
	must(t, st.Save(mount))
	must(t, Sync(mount, avail(), nil))
	if b, _ := os.ReadFile(CfgPath(mount)); !strings.Contains(string(b), "Hot Potato") {
		t.Errorf("the album is back on the card, not in kids.cfg:\n%s", b)
	}
	if _, err := os.Stat(StatePath(mount)); err == nil {
		t.Error("kids.state made")
	}
}

// kids.cfg can't be written (the card is read-only, or full): the edits
// stay for the next sync.
func TestSyncKeepsEditsWhenCfgFails(t *testing.T) {
	mount := setup(t)
	must(t, Update(func(s *Settings) error { return s.SetPIN("1234") }))
	must(t, os.WriteFile(EditsPath(mount), []byte(unix("2026-12-17T08:00:00Z")+" + allow podcast Story Time\n"), 0o644))
	// a folder with something in it where kids.cfg goes: it can't be replaced
	must(t, os.MkdirAll(filepath.Join(CfgPath(mount), "x"), 0o755))
	if err := Sync(mount, nil, nil); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(EditsPath(mount)); err != nil {
		t.Error("kids-edits.txt removed though kids.cfg wasn't written")
	}
}

func TestState(t *testing.T) {
	st := ParseState([]byte("quaver-kids-state 1\non 1\nvolume_limit 0\ndate 2026-12-17\nused 3120\nextra 15\nbedtime_ok -\ntries 0\nfuture x\n"))
	if st == nil || !st.On || st.Day != "2026-12-17" || st.Used != 3120*time.Second || st.Extra != 15 {
		t.Errorf("%+v", st)
	}
	if st := ParseState([]byte("quaver-kids-state 1\non 0\n")); st == nil || st.On {
		t.Error("on 0 is on")
	}
	if st := ParseState([]byte("on 1\n")); st != nil {
		t.Error("no header, read")
	}
}

func TestParse(t *testing.T) {
	for in, want := range map[string]string{"19:30 06:30": "19:30-06:30", "7:30-6:00": "07:30-06:00", "19:30 to 06:30": "19:30-06:30"} {
		b, err := ParseBedtime(in)
		if err != nil || b.String() != want {
			t.Errorf("ParseBedtime(%q) = %v, %v; want %s", in, b, err, want)
		}
	}
	for _, in := range []string{"19:30", "25:00 06:00", "19:30 19:30", "7pm 6am", "19:3 06:30"} {
		if _, err := ParseBedtime(in); err == nil {
			t.Errorf("ParseBedtime(%q) accepted", in)
		}
	}
	if b, err := ParseBedtime("off"); b != nil || err != nil {
		t.Error("off")
	}
	for in, want := range map[string]int{"-20": -20, "-20dB": -20, "0 dB": 0, "-74": -74} {
		v, err := ParseVolume(in)
		if err != nil || *v != want {
			t.Errorf("ParseVolume(%q) = %v, %v", in, v, err)
		}
	}
	for _, in := range []string{"-75", "1", "loud"} {
		if _, err := ParseVolume(in); err == nil {
			t.Errorf("ParseVolume(%q) accepted", in)
		}
	}
	for in, want := range map[string]int{"60": 60, "1h30m": 90, "45m": 45, "off": 0} {
		if n, err := ParseMinutes(in); err != nil || n != want {
			t.Errorf("ParseMinutes(%q) = %d, %v", in, n, err)
		}
	}
	for _, in := range []string{"0", "-5", "1441", "30s", "lots"} {
		if _, err := ParseMinutes(in); err == nil {
			t.Errorf("ParseMinutes(%q) accepted", in)
		}
	}
}

func TestAvailableAndMatch(t *testing.T) {
	mount := setup(t)
	st, _ := device.LoadState(mount)
	st.Songs["s4"] = device.SongState{Path: "Music/x.flac", Artist: "The Wiggles", Album: "Hot Potato Live"}
	must(t, st.Save(mount))
	avail, err := Available(mount)
	must(t, err)
	var got []string
	for _, it := range avail {
		got = append(got, string(it.Kind)+" "+it.Label())
	}
	want := "playlist Car songs|album Abbey Road, The Beatles|album Hot Potato, The Wiggles|album Hot Potato Live, The Wiggles|" +
		"artist Justine Clarke|artist The Beatles|artist The Wiggles|podcast Story Time"
	if strings.Join(got, "|") != want {
		t.Errorf("available:\n%s\nwant\n%s", strings.Join(got, "|"), want)
	}
	for _, c := range []struct {
		k          Kind
		typed, out string
	}{
		{Album, "abbey road", abbey},
		{Album, "Hot Potato", potato}, // whole beats the start of another
		{Album, "the wiggles/hot potato live", "The Wiggles\tHot Potato Live"},
		{Playlist, "car songs", car},
		{Artist, "the beat", "The Beatles"},
		{Podcast, "Story", story},
	} {
		it, err := Match(avail, c.k, c.typed)
		if err != nil || it.Name != c.out {
			t.Errorf("Match(%s %q) = %q, %v; want %q", c.k, c.typed, it.Name, err, c.out)
		}
	}
	if _, err := Match(avail, Artist, "the"); err == nil || !strings.Contains(err.Error(), "2 artists") || errors.Is(err, ErrNotFound) {
		t.Errorf("two artists: %v", err)
	}
	if _, err := Match(avail, Artist, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}

func TestUpdateWritesOnlyChanges(t *testing.T) {
	setup(t)
	must(t, Update(func(*Settings) error { return nil }))
	if There() {
		t.Error("an Update that changed nothing made kids.yaml")
	}
	must(t, Update(func(s *Settings) error { s.DailyMinutes = 30; return nil }))
	s, _ := Load()
	if !There() || s.DailyMinutes != 30 {
		t.Errorf("not saved: %+v", s)
	}
	must(t, os.WriteFile(Path(), []byte("daily_minutes: -3\n"), 0o600))
	if _, err := Load(); err == nil {
		t.Error("a damaged kids.yaml loaded")
	}
}
