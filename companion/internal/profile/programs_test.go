// SPDX-License-Identifier: GPL-2.0-or-later

package profile

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// sectionsOf sets the sections of a computer's briefing.
func (p *pc) sections(t *testing.T, s string) {
	t.Helper()
	var l []any
	if err := yaml.Unmarshal([]byte(s), &l); err != nil {
		t.Fatal(err)
	}
	p.brief["sections"] = l
}

// has is the sections, as "id:title:command:enabled".
func (p *pc) has() string {
	var out []string
	l, _ := p.brief["sections"].([]any)
	for _, s := range l {
		m := s.(map[string]any)
		out = append(out, fmt.Sprintf("%v:%v:%v:%v", m["id"], m["title"], m["command"], m["enabled"]))
	}
	return strings.Join(out, " ")
}

const (
	weather = `{id: weather, kind: weather, enabled: true}`
	oldJob  = `{id: job, kind: command, title: Job, enabled: true, command: [old], max_items: 3}`
)

// shared is two computers that use one profile, with these sections.
func shared(t *testing.T, sections string) (items Items, a, b *pc, at func() time.Time) {
	items, n := Items{}, 0
	at = func() time.Time { n++; return t0.Add(time.Duration(n) * time.Minute) }
	a, b = newPC(t, "a", "Server", "enabled: true"), newPC(t, "b", "Laptop", "enabled: true")
	if b.sections(t, "[]"); strings.Contains(sections, weather) { // the shared ones travel another way
		b.sections(t, "["+weather+"]")
	}
	a.sections(t, sections)
	a.meet(items, at())
	b.enable(t, items, "server", at())
	if a.has() != b.has() {
		t.Fatalf("a %s, b %s", a.has(), b.has())
	}
	return items, a, b, at
}

func TestProgramsWait(t *testing.T) {
	on := "[" + weather + "," + oldJob + "]"
	off := strings.Replace(on, "Job, enabled: true", "Job, enabled: false", 1)
	with := func(old, new string) string { return strings.Replace(on, old, new, 1) }
	const w = "weather:<nil>:<nil>:true"
	for _, c := range []struct {
		name, from, to string
		b              string // what b has before anyone there agrees
		waits          bool
	}{
		{"new", "[" + weather + "]", on, w, true},
		{"new but off", "[" + weather + "]", off, w, true},
		{"command", on, with("[old]", "[new]"), w + " job:Job:[old]:true", true},
		{"argument", on, with("[old]", "[old, -x]"), w + " job:Job:[old]:true", true},
		{"shell", on, with("[old]", "[old], shell: true"), w + " job:Job:[old]:true", true},
		{"timeout", on, with("[old]", "[old], timeout: 1h"), w + " job:Job:[old]:true", true},
		{"a field of a newer quaver", on, with("[old]", "[old], user: root"), w + " job:Job:[old]:true", true},
		{"turned on", off, on, w + " job:Job:[old]:false", true},
		{"command while off", off, strings.Replace(off, "[old]", "[new]", 1), w + " job:Job:[old]:false", true},
		{"command and title", on, with("Job, enabled: true, command: [old]", "Work, enabled: true, command: [new]"), w + " job:Work:[old]:true", true},
		{"command, and turned off", on, with("enabled: true, command: [old]", "enabled: false, command: [new]"), w + " job:Job:[old]:false", true},
		{"turned off", on, off, w + " job:Job:[old]:false", false},
		{"removed", on, "[" + weather + "]", w, false},
		{"retitled", on, with("Job", "Work"), w + " job:Work:[old]:true", false},
		{"fewer items", on, with("max_items: 3", "max_items: 1"), w + " job:Job:[old]:true", false},
		{"moved", on, "[" + oldJob + "," + weather + "]", "job:Job:[old]:true " + w, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			items, a, b, at := shared(t, c.from)
			a.sections(t, c.to)
			a.meet(items, at())
			want := a.has()
			for range 3 { // it goes on waiting, and b never sends its own back
				m := b.meet(items, at())
				if b.has() != c.b || slices.Equal(m.Waiting, []string{"section/job"}) != c.waits {
					t.Fatalf("b has %s, waiting %v", b.has(), m.Waiting)
				}
				// saving another setting there isn't an edit to it either
				Edits(items, &b.st, Read(b.cfg, b.brief, rules, b.st.Seen), Computer{ID: "b", Now: at()})
				if a.meet(items, at()); a.has() != want || len(a.st.Held) != 0 {
					t.Fatalf("a has %s, held %v", a.has(), a.st.Held)
				}
			}
			b.enable(t, items, "server", at())
			m := b.meet(items, at())
			if !reflect.DeepEqual(b.brief["sections"], a.brief["sections"]) || len(m.Waiting)+len(b.st.Held) != 0 {
				t.Errorf("agreed: b has %v, a %v, waiting %v", b.brief["sections"], a.brief["sections"], m.Waiting)
			}
		})
	}
}

// The other computer takes its change back: nothing waits.
func TestProgramTakenBack(t *testing.T) {
	for name, from := range map[string]string{"changed": "[" + oldJob + "]", "new": "[]"} {
		items, a, b, at := shared(t, from)
		was := b.has()
		a.sections(t, "["+strings.Replace(oldJob, "[old]", "[new]", 1)+"]")
		a.meet(items, at())
		if m := b.meet(items, at()); len(m.Waiting) != 1 {
			t.Fatalf("%s: %+v", name, m)
		}
		a.sections(t, from)
		a.meet(items, at())
		if m := b.meet(items, at()); len(m.Waiting)+len(m.Changed)+len(b.st.Held) != 0 || b.has() != was {
			t.Errorf("%s: b has %s, %+v", name, b.has(), m)
		}
	}
}

// An edit here while a program waits.
func TestProgramEditedWhileOneWaits(t *testing.T) {
	newJob := strings.Replace(oldJob, "[old]", "[new]", 1)
	for _, c := range []struct {
		name, edit, a, b string
		waits            bool
	}{
		// not what runs: the other's program stays, and goes on waiting
		{"title", strings.Replace(oldJob, "Job", "Mine", 1), "job:Mine:[new]:true", "job:Mine:[old]:true", true},
		{"turned off", strings.Replace(oldJob, "enabled: true", "enabled: false", 1), "job:Job:[new]:false", "job:Job:[old]:false", true},
		// what runs: decided here, and then it's the other that's asked
		{"command", strings.Replace(oldJob, "[old]", "[mine]", 1), "job:Job:[new]:true", "job:Job:[mine]:true", false},
		{"the same command", newJob, "job:Job:[new]:true", "job:Job:[new]:true", false},
		{"removed", "", "", "", false},
	} {
		for _, saved := range []bool{false, true} { // with Edits at the save, and without
			items, a, b, at := shared(t, "["+oldJob+"]")
			a.sections(t, "["+newJob+"]")
			a.meet(items, at())
			b.meet(items, at())
			b.sections(t, "["+c.edit+"]")
			if saved {
				Edits(items, &b.st, Read(b.cfg, b.brief, rules, b.st.Seen), Computer{ID: "b", Now: at()})
			}
			m := b.meet(items, at())
			ma := a.meet(items, at())
			if a.has() != c.a || b.has() != c.b || (len(m.Waiting) == 1) != c.waits || (len(ma.Waiting) == 1) != (c.name == "command") {
				t.Errorf("%s (saved %v): a %s waiting %v, b %s waiting %v", c.name, saved, a.has(), ma.Waiting, b.has(), m.Waiting)
			}
		}
	}
}

// A shared section comes before one that waits, so its place here changes:
// that mustn't send the old program back.
func TestProgramWaitsThroughAMove(t *testing.T) {
	items, a, b, at := shared(t, "["+oldJob+"]")
	a.sections(t, "["+strings.Replace(oldJob, "[old]", "[new]", 1)+"]")
	a.meet(items, at())
	b.meet(items, at())
	b.sections(t, "["+weather+","+oldJob+"]")
	m := b.meet(items, at())
	a.sections(t, "["+weather+","+strings.Replace(oldJob, "[old]", "[new]", 1)+"]")
	a.meet(items, at())
	if !strings.Contains(a.has(), "[new]") || !strings.Contains(b.has(), "[old]") || len(m.Waiting) != 1 {
		t.Errorf("a %s, b %s, %v", a.has(), b.has(), m.Waiting)
	}
}

// What asks is shown in full, and can't hide.
func TestProgramPreviewShowsAll(t *testing.T) {
	v := func(s string) Values {
		p := newPC(t, "x", "X", "sections: ["+s+"]")
		return Values{"section/job": Read(p.cfg, p.brief, rules, nil)["section/job"]}
	}
	for new, want := range map[string]string{
		strings.Replace(oldJob, "[old]", `[old, "a b"], timeout: 1h`, 1):        `old "a b" (timeout: 1h) (now old)`,
		strings.Replace(oldJob, "[old]", `["old | sh"], shell: true`, 1):        `"old | sh" (in a shell) (now old)`,
		strings.Replace(oldJob, "[old]", `["old\r\e[2Kls"], user: "r\e[8m"`, 1): `"old\r\x1b[2Kls" (user: r?[8m) (now old)`,
		strings.Replace(oldJob, "title: Job", `title: "J\e[8m\n"`, 1) + ",":     `section J?[8m?: old`,
	} {
		l := Preview(v(oldJob), v(strings.TrimSuffix(new, ",")))
		if len(l) != 1 || !strings.Contains(l[0].String(), want) {
			t.Errorf("%v, not %s", l, want)
		}
	}
}
