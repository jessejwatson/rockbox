// SPDX-License-Identifier: GPL-2.0-or-later
package devsettings

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Kind is how a setting's value is written.
type Kind int

// Kinds of setting, as in apps/settings_list.c.
const (
	KindText   Kind = iota // a string or path
	KindChoice             // one of Values
	KindInt                // a number, in Min..Max when Step > 0
	KindTable              // a number from a table, or one of Values
	KindRGB                // rrggbb
	KindCustom             // its own syntax (EQ bands, root menu order, ...)
)

// Spec is one setting the firmware knows, by its config file name.
type Spec struct {
	Name           string
	Kind           Kind
	Values         []string
	Min, Max, Step int
}

// Choice is one value of a device setting, and the word the player shows.
type Choice struct{ Value, Label string }

// Item is a setting on the companion's Settings screen and a plain name for
// `quaver settings`. Sections, labels and choices are the player's own
// Settings menu (USA-T02: Appearance, Behaviour, Sound, Bluetooth (B-T12),
// About, Advanced).
// Only persistent .cfg settings are here: the player's Sleep timer and Date
// & time aren't, and About has nothing to set. Everything else is Advanced,
// by its Rockbox name. Adding an item (Colours, USA-T03) is one entry.
type Item struct {
	Key      string // plain name: theme, light-dark, ...
	Name     string // config file name
	Section  string
	Label    string
	Choices  []Choice // the choices the player's menu offers
	Min      int      // number items: range and step
	Max      int
	Step     int
	Unit     string
	Zero     string   // a number item's label for 0 ("Off")
	Other    string   // a choice item's label for values it doesn't offer
	Hidden   []Choice // values the firmware writes but the menu never offers: valid and shown, not stepped to
	Time     bool     // minutes after midnight, shown and typed as HH:MM
	Default  string   // the firmware's default, when the file doesn't say
	Quaver   bool     // a Quaver setting: only these values are valid
	ShowWhen Entry    // only shown when that setting has that value
}

// the player lists No first (stock on/off settings)
var yesNo = []Choice{{"off", "No"}, {"on", "Yes"}}

// hoursMins lists minutes from..to in steps, labelled as the player's
// quaver_sleep_format() shows them: "30min", "1h", "2h 30min"
func hoursMins(from, to, step int) []Choice {
	var cs []Choice
	for m := from; m <= to; m += step {
		l := fmt.Sprintf("%dmin", m%60)
		switch {
		case m >= 60 && m%60 == 0:
			l = fmt.Sprintf("%dh", m/60)
		case m >= 60:
			l = fmt.Sprintf("%dh %dmin", m/60, m%60)
		}
		cs = append(cs, Choice{strconv.Itoa(m), l})
	}
	return cs
}

// Items is the Settings screen, in the player's order, with its labels
// (agreed with Jim for USA-T02).
var Items = []Item{
	{Key: "light-dark", Name: "appearance", Section: "Appearance", Label: "Light / Dark", Quaver: true, Default: "dark",
		Choices: []Choice{{"light", "Light"}, {"dark", "Dark"}, {"auto", "Scheduled"}}},
	{Key: "light-from", Name: "appearance light from", Section: "Appearance", Label: "Light from", Quaver: true,
		Time: true, Min: 0, Max: 23*60 + 30, Step: 30, Default: "420", ShowWhen: Entry{"appearance", "auto"}},
	{Key: "dark-from", Name: "appearance dark from", Section: "Appearance", Label: "Dark from", Quaver: true,
		Time: true, Min: 0, Max: 23*60 + 30, Step: 30, Default: "1140", ShowWhen: Entry{"appearance", "auto"}},
	// USA-T03: swatch 1 is each theme's own accent
	{Key: "colours", Name: "appearance accent", Section: "Appearance", Label: "Colours", Quaver: true, Default: "original",
		Choices: []Choice{{"original", "Original"}, {"red", "Red"}, {"amber", "Amber"},
			{"green", "Green"}, {"violet", "Violet"}, {"pink", "Pink"}}},
	{Key: "theme", Name: "appearance theme", Section: "Appearance", Label: "Theme", Quaver: true, Default: "line",
		Choices: []Choice{{"line", "Line"}, {"orbit", "Orbit"}}},

	// B1-T90: Behaviour in the player's groups (apps/menus/main_menu.c), in its
	// order, each item named as there ("End" under Pomodoro)
	// stock "start in screen": On = Now Playing (wps), Off = the menu (root);
	// other start screens (Advanced) show as Off, as on the player. Off by
	// default since B1-T74 (it was On)
	{Key: "resume", Name: "start in screen", Section: "Behaviour", Label: "Resume on Power On", Default: "root",
		Choices: []Choice{{"root", "Off"}, {"wps", "On"}}, Other: "Off"},
	// PT-T01: what happens when the Pomodoro's time is up (apps/quaver_pomodoro.c)
	{Key: "pomodoro-end", Name: "pomodoro end", Section: "Behaviour › Pomodoro", Label: "End", Quaver: true,
		Default: "chime and fade", Choices: []Choice{{"chime and fade", "Chime and fade music"},
			{"chime", "Chime only"}, {"fade", "Fade music only"}}},
	// PT-T06: the longest time the Pomodoro's dial goes to, minutes, shown as
	// the player shows it ("2h 30min"). Its last time started ("pomodoro
	// minutes") is the player's state, not a setting, so it isn't here.
	// 2h by default (PT-T11; 2h 30min before)
	{Key: "pomodoro-max", Name: "pomodoro maximum", Section: "Behaviour › Pomodoro", Label: "Maximum", Quaver: true,
		Min: 30, Max: 360, Step: 30, Default: "120", Choices: hoursMins(30, 360, 30)},
	// PT-T16: keep the screen on while a timer runs on the Pomodoro screen
	{Key: "pomodoro-screen-on", Name: "pomodoro keep screen on", Section: "Behaviour › Pomodoro",
		Label: "Keep screen on", Quaver: true,
		Choices: yesNo, Default: "off"}, // OFFON_SETTING: the player shows No / Yes
	// brightness range: firmware/export/config/erosqnative.h
	{Key: "brightness", Name: "brightness", Section: "Behaviour › Screen", Label: "Brightness", Min: 1, Max: 255, Step: 1, Default: "70"},
	// the stock table (timeout_sec_common), in seconds
	{Key: "screen-timeout", Name: "backlight timeout", Section: "Behaviour › Screen", Label: "Timeout", Default: "15",
		Choices: []Choice{{"off", "Never"}, {"on", "Always"},
			{"1", "1 s"}, {"2", "2 s"}, {"3", "3 s"}, {"4", "4 s"}, {"5", "5 s"}, {"6", "6 s"}, {"7", "7 s"}, {"8", "8 s"}, {"9", "9 s"}, {"10", "10 s"}, {"15", "15 s"}, {"20", "20 s"}, {"25", "25 s"}, {"30", "30 s"}, {"45", "45 s"}, {"60", "1 min"}, {"90", "1.5 min"}, {"120", "2 min"}, {"180", "3 min"}, {"240", "4 min"}, {"300", "5 min"}, {"600", "10 min"}, {"900", "15 min"}, {"1200", "20 min"}, {"1500", "25 min"}, {"1800", "30 min"}, {"2700", "45 min"}, {"3600", "1 h"}, {"4500", "1¼ h"}, {"5400", "1½ h"}, {"6300", "1¾ h"}, {"7200", "2 h"}}},
	{Key: "auto-power-off", Name: "idle poweroff", Section: "Behaviour › Power & battery", Label: "Auto Power Off", Min: 0, Max: 60, Step: 1,
		Unit: "min", Zero: "Off", Default: "10"},
	// USA-T09: what a short press of the power button does (apps/action.c);
	// holding it still powers off
	{Key: "power-button", Name: "power button", Section: "Behaviour › Power & battery", Label: "Power Button", Quaver: true,
		Default: "screen off and lock", Choices: []Choice{{"lock", "Lock Buttons"}, {"screen off", "Turn Off Screen"},
			{"screen off and lock", "Screen Off and Lock"}}},
	// B1-T92: what two short presses of the power button do (apps/action.c,
	// apps/quaver.c). Bluetooth Settings by default on Bluetooth builds (as
	// betas are); without Bluetooth the player has neither Bluetooth choice
	// and Nothing is its default
	{Key: "power-double-press", Name: "power button double press", Section: "Behaviour › Power & battery",
		Label: "Power Button Double-Press", Quaver: true, Default: "bluetooth settings",
		Choices: []Choice{{"bluetooth settings", "Bluetooth Settings"}, {"bluetooth on off", "Turn Bluetooth On/Off"},
			{"play pause", "Play/Pause"}, {"sleep timer", "Sleep Timer"}, {"pomodoro", "Pomodoro"},
			{"sounds", "Sounds"}, {"home", "Home"}, {"nothing", "Nothing"}}},
	// DB-T09: the charge limit while plugged in (apps/quaver_battery.c);
	// on the player it's Battery Care > Charge Limit
	{Key: "battery-care", Name: "battery care", Section: "Behaviour › Power & battery", Label: "Battery Care", Quaver: true, Default: "off",
		Choices: []Choice{{"off", "Off"}, {"60", "60%"}, {"70", "70%"}, {"80", "80%"}, {"90", "90%"}}},
	// USA-T08: "theme" (the default, never offered) followed the theme; since
	// B1-T76 it is Standard in every theme. Picking a value keeps it
	{Key: "scrolling", Name: "scrolling", Section: "Behaviour › Lists & scrolling", Label: "Scrolling", Quaver: true, Default: "theme",
		Choices: []Choice{{"natural", "Natural"}, {"standard", "Standard"}},
		Hidden:  []Choice{{"theme", "Standard (default)"}}},
	// B1-T32: stock "list wraparound", Off on Quaver, shown as Off / On
	{Key: "wraparound", Name: "list wraparound", Section: "Behaviour › Lists & scrolling", Label: "List Wraparound",
		Choices: []Choice{{"off", "Off"}, {"on", "On"}}, Default: "off"},
	{Key: "jump-letter", Name: "jump letter", Section: "Behaviour › Lists & scrolling", Label: "Jump Letter", Quaver: true,
		Choices: yesNo, Default: "on"}, // OFFON_SETTING: the player shows No / Yes

	// volume units and range: firmware/export/eros_qn_codec.h, audiohw.h
	{Key: "volume-limit", Name: "volume limit", Section: "Sound", Label: "Volume Limit", Min: -74, Max: -2, Step: 2, Unit: "dB", Default: "-2"},
	// USA-T02: only records the last preset picked; applying it sets eq enabled,
	// eq precut and the eq filter gains (the firmware's import calls
	// quaver_eq_apply_preset). Custom ("EQ on, bands as they are") is only
	// picked on the player: shown, never offered or queued from here.
	{Key: "eq-preset", Name: "quaver eq preset", Section: "Sound", Label: "EQ Preset", Quaver: true, Default: "flat",
		Choices: []Choice{{"flat", "Flat"}, {"bass", "Bass"}, {"treble", "Treble"}, {"vocal", "Vocal"}}, Other: "Custom"},
	{Key: "balance", Name: "balance", Section: "Sound", Label: "Balance", Min: -100, Max: 100, Step: 1, Unit: "%", Default: "0"},
	{Key: "replaygain", Name: "replaygain type", Section: "Sound", Label: "ReplayGain", Default: "track shuffle",
		Choices: []Choice{{"track", "Track Gain"}, {"album", "Album Gain"}, {"track shuffle", "Track Gain if Shuffling"}, {"off", "Off"}}},
	{Key: "crossfade", Name: "crossfade", Section: "Sound", Label: "Crossfade", Default: "off",
		Choices: []Choice{{"off", "Off"}, {"auto track change", "Automatic Track Change Only"},
			{"man track skip", "Manual Track Skip Only"}, {"shuffle", "Shuffle"},
			{"shuffle or man track skip", "Shuffle or Manual Track Skip"}, {"always", "Always"}}},
	// B-T12: Settings → Bluetooth, between Sound and About. Off by default
	// (it uses more battery); the player's own screen turns it on and pairs.
	// Only the on/off setting: what's paired (/.quaver/bluetooth/) stays on
	// the player, never read, synced or copied. A firmware without Bluetooth
	// (a stable, for now) ignores it.
	{Key: "bluetooth", Name: "bluetooth", Section: "Bluetooth", Label: "Bluetooth", Quaver: true, Default: "off",
		Choices: []Choice{{"off", "Off"}, {"on", "On"}}},
}

// Visible says whether the player's menu shows an item, given a lookup of
// current values.
func (it Item) Visible(get func(name string) string) bool {
	return it.ShowWhen.Name == "" || get(it.ShowWhen.Name) == it.ShowWhen.Value
}

// Stock returns the settings the firmware reads from a .cfg file.
func Stock() []Spec { return stock }

// LookupItem finds a Settings screen item by plain name or config name.
func LookupItem(name string) (Item, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, it := range Items {
		if it.Key == n || it.Name == n {
			return it, true
		}
	}
	return Item{}, false
}

// LookupSpec finds a firmware setting by config file name.
func LookupSpec(name string) (Spec, bool) {
	for _, s := range stock {
		if s.Name == name {
			return s, true
		}
	}
	return Spec{}, false
}

// Resolve maps a plain name (theme) or a config name (appearance theme) to
// the config name.
func Resolve(name string) (string, error) {
	if it, ok := LookupItem(name); ok {
		return it.Name, nil
	}
	n := strings.TrimSpace(name)
	if _, ok := LookupSpec(n); ok {
		return n, nil
	}
	if _, ok := LookupSpec(strings.ToLower(n)); ok {
		return strings.ToLower(n), nil
	}
	return "", fmt.Errorf("unknown setting %q (see quaver settings for the names)", name)
}

var hexRGB = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

// Validate checks a value for a config name and returns it as the firmware
// writes it (labels like "Orbit" or "Yes" and times like 07:30 are
// accepted for Settings screen items).
func Validate(name, value string) (string, error) {
	v := strings.TrimSpace(value)
	if strings.ContainsAny(v, "\r\n") {
		return "", fmt.Errorf("%s: the value can't contain a line break", name)
	}
	if len(name)+2+len(v) > MaxLine {
		return "", fmt.Errorf("%s: the line is longer than the player reads (%d characters)", name, MaxLine)
	}
	if it, ok := LookupItem(name); ok && it.Name == name {
		c, err := validateItem(it, v)
		if it.Quaver || len(it.Choices) == 0 || err == nil {
			return c, err // Quaver settings and the H2's ranges are exact
		}
		// the menu offers fewer choices than the firmware takes
	}
	s, ok := LookupSpec(name)
	if !ok {
		return "", fmt.Errorf("unknown setting %q", name)
	}
	switch s.Kind {
	case KindChoice:
		if i := slices.IndexFunc(s.Values, func(x string) bool { return strings.EqualFold(x, v) }); i >= 0 {
			return s.Values[i], nil
		}
		return "", fmt.Errorf("%s: %q isn't one of %s", name, v, strings.Join(s.Values, ", "))
	case KindInt:
		n, err := strconv.Atoi(v)
		if err != nil {
			return "", fmt.Errorf("%s: %q isn't a whole number", name, v)
		}
		if s.Step > 0 && (n < s.Min || n > s.Max) {
			return "", fmt.Errorf("%s: %d is outside %d to %d", name, n, s.Min, s.Max)
		}
		return strconv.Itoa(n), nil
	case KindTable:
		if i := slices.IndexFunc(s.Values, func(x string) bool { return strings.EqualFold(x, v) }); i >= 0 {
			return s.Values[i], nil
		}
		if _, err := strconv.Atoi(v); err != nil {
			return "", fmt.Errorf("%s: %q isn't a number", name, v)
		}
		return v, nil
	case KindRGB:
		if !hexRGB.MatchString(v) {
			return "", fmt.Errorf("%s: %q isn't a colour like 3be3c4", name, v)
		}
		return strings.ToLower(v), nil
	}
	if v == "" {
		return "", fmt.Errorf("%s: empty value", name)
	}
	return v, nil
}

func validateItem(it Item, v string) (string, error) {
	if len(it.Choices) > 0 {
		for _, c := range slices.Concat(it.Choices, it.Hidden) {
			if strings.EqualFold(v, c.Value) || strings.EqualFold(v, c.Label) {
				return c.Value, nil
			}
		}
		if slices.Equal(it.Choices, yesNo) {
			switch strings.ToLower(v) {
			case "true", "1":
				return "on", nil
			case "false", "0":
				return "off", nil
			}
		}
		var ls []string
		for _, c := range it.Choices {
			ls = append(ls, c.Label)
		}
		return "", fmt.Errorf("%s: %q isn't one of %s", it.Title(), v, strings.Join(ls, ", "))
	}
	n, err := parseNumber(it, v)
	if err != nil {
		return "", err
	}
	if n < it.Min || n > it.Max || (n-it.Min)%it.Step != 0 {
		if it.Time {
			return "", fmt.Errorf("%s: %s isn't a time on the half hour", it.Title(), v)
		}
		return "", fmt.Errorf("%s: %d isn't %d to %d in steps of %d", it.Title(), n, it.Min, it.Max, it.Step)
	}
	return strconv.Itoa(n), nil
}

func parseNumber(it Item, v string) (int, error) {
	if it.Zero != "" && strings.EqualFold(v, it.Zero) {
		return 0, nil
	}
	if it.Time {
		if h, m, ok := strings.Cut(v, ":"); ok {
			hh, err1 := strconv.Atoi(h)
			mm, err2 := strconv.Atoi(m)
			if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
				return 0, fmt.Errorf("%s: %q isn't a time like 07:30", it.Title(), v)
			}
			return hh*60 + mm, nil
		}
	}
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(v, it.Unit), " "))
	if it.Unit == "" {
		s = v
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		if it.Time {
			return 0, fmt.Errorf("%s: %q isn't a time like 07:30", it.Title(), v)
		}
		return 0, fmt.Errorf("%s: %q isn't a whole number", it.Title(), v)
	}
	return n, nil
}

// Title is the label with its group, for where it stands alone (a message,
// an error): "Pomodoro › Maximum" for Behaviour's Pomodoro group (B1-T90).
// In a list, under its section's heading, the Label alone.
func (it Item) Title() string {
	if _, group, ok := strings.Cut(it.Section, " › "); ok {
		return group + " › " + it.Label
	}
	return it.Label
}

// Show returns a value the way the player shows it.
func (it Item) Show(value string) string {
	for _, c := range slices.Concat(it.Choices, it.Hidden) {
		if c.Value == value {
			return c.Label
		}
	}
	if it.Other != "" && value != "" {
		return it.Other
	}
	if it.Time {
		if n, err := strconv.Atoi(value); err == nil {
			return fmt.Sprintf("%02d:%02d", n/60, n%60)
		}
	}
	if it.Zero != "" && value == "0" {
		return it.Zero
	}
	if it.Unit != "" && value != "" {
		return value + " " + it.Unit
	}
	return value
}

// Next returns the value d steps on from value (d is -1 or +1), staying in
// range; choices wrap round, like the player's lists.
func (it Item) Next(value string, d int) string {
	if len(it.Choices) > 0 {
		i := slices.IndexFunc(it.Choices, func(c Choice) bool { return c.Value == value })
		n := len(it.Choices)
		if i < 0 && slices.ContainsFunc(it.Hidden, func(c Choice) bool { return c.Value == value }) {
			// from a hidden value: the first choice, or the last going back
			if d > 0 {
				return it.Choices[0].Value
			}
			return it.Choices[n-1].Value
		}
		if i < 0 {
			i = 0
		}
		return it.Choices[((i+d)%n+n)%n].Value
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		n, _ = strconv.Atoi(it.Default)
	}
	n = min(max(n+d*it.Step, it.Min), it.Max)
	return strconv.Itoa(n)
}
