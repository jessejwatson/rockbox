// SPDX-License-Identifier: GPL-2.0-or-later
package device

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
)

func TestDetect(t *testing.T) {
	root := t.TempDir()
	managed := filepath.Join(root, "H2")
	fresh := filepath.Join(root, "NEW")
	other := filepath.Join(root, "USB")
	config.NewDevice("x").Save(managed)
	os.MkdirAll(filepath.Join(fresh, ".rockbox"), 0o755)
	os.WriteFile(filepath.Join(fresh, ".rockbox", "quaver.version"), []byte("1.0.0+abc\n"), 0o644)
	os.MkdirAll(other, 0o755)
	cards := Detect([]string{root, filepath.Join(root, "missing")})
	if len(cards) != 2 || cards[0].Mount != managed || !cards[0].Managed || cards[1].Managed || !cards[1].HasRockbox {
		t.Fatalf("%+v", cards)
	}
	if cards[1].Firmware != "1.0.0+abc" {
		t.Fatal(cards[1].Firmware)
	}
	if _, err := FreeSpace(root); err != nil {
		t.Fatal(err)
	}
}

func TestFSWarning(t *testing.T) {
	if FSWarning("vfat") != "" || FSWarning("msdos") != "" {
		t.Fatal("fat warned")
	}
	if w := FSWarning("exfat"); !strings.Contains(w, "FAT32") || !strings.Contains(w, "never formats") {
		t.Fatal(w)
	}
}

func TestLock(t *testing.T) {
	m := t.TempDir()
	un, err := Lock(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(m); !errors.Is(err, ErrLocked) {
		t.Fatal("double lock", err)
	}
	un()
	un2, err := Lock(m)
	if err != nil {
		t.Fatal(err)
	}
	// held by a dead process on this host
	host, _ := os.Hostname()
	un2()
	os.WriteFile(LockPath(m), []byte(`{"pid":999999999,"host":"`+host+`","time":"`+time.Now().UTC().Format(time.RFC3339)+`"}`), 0o644)
	if _, err := Lock(m); err != nil {
		t.Fatal("dead-pid lock not replaced", err)
	}
	os.Remove(LockPath(m))
	// stale
	old := time.Now().Add(-2 * time.Hour)
	os.WriteFile(LockPath(m), []byte(`{"pid":1,"host":"x","time":"`+old.UTC().Format(time.RFC3339)+`"}`), 0o644)
	if _, err := Lock(m); err != nil {
		t.Fatal("stale lock not replaced", err)
	}
}

func TestStateRoundTrip(t *testing.T) {
	m := t.TempDir()
	s, _ := LoadState(m)
	s.DeviceID = "d"
	s.Songs["a"] = SongState{Path: "Music/A/B/01-01 C.flac", Size: 3, Source: "library"}
	s.FavouritesBase = []string{"a"}
	if err := s.Save(m); err != nil {
		t.Fatal(err)
	}
	s2, err := LoadState(m)
	if err != nil || s2.Songs["a"].Path != s.Songs["a"].Path || s2.FavouritesBase[0] != "a" || s2.Version != 1 {
		t.Fatalf("%+v %v", s2, err)
	}
	ents, _ := os.ReadDir(filepath.Join(m, ".quaver"))
	if len(ents) != 1 {
		t.Fatal("temp file left behind")
	}
}

// A state.json from before B1-T59 (no podcast_text, no notes on its
// episodes) still loads, and gains the new fields empty; saved again, an
// episode without notes doesn't write them (omitempty).
func TestOldStateLoads(t *testing.T) {
	m := t.TempDir()
	old := `{"version":1,"device_id":"d","server":"s","last_sync":"2026-12-01T10:00:00Z","transcode_profile":"",
"songs":{},"albums_art":{},"playlists":{},"favourites_base":[],
"podcasts":{"k1":{"path":"Podcasts/S/2026-11-30 E.mp3","size":10,"show":"S","feed_url":"https://x.example/f.xml",
"guid":"g","title":"E","published":"2026-11-30T00:00:00Z"}},
"podcast_art":{"Podcasts/S":{"path":"Podcasts/S/cover.jpg","image":"https://x.example/a.jpg"}}}`
	os.MkdirAll(filepath.Join(m, ".quaver"), 0o755)
	if err := os.WriteFile(StatePath(m), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadState(m)
	if err != nil {
		t.Fatal(err)
	}
	if ep := s.Podcasts["k1"]; ep.Path != "Podcasts/S/2026-11-30 E.mp3" || ep.Notes != "" || ep.NotesSum != "" {
		t.Fatalf("episode %+v", ep)
	}
	if s.PodcastText == nil || len(s.PodcastText) != 0 || s.PodcastArt["Podcasts/S"].Path != "Podcasts/S/cover.jpg" {
		t.Fatalf("podcast_text %v, art %v", s.PodcastText, s.PodcastArt)
	}
	if err := s.Save(m); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(StatePath(m))
	if strings.Contains(string(b), "notes") || strings.Contains(string(b), "podcast_text") {
		t.Fatalf("empty new fields written: %s", b)
	}
	s.PodcastText["Podcasts/S"] = TextFile{Path: "Podcasts/S/show.txt", Sum: "abc"}
	ep := s.Podcasts["k1"]
	ep.Notes, ep.NotesSum = "Podcasts/S/2026-11-30 E.txt", "def"
	s.Podcasts["k1"] = ep
	if err := s.Save(m); err != nil {
		t.Fatal(err)
	}
	s2, err := LoadState(m)
	if err != nil || s2.PodcastText["Podcasts/S"].Sum != "abc" || s2.Podcasts["k1"].Notes != "Podcasts/S/2026-11-30 E.txt" ||
		s2.Podcasts["k1"].NotesSum != "def" {
		t.Fatalf("round trip: %+v %+v %v", s2.PodcastText, s2.Podcasts["k1"], err)
	}
}

func TestEjectCommands(t *testing.T) {
	if c := EjectCommands("darwin", "/Volumes/H2"); c[0][0] != "diskutil" {
		t.Fatal(c)
	}
	if c := EjectCommands("linux", "/media/H2"); len(c) != 2 || c[1][0] != "gio" {
		t.Fatal(c)
	}
}

func TestReadLock(t *testing.T) {
	card := t.TempDir()
	if li := ReadLock(card); li != nil {
		t.Fatalf("unlocked card: %+v", li)
	}
	unlock, err := Lock(card)
	if err != nil {
		t.Fatal(err)
	}
	if li := ReadLock(card); li == nil || li.PID != os.Getpid() || li.Time.IsZero() {
		t.Fatalf("locked: %+v", li)
	}
	unlock()
	os.MkdirAll(filepath.Dir(LockPath(card)), 0o755)
	os.WriteFile(LockPath(card), []byte("garbage"), 0o644)
	if li := ReadLock(card); li == nil || li.PID != 0 || li.Time.IsZero() {
		t.Fatalf("unreadable lock: %+v", li)
	}
}

// B1-T09: a live process's lock on this computer is never taken over, however
// old (beta.66 took over a live sync's lock after an hour).
func TestLiveLockNeverTakenOver(t *testing.T) {
	m := t.TempDir()
	host, _ := os.Hostname()
	live := exec.Command("sleep", "30")
	if err := live.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { live.Process.Kill(); live.Wait() }()
	old := time.Now().Add(-3 * time.Hour).UTC()
	b, _ := json.Marshal(LockInfo{PID: live.Process.Pid, Host: host, Time: old, Since: old})
	os.MkdirAll(filepath.Dir(LockPath(m)), 0o755)
	os.WriteFile(LockPath(m), b, 0o644)
	if _, err := Lock(m); !errors.Is(err, ErrLocked) {
		t.Fatalf("a live 3-hour-old lock was taken over: %v", err)
	}
}

// A holder keeps its lock fresh, and unlock never removes another's lock.
func TestLockRefreshAndOwnership(t *testing.T) {
	old := LockRefresh
	LockRefresh = 20 * time.Millisecond
	defer func() { LockRefresh = old }()
	m := t.TempDir()
	un, err := Lock(m)
	if err != nil {
		t.Fatal(err)
	}
	first := ReadLock(m)
	// B1-T15: wait for a refresh (a later time) with a deadline, not a fixed
	// sleep, which slow CI runners overran
	var li *LockInfo
	deadline := time.Now().Add(10 * time.Second)
	for {
		li = ReadLock(m)
		if li != nil && li.Time.After(first.Time) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not refreshed: %+v then %+v", first, li)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !li.Taken().Equal(first.Taken()) {
		t.Fatalf("the refresh changed when the lock was taken: %+v then %+v", first, li)
	}
	un()
	if ReadLock(m) != nil {
		t.Fatal("unlock left the lock")
	}
	// someone else's lock replaced ours (removed by hand, then re-taken):
	// unlock leaves it
	LockRefresh = time.Hour
	un, err = Lock(m)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := json.Marshal(LockInfo{PID: 4242, Host: "other", Time: time.Now().UTC()})
	os.WriteFile(LockPath(m), other, 0o644)
	un()
	if li := ReadLock(m); li == nil || li.PID != 4242 {
		t.Fatalf("unlock removed or overwrote another holder's lock: %+v", li)
	}
}
