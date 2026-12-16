// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The system's time zone, found the ways the OS says it (tests replace
// them).
var (
	zoneEnv       = func() string { return os.Getenv("TZ") }
	localtimePath = "/etc/localtime"
	timedatectl   = func() string {
		out, err := exec.Command("timedatectl", "show", "--property=Timezone", "--value").Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
)

// SystemZone is this computer's time zone by its IANA name
// ("Australia/Sydney"): $TZ, else where /etc/localtime links to (macOS,
// most Linux), else timedatectl's. "" when none is found; time.Local is
// still right, but has no name to give a service.
func SystemZone() string {
	ok := func(name string) bool {
		if name == "" || name == "Local" {
			return false
		}
		_, err := time.LoadLocation(name)
		return err == nil
	}
	if tz := strings.TrimPrefix(zoneEnv(), ":"); ok(tz) && !filepath.IsAbs(tz) {
		return tz
	}
	if target, err := filepath.EvalSymlinks(localtimePath); err == nil {
		if _, name, found := strings.Cut(filepath.ToSlash(target), "zoneinfo/"); found && ok(name) {
			return name
		}
	}
	if tz := timedatectl(); ok(tz) {
		return tz
	}
	return ""
}

// zoneParam is a day's zone for Open-Meteo: its IANA name, or "auto" (the
// zone at the forecast's coordinates) when it has none.
func zoneParam(loc *time.Location) string {
	if n := loc.String(); n != "" && n != "Local" {
		return n
	}
	return "auto"
}
