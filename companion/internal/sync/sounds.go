// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/sounds"
)

// Sleep & Focus Sounds (SFS-T02): the sounds the card's settings choose go
// in /Sounds, with credits.txt. What Quaver put there is in state.json, and
// nothing else there is changed.

// PhaseSounds is the progress phase while sounds are made and copied.
const PhaseSounds = "sounds"

// soundJob is a sound to copy to the card.
type soundJob struct {
	sounds.Sound
	path string
}

// SoundPath is where a sound goes on the card.
func SoundPath(s sounds.Sound) string {
	return path.Join(sounds.Dir, CleanPart(s.CardName())+s.Ext)
}

// SoundName is the name the player shows for a sound once it's on the
// card: Kids Mode allows it by that (SFS-T04).
func SoundName(s sounds.Sound) string { return sounds.DisplayName(path.Base(SoundPath(s))) }

func soundsLine(on, add, remove int) string {
	if on == 0 && remove == 0 {
		return ""
	}
	return fmt.Sprintf("Sounds: %d   Add: %d   Remove: %d\n", on, add, remove)
}

// thisComputer is who the person's own sounds came from.
func thisComputer() string {
	h, _ := os.Hostname()
	return h
}

// listSounds reads the sounds there are, for the plan.
func (s *Session) listSounds() {
	s.soundList, s.soundOwnOK = nil, false
	if !s.Dev.Sounds.Enabled {
		return
	}
	dir := ""
	if cfg, err := config.Load(); err == nil {
		dir = cfg.Sounds.ExtraDir
	}
	if dir != "" {
		_, err := os.ReadDir(dir)
		s.soundOwnOK = err == nil
	}
	var errs []error
	s.soundList, errs = sounds.List(dir)
	for _, err := range errs {
		s.Log.Warn("sounds: some can't be listed; those on the card stay", "err", err)
	}
}

// diffSounds plans the sounds to copy and to remove. A chosen sound this
// computer doesn't have (from another's folder, or a pack it can't read)
// stays on the card.
func (s *Session) diffSounds(p *Plan) {
	p.SoundsOn, p.SoundsAdd, p.SoundsRemove = 0, nil, nil
	set, have := s.Dev.Sounds, map[string]bool{}
	taken := map[string]bool{} // paths, without case: FAT has none
	if set.Enabled {
		for _, snd := range s.soundList {
			if !sounds.Chosen(set.Items, snd.ID) {
				continue
			}
			j := soundJob{snd, SoundPath(snd)}
			if k := strings.ToLower(j.path); taken[k] { // two names the same once made safe for the card
				h := fnv.New32a()
				h.Write([]byte(snd.ID))
				j.path = withSuffix(j.path, fmt.Sprintf("%08x", h.Sum32()))
			}
			taken[strings.ToLower(j.path)] = true
			have[snd.ID] = true
			p.SoundsOn++
			old, had := s.State.Sounds[snd.ID]
			switch {
			case had && exists(s.abs(old.Path)) && old.From != "" && old.From != thisComputer():
				continue // another computer's file of that name
			case had && exists(s.abs(old.Path)) && old.Version == snd.Version && old.Path == j.path:
				continue
			case had && exists(s.abs(old.Path)):
				p.RemoveBytes += old.Size
			}
			p.SoundsAdd = append(p.SoundsAdd, j)
			p.AddBytes += snd.Size
		}
	}
	for id, old := range s.State.Sounds {
		if have[id] {
			continue
		}
		deleted := old.From == thisComputer() && s.soundOwnOK // from the folder here
		if set.Enabled && sounds.Chosen(set.Items, id) && !deleted {
			p.SoundsOn++
			continue
		}
		p.SoundsRemove = append(p.SoundsRemove, id)
		p.RemoveBytes += old.Size
	}
	sort.Strings(p.SoundsRemove)
}

// removeSounds deletes the sounds no longer chosen: before the downloads,
// which may need the room.
func (s *Session) removeSounds() {
	for i, id := range s.Plan.SoundsRemove {
		st, ok := s.State.Sounds[id]
		if !ok {
			continue // removed before a pause
		}
		s.Progress(Event{Phase: "remove", File: st.Path, Done: i, Total: len(s.Plan.SoundsRemove)})
		if err := os.Remove(s.abs(st.Path)); err != nil && !os.IsNotExist(err) {
			s.Log.Warn("remove", "path", st.Path, "err", err)
			continue // still recorded: the next sync tries again
		}
		s.mu.Lock()
		delete(s.State.Sounds, id)
		s.mu.Unlock()
		s.Result.SoundsRemoved++
	}
}

// copySounds makes or downloads the chosen sounds that aren't on this
// computer yet, copies them to the card, and writes what goes with them.
// One that can't be had is a warning: the rest of the sync is fine.
func (s *Session) copySounds(ctx context.Context) error {
	jobs := s.Plan.SoundsAdd
	for i, j := range jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		old, had := s.State.Sounds[j.ID]
		if had && old.Version == j.Version && old.Path == j.path && exists(s.abs(j.path)) {
			continue // copied before a pause
		}
		ev := Event{Phase: PhaseSounds, File: j.Name, Done: i, Total: len(jobs)}
		s.Progress(ev)
		src, err := j.File(ctx, nil)
		if err == nil {
			_, err = os.Stat(src)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.soundFailed(j.Sound, err)
			continue
		}
		size, err := s.copySound(ctx, src, j.path)
		if err != nil {
			return err
		}
		if had && !strings.EqualFold(old.Path, j.path) {
			os.Remove(s.abs(old.Path))
		}
		st := device.SoundState{Path: j.path, Size: size, Name: j.Name, Version: j.Version, Credit: j.Credit}
		if j.Group == sounds.Yours {
			st.From = thisComputer()
		}
		s.mu.Lock()
		if s.State.Sounds == nil {
			s.State.Sounds = map[string]device.SoundState{}
		}
		s.State.Sounds[j.ID] = st
		s.mu.Unlock()
		s.saveState(true)
		s.Result.Sounds++
	}
	return s.soundFiles()
}

// soundFailed records a sound that couldn't be had, once.
func (s *Session) soundFailed(snd sounds.Sound, err error) {
	s.Log.Warn("sounds: a sound couldn't be had", "sound", snd.ID, "err", err)
	w := &Problem{Cause: CauseMac, Message: "the sound " + snd.Name + " isn't on the card: " + err.Error(),
		Next: "The rest of the sync is fine, and the next one tries again.", key: "sound|" + snd.ID}
	if snd.Group == sounds.Nature {
		w.Cause, w.Next = CauseConnect, "Check the internet connection. "+w.Next
	}
	for _, x := range s.Result.Warnings { // redone after a pause
		if x.key == w.key {
			return
		}
	}
	s.Result.Warnings = append(s.Result.Warnings, w)
}

// ctxReader stops a copy when ctx ends.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(b)
}

// copySound copies a sound's file to rel on the card: whole, or not at all.
func (s *Session) copySound(ctx context.Context, src, rel string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	for _, d := range []string{s.tmpDir, filepath.Dir(s.abs(rel))} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return 0, err
		}
	}
	tmp := filepath.Join(s.tmpDir, "sound.part")
	out, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, ctxReader{ctx, in})
	if err == nil {
		err = config.SyncFile(out)
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = config.RenameReplace(tmp, s.abs(rel))
	}
	if err != nil {
		os.Remove(tmp)
	}
	return n, err
}

// soundFiles writes what goes with the sounds on the card: credits.txt, in
// the format of a podcast's .txt (B1-T59: a title, a line under it, a blank
// line, the text). With no sounds left it goes, and the folder if nothing
// else is in it.
func (s *Session) soundFiles() error {
	credits := path.Join(sounds.Dir, "credits.txt")
	if len(s.State.Sounds) == 0 {
		for _, p := range s.State.SoundsFiles {
			if err := os.Remove(s.abs(p)); err != nil && !os.IsNotExist(err) {
				s.Log.Warn("remove", "path", p, "err", err)
			}
		}
		if s.State.SoundsFiles != nil {
			os.Remove(s.abs(sounds.Dir)) // only if empty
			s.State.SoundsFiles = nil
		}
		return nil
	}
	all := make([]device.SoundState, 0, len(s.State.Sounds))
	for _, st := range s.State.Sounds {
		all = append(all, st)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Path < all[j].Path })
	var b strings.Builder
	b.WriteString("About Sounds\nQuaver\n\n")
	for _, st := range all {
		fmt.Fprintf(&b, "%s: %s\n", st.Name, strings.Join(strings.Fields(st.Credit), " "))
	}
	s.State.SoundsFiles = []string{credits}
	if have, err := os.ReadFile(s.abs(credits)); err == nil && string(have) == b.String() {
		return nil
	}
	return config.WriteAtomic(s.abs(credits), []byte(b.String()), 0o644)
}
