// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/kids"
	"quaver/internal/known"
	"quaver/internal/sounds"
)

// soundEnv is a card with Sounds on, short loops and an own folder.
func soundEnv(t *testing.T) (e *env, own string) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_CACHE_DIR", t.TempDir())
	old := sounds.Seconds
	sounds.Seconds = 5
	t.Cleanup(func() { sounds.Seconds = old })
	own = t.TempDir()
	setFolder(t, own)
	e = newEnv(t)
	e.dev.Sounds = config.DeviceSounds{Enabled: true, Items: sounds.Default()}
	e.save()
	return e, own
}

func setFolder(t *testing.T, dir string) {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Sounds.ExtraDir = dir
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, p, text string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e *env) soundFiles() []string {
	es, _ := os.ReadDir(filepath.Join(e.card, "Sounds"))
	var out []string
	for _, x := range es {
		out = append(out, x.Name())
	}
	return out
}

func (e *env) wantSounds(want ...string) {
	e.t.Helper()
	if got := e.soundFiles(); !slices.Equal(got, want) {
		e.t.Fatalf("in /Sounds:\n%q, want\n%q", got, want)
	}
}

func TestSoundsAreOffByDefault(t *testing.T) {
	e, _ := soundEnv(t)
	e.dev.Sounds = config.NewDevice("x").Sounds
	e.save()
	if r := e.mustSync(); e.exists("Sounds") || r.Sounds != 0 {
		t.Fatal("sounds on the card without being turned on")
	}
}

// A sync puts the chosen sounds on the card as they are in the cache, the
// next copies nothing, and the ones unticked go, with nothing else touched.
func TestSyncSounds(t *testing.T) {
	e, own := soundEnv(t)
	put(t, filepath.Join(own, "My rain.mp3"), "rain")
	put(t, filepath.Join(own, "notes.txt"), "not a sound")
	put(t, filepath.Join(own, "._My rain.mp3"), "macOS's")
	r := e.mustSync()
	noises := []string{"01 Brown noise.flac", "02 Pink noise.flac", "03 White noise.flac", "04 Fan.flac"}
	e.wantSounds(append(noises, "50 My rain.mp3", "credits.txt")...)
	if r.Sounds != 5 || len(r.Warnings) > 0 {
		t.Fatalf("%d sounds, warnings %v", r.Sounds, r.Warnings)
	}
	all, _ := sounds.List(own)
	for _, s := range all {
		if s.Group == sounds.Nature { // not chosen, and File would download it
			continue
		}
		p, _ := s.File(context.Background(), nil)
		a, _ := os.ReadFile(p)
		if b, err := os.ReadFile(filepath.Join(e.card, SoundPath(s))); err != nil || !bytes.Equal(a, b) {
			t.Errorf("%s on the card isn't the cached file (%v)", s.Name, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(e.card, "Sounds/credits.txt")); string(b) != "About Sounds\nQuaver\n\nBrown noise: Made by Quaver\nPink noise: Made by Quaver\n"+
		"White noise: Made by Quaver\nFan: Made by Quaver\nMy rain: Your own file\n" {
		t.Errorf("credits.txt:\n%s", b)
	}
	if r := e.mustSync(); r.Sounds != 0 || r.SoundsRemoved != 0 {
		t.Fatalf("a second sync: %s", r)
	}

	put(t, filepath.Join(e.card, "Sounds", "mine.flac"), "put there by hand")
	e.dev.Sounds.Items = []string{"pink"}
	e.save()
	if r := e.mustSync(); r.SoundsRemoved != 4 || r.Sounds != 0 {
		t.Fatalf("unticked: %s", r)
	}
	e.wantSounds("02 Pink noise.flac", "credits.txt", "mine.flac")
	if b, _ := os.ReadFile(filepath.Join(e.card, "Sounds/credits.txt")); string(b) != "About Sounds\nQuaver\n\nPink noise: Made by Quaver\n" {
		t.Errorf("credits.txt:\n%s", b)
	}

	e.dev.Sounds.Enabled = false
	e.save()
	e.mustSync()
	e.wantSounds("mine.flac")
	os.Remove(filepath.Join(e.card, "Sounds", "mine.flac"))
	e.dev.Sounds.Enabled = true
	e.save()
	e.mustSync()
	e.wantSounds("02 Pink noise.flac", "credits.txt")
	e.dev.Sounds.Enabled = false
	e.save()
	if e.mustSync(); e.exists("Sounds") || len(e.state().Sounds) > 0 {
		t.Error("an empty /Sounds is left")
	}
}

// What's in the person's folder follows it; another computer's sounds stay.
func TestSyncOwnSounds(t *testing.T) {
	e, own := soundEnv(t)
	e.dev.Sounds.Items = []string{sounds.AllYours}
	e.save()
	sea, rain := filepath.Join(own, "Sea.flac"), filepath.Join(own, "rain.mp3")
	put(t, sea, "sea")
	put(t, rain, "rain")
	e.mustSync()
	files := []string{"credits.txt"}
	e.wantSounds(append([]string{"50 Sea.flac", "50 rain.mp3"}, files...)...)

	// changed and deleted ones
	put(t, sea, "a longer sea")
	os.Remove(rain)
	if r := e.mustSync(); r.Sounds != 1 || r.SoundsRemoved != 1 {
		t.Fatalf("changed and deleted: %s", r)
	}
	e.wantSounds(append([]string{"50 Sea.flac"}, files...)...)
	if b, _ := os.ReadFile(filepath.Join(e.card, "Sounds/50 Sea.flac")); string(b) != "a longer sea" {
		t.Errorf("Sea is %q", b)
	}

	// a folder that can't be read (a disk not plugged in), or none
	for _, dir := range []string{filepath.Join(own, "gone"), ""} {
		setFolder(t, dir)
		e.mustSync()
		e.wantSounds(append([]string{"50 Sea.flac"}, files...)...)
	}

	// another computer's: neither replaced by this one's of the same name
	// nor removed because it isn't here
	setFolder(t, own)
	st := e.state()
	s := st.Sounds["yours:Sea.flac"]
	s.From = "another-mac"
	st.Sounds["yours:Sea.flac"] = s
	if err := st.Save(e.card); err != nil {
		t.Fatal(err)
	}
	put(t, sea, "this computer's sea")
	e.mustSync()
	if b, _ := os.ReadFile(filepath.Join(e.card, "Sounds/50 Sea.flac")); string(b) != "a longer sea" {
		t.Errorf("another computer's Sea became %q", b)
	}
	os.Remove(sea)
	e.mustSync()
	e.wantSounds(append([]string{"50 Sea.flac"}, files...)...)
	e.dev.Sounds.Items = nil // but unticked, it goes
	e.save()
	e.mustSync()
	if e.exists("Sounds") {
		t.Error("an unticked sound of another computer's is left")
	}
}

// Two names that are the same on the card both fit.
func TestSoundNamesThatClash(t *testing.T) {
	e, own := soundEnv(t)
	e.dev.Sounds.Items = []string{sounds.AllYours}
	e.save()
	put(t, filepath.Join(own, "a?b.flac"), "1")
	put(t, filepath.Join(own, "ab.flac"), "2")
	e.mustSync()
	if n := len(e.soundFiles()); n != 3 {
		t.Fatalf("%q", e.soundFiles())
	}
	if r := e.mustSync(); r.Sounds != 0 {
		t.Fatalf("copied again: %s", r)
	}
}

// A sound deleted from the card comes back; one that can't be had is a
// warning, and the music still syncs.
func TestSoundMissingOrFailing(t *testing.T) {
	e, own := soundEnv(t)
	e.dev.Sounds.Items = []string{"brown", sounds.AllYours}
	e.save()
	e.mustSync()
	os.Remove(filepath.Join(e.card, "Sounds/01 Brown noise.flac"))
	if r := e.mustSync(); r.Sounds != 1 || !e.exists("Sounds/01 Brown noise.flac") {
		t.Fatalf("not put back: %s", r)
	}

	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	put(t, filepath.Join(own, "x.wav"), "x")
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Plan.AddBytes < 1 || len(s.Plan.SoundsAdd) != 1 || !strings.Contains(s.Plan.Summary(), "Sounds: 2   Add: 1   Remove: 0") {
		t.Fatalf("plan: %+v\n%s", s.Plan.SoundsAdd, s.Plan.Summary())
	}
	s.Plan.SoundsAdd[0].File = func(context.Context, func(done, total int64)) (string, error) { return "", errors.New("no such luck") }
	r, err := s.Execute(context.Background())
	if err != nil || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Message, "x isn't on the card: no such luck") {
		t.Fatalf("%v, warnings %+v", err, r.Warnings)
	}
}

// Sounds that don't fit stop the sync before it starts, as music does.
func TestSoundsCountForSpace(t *testing.T) {
	e, _ := soundEnv(t)
	e.mustSync() // the music and the noises are there
	e.dev.Sounds.Items = nil
	e.save()
	e.mustSync()
	e.dev.Sounds.Items = []string{"brown"}
	e.save()
	e.free = 1<<20 + 1000
	if _, err := e.sync(context.Background()); !errors.Is(err, ErrNoSpace) {
		t.Fatalf("with no room: %v", err)
	}
}

// A copy stopped by a pause leaves no part of a sound, and is redone.
func TestSoundCopyStops(t *testing.T) {
	e, own := soundEnv(t)
	put(t, filepath.Join(own, "x.wav"), "x")
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.makeTmp()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.copySound(ctx, filepath.Join(own, "x.wav"), "Sounds/50 x.wav"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if e.exists("Sounds/50 x.wav") {
		t.Error("a part is on the card")
	}
	if _, err := s.Execute(context.Background()); err != nil || !e.exists("Sounds/50 x.wav") {
		t.Fatalf("after it: %v", err)
	}
}

// The card's choice is part of its settings: changed here while it was
// unplugged, it's merged with what another computer changed meanwhile.
func TestSoundsSettingsMerge(t *testing.T) {
	e, _ := soundEnv(t)
	reg := &known.Registry{Path: filepath.Join(t.TempDir(), "cards.yaml")}
	reg.Seen(e.card)
	if _, err := reg.EditDevice("", e.dev.ID, func(d *config.Device) error {
		d.Sounds.Items = []string{"fan"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e.dev.Lyrics = false // on another computer
	e.save()
	if _, err := reg.Apply(e.card, nil); err != nil {
		t.Fatal(err)
	}
	d, err := config.LoadDevice(e.card)
	if err != nil || d.Lyrics || !d.Sounds.Enabled || !slices.Equal(d.Sounds.Items, []string{"fan"}) {
		t.Fatalf("%v: %+v", err, d)
	}
	// plugged in, it's written at once
	if _, err := reg.EditDevice(e.card, "", func(d *config.Device) error { d.Sounds.Enabled = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if d, _ := config.LoadDevice(e.card); d.Sounds.Enabled || d.Lyrics {
		t.Fatalf("%+v", d)
	}
}

// A sound allowed in Kids Mode is in kids.cfg from the sync that puts it
// on the card (SFS-T04).
func TestSoundsInKidsCfg(t *testing.T) {
	e, own := soundEnv(t)
	put(t, filepath.Join(own, "My rain?.mp3"), "x") // "?" isn't allowed on the card
	all, _ := sounds.List(own)
	if err := kids.Update(func(s *kids.Settings) error {
		for _, x := range all {
			if x.ID != "pink" {
				if err := s.Allow(kids.Sound, SoundName(x)); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e.mustSync()
	b, err := os.ReadFile(kids.CfgPath(e.card))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Brown noise", "White noise", "Fan", "My rain"} {
		if !strings.Contains(string(b), "\nallow sound "+want+"\n") {
			t.Errorf("no %q in:\n%s", want, b)
		}
	}
	if strings.Contains(string(b), "Pink") {
		t.Errorf("one that isn't allowed:\n%s", b)
	}
}

// A noise from before its tags changed is replaced at the next sync.
func TestSoundsOldVersionReplaced(t *testing.T) {
	e, _ := soundEnv(t)
	e.mustSync()
	st := e.state()
	old := st.Sounds["brown"]
	p := filepath.Join(e.card, filepath.FromSlash(old.Path))
	want, _ := os.ReadFile(p)
	put(t, p, "version 1")
	old.Version = "1"
	st.Sounds["brown"] = old
	if err := st.Save(e.card); err != nil {
		t.Fatal(err)
	}
	e.mustSync()
	if b, _ := os.ReadFile(p); len(want) == 0 || string(b) != string(want) || e.state().Sounds["brown"].Version == "1" {
		t.Fatalf("not replaced: %d bytes, %+v", len(b), e.state().Sounds["brown"])
	}
}
