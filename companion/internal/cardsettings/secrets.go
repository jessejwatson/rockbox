// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"encoding/json"
	"strings"

	"gopkg.in/yaml.v3"

	"quaver/internal/briefing"
	"quaver/internal/briefing/ai"
	"quaver/internal/briefing/voice"
	"quaver/internal/config"
	"quaver/internal/keychain"
)

// The vault's items (SET-T01). A setting that's secret as a whole keeps its
// key: podcast/<feed URL> with a login in it, briefing/writer/api_key.
const (
	// keyPrivate + a settings.json item's key: the fields it leaves out
	// (secretsOf), such as a calendar section's links
	keyPrivate = "private/"
	// keySecret + a keychain account: what's in the keychain. A server's
	// is keySecretServer + config.ServerKey: each computer may write its
	// URL a little differently
	keySecret       = "secret/"
	keySecretServer = keySecret + "server/"
)

// secret is a credential as it is in the vault.
type secret struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// ownRemoval says removing an item is one computer's own: signing out of a
// server, or removing it, leaves the others signed in (side.Removed).
func ownRemoval(key string) bool {
	return strings.HasPrefix(key, keyServer) || strings.HasPrefix(key, keySecretServer)
}

// secretItem is a setting that's secret as a whole, as it goes in the
// vault; false if it isn't one, or isn't well formed. Items both ways pass
// it.
func secretItem(key string, v any) (any, bool) {
	switch {
	case strings.HasPrefix(key, keyServer):
		var s server
		ok := as(v, &s) && isHTTP(s.URL) && secretURL(s.URL) &&
			key == keyServer+config.ServerKey(config.Server{URL: s.URL, Username: s.Username})
		return s, ok
	case strings.HasPrefix(key, keyPodcast):
		var s show
		ok := as(v, &s) && isHTTP(s.FeedURL) && secretURL(s.FeedURL) && key == keyPodcast+config.FeedKey(s.FeedURL)
		return s, ok
	case strings.HasPrefix(key, keyBrief) && key != keyOrder:
		private := false
		names := strings.Split(strings.TrimPrefix(key, keyBrief), "/")
		for i, name := range names {
			var x any // the value belongs to the last name
			if i == len(names)-1 {
				x = v
			}
			if privateField("", name, x) {
				if !travels("", name, x) {
					return nil, false
				}
				private = true
			}
		}
		return withoutLocal(v), private && !empty(v)
	}
	return nil, false
}

// takeSecret is the rule for an item read from a vault (parseWith). Who
// wrote it knew the passphrase, but it still has to be of the vault: an
// item of settings.json there would be in two places. Kinds it doesn't
// know (a newer companion's) are carried along.
func takeSecret(key string, v any) (any, bool) {
	switch {
	case strings.HasPrefix(key, keyProfiles):
		return v, true // used only once someone here enables it (profiles.go)
	case strings.HasPrefix(key, keySecret):
		var s secret
		ok := as(v, &s) && s.Value != "" && (s.Kind == keychain.KindPassword || s.Kind == keychain.KindAPIKey)
		return s, ok
	case strings.HasPrefix(key, keyRemoved):
		return takeRemoved(key, v)
	case strings.HasPrefix(key, keyPrivate):
		return v, strings.HasPrefix(key, keyPrivate+keyBrief) || strings.HasPrefix(key, keyPrivate+keySection)
	case strings.HasPrefix(key, keyServer), strings.HasPrefix(key, keyPodcast), strings.HasPrefix(key, keyBrief):
		return secretItem(key, v)
	}
	return v, !known(key)
}

// headers are the keychain accounts of a url section's headers.
func headerAccounts(section any) []string {
	m, _ := section.(map[string]any)
	sc := briefing.SectionConfig{ID: sectionID(section)}
	sc.URL, _ = m["url"].(string)
	if sc.ID == "" || localSection(section) || !headerNames("headers", m["headers"]) {
		return nil
	}
	var out []string
	for _, h := range m["headers"].([]any) {
		if a, err := briefing.HeaderAccount(sc, h.(string)); err == nil {
			out = append(out, a)
		}
	}
	return out
}

// accounts are the keychain accounts these settings use, by item key.
func (f *files) accounts() map[string]string {
	out := map[string]string{}
	for _, s := range f.cfg.Servers {
		out[keySecretServer+config.ServerKey(s)] = keychain.Account(s.Username, s.URL)
	}
	for _, s := range sections(f.brief) {
		for _, a := range headerAccounts(s) {
			out[keySecret+a] = a
		}
	}
	for _, p := range []string{voice.Azure, voice.Google} {
		out[keySecret+voice.KeyAccount(p)] = voice.KeyAccount(p)
	}
	out[keySecret+anthropicAccount] = anthropicAccount
	var c struct {
		Writer briefing.WriterConfig `yaml:"writer"`
	}
	if b, err := yaml.Marshal(f.brief); err == nil && yaml.Unmarshal(b, &c) == nil {
		if s, err := ai.Load(c.Writer); err == nil && s.Provider != ai.ProviderLocal {
			out[keySecret+s.KeyAccount()] = s.KeyAccount()
		}
	}
	return out
}

var anthropicAccount = ai.Settings{Provider: ai.ProviderAnthropic}.KeyAccount()

// account is the keychain account of one of the vault's credentials, or ""
// if nothing here uses it (yet): a server or section this computer
// doesn't have. An AI writer's key is for the address in its account, which
// is each computer's own setting, so it's kept for when that's set here.
func (f *files) account(key string, used map[string]string) string {
	if a := used[key]; a != "" {
		return a
	}
	if a := strings.TrimPrefix(key, keySecret); strings.HasPrefix(a, "briefing@") {
		return a
	}
	return ""
}

func secretLabel(key string) string {
	a := strings.TrimPrefix(key, keySecret)
	if s, ok := strings.CutPrefix(key, keySecretServer); ok {
		u, name, _ := strings.Cut(s, "|")
		return "password of " + name + " at " + config.HideLogin(u)
	}
	if u, ok := strings.CutPrefix(a, "briefing@"); ok {
		return "key of the briefing's writer at " + config.HideLogin(u)
	}
	if p, ok := strings.CutPrefix(a, "briefing:voice:"); ok {
		return "key of the " + voice.ProviderName(p) + " voice"
	}
	if h, ok := strings.CutPrefix(a, "briefing:"); ok {
		id, rest, _ := strings.Cut(h, ":")
		name, _, _ := strings.Cut(rest, "@")
		return "header " + name + " of briefing section " + id
	}
	return "a secret"
}

func secretValue(s keychain.Secret) json.RawMessage {
	b, _ := canon(secret{Kind: s.Kind, Value: s.Value})
	return b
}

// putSecrets puts the private fields of the vault's document back in the
// briefing. Its whole items are put there by apply.
func (f *files) putSecrets(d *Doc, skip func(string) bool) {
	for k, it := range d.Items {
		item, ok := strings.CutPrefix(k, keyPrivate)
		if !ok || skip(k) {
			continue
		}
		var v any
		if !it.Deleted {
			var err error
			if v, err = decode(it.Value); err != nil {
				continue
			}
		}
		if id, ok := strings.CutPrefix(item, keySection); ok {
			l := sections(f.brief)
			for i, s := range l {
				if sectionID(s) == id && !localSection(s) {
					l[i] = withSecrets(sectionKind(s), s, v)
				}
			}
			continue
		}
		m, name := f.brief, strings.TrimPrefix(item, keyBrief)
		if part, n, ok := strings.Cut(name, "/"); ok {
			m, _ = f.brief[part].(map[string]any)
			name = n
		}
		if x, ok := m[name]; ok {
			m[name] = withSecrets("", x, v)
		}
	}
}
