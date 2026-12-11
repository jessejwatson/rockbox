// SPDX-License-Identifier: GPL-2.0-or-later
package tags

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var m = Meta{Artist: "Ärtist", Album: "Album", Title: "Title", Track: 2, Disc: 1, Year: 2019}

func TestMP3(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.mp3")
	audio := bytes.Repeat([]byte{0xff, 0xfb, 0x90, 0x00}, 100)
	os.WriteFile(p, audio, 0o644)
	if ok, _ := HasBasic(p, "mp3"); ok {
		t.Fatal("untagged reported tagged")
	}
	if err := Write(p, "mp3", m); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if got := readID3(b); got["ARTIST"] != "Ärtist" || got["TITLE"] != "Title" {
		t.Fatalf("%v", got)
	}
	if !bytes.HasSuffix(b, audio) {
		t.Fatal("audio damaged")
	}
	// rewrite replaces, not stacks
	Write(p, "mp3", m)
	b2, _ := os.ReadFile(p)
	if len(b2) != len(b) {
		t.Fatal("tag stacked")
	}
}

func TestOpus(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.opus")
	audio := bytes.Repeat([]byte("x"), 70000) // spans pages
	os.WriteFile(p, BuildOggOpus(nil, audio), 0o644)
	if ok, err := HasBasic(p, "opus"); ok || err != nil {
		t.Fatal("untagged reported tagged", err)
	}
	long := m
	long.Title = strings.Repeat("t", 70000) // forces multi-page OpusTags
	for _, mm := range []Meta{m, long} {
		if err := Write(p, "opus", mm); err != nil {
			t.Fatal(err)
		}
		if ok, err := HasBasic(p, "opus"); !ok || err != nil {
			t.Fatal("tags missing after write", err)
		}
		b, _ := os.ReadFile(p)
		ps, err := parsePages(b)
		if err != nil {
			t.Fatal(err)
		}
		for i, pg := range ps {
			if pg.seq != uint32(i) {
				t.Fatalf("page %d seq %d", i, pg.seq)
			}
			if !bytes.Equal(pg.bytes(), b[:len(pg.bytes())]) {
				t.Fatal("crc mismatch")
			}
			b = b[len(pg.bytes()):]
		}
		_, c, _ := readOpus(mustRead(p))
		if c["ARTIST"] != "Ärtist" || c["DATE"] != "2019" {
			t.Fatalf("%v", c)
		}
	}
}

func mustRead(p string) []byte { b, _ := os.ReadFile(p); return b }
