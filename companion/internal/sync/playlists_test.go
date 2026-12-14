// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"quaver/internal/playlist"
)

// B1-T13: playlist edits made on the player go back to the server. The
// helpers edit Playlists/*.m3u8 as the player does (apps/quaver_nowplaying.c).

// playerAdd appends a song to a playlist as Add to Playlist does, making
// the file (New Playlist…) if it isn't there.
func (e *env) playerAdd(file, song string) {
	e.t.Helper()
	p := filepath.Join(e.card, "Playlists", file)
	b, _ := os.ReadFile(p)
	if len(b) == 0 {
		b = []byte("#EXTM3U\n")
	} else if b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	b = append(b, "#EXTINF:200,Someone - "+filepath.Base(song)+"\n../"+song+"\n"...)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b, 0o666); err != nil {
		e.t.Fatal(err)
	}
}

// playerRemove takes a song and its #EXTINF out of a playlist.
func (e *env) playerRemove(file, song string) {
	e.t.Helper()
	p := filepath.Join(e.card, "Playlists", file)
	b, err := os.ReadFile(p)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	held := ""
	for _, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "#EXTINF"):
			held = l
		case l == "../"+song:
			held = ""
		default:
			if held != "" {
				out, held = append(out, held), ""
			}
			out = append(out, l)
		}
	}
	if err := os.WriteFile(p, []byte(strings.Join(out, "\n")+"\n"), 0o666); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) cardList(file string) []string {
	e.t.Helper()
	paths, err := playlist.Read(filepath.Join(e.card, "Playlists", file))
	if err != nil {
		e.t.Fatal(err)
	}
	return paths
}

func (e *env) serverList(name string) []string {
	e.srv.Mu.Lock()
	defer e.srv.Mu.Unlock()
	return slices.Clone(e.srv.Playlists[name])
}

// again syncs and checks it's a no-op: nothing sent, the same files.
func (e *env) again() {
	e.t.Helper()
	before := e.snapshot()
	calls := e.srv.Calls["updatePlaylist"] + e.srv.Calls["createPlaylist"]
	if r := e.mustSync(); r.Playlists != 0 {
		e.t.Fatalf("a second sync updated %d playlists", r.Playlists)
	}
	if n := e.srv.Calls["updatePlaylist"] + e.srv.Calls["createPlaylist"]; n != calls {
		e.t.Fatalf("a second sync sent %d playlist changes", n-calls)
	}
	if after := e.snapshot(); after != before {
		e.t.Fatalf("a second sync changed the playlists:\n%s\n---\n%s", before, after)
	}
}

func (e *env) snapshot() string {
	var b strings.Builder
	ents, _ := os.ReadDir(filepath.Join(e.card, "Playlists"))
	for _, x := range ents {
		c, _ := os.ReadFile(filepath.Join(e.card, "Playlists", x.Name()))
		b.WriteString(x.Name() + "\n" + string(c))
	}
	e.srv.Mu.Lock()
	j, _ := json.Marshal(e.srv.Playlists)
	e.srv.Mu.Unlock()
	return b.String() + string(j)
}

func TestPlaylistAddOnPlayer(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.playerAdd("Gym.m3u8", pS1)
	if r := e.mustSync(); r.Playlists != 1 {
		t.Fatalf("playlists updated %d", r.Playlists)
	}
	if got := e.serverList("Gym"); !slices.Equal(got, []string{"s3", "s4", "s1"}) {
		t.Fatalf("server: %v", got)
	}
	if got := e.cardList("Gym.m3u8"); !slices.Equal(got, []string{pS3, pS4, pS1}) {
		t.Fatalf("card: %v", got)
	}
	e.again()
}

func TestPlaylistRemoveOnPlayer(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.playerRemove("Gym.m3u8", pS3)
	if got := e.cardList("Gym.m3u8"); !slices.Equal(got, []string{pS4}) {
		t.Fatalf("the helper: %v", got)
	}
	if r := e.mustSync(); r.Playlists != 1 {
		t.Fatalf("playlists updated %d", r.Playlists)
	}
	if got := e.serverList("Gym"); !slices.Equal(got, []string{"s4"}) {
		t.Fatalf("server: %v", got)
	}
	e.again()
}

func TestPlaylistNewOnPlayer(t *testing.T) {
	e := newEnv(t) // syncs only the selected playlist Gym
	e.mustSync()
	e.playerAdd("Road Trip.m3u8", pS2)
	e.playerAdd("Road Trip.m3u8", pS1)
	e.playerAdd("Road Trip.m3u8", "Music/Not/On the card.flac") // logged, left out
	e.playerAdd("Nothing.m3u8", "Music/Not/On the card.flac")   // nothing synced: not created
	if r := e.mustSync(); r.Playlists != 1 {
		t.Fatalf("playlists updated %d", r.Playlists)
	}
	if got := e.serverList("Road Trip"); !slices.Equal(got, []string{"s2", "s1"}) {
		t.Fatalf("server: %v", got)
	}
	if _, ok := e.srv.Playlists["Nothing"]; ok {
		t.Fatal("a playlist with no synced songs was created")
	}
	if got := e.cardList("Road Trip.m3u8"); !slices.Equal(got, []string{pS2, pS1}) {
		t.Fatalf("card: %v", got)
	}
	b := e.state().PlaylistBases["pl-Road Trip"]
	if !b.Created || b.File != "Road Trip.m3u8" || !slices.Equal(b.Songs, []string{"s2", "s1"}) {
		t.Fatalf("base: %+v", b)
	}
	e.again()
	// tracked from then on, though it isn't selected: edits go back too
	e.playerRemove("Road Trip.m3u8", pS2)
	e.mustSync()
	if got := e.serverList("Road Trip"); !slices.Equal(got, []string{"s1"}) {
		t.Fatalf("server after a later edit: %v", got)
	}
	if e.srv.Calls["createPlaylist"] != 1 {
		t.Fatalf("createPlaylist called %d times", e.srv.Calls["createPlaylist"])
	}
	e.again()
}

// The player and the server both change a playlist between syncs: neither
// side's edits are lost; the order is the server's, the player's additions
// at the end.
func TestPlaylistBothEdit(t *testing.T) {
	e := newEnv(t)
	e.srv.Playlists["Gym"] = []string{"s3", "s4", "s5"}
	e.mustSync()
	e.playerAdd("Gym.m3u8", pS1)
	e.playerRemove("Gym.m3u8", pS3)
	e.srv.Mu.Lock()
	e.srv.Playlists["Gym"] = []string{"s5", "s3", "s4", "s2"} // reordered, s2 added
	e.srv.Mu.Unlock()
	e.mustSync()
	want := []string{"s5", "s4", "s2", "s1"}
	if got := e.serverList("Gym"); !slices.Equal(got, want) {
		t.Fatalf("server: %v, want %v", got, want)
	}
	if got := e.cardList("Gym.m3u8"); !slices.Equal(got, []string{pS5, pS4, pS2, pS1}) {
		t.Fatalf("card: %v", got)
	}
	e.again()
	// a conflict: the player removes a song the server removed too, and
	// adds one the server removed since: the server wins for what it removed
	e.playerRemove("Gym.m3u8", pS4)
	e.srv.Mu.Lock()
	e.srv.Playlists["Gym"] = []string{"s5", "s2", "s1"}
	e.srv.Mu.Unlock()
	e.mustSync()
	if got := e.serverList("Gym"); !slices.Equal(got, []string{"s5", "s2", "s1"}) {
		t.Fatalf("server after the conflict: %v", got)
	}
	e.again()
}

// A card synced before B1-T13 has no base: its first sync takes nothing
// missing from the card's file as removed (here s4, as if it had never
// fitted on the card), but sends what the player added.
func TestPlaylistFirstSyncWithoutBase(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	sp := filepath.Join(e.card, ".quaver", "state.json")
	b, err := os.ReadFile(sp)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	json.Unmarshal(b, &raw)
	if _, ok := raw["playlist_bases"]; !ok {
		t.Fatal("no playlist_bases in state.json")
	}
	delete(raw, "playlist_bases") // a state file from before B1-T13
	b, _ = json.Marshal(raw)
	os.WriteFile(sp, b, 0o644)
	if st := e.state(); st.PlaylistBases == nil || len(st.PlaylistBases) != 0 {
		t.Fatalf("old state loads with bases %v", st.PlaylistBases)
	}
	e.playerRemove("Gym.m3u8", pS4)
	e.playerAdd("Gym.m3u8", pS1)
	e.mustSync()
	if got := e.serverList("Gym"); !slices.Equal(got, []string{"s3", "s4", "s1"}) {
		t.Fatalf("server: %v", got)
	}
	if got := e.state().PlaylistBases["pl-Gym"].Songs; !slices.Equal(got, []string{"s3", "s4", "s1"}) {
		t.Fatalf("base seeded: %v", got)
	}
	e.again()
}

// A dry run sends nothing and changes nothing.
func TestPlaylistDryRun(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.playerAdd("Gym.m3u8", pS1)
	e.playerAdd("New.m3u8", pS1)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Result.Playlists != 2 {
		t.Fatalf("a dry run counted %d playlists", s.Result.Playlists)
	}
	if e.srv.Calls["updatePlaylist"]+e.srv.Calls["createPlaylist"] != 0 || len(e.serverList("Gym")) != 2 {
		t.Fatal("a dry run sent playlist changes")
	}
}

// The server refuses a playlist edit (the user doesn't own the playlist):
// the sync stops with a server problem that names the playlist, and the
// card's file keeps the player's edits for the next try.
func TestPlaylistEditRefused(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.playerAdd("Gym.m3u8", pS1)
	before, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "Gym.m3u8"))
	e.srv.NotOwner = true
	_, err := e.sync(context.Background())
	p := ProblemOf(err)
	if p == nil || p.Cause != CauseServer || !strings.Contains(p.Message, "“Gym”") || !strings.Contains(p.Next, "Playlists/Gym.m3u8") {
		t.Fatalf("err %v, problem %+v", err, p)
	}
	var pe *PlaylistError
	if !errors.As(err, &pe) || pe.Name != "Gym" {
		t.Fatalf("not a playlist error: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "Gym.m3u8")); !bytes.Equal(after, before) {
		t.Fatal("the player's edits were overwritten")
	}
	e.srv.NotOwner = false
	e.mustSync()
	if got := e.serverList("Gym"); !slices.Equal(got, []string{"s3", "s4", "s1"}) {
		t.Fatalf("server after the retry: %v", got)
	}
}
