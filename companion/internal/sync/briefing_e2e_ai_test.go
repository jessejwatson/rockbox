// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	_ "quaver/internal/briefing/ai" // the AI writer (briefing.NewAIWriter)
)

// The AI writer, with a fake Ollama: its script is what's spoken, and with
// Ollama gone the next day the template's is.
func TestBriefingEndToEndAI(t *testing.T) {
	e := newE2E(t)
	asked := 0
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		asked++
		// the facts and About me are in what it's asked
		if prompt := req.Messages[len(req.Messages)-1].Content; !strings.Contains(prompt, "Dentist") || !strings.Contains(prompt, "under-12s") {
			http.Error(w, "the facts aren't in the prompt", 400)
			return
		}
		script := map[string]any{"sections": []map[string]string{
			{"id": briefing.IntroID, "text": "Good morning, Sam."},
			{"id": "weather", "text": "Expect light rain in Newcastle this afternoon."},
			{"id": "calendar", "text": "The dentist is at 9:30."},
			{"id": "news#1", "text": "Libraries open later."},
			{"id": "news#0", "text": "The bridge has reopened after repairs."},
			{"id": "news", "text": "In the news."},
			{"id": "instapaper", "text": "You saved a piece on sourdough."},
			{"id": "home", "text": "Your backup finished."},
			{"id": "printer", "text": "The printer is low on toner."},
			{"id": "new-on-card", "text": "New on the card: First, by Alpha."},
			{"id": briefing.OutroID, "text": "Have a good Thursday."},
		}}
		b, _ := json.Marshal(script)
		json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": string(b)}, "eval_count": 120})
	}))
	defer ollama.Close()
	for i := range e.cfg.Sections {
		if e.cfg.Sections[i].Kind == briefing.KindInstapaper {
			e.cfg.Sections[i].Mode = briefing.ModeHeadlines // no article summaries asked for
		}
	}
	e.cfg.Writer = briefing.WriterConfig{Kind: "ai", Settings: briefing.Settings{"provider": "local", "url": ollama.URL, "model": "fake:3b"}}

	e.sync(time.Date(2026, 12, 17, 6, 30, 0, 0, e2eZone))
	said := strings.Join(e.engine.Said, "\n")
	if asked == 0 || !e.logged("briefing: written", `writer="ai:`) || !strings.Contains(said, "Your backup finished.") {
		t.Fatalf("asked %d, said\n%s\n%s", asked, said, e.logs)
	}
	st := e.state().Briefing
	chs := e.chapters(st.Chapters)
	if len(chs) != len(e.engine.Said) {
		t.Errorf("%d chapters for %d parts", len(chs), len(e.engine.Said))
	}
	// BSA-T03: a chapter a story, the lead-in said with the first; the
	// sidecar points at them
	var stories []BriefingStory
	if err := json.Unmarshal([]byte(e.read(StoriesPath(st.Path))), &stories); err != nil || len(stories) != 2 {
		t.Fatalf("stories %v %+v", err, stories)
	}
	for i, want := range []string{"In the news. The bridge has reopened after repairs.", "Libraries open later."} {
		c := stories[i].Chapter
		if c >= len(chs) || chs[c].title != stories[i].Title || e.engine.Said[c] != want {
			t.Errorf("story %d %+v: chapter %+v said %q", i, stories[i], chs[min(c, len(chs)-1)], e.engine.Said[min(c, len(chs)-1)])
		}
	}
	if e.logged("asking again") {
		t.Errorf("the AI's stories weren't taken:\n%s", e.logs)
	}

	// Ollama gone: the template's script, and the briefing made
	ollama.Close()
	e.sync(time.Date(2026, 12, 18, 6, 30, 0, 0, e2eZone))
	if st := e.state().Briefing; st == nil || st.Covers != "2026-12-18" || !e.logged("briefing: written", "writer=\"template (the AI writer failed") {
		t.Fatalf("%+v\n%s", st, e.logs)
	}
}
