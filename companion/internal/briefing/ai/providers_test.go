// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var testSchema = map[string]any{"type": "object"}

// fakeOllama is enough of Ollama's API for the writer and setup.
func fakeOllama(t *testing.T, reply string, installed bool) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	var got []map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"version":"0.13.5"}`)
	})
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, r *http.Request) {
		if installed {
			io.WriteString(w, `{"models":[{"name":"phi4-mini:latest","model":"phi4-mini:latest"}]}`)
			return
		}
		io.WriteString(w, `{"models":[]}`)
	})
	mux.HandleFunc("/api/pull", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "{\"status\":\"pulling manifest\"}\n{\"status\":\"downloading\",\"total\":100,\"completed\":50}\n{\"status\":\"success\"}\n")
	})
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		got = append(got, body)
		if !installed {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":"model \"phi4-mini\" not found, try pulling it first"}`)
			return
		}
		b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": reply}, "eval_count": 42})
		w.Write(b)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestOllamaGenerate(t *testing.T) {
	srv, got := fakeOllama(t, `{"ok":true}`, true)
	o := &Ollama{URL: srv.URL}
	res, err := o.Generate(context.Background(), Request{System: "sys", User: "hi", Schema: testSchema, MaxTokens: 300})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != `{"ok":true}` || res.Tokens != 42 {
		t.Errorf("result %+v", res)
	}
	body := (*got)[0]
	if body["model"] != DefaultLocalModel || body["stream"] != false || body["format"] == nil {
		t.Errorf("request %v", body)
	}
	if opts := body["options"].(map[string]any); opts["num_predict"] != float64(300) {
		t.Errorf("options %v", opts)
	}
	msgs := body["messages"].([]any)
	if len(msgs) != 2 || msgs[0].(map[string]any)["role"] != "system" {
		t.Errorf("messages %v", msgs)
	}
	if v, err := o.Version(context.Background()); err != nil || v != "0.13.5" {
		t.Errorf("version %q %v", v, err)
	}
	if ok, err := o.Installed(context.Background()); err != nil || !ok {
		t.Errorf("installed %v %v", ok, err)
	}
}

func TestOllamaModelMissing(t *testing.T) {
	srv, _ := fakeOllama(t, "", false)
	o := &Ollama{URL: srv.URL}
	_, err := o.Generate(context.Background(), Request{User: "hi"})
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "isn't installed") {
		t.Fatalf("err = %v", err)
	}
	if ok, _ := o.Installed(context.Background()); ok {
		t.Error("installed")
	}
	var steps []string
	if err := o.Pull(context.Background(), func(p PullProgress) { steps = append(steps, p.Status) }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(steps, ",") != "pulling manifest,downloading,success" {
		t.Errorf("pull steps %v", steps)
	}
}

func TestOllamaNotRunning(t *testing.T) {
	// A port nothing listens on.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + l.Addr().String()
	l.Close()
	o := &Ollama{URL: url}
	_, err = o.Generate(context.Background(), Request{User: "hi"})
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "isn't running") {
		t.Fatalf("err = %v", err)
	}
	if _, err := o.Version(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("version err = %v", err)
	}
}

func TestOllamaTimeout(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-done }))
	defer srv.Close()
	defer close(done)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := (&Ollama{URL: srv.URL}).Generate(ctx, Request{User: "hi"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenAICompatible(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"message":"bad key"}}`)
			return
		}
		json.NewDecoder(r.Body).Decode(&body)
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"a\":1}"},"finish_reason":"stop"}],"usage":{"completion_tokens":7}}`)
	}))
	defer srv.Close()

	o := &OpenAICompatible{BaseURL: srv.URL + "/v1", Model: "gpt-test", Key: "sk-test"}
	res, err := o.Generate(context.Background(), Request{System: "s", User: "u", Schema: testSchema, MaxTokens: 100})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != `{"a":1}` || res.Tokens != 7 {
		t.Errorf("result %+v", res)
	}
	if body["model"] != "gpt-test" || body["max_tokens"] != float64(100) || body["response_format"].(map[string]any)["type"] != "json_object" {
		t.Errorf("request %v", body)
	}
	if o.Cloud() {
		t.Error("a loopback server isn't cloud")
	}
	if !(&OpenAICompatible{BaseURL: "https://api.openai.com/v1"}).Cloud() {
		t.Error("api.openai.com is cloud")
	}

	o.Key = "wrong"
	if _, err := o.Generate(context.Background(), Request{User: "u"}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("bad key err = %v", err)
	}
}

func TestAnthropic(t *testing.T) {
	var body map[string]any
	var headers http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/messages") {
			http.NotFound(w, r)
			return
		}
		headers = r.Header.Clone()
		// This SDK sends the key as a bearer token; older ones used x-api-key.
		if r.Header.Get("X-Api-Key") != "sk-ant-test" && r.Header.Get("Authorization") != "Bearer sk-ant-test" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
			return
		}
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",
			"content":[{"type":"thinking","thinking":"","signature":"x"},{"type":"text","text":"{\"b\":2}"}],
			"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":9}}`)
	}))
	defer srv.Close()

	a := &Anthropic{Key: "sk-ant-test", BaseURL: srv.URL}
	res, err := a.Generate(context.Background(), Request{System: "sys", User: "u", Schema: testSchema, MaxTokens: 500})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != `{"b":2}` || res.Tokens != 9 {
		t.Errorf("result %+v", res)
	}
	if body["model"] != DefaultAnthropicModel || body["max_tokens"] != float64(500) {
		t.Errorf("request %v", body)
	}
	oc, _ := body["output_config"].(map[string]any)
	if oc["effort"] != "low" || oc["format"] == nil {
		t.Errorf("output_config %v", oc)
	}
	// Haiku has no server-side fallback; Sonnet does.
	if body["fallbacks"] != nil || headers.Get("Anthropic-Beta") != "" {
		t.Errorf("haiku: fallbacks %v, beta %q", body["fallbacks"], headers.Get("Anthropic-Beta"))
	}
	sonnet := &Anthropic{Key: "sk-ant-test", BaseURL: srv.URL, Model: BetterAnthropicModel}
	if _, err := sonnet.Generate(context.Background(), Request{User: "u"}); err != nil {
		t.Fatal(err)
	}
	if body["model"] != BetterAnthropicModel || body["fallbacks"] != "default" || !strings.Contains(headers.Get("Anthropic-Beta"), "server-side-fallback") {
		t.Errorf("sonnet: fallbacks %v, beta %q", body["fallbacks"], headers.Get("Anthropic-Beta"))
	}
	if sys, _ := body["system"].([]any); len(sys) != 1 {
		t.Errorf("system %v", body["system"])
	}
	if !a.Cloud() {
		t.Error("Anthropic is cloud")
	}

	a.Key = "wrong"
	if _, err := a.Generate(context.Background(), Request{User: "u"}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("bad key err = %v", err)
	}
	a.Key = ""
	if _, err := a.Generate(context.Background(), Request{User: "u"}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("no key err = %v", err)
	}
}
