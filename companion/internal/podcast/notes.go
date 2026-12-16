// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"fmt"
	"html"
	"strings"
	"time"
	"unicode/utf8"
)

// B1-T59: the show's description and each episode's show notes, as plain
// text files on the card for the player (B1-T60). The formats are a
// contract with the firmware (docs/quaver/DESIGN.md): UTF-8, LF.
//
//	show.txt                 episode sidecar (<episode file>.txt)
//	<show title>             <episode title>
//	<author, may be empty>   <YYYY-MM-DD> · <duration>   (" · <duration>" only with one)
//	                         (blank)
//	(blank)                  <notes paragraphs, blank lines between>
//	<description paragraphs>

// The files' sizes, at most: the whole file, cut at a word with "…".
const (
	MaxShowText    = 4000
	MaxEpisodeText = 16000
)

// ShowText is the show's show.txt. The description is left out when the
// feed has none.
func ShowText(f *Feed) string {
	head := oneLine(f.Title) + "\n" + oneLine(f.Author) + "\n"
	return withBody(head, PlainText(f.Description), MaxShowText)
}

// EpisodeText is the episode's sidecar, or "" when it has no notes (then
// no file is written).
func EpisodeText(e *Episode) string {
	body := PlainText(e.Notes)
	if body == "" {
		return ""
	}
	date := "0000-00-00" // as in the file name: the feed gives none
	if !e.Published.IsZero() {
		date = e.Published.Format("2006-01-02")
	}
	if d := HumanDuration(e.Duration); d != "" {
		date += " · " + d
	}
	return withBody(oneLine(e.Title)+"\n"+date+"\n", body, MaxEpisodeText)
}

func withBody(head, body string, max int) string {
	if body == "" {
		return Cut(head, max)
	}
	return Cut(head+"\n"+body, max-1) + "\n"
}

// oneLine is s on one line, its whitespace collapsed.
func oneLine(s string) string { return strings.Join(strings.Fields(ValidUTF8(s)), " ") }

// HumanDuration is d as "2 h 14 min", "2 h", "45 min" (rounded to the
// minute, at least 1 min), or "" for none.
func HumanDuration(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	m := int((d + 30*time.Second) / time.Minute)
	switch h := m / 60; {
	case m == 0:
		return "1 min"
	case h == 0:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h", h)
	default:
		return fmt.Sprintf("%d h %d min", h, m%60)
	}
}

// Cut is s in at most max bytes: whole, or cut at a word boundary (else
// at a character) with "…" after it.
func Cut(s string, max int) string {
	if len(s) <= max {
		return s
	}
	const ell = "…"
	limit := max - len(ell)
	if limit <= 0 {
		return ""
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	// back to the last space or line break, unless that's far back (a
	// very long word, a URL): then at the character
	if i := strings.LastIndexAny(s[:cut+1], " \n"); i > 0 && i > limit-200 {
		cut = i
	}
	return strings.TrimRight(s[:cut], " \n") + ell
}

// longest is the longest of the sources as plain text, the first of equals
// (the sources come by preference).
func longest(sources ...string) string {
	best, n := "", 0
	for _, s := range sources {
		if l := len(PlainText(s)); l > n {
			best, n = s, l
		}
	}
	return best
}

// PlainText turns a feed's description (HTML, or plain text) into plain
// text: paragraphs with a blank line between, lines in them as the HTML
// breaks them. <p>, headings, <div> and the like are paragraphs, <br> a
// line break, list items "• " lines; links are their text (a bare URL
// stays), entities are decoded, whitespace in a paragraph collapses, and
// every other tag goes (scripts and styles with their content). Plain text
// keeps its own line breaks. Timestamps ("12:34 Topic") stay as written.
func PlainText(s string) string {
	s = strings.ReplaceAll(ValidUTF8(s), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if strings.TrimSpace(s) == "" {
		return ""
	}
	var w textWriter
	if !hasHTML(s) {
		for _, line := range strings.Split(s, "\n") {
			w.text(html.UnescapeString(line))
			w.br()
		}
		return w.String()
	}
	for len(s) > 0 {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			w.text(html.UnescapeString(s))
			break
		}
		if i > 0 {
			w.text(html.UnescapeString(s[:i]))
			s = s[i:]
			continue
		}
		rest, ok := w.tag(s)
		if !ok { // a "<" that isn't a tag: text
			w.text("<")
			s = s[1:]
			continue
		}
		s = rest
	}
	return w.String()
}

// hasHTML reports whether s has an HTML tag, or a character reference that
// stands for one ("&lt;p&gt;" twice escaped is still text here).
func hasHTML(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '<' || i+1 >= len(s) {
			continue
		}
		c := s[i+1]
		if c == '/' || c == '!' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			if j := strings.IndexByte(s[i:], '>'); j > 0 {
				return true
			}
		}
	}
	return false
}

// textWriter builds the plain text: lines, and paragraphs (a blank line
// between). Text within a line has its whitespace collapsed.
type textWriter struct {
	paras [][]string // the paragraphs' lines
	line  strings.Builder
	space bool // whitespace seen since the line's last word
	skip  string
}

func (w *textWriter) text(s string) {
	if w.skip != "" { // a script's or style's
		return
	}
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == ' ' || r == '\f' || r == '\v' {
			w.space = true
			continue
		}
		if w.space && w.line.Len() > 0 {
			w.line.WriteByte(' ')
		}
		w.space = false
		w.line.WriteRune(r)
	}
}

// br ends the line (an empty line ends the paragraph).
func (w *textWriter) br() {
	l := w.line.String()
	w.line.Reset()
	w.space = false
	if len(w.paras) == 0 {
		w.paras = append(w.paras, nil)
	}
	last := &w.paras[len(w.paras)-1]
	switch {
	case l != "":
		*last = append(*last, l)
	case len(*last) > 0:
		w.paras = append(w.paras, nil) // a blank line: a new paragraph
	}
}

// endLine ends the line if it has text (a list item's end: never a blank
// line).
func (w *textWriter) endLine() {
	if w.line.Len() > 0 {
		w.br()
	}
}

// para ends the paragraph.
func (w *textWriter) para() {
	w.br()
	if last := w.paras[len(w.paras)-1]; len(last) > 0 {
		w.paras = append(w.paras, nil)
	}
}

func (w *textWriter) String() string {
	w.br()
	var out []string
	for _, p := range w.paras {
		if len(p) > 0 {
			out = append(out, strings.Join(p, "\n"))
		}
	}
	return strings.Join(out, "\n\n")
}

// tag reads the tag (or comment, or CDATA section) s starts with and acts
// on it; false if s doesn't start with one.
func (w *textWriter) tag(s string) (rest string, ok bool) {
	switch {
	case strings.HasPrefix(s, "<!--"):
		if i := strings.Index(s, "-->"); i >= 0 {
			return s[i+3:], true
		}
		return "", true
	case strings.HasPrefix(s, "<![CDATA["): // CDATA inside CDATA: its text
		body := s[9:]
		end := strings.Index(body, "]]>")
		if end < 0 {
			end = len(body)
		}
		w.text(body[:end])
		return body[min(end+3, len(body)):], true
	}
	if len(s) < 2 {
		return s, false
	}
	j := 1
	closing := s[j] == '/'
	if closing {
		j++
	}
	if s[j] == '!' || s[j] == '?' { // <!DOCTYPE …>, <?xml …?>
		if i := strings.IndexByte(s, '>'); i >= 0 {
			return s[i+1:], true
		}
		return s, false
	}
	start := j
	for j < len(s) && (s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] >= '0' && s[j] <= '9' || s[j] == ':' || s[j] == '-') {
		j++
	}
	if j == start || !(s[start] >= 'a' && s[start] <= 'z' || s[start] >= 'A' && s[start] <= 'Z') {
		return s, false
	}
	name := strings.ToLower(s[start:j])
	if k := strings.LastIndexByte(name, ':'); k >= 0 { // a prefixed element
		name = name[k+1:]
	}
	// to the tag's end, past quoted attribute values
	var quote byte
	end := -1
	for k := j; k < len(s); k++ {
		c := s[k]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			end = k
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return s, false
	}
	rest = s[end+1:]
	if w.skip != "" { // inside a script or style: only its end counts
		if closing && name == w.skip {
			w.skip = ""
		}
		return rest, true
	}
	switch name {
	case "script", "style", "head", "title":
		if !closing && !strings.HasSuffix(s[:end], "/") {
			w.skip = name
		}
	case "br":
		w.br()
	case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "pre", "section", "article",
		"header", "footer", "table", "tr", "ul", "ol", "dl", "hr", "figure", "address", "aside", "nav":
		w.para()
	case "li", "dt", "dd":
		w.endLine()
		if !closing && name == "li" {
			w.text("•")
			w.space = true
		}
	case "td", "th":
		if closing {
			w.space = true
		}
	}
	return rest, true
}
