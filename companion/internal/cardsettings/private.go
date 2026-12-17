// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// What never goes on the card: secrets, and what only makes sense on one
// computer. The briefing's parts have settings of their own types, added
// over time, so private ones are known by name (secretWords, localWords):
// name a new setting with one of these words and it stays here. The same
// rules apply to what is read from a card, so a card can't bring a command
// to run or an address to send a briefing to.

var secretWords = []string{"key", "apikey", "token", "secret", "password", "passphrase", "passwd", "auth", "authorization",
	"credential", "credentials", "cookie", "cookies", "header", "headers", "signature", "sig"}

var localWords = []string{"path", "paths", "dir", "folder", "file", "cache", "command", "cmd", "script", "args", "env",
	"bin", "binary", "executable", "socket",
	// the scheduled briefing (DB-T07) is made by the computer the card is
	// left plugged into: on every computer, each would make one
	"schedule",
	// a cloud voice's go-ahead to send the script away (DB-T13): each
	// computer's own, so a card doesn't bring it to another
	"consent"}

// addressWords are a service's address (the local Ollama), outside sections.
var addressWords = []string{"url", "endpoint", "host", "port", "server", "address"}

// hasWord says a setting's name (api_key, apiKey, base-url) has one of words.
func hasWord(name string, words []string) bool {
	var b strings.Builder
	for i, r := range name {
		if r >= 'A' && r <= 'Z' && i > 0 && name[i-1] >= 'a' && name[i-1] <= 'z' {
			b.WriteByte('_')
		}
		b.WriteRune(r)
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(b.String()), func(r rune) bool { return r == '_' || r == '-' || r == '.' || r == ' ' }) {
		if slices.Contains(words, w) {
			return true
		}
	}
	return false
}

// secretURL says a URL signs its reader in: a user or password in it, or a
// parameter such as token= or auth=.
func secretURL(s string) bool {
	if !strings.Contains(s, "://") {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return true // can't tell
	}
	if u.User != nil {
		return true
	}
	for k := range u.Query() {
		if hasWord(k, secretWords) {
			return true
		}
	}
	return false
}

// hasSecretURL looks for one anywhere in v.
func hasSecretURL(v any) bool {
	switch v := v.(type) {
	case string:
		return secretURL(v)
	case []any:
		return slices.ContainsFunc(v, hasSecretURL)
	}
	return false
}

// privateField says a field stays here. section is the kind of the
// briefing section it's in, or "" elsewhere.
func privateField(section, name string, v any) bool {
	if section != "" && headerNames(name, v) {
		return false
	}
	if s, ok := v.(string); ok && section == "url" && name == "path" && !strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "~") {
		return false // where a field is in the JSON (DB-T06), not a file
	}
	if hasWord(name, secretWords) || hasWord(name, localWords) || hasSecretURL(v) {
		return true
	}
	if section == "" {
		return hasWord(name, addressWords)
	}
	return privateLinks && (name == "calendars" || name == "ics" || (section == "instapaper" && name == "url"))
}

// privateLinks keeps a calendar's ICS address and Instapaper's feed here:
// whoever has one reads the calendar or the list. Setting it to false is
// all it takes for them to travel (one with a password or token in it
// still doesn't).
const privateLinks = true

var headerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)

// headerNames says a section's headers field has only the headers' names
// (a url section's, DB-T06: their values are in the keychain). Anything
// else in it, such as "Authorization: Bearer ...", is private.
func headerNames(name string, v any) bool {
	l, ok := v.([]any)
	return ok && name == "headers" && !slices.ContainsFunc(l, func(x any) bool {
		s, ok := x.(string)
		return !ok || !headerName.MatchString(s)
	})
}

// strip is v without its private fields, at any depth, and their names.
func strip(section string, v any) (any, []string) {
	var held []string
	switch v := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, x := range v {
			if privateField(section, k, x) {
				held = append(held, k)
				continue
			}
			y, h := strip(section, x)
			out[k] = y
			held = append(held, h...)
		}
		slices.Sort(held)
		return out, slices.Compact(held)
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			y, h := strip(section, x)
			out[i] = y
			held = append(held, h...)
		}
		slices.Sort(held)
		return out, slices.Compact(held)
	}
	return v, nil
}

// overlay is a shared value with this computer's private fields put back.
func overlay(section string, old, shared any) any {
	switch n := shared.(type) {
	case map[string]any:
		o, _ := old.(map[string]any)
		for k, x := range o {
			if privateField(section, k, x) {
				n[k] = x
			} else if y, ok := n[k]; ok {
				n[k] = overlay(section, x, y)
			}
		}
	case []any:
		if o, ok := old.([]any); ok && len(o) == len(n) {
			for i := range n {
				n[i] = overlay(section, o[i], n[i])
			}
		}
	}
	return shared
}

func sectionKind(v any) string {
	m, _ := v.(map[string]any)
	k, _ := m["kind"].(string)
	return k
}

// localSection says a briefing section is this computer's only: one that
// runs a command or script.
func localSection(v any) bool {
	m, ok := v.(map[string]any)
	if !ok || m["kind"] == nil || sectionKind(v) == "command" {
		return true
	}
	for k := range m {
		if hasWord(k, []string{"command", "cmd", "script"}) {
			return true
		}
	}
	return false
}
