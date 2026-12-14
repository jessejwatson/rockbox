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

	"quaver/internal/config"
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

func refuses(names ...string) func(string) int {
	return func(n string) int {
		if slices.Contains(names, n) {
			return 50
		}
		return 0
	}
}

// The server won't let the user edit a playlist (it isn't theirs): only
// that playlist is skipped. Its file keeps the player's edits and its base
// stays; the rest of the sync finishes, with a warning in the result and
// the status; each later sync tries again.
func TestPlaylistNotYours(t *testing.T) {
	e := newEnv(t)
	e.dev.Playlists = config.Playlists{Mode: "all"}
	e.save()
	e.srv.Playlists["Chill"] = []string{"s2"}
	e.srv.Stars["s5"] = true // s5 is on the card only as a favourite
	e.mustSync()
	gymBase := e.state().PlaylistBases["pl-Gym"]
	e.playerAdd("Gym.m3u8", pS1)
	e.playerAdd("Gym.m3u8", pS5)
	e.playerRemove("Gym.m3u8", pS4) // s4 is only on the card for Gym
	e.playerAdd("Chill.m3u8", pS1)
	e.playerAdd("Mine.m3u8", pS3)
	e.playerAdd("Theirs.m3u8", pS3)
	before, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "Gym.m3u8"))
	theirs, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "Theirs.m3u8"))
	e.srv.PlaylistError = refuses("Gym", "Theirs")
	e.srv.Mu.Lock()
	e.srv.Playlists["Gym"] = []string{"s3", "s4", "s2"} // changed on the server too
	delete(e.srv.Stars, "s5")                           // nothing else wants s5 now
	e.srv.Mu.Unlock()

	r := e.mustSync() // not an error
	if r.Playlists != 2 {
		t.Fatalf("playlists updated %d, want 2 (Chill, Mine)", r.Playlists)
	}
	if got := e.serverList("Chill"); !slices.Equal(got, []string{"s2", "s1"}) {
		t.Fatalf("the other playlist: %v", got)
	}
	if got := e.serverList("Mine"); !slices.Equal(got, []string{"s3"}) {
		t.Fatalf("the new playlist: %v", got)
	}
	if after, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "Gym.m3u8")); !bytes.Equal(after, before) {
		t.Fatalf("the refused playlist's file was rewritten:\n%s", after)
	}
	if after, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "Theirs.m3u8")); !bytes.Equal(after, theirs) {
		t.Fatal("the refused new playlist's file was changed")
	}
	st := e.state()
	if b := st.PlaylistBases["pl-Gym"]; !slices.Equal(b.Songs, gymBase.Songs) || b.File != gymBase.File {
		t.Fatalf("base changed: %+v, was %+v", b, gymBase)
	}
	if _, ok := st.Songs["s5"]; !ok || !e.exists(pS5) {
		t.Fatal("a song in the refused playlist's file was removed from the card")
	}
	if len(r.Warnings) != 2 {
		t.Fatalf("warnings: %+v", r.Warnings)
	}
	w := r.Warnings[0]
	if w.Cause != CauseServer || w.Summary() != "Server problem: the server won't let you edit 'Gym' (it isn't yours). Your changes are kept on the player. Make the playlist yours in the server to send them; each sync tries again." {
		t.Fatalf("warning: %s", w.Summary())
	}
	if !strings.Contains(r.Warnings[1].Message, "'Theirs'") {
		t.Fatalf("second warning: %+v", r.Warnings[1])
	}
	status, _ := ReadStatus(e.dev.ID)
	if out := status.Outcome(); !strings.Contains(out, "\nWarning: Server problem: the server won't let you edit 'Gym' (it isn't yours). Your changes are kept on the player.") {
		t.Fatalf("status outcome:\n%s", out)
	}

	// still refused: the same again, nothing lost
	r = e.mustSync()
	if len(r.Warnings) != 2 || r.Playlists != 0 {
		t.Fatalf("second sync: %d warnings, %d playlists", len(r.Warnings), r.Playlists)
	}
	if after, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "Gym.m3u8")); !bytes.Equal(after, before) {
		t.Fatal("the refused playlist's file was rewritten by the next sync")
	}
	// allowed again: the edits go through, merged with the server's
	e.srv.PlaylistError = nil
	r = e.mustSync()
	if len(r.Warnings) != 0 || r.Playlists != 2 {
		t.Fatalf("after it's allowed: %d warnings, %d playlists", len(r.Warnings), r.Playlists)
	}
	if got := e.serverList("Gym"); !slices.Equal(got, []string{"s3", "s2", "s1", "s5"}) {
		t.Fatalf("Gym after the retry: %v", got)
	}
	if got := e.serverList("Theirs"); !slices.Equal(got, []string{"s3"}) {
		t.Fatalf("Theirs after the retry: %v", got)
	}
	if got := e.cardList("Gym.m3u8"); !slices.Equal(got, []string{pS3, pS2, pS1, pS5}) {
		t.Fatalf("Gym on the card: %v", got)
	}
	e.again()
}

// Another server error for a playlist edit stops the sync before the
// files are rewritten, with a server problem naming the playlist.
func TestPlaylistEditFails(t *testing.T) {
	e := newEnv(t)
	e.mustSync()
	e.playerAdd("Gym.m3u8", pS1)
	before, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "Gym.m3u8"))
	e.srv.PlaylistError = func(string) int { return 10 }
	_, err := e.sync(context.Background())
	p := ProblemOf(err)
	if p == nil || p.Cause != CauseServer || !strings.Contains(p.Message, "'Gym'") || !strings.Contains(p.Next, "Playlists/Gym.m3u8") {
		t.Fatalf("err %v, problem %+v", err, p)
	}
	var pe *PlaylistError
	if !errors.As(err, &pe) || pe.Name != "Gym" {
		t.Fatalf("not a playlist error: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(e.card, "Playlists", "Gym.m3u8")); !bytes.Equal(after, before) {
		t.Fatal("the player's edits were overwritten")
	}
	e.srv.PlaylistError = nil
	e.mustSync()
	if got := e.serverList("Gym"); !slices.Equal(got, []string{"s3", "s4", "s1"}) {
		t.Fatalf("server after the retry: %v", got)
	}
}

// A sync that finished with a warning says so in the notification
// (B1-T18): the first warning, and how many more.
func TestNotificationShowsWarnings(t *testing.T) {
	e := newEnv(t)
	var title, body string
	deps := e.deps()
	deps.Notify = func(t, b string) { title, body = t, b }
	s, err := Open(context.Background(), e.card, e.srv.Client(), deps, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	gym := &Problem{Cause: CauseServer, Message: "the server won't let you edit 'Gym' (it isn't yours)",
		Next: "Your changes are kept on the player."}
	other := &Problem{Cause: CauseCard, Message: "1 song liked on the player isn't one Quaver synced, so it can't be starred",
		Next: "They stay liked on the player."}

	s.Finish(true, &Result{Warnings: []*Problem{gym}}, nil)
	if title != "Quaver sync done, with a warning" || body != "Test: "+gym.Summary() {
		t.Fatalf("one warning: %q / %q", title, body)
	}
	s.Finish(true, &Result{Warnings: []*Problem{gym, other}}, nil)
	if body != "Test: "+gym.Summary()+" (and 1 more warning)" {
		t.Fatalf("two warnings: %q", body)
	}
	failed := &Problem{Cause: CauseServer, Message: "the server returned an error (HTTP 500)", Count: 1, Next: "Check its log."}
	s.Finish(true, &Result{Failed: 1, Problems: []*Problem{failed}, Warnings: []*Problem{gym}}, nil)
	if title != "Quaver sync done, 1 failed" || body != "Test: "+failed.Summary()+" (and 1 warning)" {
		t.Fatalf("failed and a warning: %q / %q", title, body)
	}
	s.Finish(true, &Result{}, nil)
	if title != "Quaver sync done" || strings.Contains(body, "warning") {
		t.Fatalf("no warning: %q / %q", title, body)
	}
}
