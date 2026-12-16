// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"encoding/binary"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/podcast"
	"quaver/internal/podcast/fakepod"
)

// B1-T61: the episodes' chapters sidecars.

const (
	chA5 = "Podcasts/Show A/2024-05-05 Episode 5.chapters"
	chA4 = "Podcasts/Show A/2024-05-04 Episode 4.chapters"
	chA6 = "Podcasts/Show A/2024-05-06 Episode 6.chapters"
	chB3 = "Podcasts/Show B/2024-05-03 Episode 3.chapters"
	chB2 = "Podcasts/Show B/2024-05-02 Episode 2.chapters"
)

// mp3 is an ID3v2.3 tag with a CHAP frame (and its TIT2) for each title,
// at the starts given (ms), then some audio.
func mp3(starts []uint32, titles ...string) []byte {
	frame := func(id string, data []byte) []byte {
		b := binary.BigEndian.AppendUint32([]byte(id), uint32(len(data)))
		return append(append(b, 0, 0), data...)
	}
	var body []byte
	for i, t := range titles {
		d := append([]byte{'c', byte('0' + i)}, 0)
		d = binary.BigEndian.AppendUint32(d, starts[i])
		d = binary.BigEndian.AppendUint32(d, starts[i]+1000)
		d = append(d, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF)
		d = append(d, frame("TIT2", append([]byte{3}, t...))...)
		body = append(body, frame("CHAP", d)...)
	}
	n := len(body)
	tag := append([]byte{'I', 'D', '3', 3, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}, body...)
	return append(tag, []byte(strings.Repeat("audio frames ", 40))...)
}

const stampNotes = "<p>Timestamps:</p><p>00:00 Hello<br>(10:00) – The middle<br>[1:00:00] Goodbye</p>"

func TestPodcastChapters(t *testing.T) {
	e := newPodEnv(t)
	saved := podcast.RetryWait
	podcast.RetryWait = func(int) time.Duration { return 0 }
	t.Cleanup(func() { podcast.RetryWait = saved })

	// a-5 has all three sources: the JSON wins; a-4 an ID3 tag and
	// timestamped notes: the tag; b-3 only the notes; b-2 nothing
	e.pods.Edit("a", "a-5", func(ep *fakepod.Episode) {
		ep.Chapters = `{"version":"1.2.0","chapters":[{"startTime":0,"title":"Intro"},{"startTime":61.5,"title":"Main"},` +
			`{"startTime":90,"title":"hidden","toc":false}]}`
		ep.Notes = stampNotes
		ep.Data = mp3([]uint32{0, 5000}, "Tag one", "Tag two")
	})
	e.pods.Edit("a", "a-4", func(ep *fakepod.Episode) {
		ep.Notes = stampNotes
		ep.Data = mp3([]uint32{2000, 90_000}, "Cold open", "The story")
	})
	e.pods.Edit("b", "b-3", func(ep *fakepod.Episode) { ep.Notes = stampNotes })
	e.mustSync()
	want := map[string]string{
		chA5: "0\tIntro\n61500\tMain\n",
		chA4: "0\tStart\n2000\tCold open\n90000\tThe story\n",
		chB3: "0\tHello\n600000\tThe middle\n3600000\tGoodbye\n",
	}
	for p, w := range want {
		if got := e.read(p); got != w {
			t.Errorf("%s: %q, want %q", p, got, w)
		}
	}
	if e.exists(chB2) {
		t.Error("chapters written for an episode without any")
	}
	st := e.state()
	from := map[string]string{}
	for _, ep := range st.Podcasts {
		if ep.Chapters != "" {
			from[path.Base(ep.Chapters)] = ep.ChaptersFrom
			if ep.ChaptersSum == "" {
				t.Errorf("%s: no checksum", ep.Chapters)
			}
		}
	}
	jsonURL := e.pods.URL + fakepod.ChaptersPath("a", "a-5")
	if from[path.Base(chA5)] != "json "+jsonURL || from[path.Base(chA4)] != "id3" || from[path.Base(chB3)] != "notes" || len(from) != 3 {
		t.Fatalf("sources: %v", from)
	}
	k4 := podcast.Key(e.pods.FeedURL("a"), "a-4")
	if st.Podcasts[k4].ChaptersID3 != "yes" || st.Podcasts[podcast.Key(e.pods.FeedURL("b"), "b-2")].ChaptersID3 != "no" {
		t.Fatalf("ID3 marks: %+v", st.Podcasts[k4])
	}

	// unchanged: not rewritten (the JSON is read again, every sync)
	olds := map[string]time.Time{}
	for p := range want {
		olds[p] = e.age(p)
	}
	e.mustSync()
	for p, old := range olds {
		if !e.mtime(p).Equal(old) {
			t.Errorf("%s rewritten unchanged", p)
		}
	}
	if n := e.pods.HitCount(fakepod.ChaptersPath("a", "a-5")); n != 2 {
		t.Errorf("JSON chapters fetched %d times in 2 syncs", n)
	}

	// changed in place: the JSON at the same URL, the notes; a tag that
	// changes without a download isn't read again
	e.pods.Edit("a", "a-5", func(ep *fakepod.Episode) {
		ep.Chapters = `{"chapters":[{"startTime":0,"title":"Intro"},{"startTime":30,"title":"Corrected"}]}`
	})
	e.pods.Edit("b", "b-3", func(ep *fakepod.Episode) { ep.Notes = "<p>00:00 A<br>05:00 B<br>06:00 C</p>" })
	os.WriteFile(filepath.Join(e.card, pA4), mp3([]uint32{0, 1000}, "X", "Y"), 0o644) // not a download
	e.mustSync()
	if got := e.read(chA5); got != "0\tIntro\n30000\tCorrected\n" {
		t.Errorf("JSON chapters not updated: %q", got)
	}
	if got := e.read(chB3); got != "0\tA\n300000\tB\n360000\tC\n" {
		t.Errorf("notes chapters not updated: %q", got)
	}
	if got := e.read(chA4); got != want[chA4] {
		t.Errorf("ID3 read again without a download: %q", got)
	}

	// a re-download (ad insertion moved the chapters): the tag is read again
	e.pods.Edit("a", "a-4", func(ep *fakepod.Episode) { ep.Data = mp3([]uint32{0, 120_000}, "Ad", "The story") })
	os.Remove(filepath.Join(e.card, pA4))
	e.mustSync()
	if got := e.read(chA4); got != "0\tAd\n120000\tThe story\n" {
		t.Errorf("chapters not read again after a re-download: %q", got)
	}

	// the notes lose their timestamps: the file goes
	e.pods.Edit("b", "b-3", func(ep *fakepod.Episode) { ep.Notes = "<p>No times.</p>" })
	e.mustSync()
	if e.exists(chB3) || e.state().Podcasts[podcast.Key(e.pods.FeedURL("b"), "b-3")].Chapters != "" {
		t.Fatal("chapters whose source is gone are still on the card")
	}

	// a file Quaver didn't write is never replaced
	os.WriteFile(filepath.Join(e.card, chB3), []byte("mine"), 0o644)
	e.pods.Edit("b", "b-3", func(ep *fakepod.Episode) { ep.Notes = stampNotes })
	e.mustSync()
	if got := e.read(chB3); got != "mine" {
		t.Fatalf("the user's file was replaced: %q", got)
	}

	// removed with their episode: new ones push 5 and 4 out
	e.pods.Publish("a")
	e.pods.Publish("a")
	e.pods.Edit("a", "a-6", func(ep *fakepod.Episode) { ep.Notes = stampNotes })
	e.mustSync()
	if e.exists(chA5) || e.exists(chA4) || !e.exists(chA6) {
		t.Fatalf("chapters not removed with their episode: %v", e.podFiles())
	}

	// removed with their show
	e.dev.Podcasts.Enabled = false
	e.save()
	e.mustSync()
	if e.exists(chA6) {
		t.Fatalf("chapters left after their show: %v", e.podFiles())
	}
}

// A JSON chapters file that can't be read: a warning, and the next source
// (or the chapters it gave before) stands; the sync goes on.
func TestPodcastChaptersFetchFails(t *testing.T) {
	e := newPodEnv(t)
	saved := podcast.RetryWait
	podcast.RetryWait = func(int) time.Duration { return 0 }
	t.Cleanup(func() { podcast.RetryWait = saved })
	e.pods.Edit("a", "a-5", func(ep *fakepod.Episode) {
		ep.Chapters = `{"chapters":[{"startTime":0,"title":"From JSON"},{"startTime":10,"title":"Two"}]}`
		ep.Data = mp3([]uint32{0, 5000}, "From the tag", "Two")
	})
	e.pods.ChaptersStatus["a"] = 503 // retried, then given up
	var log lockedBuf
	r := e.syncLogged(&log)
	if r.Episodes != 4 || !strings.Contains(log.String(), "chapters file couldn't be read") {
		t.Fatalf("%+v\n%s", r, log.String())
	}
	if got := e.read(chA5); !strings.HasPrefix(got, "0\tFrom the tag\n") {
		t.Fatalf("no fallback to the tag: %q", got)
	}
	if n := e.pods.HitCount(fakepod.ChaptersPath("a", "a-5")); n != podcast.Retries+1 {
		t.Fatalf("%d tries", n)
	}

	// it answers: the JSON's; then it fails again: those stay
	delete(e.pods.ChaptersStatus, "a")
	e.mustSync()
	if got := e.read(chA5); !strings.HasPrefix(got, "0\tFrom JSON\n") {
		t.Fatalf("JSON chapters not taken once readable: %q", got)
	}
	e.pods.ChaptersStatus["a"] = 404
	e.mustSync()
	if got := e.read(chA5); !strings.HasPrefix(got, "0\tFrom JSON\n") {
		t.Fatalf("a failed fetch replaced the JSON chapters: %q", got)
	}
}

// A long episode name: the sidecar has the episode's name, and fits.
func TestPodcastChaptersLongName(t *testing.T) {
	e := newPodEnv(t)
	sh := e.pods.AddShow("c", strings.Repeat("Ünïcödé Show ", 6), 1)
	sh.Episodes[0].Title = strings.Repeat("A very long episode title with ümlauts ", 12)
	sh.Episodes[0].Notes = stampNotes
	e.subs = append(e.subs, config.Subscription{Title: sh.Title, FeedURL: e.pods.FeedURL("c")})
	e.mustSync()
	var ep, ch string
	for _, st := range e.state().Podcasts {
		if strings.Contains(st.FeedURL, "/c.xml") {
			ep, ch = st.Path, st.Chapters
		}
	}
	if ch != strings.TrimSuffix(ep, path.Ext(ep))+".chapters" || len(ch) > MaxPath || !e.exists(ch) {
		t.Fatalf("chapters %q (%d bytes, max %d) for %q", ch, len(ch), MaxPath, ep)
	}
}

func TestChaptersPath(t *testing.T) {
	if got := ChaptersPath("Podcasts/S/2026-03-01 Title.mp3"); got != "Podcasts/S/2026-03-01 Title.chapters" {
		t.Fatal(got)
	}
	if got := ChaptersPath("Podcasts/S/" + strings.Repeat("x", MaxPath) + ".mp3"); got != "" {
		t.Fatal("a sidecar over MaxPath")
	}
}
