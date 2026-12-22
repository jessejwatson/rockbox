// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/briefing"
	"quaver/internal/briefing/after"
	"quaver/internal/briefing/ai"
	"quaver/internal/briefing/voice"
	"quaver/internal/config"
	"quaver/internal/kids"
	"quaver/internal/profile"
)

// SET-T02: no setting is silently kept on one computer. Every field of
// config.yaml, briefing.yaml and kids.yaml is in fieldClasses, and what the
// table says is what the code does: changing a field changes settings.json,
// the vault's secrets or the profile, whichever it's classed as, and nothing
// else.

type class string

const (
	shared  class = "shared"  // in .quaver/settings.json, for every computer
	vaulted class = "secret"  // in the vault (SET-T01), for every computer
	private class = "profile" // in a profile in the vault (SET-T02)
	here    class = "here"    // this computer's only, on purpose: why says it
)

type fieldClass struct {
	class class
	why   string
}

// fieldTypes are the types of the settings kept as maps in the file.
var fieldTypes = map[string]reflect.Type{
	"briefing.writer":   reflect.TypeOf(ai.Settings{}),
	"briefing.voice":    reflect.TypeOf(voice.Config{}),
	"briefing.after":    reflect.TypeOf(after.Settings{}),
	"briefing.schedule": reflect.TypeOf(briefing.Schedule{}),
}

// notInFile are fields of those types that the file doesn't have.
var notInFile = map[string]bool{"briefing.voice.voice": true} // it's voice.id there

// walk lists the fields under t, by their names in the file.
func walk(t reflect.Type, at string, out map[string]bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Struct {
		walk(t.Elem(), at+"[]", out)
		return
	}
	if m := fieldTypes[at]; m != nil && t.Kind() == reflect.Map {
		t = m
	}
	if t.Kind() != reflect.Struct || t == reflect.TypeOf(time.Time{}) {
		if !notInFile[at] {
			out[at] = true
		}
		return
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		switch {
		case !f.IsExported() || name == "-":
		case strings.Contains(opts, "inline"):
			walk(f.Type, at, out)
		case name == "":
			out[at+"."+f.Name+" (no yaml name)"] = true
		default:
			walk(f.Type, at+"."+name, out)
		}
	}
}

// fieldSamples has every field, with a value other than the default.
var fieldSamples = map[string]string{
	"config": `
servers: [{name: Home, url: "https://music.example", username: me}]
update_feed: https://feed.example/latest
channel: beta
auto_update_firmware: true
update_check: false
agent: {auto_sync: false, auto_mount: false, notify: false, watch_paths: [/mnt/h2]}
podcasts: {subscriptions: [{title: Show, feed_url: "https://pod.example/rss"}], cache: true}
sounds: {extra_dir: /home/me/sounds}
sync_settings_to_card: true
sync_about_to_card: true
`,
	"briefing": `
enabled: true
once_per_day: false
news_all_new: true
clothing_question: false
timezone: Australia/Sydney
cutoff_hour: 17
sections:
- {id: weather, kind: weather, enabled: true, title: T, instruction: I, place: Sydney, lat: -33.9, lon: 151.2}
- {id: calendar, kind: calendar, enabled: true, calendars: ["https://cal.example/a.ics"]}
- {id: news, kind: news, enabled: true, url: "https://news.example/rss", mode: headlines, max_items: 3, skip: [golf], relevant_only: true}
- {id: instapaper, kind: instapaper, enabled: true, url: "https://insta.example/rss", mode: headlines}
- {id: new-on-card, kind: new-on-card, enabled: true, episodes: true, albums: true}
- {id: url, kind: url, enabled: true, url: "https://api.example/x", fields: [{label: L, path: a.b}], headers: [X-Key], timeout: 20s}
- {id: command, kind: command, enabled: true, title: T, command: [/bin/date], shell: true, timeout: 20s}
profile: {about: A, name: N, commute: bike, commute_time: "07:45", work_hours: "08:30-17:00", clothing: C}
writer: {kind: ai, provider: local, url: "http://localhost:11434", model: m, timeout: 5m, max_words: 400, max_articles: 3, cloud_consent: true}
voice: {engine: azure, id: v, rate: 1.1, region: australiaeast, cloud_consent: true}
after: {mode: music, rules: R, length: one album, playlist: P, pick: rules}
schedule: {at: "05:30", days: [mon]}
`,
	"kids": `
allowed: [{kind: album, name: "A\tB", at: 2026-12-01T00:00:00Z}]
removed: [{kind: album, name: "C\tD", at: 2026-12-01T00:00:00Z}]
volume_max: -20
daily_minutes: 60
bedtime: {from: "19:30", to: "06:30"}
pin: {salt: "0011223344556677", hash: "0011223344556677", at: 2026-12-01T00:00:00Z}
`,
}

// fieldOther are the second values where the field has a shape.
var fieldOther = map[string]any{
	"config.channel":                           "stable",
	"config.servers[].url":                     "https://other.example",
	"config.podcasts.subscriptions[].feed_url": "https://other.example/rss",
	"kids.allowed[].kind":                      "artist",
	"kids.removed[].kind":                      "artist",
	"kids.pin.salt":                            "ff11223344556677",
	"kids.pin.hash":                            "ff11223344556677",
	"kids.bedtime.from":                        "20:00",
	"kids.bedtime.to":                          "07:00",
	"briefing.sections[].timeout":              "30s",
}

func another(at string, v any) any {
	if o, ok := fieldOther[at]; ok {
		return o
	}
	switch v := v.(type) {
	case bool:
		return !v
	case int:
		return v + 1
	case float64:
		return v + 1
	case string:
		return v + "x"
	case time.Time:
		return v.Add(time.Hour)
	case []any:
		return append([]any{another("", v[0])}, v[1:]...)
	}
	panic(fmt.Sprintf("%s: no second value for %T", at, v))
}

// itemsOf is what goes in settings.json, the vault and the profile with
// these three files.
func itemsOf(t *testing.T, file string, doc map[string]any) map[class]string {
	t.Helper()
	f := &files{cfg: &config.Config{}, kids: &kids.Settings{}}
	b, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	switch file {
	case "config":
		err = yaml.Unmarshal(b, f.cfg)
	case "briefing":
		err = yaml.Unmarshal(b, &f.brief)
	case "kids":
		err = yaml.Unmarshal(b, f.kids)
	}
	if err != nil {
		t.Fatal(err)
	}
	out := map[class]string{}
	put := func(c class, v any) { b, _ := json.Marshal(v); out[c] = string(b) }
	open, _, secrets := f.all()
	put(shared, open)
	put(vaulted, secrets)
	put(private, profile.Read(f.cfg, f.brief, profileRules, nil))
	return out
}

// fieldsOnCard changes each field of each sample in turn and says where
// what travels changed. A section's field is named with its kind too.
func fieldsOnCard(t *testing.T) map[string]map[string]string {
	out := map[string]map[string]string{}
	for file, text := range fieldSamples {
		root := map[string]any{}
		if err := yaml.Unmarshal([]byte(text), &root); err != nil {
			t.Fatal(err)
		}
		was := itemsOf(t, file, root)
		var visit func(m map[string]any, at, kind string)
		visit = func(m map[string]any, at, kind string) {
			for k, v := range m {
				p := at + "." + k
				if sub, ok := v.(map[string]any); ok {
					visit(sub, p, kind)
					continue
				}
				if l, ok := v.([]any); ok {
					if _, ok := l[0].(map[string]any); ok {
						for _, x := range l {
							x := x.(map[string]any)
							kd := kind
							if file == "briefing" && k == "sections" {
								kd, _ = x["kind"].(string)
							}
							visit(x, p+"[]", kd)
						}
						continue
					}
				}
				m[k] = another(p, v)
				if out[p] == nil {
					out[p] = map[string]string{}
				}
				now := itemsOf(t, file, root)
				var in []string
				for _, c := range []class{shared, vaulted, private} {
					if now[c] != was[c] {
						in = append(in, string(c))
					}
				}
				out[p][kind] = strings.Join(in, ", ")
				m[k] = v
			}
		}
		visit(root, file, "")
	}
	return out
}

// fieldClasses has every field. A briefing section's field may have a class
// of its own for a kind: "briefing.sections[instapaper].url".
var fieldClasses = map[string]fieldClass{
	"config.servers[].name":                    {shared, ""},
	"config.servers[].url":                     {shared, ""}, // the password is in the keychain
	"config.servers[].username":                {shared, ""},
	"config.channel":                           {shared, ""},
	"config.auto_update_firmware":              {shared, ""},
	"config.update_check":                      {shared, ""},
	"config.podcasts.subscriptions[].title":    {shared, ""},
	"config.podcasts.subscriptions[].feed_url": {shared, ""},
	"config.podcasts.cache":                    {shared, ""},
	"config.update_feed":                       {private, ""},
	"config.agent.auto_sync":                   {private, ""},
	"config.agent.auto_mount":                  {private, ""},
	"config.agent.notify":                      {private, ""},
	"config.agent.watch_paths":                 {private, ""},
	"config.sounds.extra_dir":                  {private, ""},
	"config.sync_settings_to_card":             {here, "says whether this computer's settings travel at all"},
	"config.sync_about_to_card":                {here, "says whether About me may leave this computer"},

	"briefing.enabled":           {shared, ""},
	"briefing.once_per_day":      {shared, ""},
	"briefing.news_all_new":      {shared, ""}, // BSA-T06
	"briefing.clothing_question": {shared, ""}, // BSA-T07
	"briefing.timezone":          {shared, ""},
	"briefing.cutoff_hour":       {shared, ""},

	"briefing.sections[].id":             {shared, ""},
	"briefing.sections[].kind":           {shared, ""},
	"briefing.sections[].enabled":        {shared, ""},
	"briefing.sections[].title":          {shared, ""},
	"briefing.sections[].instruction":    {shared, ""},
	"briefing.sections[].place":          {shared, ""},
	"briefing.sections[].lat":            {shared, ""},
	"briefing.sections[].lon":            {shared, ""},
	"briefing.sections[].url":            {shared, ""},
	"briefing.sections[].mode":           {shared, ""},
	"briefing.sections[].max_items":      {shared, ""},
	"briefing.sections[].skip":           {shared, ""},
	"briefing.sections[].relevant_only":  {shared, ""},
	"briefing.sections[].episodes":       {shared, ""},
	"briefing.sections[].albums":         {shared, ""},
	"briefing.sections[].fields[].label": {shared, ""},
	"briefing.sections[].fields[].path":  {shared, ""},
	"briefing.sections[].headers":        {shared, ""}, // the names: the values are in the keychain
	"briefing.sections[].timeout":        {shared, ""},
	"briefing.sections[].calendars":      {vaulted, ""},
	"briefing.sections[instapaper].url":  {vaulted, ""},
	"briefing.sections[].command":        {private, ""},
	"briefing.sections[].shell":          {private, ""},
	// a section that runs a program is in the profile whole
	"briefing.sections[command].id":      {private, ""},
	"briefing.sections[command].kind":    {private, ""},
	"briefing.sections[command].enabled": {private, ""},
	"briefing.sections[command].title":   {private, ""},
	"briefing.sections[command].timeout": {private, ""},

	"briefing.profile.about":        {shared, ""}, // unless sync_about_to_card is off
	"briefing.profile.name":         {shared, ""},
	"briefing.profile.commute":      {shared, ""},
	"briefing.profile.commute_time": {shared, ""},
	"briefing.profile.work_hours":   {shared, ""},
	"briefing.profile.clothing":     {shared, ""},

	"briefing.writer.kind":          {shared, ""},
	"briefing.writer.provider":      {shared, ""},
	"briefing.writer.model":         {shared, ""},
	"briefing.writer.timeout":       {shared, ""},
	"briefing.writer.max_words":     {shared, ""},
	"briefing.writer.max_articles":  {shared, ""},
	"briefing.writer.url":           {private, ""},
	"briefing.writer.cloud_consent": {private, ""},
	"briefing.voice.engine":         {shared, ""},
	"briefing.voice.id":             {shared, ""},
	"briefing.voice.rate":           {shared, ""},
	"briefing.voice.region":         {shared, ""},
	"briefing.voice.cloud_consent":  {private, ""},
	"briefing.after.mode":           {shared, ""},
	"briefing.after.rules":          {shared, ""},
	"briefing.after.length":         {shared, ""},
	"briefing.after.playlist":       {shared, ""},
	"briefing.after.pick":           {shared, ""},
	"briefing.schedule.at":          {private, ""},
	"briefing.schedule.days":        {private, ""},

	"kids.allowed[].kind": {shared, ""},
	"kids.allowed[].name": {shared, ""},
	"kids.volume_max":     {shared, ""},
	"kids.daily_minutes":  {shared, ""},
	"kids.bedtime.from":   {shared, ""},
	"kids.bedtime.to":     {shared, ""},
	"kids.pin.salt":       {shared, ""},
	"kids.pin.hash":       {shared, ""},
	"kids.allowed[].at":   {here, "travels as the item's own time, not its value"},
	"kids.pin.at":         {here, "travels as the item's own time, not its value"},
	"kids.removed[].kind": {here, "travels as a deleted item"},
	"kids.removed[].name": {here, "travels as a deleted item"},
	"kids.removed[].at":   {here, "travels as a deleted item's time"},
}

func TestEveryFieldHasAClass(t *testing.T) {
	fields := map[string]bool{}
	walk(reflect.TypeOf(config.Config{}), "config", fields)
	walk(reflect.TypeOf(briefing.Config{}), "briefing", fields)
	walk(reflect.TypeOf(kids.Settings{}), "kids", fields)
	got := fieldsOnCard(t)
	used := map[string]bool{}
	for f := range fields {
		if got[f] == nil {
			t.Errorf("%s: a new setting? Give it a class in fieldClasses and a value in fieldSamples", f)
			continue
		}
		for kind, in := range got[f] {
			name := strings.Replace(f, "sections[]", "sections["+kind+"]", 1)
			c, ok := fieldClasses[name]
			if !ok {
				name = f
				c, ok = fieldClasses[f]
			}
			used[name] = true
			switch {
			case !ok:
				t.Errorf("%s: a new setting? Say in fieldClasses whether it's shared, secret, in a profile, or only here and why", f)
			// one that names something else (a section's id, the provider a
			// consent is for) changes that too, but nothing private is shared
			case c.class == here && in != "", c.class != here && !strings.Contains(in, string(c.class)),
				c.class != shared && strings.Contains(in, string(shared)):
				t.Errorf("%s (%s) is classed %s, but goes in: %q", f, kind, c.class, in)
			case c.class == here && c.why == "":
				t.Errorf("%s stays on this computer: say why", f)
			}
		}
	}
	for f := range got {
		if !fields[f] {
			t.Errorf("%s is in fieldSamples, but isn't a setting", f)
		}
	}
	for f := range fieldClasses {
		if !used[f] {
			t.Errorf("%s is in fieldClasses, but isn't a setting", f)
		}
	}
}
