// SPDX-License-Identifier: GPL-2.0-or-later
package devsettings

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseLikeFirmware(t *testing.T) {
	in := "\xef\xbb\xbf# a comment\n" +
		"  appearance theme: orbit  \n" +
		"no colon here\n" +
		"\n" +
		"wps: /.rockbox/wps/quaver-orbit-dark.wps\n" +
		"   # indented comment\n" +
		"volume:-20\r\n" +
		"appearance theme: line\n"
	f, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := File{{"appearance theme", "line"}, {"wps", "/.rockbox/wps/quaver-orbit-dark.wps"}, {"volume", "-20"}}
	if !slices.Equal(f, want) {
		t.Fatalf("got %q", f)
	}
}

func TestRoundTrip(t *testing.T) {
	f := File{{"appearance theme", "orbit"}, {"appearance", "auto"}, {"start directory", "/Music/a: b/"}}
	g, err := Parse(strings.NewReader(string(f.Bytes("header", "two"))))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f, g) {
		t.Fatalf("round trip: %q", g)
	}
	if !strings.HasPrefix(string(f.Bytes("header")), "# header\nappearance theme: orbit\n") {
		t.Fatal(string(f.Bytes("header")))
	}
}

func TestOverlayAndState(t *testing.T) {
	card := t.TempDir()
	write(t, ConfigPath(card), "appearance theme: line\nappearance: dark\nshuffle: off\n")
	write(t, ResumePath(card), "IDX: 3\nvolume: -30\n")
	write(t, PendingPath(card), "appearance theme: orbit\nrepeat: one\n")
	s, err := Read(card)
	if err != nil {
		t.Fatal(err)
	}
	if v, p, ok := s.Value("appearance theme"); v != "orbit" || !p || !ok {
		t.Fatal(v, p, ok)
	}
	if v, p, ok := s.Value("appearance"); v != "dark" || p || !ok {
		t.Fatal(v, p, ok)
	}
	if v, _, _ := s.Value("volume"); v != "-30" {
		t.Fatal("volume from .resume.cfg:", v)
	}
	if _, _, ok := s.Value("IDX"); ok {
		t.Fatal("resume state read as a setting")
	}
	eff := s.Effective()
	want := File{{"appearance theme", "orbit"}, {"appearance", "dark"}, {"shuffle", "off"}, {"volume", "-30"}, {"repeat", "one"}}
	if !slices.Equal(eff, want) {
		t.Fatalf("effective %q", eff)
	}
}

func TestValidate(t *testing.T) {
	ok := []struct{ name, in, out string }{
		{"appearance theme", "Orbit", "orbit"},
		{"appearance", "AUTO", "auto"},
		{"appearance light from", "07:30", "450"},
		{"appearance dark from", "1140", "1140"},
		{"jump letter", "No", "off"},
		{"appearance", "Scheduled", "auto"},
		{"jump letter", "true", "on"},
		{"volume limit", "-20 dB", "-20"},
		{"volume", "-20", "-20"},
		{"replaygain type", "Album", "album"},
		{"replaygain type", "track shuffle", "track shuffle"}, // the firmware takes it; the menu doesn't offer it
		{"backlight timeout", "Always", "on"},
		{"backlight timeout", "Never", "off"},
		{"backlight timeout", "1½ h", "5400"},
		{"start in screen", "On", "wps"},
		{"start in screen", "files", "files"}, // Advanced: other start screens
		{"backlight timeout", "off", "off"},
		{"backlight timeout", "45", "45"},
		{"idle poweroff", "Off", "0"},
		{"brightness", "200", "200"},
		{"repeat", "One", "one"},
		{"crossfade", "Always", "always"},
		{"channels", "SWAP", "swap"},
		{"foreground color", "3BE3C4", "3be3c4"},
		{"start in screen", "WPS", "wps"},
		{"quaver sleep timer", "30", "30"}, // B1-T26: seconds, 30s to 12h
		{"quaver sleep timer", "43200", "43200"},
		{"power button", "Lock Buttons", "lock"}, // USA-T09: the player's labels
		{"power button", "turn off screen", "screen off"},
		{"power button", "Screen Off and Lock", "screen off and lock"},
		{"power button", "screen off", "screen off"},
		{"pomodoro end", "Chime only", "chime"}, // PT-T01: the player's labels
		{"pomodoro end", "fade music only", "fade"},
		{"pomodoro end", "chime and fade", "chime and fade"},
		{"pomodoro maximum", "2h 30min", "150"}, // PT-T06: as the player shows it, or minutes
		{"pomodoro maximum", "30min", "30"},
		{"pomodoro maximum", "6h", "360"},
		{"pomodoro maximum", "90", "90"},
		{"pomodoro keep screen on", "Yes", "on"}, // PT-T16: the player's labels, or off/on
		{"pomodoro keep screen on", "no", "off"},
		{"pomodoro keep screen on", "on", "on"},
		{"font", "/.rockbox/fonts/15-Inter.fnt", "/.rockbox/fonts/15-Inter.fnt"},
	}
	for _, c := range ok {
		got, err := Validate(c.name, c.in)
		if err != nil || got != c.out {
			t.Errorf("%s %q: %q %v", c.name, c.in, got, err)
		}
	}
	bad := []struct{ name, in string }{
		{"appearance theme", "neon"},
		{"appearance light from", "07:15"},
		{"appearance light from", "24:00"},
		{"appearance dark from", "1440"},
		{"jump letter", "maybe"},
		{"volume limit", "-3"},
		{"volume limit", "0"},
		{"brightness", "0"},
		{"idle poweroff", "61"},
		{"replaygain type", "loud"},
		{"appearance", "scheduled-ish"},
		{"balance", "loud"},
		{"quaver sleep timer", "43230"},
		{"power button", "off"},
		{"power button", "screen"},
		{"pomodoro end", "beep"},
		{"pomodoro maximum", "25"},
		{"pomodoro maximum", "0"},
		{"pomodoro maximum", "390"},
		{"pomodoro maximum", "7h"},
		{"pomodoro keep screen on", "always"},
		{"foreground color", "red"},
		{"no such setting", "1"},
		{"font", "a\nb"},
		{"font", strings.Repeat("x", 200)},
	}
	for _, c := range bad {
		if v, err := Validate(c.name, c.in); err == nil {
			t.Errorf("%s %q accepted as %q", c.name, c.in, v)
		}
	}
}

// Every Settings screen item is a setting the firmware has, with the same
// values (stock_gen.go comes from apps/settings_list.c).
func TestItemsMatchFirmware(t *testing.T) {
	if len(Stock()) < 150 {
		t.Fatalf("stock list has %d settings", len(Stock()))
	}
	keys := map[string]bool{}
	for _, it := range Items {
		if keys[it.Key] {
			t.Errorf("duplicate key %s", it.Key)
		}
		keys[it.Key] = true
		s, ok := LookupSpec(it.Name)
		if !ok {
			t.Errorf("%s: firmware has no %q", it.Key, it.Name)
			continue
		}
		// the menu may offer fewer choices than the firmware takes, never others
		for _, c := range it.Choices {
			if _, err := Validate(it.Name, c.Value); err != nil {
				t.Errorf("%s: choice %q: %v", it.Key, c.Value, err)
			}
			if s.Kind == KindChoice && !slices.Contains(s.Values, c.Value) {
				t.Errorf("%s: choice %q not in firmware %v", it.Key, c.Value, s.Values)
			}
		}
		if it.ShowWhen.Name != "" {
			if _, err := Validate(it.ShowWhen.Name, it.ShowWhen.Value); err != nil {
				t.Errorf("%s: ShowWhen: %v", it.Key, err)
			}
		}
		if it.Quaver && s.Step > 0 && (s.Min != it.Min || s.Max != it.Max || s.Step != it.Step) {
			t.Errorf("%s: range %d..%d/%d, firmware %d..%d/%d", it.Key, it.Min, it.Max, it.Step, s.Min, s.Max, s.Step)
		}
		if _, err := Validate(it.Name, it.Default); err != nil {
			t.Errorf("%s: default: %v", it.Key, err)
		}
	}
}

func TestResolve(t *testing.T) {
	for in, want := range map[string]string{"theme": "appearance theme", "Light-Dark": "appearance", "screen-timeout": "backlight timeout",
		"light-from": "appearance light from", "appearance theme": "appearance theme", "Shuffle": "shuffle", "eq enabled": "eq enabled"} {
		if got, err := Resolve(in); err != nil || got != want {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
	if _, err := Resolve("accent"); err == nil {
		t.Error("unknown name resolved")
	}
}

// USA-T08: Scrolling offers Natural / Standard; "theme", the firmware's
// default (Standard in every theme since B1-T76) until one is picked: valid
// and shown, never stepped to.
func TestScrolling(t *testing.T) {
	sc, ok := LookupItem("scrolling")
	if !ok || sc.Name != "scrolling" || sc.Section != "Behaviour › Lists & scrolling" || sc.Default != "theme" {
		t.Fatalf("scrolling item %+v", sc)
	}
	for in, want := range map[string]string{"Natural": "natural", "standard": "standard", "theme": "theme"} {
		if got, err := Validate("scrolling", in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if _, err := Validate("scrolling", "reverse"); err == nil {
		t.Error("reverse accepted")
	}
	if sc.Show("theme") != "Standard (default)" || sc.Show("natural") != "Natural" || sc.Show("standard") != "Standard" {
		t.Errorf("show %q %q %q", sc.Show("theme"), sc.Show("natural"), sc.Show("standard"))
	}
	if sc.Next("theme", 1) != "natural" || sc.Next("theme", -1) != "standard" ||
		sc.Next("natural", 1) != "standard" || sc.Next("standard", 1) != "natural" {
		t.Error("next")
	}
	// the player's Behaviour order: Scrolling, List Wraparound, Jump Letter
	i := slices.IndexFunc(Items, func(it Item) bool { return it.Key == "scrolling" })
	if i < 0 || Items[i+1].Key != "wraparound" || Items[i+2].Key != "jump-letter" {
		t.Error("order")
	}
}

func TestItemShowNext(t *testing.T) {
	th, _ := LookupItem("theme")
	if th.Show("orbit") != "Orbit" || th.Next("orbit", 1) != "line" || th.Next("line", -1) != "orbit" {
		t.Fatal("theme")
	}
	lf, _ := LookupItem("light-from")
	if lf.Show("450") != "07:30" || lf.Next("1410", 1) != "1410" || lf.Next("0", -1) != "0" || lf.Next("420", 1) != "450" {
		t.Fatal("light from")
	}
	v, _ := LookupItem("volume-limit")
	if v.Show("-20") != "-20 dB" || v.Next("-20", 1) != "-18" {
		t.Fatal("volume limit")
	}
	ld, _ := LookupItem("light-dark")
	if ld.Show("auto") != "Scheduled" {
		t.Fatal("Scheduled is the label for auto")
	}
	rs, _ := LookupItem("resume")
	if rs.Show("wps") != "On" || rs.Show("root") != "Off" || rs.Show("files") != "Off" || rs.Next("files", 1) != "wps" {
		t.Fatal("resume on power on")
	}
	if rs.Default != "root" { // B1-T74: the player starts on Home
		t.Fatal("resume on power on is Off by default:", rs.Default)
	}
	st, _ := LookupItem("screen-timeout")
	if st.Show("off") != "Never" || st.Show("on") != "Always" || st.Show("90") != "1.5 min" || st.Show("4500") != "1¼ h" {
		t.Fatal("screen timeout")
	}
	eq, _ := LookupItem("eq-preset")
	if eq.Show("vocal") != "Vocal" || eq.Show("custom") != "Custom" || eq.Next("custom", 1) == "custom" {
		t.Fatal("eq preset")
	}
	if _, err := Validate("quaver eq preset", "Custom"); err == nil {
		t.Fatal("Custom can't be set from the Mac")
	}
	if v, err := Validate("quaver eq preset", "Bass"); v != "bass" || err != nil {
		t.Fatal(v, err)
	}
	rg, _ := LookupItem("replaygain")
	if rg.Show("track shuffle") != "Track Gain if Shuffling" {
		t.Fatal("replaygain")
	}
	ap, _ := LookupItem("auto-power-off")
	if ap.Show("0") != "Off" || ap.Show("10") != "10 min" {
		t.Fatal("auto power off")
	}
	// the times show only when Light/Dark is Scheduled
	lf, _ = LookupItem("light-from")
	if lf.Visible(func(string) string { return "dark" }) || !lf.Visible(func(string) string { return "auto" }) || !th.Visible(nil) {
		t.Fatal("visibility")
	}
}

func TestQueueAndDiscard(t *testing.T) {
	card := t.TempDir()
	write(t, ConfigPath(card), "appearance theme: line\nshuffle: off\n")
	if err := Queue(card, File{{"appearance theme", "Orbit"}, {"jump letter", "No"}}); err != nil {
		t.Fatal(err)
	}
	// the player's own file is never touched
	if b, _ := os.ReadFile(ConfigPath(card)); string(b) != "appearance theme: line\nshuffle: off\n" {
		t.Fatal("config.cfg changed:", string(b))
	}
	p, _ := Load(PendingPath(card))
	if !slices.Equal(p, File{{"appearance theme", "orbit"}, {"jump letter", "off"}}) {
		t.Fatalf("pending %q", p)
	}
	// an invalid change writes nothing
	if err := Queue(card, File{{"shuffle", "on"}, {"appearance", "purple"}}); err == nil {
		t.Fatal("invalid accepted")
	}
	if p2, _ := Load(PendingPath(card)); !slices.Equal(p, p2) {
		t.Fatalf("pending changed by a failed queue: %q", p2)
	}
	// setting it back to what the player has drops the change
	if err := Queue(card, File{{"appearance theme", "line"}}); err != nil {
		t.Fatal(err)
	}
	if p, _ = Load(PendingPath(card)); !slices.Equal(p, File{{"jump letter", "off"}}) {
		t.Fatalf("pending %q", p)
	}
	if err := Discard(card, "jump letter"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(PendingPath(card)); !os.IsNotExist(err) {
		t.Fatal("empty pending file left")
	}
	if err := Discard(card); err != nil {
		t.Fatal("discard with nothing pending:", err)
	}
}

func TestExportImport(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	a, b := t.TempDir(), t.TempDir()
	write(t, ConfigPath(a), "appearance theme: line\nappearance: light\nrepeat: one\n")
	write(t, ResumePath(a), "volume: -24\n")
	write(t, PendingPath(a), "shuffle: on\n")
	out := filepath.Join(t.TempDir(), "h2.cfg")
	n, err := Export(a, out, "Kitchen H2")
	if err != nil || n != 5 {
		t.Fatal(n, err)
	}
	got, _ := Load(out)
	want := File{{"appearance theme", "line"}, {"appearance", "light"}, {"repeat", "one"}, {"volume", "-24"}, {"shuffle", "on"}}
	if !slices.Equal(got, want) {
		t.Fatalf("export %q", got)
	}
	q, skipped, err := Import(b, out)
	if err != nil || q != 5 || len(skipped) != 0 {
		t.Fatal(q, skipped, err)
	}
	if p, _ := Load(PendingPath(b)); !slices.Equal(p, want) {
		t.Fatalf("imported pending %q", p)
	}

	// a stock Rockbox .cfg: unknown names and bad values are skipped
	rb := filepath.Join(t.TempDir(), "theme.cfg")
	write(t, rb, "# rockbox theme\nwps: /.rockbox/wps/cabbiev2.wps\nfont: /.rockbox/fonts/08-Rockfont.fnt\n"+
		"foreground color: FFFFFF\nrecording format: wav\nappearance: neon\n")
	q, skipped, err = Import(b, rb)
	if err != nil || q != 3 || len(skipped) != 2 {
		t.Fatal(q, skipped, err)
	}
	if skipped[0].Name != "recording format" || skipped[1].Name != "appearance" {
		t.Fatalf("%+v", skipped)
	}
	if v, _ := Load(PendingPath(b)); func() string { x, _ := v.Get("foreground color"); return x }() != "ffffff" {
		t.Fatal("colour not normalised")
	}
	empty := filepath.Join(t.TempDir(), "e.cfg")
	write(t, empty, "# nothing\n")
	if _, _, err := Import(b, empty); err == nil {
		t.Fatal("empty import accepted")
	}
	if _, _, err := Import(b, filepath.Join(t.TempDir(), "missing.cfg")); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestProfile(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	a, b := t.TempDir(), t.TempDir()
	dev := config.NewDevice("Kitchen")
	if _, _, err := RestoreProfile(b, dev); err == nil {
		t.Fatal("restore with no profile")
	}
	write(t, ConfigPath(a), "appearance theme: orbit\n")
	p, n, err := SaveProfile(a, dev)
	if err != nil || n != 1 || !strings.HasPrefix(p, config.Dir()) {
		t.Fatal(p, n, err)
	}
	if q, _, err := RestoreProfile(b, dev); err != nil || q != 1 {
		t.Fatal(q, err)
	}
	if v, _ := Load(PendingPath(b)); !slices.Equal(v, File{{"appearance theme", "orbit"}}) {
		t.Fatalf("%q", v)
	}
}

func TestReadApplied(t *testing.T) {
	card := t.TempDir()
	if a, err := ReadApplied(card); a != nil || err != nil {
		t.Fatal(a, err)
	}
	write(t, AppliedPath(card), `{"time":"2026-12-12T09:30:00Z","applied":["appearance theme","shuffle"],`+
		`"rejected":[{"name":"volume","reason":"out of range"}]}`)
	a, err := ReadApplied(card)
	if err != nil || len(a.Applied) != 2 || a.Rejected[0].Reason != "out of range" ||
		!a.Time.Equal(time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)) {
		t.Fatal(a, err)
	}
	if s := a.Summary(); !strings.Contains(s, "applied 2 settings") || !strings.Contains(s, "rejected 1") {
		t.Fatal(s)
	}
	// the player's seconds are local wall-clock time: 1765531800 is
	// 2025-12-12 09:30:00 on the player's clock, whatever this computer's zone
	write(t, AppliedPath(card), `{"time":1765531800,"applied":["shuffle"],"rejected":[]}`)
	a, err = ReadApplied(card)
	if want := time.Date(2025, 12, 12, 9, 30, 0, 0, time.Local); err != nil || !a.Time.Equal(want) || strings.Contains(a.Summary(), "rejected") {
		t.Fatal(a, err)
	}
	write(t, AppliedPath(card), `{"time":`)
	if _, err := ReadApplied(card); err == nil {
		t.Fatal("bad json accepted")
	}
}

// USA-T09: Behaviour > Power Button. The Mac shows it with the player's
// labels, defaults to screen off and lock like the firmware, and queues the
// firmware's own value for the player to apply.
// B1-T32: stock's list wraparound, in Behaviour, Off by default on Quaver
func TestWraparound(t *testing.T) {
	name, err := Resolve("wraparound")
	if err != nil || name != "list wraparound" {
		t.Fatalf("%q %v", name, err)
	}
	it, ok := LookupItem("wraparound")
	if !ok || it.Section != "Behaviour › Lists & scrolling" || it.Label != "List Wraparound" || it.Quaver || it.Default != "off" {
		t.Fatalf("%+v", it)
	}
	for in, want := range map[string]string{"on": "on", "On": "on", "OFF": "off"} {
		if got, err := Validate("list wraparound", in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if it.Show("off") != "Off" || it.Show("on") != "On" {
		t.Error("labels")
	}
}

func TestPowerButton(t *testing.T) {
	name, err := Resolve("power-button")
	if err != nil || name != "power button" {
		t.Fatalf("%q %v", name, err)
	}
	it, ok := LookupItem("power-button")
	if !ok || it.Section != "Behaviour › Power & battery" || it.Label != "Power Button" || !it.Quaver {
		t.Fatalf("%+v", it)
	}
	// after Auto Power Off, as on the player (B1-T90)
	i := slices.IndexFunc(Items, func(x Item) bool { return x.Key == "power-button" })
	if i < 1 || Items[i-1].Key != "auto-power-off" || Items[i+1].Key != "power-double-press" {
		t.Fatalf("at %d", i)
	}
	if it.Default != "screen off and lock" || it.Show("") != "" || it.Show(it.Default) != "Screen Off and Lock" ||
		it.Show("lock") != "Lock Buttons" || it.Show("screen off") != "Turn Off Screen" {
		t.Fatal("labels")
	}
	if it.Next("screen off and lock", 1) != "lock" || it.Next("lock", -1) != "screen off and lock" {
		t.Fatal("choices don't wrap like the player's list")
	}
	card := t.TempDir()
	write(t, ConfigPath(card), "power button: screen off and lock\n")
	if err := Queue(card, File{{name, "Lock Buttons"}}); err != nil {
		t.Fatal(err)
	}
	if p, _ := Load(PendingPath(card)); !slices.Equal(p, File{{"power button", "lock"}}) {
		t.Fatalf("pending %q", p)
	}
	if err := Queue(card, File{{"power button", "sideways"}}); err == nil {
		t.Fatal("invalid value queued")
	}
}

// B1-T92: Behaviour > Power & battery > Power Button Double-Press, after
// Power Button and before Battery Care, the player's words; Bluetooth
// Settings by default (betas are built with Bluetooth)
func TestPowerDoublePress(t *testing.T) {
	name, err := Resolve("power-double-press")
	if err != nil || name != "power button double press" {
		t.Fatalf("%q %v", name, err)
	}
	it, ok := LookupItem("power-double-press")
	if !ok || it.Section != "Behaviour › Power & battery" || it.Label != "Power Button Double-Press" || !it.Quaver {
		t.Fatalf("%+v", it)
	}
	i := slices.IndexFunc(Items, func(x Item) bool { return x.Key == "power-double-press" })
	if i < 1 || Items[i-1].Key != "power-button" || Items[i+1].Key != "battery-care" {
		t.Fatalf("at %d", i)
	}
	// the firmware's values, in its order (stock_gen.go, a Bluetooth build)
	spec, ok := LookupSpec(name)
	if !ok {
		t.Fatal("not in stock_gen.go")
	}
	var values []string
	for _, c := range it.Choices {
		values = append(values, c.Value)
	}
	if !slices.Equal(values, spec.Values) {
		t.Fatalf("choices %q, firmware %q", values, spec.Values)
	}
	if it.Default != "bluetooth settings" || it.Show(it.Default) != "Bluetooth Settings" ||
		it.Show("bluetooth on off") != "Turn Bluetooth On/Off" || it.Show("play pause") != "Play/Pause" ||
		it.Show("nothing") != "Nothing" {
		t.Fatal("labels")
	}
	if it.Next("nothing", 1) != "bluetooth settings" || it.Next("bluetooth settings", -1) != "nothing" {
		t.Fatal("choices don't wrap like the player's list")
	}
	card := t.TempDir()
	if err := Queue(card, File{{name, "Home"}}); err != nil {
		t.Fatal(err)
	}
	if p, _ := Load(PendingPath(card)); !slices.Equal(p, File{{"power button double press", "home"}}) {
		t.Fatalf("pending %q", p)
	}
	if err := Queue(card, File{{name, "triple"}}); err == nil {
		t.Fatal("invalid value queued")
	}
}

// PT-T01, PT-T06, PT-T16: Behaviour > Pomodoro > End, Maximum and Keep
// screen on (B1-T90), after Resume on Power On (the player's Sleep Timer
// between them isn't a .cfg setting) and before Screen, with the player's
// labels and defaults, and the firmware's values queued for the player.
func TestPomodoro(t *testing.T) {
	for key, name := range map[string]string{"pomodoro-end": "pomodoro end", "pomodoro-max": "pomodoro maximum",
		"pomodoro-screen-on": "pomodoro keep screen on"} {
		if got, err := Resolve(key); err != nil || got != name {
			t.Fatalf("%s: %q %v", key, got, err)
		}
	}
	end, ok := LookupItem("pomodoro-end")
	if !ok || end.Section != "Behaviour › Pomodoro" || end.Label != "End" || end.Title() != "Pomodoro › End" || !end.Quaver {
		t.Fatalf("%+v", end)
	}
	max, ok := LookupItem("pomodoro maximum")
	if !ok || max.Section != "Behaviour › Pomodoro" || max.Label != "Maximum" || !max.Quaver {
		t.Fatalf("%+v", max)
	}
	on, ok := LookupItem("pomodoro keep screen on")
	if !ok || on.Section != "Behaviour › Pomodoro" || on.Label != "Keep screen on" || !on.Quaver ||
		on.Default != "off" || on.Show("off") != "No" || on.Show("on") != "Yes" {
		t.Fatalf("%+v", on)
	}
	i := slices.IndexFunc(Items, func(x Item) bool { return x.Key == "pomodoro-end" })
	// B1-T90: right after Resume on Power On, then Screen's
	if i < 1 || Items[i-1].Key != "resume" || Items[i+1].Key != "pomodoro-max" ||
		Items[i+2].Key != "pomodoro-screen-on" || Items[i+3].Key != "brightness" {
		t.Fatalf("order at %d", i)
	}
	if end.Default != "chime and fade" || end.Show(end.Default) != "Chime and fade music" ||
		end.Show("chime") != "Chime only" || end.Show("fade") != "Fade music only" {
		t.Fatal("end labels")
	}
	if end.Next("fade", 1) != "chime and fade" {
		t.Fatal("end doesn't wrap like the player's list")
	}
	// 30 min to 6 h in 30 min steps, 2h by default (PT-T11), as the player
	// writes them (quaver_sleep_format())
	if len(max.Choices) != 12 || max.Default != "120" || max.Show("120") != "2h" ||
		max.Show("150") != "2h 30min" ||
		max.Show("30") != "30min" || max.Show("60") != "1h" || max.Show("360") != "6h" {
		t.Fatalf("maximum labels %v", max.Choices)
	}
	if max.Next("150", 1) != "180" || max.Next("150", -1) != "120" || max.Next("360", 1) != "30" {
		t.Fatal("maximum steps")
	}
	// the last time started is the player's state: not on the screen
	if _, ok := LookupItem("pomodoro minutes"); ok {
		t.Fatal("pomodoro minutes is an item")
	}
	card := t.TempDir()
	write(t, ConfigPath(card), "pomodoro end: chime and fade\npomodoro maximum: 150\n")
	if err := Queue(card, File{{"pomodoro end", "Fade music only"}, {"pomodoro maximum", "1h"}}); err != nil {
		t.Fatal(err)
	}
	if p, _ := Load(PendingPath(card)); !slices.Equal(p, File{{"pomodoro end", "fade"}, {"pomodoro maximum", "60"}}) {
		t.Fatalf("pending %q", p)
	}
	if err := Queue(card, File{{"pomodoro maximum", "45"}}); err == nil {
		t.Fatal("off-step maximum queued")
	}
}

// USA-T12: the player saves to config.cfg.new and .resume.cfg.new and
// renames them only at its next boot: those are its settings now.
func TestReadSavedSinceBoot(t *testing.T) {
	mount := t.TempDir()
	os.MkdirAll(filepath.Join(mount, ".rockbox"), 0o755)
	os.WriteFile(ConfigPath(mount), []byte("backlight timeout: 15\nbrightness: 70\n"), 0o644)
	os.WriteFile(ResumePath(mount), []byte("volume: -40\n"), 0o644)
	s, err := Read(mount)
	if v, _ := s.Current.Get("backlight timeout"); err != nil || v != "15" {
		t.Fatal(v, err)
	}
	os.WriteFile(ConfigPath(mount)+".new", []byte("backlight timeout: 60\n"), 0o644)
	os.WriteFile(ResumePath(mount)+".new", []byte("volume: -30\n"), 0o644)
	s, err = Read(mount)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Current.Get("backlight timeout"); v != "60" {
		t.Fatal("config.cfg.new not read:", v)
	}
	if _, ok := s.Current.Get("brightness"); ok { // back to its default: not in the new file
		t.Fatal("config.cfg read under config.cfg.new")
	}
	if v, _ := s.Current.Get("volume"); v != "-30" {
		t.Fatal(".resume.cfg.new not read:", v)
	}
}

// B1-T90: Behaviour's groups and order are the player's
// (apps/menus/main_menu.c): Resume, then Pomodoro, Screen, Power & battery,
// Lists & scrolling (Sleep Timer and Date & Time aren't settings here).
func TestBehaviourGroups(t *testing.T) {
	var got []string
	for _, it := range Items {
		if strings.HasPrefix(it.Section, "Behaviour") {
			got = append(got, it.Section+": "+it.Label)
		}
	}
	want := []string{
		"Behaviour: Resume on Power On",
		"Behaviour › Pomodoro: End", "Behaviour › Pomodoro: Maximum", "Behaviour › Pomodoro: Keep screen on",
		"Behaviour › Screen: Brightness", "Behaviour › Screen: Timeout",
		"Behaviour › Power & battery: Auto Power Off", "Behaviour › Power & battery: Power Button",
		"Behaviour › Power & battery: Power Button Double-Press",
		"Behaviour › Power & battery: Battery Care",
		"Behaviour › Lists & scrolling: Scrolling", "Behaviour › Lists & scrolling: List Wraparound",
		"Behaviour › Lists & scrolling: Jump Letter",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Behaviour:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// in a message, with its group
	if it, _ := LookupItem("screen-timeout"); it.Title() != "Screen › Timeout" {
		t.Errorf("Title %q", it.Title())
	}
	if it, _ := LookupItem("resume"); it.Title() != "Resume on Power On" {
		t.Errorf("Title %q", it.Title())
	}
	if _, err := Validate("pomodoro maximum", "45"); err == nil || !strings.HasPrefix(err.Error(), "Pomodoro › Maximum: ") {
		t.Errorf("error %v", err)
	}
}

// B-T12: Bluetooth's on/off is a Settings item of its own, after Sound and
// before Advanced (the player: Sound, Bluetooth, About), off by default,
// on or off only, and the firmware's own setting.
func TestBluetoothItem(t *testing.T) {
	it, ok := LookupItem("bluetooth")
	if !ok || it.Name != "bluetooth" || it.Section != "Bluetooth" || it.Label != "Bluetooth" ||
		it.Default != "off" || !it.Quaver {
		t.Fatalf("bluetooth item: %+v %v", it, ok)
	}
	var secs []string
	for _, x := range Items {
		if len(secs) == 0 || secs[len(secs)-1] != x.Section {
			secs = append(secs, x.Section)
		}
	}
	if secs[len(secs)-1] != "Bluetooth" || secs[len(secs)-2] != "Sound" {
		t.Errorf("sections end %v, want ... Sound, Bluetooth", secs)
	}
	for _, v := range []string{"on", "off"} {
		if got, err := Validate("bluetooth", v); err != nil || got != v {
			t.Errorf("bluetooth %s: %q %v", v, got, err)
		}
	}
	for _, v := range []string{"yes", "1", "maybe"} {
		if _, err := Validate("bluetooth", v); err == nil {
			t.Errorf("bluetooth %q accepted", v)
		}
	}
	if s, ok := LookupSpec("bluetooth"); !ok || !slices.Equal(s.Values, []string{"off", "on"}) {
		t.Errorf("the firmware's bluetooth setting: %+v %v", s, ok)
	}
	if it.Show("on") != "On" || it.Show("off") != "Off" {
		t.Errorf("shown as %q / %q", it.Show("on"), it.Show("off"))
	}
}
