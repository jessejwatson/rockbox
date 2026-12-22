// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Weather is the weather source: Open-Meteo (no key), for a place by name
// (its geocoding) or by Lat and Lon. One item for the day, then one for
// each of the key hours (WeatherHours).
//
// Fields, the day's item: date (2006-01-02), place, summary ("light rain"),
// max_c, min_c, rain_max_pct, rain_mm, wind_max_kmh, uv_max, sunrise,
// sunset (HH:MM), wettest_hour (HH:MM, when rain_max_pct is reached).
// Each hour's: hour (HH:MM), temp_c, rain_pct, wind_kmh, uv, summary.
// Section.Hours has all 24 hours, the same way, for advice.
type Weather struct{}

// WeatherHours are the hours the weather section lists.
var WeatherHours = []int{6, 9, 12, 15, 18, 21}

// The Open-Meteo services.
const (
	GeocodingURL = "https://geocoding-api.open-meteo.com"
	ForecastURL  = "https://api.open-meteo.com"
)

func (Weather) Fetch(ctx context.Context, sc SectionConfig, env *Env, covers time.Time) (Section, error) {
	sec := Section{ID: sc.ID, Kind: sc.Kind, Title: sc.TitleOr(), Instruction: sc.Instruction}
	lat, lon, place := 0.0, 0.0, sc.Place
	switch {
	case sc.Lat != nil && sc.Lon != nil:
		lat, lon = *sc.Lat, *sc.Lon
	case sc.Place != "":
		g, err := geocode(ctx, env, sc.Place)
		if err != nil {
			return sec, err
		}
		lat, lon, place = g.Latitude, g.Longitude, g.Name
	default:
		return sec, errors.New("no place: set one (quaver briefing set " + sc.ID + " place \"Newcastle\")")
	}
	day := covers.Format("2006-01-02")
	q := url.Values{
		"latitude":        {strconv.FormatFloat(lat, 'f', 4, 64)},
		"longitude":       {strconv.FormatFloat(lon, 'f', 4, 64)},
		"hourly":          {"temperature_2m,precipitation_probability,wind_speed_10m,uv_index,weather_code"},
		"daily":           {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,precipitation_sum,wind_speed_10m_max,uv_index_max,sunrise,sunset"},
		"timezone":        {zoneParam(covers.Location())},
		"start_date":      {day},
		"end_date":        {day},
		"wind_speed_unit": {"kmh"},
	}
	var fc forecast
	if err := getJSON(ctx, env, or(env.URLs.Forecast, ForecastURL)+"/v1/forecast?"+q.Encode(), &fc); err != nil {
		return sec, fmt.Errorf("forecast: %w", err)
	}
	if len(fc.Daily.Time) == 0 {
		return sec, errors.New("forecast: no day in the answer")
	}
	d := fc.Daily
	f := map[string]string{"date": day, "place": place, "summary": WeatherWords(at(d.WeatherCode, 0)),
		"max_c": num(at(d.TempMax, 0)), "min_c": num(at(d.TempMin, 0)), "rain_max_pct": num(at(d.RainMax, 0)),
		"rain_mm": oneDec(at(d.RainSum, 0)), "wind_max_kmh": num(at(d.WindMax, 0)), "uv_max": num(at(d.UVMax, 0)),
		"sunrise": hhmm(at(d.Sunrise, 0)), "sunset": hhmm(at(d.Sunset, 0))}
	// the hours
	byHour := map[int]int{}
	wettest, wet := -1, -1.0
	for i, ts := range fc.Hourly.Time {
		t, err := time.ParseInLocation("2006-01-02T15:04", ts, covers.Location())
		if err != nil || t.Format("2006-01-02") != day {
			continue
		}
		byHour[t.Hour()] = i
		if r := at(fc.Hourly.Rain, i); r > wet {
			wettest, wet = i, r
		}
	}
	if wettest >= 0 && wet > 0 {
		f["wettest_hour"] = hhmm(fc.Hourly.Time[wettest])
	}
	text := fmt.Sprintf("%s, %s to %s degrees.", capital(f["summary"]), f["min_c"], f["max_c"])
	if place != "" {
		text = "In " + place + ": " + f["summary"] + ", " + f["min_c"] + " to " + f["max_c"] + " degrees."
	}
	if r := at(d.RainMax, 0); r > 0 {
		text += fmt.Sprintf(" Chance of rain up to %s%%", f["rain_max_pct"])
		if f["wettest_hour"] != "" {
			text += " around " + spokenTime(fc.Hourly.Time[wettest])
		}
		text += "."
	} else {
		text += " No rain expected."
	}
	text += fmt.Sprintf(" Wind up to %s km/h. UV index up to %s.", f["wind_max_kmh"], f["uv_max"])
	start := covers
	sec.Items = append(sec.Items, Item{Text: text, Time: start, End: start.AddDate(0, 0, 1), Fields: f})
	hourItem := func(h, i int) Item {
		hf := map[string]string{"hour": fmt.Sprintf("%02d:00", h), "temp_c": num(at(fc.Hourly.Temp, i)),
			"rain_pct": num(at(fc.Hourly.Rain, i)), "wind_kmh": num(at(fc.Hourly.Wind, i)), "uv": num(at(fc.Hourly.UV, i)),
			"summary": WeatherWords(at(fc.Hourly.Code, i))}
		t := time.Date(covers.Year(), covers.Month(), covers.Day(), h, 0, 0, 0, covers.Location())
		return Item{Time: t, Fields: hf,
			Text: fmt.Sprintf("%s: %s degrees, %s, %s%% chance of rain.", spokenTime(t.Format("2006-01-02T15:04")), hf["temp_c"], hf["summary"], hf["rain_pct"])}
	}
	for _, h := range WeatherHours {
		if i, ok := byHour[h]; ok {
			sec.Items = append(sec.Items, hourItem(h, i))
		}
	}
	for h := 0; h < 24; h++ {
		if i, ok := byHour[h]; ok {
			sec.Hours = append(sec.Hours, hourItem(h, i))
		}
	}
	return sec, nil
}

type geoResult struct {
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Country   string  `json:"country"`
	Admin1    string  `json:"admin1"`
}

// geocode finds a place: "Newcastle", or "Newcastle, Australia" (the part
// after the comma picks among the results by country or state).
func geocode(ctx context.Context, env *Env, place string) (geoResult, error) {
	name, where, _ := strings.Cut(place, ",")
	q := url.Values{"name": {strings.TrimSpace(name)}, "count": {"10"}, "language": {"en"}, "format": {"json"}}
	var r struct {
		Results []geoResult `json:"results"`
	}
	if err := getJSON(ctx, env, or(env.URLs.Geocoding, GeocodingURL)+"/v1/search?"+q.Encode(), &r); err != nil {
		return geoResult{}, fmt.Errorf("finding %s: %w", place, err)
	}
	where = strings.ToLower(strings.TrimSpace(where))
	for _, g := range r.Results {
		if where == "" || strings.Contains(strings.ToLower(g.Country), where) || strings.Contains(strings.ToLower(g.Admin1), where) {
			return g, nil
		}
	}
	return geoResult{}, fmt.Errorf("no place called %q (try \"Name, Country\", or set lat and lon)", place)
}

type forecast struct {
	Hourly struct {
		Time []string  `json:"time"`
		Temp []float64 `json:"temperature_2m"`
		Rain []float64 `json:"precipitation_probability"`
		Wind []float64 `json:"wind_speed_10m"`
		UV   []float64 `json:"uv_index"`
		Code []float64 `json:"weather_code"`
	} `json:"hourly"`
	Daily struct {
		Time        []string  `json:"time"`
		WeatherCode []float64 `json:"weather_code"`
		TempMax     []float64 `json:"temperature_2m_max"`
		TempMin     []float64 `json:"temperature_2m_min"`
		RainMax     []float64 `json:"precipitation_probability_max"`
		RainSum     []float64 `json:"precipitation_sum"`
		WindMax     []float64 `json:"wind_speed_10m_max"`
		UVMax       []float64 `json:"uv_index_max"`
		Sunrise     []string  `json:"sunrise"`
		Sunset      []string  `json:"sunset"`
	} `json:"daily"`
}

func at[T any](s []T, i int) T {
	var z T
	if i < 0 || i >= len(s) {
		return z
	}
	return s[i]
}

func num(f float64) string    { return strconv.Itoa(int(math.Round(f))) }
func oneDec(f float64) string { return strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64) }

// hhmm is "15:04" from Open-Meteo's "2006-01-02T15:04".
func hhmm(ts string) string {
	if _, t, ok := strings.Cut(ts, "T"); ok {
		return t
	}
	return ts
}

// spokenTime is "3pm", "9:30am", "midday", from "2006-01-02T15:04".
func spokenTime(ts string) string {
	t, err := time.Parse("2006-01-02T15:04", ts)
	if err != nil {
		return hhmm(ts)
	}
	return Spoken(t)
}

// Spoken is a time as it's said: "9am", "9:30am", "midday", "midnight".
func Spoken(t time.Time) string {
	switch {
	case t.Hour() == 12 && t.Minute() == 0:
		return "midday"
	case t.Hour() == 0 && t.Minute() == 0:
		return "midnight"
	case t.Minute() == 0:
		return strings.ToLower(t.Format("3pm"))
	}
	return strings.ToLower(t.Format("3:04pm"))
}

// WeatherWords is a WMO weather code in words.
func WeatherWords(code float64) string {
	switch c := int(code); {
	case c == 0:
		return "clear"
	case c == 1:
		return "mostly clear"
	case c == 2:
		return "partly cloudy"
	case c == 3:
		return "overcast"
	case c == 45 || c == 48:
		return "foggy"
	case c >= 51 && c <= 57:
		return "drizzle"
	case c == 61 || c == 80:
		return "light rain"
	case c == 63 || c == 81:
		return "rain"
	case c == 65 || c == 82:
		return "heavy rain"
	case c == 66 || c == 67:
		return "freezing rain"
	case c >= 71 && c <= 77, c == 85, c == 86:
		return "snow"
	case c >= 95:
		return "thunderstorms"
	}
	return "mixed"
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func or(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// UserAgent is what the briefing's requests say they are.
var UserAgent = "Quaver-companion (briefing)"

// get fetches a URL's body (at most limit bytes).
func get(ctx context.Context, env *Env, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	c := env.HTTP
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(b))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return b, nil
}

func getJSON(ctx context.Context, env *Env, u string, v any) error {
	b, err := get(ctx, env, u, 4<<20)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
