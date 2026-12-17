// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"regexp"
	"slices"
	"strings"

	"quaver/internal/config"
)

// What never goes in settings.json, which anyone with the card can read:
//
//   - secrets (travels). They go in the card's vault (SET-T01), once the
//     user has chosen a passphrase; until then they stay here.
//   - what only makes sense on one computer. It's in that computer's
//     profile, in the vault (SET-T02). Nothing else brings a command to run
//     or an address to send a briefing to, and a profile only does once
//     someone enables it on this computer.
//
// The briefing's parts have settings of their own types, added over time,
// so both are known by name (config.SecretWords, localWords, addressWords):
// name a new setting with one of these words. The same rules apply to what
// is read from a card, which may have been edited by anyone.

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

func hasWord(name string, words []string) bool { return config.HasWord(name, words) }

func secretURL(s string) bool { return config.SecretURL(s) }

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

// privateField says a field isn't for settings.json. section is the kind of the
// briefing section it's in, or "" elsewhere.
func privateField(section, name string, v any) bool {
	if section != "" && headerNames(name, v) {
		return false
	}
	if s, ok := v.(string); ok && section == "url" && name == "path" && !strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "~") {
		return false // where a field is in the JSON (DB-T06), not a file
	}
	if hasWord(name, config.SecretWords) || hasWord(name, localWords) || hasSecretURL(v) {
		return true
	}
	if section == "" {
		return hasWord(name, addressWords)
	}
	return privateLinks && (name == "calendars" || name == "ics" || (section == "instapaper" && name == "url"))
}

// travels says a private field (privateField) goes in the vault: it's a
// secret, and not this computer's own.
func travels(section, name string, v any) bool {
	return privateField(section, name, v) && !hasWord(name, localWords) && !(section == "" && hasWord(name, addressWords))
}

// privateLinks keeps a calendar's ICS address and Instapaper's feed out of
// settings.json: whoever has one reads the calendar or the list. With false
// they'd travel there (one with a password or token in it still wouldn't).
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

// secretsOf is what strip leaves out of v and the vault takes: the same
// shape with only those fields, nil if there are none. An item of a list
// without any is nil, so the others keep their place.
func secretsOf(section string, v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, x := range v {
			if privateField(section, k, x) {
				if travels(section, k, x) && !empty(x) {
					out[k] = withoutLocal(x)
				}
			} else if y := secretsOf(section, x); y != nil {
				out[k] = y
			}
		}
		if len(out) > 0 {
			return out
		}
	case []any:
		out, any := make([]any, len(v)), false
		for i, x := range v {
			out[i] = secretsOf(section, x)
			any = any || out[i] != nil
		}
		if any {
			return out
		}
	}
	return nil
}

// withoutLocal is v without fields that are one computer's own.
func withoutLocal(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, x := range v {
			if !hasWord(k, localWords) {
				out[k] = withoutLocal(x)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = withoutLocal(x)
		}
		return out
	}
	return v
}

// withSecrets puts the vault's fields (secretsOf) back in v, and takes out
// those the vault no longer has. A field that's one computer's own isn't
// taken even from a vault.
func withSecrets(section string, v, secrets any) any {
	switch v := v.(type) {
	case map[string]any:
		m, _ := secrets.(map[string]any)
		for k, x := range v {
			if travels(section, k, x) {
				delete(v, k)
			} else if !privateField(section, k, x) {
				v[k] = withSecrets(section, x, m[k])
			}
		}
		for k, x := range m {
			if travels(section, k, x) {
				v[k] = withoutLocal(x)
			}
		}
	case []any:
		l, _ := secrets.([]any)
		for i, x := range v {
			var y any
			if len(l) == len(v) {
				y = l[i]
			}
			v[i] = withSecrets(section, x, y)
		}
	}
	return v
}

// overlay is a shared value with this computer's private fields put back;
// with a vault here (vaulted), only its own: the vault has the rest.
func overlay(section string, old, shared any, vaulted bool) any {
	switch n := shared.(type) {
	case map[string]any:
		o, _ := old.(map[string]any)
		for k, x := range o {
			if vaulted && travels(section, k, x) {
				continue
			}
			if privateField(section, k, x) {
				n[k] = x
			} else if y, ok := n[k]; ok {
				n[k] = overlay(section, x, y, vaulted)
			}
		}
	case []any:
		if o, ok := old.([]any); ok && len(o) == len(n) {
			for i := range n {
				n[i] = overlay(section, o[i], n[i], vaulted)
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
