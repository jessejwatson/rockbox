// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
)

// B1-T61: chapters.

func TestChaptersText(t *testing.T) {
	got := ChaptersText([]Chapter{
		{Start: 90 * time.Second, Title: "Second\tpart\nhere"},
		{Start: 30*time.Second + 500*time.Millisecond, Title: "  First  "},
		{Start: 90 * time.Second, Title: "same time: dropped"},
		{Start: -time.Second, Title: "negative: dropped"},
		{Start: 2 * time.Minute, Title: ""},
	})
	want := "0\tStart\n30500\tFirst\n90000\tSecond part here\n120000\tChapter 4\n"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if ChaptersText(nil) != "" {
		t.Fatal("no chapters: no text")
	}
	// starts at 0: no "Start" added
	if got := ChaptersText([]Chapter{{0, "Intro"}, {time.Minute, "Main"}}); got != "0\tIntro\n60000\tMain\n" {
		t.Fatal(got)
	}
	// the caps
	var many []Chapter
	for i := 0; i < 700; i++ {
		many = append(many, Chapter{Start: time.Duration(i) * time.Second, Title: strings.Repeat("é", 150)})
	}
	lines := strings.Split(strings.TrimSuffix(ChaptersText(many), "\n"), "\n")
	if len(lines) != MaxChapters {
		t.Fatalf("%d chapters, max %d", len(lines), MaxChapters)
	}
	if title := strings.SplitN(lines[0], "\t", 2)[1]; len(title) > MaxChapterTitle || !strings.HasPrefix(title, "é") ||
		!bytes.Equal([]byte(title), []byte(strings.Repeat("é", MaxChapterTitle/2))) {
		t.Fatalf("title %d bytes: %q", len(title), title)
	}
}

func TestParseJSONChapters(t *testing.T) {
	chs, err := ParseJSONChapters([]byte(`{"version":"1.2.0","chapters":[
		{"startTime":0,"title":"Intro"},
		{"startTime":65.5,"title":"Topic one","img":"https://x.example/1.jpg"},
		{"startTime":120,"title":"A silent marker","toc":false},
		{"startTime":"300","title":"Quoted start"},
		{"startTime":"soon","title":"Bad start"},
		{"title":"No start"},
		{"startTime":200,"title":"Out of order"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ChaptersText(chs), "0\tIntro\n65500\tTopic one\n200000\tOut of order\n300000\tQuoted start\n"; got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if _, err := ParseJSONChapters([]byte("<html>not json</html>")); err == nil {
		t.Fatal("HTML taken for chapters")
	}
}

func TestFetchChapters(t *testing.T) {
	saved := RetryWait
	RetryWait = func(int) time.Duration { return 0 }
	t.Cleanup(func() { RetryWait = saved })
	var hits atomic.Int32
	var ua atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua.Store(r.UserAgent())
		switch r.URL.Path {
		case "/flaky.json": // one 503, then the file
			if hits.Add(1) == 1 {
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
			w.Write([]byte(`{"chapters":[{"startTime":0,"title":"A"},{"startTime":10,"title":"B"}]}`))
		case "/gone.json":
			hits.Add(1)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	chs, err := FetchChapters(context.Background(), srv.Client(), srv.URL+"/flaky.json")
	if err != nil || len(chs) != 2 || hits.Load() != 2 {
		t.Fatalf("%v %v after %d requests", chs, err, hits.Load())
	}
	if got := ua.Load().(string); !strings.Contains(got, "Quaver") {
		t.Fatalf("User-Agent %q", got)
	}
	hits.Store(0)
	if _, err := FetchChapters(context.Background(), srv.Client(), srv.URL+"/gone.json"); err == nil || hits.Load() != 1 {
		t.Fatalf("404: %v after %d requests (no retry)", err, hits.Load())
	}
}

// id3 builds an ID3v2 tag (ver 3 or 4) from frames.
func id3(ver byte, flags byte, frames ...[]byte) []byte {
	body := bytes.Join(frames, nil)
	body = append(body, make([]byte, 16)...) // padding
	h := []byte{'I', 'D', '3', ver, 0, flags}
	return append(append(h, syncsafeBytes(len(body))...), body...)
}

func syncsafeBytes(n int) []byte {
	return []byte{byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
}

func frame(ver byte, id string, data []byte) []byte {
	b := []byte(id)
	if ver == 4 {
		b = append(b, syncsafeBytes(len(data))...)
	} else {
		b = binary.BigEndian.AppendUint32(b, uint32(len(data)))
	}
	return append(append(b, 0, 0), data...)
}

func chap(ver byte, id string, startMs uint32, title []byte) []byte {
	d := append([]byte(id), 0)
	d = binary.BigEndian.AppendUint32(d, startMs)
	d = binary.BigEndian.AppendUint32(d, startMs+1000)
	d = binary.BigEndian.AppendUint32(d, 0xFFFFFFFF)
	d = binary.BigEndian.AppendUint32(d, 0xFFFFFFFF)
	if title != nil {
		d = append(d, frame(ver, "TIT2", title)...)
	}
	return frame(ver, "CHAP", d)
}

func ctoc(ver byte, top bool, ids ...string) []byte {
	var fl byte = 0x01
	if top {
		fl |= 0x02
	}
	d := append([]byte("toc"), 0, fl, byte(len(ids)))
	for _, id := range ids {
		d = append(append(d, id...), 0)
	}
	return frame(ver, "CTOC", d)
}

func utf8Text(s string) []byte { return append([]byte{3}, s...) }

func utf16Text(s string) []byte {
	b := []byte{1, 0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return append(b, 0, 0)
}

func TestID3Chapters(t *testing.T) {
	audio := []byte{0xFF, 0xFB, 0x90, 0x64, 0, 0, 0, 0} // an MP3 frame header after the tag
	// v2.4: UTF-8 titles, a top-level CTOC that leaves one CHAP out
	v4 := id3(4, 0,
		frame(4, "TIT2", utf8Text("The episode")),
		chap(4, "c2", 754_000, utf8Text("Second — 2")),
		chap(4, "c1", 0, utf8Text("Intro")),
		chap(4, "ad", 300_000, utf8Text("An ad, not in the TOC")),
		ctoc(4, true, "c1", "c2"))
	dir := t.TempDir()
	p := filepath.Join(dir, "ep.mp3")
	os.WriteFile(p, append(v4, audio...), 0o644)
	chs, err := ID3ChaptersFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ChaptersText(chs), "0\tIntro\n754000\tSecond — 2\n"; got != want {
		t.Fatalf("v2.4: %q, want %q", got, want)
	}
	// v2.3: UTF-16 titles, no CTOC (every CHAP), one without a title
	v3 := id3(3, 0, chap(3, "a", 5_000, utf16Text("Cafè ☕")), chap(3, "b", 60_000, nil))
	chs, err = ID3Chapters(bytes.NewReader(append(v3, audio...)))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ChaptersText(chs), "0\tStart\n5000\tCafè ☕\n60000\tChapter 3\n"; got != want {
		t.Fatalf("v2.3: %q, want %q", got, want)
	}
	// v2.3 unsynchronised: a start time with an FF byte (0x00FF0000 ms)
	tag := id3(3, 0, chap(3, "u", 0x00FF0000, utf8Text("Late")))
	body := tag[10:]
	var us []byte
	for _, c := range body {
		us = append(us, c)
		if c == 0xFF {
			us = append(us, 0)
		}
	}
	unsynced := append(append([]byte{'I', 'D', '3', 3, 0, 0x80}, syncsafeBytes(len(us))...), us...)
	chs, err = ID3Chapters(bytes.NewReader(unsynced))
	if err != nil || len(chs) != 1 || chs[0].Start != 0x00FF0000*time.Millisecond {
		t.Fatalf("unsynchronised: %+v %v", chs, err)
	}
	// none: no tag, a tag without CHAPs, v2.2, garbage
	for name, b := range map[string][]byte{
		"no tag":   audio,
		"no CHAP":  append(id3(4, 0, frame(4, "TIT2", utf8Text("x"))), audio...),
		"v2.2":     append([]byte{'I', 'D', '3', 2, 0, 0, 0, 0, 0, 10}, make([]byte, 10)...),
		"cut":      v4[:40],
		"bad size": {'I', 'D', '3', 4, 0, 0, 0x80, 0, 0, 0},
		"empty":    nil,
	} {
		chs, _ := ID3Chapters(bytes.NewReader(b))
		if len(chs) != 0 {
			t.Errorf("%s: %+v", name, chs)
		}
	}
	// a frame that claims more than there is: no panic, nothing past it
	broken := id3(4, 0, chap(4, "c1", 0, utf8Text("Fine")), []byte{'C', 'H', 'A', 'P', 0x7f, 0x7f, 0x7f, 0x7f, 0, 0, 1, 2})
	if chs, _ := ID3Chapters(bytes.NewReader(broken)); len(chs) != 1 {
		t.Fatalf("broken frame: %+v", chs)
	}
}

func TestNotesChapters(t *testing.T) {
	hour := time.Hour
	notes := `<p>In this episode:</p>
<p>00:00 Intro<br>
(02:15) – The news<br>
[12:34] Main topic: with a colon<br>
1:02:03 | Wrap-up</p>
<p>Links: https://x.example 3:00 isn't at a line start</p>`
	chs := NotesChapters(notes, 2*hour)
	want := "0\tIntro\n135000\tThe news\n754000\tMain topic: with a colon\n3723000\tWrap-up\n"
	if got := ChaptersText(chs); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	// a list, plain text
	if got := ChaptersText(NotesChapters("<ul><li>0:30 One</li><li>5:00 Two</li><li>10:00 Three</li></ul>", 0)); got != "0\tStart\n30000\tOne\n300000\tTwo\n600000\tThree\n" {
		t.Fatalf("list: %q", got)
	}
	for name, n := range map[string]string{
		"fewer than 3":     "00:00 Intro\n05:00 End",
		"out of order":     "00:00 A\n10:00 B\n05:00 C\n20:00 D",
		"past the end":     "00:00 A\n10:00 B\n1:30:00 C",
		"bad seconds":      "00:00 A\n10:75 B\n20:00 C",
		"no title":         "00:00\n10:00\n20:00",
		"not at the start": "At 00:00 A, at 10:00 B, at 20:00 C",
	} {
		if chs := NotesChapters(n, hour); len(chs) != 0 {
			t.Errorf("%s: %+v", name, chs)
		}
	}
}

func TestParseChaptersURL(t *testing.T) {
	b, err := os.ReadFile("testdata/feeds/podcastns.xml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := ParseFeed(bytes.NewReader(b), "https://v4v.example/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if f.Episodes[0].ChaptersURL != "https://v4v.example/2.json" {
		t.Fatalf("%+v", f.Episodes[0])
	}
	b, _ = os.ReadFile("testdata/feeds/buzzsprout.xml") // type="application/json"
	f, err = ParseFeed(bytes.NewReader(b), "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range f.Episodes {
		found = found || e.ChaptersURL == "https://www.buzzsprout.com/1234567/16000012/chapters.json"
	}
	if !found {
		t.Fatal("buzzsprout's chapters")
	}
}
