// SPDX-License-Identifier: GPL-2.0-or-later

// Package devsettings reads and queues the player's own settings (Rockbox
// .cfg files) on a mounted card. The companion never edits
// /.rockbox/config.cfg: the player keeps its settings in RAM and would write
// over it. Changes go to /.quaver/pending-settings.cfg, which the firmware
// applies on its next boot or when USB is unplugged, then deletes, writing
// /.quaver/settings-applied.json with what it applied and rejected.
// See docs/quaver/DESIGN.md, "Settings from the companion".
package devsettings

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// MaxLine is the longest line the firmware reads from a .cfg file
// (settings_load_config's buffer is 128 bytes, with the NUL).
const MaxLine = 127

// Entry is one "name: value" line.
type Entry struct {
	Name  string
	Value string
}

// File is a .cfg file's settings, in order, one entry per name.
type File []Entry

// Parse reads a Rockbox .cfg file the way the firmware does
// (settings_parseline): leading space is skipped, lines starting with # and
// lines without a colon are ignored, the name runs to the first colon and the
// value is trimmed. A name given twice keeps its last value, in the place of
// its first.
func Parse(r io.Reader) (File, error) {
	var f File
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	for sc.Scan() {
		line := strings.TrimLeft(strings.TrimPrefix(sc.Text(), "\xef\xbb\xbf"), " \t")
		if line == "" || line[0] == '#' {
			continue
		}
		i := strings.IndexByte(line, ':')
		if i < 0 {
			continue
		}
		f.Set(line[:i], strings.TrimSpace(line[i+1:]))
	}
	return f, sc.Err()
}

// Load parses a .cfg file; a missing file is empty.
func Load(path string) (File, error) {
	fh, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	f, err := Parse(fh)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return f, nil
}

// Get returns a setting's value.
func (f File) Get(name string) (string, bool) {
	for _, e := range f {
		if e.Name == name {
			return e.Value, true
		}
	}
	return "", false
}

// Set replaces a setting's value, or adds it at the end.
func (f *File) Set(name, value string) {
	for i := range *f {
		if (*f)[i].Name == name {
			(*f)[i].Value = value
			return
		}
	}
	*f = append(*f, Entry{name, value})
}

// Delete removes a setting; it reports whether it was there.
func (f *File) Delete(name string) bool {
	for i := range *f {
		if (*f)[i].Name == name {
			*f = append((*f)[:i:i], (*f)[i+1:]...)
			return true
		}
	}
	return false
}

// Overlay returns f with every setting of top applied over it.
func (f File) Overlay(top File) File {
	out := append(File(nil), f...)
	for _, e := range top {
		out.Set(e.Name, e.Value)
	}
	return out
}

// Bytes writes the file in Rockbox syntax, after optional # comment lines.
func (f File) Bytes(comments ...string) []byte {
	var b strings.Builder
	for _, c := range comments {
		b.WriteString("# " + c + "\n")
	}
	for _, e := range f {
		b.WriteString(e.Name + ": " + e.Value + "\n")
	}
	return []byte(b.String())
}
