// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"quaver/internal/briefing"
)

// schemaFacts are testFacts with a relevant_only news section after the
// news, and an empty section.
func schemaFacts() briefing.Facts {
	f, _ := testFacts()
	f.Sections = append(f.Sections,
		briefing.Section{ID: "news-2", Kind: briefing.KindNews, Title: "Local", RelevantOnly: true,
			Items: []briefing.Item{{Text: "Pool opens"}}},
		briefing.Section{ID: "new-on-card", Kind: briefing.KindNewOnCard, Title: "New on your player"})
	return f
}

// keyOrder is the keys of a JSON object, in the order written.
func keyOrder(t *testing.T, raw []byte) []string {
	t.Helper()
	d := json.NewDecoder(strings.NewReader(string(raw)))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("not an object: %s", raw)
	}
	var keys []string
	for d.More() {
		k, _ := d.Token()
		keys = append(keys, k.(string))
		var skip json.RawMessage
		d.Decode(&skip)
	}
	return keys
}

// BSA-T15: the schema is built from the facts: each id a key, in the
// order said, with what missing() wants required, and nothing else
// allowed.
func TestReplySchemaObject(t *testing.T) {
	f := schemaFacts()
	s := replySchema(f)
	b, err := json.Marshal(s["properties"])
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"intro", "weather", "calendar", "news", "news#0", "news#1", "news-2", "news-2#0", "new-on-card", "outro"}
	if got := keyOrder(t, b); !reflect.DeepEqual(got, want) {
		t.Errorf("keys %q\nwant %q", got, want)
	}
	// the lead-ins, the relevant_only story and the empty section are optional
	if got := s["required"]; !reflect.DeepEqual(got, []any{"intro", "weather", "calendar", "news#0", "news#1", "outro"}) {
		t.Errorf("required %v", got)
	}
	if s["additionalProperties"] != false || s["type"] != "object" {
		t.Errorf("schema %v", s)
	}
	// it's valid JSON a server can read back
	var back map[string]any
	all, _ := json.Marshal(s)
	if err := json.Unmarshal(all, &back); err != nil || back["properties"].(map[string]any)["news#1"].(map[string]any)["type"] != "string" {
		t.Errorf("%s: %v", all, err)
	}
	// every required id is one missing() would ask for. (With none
	// written, missing() also wants one of a relevant_only section's
	// stories: "at least one of" isn't something a schema says, so those
	// stay optional and the check asks.)
	var none []briefing.ScriptSection
	var asked []any
	for _, p := range missing(f, none) {
		if p.Section != "news-2#0" {
			asked = append(asked, p.Section)
		}
	}
	asked = append([]any{"intro"}, append(asked, "outro")...)
	if !reflect.DeepEqual(asked, s["required"]) {
		t.Errorf("missing() asks for %v, the schema requires %v", asked, s["required"])
	}
}

// The object and the old array read back the same; the object's unknown ids, empty and
// non-string values and an over-long lead-in are left out.
func TestParseReplyShapes(t *testing.T) {
	f, _ := testFacts()
	obj := `{"intro":"Morning.","weather":"Sunny.","news":"Two stories.","news#0":"Rates held.","news#1":" Pool. ","bogus":"x","calendar":"","outro":7}`
	arr := script("intro", "Morning.", "weather", "Sunny.", "news", "Two stories.", "news#0", "Rates held.", "news#1", " Pool. ", "bogus", "x")
	var got [2][]briefing.ScriptSection
	for i, text := range []string{obj, "```json\n" + arr + "\n```"} {
		secs, err := parseReply(text, f)
		if err != nil {
			t.Fatal(err)
		}
		got[i] = secs
	}
	if !reflect.DeepEqual(got[0], got[1]) {
		t.Errorf("object %+v\narray %+v", got[0], got[1])
	}
	var ids []string
	for _, s := range got[0] {
		ids = append(ids, s.ID+"="+s.Text)
	}
	if want := "intro=Morning. weather=Sunny. news=Two stories. news#0=Rates held. news#1=Pool."; strings.Join(ids, " ") != want {
		t.Errorf("got %s", strings.Join(ids, " "))
	}

	// the whole section in its lead-in isn't kept: its stories are missing
	long := strings.Repeat("word ", maxLeadIn+1)
	secs, _ := parseReply(`{"weather":"Sunny.","news":"`+long+`"}`, f)
	if _, ok := find(briefing.Script{Sections: secs}, "news"); ok || len(missing(f, secs)) != 3 {
		t.Errorf("%+v; missing %v", secs, missing(f, secs))
	}
	if _, err := parseReply(`["intro"]`, f); err == nil {
		t.Error("an array reply parsed")
	}
}

// The prompt lists the same ids in the same order, marking the optional
// ones: all an OpenAI-compatible server gets.
func TestPromptListsIDs(t *testing.T) {
	f := schemaFacts()
	_, p := testFacts()
	u := userPrompt(f, p, nil, f.Generated, 300, nil)
	want := `"intro", "weather", "calendar", "news" (optional lead-in, a few words), "news#0", "news#1", "news-2" (optional lead-in, a few words), "news-2#0" (optional), "new-on-card" (optional), "outro"`
	if !strings.Contains(u, want) || !strings.Contains(u, "one object whose keys are these ids") {
		t.Errorf("prompt ends:\n%s", u[strings.LastIndex(u, "}")+1:])
	}
	if strings.Contains(systemPrompt, `{"sections"`) {
		t.Error("the system prompt still gives the fixed shape")
	}
}

// The writer sends the facts' schema; Ollama and Anthropic get it with its
// keys in order, the OpenAI-compatible server json_object mode.
func TestProvidersGetTheSchema(t *testing.T) {
	f, p := testFacts()
	req := Request{System: systemPrompt, User: userPrompt(f, p, nil, f.Generated, 300, nil), Schema: replySchema(f), MaxTokens: 900}
	want := []string{"intro", "weather", "calendar", "news", "news#0", "news#1", "outro"}
	capture := func(path, reply string) (*httptest.Server, *[]byte) {
		var raw []byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, path) {
				http.NotFound(w, r)
				return
			}
			raw, _ = io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, reply)
		}))
		t.Cleanup(srv.Close)
		return srv, &raw
	}
	props := func(raw []byte, path ...string) []string {
		var v any = json.RawMessage(raw)
		for _, k := range path {
			var m map[string]json.RawMessage
			if err := json.Unmarshal(v.(json.RawMessage), &m); err != nil || m[k] == nil {
				t.Fatalf("no %s in %s", k, raw)
			}
			v = m[k]
		}
		return keyOrder(t, v.(json.RawMessage))
	}

	srv, raw := capture("/api/chat", `{"message":{"role":"assistant","content":"{}"},"eval_count":1}`)
	if _, err := (&Ollama{URL: srv.URL}).Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if got := props(*raw, "format", "properties"); !reflect.DeepEqual(got, want) {
		t.Errorf("ollama: %q", got)
	}

	srv, raw = capture("/v1/messages", `{"id":"m","type":"message","role":"assistant","model":"x","content":[{"type":"text","text":"{}"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	if _, err := (&Anthropic{Key: "k", BaseURL: srv.URL}).Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if got := props(*raw, "output_config", "format", "schema", "properties"); !reflect.DeepEqual(got, want) {
		t.Errorf("anthropic: %q", got)
	}

	srv, raw = capture("/chat/completions", `{"choices":[{"message":{"role":"assistant","content":"{}"},"finish_reason":"stop"}],"usage":{"completion_tokens":1}}`)
	if _, err := (&OpenAICompatible{BaseURL: srv.URL + "/v1", Model: "m"}).Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(*raw), `"response_format":{"type":"json_object"}`) || !strings.Contains(string(*raw), `\"news#1\"`) {
		t.Errorf("openai-compatible: %s", *raw)
	}
}

// A writer whose model answers in the object shape: every story its own,
// none from the template.
func TestWriteObjectShape(t *testing.T) {
	f, p := testFacts()
	reply, _ := json.Marshal(map[string]string{"intro": "Good morning.", "weather": goodWeather, "calendar": goodCalendar,
		"news#0": "The Reserve Bank left the cash rate at 3.85 per cent on Tuesday.", "news#1": goodM1, "outro": "That's all."})
	fp := &fakeProvider{replies: []string{string(reply)}}
	s, err := newTestWriter(fp, Settings{MaxArticles: 0}).Write(context.Background(), f, p, briefing.Options{Now: f.Generated})
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.main()) != 1 {
		t.Fatalf("asked %d times:\n%s", len(fp.main()), fp.main()[len(fp.main())-1].User)
	}
	for _, id := range []string{"news#0", "news#1"} {
		if sec, ok := find(s, id); !ok || sec.Text == "" {
			t.Errorf("no %s: %+v", id, s.Sections)
		}
	}
}

// The fallback's log names the sections and stories the template said, by
// id (TestRealOllama counts them).
func TestFallbackLogsIDs(t *testing.T) {
	f, p := testFacts()
	reply := script("weather", goodWeather, "calendar", goodCalendar, "news#0", "The Reserve Bank held rates.")
	fp := &fakeProvider{replies: []string{reply, reply}}
	w := newTestWriter(fp, Settings{MaxArticles: 0})
	var logs bytes.Buffer
	w.Log = slog.New(slog.NewJSONHandler(&logs, nil))
	if _, err := w.Write(context.Background(), f, p, briefing.Options{Now: f.Generated}); err != nil {
		t.Fatal(err)
	}
	for l := range strings.Lines(logs.String()) {
		var e struct {
			Msg      string   `json:"msg"`
			Sections []string `json:"sections"`
		}
		json.Unmarshal([]byte(l), &e)
		if strings.Contains(e.Msg, "using the template for sections") {
			if !reflect.DeepEqual(e.Sections, []string{"news#1"}) {
				t.Errorf("sections %q", e.Sections)
			}
			return
		}
	}
	t.Errorf("no fallback logged:\n%s", logs.String())
}
