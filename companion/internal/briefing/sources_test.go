// SPDX-License-Identifier: GPL-2.0-or-later
package briefing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	gosync "sync"
	"testing"
	"time"
)

var syd, _ = time.LoadLocation("Australia/Sydney")

// fakeWorld is Open-Meteo, a calendar, feeds and article pages.
type fakeWorld struct {
	*httptest.Server
	ics   map[string]string // path → ICS
	feeds map[string]string // path → RSS/Atom
	pages map[string]string // path → HTML
	mu    gosync.Mutex
	asked []string
}

func newWorld(t *testing.T) *fakeWorld {
	w := &fakeWorld{ics: map[string]string{}, feeds: map[string]string{}, pages: map[string]string{}}
	w.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		w.asked = append(w.asked, r.URL.Path+"?"+r.URL.RawQuery)
		ics, feed, page := w.ics[r.URL.Path], w.feeds[r.URL.Path], w.pages[r.URL.Path]
		w.mu.Unlock()
		p := r.URL.Path
		switch {
		case p == "/v1/search":
			name := r.URL.Query().Get("name")
			if name == "Nowhere" {
				rw.Write([]byte(`{}`))
				return
			}
			fmt.Fprintf(rw, `{"results":[{"name":"%s","latitude":-32.93,"longitude":151.78,"country":"Australia","admin1":"New South Wales"},
				{"name":"%s","latitude":54.97,"longitude":-1.61,"country":"United Kingdom","admin1":"England"}]}`, name, name)
		case p == "/v1/forecast":
			q := r.URL.Query()
			day := q.Get("start_date")
			if q.Get("latitude") == "" || q.Get("timezone") != "Australia/Sydney" || day != q.Get("end_date") {
				http.Error(rw, "bad query", 400)
				return
			}
			var times []string
			var temp, rain, wind, uv, code []float64
			for h := 0; h < 24; h++ {
				times = append(times, fmt.Sprintf("%sT%02d:00", day, h))
				temp = append(temp, 15+float64(h)/2)
				rp := 5.0
				if h >= 14 && h <= 17 {
					rp = 70
				}
				rain = append(rain, rp)
				wind = append(wind, 10+float64(h%5))
				uv = append(uv, float64(max(0, 9-absInt(h-13))))
				code = append(code, 2)
			}
			fc := map[string]any{
				"hourly": map[string]any{"time": times, "temperature_2m": temp, "precipitation_probability": rain,
					"wind_speed_10m": wind, "uv_index": uv, "weather_code": code},
				"daily": map[string]any{"time": []string{day}, "weather_code": []float64{61}, "temperature_2m_max": []float64{26.4},
					"temperature_2m_min": []float64{15.2}, "precipitation_probability_max": []float64{70}, "precipitation_sum": []float64{3.25},
					"wind_speed_10m_max": []float64{24.6}, "uv_index_max": []float64{9.1},
					"sunrise": []string{day + "T05:41"}, "sunset": []string{day + "T20:05"}},
			}
			json.NewEncoder(rw).Encode(fc)
		case ics != "":
			rw.Write([]byte(ics))
		case feed != "":
			rw.Write([]byte(feed))
		case page != "":
			rw.Write([]byte(page))
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(w.Close)
	return w
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (w *fakeWorld) env() *Env {
	return &Env{HTTP: w.Client(), Loc: syd, URLs: BaseURLs{Geocoding: w.URL, Forecast: w.URL}}
}

var covers = time.Date(2026, 12, 18, 0, 0, 0, 0, syd)

func TestWeather(t *testing.T) {
	w := newWorld(t)
	sec, err := Weather{}.Fetch(context.Background(), SectionConfig{ID: "weather", Kind: KindWeather, Place: "Newcastle, Australia"}, w.env(), covers)
	if err != nil {
		t.Fatal(err)
	}
	day := sec.Items[0]
	want := map[string]string{"date": "2026-12-18", "place": "Newcastle", "summary": "light rain", "max_c": "26", "min_c": "15",
		"rain_max_pct": "70", "rain_mm": "3.3", "wind_max_kmh": "25", "uv_max": "9", "sunrise": "05:41", "sunset": "20:05", "wettest_hour": "14:00"}
	for k, v := range want {
		if day.Fields[k] != v {
			t.Errorf("%s: %q, want %q", k, day.Fields[k], v)
		}
	}
	if day.Text != "In Newcastle: light rain, 15 to 26 degrees. Chance of rain up to 70% around 2pm. Wind up to 25 km/h. UV index up to 9." {
		t.Error(day.Text)
	}
	if len(sec.Items) != 1+len(WeatherHours) || sec.Items[3].Fields["hour"] != "12:00" || sec.Items[3].Fields["temp_c"] != "21" ||
		sec.Items[4].Fields["rain_pct"] != "70" || !sec.Items[3].Time.Equal(time.Date(2026, 12, 18, 12, 0, 0, 0, syd)) {
		t.Fatalf("%+v", sec.Items)
	}
	if sec.Items[3].Text != "midday: 21 degrees, partly cloudy, 5% chance of rain." {
		t.Error(sec.Items[3].Text)
	}
	// all 24 hours, for advice (BSA-T01): 14:00 is the first wet one
	if len(sec.Hours) != 24 || sec.Hours[14].Fields["hour"] != "14:00" || sec.Hours[14].Fields["rain_pct"] != "70" ||
		sec.Hours[13].Fields["rain_pct"] != "5" || !sec.Hours[14].Time.Equal(time.Date(2026, 12, 18, 14, 0, 0, 0, syd)) {
		t.Fatalf("%d hours: %+v", len(sec.Hours), sec.Hours)
	}
	// "Name, Country" picks the place; the forecast asked for its spot and the day
	if !strings.Contains(strings.Join(w.asked, " "), "latitude=-32.9300") || !strings.Contains(strings.Join(w.asked, " "), "start_date=2026-12-18") {
		t.Fatal(w.asked)
	}
	// lat and lon: no geocoding
	w.asked = nil
	lat, lon := 51.5, -0.12
	if _, err := (Weather{}).Fetch(context.Background(), SectionConfig{ID: "w", Kind: KindWeather, Lat: &lat, Lon: &lon}, w.env(), covers); err != nil ||
		len(w.asked) != 1 || !strings.HasPrefix(w.asked[0], "/v1/forecast") {
		t.Fatal(err, w.asked)
	}
	// no such place, no place: errors (the section is left out)
	if _, err := (Weather{}).Fetch(context.Background(), SectionConfig{ID: "w", Kind: KindWeather, Place: "Nowhere"}, w.env(), covers); err == nil {
		t.Fatal("no error")
	}
	if _, err := (Weather{}).Fetch(context.Background(), SectionConfig{ID: "w", Kind: KindWeather}, w.env(), covers); err == nil {
		t.Fatal("no error")
	}
}

// A failing source is a warning: the briefing goes on without it.
func TestGatherFailsSoftly(t *testing.T) {
	w := newWorld(t)
	w.feeds["/news.xml"] = rssFeed
	cfg := &Config{Timezone: "Australia/Sydney", Sections: []SectionConfig{
		{ID: "weather", Kind: KindWeather, Enabled: true, Place: "Nowhere"},
		{ID: "news", Kind: KindNews, Enabled: true, URL: w.URL + "/news.xml"},
		{ID: "cal", Kind: KindCalendar, Enabled: true, Calendars: []string{w.URL + "/missing.ics"}},
		{ID: "off", Kind: KindNews, Enabled: false, URL: w.URL + "/news.xml"},
	}}
	now := time.Date(2026, 12, 17, 19, 0, 0, 0, syd) // after 18:00: tomorrow
	f, err := Gather(context.Background(), cfg, w.env(), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Sections) != 1 || f.Sections[0].ID != "news" || len(f.Warnings) != 2 || !f.Covers.Equal(covers) {
		t.Fatalf("%+v", f)
	}
	if len(f.Failed) != 2 || !strings.HasPrefix(f.Failed["weather"], "no place called") || f.Failed["news"] != "" {
		t.Fatal(f.Failed)
	}
	if !strings.Contains(f.Warnings[0], "Weather (weather): no place called") || !strings.Contains(f.Warnings[1], "HTTP 404") {
		t.Fatal(f.Warnings)
	}
	// before 18:00: today
	f, _ = Gather(context.Background(), cfg, w.env(), now.Add(-2*time.Hour))
	if f.Covers.Format("2006-01-02") != "2026-12-17" {
		t.Fatal(f.Covers)
	}
}

// panics stay in their section
type panicky struct{}

func (panicky) Fetch(context.Context, SectionConfig, *Env, time.Time) (Section, error) { panic("oops") }

func TestGatherSurvivesAPanic(t *testing.T) {
	old := Sources[KindNewOnCard]
	Sources[KindNewOnCard] = panicky{}
	defer func() { Sources[KindNewOnCard] = old }()
	cfg := &Config{Sections: []SectionConfig{{ID: "n", Kind: KindNewOnCard, Enabled: true}}}
	f, err := Gather(context.Background(), cfg, &Env{}, time.Now())
	if err != nil || len(f.Sections) != 0 || len(f.Warnings) != 1 || !strings.Contains(f.Warnings[0], "oops") {
		t.Fatal(f, err)
	}
}
