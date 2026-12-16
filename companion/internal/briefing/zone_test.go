// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fakeZones(t *testing.T, tz, linkTo, ctl string) {
	t.Helper()
	oldEnv, oldPath, oldCtl := zoneEnv, localtimePath, timedatectl
	t.Cleanup(func() { zoneEnv, localtimePath, timedatectl = oldEnv, oldPath, oldCtl })
	zoneEnv = func() string { return tz }
	timedatectl = func() string { return ctl }
	dir := t.TempDir()
	localtimePath = filepath.Join(dir, "localtime")
	if linkTo != "" {
		target := filepath.Join(dir, "var/db/timezone/zoneinfo", linkTo)
		os.MkdirAll(filepath.Dir(target), 0o755)
		os.WriteFile(target, []byte("TZif"), 0o644)
		if err := os.Symlink(target, localtimePath); err != nil {
			t.Fatal(err)
		}
	}
}

// The system's zone by name: $TZ, the /etc/localtime link (macOS's
// /var/db/timezone/zoneinfo/..., Linux's /usr/share/zoneinfo/...),
// timedatectl; never "Local".
func TestSystemZone(t *testing.T) {
	for _, c := range []struct{ tz, link, ctl, want string }{
		{"Europe/Paris", "Australia/Sydney", "Asia/Tokyo", "Europe/Paris"},
		{":Europe/Paris", "", "", "Europe/Paris"},
		{"", "Australia/Sydney", "Asia/Tokyo", "Australia/Sydney"},
		{"Not/AZone", "", "Asia/Tokyo", "Asia/Tokyo"},
		{"/usr/share/zoneinfo/Europe/Paris", "", "", ""}, // a file, not a name
		{"", "", "", ""},
		{"Local", "", "Local", ""},
	} {
		fakeZones(t, c.tz, c.link, c.ctl)
		if got := SystemZone(); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
	// no timezone in briefing.yaml: the system's, by name
	fakeZones(t, "", "Australia/Sydney", "")
	loc, err := (&Config{}).Location()
	if err != nil || loc.String() != "Australia/Sydney" {
		t.Fatal(loc, err)
	}
	f, _ := Gather(context.Background(), &Config{}, &Env{}, time.Now())
	if f.Location != "Australia/Sydney" {
		t.Fatal(f.Location)
	}
	// none found: time.Local
	fakeZones(t, "", "", "")
	if loc, _ := (&Config{}).Location(); loc != time.Local {
		t.Fatal(loc)
	}
}

// With no zone name, Open-Meteo is asked for the coordinates' zone
// ("auto"), not "Local" (an HTTP 400).
func TestWeatherWithoutAZoneName(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Get("timezone")
		if asked != "auto" && asked != "Australia/Sydney" {
			http.Error(w, `{"error":true,"reason":"Invalid timezone"}`, 400)
			return
		}
		day := r.URL.Query().Get("start_date")
		json.NewEncoder(w).Encode(map[string]any{"daily": map[string]any{"time": []string{day}, "temperature_2m_max": []float64{20}}})
	}))
	defer srv.Close()
	lat, lon := -32.9, 151.8
	sc := SectionConfig{ID: "w", Kind: KindWeather, Lat: &lat, Lon: &lon}
	env := &Env{HTTP: srv.Client(), URLs: BaseURLs{Forecast: srv.URL}}
	local := time.FixedZone("Local", 11*3600) // what time.Local says of itself
	if _, err := (Weather{}).Fetch(context.Background(), sc, env, time.Date(2026, 12, 18, 0, 0, 0, 0, local)); err != nil || asked != "auto" {
		t.Fatal(err, asked)
	}
	if _, err := (Weather{}).Fetch(context.Background(), sc, env, covers); err != nil || asked != "Australia/Sydney" {
		t.Fatal(err, asked)
	}
}
