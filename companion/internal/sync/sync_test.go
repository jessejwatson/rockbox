// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	gosync "sync"
	"syscall"
	"testing"

	"quaver/internal/art"
	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/fakesub"
	"quaver/internal/playlist"
	"quaver/internal/tags"
)

type env struct {
	t    *testing.T
	srv  *fakesub.Server
	card string
	dev  *config.Device
	free uint64
}

func newEnv(t *testing.T) *env {
	s := fakesub.New()
	t.Cleanup(s.Close)
	card := t.TempDir()
	d := config.NewDevice("Test")
	d.Server, d.Username = s.URL, s.User
	d.Libraries = []string{"1"}
	d.Playlists = config.Playlists{Mode: "selected", Include: []string{"gym"}}
	d.ArtSize = 32
	d.EjectWhenDone = false
	d.ReserveMB = 1
	if err := d.Save(card); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, srv: s, card: card, dev: d, free: 1 << 40}
}

func (e *env) save() {
	if err := e.dev.Save(e.card); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) deps() Deps {
	return Deps{FreeSpace: func(string) (uint64, error) { return e.free, nil }, Notify: func(string, string) {}, Eject: func(string) error { return nil }}
}

func (e *env) sync(ctx context.Context) (*Result, error) {
	s, err := Open(ctx, e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if err := s.Prepare(ctx); err != nil {
		return nil, err
	}
	return s.Execute(ctx)
}

func (e *env) mustSync() *Result {
	e.t.Helper()
	r, err := e.sync(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) state() *device.State {
	st, err := device.LoadState(e.card)
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

func (e *env) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(e.card, rel))
	return err == nil
}

func (e *env) musicFiles() []string {
	var out []string
	filepath.Walk(filepath.Join(e.card, "Music"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			r, _ := filepath.Rel(e.card, p)
			out = append(out, filepath.ToSlash(r))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

const (
	pS1 = "Music/Alpha/First (2019)/01-01 Song s1.flac"
	pS2 = "Music/Alpha/First (2019)/01-02 Song s2.flac"
	pS3 = "Music/Beta/Second (2020)/01-01 Song s3.mp3"
	pS4 = "Music/Gamma/Third/01-01 Song s4.flac"
	pS5 = "Music/Delta/Fourth (2021)/01-01 Song s5.flac"
)

func TestFreshAndIncremental(t *testing.T) {
	e := newEnv(t)
	e.srv.Stars["s5"] = true
	os.WriteFile(filepath.Join(e.card, ".scrobbler.log"), []byte("#AUDIOSCROBBLER/1.1\n#TZ/UTC\nAlpha\tFirst\tSong s1\t1\t200\tL\t1700000000\t\n"), 0o644)
	r := e.mustSync()
	if r.Added != 5 || r.Failed != 0 || r.Scrobbles.Submitted != 1 {
		t.Fatalf("%+v", r)
	}
	for _, p := range []string{pS1, pS2, pS3, pS4, pS5, "Music/Alpha/First (2019)/01-01 Song s1.lrc",
		"Music/Alpha/First (2019)/cover.jpg", "Playlists/Gym.m3u8", "Playlists/Favourites.m3u8"} {
		if !e.exists(p) {
			t.Errorf("missing %s", p)
		}
	}
	b, _ := os.ReadFile(filepath.Join(e.card, pS1))
	if string(b) != string(fakesub.FileBytes("s1", 3000)) {
		t.Fatal("content mismatch")
	}
	fi, _ := os.Stat(filepath.Join(e.card, pS5))
	if !fi.ModTime().Equal(e.srv.SongByID("s5").Created) {
		t.Fatalf("mtime %v", fi.ModTime())
	}
	cover, _ := os.ReadFile(filepath.Join(e.card, "Music/Alpha/First (2019)/cover.jpg"))
	if art.IsProgressive(cover) || len(cover) == 0 {
		t.Fatal("cover not baseline")
	}
	gym, _ := os.ReadFile(filepath.Join(e.card, "Playlists/Gym.m3u8"))
	if i3, i4 := strings.Index(string(gym), "../"+pS3+"\n"), strings.Index(string(gym), "../"+pS4+"\n"); i3 < 0 || i4 < i3 {
		t.Fatal(string(gym))
	}
	fav, _ := playlist.Read(filepath.Join(e.card, "Playlists/Favourites.m3u8"))
	if len(fav) != 1 || fav[0] != pS5 {
		t.Fatal(fav)
	}
	st := e.state()
	if len(st.Songs) != 5 || st.Songs["s4"].Source != "playlist" || st.Songs["s5"].Source != "favourite" || st.LastSync.IsZero() {
		t.Fatalf("%+v", st)
	}
	if e.exists(".quaver/sync.lock") || e.exists(".quaver/tmp") {
		t.Fatal("lock or tmp left behind")
	}
	// incremental: nothing to do
	dl := e.srv.Downloads
	r = e.mustSync()
	if r.Added+r.Replaced+r.Removed != 0 || e.srv.Downloads != dl {
		t.Fatalf("incremental did work: %+v", r)
	}
	// server-side change: s2 grows -> replaced
	e.srv.SongByID("s2").Size = 4100
	r = e.mustSync()
	if r.Replaced != 1 || r.Added != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestRemovalLeavesUnmanaged(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	os.WriteFile(filepath.Join(e.card, "Music/Gamma/mine.txt"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(e.card, "Music/Other"), 0o755)
	os.WriteFile(filepath.Join(e.card, "Music/Other/own.mp3"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(e.card, "Playlists/Mine.m3u8"), []byte("#EXTM3U\n"), 0o644)
	e.dev.Playlists.Mode = "none"
	e.save()
	r := e.mustSync()
	if r.Removed != 1 {
		t.Fatalf("%+v", r)
	}
	if e.exists(pS4) || e.exists("Music/Gamma/Third") || e.exists("Playlists/Gym.m3u8") {
		t.Fatal("managed files not removed")
	}
	for _, p := range []string{"Music/Gamma/mine.txt", "Music/Other/own.mp3", "Playlists/Mine.m3u8", pS3} {
		if !e.exists(p) {
			t.Fatalf("%s removed", p)
		}
	}
}

func TestTranscodeProfileChange(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.dev.Transcode = config.Transcode{Format: "opus", Bitrate: 96, LosslessOnly: true}
	e.save()
	r := e.mustSync()
	if r.Replaced != 3 { // s1, s2, s4 are flac; s3 is mp3 and stays
		t.Fatalf("%+v", r)
	}
	op := strings.TrimSuffix(pS1, ".flac") + ".opus"
	if e.exists(pS1) || !e.exists(op) || !e.exists(pS3) {
		t.Fatal(e.musicFiles())
	}
	if ok, err := tags.HasBasic(filepath.Join(e.card, op), "opus"); !ok || err != nil {
		t.Fatal("tags not written after transcode", err)
	}
	if !e.exists(strings.TrimSuffix(pS1, ".flac") + ".lrc") {
		t.Fatal("lyrics lost on replace")
	}
	if st := e.state(); st.Songs["s1"].Profile != "opus-96" || st.TranscodeProfile != "opus-96-lossless-only" {
		t.Fatalf("%+v", st.Songs["s1"])
	}
}

func TestInterruptedResume(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	var mu gosync.Mutex
	n := 0
	var resumed map[string]bool // the songs asked for since the resume
	e.srv.OnFile = func(id string) bool {
		mu.Lock()
		defer mu.Unlock()
		if resumed != nil {
			resumed[id] = true
			return true
		}
		n++
		if n == 3 {
			cancel()
			return false
		}
		return true
	}
	if _, err := e.sync(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("want cancel, got %v", err)
	}
	if e.exists(".quaver/sync.lock") {
		t.Fatal("lock left after interrupt")
	}
	had := e.state().Songs
	partial := len(had)
	if partial >= 4 {
		t.Fatal("nothing was interrupted")
	}
	mu.Lock()
	resumed = map[string]bool{}
	mu.Unlock()
	r := e.mustSync()
	mu.Lock()
	defer mu.Unlock()
	// Which songs, not how many downloads: the server may still be handling
	// a download the interrupt cancelled, of a song that's missing (B1-T73).
	if len(e.state().Songs) != 4 || r.Added != 4-partial || len(resumed) != 4-partial {
		t.Fatalf("resume: partial %d, %+v, asked for %v", partial, r, resumed)
	}
	for id := range had {
		if resumed[id] {
			t.Errorf("%s was on the card and downloaded again", id)
		}
	}
}

func TestNotEnoughSpace(t *testing.T) {
	e := newEnv(t)
	e.free = 1<<20 + 100 // reserve is 1 MB
	_, err := e.sync(context.Background())
	if !errors.Is(err, ErrNoSpace) {
		t.Fatalf("want ErrNoSpace, got %v", err)
	}
	if e.exists("Music") || e.exists(".quaver/state.json") || e.exists(".quaver/sync.lock") {
		t.Fatal("card changed despite no space")
	}
}

func TestFillRotation(t *testing.T) {
	e := newEnv(t)
	e.dev.Playlists.Mode = "none"
	e.dev.Fill = config.Fill{Enabled: true, Source: "random", MaxGB: 7500.0 / (1 << 30)} // one album fits
	e.save()
	fillAlbums := func() string {
		var al []string
		for _, s := range e.state().Songs {
			if s.Source == "fill" {
				al = append(al, s.AlbumID)
			}
		}
		if len(al) != 1 {
			t.Fatalf("want one fill album, got %v", al)
		}
		return al[0]
	}
	e.mustSync()
	a1 := fillAlbums()
	e.mustSync()
	a2 := fillAlbums()
	if a1 == a2 {
		t.Fatal("fill did not rotate")
	}
	// selected songs never removed by fill
	if !e.exists(pS1) || !e.exists(pS3) {
		t.Fatal("selected songs removed")
	}
	// space for selected music only: fill dropped, sync still works
	e.free = 1<<20 + 12000 + 100
	os.RemoveAll(filepath.Join(e.card, "Music"))
	os.Remove(device.StatePath(e.card))
	os.Remove(config.BackupPath(device.StatePath(e.card))) // B1-T71: else read from it
	r := e.mustSync()
	if r.Added != 3 {
		t.Fatalf("%+v", r)
	}
}

func TestFavouritesTwoWay(t *testing.T) {
	e := newEnv(t)
	e.srv.Stars["s5"] = true
	e.mustSync()
	// device: add s1, remove s5; server: star s2
	playlist.Write(filepath.Join(e.card, "Playlists/Favourites.m3u8"), []playlist.Entry{{Path: pS1}})
	e.srv.Stars["s2"] = true
	r := e.mustSync()
	if r.Starred != 1 || r.Unstarred != 1 {
		t.Fatalf("%+v", r)
	}
	if !e.srv.Stars["s1"] || e.srv.Stars["s5"] || !e.srv.Stars["s2"] {
		t.Fatal(e.srv.Stars)
	}
	fav, _ := playlist.Read(filepath.Join(e.card, "Playlists/Favourites.m3u8"))
	if strings.Join(fav, ",") != pS1+","+pS2 {
		t.Fatal(fav)
	}
	if e.exists(pS5) {
		t.Fatal("unfavourited song that is not otherwise selected should be removed")
	}
}

func TestDryRun(t *testing.T) {
	e := newEnv(t)
	os.WriteFile(filepath.Join(e.card, "Playlists"), nil, 0o644)
	os.Remove(filepath.Join(e.card, "Playlists"))
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.Plan.Add) != 4 || !strings.Contains(s.Plan.Summary(), "Add: 4") {
		t.Fatal(s.Plan.Summary())
	}
	if _, err := s.Execute(context.Background()); err == nil {
		t.Fatal("dry run executed")
	}
	s.Close()
	ents, _ := os.ReadDir(e.card)
	if len(ents) != 1 || e.exists(".quaver/sync.lock") || e.exists(".quaver/state.json") || e.srv.Downloads != 0 {
		t.Fatal("dry run changed the card")
	}
}

func TestSecondSyncBlockedByLock(t *testing.T) {
	e := newEnv(t)
	un, _ := device.Lock(e.card)
	defer un()
	if _, err := e.sync(context.Background()); !errors.Is(err, device.ErrLocked) {
		t.Fatal(err)
	}
}

// fatRename acts like FAT drivers that refuse to rename over an existing
// file (fusefat on Linux does; the real failure on a card is EEXIST).
func fatRename(oldpath, newpath string) error {
	if _, err := os.Stat(newpath); err == nil {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EEXIST}
	}
	return os.Rename(oldpath, newpath)
}

// BRA-T04: on a card whose driver can't rename over a file, every save of
// state.json after the first failed (only logged mid-sync), so the next sync
// found the songs missing from state.json and planned them all again.
func TestStateSavedWhenRenameCannotReplace(t *testing.T) {
	config.Rename = fatRename
	t.Cleanup(func() { config.Rename = os.Rename })
	e := newEnv(t)
	r := e.mustSync()
	if r.Added != 4 || r.Failed != 0 {
		t.Fatalf("first sync: %+v", r)
	}
	if n := len(e.state().Songs); n != 4 {
		t.Fatalf("state.json has %d songs after the first sync, want 4", n)
	}
	assertPlansNothing(t, e)
	// a replaced song's file is renamed over the old one too
	e.srv.SongByID("s2").Size = 4100
	if r := e.mustSync(); r.Replaced != 1 || r.Failed != 0 {
		t.Fatalf("replace: %+v", r)
	}
}

// After a sync, a dry run of the same card plans nothing. Run the package's
// tests with TMPDIR on a FAT32 mount to check a real FAT driver.
func TestSecondDryRunPlansNothing(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	assertPlansNothing(t, e)
}

func assertPlansNothing(t *testing.T, e *env) {
	t.Helper()
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p := s.Plan; len(p.Add)+len(p.Replace)+len(p.Remove) != 0 {
		t.Fatalf("second plan is not empty:\n%s", p.Summary())
	}
}
