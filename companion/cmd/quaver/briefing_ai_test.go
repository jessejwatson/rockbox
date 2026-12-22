// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"quaver/internal/briefing"
	"quaver/internal/briefing/ai"
	"quaver/internal/keychain"
)

// fakeBriefing swaps the config and keychain for in-memory ones.
func fakeBriefing(t *testing.T) (*briefing.Config, *keychain.Memory) {
	t.Helper()
	cfg := briefing.DefaultConfig()
	keys := &keychain.Memory{}
	oldLoad, oldSave, oldKeys, oldOllama := briefingLoad, briefingSave, briefingKeys, newOllama
	briefingLoad = func() (*briefing.Config, error) { return cfg, nil }
	briefingSave = func(c *briefing.Config) error { cfg = c; return nil }
	briefingKeys = keys
	t.Cleanup(func() {
		briefingLoad, briefingSave, briefingKeys, newOllama = oldLoad, oldSave, oldKeys, oldOllama
		stdin = os.Stdin
	})
	return cfg, keys
}

func settingsOf(t *testing.T, c *briefing.Config) ai.Settings {
	t.Helper()
	s, err := ai.Load(c.Writer)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBriefingWriterLocalAndTemplate(t *testing.T) {
	cfg, _ := fakeBriefing(t)
	var out strings.Builder
	if err := briefingWriterCmd(&out, []string{"local", "--model", "llama3.2:3b"}); err != nil {
		t.Fatal(err)
	}
	if s := settingsOf(t, cfg); cfg.Writer.Kind != "ai" || s.Provider != ai.ProviderLocal || s.Model != "llama3.2:3b" {
		t.Errorf("writer %+v", cfg.Writer)
	}
	if !strings.Contains(out.String(), "Nothing is sent anywhere") {
		t.Errorf("output %q", out.String())
	}
	out.Reset()
	briefingWriterCmd(&out, nil)
	if !strings.Contains(out.String(), "llama3.2:3b with Ollama") {
		t.Errorf("show %q", out.String())
	}
	if err := briefingWriterCmd(&out, []string{"template"}); err != nil || cfg.Writer.Kind != "template" {
		t.Errorf("template: %v %+v", err, cfg.Writer)
	}
}

func TestBriefingWriterCloudAsks(t *testing.T) {
	cfg, keys := fakeBriefing(t)
	var out strings.Builder

	// Saying no changes nothing.
	stdin = strings.NewReader("n\n")
	if err := briefingWriterCmd(&out, []string{"cloud", "anthropic"}); err != nil {
		t.Fatal(err)
	}
	if cfg.Writer.Kind == "ai" || !strings.Contains(out.String(), "your About me are sent to Anthropic") {
		t.Fatalf("after no: %+v\n%s", cfg.Writer, out.String())
	}

	// Yes, then the key.
	out.Reset()
	stdin = strings.NewReader("y\nsk-ant-secret\n")
	if err := briefingWriterCmd(&out, []string{"cloud", "anthropic"}); err != nil {
		t.Fatal(err)
	}
	s := settingsOf(t, cfg)
	if cfg.Writer.Kind != "ai" || s.Provider != ai.ProviderAnthropic || !s.CloudConsent || s.Model != ai.DefaultAnthropicModel {
		t.Errorf("settings %+v", s)
	}
	k, err := keys.Get(s.KeyAccount())
	if err != nil || k.Value != "sk-ant-secret" || k.Kind != keychain.KindAPIKey {
		t.Errorf("key %+v %v", k, err)
	}
	// The key is never in the config.
	b, _ := json.Marshal(cfg)
	if strings.Contains(string(b), "sk-ant-secret") {
		t.Error("the key is in briefing.yaml")
	}

	// openai-compatible needs a URL and a model.
	if err := briefingWriterCmd(&out, []string{"cloud", "openai-compatible"}); err == nil {
		t.Error("openai-compatible without --url worked")
	}
	// A local OpenAI-style server isn't cloud: no question.
	out.Reset()
	stdin = strings.NewReader("")
	if err := briefingWriterCmd(&out, []string{"cloud", "openai-compatible", "--url", "http://localhost:1234/v1", "--model", "m"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "are sent to") {
		t.Errorf("a local server got the cloud notice: %s", out.String())
	}
}

func TestBriefingSetupNoOllama(t *testing.T) {
	fakeBriefing(t)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	url := "http://" + l.Addr().String()
	l.Close()
	var out strings.Builder
	err := briefingWriterCmd(&out, []string{"setup", "--url", url})
	if err == nil || !strings.Contains(out.String(), "Install Ollama") {
		t.Errorf("err %v, output %s", err, out.String())
	}
}

func TestBriefingSetup(t *testing.T) {
	cfg, _ := fakeBriefing(t)
	pulled := false
	reply, _ := json.Marshal(map[string]any{"sections": []map[string]string{
		{"id": "intro", "text": "Morning, Sam."},
		// every event and the required advice (the rain window, the ride in and home) said (BSA-T10)
		{"id": "weather", "text": "Sunny this morning, showers from about 3 pm with an 80% chance, top of 26. It's 19 degrees when you leave at 7:45, and wet heading home at 3:30."},
		{"id": "calendar", "text": "Staff meeting at 8:30 in the Library. Soccer training is 4 to 5:30 at No. 2 Sportsground, so pack an umbrella."},
		{"id": "news#0", "text": "The light rail will be extended 2.1 kilometres to Newcastle Beach."},
		{"id": "news#1", "text": "There's a heatwave warning for the Hunter."},
	}})
	mux := http.NewServeMux()
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"version":"0.13.5"}`) })
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, r *http.Request) {
		if pulled {
			io.WriteString(w, `{"models":[{"name":"phi4-mini:latest"}]}`)
			return
		}
		io.WriteString(w, `{"models":[]}`)
	})
	mux.HandleFunc("/api/pull", func(w http.ResponseWriter, r *http.Request) {
		pulled = true
		io.WriteString(w, "{\"status\":\"downloading\",\"total\":10,\"completed\":10}\n{\"status\":\"success\"}\n")
	})
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		content := string(reply)
		if strings.Contains(body.Messages[0].Content, "summarise a news article") {
			content = "The light rail will be extended 2.1 kilometres to Newcastle Beach."
		}
		b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": content}})
		w.Write(b)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var out strings.Builder
	if err := briefingCmd(&out, []string{"writer", "setup", "--url", srv.URL}); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	o := out.String()
	for _, want := range []string{"Ollama: 0.13.5", "Downloading phi4-mini", "[Weather] Sunny", "Took ", "The AI writer is set up"} {
		if !strings.Contains(o, want) {
			t.Errorf("output lacks %q:\n%s", want, o)
		}
	}
	if strings.Contains(o, "failed the fact check") {
		t.Errorf("the sample reply failed the check:\n%s", o)
	}
	if s := settingsOf(t, cfg); !pulled || cfg.Writer.Kind != "ai" || s.URL != srv.URL {
		t.Errorf("pulled %v, writer %+v", pulled, cfg.Writer)
	}
}

func TestWriterSetupStepRegistered(t *testing.T) {
	for _, s := range briefingSetupSteps {
		if s.Name == "writer" {
			if s.Order != 20 || s.Run == nil {
				t.Errorf("%+v", s)
			}
			return
		}
	}
	t.Error("the writer's setup step isn't registered")
}

func TestWriterSetupStepSkipsTemplateAndCloud(t *testing.T) {
	cfg, _ := fakeBriefing(t)
	cfg.Writer.Kind = "template"
	var out strings.Builder
	if err := briefingWriterSetupStep(t.Context(), &out); err != nil || !strings.Contains(out.String(), "Writer: template") {
		t.Errorf("%v %q", err, out.String())
	}
	out.Reset()
	setWriter(cfg, ai.Settings{Provider: ai.ProviderAnthropic, Model: ai.DefaultAnthropicModel, CloudConsent: true})
	if err := briefingWriterSetupStep(t.Context(), &out); err != nil || !strings.Contains(out.String(), "anthropic") {
		t.Errorf("%v %q", err, out.String())
	}
}
