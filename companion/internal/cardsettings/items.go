// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"quaver/internal/briefing"
	"quaver/internal/config"
	"quaver/internal/kids"
	"quaver/internal/profile"
)

// The items' keys. An item that isn't there is the setting's default, so a
// setting put back to its default is a tombstone too.
const (
	keyServer  = "server/"           // + config.ServerKey
	keyPodcast = "podcast/"          // + config.FeedKey
	keySetting = "setting/"          // + a name in prefs
	keySection = "briefing-section/" // + the section's id
	keyBrief   = "briefing/"         // + a name, or part/name
	keyOrder   = keyBrief + "order"  // the sections' ids, in order
	keyProfile = keyBrief + "profile/"
)

// prefs are the yes-or-no options of config.yaml that travel, off by
// default. auto_sync and notify don't: a server and a laptop differ.
var prefs = map[string]func(*config.Config) *bool{
	"auto_update_firmware": func(c *config.Config) *bool { return &c.AutoUpdateFirmware },
	"podcasts.cache":       func(c *config.Config) *bool { return &c.Podcasts.Cache },
}

type server struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username"`
}

type show struct {
	Title   string `json:"title"`
	FeedURL string `json:"feed_url"`
}

func isHTTP(u string) bool {
	k := config.FeedKey(u)
	return strings.HasPrefix(k, "http://") || strings.HasPrefix(k, "https://")
}

// as decodes a plain value into v.
func as(x, v any) bool {
	b, err := json.Marshal(x)
	return err == nil && json.Unmarshal(b, v) == nil
}

// share is an item's value as it may go on a card (v without its private
// fields, whose names are held), or false if it may not at all, or isn't a
// setting of this shape. Items both ways pass it. An unknown kind of item
// (a newer companion's) is carried along, without private fields.
func share(key string, v any) (out any, held []string, ok bool) {
	if strings.HasPrefix(key, keyProfiles) { // the vault's, never in the open
		return nil, nil, false
	}
	if fromKids(key) {
		if out, ok, done := shareKids(key, v); done {
			return out, nil, ok
		}
	}
	switch {
	case strings.HasPrefix(key, keyRemoved): // only the vault says so
		return nil, nil, false
	case strings.HasPrefix(key, keyServer):
		var s server
		if !as(v, &s) || !isHTTP(s.URL) || secretURL(s.URL) ||
			key != keyServer+config.ServerKey(config.Server{URL: s.URL, Username: s.Username}) {
			return nil, nil, false
		}
		return s, nil, true
	case strings.HasPrefix(key, keyPodcast):
		var s show
		if !as(v, &s) || !isHTTP(s.FeedURL) || secretURL(s.FeedURL) || key != keyPodcast+config.FeedKey(s.FeedURL) {
			return nil, nil, false
		}
		return s, nil, true
	case strings.HasPrefix(key, keySetting):
		name := strings.TrimPrefix(key, keySetting)
		_, isBool := v.(bool)
		switch {
		case name == "channel":
			return v, nil, v == config.ChannelStable || v == config.ChannelBeta
		case name == "update_check" || prefs[name] != nil:
			return v, nil, isBool
		}
	case strings.HasPrefix(key, keySection):
		m, isMap := v.(map[string]any)
		if !isMap || localSection(v) || m["id"] != strings.TrimPrefix(key, keySection) {
			return nil, nil, false
		}
		out, held = strip(sectionKind(v), v)
		return out, held, true
	case key == keyOrder:
		var ids []string
		return v, nil, as(v, &ids)
	}
	// briefing parts and unknown items: no part of the name may be private
	_, rest, _ := strings.Cut(key, "/")
	for _, name := range strings.Split(rest, "/") {
		if privateField("", name, v) {
			return nil, nil, false
		}
	}
	out, held = strip("", v)
	return out, held, true
}

// files are the settings files as they are on this computer.
type files struct {
	cfg *config.Config
	// brief is briefing.yaml; nil if there's none. It's read as plain
	// values, not briefing.Config, so a setting this version doesn't know
	// travels too.
	brief map[string]any
	// there: the file exists (and isn't empty). Without it nothing was
	// deleted: the folder is new, or was reset.
	cfgThere, briefThere bool
	// kids is kids.yaml (KM-T03): the zero Settings if there's none
	kids      *kids.Settings
	kidsThere bool
	// vaulted: this computer has a vault (SET-T01), which has the private
	// fields that travel
	vaulted bool
}

func briefPath() string { return briefing.Path() }

// briefingOK says this version's briefing can read briefing.yaml.
func (f *files) briefingOK() error {
	b, err := yaml.Marshal(f.brief)
	if err != nil {
		return err
	}
	c := &briefing.Config{}
	if err := yaml.Unmarshal(b, c); err != nil {
		return err
	}
	return c.Validate()
}

// readFile is a file's bytes; ok is false if it's missing or blank.
func readFile(p string) (b []byte, ok bool, err error) {
	b, err = os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	return b, err == nil && len(bytes.TrimSpace(b)) > 0, err
}

func readFiles() (*files, error) {
	f := &files{}
	var err error
	if _, f.cfgThere, err = readFile(config.Path()); err != nil {
		return nil, err
	}
	if f.cfg, err = config.Load(); err != nil {
		return nil, err
	}
	b, there, err := readFile(briefPath())
	if err != nil {
		return nil, err
	}
	if there {
		if err := yaml.Unmarshal(b, &f.brief); err != nil {
			return nil, fmt.Errorf("briefing.yaml: %w", err)
		}
		f.briefThere = f.brief != nil
	}
	f.kidsThere = kids.There()
	if f.kids, err = kids.Load(); err != nil {
		return nil, err
	}
	return f, nil
}

// there says the file an item is in exists.
func (f *files) there(key string) bool {
	key = strings.TrimPrefix(key, keyPrivate)
	if fromKids(key) {
		return f.kidsThere
	}
	if fromBriefing(key) {
		return f.briefThere
	}
	return f.cfgThere
}

func fromBriefing(key string) bool {
	return strings.HasPrefix(key, keyBrief) || strings.HasPrefix(key, keySection)
}

// empty says a briefing value is the same as not being there. false isn't:
// a part's option may be on by default.
func empty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}
	return false
}

// items are this computer's settings that may go in settings.json, with the
// private fields each one leaves out.
func (f *files) items() (map[string]json.RawMessage, map[string][]string) {
	out, held, _ := f.all()
	return out, held
}

// all is items, and the settings in these files that go in the vault
// instead: whole items (a podcast whose URL has a login), and the private
// fields of the others under keyPrivate + their key.
func (f *files) all() (out map[string]json.RawMessage, held map[string][]string, secret map[string]json.RawMessage) {
	out, held, secret = map[string]json.RawMessage{}, map[string][]string{}, map[string]json.RawMessage{}
	add := func(key string, v any) {
		// through JSON, so numbers and structs are as a card's are
		b, err := canon(v)
		if err != nil {
			return
		}
		if v, err = decode(b); err != nil {
			return
		}
		if x, ok := secretItem(key, v); ok {
			if b, err = canon(x); err == nil {
				secret[key] = b
			}
			return
		}
		section := ""
		if strings.HasPrefix(key, keySection) {
			section = sectionKind(v)
		}
		private := secretsOf(section, v)
		v, h, ok := share(key, v)
		if !ok {
			return
		}
		if private != nil {
			if b, err := canon(private); err == nil {
				secret[keyPrivate+key] = b
			}
		}
		if b, err = canon(v); err == nil {
			out[key] = b
			if len(h) > 0 {
				held[key] = h
			}
		}
	}
	for _, s := range f.cfg.Servers {
		add(keyServer+config.ServerKey(s), server{s.Name, s.URL, s.Username})
	}
	for _, s := range f.cfg.Podcasts.Subscriptions {
		add(keyPodcast+config.FeedKey(s.FeedURL), show{s.Title, s.FeedURL})
	}
	for name, field := range prefs {
		if *field(f.cfg) {
			add(keySetting+name, true)
		}
	}
	if !f.cfg.UpdateCheckOn() {
		add(keySetting+"update_check", false)
	}
	if f.cfg.Channel != "" {
		add(keySetting+"channel", f.cfg.Channel)
	}
	for name, v := range f.brief {
		part, isMap := v.(map[string]any)
		switch {
		case name == "sections":
			var ids []string
			for _, s := range sections(f.brief) {
				if id := sectionID(s); id != "" && !localSection(s) {
					add(keySection+id, s)
					ids = append(ids, id)
				}
			}
			if len(ids) > 0 {
				add(keyOrder, ids)
			}
		case isMap:
			for k, x := range part {
				if !empty(x) {
					add(keyBrief+name+"/"+k, x)
				}
			}
		case name == "enabled" && v == false: // the default
		case !empty(v):
			add(keyBrief+name, v)
		}
	}
	f.kidsItems(add)
	return out, held, secret
}

func sections(m map[string]any) []any { s, _ := m["sections"].([]any); return s }

func sectionID(v any) string {
	m, _ := v.(map[string]any)
	id, _ := m["id"].(string)
	return id
}

// apply puts the document's items in the files (in memory). What isn't in
// the document (this computer's only) stays.
func (f *files) apply(d *Doc, skip func(key string) bool) {
	keys := make([]string, 0, len(d.Items))
	for k := range d.Items {
		if !skip(k) {
			keys = append(keys, k)
		}
	}
	// new items are added in the order they were made
	sort.Slice(keys, func(i, j int) bool {
		a, b := d.Items[keys[i]], d.Items[keys[j]]
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			return a.UpdatedAt.Before(b.UpdatedAt)
		}
		return keys[i] < keys[j]
	})
	var order []string
	for _, k := range keys {
		it := d.Items[k]
		var v any
		if !it.Deleted {
			var err error
			if v, err = decode(it.Value); err != nil {
				continue
			}
		}
		switch {
		case strings.HasPrefix(k, keyServer):
			l := &f.cfg.Servers
			i := slices.IndexFunc(*l, func(s config.Server) bool { return keyServer+config.ServerKey(s) == k })
			var s server
			if v != nil && as(v, &s) { // removing one is each computer's own (side.Removed)
				put(l, i, config.Server{Name: s.Name, URL: s.URL, Username: s.Username})
			}
		case strings.HasPrefix(k, keyPodcast):
			l := &f.cfg.Podcasts.Subscriptions
			i := slices.IndexFunc(*l, func(s config.Subscription) bool { return keyPodcast+config.FeedKey(s.FeedURL) == k })
			var s show
			if v != nil && as(v, &s) {
				put(l, i, config.Subscription{Title: s.Title, FeedURL: s.FeedURL})
			} else if i >= 0 {
				*l = slices.Delete(*l, i, i+1)
			}
		case strings.HasPrefix(k, keySetting):
			name := strings.TrimPrefix(k, keySetting)
			b, isBool := v.(bool)
			switch field := prefs[name]; {
			case field != nil:
				*field(f.cfg) = b
			case name == "update_check":
				f.cfg.UpdateCheck = nil
				if isBool && !b {
					f.cfg.UpdateCheck = &b
				}
			case name == "channel":
				f.cfg.Channel, _ = v.(string)
			}
		case k == keyOrder:
			if v != nil {
				as(v, &order)
			}
		case strings.HasPrefix(k, keySection):
			f.setSection(strings.TrimPrefix(k, keySection), v)
		case strings.HasPrefix(k, keyBrief):
			f.setBrief(strings.TrimPrefix(k, keyBrief), v)
		case fromKids(k):
			f.applyKids(k, v, it)
		}
	}
	f.sortSections(order)
}

func put[T any](l *[]T, i int, v T) {
	if i < 0 {
		*l = append(*l, v)
	} else {
		(*l)[i] = v
	}
}

func (f *files) setSection(id string, v any) {
	l := sections(f.brief)
	i := slices.IndexFunc(l, func(s any) bool { return sectionID(s) == id })
	switch {
	case i >= 0 && localSection(l[i]): // one of this computer's has the id
		return
	case v != nil && !slices.Contains(briefing.Kinds, sectionKind(v)): // a newer quaver's: waits for an upgrade
		return
	case v == nil && i < 0:
		return
	case v == nil:
		l = slices.Delete(l, i, i+1)
	case i >= 0:
		l[i] = overlay(sectionKind(v), l[i], v, f.vaulted)
	default:
		l = append(l, v)
	}
	if f.brief == nil {
		f.brief = map[string]any{}
	}
	f.brief["sections"] = l
}

func (f *files) setBrief(name string, v any) {
	m := f.brief
	if part, k, ok := strings.Cut(name, "/"); ok {
		m, _ = f.brief[part].(map[string]any)
		if m == nil {
			if v == nil {
				return
			}
			m = map[string]any{}
			if f.brief == nil {
				f.brief = map[string]any{}
			}
			f.brief[part] = m
		}
		name = k
	}
	switch {
	case v == nil && (m == nil || empty(m[name])): // already the default
	case v == nil:
		delete(m, name)
	default:
		if m == nil {
			f.brief = map[string]any{}
			m = f.brief
		}
		m[name] = overlay("", m[name], v, f.vaulted)
	}
}

// sortSections puts the sections in the shared order; one that isn't in it
// (added on another computer meanwhile) goes last. This computer's own
// stay after the section they followed.
func (f *files) sortSections(order []string) {
	l := sections(f.brief)
	if len(l) == 0 || len(order) == 0 {
		return
	}
	var shared, out []any
	after := map[string][]any{} // the section before: this computer's own
	prev := ""
	for _, s := range l {
		if localSection(s) || sectionID(s) == "" {
			after[prev] = append(after[prev], s)
			continue
		}
		prev = sectionID(s)
		shared = append(shared, s)
	}
	pos := func(s any) int {
		if i := slices.Index(order, sectionID(s)); i >= 0 {
			return i
		}
		return len(order)
	}
	sort.SliceStable(shared, func(i, j int) bool {
		if a, b := pos(shared[i]), pos(shared[j]); a != b {
			return a < b
		}
		return pos(shared[i]) == len(order) && sectionID(shared[i]) < sectionID(shared[j])
	})
	out = append(out, after[""]...)
	for _, s := range shared {
		out = append(append(out, s), after[sectionID(s)]...)
	}
	f.brief["sections"] = out
}

// writeBrief writes briefing.yaml.
func (f *files) writeBrief() error {
	b, err := yaml.Marshal(f.brief)
	if err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	if fi, err := os.Stat(briefPath()); err == nil {
		perm = fi.Mode().Perm()
	}
	if f.vaulted {
		perm = 0o600 // private links came with it
	}
	return config.WriteAtomic(briefPath(), b, perm)
}

// label is an item for people: "podcast Hardcore History". It never has
// what an item of the vault is for: labels are kept and logged.
func label(key string, v json.RawMessage) string { return config.HideLogins(labelOf(key, v)) }

func labelOf(key string, v json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(v, &m)
	str := func(k, or string) string {
		if s, _ := m[k].(string); s != "" {
			or = s
		}
		if secretURL(or) { // a show without a title has its address as one
			if u, err := url.Parse(strings.TrimSpace(strings.Split(or, "|")[0])); err == nil && u.Host != "" {
				return "at " + u.Host
			}
			return "with a private address"
		}
		return or
	}
	_, rest, _ := strings.Cut(key, "/")
	switch {
	case strings.HasPrefix(key, keyRemoved):
		return removedLabel(key, v)
	case strings.HasPrefix(key, keyProfiles):
		return profile.Label(key, v)
	case strings.HasPrefix(key, keySecret):
		return secretLabel(key)
	case strings.HasPrefix(key, keyPrivate):
		return "private fields of " + label(rest, nil)
	case fromKids(key):
		return kidsLabel(key, v)
	case strings.HasPrefix(key, keyServer):
		return "server " + str("name", rest)
	case strings.HasPrefix(key, keyPodcast):
		return "podcast " + str("title", rest)
	case strings.HasPrefix(key, keySection):
		return "briefing section " + str("title", rest)
	case key == keyOrder:
		return "briefing section order"
	case strings.HasPrefix(key, keyProfile):
		return "About me: " + strings.TrimPrefix(key, keyProfile)
	case strings.HasPrefix(key, keyBrief):
		return "briefing " + strings.ReplaceAll(rest, "/", " ")
	}
	return rest
}
