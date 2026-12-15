// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// Show is a show to subscribe to: from an OPML file or a search.
type Show struct {
	Title   string `json:"title"`
	Author  string `json:"author,omitempty"`
	FeedURL string `json:"feed_url"`
	Artwork string `json:"artwork,omitempty"`
}

type outline struct {
	Text     string    `xml:"text,attr"`
	Title    string    `xml:"title,attr"`
	Type     string    `xml:"type,attr"`
	XMLURL   string    `xml:"xmlUrl,attr"`
	Outlines []outline `xml:"outline"`
}

// ErrNotOPML is a file that isn't an OPML subscription list.
var ErrNotOPML = errors.New("not an OPML file")

// ParseOPML reads the feeds of an OPML file (podcast apps' export), in
// order, from nested outlines too. Duplicate feeds are left out.
func ParseOPML(r io.Reader) ([]Show, error) {
	var doc struct {
		XMLName xml.Name
		Body    struct {
			Outlines []outline `xml:"outline"`
		} `xml:"body"`
	}
	d := xml.NewDecoder(r)
	d.Strict = false
	d.CharsetReader = charsetReader
	if err := d.Decode(&doc); err != nil || !strings.EqualFold(doc.XMLName.Local, "opml") {
		return nil, ErrNotOPML
	}
	var out []Show
	seen := map[string]bool{}
	var walk func([]outline)
	walk = func(os []outline) {
		for _, o := range os {
			if u := strings.TrimSpace(o.XMLURL); u != "" && !seen[u] {
				seen[u] = true
				t := clean(o.Title)
				if t == "" {
					t = clean(o.Text)
				}
				out = append(out, Show{Title: t, FeedURL: u})
			}
			walk(o.Outlines)
		}
	}
	walk(doc.Body.Outlines)
	return out, nil
}
