// SPDX-License-Identifier: GPL-2.0-or-later

package kids

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func setup(t *testing.T) (mount string) {
	t.Helper()
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	mount = t.TempDir()
	for _, d := range []string{".quaver", "Playlists", "Music/The Beatles/Abbey Road (1969)", "Music/Wiggles/Hot Potato (2001)", "Podcasts/Story Time"} {
		if err := os.MkdirAll(filepath.Join(mount, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(mount, "Playlists", "Car songs.m3u8"), []byte("#EXTM3U\n"), 0o644); err != nil {
		t.Fatal(err)
	}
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

func TestAllowRemove(t *testing.T) {
	setNow(t, "2026-12-17T09:00:00Z")
	s := &Settings{}
	if err := s.Allow(Album, "Music/Wiggles/Hot Potato (2001)/"); err != nil {
		t.Fatal(err)
	}
	if !s.Allows(Album, "/Music/Wiggles/Hot Potato (2001)") {
		t.Fatalf("not allowed: %+v", s.Allowed)
	}
	for _, bad := range []struct {
		k Kind
		p string
	}{{Album, "/Music/Wiggles"}, {Artist, "/Podcasts/x"}, {Playlist, "/Playlists/x.txt"}, {Podcast, "/Podcasts/../etc"}, {Artist, "/"}, {Artist, "/Music/x\nalbum: /etc"}} {
		if err := s.Allow(bad.k, bad.p); err == nil {
			t.Errorf("%s %q allowed", bad.k, bad.p)
		}
	}
	setNow(t, "2026-12-17T10:00:00Z")
	if err := s.Remove(Album, "/Music/Wiggles/Hot Potato (2001)"); err != nil {
		t.Fatal(err)
	}
	if s.Allows(Album, "/Music/Wiggles/Hot Potato (2001)") || len(s.Removed) != 1 || !s.Removed[0].At.Equal(at("2026-12-17T10:00:00Z")) {
		t.Fatalf("not removed: %+v %+v", s.Allowed, s.Removed)
	}
	if err := s.Remove(Album, "/Music/None/Such"); err != nil || len(s.Removed) != 1 {
		t.Fatalf("removing what isn't there: %v %+v", err, s.Removed)
	}
}

// The player's edits and the computer's: the later change of each item
// wins, whichever made it.
func TestApplyEdits(t *testing.T) {
	setNow(t, "2026-12-17T10:00:00Z")
	s := &Settings{}
	must(t, s.Allow(Artist, "/Music/The Beatles"))    // 10:00 on the computer
	must(t, s.Allow(Podcast, "/Podcasts/Story Time")) // 10:00
	setNow(t, "2026-12-17T11:00:00Z")
	must(t, s.Allow(Album, "/Music/Wiggles/Hot Potato (2001)"))
	must(t, s.Remove(Album, "/Music/Wiggles/Hot Potato (2001)")) // removed at 11:00

	edits, bad, err := ParseEdits(strings.NewReader(strings.Join([]string{
		"# the player's",
		unix("2026-12-17T09:00:00Z") + " remove artist /Music/The Beatles",                // older than the computer's: loses
		unix("2026-12-17T10:30:00Z") + " remove podcast /Podcasts/Story Time",             // newer: wins
		unix("2026-12-17T10:45:00Z") + " add album /Music/Wiggles/Hot Potato (2001)",      // older than its removal: loses
		unix("2026-12-17T11:30:00Z") + " add playlist /Playlists/Car songs.m3u8",          // new: wins
		unix("2026-12-17T11:40:00Z") + " add playlist /Playlists/Car songs.m3u8",          // again: no change
		unix("2026-12-17T11:45:00Z") + " add album /Music/x",                              // not an album's place
		unix("2026-12-17T11:46:00Z") + " add album /Music/../../etc/passwd",               // nor this
		unix("2026-12-17T11:47:00Z") + " sing album /Music/The Beatles/Abbey Road (1969)", // unknown
		"17661",                       // cut short
		"0 add artist /Music/Wiggles", // no clock: counts as the sync's time
	}, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if bad != 4 {
		t.Errorf("bad lines %d, want 4", bad)
	}
	setNow(t, "2026-12-17T12:00:00Z")
	if !s.ApplyEdits(edits, Now()) {
		t.Fatal("nothing changed")
	}
	want := map[string]bool{
		"artist:/Music/The Beatles":              true,
		"podcast:/Podcasts/Story Time":           false,
		"album:/Music/Wiggles/Hot Potato (2001)": false,
		"playlist:/Playlists/Car songs.m3u8":     true,
		"artist:/Music/Wiggles":                  true,
	}
	for key, on := range want {
		k, p, _ := strings.Cut(key, ":")
		if s.Allows(Kind(k), p) != on {
			t.Errorf("%s allowed %v, want %v", key, !on, on)
		}
	}
	if got := s.ChangedAt(Playlist, "/Playlists/Car songs.m3u8"); !got.Equal(at("2026-12-17T11:30:00Z")) {
		t.Errorf("the playlist's time %v: the first add's, not the second's", got)
	}
	if got := s.ChangedAt(Artist, "/Music/Wiggles"); !got.Equal(at("2026-12-17T12:00:00Z")) {
		t.Errorf("an edit without a clock at %v, want the sync's", got)
	}
	if got := s.ChangedAt(Podcast, "/Podcasts/Story Time"); !got.Equal(at("2026-12-17T10:30:00Z")) {
		t.Errorf("the player's removal at %v, want its own time", got)
	}
	if s.ApplyEdits(edits, Now()) {
		t.Error("the same edits again changed something")
	}
}

func unix(s string) string { return strconv.FormatInt(at(s).Unix(), 10) }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Kevin's test vector (KM-T01): the player's C and this must agree.
// TODO(KM-T01): replace with the vector from the player's code.
func TestPINHash(t *testing.T) {
	salt, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f")
	sum := Hash("1234", salt)
	got := hex.EncodeToString(sum[:])
	if len(got) != 64 {
		t.Fatalf("hash %q", got)
	}
	p := &PIN{Salt: hex.EncodeToString(salt), Hash: got}
	if !p.Matches("1234") || p.Matches("1235") || p.Matches("") {
		t.Error("Matches")
	}
}

func TestPINNeverKept(t *testing.T) {
	mount := setup(t)
	const pin = "73915"
	must(t, Update(func(s *Settings) error { return s.SetPIN(pin) }))
	s, err := Load()
	must(t, err)
	if !s.PIN.Matches(pin) {
		t.Fatal("the PIN doesn't match its hash")
	}
	if s.PIN.String() != "set" {
		t.Errorf("String %q shows more than that there's one", s.PIN.String())
	}
	must(t, Sync(mount, nil))
	for _, p := range []string{Path(), CfgPath(mount)} {
		b, err := os.ReadFile(p)
		must(t, err)
		if bytes.Contains(b, []byte(pin)) {
			t.Errorf("%s has the PIN:\n%s", p, b)
		}
	}
	if fi, _ := os.Stat(Path()); fi.Mode().Perm() != 0o600 {
		t.Errorf("kids.yaml is %v: only its owner should read it", fi.Mode().Perm())
	}
	for _, bad := range []string{"123", "123456789", "12a4", " 1234", ""} {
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
	s := &Settings{VolumeMax: &v, DailyMinutes: 60, Bedtime: &Bedtime{From: "19:30", To: "06:30"}}
	must(t, s.SetPIN("1234"))
	must(t, s.Allow(Podcast, "/Podcasts/Story Time"))
	must(t, s.Allow(Album, "/Music/The Beatles/Abbey Road (1969)"))
	must(t, s.Allow(Album, "/Music/Gone/Away")) // not on the card
	must(t, s.Allow(Playlist, "/Playlists/Car songs.m3u8"))
	must(t, s.Allow(Artist, "/Music/Wiggles"))
	got := string(s.Cfg(OnCard(mount)))
	want := "version: 1\n" +
		"pin_salt: " + s.PIN.Salt + "\npin_hash: " + s.PIN.Hash + "\n" +
		"volume_max: -20\ndaily_minutes: 60\nbedtime: 19:30-06:30\n" +
		"playlist: /Playlists/Car songs.m3u8\n" +
		"album: /Music/The Beatles/Abbey Road (1969)\n" +
		"artist: /Music/Wiggles\n" +
		"podcast: /Podcasts/Story Time\n"
	if body := stripComments(got); body != want {
		t.Errorf("kids.cfg:\n%s\nwant:\n%s", body, want)
	}
	// the defaults are lines left out
	if got := stripComments(string((&Settings{}).Cfg(nil))); got != "version: 1\n" {
		t.Errorf("empty kids.cfg:\n%s", got)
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
	must(t, os.WriteFile(edits, []byte(unix("2026-12-17T08:00:00Z")+" add podcast /Podcasts/Story Time\n"), 0o644))

	// Kids Mode isn't set up here: the card's is left alone
	must(t, os.WriteFile(CfgPath(mount), []byte("version: 1\nartist: /Music/Wiggles\n"), 0o644))
	must(t, Sync(mount, nil))
	if b, _ := os.ReadFile(CfgPath(mount)); string(b) != "version: 1\nartist: /Music/Wiggles\n" {
		t.Errorf("another computer's kids.cfg changed:\n%s", b)
	}
	if _, err := os.Stat(edits); err != nil {
		t.Error("the edits were removed by a computer that didn't merge them")
	}

	setNow(t, "2026-12-17T09:00:00Z")
	must(t, Update(func(s *Settings) error {
		if err := s.Allow(Album, "/Music/The Beatles/Abbey Road (1969)"); err != nil {
			return err
		}
		return s.Allow(Album, "/Music/Wiggles/Hot Potato (2001)")
	}))
	must(t, os.RemoveAll(filepath.Join(mount, "Music", "Wiggles")))
	must(t, Sync(mount, nil))
	b, err := os.ReadFile(CfgPath(mount))
	must(t, err)
	cfg := string(b)
	for _, l := range []string{"album: /Music/The Beatles/Abbey Road (1969)\n", "podcast: /Podcasts/Story Time\n"} {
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
	if !s.Allows(Album, "/Music/Wiggles/Hot Potato (2001)") || !s.Allows(Podcast, "/Podcasts/Story Time") {
		t.Errorf("the settings lost an item: %+v", s.Allowed)
	}
	if matches, _ := filepath.Glob(filepath.Join(mount, ".quaver", ".kids.cfg.tmp*")); len(matches) > 0 {
		t.Errorf("temp files left: %v", matches)
	}

	// back on the card: back in kids.cfg
	must(t, os.MkdirAll(filepath.Join(mount, "Music", "Wiggles", "Hot Potato (2001)"), 0o755))
	must(t, Sync(mount, nil))
	if b, _ := os.ReadFile(CfgPath(mount)); !strings.Contains(string(b), "Hot Potato") {
		t.Errorf("the album is back on the card, not in kids.cfg:\n%s", b)
	}
}

// kids.cfg can't be written (the card is read-only, or full): the edits
// stay for the next sync.
func TestSyncKeepsEditsWhenCfgFails(t *testing.T) {
	mount := setup(t)
	must(t, Update(func(s *Settings) error { return s.SetPIN("1234") }))
	must(t, os.WriteFile(EditsPath(mount), []byte(unix("2026-12-17T08:00:00Z")+" add podcast /Podcasts/Story Time\n"), 0o644))
	// a folder with something in it where kids.cfg goes: it can't be replaced
	must(t, os.MkdirAll(filepath.Join(CfgPath(mount), "x"), 0o755))
	if err := Sync(mount, nil); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(EditsPath(mount)); err != nil {
		t.Error("kids-edits.txt removed though kids.cfg wasn't written")
	}
}

func TestState(t *testing.T) {
	st := ParseState([]byte("on: 1\nday: 2026-12-17\nused_seconds: 1830\nfuture: x\n"))
	if !st.On || st.Day != "2026-12-17" || st.Used != 1830*time.Second {
		t.Errorf("%+v", st)
	}
	if st := ParseState([]byte("on: 0\n")); st.On {
		t.Error("on: 0 is on")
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
	for in, want := range map[string]int{"-20": -20, "-20dB": -20, "0 dB": 0, "6": 6} {
		v, err := ParseVolume(in)
		if err != nil || *v != want {
			t.Errorf("ParseVolume(%q) = %v, %v", in, v, err)
		}
	}
	for _, in := range []string{"-81", "7", "loud"} {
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

func TestMatch(t *testing.T) {
	mount := setup(t)
	must(t, os.MkdirAll(filepath.Join(mount, "Music", "Wiggles", "Hot Potato Live (2004)"), 0o755))
	avail, err := Available(mount)
	must(t, err)
	if len(avail) != 7 {
		t.Errorf("available: %+v", avail)
	}
	for _, c := range []struct {
		k          Kind
		typed, out string
	}{
		{Album, "abbey road", "/Music/The Beatles/Abbey Road (1969)"},
		{Album, "Hot Potato (2001)", "/Music/Wiggles/Hot Potato (2001)"},
		{Album, "wiggles/hot potato live", "/Music/Wiggles/Hot Potato Live (2004)"},
		{Playlist, "car songs", "/Playlists/Car songs.m3u8"},
		{Artist, "the beatles", "/Music/The Beatles"},
		{Podcast, "Story", "/Podcasts/Story Time"},
		{Album, "/Music/Not/Here", "/Music/Not/Here"}, // a path: as it is
	} {
		it, err := Match(avail, c.k, c.typed)
		if err != nil || it.Path != c.out {
			t.Errorf("Match(%s %q) = %v, %v; want %s", c.k, c.typed, it.Path, err, c.out)
		}
	}
	if _, err := Match(avail, Album, "hot potato"); err == nil || !strings.Contains(err.Error(), "2 albums") {
		t.Errorf("two albums: %v", err)
	}
	if _, err := Match(avail, Artist, "nobody"); err == nil {
		t.Error("nobody matched")
	}
}

func TestUpdateWritesOnlyChanges(t *testing.T) {
	setup(t)
	calls := 0
	must(t, Update(func(*Settings) error { return nil }))
	if There() {
		t.Error("an Update that changed nothing made kids.yaml")
	}
	must(t, Update(func(s *Settings) error { s.DailyMinutes = 30; calls++; return nil }))
	if !There() || calls != 1 {
		t.Error("not saved")
	}
	s, _ := Load()
	if s.DailyMinutes != 30 {
		t.Errorf("%+v", s)
	}
	must(t, os.WriteFile(Path(), []byte("daily_minutes: -3\n"), 0o600))
	if _, err := Load(); err == nil {
		t.Error("a damaged kids.yaml loaded")
	}
}
