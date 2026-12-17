// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/config"
	"quaver/internal/profile"
)

// memVault is a vault in memory; err is what opening it gives (locked).
type memVault struct {
	items profile.Items
	err   error
}

func (v *memVault) Profiles() (profile.Items, error) { return maps.Clone(v.items), v.err }
func (v *memVault) PutProfiles(i profile.Items) error {
	v.items = maps.Clone(i)
	return v.err
}

func (c *computer) profiles(v ProfileVault) *Profiles {
	c.t.Helper()
	clock = clock.Add(time.Minute)
	ps, err := c.store().Profiles(v)
	if err != nil {
		c.t.Fatal(err)
	}
	return ps
}

func (c *computer) enable(v ProfileVault, name string) *Offer {
	c.t.Helper()
	clock = clock.Add(time.Minute)
	o, err := c.store().Offer(v, name)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.store().Enable(v, o); err != nil {
		c.t.Fatal(err)
	}
	return o
}

func (c *computer) raw() string {
	c.store()
	var out []string
	for _, p := range []string{config.Path(), briefPath()} {
		b, _ := os.ReadFile(p)
		out = append(out, string(b))
	}
	return strings.Join(out, "\n--\n")
}

// settings are both files as values, however they're written.
func (c *computer) settings() []any {
	cfg, _, _ := strings.Cut(c.raw(), "\n--\n")
	var m map[string]any
	if err := yaml.Unmarshal([]byte(cfg), &m); err != nil {
		c.t.Fatal(err)
	}
	return []any{m, c.briefing()}
}

const serverBriefing = `enabled: true
sections:
- {id: weather, kind: weather, enabled: true, place: Sydney}
- {id: backup, kind: command, title: Backup, enabled: true, command: [/nowhere/backup, --short], timeout: 20s}
schedule: {at: "05:30"}
writer: {kind: ai, provider: local, url: "http://localhost:11434"}
`

func TestProfilesBetweenComputers(t *testing.T) {
	v := &memVault{}
	a, b := newComputer(t), newComputer(t)
	a.edit(func(c *config.Config) {
		c.Agent.AutoSync, c.Sounds.ExtraDir, c.Agent.WatchPaths = false, "/nowhere/sounds", []string{"/h2"}
	})
	a.brief(serverBriefing)
	b.edit(func(c *config.Config) { c.Agent.Notify = false })
	b.brief("enabled: true\nsections: [{id: weather, kind: weather, enabled: true, place: Sydney}]\n")

	// the update: each gets its own, nothing about how it works changes
	wasA, wasB, setB := a.raw(), b.raw(), b.settings()
	a.profiles(v)
	ps := b.profiles(v)
	if len(ps.List) != 2 || ps.List[0].Name != ps.List[1].Name || ps.List[0].ID == ps.List[1].ID {
		t.Fatalf("two computers with one name: %+v", ps.List)
	}
	a.profiles(v)
	b.profiles(v)
	if a.raw() != wasA || b.raw() != wasB {
		t.Errorf("the update changed the files:\n%s\n%s", a.raw(), b.raw())
	}
	if fi, _ := os.Stat(ProfileStatePath()); fi.Mode().Perm() != 0o600 {
		t.Errorf("profile.json is %v", fi.Mode())
	}

	// b looks, then enables
	if _, err := a.store().RenameProfile(v, a.profiles(v).Enabled, "Server"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.store().Offer(v, "server"); err != nil || b.raw() != wasB {
		t.Fatalf("looking changed something, or %v", err)
	}
	o := b.enable(v, "server")
	if !o.Scheduled || len(o.Others) != 1 || len(o.Missing) != 2 || o.Changes[0].Kind != profile.Programs {
		t.Errorf("offer %+v", o)
	}
	if c := b.cfg(); c.Agent.AutoSync || !c.Agent.Notify || c.Sounds.ExtraDir != "/nowhere/sounds" || !slices.Equal(c.Agent.WatchPaths, []string{"/h2"}) {
		t.Errorf("b's settings %+v", c)
	}
	if !slices.Equal(b.sectionIDs(), []string{"weather", "backup"}) || b.briefing()["schedule"] == nil {
		t.Errorf("b's briefing %v", b.briefing())
	}
	if a.profiles(v); a.raw() != wasA {
		t.Error("b enabling a's profile changed a")
	}

	// an edit on one reaches the other
	b.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/b" })
	b.profiles(v)
	if a.profiles(v); a.cfg().Sounds.ExtraDir != "/b" {
		t.Errorf("a's sounds %q", a.cfg().Sounds.ExtraDir)
	}

	// back to its old one: as it was
	for _, p := range b.profiles(v).List {
		if p.Name != "Server" {
			b.enable(v, p.ID)
		}
	}
	if now := b.settings(); !reflect.DeepEqual(now, setB) {
		t.Errorf("back on its own profile:\n%v\nwas\n%v", now, setB)
	}
	// deleted while a uses it: a keeps everything, in a new one
	wasA = a.raw()
	if _, err := b.store().DeleteProfile(v, "server"); err != nil {
		t.Fatal(err)
	}
	ps = a.profiles(v)
	if !ps.Met.Lost || a.raw() != wasA || len(ps.List) != 2 {
		t.Errorf("deleted: %+v", ps)
	}
	if _, err := a.store().DeleteProfile(v, ps.Enabled); err == nil {
		t.Error("deleted the profile in use")
	}
}

func TestProfileAfterAWipe(t *testing.T) {
	v := &memVault{}
	a := newComputer(t)
	a.edit(func(c *config.Config) { c.Agent.AutoSync = false })
	a.brief(serverBriefing)
	old := a.profiles(v).Enabled
	if _, err := a.store().RenameProfile(v, old, "Server"); err != nil {
		t.Fatal(err)
	}
	n := newComputer(t)
	n.dir = t.TempDir()
	clock = clock.Add(100 * time.Hour)
	if n.profiles(v); !n.cfg().Agent.AutoSync {
		t.Fatal("enabled by itself")
	}
	n.enable(v, "Server")
	if n.cfg().Agent.AutoSync || !slices.Contains(n.sectionIDs(), "backup") {
		t.Errorf("back: %s", n.raw())
	}
	if l := n.profiles(v).List; len(l) != 1 || l[0].ID != old {
		t.Errorf("the empty profile it started with is still there: %+v", l)
	}
}

func TestProfileGuards(t *testing.T) {
	v := &memVault{}
	a, b := newComputer(t), newComputer(t)
	a.profiles(v)
	b.edit(func(c *config.Config) { c.Agent.Notify = false })
	b.profiles(v)
	if _, err := a.store().RenameProfile(v, a.profiles(v).Enabled, "Server"); err != nil {
		t.Fatal(err)
	}
	// changed between looking and agreeing: refused
	o, err := b.store().Offer(v, "Server")
	if err != nil {
		t.Fatal(err)
	}
	a.brief(serverBriefing)
	a.profiles(v)
	was := b.raw()
	if _, err := b.store().Enable(v, o); !errors.Is(err, ErrProfileChanged) || b.raw() != was {
		t.Errorf("enabled something that wasn't shown: %v", err)
	}
	// locked: nothing changes here, and the error is the vault's
	locked := errors.New("locked")
	if _, err := b.store().Profiles(&memVault{err: locked}); !errors.Is(err, locked) || b.raw() != was {
		t.Errorf("locked: %v", err)
	}
	off := false
	b.edit(func(c *config.Config) { c.SyncSettings = &off })
	if _, err := b.store().Profiles(v); !errors.Is(err, ErrProfilesOff) {
		t.Errorf("off: %v", err)
	}
	for _, n := range []string{"", "a\nb", "server", strings.Repeat("x", 61)} {
		if _, err := a.store().NewProfile(v, n); err == nil {
			t.Errorf("name %q accepted", n)
		}
	}
}

// Stopped after the files were written but before the state was: the next
// exchange doesn't take them for edits.
func TestProfileEnableInterrupted(t *testing.T) {
	v := &memVault{}
	a, b := newComputer(t), newComputer(t)
	a.brief(serverBriefing)
	id := a.profiles(v).Enabled
	b.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/b" })
	b.profiles(v)
	old := b.raw()
	b.enable(v, id)
	// as if the files hadn't been written: the half state, the old files
	st, _ := loadProfileState()
	st.Seen = nil
	if err := saveProfileState(st); err != nil {
		t.Fatal(err)
	}
	cfg, brief, _ := strings.Cut(old, "\n--\n")
	os.WriteFile(config.Path(), []byte(cfg), 0o644)
	os.WriteFile(briefPath(), []byte(brief), 0o644)
	was := a.raw()
	b.profiles(v)
	if b.cfg().Sounds.ExtraDir != "" || !slices.Contains(b.sectionIDs(), "backup") {
		t.Errorf("b: %s", b.raw())
	}
	if a.profiles(v); a.raw() != was {
		t.Error("b's old settings went into a's profile")
	}
}

// Nothing of a profile is in settings.json, which anyone with the card reads.
func TestProfileNotInTheOpen(t *testing.T) {
	card, v := newCard(t), &memVault{}
	a := newComputer(t)
	a.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/home/me/sounds" })
	a.brief(serverBriefing)
	a.profiles(v)
	a.merge(card)
	b, err := os.ReadFile(Path(card))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"/home/me/sounds", "backup", "05:30", "11434", "profile/"} {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("%s is in settings.json", s)
		}
	}
}

// The provider travels in the open, the go-ahead doesn't: one given for
// OpenAI isn't good for the provider a card brings.
func TestConsentOffWhenTheCardChangesTheProvider(t *testing.T) {
	card, v := newCard(t), &memVault{}
	a, b := newComputer(t), newComputer(t)
	with := func(provider, engine string) string {
		return "enabled: true\nwriter: {kind: ai, provider: " + provider + ", cloud_consent: true}\nvoice: {engine: " + engine + ", cloud_consent: true}\n"
	}
	agreed := func(c *computer, part string) bool {
		m, _ := c.briefing()[part].(map[string]any)
		return m["cloud_consent"] == true
	}
	a.brief(with("openai-compatible", "azure"))
	b.brief(with("openai-compatible", "azure"))
	a.merge(card)
	if r := b.merge(card); len(r.Consent) != 0 || !agreed(b, "writer") {
		t.Fatalf("the same provider: %+v", r)
	}
	b.profiles(v)
	a.brief(with("anthropic", "azure"))
	a.merge(card)
	r := b.merge(card)
	if !slices.Equal(r.Consent, []string{"writer cloud anthropic"}) || agreed(b, "writer") || !agreed(b, "voice") {
		t.Errorf("another provider: %+v, writer %v voice %v", r, agreed(b, "writer"), agreed(b, "voice"))
	}
	if n := strings.Join(r.Notes(nil), "\n"); !strings.Contains(n, "quaver briefing writer cloud anthropic") {
		t.Errorf("notes: %s", n)
	}
	if r := b.merge(card); len(r.Consent) != 0 || agreed(b, "writer") {
		t.Errorf("again: %+v", r)
	}
	if a.merge(card); !agreed(a, "writer") {
		t.Error("a, who agreed to it, was turned off")
	}
	b.profiles(v)
	// agreed here: it stays on
	b.brief(with("anthropic", "azure"))
	b.merge(card)
	if b.profiles(v); !agreed(b, "writer") {
		t.Error("agreed, but off")
	}
	// to a local writer: off too, but there's nothing to ask
	a.brief("enabled: true\nwriter: {kind: ai, provider: local}\nvoice: {engine: azure, cloud_consent: true}\n")
	a.merge(card)
	if r := b.merge(card); len(r.Consent) != 0 || agreed(b, "writer") || b.briefing()["writer"].(map[string]any)["provider"] != "local" {
		t.Errorf("local: %+v, %v", r, b.briefing())
	}
}

// Addresses with a login or a token in them are the vault's: never in the open.
func TestSecretAddressesNotInTheOpen(t *testing.T) {
	card := newCard(t)
	a := newComputer(t)
	a.edit(func(c *config.Config) {
		c.Servers = []config.Server{{Name: "Home", URL: "https://me:hunter2@music.example", Username: "me"}}
		c.Podcasts.Subscribe("Members", "https://pod.example/rss?token=hunter2")
		c.UpdateFeed = "https://me:hunter2@feed.example"
	})
	a.brief("enabled: true\nsections:\n- {id: n, kind: news, enabled: true, url: \"https://n.example/rss?auth=hunter2\"}\n" +
		"- {id: u, kind: url, enabled: true, url: \"https://u.example/x?api_key=hunter2\"}\n" +
		"- {id: c, kind: calendar, enabled: true, calendars: [\"https://cal.example/hunter2.ics\"]}\n" +
		"- {id: i, kind: instapaper, enabled: true, url: \"https://insta.example/rss/hunter2\"}\n")
	a.merge(card)
	b, err := os.ReadFile(Path(card))
	if err != nil || bytes.Contains(b, []byte("hunter2")) {
		t.Errorf("%v\n%s", err, b)
	}
}
