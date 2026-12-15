// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// StateFile is the player's podcast state on the card (B1-T40/B1-T43):
// each episode's position and whether it was played. The player writes it
// and is its only writer; the companion only ever reads it (the player
// drops the lines of files that are gone).
//
// Text, UTF-8, one episode a line, tab-separated:
//
//	/Podcasts/<Show>/<YYYY-MM-DD> <Title>.<ext>	<position ms>	<length ms>	<played 0|1>
//
// Lines starting with # are comments; a missing file means nothing has
// been played. Lines it can't read are skipped. Paths match with or
// without the leading /, and in any case (FAT).
const StateFile = ".quaver/podcasts.state"

// Mark is one episode's line.
type Mark struct {
	Path     string // on the card, from /
	Position int64  // ms
	Length   int64  // ms, 0 until the player has read it
	Played   bool
}

// State is the parsed file.
type State struct {
	Marks []Mark
	index map[string]int // normPath → Marks index (the last line wins)
}

// StatePath is the state file on a mounted card.
func StatePath(mount string) string { return filepath.Join(mount, filepath.FromSlash(StateFile)) }

// ReadState reads the card's state; a missing file is an empty state.
func ReadState(mount string) (*State, error) {
	b, err := os.ReadFile(StatePath(mount))
	if os.IsNotExist(err) {
		return ParseState(bytes.NewReader(nil)), nil
	}
	if err != nil {
		return nil, err
	}
	return ParseState(bytes.NewReader(b)), nil
}

// ParseState reads a state file's text.
func ParseState(r io.Reader) *State {
	st := &State{index: map[string]int{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 1<<20)
	first := true
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if first {
			line, first = strings.TrimPrefix(line, "\uFEFF"), false
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 4 || strings.TrimSpace(f[0]) == "" {
			continue
		}
		// the player writes "/Podcasts/..."; a path without the leading
		// / (or with \ separators) is the same file
		f[0] = "/" + strings.TrimLeft(strings.ReplaceAll(f[0], "\\", "/"), "/")
		pos, e1 := strconv.ParseInt(strings.TrimSpace(f[1]), 10, 64)
		ln, e2 := strconv.ParseInt(strings.TrimSpace(f[2]), 10, 64)
		if e1 != nil || e2 != nil {
			continue
		}
		m := Mark{Path: f[0], Position: pos, Length: ln, Played: strings.TrimSpace(f[3]) == "1"}
		if i, ok := st.index[normPath(m.Path)]; ok {
			st.Marks[i] = m
			continue
		}
		st.index[normPath(m.Path)] = len(st.Marks)
		st.Marks = append(st.Marks, m)
	}
	return st
}

func normPath(p string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.ToSlash(p), "/"))
}

// Find returns the mark for a card path (with or without the leading /;
// FAT names compare without case), or nil.
func (st *State) Find(cardPath string) *Mark {
	if i, ok := st.index[normPath(cardPath)]; ok {
		return &st.Marks[i]
	}
	return nil
}

// Played reports whether the player marked the episode played.
func (st *State) Played(cardPath string) bool {
	m := st.Find(cardPath)
	return m != nil && m.Played
}
