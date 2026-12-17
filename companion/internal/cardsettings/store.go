// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/kids"
	"quaver/internal/profile"
	"quaver/internal/vault"
)

// MaxSkew is how far ahead a card's times may be before the log says so.
const MaxSkew = 5 * time.Minute

// side is settings-sync.json in the config folder: this computer's copy of
// the document, and its settings as they were when it was last written, so
// an edit (by anything: the terminal UI, an older quaver, an editor) shows.
type side struct {
	Computer string                     `json:"computer"`
	Doc      *Doc                       `json:"doc"`
	Seen     map[string]json.RawMessage `json:"seen"`
	Last     map[string]Last            `json:"last,omitempty"` // by card id
	// Removed are the servers removed on this computer, by item key. Others
	// keep them, so they stay on the card; they come back here only when
	// the user adds them again.
	Removed map[string]bool `json:"removed,omitempty"`
	// Noticed: the user was told once that settings travel (Notice).
	Noticed bool `json:"noticed,omitempty"`
	// Told is the vault's state the user was last told about (tellOnce).
	Told string `json:"told,omitempty"`
	// Vault, in the vault's copy, is the one that cards without any get.
	Vault string `json:"vault,omitempty"`
	// ToldLeft are the settings the user was told aren't on the card
	// (LeftOff), by name.
	ToldLeft []string `json:"told_left,omitempty"`
	// Dropped, in the vault's copy, are the servers that are in Removed
	// because they were removed everywhere, not by the user here.
	Dropped map[string]bool `json:"dropped,omitempty"`
	// Met, in the vault's copy, is when it last exchanged something with
	// each vault.
	Met map[string]time.Time `json:"met,omitempty"`
}

// Last is the last time this computer and a card exchanged settings.
type Last struct {
	At       time.Time `json:"at"`
	Card     string    `json:"card,omitempty"`
	Received []string  `json:"received,omitempty"`
	Sent     []string  `json:"sent,omitempty"`
}

// Store is this computer's settings and their history. The zero value is
// ready; tests set the clock.
type Store struct {
	Now  func() time.Time
	Log  *slog.Logger
	Keys Keys // nil: keychain.Default
}

func init() {
	config.OnSave = func() { _ = (&Store{}).record() }
}

// SidePath is this computer's copy of the document.
func SidePath() string { return filepath.Join(config.Dir(), "settings-sync.json") }

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Store) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func loadSide() (*side, error) {
	sd := &side{}
	b, err := os.ReadFile(SidePath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if json.Unmarshal(b, sd) != nil {
			sd = &side{} // damaged: as a new computer, whose settings all stay
		}
	}
	if sd.Computer == "" {
		sd.Computer = config.NewID()
	}
	sd.normal()
	return sd, nil
}

// normal fills in what's missing, and makes the values canonical, as parse
// makes a card's.
func (sd *side) normal() {
	if sd.Doc == nil || sd.Doc.Items == nil {
		sd.Doc = newDoc()
	}
	if sd.Doc.Computers == nil {
		sd.Doc.Computers = map[string]string{}
	}
	for k, it := range sd.Doc.Items {
		if v, err := decode(it.Value); err == nil {
			it.Value, _ = canon(v)
			sd.Doc.Items[k] = it
		}
	}
	for k, v := range sd.Seen {
		if x, err := decode(v); err == nil {
			sd.Seen[k], _ = canon(x)
		}
	}
	if sd.Seen == nil {
		sd.Seen = map[string]json.RawMessage{}
	}
	if sd.Removed == nil {
		sd.Removed = map[string]bool{}
	}
	if sd.Last == nil {
		sd.Last = map[string]Last{}
	}
	if host, _ := os.Hostname(); host != "" && sd.Computer != "" {
		sd.Doc.Computers[sd.Computer] = host
	}
}

func (sd *side) bytes() []byte {
	b, _ := json.MarshalIndent(sd, "", " ")
	return append(b, '\n')
}

// save writes the copy (only its owner can read it: it has About me).
func (sd *side) save() error { return config.WriteAtomic(SidePath(), sd.bytes(), 0o600) }

// held says an item stays here: About me, when it's kept off the card.
func held(cfg *config.Config) func(string) bool {
	about := cfg.SyncAboutOn()
	return func(k string) bool {
		return !about && strings.HasPrefix(strings.TrimPrefix(k, keyPrivate), keyProfile)
	}
}

// stamp gives each setting that changed since it was last seen its time:
// when its file was saved (now at the latest), and always after the time
// the item had, so a computer whose clock is behind can still change what
// another one set. It reports whether anything did.
func (s *Store) stamp(sd *side, f *files) bool {
	cur, private := f.items()
	return s.stampItems(sd, stamping{cur: cur, held: private, skip: held(f.cfg), gone: f.there,
		at: func(k string, _ bool) time.Time { return s.changedAt(f, k) }})
}

// changedAt is when the file an item is in was saved.
func (s *Store) changedAt(f *files, key string) time.Time {
	now := s.now()
	if t := f.kidsAt(key); !t.IsZero() && !t.After(now) {
		return t // when it was allowed or removed, on the player too
	}
	p := config.Path()
	if key := strings.TrimPrefix(key, keyPrivate); fromBriefing(key) {
		p = briefPath()
	} else if fromKids(key) {
		p = kids.Path()
	}
	if fi, err := os.Stat(p); err == nil && fi.ModTime().Before(now) {
		return fi.ModTime().UTC().Truncate(time.Millisecond)
	}
	return now.Truncate(time.Millisecond)
}

// stamping is what stampItems compares with a document.
type stamping struct {
	cur  map[string]json.RawMessage // this computer's items
	held map[string][]string        // the private fields each leaves out
	skip func(key string) bool      // what's kept off the card
	// at is when an item changed; seen says it was looked at before
	at func(key string, seen bool) time.Time
	// gone says an item that isn't in cur any more was removed, rather than
	// that the place it was in is missing
	gone func(key string) bool
}

func (s *Store) stampItems(sd *side, in stamping) bool {
	cur, private, skip, at := in.cur, in.held, in.skip, in.at
	changed := false
	for k, v := range cur {
		if skip(k) {
			continue
		}
		if sd.Removed[k] { // added again
			delete(sd.Removed, k)
			changed = true
		}
		seen, was := sd.Seen[k]
		old, had := sd.Doc.Items[k]
		if was && had && bytes.Equal(seen, v) {
			continue
		}
		if had && !old.Deleted && bytes.Equal(old.Value, v) {
			sd.Seen[k], changed = v, true // the same as it arrived
			continue
		}
		it := Item{Value: v, UpdatedAt: at(k, was), UpdatedBy: sd.Computer, Created: old.Created, Held: private[k]}
		if had && !was && !old.Deleted && newer(old, it) {
			continue // set elsewhere meanwhile, while it was kept off the card
		}
		if had && (was || old.Deleted) && !it.UpdatedAt.After(old.UpdatedAt) {
			it.UpdatedAt = old.UpdatedAt.Add(time.Millisecond)
		}
		if it.Created == "" || old.Deleted {
			it.Created = sd.Computer + "@" + it.UpdatedAt.Format(time.RFC3339Nano)
		}
		for _, h := range old.Held {
			if !slices.Contains(it.Held, h) { // still missing here, not removed
				it.Held = append(it.Held, h)
			}
		}
		slices.Sort(it.Held)
		sd.Doc.Items[k], sd.Seen[k], changed = it, v, true
	}
	for k := range sd.Seen {
		if _, ok := cur[k]; ok || skip(k) {
			continue
		}
		delete(sd.Seen, k)
		changed = true
		old, had := sd.Doc.Items[k]
		if !in.gone(k) || !had || old.Deleted {
			continue // the file is gone: a new or reset computer deletes nothing
		}
		if ownRemoval(k) {
			sd.Removed[k] = true
			continue
		}
		it := Item{Deleted: true, UpdatedAt: at(k, true), UpdatedBy: sd.Computer, Created: old.Created}
		if !it.UpdatedAt.After(old.UpdatedAt) {
			it.UpdatedAt = old.UpdatedAt.Add(time.Millisecond)
		}
		sd.Doc.Items[k] = it
	}
	return changed
}

// record stamps the edits made to the files. The caller holds config.Lock.
func (s *Store) record() error {
	sd, err := loadSide()
	if err != nil {
		return err
	}
	f, err := readFiles()
	if err != nil {
		return err
	}
	if s.stamp(sd, f) {
		if err := sd.save(); err != nil {
			return err
		}
	}
	vs := &vaultSide{}
	if vs.sd, vs.was, err = s.loadLocal(sd.Computer); err != nil || vs.sd == nil {
		return err
	}
	s.stampSecrets(vs, f, false)
	o, err := s.profileEdits(vs.sd.Doc, f, sd.Computer)
	if err != nil {
		return err
	}
	if err := s.saveLocal(vs); err != nil || o == nil {
		return err
	}
	return o.end()
}

// Report is what a merge did.
type Report struct {
	// Off: sync_settings_to_card is off; nothing was read or written.
	Off bool
	// Received are the settings changed here, and Sent those changed on
	// the card, for people ("podcast Hardcore History").
	Received, Sent []string
	// Servers are servers that just arrived: each needs its password here.
	Servers []config.Server
	// Missing are private fields that just arrived without their value
	// ("calendars for briefing section Work").
	Missing []string
	// Consent are the briefing's parts whose cloud provider the card
	// changed ("writer cloud anthropic"): the go-ahead given here was for
	// another one, so it's off until someone here agrees again.
	Consent []string
	// Waiting are the settings another computer changed in this one's
	// profile (Profile, its name) that need an OK here (SET-T02).
	Waiting []string
	Profile string
	// Skew is how far ahead of this computer's clock the card's times are,
	// if more than MaxSkew.
	Skew time.Duration
	// Vault is the card's vault as this computer sees it (SET-T01).
	Vault vault.State
	// LeftOff are settings here that aren't on the card because of a secret
	// in them (SET-T04).
	LeftOff []LeftOff

	note, mark string // what to tell the user about the vault, once
	store      *Store
}

// Notes are the report in sentences. keys says which of the new servers
// already have their password on this computer; nil: not known.
func (r *Report) Notes(keys keychain.Store) []string {
	if r == nil {
		return nil
	}
	var out []string
	if r.note != "" && r.store != nil && r.store.tellOnce(r.mark) {
		out = append(out, r.note)
	}
	if len(r.LeftOff) > 0 && r.store != nil && r.store.tellLeftOff(r.LeftOff) {
		out = append(out, leftOffNote(r.LeftOff, r.Vault))
	}
	// what would bring the rest
	how := ": passwords travel only in a vault (quaver vault create)"
	link := ": private links travel only in a vault (quaver vault create)"
	switch r.Vault {
	case vault.Open:
		how, link = ": the card's vault doesn't have it", ": the card's vault doesn't have them"
	case vault.Locked:
		how = ", or unlock the card's vault (quaver vault unlock)"
		link = how
	}
	if len(r.Received) > 0 {
		out = append(out, "Settings from the card: "+list(r.Received)+".")
	}
	for _, s := range r.Servers {
		if keys != nil {
			if _, err := keys.Get(keychain.Account(s.Username, s.URL)); err == nil {
				continue
			}
		}
		out = append(out, fmt.Sprintf("Enter the password for server %s (Servers, e)%s.", s.Name, how))
	}
	if len(r.Waiting) > 0 {
		out = append(out, waiting(r.Profile, r.Waiting))
	}
	for _, p := range r.Consent {
		part, _, _ := strings.Cut(p, " ")
		out = append(out, "Another computer changed the cloud service of the briefing's "+part+". Nothing is sent to it from this one until you agree: "+
			"quaver briefing "+p)
	}
	for _, m := range r.Missing {
		out = append(out, "Add the "+m+link+".")
	}
	return out
}

// list is up to three items, then how many more.
func list(l []string) string {
	if len(l) > 4 {
		return fmt.Sprintf("%s and %d more", strings.Join(l[:3], ", "), len(l)-3)
	}
	return strings.Join(l, ", ")
}

// Notice is what to tell the user about settings on the card, the first
// time (then "").
func (s *Store) Notice() string {
	unlock, err := config.Lock()
	if err != nil {
		return ""
	}
	defer unlock()
	sd, err := loadSide()
	if err != nil || sd.Noticed {
		return ""
	}
	sd.Noticed = true
	if sd.save() != nil {
		return ""
	}
	return "Your settings now travel on the card to your other computers. Anyone with the card can read them, " +
		"About me included: quaver config set sync_about_to_card off keeps that here. Passwords, private links and this computer's own settings don't travel " +
		"unless you choose a passphrase to encrypt them with: quaver vault create."
}

type mode int

const (
	modeMerge mode = iota
	modePull       // the card's settings replace this computer's
	modePush       // this computer's replace the card's
)

// Merge exchanges settings with the card mounted at mount: each one's
// newer change wins, here and on the card.
func (s *Store) Merge(mount string) (*Report, error) { return s.exchange(mount, modeMerge, request{}) }

// Pull makes this computer's settings the card's, and Push the card's this
// computer's, whichever are newer. Both count as a change made now.
func (s *Store) Pull(mount string) (*Report, error) { return s.exchange(mount, modePull, request{}) }

// Push is the other way around.
func (s *Store) Push(mount string) (*Report, error) { return s.exchange(mount, modePush, request{}) }

// ErrNone is a card without settings on it.
var ErrNone = errors.New("there are no settings on this card yet")

func (s *Store) exchange(mount string, how mode, req request) (*Report, error) {
	unlock, err := config.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if how == modeMerge && req.op == opNone && req.profiles == nil {
		if r := s.wasQuiet(mount); r != nil {
			return r, nil
		}
	}
	f, err := readFiles()
	if err != nil {
		return nil, err
	}
	if !f.cfg.SyncSettingsOn() {
		if req.profiles != nil {
			return nil, ErrProfilesOff
		}
		if req.op != opNone {
			return nil, ErrVaultNotOn
		}
		return &Report{Off: true}, nil
	}
	switch req.op { // what can fail because of the passphrase, before anything else
	case opUnlock:
		if _, err := vault.Unlock(mount, req.passphrase, s.keys()); err != nil {
			return nil, err
		}
	case opCreate, opChange, opReset:
		if err := vault.CheckPassphrase(req.passphrase); err != nil {
			return nil, err
		}
	}
	sd, err := loadSide()
	if err != nil {
		return nil, err
	}
	was := sd.bytes()
	// this computer's edits get their time before the card's are looked at
	s.stamp(sd, f)
	card, err := readCard(mount)
	if err != nil {
		return nil, err
	}
	if card == nil {
		if how == modePull {
			return nil, ErrNone
		}
		card = newDoc()
	}
	r, now, skip := &Report{store: s}, s.now(), held(f.cfg)
	for _, it := range card.Items {
		if d := it.UpdatedAt.Sub(now); d > MaxSkew && d > r.Skew {
			r.Skew = d
		}
	}

	onCard := card.clone()
	purge := false
	if !f.cfg.SyncAboutOn() {
		purge = dropHeld(sd, card, skip)
	}
	for k := range sd.Removed { // the others' to keep on the card, not this one's to put back
		delete(sd.Doc.Items, k)
	}
	cfgWas, briefWas, kidsWas := f.snapshot()
	if how == modeMerge {
		s.separate(sd, card, f)
	} else {
		s.override(sd, card, how, skip)
	}
	mine := map[string]Item{}
	for k, it := range sd.Doc.Items {
		if strings.HasPrefix(k, keyServer) {
			mine[k] = it
		}
	}
	sd.Doc = merge(sd.Doc, card)
	sd.Doc.expire(now)
	leftOut := false
	vs, err := s.openVault(mount, f, sd.Computer, req)
	if err != nil {
		if req.op != opNone || req.profiles != nil {
			return nil, err
		}
		s.log().Warn("the card's vault was left out of this merge", "mount", mount, "err", err)
		vs, leftOut = &vaultSide{v: &vault.Vault{}}, true
	}
	r.Vault = vs.v.State
	if r.Vault == vault.Open || r.Vault == vault.None {
		sd.Told = ""
	}
	if vs.v.Repaired || r.Vault != vault.Open && r.Vault != vault.None {
		r.note, r.mark = vs.vaultNote()
	}
	if vs.v.Repaired {
		s.log().Warn("the card's vault was damaged: the copy before it was used, and it's written again", "mount", mount)
	}

	if req.profiles != nil {
		if err := profilesNeed(r.Vault); err != nil {
			return nil, err
		}
	}

	before, _ := f.items()
	vaultWas := newDoc()
	if vs.card != nil {
		vaultWas = vs.card.clone()
	}
	if vs.removals(s, f, sd, mine, req) {
		purge = true
	}
	old, _ := yaml.Marshal(f.brief)
	okWas := f.briefingOK()
	f.apply(sd.Doc, func(k string) bool { return skip(k) || sd.Removed[k] })
	var todo map[string]Item
	if vs.sd != nil {
		todo = vs.merge(s, f, how, skip)
	}
	if f.kids != nil {
		f.kids.Expire(now)
	}
	if err := f.briefingOK(); err != nil && okWas == nil {
		// from a newer quaver, or edited by hand: the briefing here stays
		// as it is until this version can read the card's
		s.log().Warn("the card's briefing can't be used here", "mount", mount, "err", err)
		f.brief = nil
		if err := yaml.Unmarshal(old, &f.brief); err != nil {
			return nil, err
		}
	}
	o, err := s.own(f, sd.Computer)
	if err != nil {
		return nil, err
	}
	if r.Consent, err = o.consentMoved(old); err != nil {
		return nil, err
	}
	if vs.sd != nil { // the profiles are in the vault, or here until it's open
		if err := o.meet(vs.sd.Doc, req.profiles); err != nil {
			return nil, err
		}
		r.Profile, r.Waiting = o.st.Name, o.met.Waiting
		for _, k := range o.met.Changed {
			r.Received = append(r.Received, "this computer's profile: "+profile.ValueLabel(k))
		}
	}
	after, private := f.items()
	r.Received = append(r.Received, diff(before, after)...)
	sort.Strings(r.Received)
	var secrets map[string]json.RawMessage
	if vs.sd != nil {
		secrets = vs.after(f, todo)
		r.Received = append(r.Received, diff(vs.cur, secrets)...)
		sort.Strings(r.Received)
	}
	hadServer := func(k string) bool { _, ok := before[k]; return ok }
	for _, sv := range f.cfg.Servers {
		if !hadServer(keyServer + config.ServerKey(sv)) {
			if _, shared := after[keyServer+config.ServerKey(sv)]; shared {
				r.Servers = append(r.Servers, sv)
			}
		}
	}
	for k, it := range sd.Doc.Items {
		if _, had := before[k]; had || it.Deleted || skip(k) || after[k] == nil {
			continue
		}
		for _, h := range it.Held {
			if !slices.Contains(private[k], h) {
				r.Missing = append(r.Missing, h+" for "+label(k, it.Value))
			}
		}
	}
	sort.Strings(r.Missing)

	// this computer first: if it stops here, the card's copy is as it was
	// and the next merge does the rest
	cfgNow, briefNow, kidsNow := f.snapshot()
	if err := o.begin(); err != nil {
		return nil, err
	}
	if !bytes.Equal(cfgWas, cfgNow) {
		if err := f.cfg.SaveLocked(); err != nil {
			return nil, err
		}
	}
	if !bytes.Equal(briefWas, briefNow) {
		if err := f.writeBrief(); err != nil {
			return nil, err
		}
	}
	if !bytes.Equal(kidsWas, kidsNow) && f.kids != nil {
		if err := f.kids.SaveLocked(); err != nil {
			return nil, err
		}
	}
	sd.Seen = map[string]json.RawMessage{}
	for k, v := range after {
		if !skip(k) {
			sd.Seen[k] = v
		}
	}
	if vs.sd != nil {
		vs.store(s, todo, secrets)
		vs.sd.Seen = map[string]json.RawMessage{}
		for k, v := range secrets {
			if !skip(k) {
				vs.sd.Seen[k] = v
			}
		}
		if vs.card != nil && (vs.sd.Met[vs.v.ID].IsZero() || vs.v.Stale || len(diff(vaultWas.values(), vs.sd.Doc.values())) > 0) {
			if vs.sd.Met == nil {
				vs.sd.Met = map[string]time.Time{}
			}
			vs.sd.Met[vs.v.ID] = now
		}
		if err := s.saveLocal(vs); err != nil {
			return nil, fmt.Errorf("this computer's copy of the vault wasn't written: %w", err)
		}
	}
	if !leftOut {
		if r.LeftOff = f.leftOff(vs); len(r.LeftOff) == 0 {
			sd.ToldLeft = nil
		}
	}
	if err := o.end(); err != nil {
		return nil, err
	}
	r.Sent = diff(onCard.values(), sd.Doc.values())
	if vs.card != nil {
		r.Sent = append(r.Sent, diff(vaultWas.values(), vs.sd.Doc.values())...)
		sort.Strings(r.Sent)
		r.Sent = slices.Compact(r.Sent) // a profile's are all called that
	}
	id := mount
	name := filepath.Base(mount)
	if d, err := config.LoadDevice(mount); err == nil {
		id = d.ID
		if d.Name != "" {
			name = d.Name
		}
	}
	last := sd.Last[id]
	moved := len(r.Received) > 0 || len(r.Sent) > 0
	if moved {
		last = Last{At: now, Card: name, Received: r.Received, Sent: r.Sent}
	} else if now.Sub(last.At) >= time.Minute { // not at each look at the card
		last.At, last.Card = now, name
	}
	sd.Last[id] = last
	if !bytes.Equal(was, sd.bytes()) {
		if err := sd.save(); err != nil {
			return nil, err
		}
	}
	wrote, err := writeCard(mount, sd.Doc, purge)
	if err != nil {
		return r, fmt.Errorf("the card's settings weren't written: %w", err)
	}
	if vs.card != nil {
		w, err := vs.write()
		if err != nil {
			return r, fmt.Errorf("the card's vault wasn't written: %w", err)
		}
		wrote = wrote || w
	}
	if moved || wrote {
		s.log().Info("settings merged with the card", "mount", mount, "received", strings.Join(r.Received, ", "), "sent", strings.Join(r.Sent, ", "))
	}
	if r.Skew > 0 && moved {
		s.log().Warn("the card has settings from the future: a computer's clock is wrong", "ahead", r.Skew.Round(time.Second).String(), "mount", mount)
	}
	if vs.sd != nil || vs.v.State != vault.None || leftOut {
		s.nowQuiet(mount, r)
	}
	return r, nil
}

// snapshot is the files' contents, to see whether apply changed them.
func (f *files) snapshot() (cfg, brief, kidsYAML []byte) {
	cfg, _ = json.Marshal(f.cfg)
	brief, _ = json.Marshal(f.brief)
	if f.kids != nil {
		kidsYAML, _ = f.kids.Bytes()
	}
	return cfg, brief, kidsYAML
}

func (d *Doc) clone() *Doc { return merge(d, newDoc()) }

// values are the live items.
func (d *Doc) values() map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, it := range d.Items {
		if !it.Deleted {
			out[k] = it.Value
		}
	}
	return out
}

// diff is what changed from a to b, in words.
func diff(a, b map[string]json.RawMessage) []string {
	var out []string
	for k, v := range b {
		if strings.HasPrefix(k, keyRemoved) { // the server itself is listed
			continue
		}
		if old, ok := a[k]; !ok || !bytes.Equal(old, v) {
			out = append(out, label(k, v))
		}
	}
	for k, v := range a {
		if _, ok := b[k]; !ok && !strings.HasPrefix(k, keyRemoved) {
			l := label(k, v)
			if strings.HasPrefix(k, keyServer) || strings.HasPrefix(k, keyPodcast) || strings.HasPrefix(k, keySection) || strings.HasPrefix(k, keyKidsItem) || strings.HasPrefix(k, keySecret) {
				l += " removed"
			}
			out = append(out, l)
		}
	}
	sort.Strings(out)
	return out
}

// override makes the items that differ this computer's (push) or the
// card's (pull), as of now.
func (s *Store) override(sd *side, card *Doc, how mode, skip func(string) bool) {
	from := sd.Doc
	if how == modePull {
		from = card
	}
	keys := map[string]bool{}
	for k := range sd.Doc.Items {
		keys[k] = true
	}
	for k := range card.Items {
		keys[k] = true
	}
	now := s.now().Truncate(time.Millisecond)
	next := map[string]Item{}
	for k := range keys {
		a, b := sd.Doc.Items[k], card.Items[k]
		it, ok := from.Items[k]
		if skip(k) || !known(k) || (ok && sameValue(a, b) && a.UpdatedBy != "" && b.UpdatedBy != "") {
			continue
		}
		if !ok {
			if ownRemoval(k) {
				continue // neither way removes a server
			}
			it = Item{Deleted: true}
		}
		it.UpdatedAt, it.UpdatedBy = now, sd.Computer
		for _, x := range []Item{a, b} {
			if !it.UpdatedAt.After(x.UpdatedAt) {
				it.UpdatedAt = x.UpdatedAt.Add(time.Millisecond)
			}
		}
		next[k] = it
	}
	for k, it := range next {
		sd.Doc.Items[k] = it
	}
}

// known says this version has the kind of item: others are carried along.
func known(k string) bool {
	for _, p := range []string{keyServer, keyPodcast, keySetting, keySection, keyBrief, keyKids, keySecret, keyPrivate} {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}

// separate gives a section of this computer's a new id when the card has a
// different one under it: section ids are numbered (news-2), so two
// computers that each add a section pick the same. They're different when
// they were made apart and read different addresses.
func (s *Store) separate(sd *side, card *Doc, f *files) {
	addr := func(it Item) string {
		var m struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(it.Value, &m)
		return m.URL
	}
	var keys []string
	for k := range sd.Doc.Items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		mine, theirs := sd.Doc.Items[k], card.Items[k]
		a, b := addr(mine), addr(theirs)
		if !strings.HasPrefix(k, keySection) || mine.Deleted || theirs.Deleted || theirs.Created == "" ||
			mine.Created == theirs.Created || a == "" || b == "" || a == b {
			continue
		}
		id := strings.TrimPrefix(k, keySection)
		v, _ := decode(mine.Value)
		to := f.freeID(sectionKind(v), card)
		l := sections(f.brief)
		i := slices.IndexFunc(l, func(x any) bool { return sectionID(x) == id })
		if i < 0 {
			continue
		}
		l[i].(map[string]any)["id"] = to
		v.(map[string]any)["id"] = to
		mine.Value, _ = canon(v)
		mine.UpdatedAt, mine.UpdatedBy = s.now().Truncate(time.Millisecond), sd.Computer
		sd.Doc.Items[keySection+to] = mine
		delete(sd.Doc.Items, k) // the id is the card's section's now
		s.renamed(l[i], id, to)
		s.log().Info("two computers added a briefing section with the same id: this one's is renamed", "id", id, "to", to)
	}
}

// freeID is an unused section id, as briefing.Config.NewID makes them.
func (f *files) freeID(kind string, card *Doc) string {
	for n := 2; ; n++ {
		id := fmt.Sprintf("%s-%d", kind, n)
		_, used := card.Items[keySection+id]
		if !used && !slices.ContainsFunc(sections(f.brief), func(x any) bool { return sectionID(x) == id }) {
			return id
		}
	}
}
