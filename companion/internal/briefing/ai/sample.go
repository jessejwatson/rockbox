// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"time"

	"quaver/internal/briefing"
)

// SampleFacts are a made-up day for `quaver briefing writer setup`'s test
// generation and the docs' sample outputs: rain in the afternoon before an
// outdoor event, a commute, and two news stories to summarise. Its advice
// (briefing.Advise): the rain window, the ride in and home, and an
// umbrella for soccer.
func SampleFacts(now time.Time) (briefing.Facts, briefing.Profile) {
	loc := now.Location()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	f := briefing.Facts{
		Generated: now,
		Covers:    day,
		Location:  loc.String(),
		Place:     "Newcastle",
		Sections: []briefing.Section{
			{ID: "weather", Kind: briefing.KindWeather, Title: "Weather", Items: []briefing.Item{
				{Text: "Morning sun, afternoon showers. High 26, low 17. Rain chance up to 80% around 15:00.",
					Fields: map[string]string{"place": "Newcastle", "summary": "afternoon showers", "max_c": "26.3", "min_c": "17.1", "rain_max_pct": "80", "rain_mm": "6", "wind_max_kmh": "28", "uv_max": "9", "wettest_hour": "15:00", "sunrise": "05:41", "sunset": "19:58"}},
				{Text: "07:00: sunny, 19 degrees, rain 5%.", Time: at(7, 0), Fields: map[string]string{"hour": "07:00", "temp_c": "19", "rain_pct": "5", "summary": "sunny"}},
				{Text: "12:00: cloudy, 25 degrees, rain 30%.", Time: at(12, 0), Fields: map[string]string{"hour": "12:00", "temp_c": "25", "rain_pct": "30", "summary": "cloudy"}},
				{Text: "15:00: showers, 22 degrees, rain 80%.", Time: at(15, 0), Fields: map[string]string{"hour": "15:00", "temp_c": "22", "rain_pct": "80", "summary": "showers"}},
				{Text: "18:00: light rain, 20 degrees, rain 60%.", Time: at(18, 0), Fields: map[string]string{"hour": "18:00", "temp_c": "20", "rain_pct": "60", "summary": "light rain"}},
				{Text: "21:00: cloudy, 18 degrees, rain 20%.", Time: at(21, 0), Fields: map[string]string{"hour": "21:00", "temp_c": "18", "rain_pct": "20", "summary": "cloudy"}},
			}},
			{ID: "calendar", Kind: briefing.KindCalendar, Title: "Calendar", Items: []briefing.Item{
				{Text: "Staff meeting, 08:30 to 09:15, Library.", Time: at(8, 30), End: at(9, 15),
					Fields: map[string]string{"title": "Staff meeting", "start": "08:30", "end": "09:15", "location": "Library"}},
				{Text: "Soccer training, 16:00 to 17:30, No. 2 Sportsground.", Time: at(16, 0), End: at(17, 30),
					Fields: map[string]string{"title": "Soccer training", "start": "16:00", "end": "17:30", "location": "No. 2 Sportsground"}},
			}},
			{ID: "news", Kind: briefing.KindNews, Title: "News", Mode: briefing.ModeSummary, Items: []briefing.Item{
				{Text: "Light rail extension to Newcastle Beach approved", URL: "https://example.com/light-rail",
					Fields: map[string]string{"title": "Light rail extension to Newcastle Beach approved", "source": "Newcastle Herald"},
					Detail: "The state government has approved a 2.1 kilometre extension of the Newcastle light rail to Newcastle Beach. Construction is due to start in March and take about 18 months. The project will cost $310 million and add three stops. Transport Minister Jo Haylen said the line would carry about 4,000 extra passengers a day."},
				{Text: "Heatwave warning for the Hunter on the weekend", URL: "https://example.com/heatwave",
					Fields: map[string]string{"title": "Heatwave warning for the Hunter on the weekend", "source": "ABC News"},
					Detail: "The Bureau of Meteorology has issued a heatwave warning for the Hunter for Saturday and Sunday, with temperatures expected to reach 39 degrees inland. Residents are urged to drink water and check on elderly neighbours. A total fire ban is likely."},
			}},
		},
	}
	p := briefing.Profile{
		Name:        "Sam",
		About:       "I teach maths at a high school. I coach my son's under-10 soccer team. I don't care about sport results or celebrity news.",
		Commute:     "bike",
		CommuteTime: "07:45",
		WorkHours:   "08:15-15:30",
		Clothing:    "suggest a jacket if it's under 15 or raining",
	}
	return f, p
}
