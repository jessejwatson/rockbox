// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// B1-T59: descriptions and show notes as plain text.

func TestPlainText(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"paragraphs", "<p>One  two\n three.</p><p>Four.</p>", "One two three.\n\nFour."},
		{"br", "Line one<br>Line two<br/>Line three<br><br>New paragraph", "Line one\nLine two\nLine three\n\nNew paragraph"},
		{"list", "<p>Links:</p><ul><li>One</li><li><a href=\"https://x.example\">Two</a></li></ul><p>After.</p>",
			"Links:\n\n• One\n• Two\n\nAfter."},
		{"ordered list without closing tags", "<ol><li>First<li>Second</ol>", "• First\n• Second"},
		{"links are their text, bare URLs stay", `See <a href="https://a.example/x?a=1&amp;b=2">the post</a> or https://b.example/y.`,
			"See the post or https://b.example/y."},
		{"entities", "Rock &amp; roll &mdash; caf&eacute; &#8220;quoted&#8221;&nbsp;here &lt;3", "Rock & roll — café “quoted” here <3"},
		{"inline tags dropped", "<p>A <b>bold</b>, <i>italic</i> <span style=\"x\">span</span>.</p>", "A bold, italic span."},
		{"script and style go whole", "<style>p{color:red}</style><p>Text</p><script>alert('<p>x</p>')</script>", "Text"},
		{"comments go", "<p>Before<!-- a <p>comment</p> -->after</p>", "Beforeafter"},
		{"nested CDATA is text", "<p><![CDATA[Inside <cdata>]]> out</p>", "Inside <cdata> out"},
		{"timestamps as written", "<p>00:00 Intro<br>12:34 Topic one<br>1:02:03 Topic two</p>",
			"00:00 Intro\n12:34 Topic one\n1:02:03 Topic two"},
		{"headings and divs are paragraphs", "<h2>Guests</h2><div>Dana</div><div>Sam</div>", "Guests\n\nDana\n\nSam"},
		{"a < that isn't a tag", "<p>3 < 4 and 5 > 2</p>", "3 < 4 and 5 > 2"},
		{"plain text keeps its lines", "Line one\nLine two\n\n\nParagraph two  spaced", "Line one\nLine two\n\nParagraph two spaced"},
		{"CRLF", "One\r\nTwo\r\n\r\nThree", "One\nTwo\n\nThree"},
		{"empty", "  <p> </p> <br> ", ""},
		{"nothing", "", ""},
		{"invalid UTF-8", "caf\xe9", "caf�"},
	} {
		if got := PlainText(c.in); got != c.want {
			t.Errorf("%s: PlainText(%q)\n got %q\nwant %q", c.name, c.in, got, c.want)
		}
	}
}

func TestCut(t *testing.T) {
	if got := Cut("short", 10); got != "short" {
		t.Fatal(got)
	}
	s := strings.Repeat("word ", 100)
	got := Cut(s, 50)
	if len(got) > 50 || !strings.HasSuffix(got, "word…") {
		t.Fatalf("cut at a word: %q (%d bytes)", got, len(got))
	}
	// no space near: at a character, never inside one
	long := strings.Repeat("é", 300)
	got = Cut(long, 101)
	if len(got) > 101 || !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
		t.Fatalf("cut in a long word: %q", got)
	}
}

func TestHumanDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "", 20 * time.Second: "1 min", 45 * time.Minute: "45 min", 2*time.Hour + 14*time.Minute: "2 h 14 min",
		time.Hour: "1 h", 59*time.Minute + 50*time.Second: "1 h",
	} {
		if got := HumanDuration(d); got != want {
			t.Errorf("HumanDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestShowAndEpisodeText(t *testing.T) {
	f := &Feed{Title: " The  Show ", Author: "Pat", Description: "<p>About.</p><p>More.</p>"}
	if got, want := ShowText(f), "The Show\nPat\n\nAbout.\n\nMore.\n"; got != want {
		t.Fatalf("show.txt %q, want %q", got, want)
	}
	// a missing description: the title and author only; no author: its line empty
	if got, want := ShowText(&Feed{Title: "Bare"}), "Bare\n\n"; got != want {
		t.Fatalf("show.txt without a description %q, want %q", got, want)
	}
	e := &Episode{Title: "Ep 1", Published: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC),
		Duration: 2*time.Hour + 14*time.Minute, Notes: "<p>Notes.</p>"}
	if got, want := EpisodeText(e), "Ep 1\n2026-12-14 · 2 h 14 min\n\nNotes.\n"; got != want {
		t.Fatalf("episode text %q, want %q", got, want)
	}
	e.Duration, e.Published = 0, time.Time{}
	if got, want := EpisodeText(e), "Ep 1\n0000-00-00\n\nNotes.\n"; got != want {
		t.Fatalf("episode text without date and duration %q, want %q", got, want)
	}
	// no notes: no file
	e.Notes = "<p> </p>"
	if got := EpisodeText(e); got != "" {
		t.Fatalf("episode without notes: %q, want none", got)
	}
}

func TestTextCaps(t *testing.T) {
	para := "<p>" + strings.Repeat("Lorem ipsum dolor sit amet. ", 40) + "</p>"
	f := &Feed{Title: "Big", Description: strings.Repeat(para, 20)}
	s := ShowText(f)
	if len(s) > MaxShowText || !strings.HasSuffix(s, "…\n") || !strings.HasPrefix(s, "Big\n\n\nLorem") {
		t.Fatalf("show.txt: %d bytes (max %d), ends %q", len(s), MaxShowText, s[max(0, len(s)-20):])
	}
	e := &Episode{Title: "Long", Notes: strings.Repeat(para, 40)}
	s = EpisodeText(e)
	if len(s) > MaxEpisodeText || !strings.HasSuffix(s, "…\n") {
		t.Fatalf("episode text: %d bytes (max %d), ends %q", len(s), MaxEpisodeText, s[max(0, len(s)-20):])
	}
	if strings.Contains(s[len(s)-12:], "ipsu…") {
		t.Fatalf("cut inside a word: %q", s[len(s)-20:])
	}
}

// The sources: the longest one, whichever the feed has.
func TestParseDescriptionSources(t *testing.T) {
	feed := `<?xml version="1.0"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:content="http://purl.org/rss/1.0/modules/content/">
<channel>
  <title>Sources</title>
  <description>Short.</description>
  <itunes:summary>The longer summary of the show.</itunes:summary>
  <image><url>https://x.example/a.jpg</url><description>not the show's</description></image>
  <item>
    <title>Full</title><guid>1</guid>
    <enclosure url="https://x.example/1.mp3" type="audio/mpeg"/>
    <description>Brief.</description>
    <content:encoded><![CDATA[<p>The full notes, <b>with HTML</b>.</p><ul><li>One</li></ul>]]></content:encoded>
    <itunes:summary>Brief too.</itunes:summary>
  </item>
  <item>
    <title>Escaped</title><guid>2</guid>
    <enclosure url="https://x.example/2.mp3" type="audio/mpeg"/>
    <description>&lt;p&gt;Escaped &amp;amp; fine&lt;/p&gt;&lt;p&gt;Two&lt;/p&gt;</description>
  </item>
  <item>
    <title>None</title><guid>3</guid>
    <enclosure url="https://x.example/3.mp3" type="audio/mpeg"/>
  </item>
</channel></rss>`
	f, err := Parse(strings.NewReader(feed))
	if err != nil {
		t.Fatal(err)
	}
	if got := PlainText(f.Description); got != "The longer summary of the show." {
		t.Fatalf("show description %q", got)
	}
	want := map[string]string{"Full": "The full notes, with HTML.\n\n• One", "Escaped": "Escaped & fine\n\nTwo", "None": ""}
	for _, e := range f.Episodes {
		if got := PlainText(e.Notes); got != want[e.Title] {
			t.Errorf("%s: notes %q, want %q", e.Title, got, want[e.Title])
		}
	}
}

// Pam's host fixtures (B1-T47): every feed's text is valid, within its
// cap, and the raw-HTML one reads as its HTML says.
func TestNotesFromHostFeeds(t *testing.T) {
	for _, w := range hostFeeds {
		name := w.file
		b, err := os.ReadFile("testdata/feeds/" + name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Parse(strings.NewReader(string(b)))
		if err != nil {
			continue // the ones that aren't feeds have their own tests
		}
		check := func(what, s string, max int) {
			if len(s) > max || !utf8.ValidString(s) || strings.Contains(s, "\r") || strings.Contains(s, "<p>") ||
				strings.Contains(s, "&amp;") || strings.Contains(s, "\n\n\n\n") {
				t.Errorf("%s %s: %q", name, what, s)
			}
		}
		check("show.txt", ShowText(f), MaxShowText)
		for i := range f.Episodes {
			check(f.Episodes[i].Title, EpisodeText(&f.Episodes[i]), MaxEpisodeText)
		}
	}
	b, _ := os.ReadFile("testdata/feeds/rawhtml.xml")
	f, err := Parse(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ShowText(f), "Hand Made Radio\nHand Made\n\nA show made by hand.\nSince 2019.\n"; got != want {
		t.Fatalf("rawhtml show.txt %q, want %q", got, want)
	}
	if got := EpisodeText(&f.Episodes[0]); !strings.HasSuffix(got, "\n\nRain.\nWind.\n\nMore: notes\n") {
		t.Fatalf("rawhtml episode text %q", got)
	}
}
