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
// (apps/menus/main_menu.c, apps/lang/english.lang).
type Item struct {
	Key     string // plain name: theme, mode, ...
	Name    string // config file name
	Section string
	Label   string
	Choices []Choice
	Min     int // KindInt items: range and step
	Max     int
	Step    int
	Unit    string
	Time    bool   // minutes after midnight, shown and typed as HH:MM
	Default string // the firmware's default, when the file doesn't say
	Quaver  bool   // a Quaver setting (validated exactly)
}

var yesNo = []Choice{{"on", "Yes"}, {"off", "No"}}

// Items is the Settings screen, in the player's order.
var Items = []Item{
	{Key: "theme", Name: "appearance theme", Section: "Appearance", Label: "Theme", Quaver: true, Default: "line",
		Choices: []Choice{{"line", "Line"}, {"orbit", "Orbit"}, {"tiles", "Tiles"}}},
	{Key: "mode", Name: "appearance", Section: "Appearance", Label: "Mode", Quaver: true, Default: "dark",
		Choices: []Choice{{"light", "Light"}, {"dark", "Dark"}, {"auto", "Auto"}}},
	{Key: "light-from", Name: "appearance light from", Section: "Appearance", Label: "Light from", Quaver: true,
		Time: true, Min: 0, Max: 23*60 + 30, Step: 30, Default: "420"},
	{Key: "dark-from", Name: "appearance dark from", Section: "Appearance", Label: "Dark from", Quaver: true,
		Time: true, Min: 0, Max: 23*60 + 30, Step: 30, Default: "1140"},
	{Key: "jump-letter", Name: "jump letter", Section: "Appearance", Label: "Jump Letter", Quaver: true,
		Choices: yesNo, Default: "on"},

	// ranges: firmware/export/eros_qn_codec.h (volume) and audiohw.h
	{Key: "volume", Name: "volume", Section: "Sound Settings", Label: "Volume", Min: -74, Max: -2, Step: 2, Unit: "dB", Default: "-2"},
	{Key: "bass", Name: "bass", Section: "Sound Settings", Label: "Bass", Min: -24, Max: 24, Step: 1, Unit: "dB", Default: "0"},
	{Key: "treble", Name: "treble", Section: "Sound Settings", Label: "Treble", Min: -24, Max: 24, Step: 1, Unit: "dB", Default: "0"},
	{Key: "balance", Name: "balance", Section: "Sound Settings", Label: "Balance", Min: -100, Max: 100, Step: 1, Unit: "%", Default: "0"},
	{Key: "channels", Name: "channels", Section: "Sound Settings", Label: "Channel Configuration", Default: "stereo",
		Choices: []Choice{{"stereo", "Stereo"}, {"mono", "Mono"}, {"custom", "Custom"}, {"mono left", "Mono Left"},
			{"mono right", "Mono Right"}, {"karaoke", "Karaoke"}, {"swap", "Swap Left & Right"}}},
	{Key: "eq", Name: "eq enabled", Section: "Sound Settings", Label: "Enable EQ", Choices: yesNo, Default: "off"},

	{Key: "shuffle", Name: "shuffle", Section: "Playback Settings", Label: "Shuffle", Choices: yesNo, Default: "off"},
	{Key: "repeat", Name: "repeat", Section: "Playback Settings", Label: "Repeat", Default: "all",
		Choices: []Choice{{"off", "Off"}, {"all", "All"}, {"one", "One"}, {"shuffle", "Shuffle"}}},
	{Key: "play-selected", Name: "play selected", Section: "Playback Settings", Label: "Play Selected First", Choices: yesNo, Default: "on"},
	{Key: "crossfade", Name: "crossfade", Section: "Playback Settings", Label: "Crossfade", Default: "off",
		Choices: []Choice{{"off", "Off"}, {"auto track change", "Automatic Track Change Only"},
			{"man track skip", "Manual Track Skip Only"}, {"shuffle", "Shuffle"},
			{"shuffle or man track skip", "Shuffle or Manual Track Skip"}, {"always", "Always"}}},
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
		return validateItem(it, v)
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
		for _, c := range it.Choices {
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
		return "", fmt.Errorf("%s: %q isn't one of %s", it.Label, v, strings.Join(ls, ", "))
	}
	n, err := parseNumber(it, v)
	if err != nil {
		return "", err
	}
	if n < it.Min || n > it.Max || (n-it.Min)%it.Step != 0 {
		if it.Time {
			return "", fmt.Errorf("%s: %s isn't a time on the half hour", it.Label, v)
		}
		return "", fmt.Errorf("%s: %d isn't %d to %d in steps of %d", it.Label, n, it.Min, it.Max, it.Step)
	}
	return strconv.Itoa(n), nil
}

func parseNumber(it Item, v string) (int, error) {
	if it.Time {
		if h, m, ok := strings.Cut(v, ":"); ok {
			hh, err1 := strconv.Atoi(h)
			mm, err2 := strconv.Atoi(m)
			if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
				return 0, fmt.Errorf("%s: %q isn't a time like 07:30", it.Label, v)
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
			return 0, fmt.Errorf("%s: %q isn't a time like 07:30", it.Label, v)
		}
		return 0, fmt.Errorf("%s: %q isn't a whole number", it.Label, v)
	}
	return n, nil
}

// Show returns a value the way the player shows it.
func (it Item) Show(value string) string {
	for _, c := range it.Choices {
		if c.Value == value {
			return c.Label
		}
	}
	if it.Time {
		if n, err := strconv.Atoi(value); err == nil {
			return fmt.Sprintf("%02d:%02d", n/60, n%60)
		}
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
		if i < 0 {
			i = 0
		}
		n := len(it.Choices)
		return it.Choices[((i+d)%n+n)%n].Value
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		n, _ = strconv.Atoi(it.Default)
	}
	n = min(max(n+d*it.Step, it.Min), it.Max)
	return strconv.Itoa(n)
}
