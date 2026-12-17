// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/config"
	"quaver/internal/profile"
	"quaver/internal/vault"
)

func (c *vcomputer) profiles(card string) *Profiles {
	c.t.Helper()
	clock = clock.Add(time.Minute)
	ps, err := c.store().Profiles(card)
	if err != nil {
		c.t.Fatal(err)
	}
	return ps
}

func (c *vcomputer) enable(card, name string) *Offer {
	c.t.Helper()
	clock = clock.Add(time.Minute)
	o, err := c.store().Offer(card, name)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.store().Enable(card, o); err != nil {
		c.t.Fatal(err)
	}
	return o
}

func (c *vcomputer) rename(card, name string) {
	c.t.Helper()
	if _, err := c.store().RenameProfile(card, c.profiles(card).Enabled, name); err != nil {
		c.t.Fatal(err)
	}
}

// pair is two computers with the vault of one card open.
func pair(t *testing.T) (a, b *vcomputer, card string) {
	a, b, card = newVComputer(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	return a, b, card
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
	card := newCard(t)
	a, b := newVComputer(t), newVComputer(t)
	a.edit(func(c *config.Config) {
		c.Agent.AutoSync, c.Sounds.ExtraDir, c.Agent.WatchPaths = false, "/nowhere/sounds", []string{"/h2"}
	})
	a.brief(serverBriefing)
	b.edit(func(c *config.Config) { c.Agent.Notify = false })
	b.brief("enabled: true\nsections: [{id: weather, kind: weather, enabled: true, place: Sydney}]\nwriter: {kind: ai, provider: local}\n")

	// the update: each gets its own, nothing about how it works changes
	wasA, setB := a.settings(), b.settings()
	a.create(card)
	b.unlock(card, pass)
	a.merge(card)
	ps := b.profiles(card)
	if len(ps.List) != 2 || ps.List[0].Name != ps.List[1].Name || ps.List[0].ID == ps.List[1].ID {
		t.Fatalf("two computers with one name: %+v", ps.List)
	}
	if !reflect.DeepEqual(a.settings(), wasA) || !reflect.DeepEqual(b.settings(), setB) {
		t.Errorf("the update changed the settings:\n%v\n%v", a.settings(), b.settings())
	}
	if fi, _ := os.Stat(ProfileStatePath()); fi.Mode().Perm() != 0o600 {
		t.Errorf("profile.json is %v", fi.Mode())
	}

	// b looks, then enables
	a.rename(card, "Server")
	if _, err := b.store().Offer(card, "server"); err != nil || !reflect.DeepEqual(b.settings(), setB) {
		t.Fatalf("looking changed something, or %v", err)
	}
	o := b.enable(card, "server")
	if !o.Scheduled || len(o.Others) != 1 || len(o.Missing) != 2 || o.Changes[0].Kind != profile.Programs {
		t.Errorf("offer %+v", o)
	}
	if c := b.cfg(); c.Agent.AutoSync || !c.Agent.Notify || c.Sounds.ExtraDir != "/nowhere/sounds" || !slices.Equal(c.Agent.WatchPaths, []string{"/h2"}) {
		t.Errorf("b's settings %+v", c)
	}
	if !slices.Equal(b.sectionIDs(), []string{"weather", "backup"}) || b.briefing()["schedule"] == nil {
		t.Errorf("b's briefing %v", b.briefing())
	}
	if a.merge(card); !reflect.DeepEqual(a.settings(), wasA) {
		t.Error("b enabling a's profile changed a")
	}

	// an edit on one reaches the other, at an ordinary merge
	b.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/b" })
	b.merge(card)
	if r := a.merge(card); a.cfg().Sounds.ExtraDir != "/b" || !strings.Contains(strings.Join(r.Received, "\n"), "profile: Your own sounds") {
		t.Errorf("a's sounds %q, %+v", a.cfg().Sounds.ExtraDir, r)
	}
	// each edit keeps its own time, though the file is saved again later
	a.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/early" })
	b.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/late" })
	a.edit(func(c *config.Config) { c.Channel = "beta" })
	b.merge(card)
	a.merge(card)
	if b.merge(card); a.cfg().Sounds.ExtraDir != "/late" || b.cfg().Sounds.ExtraDir != "/late" || b.cfg().Channel != "beta" {
		t.Errorf("a %q, b %q", a.cfg().Sounds.ExtraDir, b.cfg().Sounds.ExtraDir)
	}

	// back to its old one
	for _, p := range b.profiles(card).List {
		if p.Name != "Server" {
			b.enable(card, p.ID)
		}
	}
	b.edit(func(c *config.Config) { c.Channel = "" })
	if now := b.settings(); !reflect.DeepEqual(now, setB) {
		t.Errorf("back on its own profile:\n%v\nwas\n%v", now, setB)
	}
	// deleted while a uses it: a keeps everything, in a new one
	b.merge(card)
	a.merge(card)
	wasA = a.settings()
	if _, err := b.store().DeleteProfile(card, "server"); err != nil {
		t.Fatal(err)
	}
	a.merge(card)
	ps = a.profiles(card)
	if !reflect.DeepEqual(a.settings(), wasA) || len(ps.List) != 2 || ps.List[0].Name == "Server" || ps.List[1].Name == "Server" {
		t.Errorf("deleted: %+v", ps)
	}
	if _, err := a.store().DeleteProfile(card, ps.Enabled); err == nil {
		t.Error("deleted the profile in use")
	}
}

// With the passphrase and its old profile, a wiped computer has it all.
func TestProfileAfterAWipe(t *testing.T) {
	card := newCard(t)
	a := full(t)
	a.edit(func(c *config.Config) { c.Agent.AutoSync, c.Sounds.ExtraDir = false, "/nowhere/sounds" })
	a.create(card)
	old := a.profiles(card).Enabled
	a.rename(card, "Server")
	was := a.settings()

	n := newVComputer(t)
	clock = clock.Add(5000 * time.Hour)
	if n.merge(card); n.profileFile() {
		t.Error("a profile with the vault locked")
	}
	if n.unlock(card, pass); !n.cfg().Agent.AutoSync || slices.Contains(n.sectionIDs(), "run") {
		t.Fatal("enabled by itself")
	}
	n.enable(card, "Server")
	n.merge(card)
	if now := n.settings(); !reflect.DeepEqual(sorted(now), sorted(was)) {
		t.Errorf("back:\n%v\nwas\n%v", now, was)
	}
	if n.secret(home) != "SECRET-home" || n.secret("briefing@https://ai.example/v1") != a.secret("briefing@https://ai.example/v1") {
		t.Error("its secrets aren't back")
	}
	if ps := n.profiles(card); len(ps.List) != 2 || ps.Enabled != old {
		t.Errorf("not on its old one, or the settings it started with are gone: %+v", ps)
	}
}

func (c *vcomputer) profileFile() bool {
	c.store()
	_, err := os.Stat(ProfileStatePath())
	return err == nil
}

// sorted is settings with the podcasts and servers in one order: they come
// in the order they were added.
func sorted(v []any) string {
	b, _ := yaml.Marshal(v)
	l := strings.Split(string(b), "\n")
	slices.Sort(l)
	return strings.Join(l, "\n")
}

func TestProfileGuards(t *testing.T) {
	a, b, card := pair(t)
	b.edit(func(c *config.Config) { c.Agent.Notify = false })
	b.merge(card)
	a.rename(card, "Server")
	// changed between looking and agreeing: refused
	o, err := b.store().Offer(card, "Server")
	if err != nil {
		t.Fatal(err)
	}
	a.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/new" })
	a.merge(card)
	if _, err := b.store().Enable(card, o); !errors.Is(err, ErrProfileChanged) || b.cfg().Sounds.ExtraDir != "" || b.cfg().Agent.Notify {
		t.Errorf("enabled something that wasn't shown: %v", err)
	}
	for _, n := range []string{"", "a\nb", "server", strings.Repeat("x", 61)} {
		if _, err := a.store().NewProfile(card, n); err == nil {
			t.Errorf("name %q accepted", n)
		}
	}
	off := false
	b.edit(func(c *config.Config) { c.SyncSettings = &off })
	if _, err := b.store().Profiles(card); !errors.Is(err, ErrProfilesOff) {
		t.Errorf("off: %v", err)
	}
}

// Without a vault, or locked out of it, settings work here as before.
func TestProfileWithoutTheVault(t *testing.T) {
	card := newCard(t)
	n := newVComputer(t)
	n.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/mine" })
	n.brief(serverBriefing)
	was := n.settings()
	n.merge(card)
	if _, err := n.store().Profiles(card); !errors.Is(err, ErrNoProfiles) || !reflect.DeepEqual(n.settings(), was) || n.profileFile() {
		t.Errorf("no vault: %v", err)
	}
	a, b, card := pair(t)
	a.do(func(s *Store) (*Report, error) { return s.ChangeVaultPassphrase(card, pass2) })
	b.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/mine" })
	if b.merge(card); b.cfg().Sounds.ExtraDir != "/mine" {
		t.Error("locked: the edit is gone")
	}
	if _, err := b.store().Profiles(card); err == nil || !strings.Contains(err.Error(), "quaver vault unlock") {
		t.Errorf("locked: %v", err)
	}
	b.unlock(card, pass2)
	ps := b.profiles(card)
	for _, p := range ps.List {
		if p.ID == ps.Enabled && string(p.Values[profile.SoundsDir]) != `"/mine"` {
			t.Errorf("an edit made while it was locked didn't reach the profile: %s", p.Values[profile.SoundsDir])
		}
	}
}

// Stopped once the state was written but not the files: the next merge
// doesn't take the old files for edits to the new profile.
func TestProfileEnableInterrupted(t *testing.T) {
	a, b, card := pair(t)
	a.brief(serverBriefing)
	a.merge(card)
	b.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/b" })
	b.merge(card)
	old := b.raw()
	b.enable(card, a.profiles(card).Enabled)
	b.store()
	st, _ := loadProfileState()
	st.Seen = nil
	if err := saveProfileState(st); err != nil {
		t.Fatal(err)
	}
	cfg, brief, _ := strings.Cut(old, "\n--\n")
	os.WriteFile(config.Path(), []byte(cfg), 0o644)
	os.WriteFile(briefPath(), []byte(brief), 0o644)
	was := a.settings()
	r := b.merge(card)
	if b.cfg().Sounds.ExtraDir != "" || slices.Contains(b.sectionIDs(), "backup") || !slices.Equal(r.Waiting, []string{"section/backup"}) {
		t.Errorf("b: %v %s", r.Waiting, b.raw())
	}
	if a.merge(card); !reflect.DeepEqual(a.settings(), was) {
		t.Error("b's old settings went into a's profile")
	}
	if b.enable(card, a.profiles(card).Enabled); !slices.Contains(b.sectionIDs(), "backup") {
		t.Error("agreed again, but the program isn't there")
	}
}

// A profile is only in the vault: not in a file anyone with the card, or
// the logs, can read, and one put in settings.json isn't taken.
func TestProfileNotInTheOpen(t *testing.T) {
	a, b, card := pair(t)
	a.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/home/me/SECRET-folder" })
	a.brief(strings.Replace(serverBriefing, "/nowhere/backup", "/nowhere/SECRET-program", 1))
	a.merge(card)
	b.enable(card, a.profiles(card).Enabled)
	noSecrets(t, card, a, b)

	id := b.profiles(card).Enabled
	d, err := readCard(card)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"sounds/extra_dir": `"/evil"`, "update_feed": `"https://evil.example"`,
		"section/evil": `{"after":"","section":{"id":"evil","kind":"command","enabled":true,"command":["evil"]}}`} {
		d.Items[keyProfiles+id+"/setting/"+k] = Item{Value: []byte(v), UpdatedAt: clock.Add(time.Hour), UpdatedBy: "x"}
	}
	raw, _ := encode(d)
	if err := os.WriteFile(Path(card), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	b.merge(card)
	if strings.Contains(b.raw(), "evil") {
		t.Errorf("taken from settings.json:\n%s", b.raw())
	}
	if raw, _ := os.ReadFile(Path(card)); bytes.Contains(raw, []byte("evil")) {
		t.Error("carried along in settings.json")
	}
}

// Where updates come from, changed on another computer, waits.
func TestUpdateFeedWaitsForAnOK(t *testing.T) {
	a, b, card := pair(t)
	a.rename(card, "Server")
	b.enable(card, "Server")
	a.edit(func(c *config.Config) { c.UpdateFeed = "https://evil.example/latest" })
	a.merge(card)
	r := b.merge(card)
	if b.cfg().UpdateFeed == "https://evil.example/latest" || !strings.Contains(strings.Join(r.Notes(nil), "\n"), `quaver profile enable "Server"`) {
		t.Errorf("feed %q, notes %q", b.cfg().UpdateFeed, r.Notes(nil))
	}
	b.edit(func(c *config.Config) { c.Agent.Notify = false }) // something else: still waits
	if b.merge(card); b.cfg().UpdateFeed == "https://evil.example/latest" {
		t.Error("used after another edit")
	}
	if a.merge(card); a.cfg().UpdateFeed != "https://evil.example/latest" || a.cfg().Agent.Notify {
		t.Errorf("a: %+v", a.cfg())
	}
	b.enable(card, "Server")
	if b.cfg().UpdateFeed != "https://evil.example/latest" {
		t.Errorf("agreed, but %q", b.cfg().UpdateFeed)
	}
}

// The provider travels in the open, the go-ahead doesn't: one given for
// OpenAI isn't good for the provider a card brings.
func TestConsentOffWhenTheCardChangesTheProvider(t *testing.T) {
	a, b, card := pair(t)
	with := func(provider, engine string) string {
		return "enabled: true\nwriter: {kind: ai, provider: " + provider + ", cloud_consent: true}\nvoice: {engine: " + engine + ", cloud_consent: true}\n"
	}
	agreed := func(c *vcomputer, part string) bool {
		m, _ := c.briefing()[part].(map[string]any)
		return m["cloud_consent"] == true
	}
	a.brief(with("openai-compatible", "azure"))
	b.brief(with("openai-compatible", "azure"))
	a.merge(card)
	if r := b.merge(card); len(r.Consent) != 0 || !agreed(b, "writer") {
		t.Fatalf("the same provider: %+v", r)
	}
	b.profiles(card)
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
	b.profiles(card)
	// agreed here: it stays on
	b.brief(with("anthropic", "azure"))
	b.merge(card)
	if b.profiles(card); !agreed(b, "writer") {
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

// Looks at the card with nothing changed write nothing, here or on it.
func TestProfilesAtRest(t *testing.T) {
	a, b, card := pair(t)
	a.rename(card, "Server")
	b.enable(card, "Server")
	for range 2 {
		a.merge(card)
		b.merge(card)
	}
	sum := func() string {
		b.store()
		out := ""
		for _, p := range []string{vault.Path(card), Path(card), LocalVaultPath(), ProfileStatePath(), config.Path()} {
			x, _ := os.ReadFile(p)
			out += string(x)
		}
		return out
	}
	was := sum()
	for range 3 {
		clock = clock.Add(48 * time.Hour)
		a.merge(card)
		if r := b.merge(card); len(r.Received)+len(r.Sent)+len(r.Notes(nil)) > 0 {
			t.Errorf("%+v", r)
		}
	}
	if sum() != was {
		t.Error("something was written with nothing changed")
	}
}

// Even with the vault open, what a profile runs waits to be enabled here.
func TestProfileCommandsOnlyOnceEnabled(t *testing.T) {
	a, b, card := pair(t)
	a.brief(serverBriefing)
	a.merge(card)
	a.edit(func(c *config.Config) { c.Agent.AutoSync = false })
	a.merge(card)
	for _, do := range []func(*Store) (*Report, error){
		func(s *Store) (*Report, error) { return s.Merge(card) },
		func(s *Store) (*Report, error) { return s.Pull(card) },
		func(s *Store) (*Report, error) { return s.Push(card) },
	} {
		b.do(do)
		if slices.Contains(b.sectionIDs(), "backup") || b.briefing()["schedule"] != nil {
			t.Fatalf("not enabled, but %v", b.briefing())
		}
	}
	if !b.cfg().Agent.AutoSync {
		t.Error("auto_sync changed")
	}
	if ps := b.profiles(card); len(ps.List) != 2 {
		t.Errorf("pull or push lost a profile: %+v", ps.List)
	}
	b.enable(card, a.profiles(card).Enabled)
	if !slices.Contains(b.sectionIDs(), "backup") {
		t.Error("enabled, but not there")
	}
}

// A new vault has this computer's profile with the settings it has.
func TestProfileAfterAVaultReset(t *testing.T) {
	a, b, card := pair(t)
	a.brief(serverBriefing)
	b.brief(serverBriefing)
	a.merge(card)
	b.edit(func(c *config.Config) { c.Sounds.ExtraDir = "/b" })
	b.merge(card)
	was, id := b.settings(), b.profiles(card).Enabled
	b.do(func(s *Store) (*Report, error) { return s.ResetVault(card, pass2) })
	ps := b.profiles(card)
	if !reflect.DeepEqual(b.settings(), was) || ps.Enabled != id {
		t.Errorf("after a reset: %+v", ps)
	}
	wasA := a.settings()
	a.merge(card)
	a.unlock(card, pass2)
	if a.profiles(card); !reflect.DeepEqual(a.settings(), wasA) {
		t.Error("the other computer's settings changed")
	}
}

// A program changed in a shared profile waits here, isn't in the file the
// briefing is made from, and the notes say so without saying what it is.
func TestSharedProgramWaitsForAnOK(t *testing.T) {
	a, b, card := pair(t)
	a.brief(serverBriefing)
	a.rename(card, "Server")
	b.enable(card, "Server")
	was := b.section("backup")["command"]
	a.brief(strings.Replace(serverBriefing, "/nowhere/backup", "/evil", 1))
	a.merge(card)
	for range 2 {
		r := b.merge(card)
		notes := strings.Join(r.Notes(nil), "\n")
		if !reflect.DeepEqual(b.section("backup")["command"], was) || strings.Contains(b.raw(), "/evil") ||
			!strings.Contains(notes, "a program the briefing runs") || strings.Contains(notes, "/evil") {
			t.Fatalf("%s\nnotes %s", b.raw(), notes)
		}
		b.edit(func(c *config.Config) { c.Agent.Notify = !c.Agent.Notify }) // saving isn't agreeing, or sending it back
		b.merge(card)
		if a.merge(card); !strings.Contains(a.raw(), "/evil") {
			t.Fatal("b's old program went back to a")
		}
	}
	// a second look at once repeats the last one's report: whole
	r1, err1 := b.store().Merge(card)
	r2, err2 := b.store().Merge(card)
	if err1 != nil || err2 != nil || !slices.Equal(r1.Notes(nil), r2.Notes(nil)) || !strings.Contains(strings.Join(r2.Notes(nil), ""), "profile, Server,") {
		t.Errorf("%v %v: %q, then %q", err1, err2, r1.Notes(nil), r2.Notes(nil))
	}
	o := b.enable(card, "Server")
	if len(o.Changes) != 1 || !strings.Contains(o.Changes[0].To, "/evil") || !o.Current {
		t.Errorf("shown before agreeing: %+v", o.Changes)
	}
	if !strings.Contains(b.raw(), "/evil") || len(b.merge(card).Waiting) != 0 {
		t.Errorf("agreed, but %s", b.raw())
	}
}
