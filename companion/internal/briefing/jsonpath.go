// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"quaver/internal/podcast"
)

// The path syntax of a url section's fields (DB-T06):
//
//	current.temp       a key in a key
//	items[].title      every element of a list: one item each
//	items[0].title     one element; [-1] is the last
//	["odd.key"].x      a key with dots, brackets or spaces in it

// step is one part of a path: a key, an index, or every element.
type step struct {
	key   string
	index int
	kind  stepKind
}

type stepKind int

const (
	stepKey stepKind = iota
	stepIndex
	stepEach
)

func (s step) String() string {
	switch s.kind {
	case stepIndex:
		return "[" + strconv.Itoa(s.index) + "]"
	case stepEach:
		return "[]"
	}
	return "[" + strconv.Quote(s.key) + "]"
}

// parsePath reads a path. A leading "$" (JSONPath's root) is allowed.
func parsePath(p string) ([]step, error) {
	bad := func(why string) ([]step, error) { return nil, fmt.Errorf("the path %q %s", p, why) }
	s := strings.TrimSpace(p)
	s = strings.TrimPrefix(s, "$")
	s = strings.TrimPrefix(s, ".")
	var out []step
	for first := true; s != ""; first = false {
		if s[0] == '[' {
			if strings.HasPrefix(s, `["`) {
				q, err := strconv.QuotedPrefix(s[1:])
				if err != nil || !strings.HasPrefix(s[1+len(q):], "]") {
					return bad(`has a [" without its "]`)
				}
				k, _ := strconv.Unquote(q)
				out = append(out, step{key: k})
				s = s[len(q)+2:]
				continue
			}
			in, rest, ok := strings.Cut(s[1:], "]")
			if !ok {
				return bad("has a [ without its ]")
			}
			if in == "" || in == "*" {
				out = append(out, step{kind: stepEach})
			} else if n, err := strconv.Atoi(in); err == nil {
				out = append(out, step{kind: stepIndex, index: n})
			} else {
				return bad("has [" + in + "]: use [] for every element, or a number")
			}
			s = rest
			continue
		}
		if s[0] == '.' {
			s = s[1:]
		} else if !first {
			return bad("needs a . after ]")
		}
		n := strings.IndexAny(s, ".[")
		if n < 0 {
			n = len(s)
		}
		if n == 0 {
			return bad("has an empty part")
		}
		out = append(out, step{key: s[:n]})
		s = s[n:]
	}
	if len(out) == 0 {
		return bad("is empty")
	}
	return out, nil
}

// walk follows steps without a stepEach; ok is false when there's nothing
// there.
func walk(v any, steps []step) (any, bool) {
	for _, s := range steps {
		switch s.kind {
		case stepKey:
			m, ok := v.(map[string]any)
			if !ok {
				return nil, false
			}
			if v, ok = m[s.key]; !ok {
				return nil, false
			}
		case stepIndex:
			a, ok := v.([]any)
			i := s.index
			if i < 0 {
				i += len(a)
			}
			if !ok || i < 0 || i >= len(a) {
				return nil, false
			}
			v = a[i]
		}
	}
	return v, true
}

// field is a FieldConfig with its path read.
type field struct {
	label, name string // name is its key in Item.Fields
	path        string
	list        string // the path to its innermost list ("" for none)
	depth       int    // the number of lists it's in
	rest        []step // from the list's element to the value
	steps       []step
}

func parseFields(fcs []FieldConfig) ([]field, error) {
	if len(fcs) == 0 {
		return nil, errors.New("it's JSON: choose its fields (fields: in briefing.yaml, or --field)")
	}
	taken := map[string]bool{}
	for _, fc := range fcs {
		if fc.Label != "" {
			if taken[fc.Label] {
				return nil, fmt.Errorf("two fields have the label %q", fc.Label)
			}
			taken[fc.Label] = true
		}
	}
	var out []field
	for _, fc := range fcs {
		steps, err := parsePath(fc.Path)
		if err != nil {
			return nil, err
		}
		f := field{label: fc.Label, name: fc.Label, path: fc.Path, steps: steps, rest: steps}
		for i, s := range steps {
			if s.kind == stepEach {
				f.depth++
				f.rest = steps[i+1:]
				f.list = pathKey(steps[:i+1])
			}
		}
		if f.name == "" { // the last key, or the whole path if that's taken
			f.name = fc.Path
			for _, s := range slices.Backward(steps) {
				if s.kind == stepKey {
					if !taken[s.key] {
						f.name = s.key
					}
					break
				}
			}
			taken[f.name] = true
		}
		out = append(out, f)
	}
	return out, nil
}

func pathKey(steps []step) string {
	var b strings.Builder
	for _, s := range steps {
		b.WriteString(s.String())
	}
	return b.String()
}

// decodeJSON reads one JSON value, its numbers as they're written (so a
// fact says "21.50" when the source does).
func decodeJSON(b []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("there's more after the JSON value")
	}
	return v, nil
}

// pickItems makes items of a JSON document's fields. The fields in the
// same list make one item per element; a field in an outer list joins the
// items of the lists inside it (leagues[].name with
// leagues[].games[].score). The fields in no list make one item. At most
// max items (0: all). missing are the paths that gave nothing in any item.
func pickItems(doc any, fcs []FieldConfig, max int) (items []Item, missing []string, err error) {
	fields, err := parseFields(fcs)
	if err != nil {
		return nil, nil, err
	}
	// The item groups: the innermost lists, in the fields' order.
	var groups []field
	for _, f := range fields {
		inner := func(o field) bool { return f.list != "" && o.list != f.list && strings.HasPrefix(o.list, f.list) }
		same := func(o field) bool { return o.list == f.list }
		if !slices.ContainsFunc(fields, inner) && !slices.ContainsFunc(groups, same) {
			groups = append(groups, f)
		}
	}
	seen := map[string]bool{}
	empty := false // a list was there with nothing in it: no news, not an error
	for _, g := range groups {
		rows := expandRows(doc, g.steps[:len(g.steps)-len(g.rest)], &empty)
		for _, row := range rows {
			it := Item{Fields: map[string]string{}}
			var said []string
			for _, f := range fields {
				if f.list != g.list && (f.list == "" || !strings.HasPrefix(g.list, f.list)) {
					continue
				}
				v, ok := walk(row[f.depth], f.rest)
				s := ""
				if ok {
					s = scalar(v)
				}
				if s == "" {
					continue
				}
				seen[f.path] = true
				it.Fields[f.name] = s
				if f.label != "" {
					s = f.label + ": " + s
				}
				said = append(said, s)
			}
			if len(said) > 0 {
				it.Text = sentence(strings.Join(said, ", "))
				items = append(items, it)
			}
		}
	}
	for _, f := range fields {
		if !seen[f.path] {
			missing = append(missing, f.path)
		}
	}
	if len(items) == 0 && !empty {
		return nil, missing, fmt.Errorf("nothing to say at %s (the JSON is %s)", strings.Join(missing, ", "), shape(doc))
	}
	if max > 0 && len(items) > max {
		items = items[:max]
	}
	return items, missing, nil
}

// expandRows is each combination of list elements a path goes through: row[0]
// is the document, row[n] the element of the n-th list.
func expandRows(doc any, steps []step, empty *bool) [][]any {
	rows := [][]any{{doc}}
	from := 0
	for i, s := range steps {
		if s.kind != stepEach {
			continue
		}
		var next [][]any
		for _, r := range rows {
			v, ok := walk(r[len(r)-1], steps[from:i])
			a, isList := v.([]any)
			if ok && (v == nil || isList && len(a) == 0) {
				*empty = true
			}
			for _, e := range a {
				next = append(next, append(slices.Clone(r), e))
			}
		}
		rows, from = next, i+1
	}
	return rows
}

// scalar is a JSON value in words: a list of plain values is joined with
// commas; "" for null, an object, or nothing.
func scalar(v any) string {
	switch v := v.(type) {
	case string:
		return cleanText(v)
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	case []any:
		var out []string
		for _, e := range v {
			if _, nested := e.([]any); nested {
				return ""
			}
			if s := scalar(e); s != "" {
				out = append(out, s)
			}
		}
		return strings.Join(out, ", ")
	}
	return ""
}

// shape describes a document, to help fix a path.
func shape(v any) string {
	switch v := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, cleanText(k))
		}
		slices.Sort(keys)
		if len(keys) > 12 {
			keys = append(keys[:12], "...")
		}
		return "an object with: " + strings.Join(keys, ", ")
	case []any:
		return fmt.Sprintf("a list of %d: start the path with []", len(v))
	}
	return "a single value"
}

// sentence ends a text as one, so a writer can say one after another.
func sentence(s string) string {
	if s == "" || strings.ContainsAny(s[len(s)-1:], ".!?") || strings.HasSuffix(s, "…") {
		return s
	}
	return s + "."
}

// maxText is the longest text taken from a url or command item.
const maxText = 2000

// cleanText makes text from outside one safe line: valid UTF-8, no
// control characters (a terminal's colours and the like), not too long.
func cleanText(s string) string {
	s = ansi.ReplaceAllString(podcast.ValidUTF8(s), "")
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	return podcast.Cut(strings.Join(strings.Fields(s), " "), maxText)
}
