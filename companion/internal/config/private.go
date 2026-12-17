// SPDX-License-Identifier: GPL-2.0-or-later

package config

import (
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// A URL may sign its reader in (a paid podcast's feed, a server behind a
// proxy). Such a login stays in config.yaml, and in the vault (SET-T01): a
// card's other files, cards.yaml and the logs get the URL without it
// (HideLogin), and SameFeed still knows which one it is.

// SecretWords are the words in a setting's or parameter's name that say
// its value is a secret.
var SecretWords = []string{"key", "apikey", "token", "secret", "password", "passphrase", "passwd", "auth", "authorization",
	"credential", "credentials", "cookie", "cookies", "header", "headers", "signature", "sig"}

// HasWord says a setting's name (api_key, apiKey, base-url) has one of words.
func HasWord(name string, words []string) bool {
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

// SecretURL says a URL signs its reader in: a user or password in it, or a
// parameter such as token= or auth=.
func SecretURL(s string) bool {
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
		if HasWord(k, SecretWords) {
			return true
		}
	}
	return false
}

// hiddenLogin is what HideLogin writes for a login.
const hiddenLogin = "***"

// HideLogin is a URL with *** for the login in it, if there's one.
func HideLogin(s string) string {
	if !SecretURL(s) {
		return s
	}
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		scheme, _, _ := strings.Cut(strings.TrimSpace(s), "://")
		return scheme + "://" + hiddenLogin
	}
	out := u.Scheme + "://"
	if u.User != nil {
		out += hiddenLogin + "@"
	}
	out += u.Host + u.EscapedPath()
	if u.RawQuery != "" {
		parts := strings.Split(u.RawQuery, "&")
		for i, p := range parts {
			k, _, _ := strings.Cut(p, "=")
			if name, err := url.QueryUnescape(k); err != nil || HasWord(name, SecretWords) {
				parts[i] = k + "=" + hiddenLogin
			}
		}
		out += "?" + strings.Join(parts, "&")
	}
	return out
}

var anyURL = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>\\|]+`)

// HideLogins is text with each URL in it as HideLogin has it.
func HideLogins(text string) string {
	if !strings.Contains(text, "://") {
		return text
	}
	return anyURL.ReplaceAllStringFunc(text, HideLogin)
}

// HideLoginsIn is a writer for a log: each write is one line.
func HideLoginsIn(w io.Writer) io.Writer { return hider{w} }

type hider struct{ w io.Writer }

func (h hider) Write(b []byte) (int, error) {
	if _, err := io.WriteString(h.w, HideLogins(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

func loginHidden(u string) bool {
	return strings.Contains(u, "://"+hiddenLogin) || strings.Contains(u, "="+hiddenLogin)
}

// SameFeed reports whether two feed URLs are the same feed: the scheme and
// host in any case, and a trailing / or not (the path is compared as is).
// One read from a card may have its login hidden.
func SameFeed(a, b string) bool {
	if feedKey(a) == feedKey(b) {
		return true
	}
	return loginHidden(a) != loginHidden(b) && feedKey(HideLogin(a)) == feedKey(HideLogin(b))
}

func (p *DevicePodcasts) hideLogins() {
	if slices.ContainsFunc(p.Selected, SecretURL) {
		p.Selected = slices.Clone(p.Selected)
		for i, u := range p.Selected {
			p.Selected[i] = HideLogin(u)
		}
	}
}

func (d *Device) hideLogins() {
	d.Server = HideLogin(d.Server)
	d.Podcasts.hideLogins()
}

// MarshalYAML and UnmarshalYAML keep logins out of device.yaml and the
// copies of it in cards.yaml.
func (d Device) MarshalYAML() (any, error) {
	type plain Device
	d.hideLogins()
	return plain(d), nil
}

// UnmarshalYAML reads one an older quaver wrote the same way.
func (d *Device) UnmarshalYAML(n *yaml.Node) error {
	type plain Device
	if err := n.Decode((*plain)(d)); err != nil {
		return err
	}
	d.hideLogins()
	return nil
}
