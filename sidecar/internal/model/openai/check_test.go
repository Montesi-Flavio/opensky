package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckModelsSuccessAndVision(t *testing.T) {
	var gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"object":"list","data":[
			{"id":"deepseek-flash","input_modalities":["text","image"]},
			{"id":"text-only","input_modalities":["text"]},
			{"id":"unknown-capabilities"}
		]}`)
	}))
	defer server.Close()

	client, err := New(Config{BaseURL: server.URL + "/v1", Model: "deepseek-flash", APIKey: "secret"})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	res := client.Check(context.Background())
	if !res.OK || !res.Available || res.Vision == nil || !*res.Vision {
		t.Fatalf("check = %+v", res)
	}
	if gotPath != "/v1/models" || gotAuth != "Bearer secret" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	if res.Provider != "openai-compatible" || res.Model != "deepseek-flash" || res.BaseURL != server.URL+"/v1" {
		t.Fatalf("fields = %+v", res)
	}

	textOnly, _ := New(Config{BaseURL: server.URL + "/v1/chat/completions", Model: "text-only"})
	res = textOnly.Check(context.Background())
	if !res.OK || !res.Available || res.Vision == nil || *res.Vision {
		t.Fatalf("text-only check = %+v", res)
	}
	if gotPath != "/v1/models" {
		t.Fatalf("chat/completions base path derivation = %q", gotPath)
	}

	unknown, _ := New(Config{BaseURL: server.URL + "/v1", Model: "unknown-capabilities"})
	res = unknown.Check(context.Background())
	if !res.OK || !res.Available || res.Vision != nil {
		t.Fatalf("unknown vision check = %+v", res)
	}
}

func TestCheckMissingModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"id":"other"}]}`)
	}))
	defer server.Close()
	client, _ := New(Config{BaseURL: server.URL + "/v1", Model: "wanted"})
	res := client.Check(context.Background())
	if !res.OK || res.Available || !strings.Contains(res.Detail, "wanted") {
		t.Fatalf("check = %+v", res)
	}
}

func TestCheckFallbackChatProbe(t *testing.T) {
	var probed bool
	var probeBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "not found")
		case "/v1/chat/completions":
			probed = true
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &probeBody)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client, _ := New(Config{BaseURL: server.URL + "/v1", Model: "m", APIKey: "k"})
	res := client.Check(context.Background())
	if !res.OK || !res.Available || res.Vision != nil {
		t.Fatalf("check = %+v", res)
	}
	if !probed || probeBody["model"] != "m" || probeBody["max_tokens"] != float64(1) {
		t.Fatalf("probe body = %#v probed=%v", probeBody, probed)
	}
	if !strings.Contains(res.Detail, "probe") {
		t.Fatalf("detail = %q", res.Detail)
	}
}

func TestCheckErrorsAndNoKeyLeak(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid api key"}}`)
	}))
	defer server.Close()
	client, _ := New(Config{BaseURL: server.URL + "/v1", Model: "m", APIKey: "super-secret"})
	res := client.Check(context.Background())
	if res.OK || res.Available || !strings.Contains(res.Detail, "401") {
		t.Fatalf("check = %+v", res)
	}
	if strings.Contains(res.Detail, "super-secret") {
		t.Fatalf("detail leaked key: %+v", res)
	}

	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := closed.URL
	closed.Close()
	client, _ = New(Config{BaseURL: url + "/v1", Model: "m"})
	res = client.Check(context.Background())
	if res.OK || res.Available || res.Detail == "" {
		t.Fatalf("closed server check = %+v", res)
	}
}
