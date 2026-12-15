package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestSidecarModelCheckMock(t *testing.T) {
	h := newHarness(t, model.NewMockModel(), desktop.NewMockBridge())
	h.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "model.check"})
	msg := h.nextMessage()
	if string(msg.ID) != "1" || msg.Error != nil {
		t.Fatalf("unexpected model.check response: %+v", msg)
	}
	var result model.CheckResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("unmarshal model.check result: %v", err)
	}
	if !result.OK || !result.Available || result.Provider != "mock" || result.Model != "mock-model" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestResolveModelConfigAnthropicCompatible(t *testing.T) {
	cfg := config.Default()
	resolved, mdl, err := resolveModelConfig(
		config.ModeAnthropicCompatible,
		"https://api.deepseek.com/anthropic",
		"deepseek-flash[1m]",
		"secret",
		cfg,
	)
	if err != nil {
		t.Fatalf("resolveModelConfig(): %v", err)
	}
	if mdl == nil {
		t.Fatal("expected anthropic client")
	}
	if resolved.Mode != config.ModeAnthropicCompatible || resolved.Model != "deepseek-flash[1m]" ||
		resolved.BaseURL != "https://api.deepseek.com/anthropic" {
		t.Fatalf("resolved config = %+v", resolved)
	}

	if _, _, err := resolveModelConfig(config.ModeAnthropicCompatible, "", "m", "", cfg); err == nil ||
		!strings.Contains(err.Error(), "--base-url") {
		t.Fatalf("missing base URL error = %v", err)
	}
	if _, _, err := resolveModelConfig(config.ModeAnthropicCompatible, "http://127.0.0.1:1", "", "", cfg); err == nil ||
		!strings.Contains(err.Error(), "--model") {
		t.Fatalf("missing model error = %v", err)
	}
	if _, _, err := resolveModelConfig("bogus", "", "", "", cfg); err == nil {
		t.Fatal("expected unknown provider error")
	}
}

func TestAPIKeyFromEnv(t *testing.T) {
	t.Setenv("CUSTOM_DIVE_TEST_KEY", "secret-value")
	if got := apiKeyFromEnv(" CUSTOM_DIVE_TEST_KEY "); got != "secret-value" {
		t.Fatalf("apiKeyFromEnv = %q", got)
	}
	if got := apiKeyFromEnv(""); got != "" {
		t.Fatalf("empty env name = %q", got)
	}
	if got := apiKeyFromEnv("MISSING_DIVE_TEST_KEY"); got != "" {
		t.Fatalf("missing env = %q", got)
	}
}

func TestRunModelCheckWithAPIKeyEnvOpenAI(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret-from-env" {
			t.Errorf("Authorization = %q", got)
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"deepseek-flash","input_modalities":["text","image"]}]}`)
	}))
	defer fake.Close()
	t.Setenv("CUSTOM_MODEL_KEY", "secret-from-env")

	var stdout, stderr bytes.Buffer
	input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"model.check"}` + "\n")
	code := run([]string{
		"--provider", "openai-compatible",
		"--base-url", fake.URL + "/v1",
		"--model", "deepseek-flash",
		"--api-key-env", "CUSTOM_MODEL_KEY",
		"--bridge", "mock",
		"--data-dir", t.TempDir(),
	}, input, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() code=%d stderr=%q", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "secret-from-env") || strings.Contains(stderr.String(), "secret-from-env") {
		t.Fatal("API key leaked into sidecar output")
	}
	msgs := parseWireLines(t, stdout.String())
	if len(msgs) != 1 || string(msgs[0].ID) != "1" || msgs[0].Error != nil {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
	var result model.CheckResult
	if err := json.Unmarshal(msgs[0].Result, &result); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if !result.OK || !result.Available || result.Vision == nil || !*result.Vision || result.Provider != "openai-compatible" {
		t.Fatalf("unexpected check result: %+v", result)
	}
}

func TestRunModelCheckAnthropicFallbackProbe(t *testing.T) {
	var probeBody map[string]any
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/anthropic/v1/models":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"type":"not_found_error","message":"Not Found"}}`)
		case "/anthropic/v1/messages":
			if got := r.Header.Get("Authorization"); got != "Bearer secret-anthropic" {
				t.Errorf("Authorization = %q", got)
			}
			if got := r.Header.Get("anthropic-version"); got != "2024-02-01" {
				t.Errorf("anthropic-version = %q", got)
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &probeBody)
			_, _ = io.WriteString(w, `{"type":"message","content":[{"type":"text","text":"pong"}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer fake.Close()
	t.Setenv("CUSTOM_ANTHROPIC_KEY", "secret-anthropic")

	var stdout, stderr bytes.Buffer
	input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"model.check"}` + "\n")
	code := run([]string{
		"--provider", "anthropic-compatible",
		"--base-url", fake.URL + "/anthropic",
		"--model", "deepseek-flash[1m]",
		"--api-key-env", "CUSTOM_ANTHROPIC_KEY",
		"--auth-scheme", "bearer",
		"--anthropic-version", "2024-02-01",
		"--max-tokens", "1234",
		"--bridge", "mock",
		"--data-dir", t.TempDir(),
	}, input, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() code=%d stderr=%q", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "secret-anthropic") || strings.Contains(stderr.String(), "secret-anthropic") {
		t.Fatal("API key leaked into sidecar output")
	}
	msgs := parseWireLines(t, stdout.String())
	if len(msgs) != 1 || string(msgs[0].ID) != "1" || msgs[0].Error != nil {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
	var result model.CheckResult
	if err := json.Unmarshal(msgs[0].Result, &result); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if !result.OK || !result.Available || result.Provider != "anthropic-compatible" || result.Model != "deepseek-flash[1m]" {
		t.Fatalf("unexpected check result: %+v", result)
	}
	if probeBody["max_tokens"] != float64(16) || probeBody["model"] != "deepseek-flash[1m]" {
		t.Fatalf("unexpected probe body: %#v", probeBody)
	}
}

func TestRunInvalidModelFlags(t *testing.T) {
	cases := [][]string{
		{"--max-tokens", "0"},
		{"--auth-scheme", "bogus"},
		{"--provider", config.ModeAnthropicCompatible},
		{"--provider", "bogus"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		code := run(append(args, "--bridge", "mock", "--data-dir", t.TempDir()), strings.NewReader(""), &stdout, &stderr)
		if code != 2 {
			t.Errorf("args %v: code=%d stderr=%q", args, code, stderr.String())
		}
	}
}
