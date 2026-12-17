// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/briefing"
	"quaver/internal/briefing/after"
	"quaver/internal/device"
)

// fillCard puts two albums and a playlist on the fixture's card.
func fillCard(t *testing.T, card string) {
	t.Helper()
	st, _, err := device.LoadStateFrom(card)
	if err != nil {
		t.Fatal(err)
	}
	st.Songs = map[string]device.SongState{}
	for i, p := range []string{"Music/Bach/Cello Suites/01 Prelude.mp3", "Music/Bach/Cello Suites/02 Allemande.mp3",
		"Music/Khruangbin/Mordechai/01 First Class.mp3", "Music/Khruangbin/Mordechai/02 Time.mp3"} {
		parts := strings.Split(p, "/")
		os.MkdirAll(filepath.Join(card, filepath.Dir(p)), 0o755)
		os.WriteFile(filepath.Join(card, p), []byte("x"), 0o644)
		st.Songs[string(rune('a'+i))] = device.SongState{Path: p, Artist: parts[1], Album: parts[2], AlbumID: parts[2],
			Title: strings.TrimSuffix(parts[3][3:], ".mp3")}
	}
	if err := st.Save(card); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(card, "Playlists"), 0o755)
	os.WriteFile(filepath.Join(card, "Playlists", "Morning.m3u8"), []byte("/Music/Khruangbin/Mordechai/02 Time.mp3\n"), 0o644)
	os.WriteFile(filepath.Join(card, "Playlists", "Road trip.m3u8"), []byte("/Music/Bach/Cello Suites/01 Prelude.mp3\n"), 0o644)
}

// clearText empties the text prompt on top.
func clearText(m *Model) {
	for range 40 {
		m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
}

func afterOf(t *testing.T, c *briefing.Config) after.Settings {
	t.Helper()
	a, err := after.Load(c)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// DB-T12, After the briefing: the mode, who picks, the rules (several
// lines), the length, a playlist from the card's, and Preview pick.
func TestBriefingAfter(t *testing.T) {
	m, f := newBriefingModel(t)
	fillCard(t, f.card)
	toRow(t, m, "Then play")
	if v := plain(m.View()); !strings.Contains(v, "nothing  the player stops after it") || strings.Contains(v, "Preview pick") {
		t.Fatal(v)
	}
	bpress(t, m, "space") // music
	v := plain(m.View())
	for _, want := range []string{"music from the card", "Picked by", "AI  the writer isn't AI, so the rules pick", "Rules", "Length", "one album", "Preview pick"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q:\n%s", want, v)
		}
	}
	toRow(t, m, "Length")
	bpress(t, m, "right")
	if !strings.Contains(plain(m.View()), "2 albums") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "enter")
	clearText(m)
	typeText(t, m, "a fortnight")
	bpress(t, m, "enter")
	if !strings.Contains(plain(m.View()), `length "a fortnight"`) {
		t.Fatal(plain(m.View()))
	}
	clearText(m)
	typeText(t, m, "45 minutes")
	bpress(t, m, "enter")
	if !strings.Contains(plain(m.View()), "about 45 minutes") {
		t.Fatal(plain(m.View()))
	}

	// the rules: several lines, ctrl+s keeps them and saves
	toRow(t, m, "Rules")
	bpress(t, m, "enter")
	typeText(t, m, "Upbeat on weekdays.")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	typeText(t, m, "Never Christmas music outside December.")
	capture(t, m, "11-after-rules")
	bpress(t, m, "ctrl+s")
	a := afterOf(t, loadBriefing(t))
	if a.Mode != after.ModeMusic || a.Length != "45 minutes" || a.Rules != "Upbeat on weekdays.\nNever Christmas music outside December." {
		t.Fatalf("%+v", a)
	}
	v = capture(t, m, "12-after-music")
	if !strings.Contains(v, "Upbeat on weekdays. Never Christmas") || !strings.Contains(v, "(2 lines)") ||
		!strings.Contains(v, "for the AI: not followed by the rules") {
		t.Fatal(v)
	}

	// Preview pick: the rules, because the writer isn't AI
	toRow(t, m, "Preview pick")
	bpress(t, m, "enter")
	v = capture(t, m, "13-preview-pick")
	if !strings.Contains(v, "Up next: ") || !strings.Contains(v, "Picked by the rules: the writer isn't AI.") ||
		!strings.Contains(v, "/Music/") || !strings.Contains(v, "Nothing is written to the card") {
		t.Fatal(v)
	}
	if _, err := os.Stat(filepath.Join(f.card, after.File)); err == nil {
		t.Fatal("the preview wrote the pick")
	}
	bpress(t, m, "esc")

	// AI picks, the rules asked for instead
	toRow(t, m, "Picked by")
	bpress(t, m, "space")
	if !strings.Contains(plain(m.View()), "rules  the album played least lately") {
		t.Fatal(plain(m.View()))
	}

	// a podcast, then a playlist chosen from the card's
	toRow(t, m, "Then play")
	bpress(t, m, "right")
	if v := plain(m.View()); !strings.Contains(v, "a podcast episode") || !strings.Contains(v, "the newest unplayed episode") ||
		!strings.Contains(v, "episodes for about 45 minutes") {
		t.Fatal(v)
	}
	bpress(t, m, "right")
	if v := plain(m.View()); !strings.Contains(v, "not chosen: enter to choose") || strings.Contains(v, "Picked by") || strings.Contains(v, "Rules") {
		t.Fatal(v)
	}
	toRow(t, m, "Playlist")
	bpress(t, m, "enter")
	v = capture(t, m, "14-after-playlist")
	if !strings.Contains(v, "Morning") || !strings.Contains(v, "Road trip") {
		t.Fatal(v)
	}
	bpress(t, m, "down", "enter")
	toRow(t, m, "Length")
	bpress(t, m, "enter")
	clearText(m)
	bpress(t, m, "enter") // the default: the whole playlist
	if v := plain(m.View()); !strings.Contains(v, "Road trip") || !strings.Contains(v, "the whole playlist") {
		t.Fatal(v)
	}

	// saved with the reload-and-merge: a change made meanwhile is kept
	disk := loadBriefing(t)
	disk.Profile.Name = "Sam"
	if err := disk.Save(); err != nil {
		t.Fatal(err)
	}
	bpress(t, m, "w")
	c := loadBriefing(t)
	a = afterOf(t, c)
	if a.Mode != after.ModePlaylist || a.Playlist != "Road trip" || a.Length != "" || a.Pick != "rules" ||
		!strings.HasPrefix(a.Rules, "Upbeat") || c.Profile.Name != "Sam" {
		t.Fatalf("%+v %q", a, c.Profile.Name)
	}
	toRow(t, m, "Preview pick")
	bpress(t, m, "enter")
	if v := plain(m.View()); !strings.Contains(v, "Up next: the playlist Road trip") || !strings.Contains(v, "Cello Suites/01 Prelude.mp3") {
		t.Fatal(v)
	}
	bpress(t, m, "esc")

	// none: the rest is kept in the file for next time
	toRow(t, m, "Then play")
	bpress(t, m, "right")
	bpress(t, m, "w")
	if a := afterOf(t, loadBriefing(t)); a.Mode != after.ModeNone || a.Playlist != "Road trip" {
		t.Fatalf("%+v", a)
	}
}

// Preview pick with no card plugged in says so; a playlist can be typed.
func TestBriefingAfterNoCard(t *testing.T) {
	m, f := newBriefingModel(t)
	f.env.Roots = func() []string { return nil }
	toRow(t, m, "Then play")
	bpress(t, m, "left") // playlist
	toRow(t, m, "Playlist")
	bpress(t, m, "enter")
	if v := plain(m.View()); !strings.Contains(v, "plug in a card") || !strings.Contains(v, "n types a name") {
		t.Fatal(v)
	}
	bpress(t, m, "n")
	typeText(t, m, "Morning")
	bpress(t, m, "enter")
	if _, ok := m.top().(*briefingScreen); !ok {
		t.Fatalf("on %T", m.top())
	}
	toRow(t, m, "Preview pick")
	bpress(t, m, "enter")
	if v := plain(m.View()); !strings.Contains(v, "plug in a card: the pick is made from what's on it") {
		t.Fatal(v)
	}
	bpress(t, m, "esc", "w")
	if a := afterOf(t, loadBriefing(t)); a.Mode != after.ModePlaylist || a.Playlist != "Morning" {
		t.Fatalf("%+v", a)
	}
}

// DB-T12, the schedule: off or a time (←/→ by the quarter hour, enter to
// type one), the days, the next run, and that it stays on this computer.
func TestBriefingSchedule(t *testing.T) {
	cfg := briefing.DefaultConfig()
	cfg.Timezone = "UTC"
	t.Setenv("QUAVER_LOG_DIR", t.TempDir()) // as the fixture, before it's made
	m, f := newBriefingModel(t)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	bpress(t, m, "esc", "b")                                                              // open it again, with the zone
	f.env.Now = func() time.Time { return time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC) } // a Thursday
	toRow(t, m, "Scheduled run")
	if v := plain(m.View()); !strings.Contains(v, "off  only when syncing") || strings.Contains(v, "Next run") {
		t.Fatal(v)
	}
	bpress(t, m, "space")
	if v := plain(m.View()); !strings.Contains(v, "none: the briefing is off") {
		t.Fatal(v)
	}
	toRow(t, m, "Make one when syncing")
	bpress(t, m, "space")
	toRow(t, m, "Scheduled run")
	v := plain(m.View())
	for _, want := range []string{"06:00", "On days", "every day", "Next run", "Fri 18 Dec 06:00  (in 23h 0m)",
		"The schedule is in this computer's profile: another computer uses it only if you enable it there.", "The agent makes it, and it isn't running"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q:\n%s", want, v)
		}
	}
	bpress(t, m, "right")
	if !strings.Contains(plain(m.View()), "06:15") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "left", "left")
	if !strings.Contains(plain(m.View()), "05:45") {
		t.Fatal(plain(m.View()))
	}
	bpress(t, m, "enter")
	clearText(m)
	typeText(t, m, "25:00")
	bpress(t, m, "enter")
	if !strings.Contains(plain(m.View()), "a time like 05:30, or off") {
		t.Fatal(plain(m.View()))
	}
	clearText(m)
	typeText(t, m, "5:30")
	bpress(t, m, "enter")

	toRow(t, m, "On days")
	bpress(t, m, "right")
	if v := plain(m.View()); !strings.Contains(v, "weekdays (mon–fri)") || !strings.Contains(v, "Fri 18 Dec 05:30") {
		t.Fatal(v)
	}
	bpress(t, m, "right")
	if v := plain(m.View()); !strings.Contains(v, "weekends (sat, sun)") || !strings.Contains(v, "Sat 19 Dec 05:30  (in 1d 22h)") {
		t.Fatal(v)
	}
	bpress(t, m, "enter")
	clearText(m)
	typeText(t, m, "funday")
	bpress(t, m, "enter")
	if !strings.Contains(plain(m.View()), "days are mon, tue") {
		t.Fatal(plain(m.View()))
	}
	clearText(m)
	typeText(t, m, "mon,wed")
	bpress(t, m, "enter")
	v = capture(t, m, "15-schedule")
	if !strings.Contains(v, "mon, wed") || !strings.Contains(v, "Mon 21 Dec 05:30  (in 3d 22h)") {
		t.Fatal(v)
	}

	// off and on again: the days come back
	toRow(t, m, "Scheduled run")
	bpress(t, m, "space")
	if v := plain(m.View()); !strings.Contains(v, "off  only when syncing") || strings.Contains(v, "On days") {
		t.Fatal(v)
	}
	bpress(t, m, "space", "enter")
	clearText(m)
	typeText(t, m, "05:30")
	bpress(t, m, "enter")
	bpress(t, m, "w")
	sc, err := loadBriefing(t).ScheduleOf()
	if err != nil || sc.At != "05:30" || strings.Join(sc.Days, ",") != "mon,wed" {
		t.Fatalf("%+v %v", sc, err)
	}

	// with the agent running, no warning
	f.env.AgentRunning = func() bool { return true }
	if v := plain(m.View()); strings.Contains(v, "isn't running") {
		t.Fatal(v)
	}
	// off: saved as no schedule
	toRow(t, m, "Scheduled run")
	bpress(t, m, "enter")
	clearText(m)
	typeText(t, m, "off")
	bpress(t, m, "enter", "w")
	if sc, err := loadBriefing(t).ScheduleOf(); err != nil || sc.On() || loadBriefing(t).Schedule != nil {
		t.Fatalf("%+v %v", sc, err)
	}
}
