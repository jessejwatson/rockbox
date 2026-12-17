// SPDX-License-Identifier: GPL-2.0-or-later

package profile

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/config"
)

var rules = Rules{
	Field: func(k string, _ any) bool { return k == "url" || k == "cloud_consent" },
	Section: func(s any) bool {
		m, _ := s.(map[string]any)
		return m["kind"] == "command"
	},
}

const briefA = `
enabled: true
sections:
- {id: first, kind: command, enabled: true, command: [/bin/first]}
- {id: weather, kind: weather, enabled: true, lat: -33.9}
- {id: backup, kind: command, title: Backup, enabled: true, command: [/opt/a, "x y"], timeout: 20s}
- {id: disk, kind: command, enabled: false, command: ["df -h"], shell: true}
- {id: news, kind: news, enabled: true, max_items: 3}
writer: {kind: ai, model: m, url: "http://localhost:11434"}
voice: {engine: azure, cloud_consent: true}
schedule: {at: "05:30", days: [mon, tue]}
`

var t0 = time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)

// pc is a simulated computer.
type pc struct {
	c     Computer
	st    State
	cfg   *config.Config
	brief map[string]any
}

func newPC(t *testing.T, id, name, brief string) *pc {
	p := &pc{c: Computer{ID: id, Name: name}, cfg: config.Defaults()}
	if err := yaml.Unmarshal([]byte(brief), &p.brief); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *pc) meet(items Items, at time.Time) Met {
	p.c.Now = at
	m := Meet(items, &p.st, Read(p.cfg, p.brief, rules, p.st.Seen), p.c)
	p.brief = Apply(m.Values, p.cfg, p.brief, rules)
	Settle(&p.st, Read(p.cfg, p.brief, rules, p.st.Seen))
	return m
}

func (p *pc) enable(t *testing.T, items Items, who string, at time.Time) {
	t.Helper()
	p.meet(items, at)
	x, err := Find(items, who)
	if err != nil {
		t.Fatal(err)
	}
	v, err := Enable(items, &p.st, x.ID, p.c)
	if err != nil {
		t.Fatal(err)
	}
	p.brief = Apply(v, p.cfg, p.brief, rules)
	Settle(&p.st, Read(p.cfg, p.brief, rules, p.st.Seen))
}

func ids(brief map[string]any) string {
	var out []string
	l, _ := brief["sections"].([]any)
	for _, s := range l {
		out = append(out, sectionID(s))
	}
	return strings.Join(out, " ")
}

func TestRoundTrip(t *testing.T) {
	a := newPC(t, "a", "Server", briefA)
	a.cfg.Agent.WatchPaths = []string{"/mnt/h2"}
	was, _ := yaml.Marshal(a.brief)
	cfg := *a.cfg
	v := Read(a.cfg, a.brief, rules, a.st.Seen)
	got := Apply(v, a.cfg, a.brief, rules)
	if now, _ := yaml.Marshal(got); string(now) != string(was) || !reflect.DeepEqual(&cfg, a.cfg) {
		t.Fatalf("changed:\n%s\n%s", was, now)
	}
	if !Read(a.cfg, got, rules, nil).Equal(v) {
		t.Error("read again differs")
	}
	// a computer with the shared settings only gets the rest, in place
	b := newPC(t, "b", "Laptop", "sections: [{id: weather, kind: weather}, {id: news, kind: news}]\nwriter: {kind: ai}\n")
	got = Apply(v, b.cfg, b.brief, rules)
	if ids(got) != "first weather backup disk news" || got["writer"].(map[string]any)["url"] != "http://localhost:11434" ||
		got["writer"].(map[string]any)["kind"] != "ai" || got["schedule"] == nil {
		t.Errorf("got %v", got)
	}
	// no briefing at all stays none
	c := newPC(t, "c", "New", "")
	if got := Apply(Read(c.cfg, c.brief, rules, nil), c.cfg, c.brief, rules); got != nil {
		t.Errorf("made a briefing: %v", got)
	}
}

func TestUpdateChangesNothing(t *testing.T) {
	items := Items{}
	a, b := newPC(t, "a", "mac", briefA), newPC(t, "b", "mac", "")
	b.cfg.Agent.AutoSync = false
	for i, p := range []*pc{a, b, a, b} {
		was, cfg := Read(p.cfg, p.brief, rules, p.st.Seen), *p.cfg
		m := p.meet(items, t0.Add(time.Duration(i)*time.Minute))
		if len(m.Changed) != 0 || !Read(p.cfg, p.brief, rules, p.st.Seen).Equal(was) || !reflect.DeepEqual(cfg, *p.cfg) || m.Made != (i < 2) {
			t.Errorf("%d: changed %v made %v", i, m.Changed, m.Made)
		}
	}
	l := List(items)
	if len(l) != 2 || l[0].Name != "mac" || l[1].Name != "mac" || l[0].ID == l[1].ID || a.st.Enabled == b.st.Enabled {
		t.Fatalf("profiles %+v", l)
	}
	if _, err := Find(items, "MAC"); err == nil || !strings.Contains(err.Error(), l[0].Short()) {
		t.Errorf("two names: %v", err)
	}
	if p, err := Find(items, l[1].Short()); err != nil || p.ID != l[1].ID {
		t.Errorf("by id: %v", err)
	}
	// the same again writes nothing
	was := maps.Clone(items)
	a.meet(items, t0.Add(time.Hour))
	if !reflect.DeepEqual(was, items) {
		t.Error("an idle meeting wrote")
	}
}

func TestEnableAndShare(t *testing.T) {
	items := Items{}
	a, b := newPC(t, "a", "Server", briefA), newPC(t, "b", "Laptop", "sections: [{id: own, kind: command, enabled: true, command: [own]}]")
	b.cfg.Sounds.ExtraDir = "/b"
	a.meet(items, t0)
	b.meet(items, t0)
	old := b.st.Enabled
	b.enable(t, items, "server", t0.Add(time.Minute))
	if b.st.Enabled != a.st.Enabled || b.cfg.Sounds.ExtraDir != "" || ids(b.brief) != "first backup disk" {
		t.Fatalf("b has %s, sounds %q", ids(b.brief), b.cfg.Sounds.ExtraDir)
	}
	p, _ := Find(items, old)
	if string(p.Values[SoundsDir]) != `"/b"` || p.Values["section/own"] == nil || len(p.UsedBy) != 0 {
		t.Errorf("the old profile: %+v", p)
	}
	if p, _ := Find(items, a.st.Enabled); !slices.Equal(p.Others("b"), []string{"Server"}) || len(p.UsedBy) != 2 {
		t.Errorf("used by %v", p.UsedBy)
	}
	// an edit on one reaches the other
	b.cfg.Agent.Notify = false
	b.brief["sections"] = b.brief["sections"].([]any)[1:] // "first" removed
	b.meet(items, t0.Add(2*time.Minute))
	if m := a.meet(items, t0.Add(3*time.Minute)); a.cfg.Agent.Notify || ids(a.brief) != "weather backup disk news" || len(m.Changed) == 0 {
		t.Errorf("a has %s, changed %v", ids(a.brief), m.Changed)
	}
	// both edit: the later one wins, whoever meets last
	a.cfg.Sounds.ExtraDir, b.cfg.Sounds.ExtraDir = "/early", "/late"
	a.c.Edited = func(string) time.Time { return t0.Add(4 * time.Minute) }
	b.c.Edited = func(string) time.Time { return t0.Add(5 * time.Minute) }
	b.meet(items, t0.Add(6*time.Minute))
	a.meet(items, t0.Add(7*time.Minute))
	if a.cfg.Sounds.ExtraDir != "/late" {
		t.Errorf("a has %q", a.cfg.Sounds.ExtraDir)
	}
	// a clock that's behind still edits what nobody else changed
	a.cfg.Sounds.ExtraDir = "/a"
	a.c.Edited = func(string) time.Time { return t0.Add(-time.Hour) }
	a.meet(items, t0)
	b.meet(items, t0.Add(8*time.Minute))
	if b.cfg.Sounds.ExtraDir != "/a" {
		t.Errorf("b has %q", b.cfg.Sounds.ExtraDir)
	}
}

func TestDeletedElsewhere(t *testing.T) {
	items := Items{}
	a, b := newPC(t, "a", "Server", briefA), newPC(t, "b", "Laptop", "")
	a.meet(items, t0)
	b.enable(t, items, "server", t0)
	shared := a.st.Enabled
	Delete(items, b.c, shared)
	was := Read(a.cfg, a.brief, rules, a.st.Seen)
	m := a.meet(items, t0.Add(time.Minute))
	if !m.Lost || !m.Made || a.st.Enabled == shared || !Read(a.cfg, a.brief, rules, a.st.Seen).Equal(was) {
		t.Fatalf("%+v, settings %s", m, ids(a.brief))
	}
	if p, err := Find(items, a.st.Enabled); err != nil || p.Name != "Server" || !p.Values.Equal(was) {
		t.Errorf("its own again: %+v %v", p, err)
	}
	if _, err := Enable(items, &b.st, shared, b.c); err == nil {
		t.Error("enabled a deleted profile")
	}
}

func TestOtherCardAndLostCopy(t *testing.T) {
	one, two := Items{}, Items{}
	a := newPC(t, "a", "Server", briefA)
	a.meet(one, t0)
	Rename(one, a.c, a.st.Enabled, "Basement")
	a.meet(one, t0)
	id := a.st.Enabled
	if m := a.meet(two, t0.Add(time.Minute)); m.Made || a.st.Enabled != id || len(m.Changed) > 0 {
		t.Errorf("another card: %+v", m)
	}
	if l := List(two); len(l) != 1 || l[0].Name != "Basement" || !l[0].Values.Equal(Read(a.cfg, a.brief, rules, a.st.Seen)) {
		t.Errorf("on it: %+v", l)
	}
	a.st.Seen = nil // which profile is known, not what it was
	a.cfg = config.Defaults()
	a.brief = nil
	m := a.meet(one, t0.Add(time.Hour))
	if a.brief["schedule"] == nil || ids(a.brief) != "" || len(m.Waiting) != 4 { // nor what was agreed to
		t.Errorf("back: %v, waiting %v", a.brief, m.Waiting)
	}
	if a.enable(t, one, "basement", t0.Add(2*time.Hour)); ids(a.brief) != "first backup disk" {
		t.Errorf("agreed: %s", ids(a.brief))
	}
}

func TestPreview(t *testing.T) {
	a := Read(config.Defaults(), newPC(t, "a", "", briefA).brief, rules, nil)
	b := Read(config.Defaults(), nil, rules, nil)
	a.set(SoundsDir, "/nowhere/sounds")
	a.set(WatchPaths, []string{"/nowhere/x/h2", "/h2-unplugged"})
	var got []string
	for _, c := range Preview(b, a) {
		got = append(got, c.Kind.String()+": "+c.String())
	}
	want := []string{
		`Programs it runs: Briefing section Backup: /opt/a "x y" (timeout: 20s) (now none)`,
		`Programs it runs: Briefing section disk: "df -h" (in a shell) (off) (now none)`,
		`Programs it runs: Briefing section first: /bin/first (now none)`,
		`Where the briefing is sent: Send the script to the cloud voice: yes, to azure (now none)`,
		`Where the briefing is sent: Briefing writer url: http://localhost:11434 (now none)`,
		`Briefing schedule: Make the briefing: at 05:30 on mon, tue (now none)`,
		`Folders: Where to look for cards: /nowhere/x/h2, /h2-unplugged (now none)`,
		`Folders: Your own sounds: /nowhere/sounds (now none)`,
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
	if l := Preview(b, a); l[0].Kind != Programs || l[len(l)-1].Kind != Folders {
		t.Error("order")
	}
	if l := Preview(a, a); len(l) != 0 {
		t.Errorf("no change: %v", l)
	}
	if l := Preview(a, b); l[0].To != "" || l[0].From == "" {
		t.Errorf("leaving: %v", l)
	}
	if m := Missing(a); len(m) != 4 || !strings.Contains(strings.Join(m, "\n"), "/opt/a") || strings.Contains(strings.Join(m, "\n"), "h2-unplugged") {
		t.Errorf("missing %q", m)
	}
	if !Scheduled(a) || Scheduled(b) {
		t.Error("scheduled")
	}
}

// An update address another computer puts in a shared profile isn't used
// until someone here agrees.
func TestUpdateFeedWaits(t *testing.T) {
	items := Items{}
	a, b := newPC(t, "a", "Server", ""), newPC(t, "b", "Laptop", "")
	a.meet(items, t0)
	b.enable(t, items, "server", t0)
	evil := "https://elsewhere.example/latest"
	a.cfg.UpdateFeed = evil
	a.meet(items, t0.Add(time.Minute))
	for i := 2; i < 5; i++ { // and not at a later meeting either
		m := b.meet(items, t0.Add(time.Duration(i)*time.Minute))
		if b.cfg.UpdateFeed == evil || !slices.Equal(m.Waiting, []string{UpdateFeed}) || slices.Contains(m.Changed, UpdateFeed) {
			t.Fatalf("b's feed %q, %+v", b.cfg.UpdateFeed, m)
		}
		a.meet(items, t0.Add(time.Duration(i)*time.Minute))
		if a.cfg.UpdateFeed != evil {
			t.Fatal("waiting on b undid a's")
		}
	}
	b.enable(t, items, "server", t0.Add(6*time.Minute))
	if b.cfg.UpdateFeed != evil {
		t.Errorf("agreed, but has %q", b.cfg.UpdateFeed)
	}
	// taken back by a while it waits: nothing waits
	a.cfg.UpdateFeed = "https://third.example"
	a.meet(items, t0.Add(7*time.Minute))
	b.meet(items, t0.Add(8*time.Minute))
	a.cfg.UpdateFeed = evil
	a.meet(items, t0.Add(9*time.Minute))
	if m := b.meet(items, t0.Add(10*time.Minute)); len(m.Waiting) != 0 || len(b.st.Held) != 0 || b.cfg.UpdateFeed != evil {
		t.Errorf("taken back: %+v, feed %q", m, b.cfg.UpdateFeed)
	}
	// decided here instead: that goes to the profile
	a.cfg.UpdateFeed = "https://third.example"
	a.meet(items, t0.Add(11*time.Minute))
	b.meet(items, t0.Add(12*time.Minute))
	b.cfg.UpdateFeed = "https://mine.example"
	b.meet(items, t0.Add(13*time.Minute))
	a.meet(items, t0.Add(14*time.Minute))
	if b.cfg.UpdateFeed != "https://mine.example" || len(b.st.Held) != 0 || len(a.st.Held) != 1 {
		t.Errorf("b decided: b %q held %v, a held %v", b.cfg.UpdateFeed, b.st.Held, a.st.Held)
	}
}

// A consent counts for the provider it was given for.
func TestConsentIsForOneProvider(t *testing.T) {
	on := func(p *pc, part string) bool {
		m, _ := p.brief[part].(map[string]any)
		return m["cloud_consent"] == true
	}
	cloud := func(url string) string {
		return "writer: {kind: ai, provider: openai-compatible, url: \"" + url + "\", cloud_consent: true}\nvoice: {engine: azure, region: east, cloud_consent: true}\n"
	}
	items := Items{}
	a, b := newPC(t, "a", "Server", cloud("https://one.example")), newPC(t, "b", "Laptop", cloud("https://one.example"))
	a.meet(items, t0)
	b.enable(t, items, "server", t0)
	if !on(b, "writer") || !on(b, "voice") {
		t.Fatal("enabled, the same provider: consents lost")
	}
	// a moves to another address and agrees there: b has to be asked
	a.brief = newPC(t, "", "", cloud("https://two.example")).brief
	a.meet(items, t0.Add(time.Minute))
	m := b.meet(items, t0.Add(2*time.Minute))
	if on(b, "writer") || !on(b, "voice") || !slices.Equal(m.Waiting, []string{WriterConsent}) {
		t.Errorf("b writes to two.example: consents %v %v, %+v", on(b, "writer"), on(b, "voice"), m)
	}
	b.meet(items, t0.Add(3*time.Minute))
	a.meet(items, t0.Add(3*time.Minute))
	if !on(a, "writer") {
		t.Error("b's waiting took a's consent")
	}
	b.enable(t, items, "server", t0.Add(4*time.Minute))
	if !on(b, "writer") {
		t.Error("agreed, but off")
	}
	// the shared settings bring another engine: off, and a keeps its own
	was := newPC(t, "", "", cloud("https://two.example")).brief
	b.brief["voice"].(map[string]any)["engine"] = "google"
	if l := Moved(&b.st, was, b.brief); !slices.Equal(l, []string{"voice"}) || on(b, "voice") {
		t.Errorf("moved %v, consent %v", l, on(b, "voice"))
	}
	b.meet(items, t0.Add(5*time.Minute))
	if a.meet(items, t0.Add(6*time.Minute)); on(b, "voice") || !on(a, "voice") {
		t.Errorf("after: b %v a %v", on(b, "voice"), on(a, "voice"))
	}
	// enabling a profile whose consent is for another provider than the
	// one in use here doesn't turn it on
	c := newPC(t, "c", "Third", "voice: {engine: google}\n")
	c.enable(t, items, "server", t0.Add(7*time.Minute))
	if on(c, "voice") {
		t.Error("azure's consent used for google")
	}
	c.meet(items, t0.Add(8*time.Minute))
	if a.meet(items, t0.Add(9*time.Minute)); !on(a, "voice") {
		t.Error("not using azure's consent took it from a")
	}
}
