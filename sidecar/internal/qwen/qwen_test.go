package qwen

import (
	"strings"
	"testing"
)

func TestNormalizeRegion(t *testing.T) {
	cases := map[string]string{
		"":               RegionBeijing,
		"cn":             RegionBeijing,
		"cn-beijing":     RegionBeijing,
		"Beijing":        RegionBeijing,
		"china":          RegionBeijing,
		"cn-singapore":   RegionSingapore,
		"singapore":      RegionSingapore,
		"ap-southeast-1": RegionSingapore,
		"intl":           RegionSingapore,
	}
	for raw, want := range cases {
		got, err := NormalizeRegion(raw)
		if err != nil || got != want {
			t.Fatalf("NormalizeRegion(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := NormalizeRegion("us-east-1"); err == nil || !strings.Contains(err.Error(), "unsupported region") {
		t.Fatalf("expected unsupported region error, got %v", err)
	}
}

func TestValidateWorkspace(t *testing.T) {
	for _, valid := range []string{"ws-abc123", "ws-demo-01", "ABC123"} {
		if err := ValidateWorkspace(valid); err != nil {
			t.Fatalf("ValidateWorkspace(%q): %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "   ", "-bad", "bad/name", "bad name", "ws_bad", "中文"} {
		if err := ValidateWorkspace(invalid); err == nil {
			t.Fatalf("ValidateWorkspace(%q) should fail", invalid)
		}
	}
	if err := ValidateWorkspace(""); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("expected required workspace error, got %v", err)
	}
	if err := ValidateWorkspace("bad/name"); err == nil || !strings.Contains(err.Error(), "invalid workspace") {
		t.Fatalf("expected invalid workspace error, got %v", err)
	}
}

func TestWorkspaceURLs(t *testing.T) {
	openAI, err := OpenAIBaseURL("ws-demo", "cn-beijing")
	if err != nil {
		t.Fatalf("OpenAIBaseURL: %v", err)
	}
	if openAI != "https://ws-demo.cn-beijing.maas.aliyuncs.com/compatible-mode/v1" {
		t.Fatalf("OpenAIBaseURL = %q", openAI)
	}
	api, err := APIBaseURL("ws-demo", "cn-singapore")
	if err != nil {
		t.Fatalf("APIBaseURL: %v", err)
	}
	if api != "https://ws-demo.ap-southeast-1.maas.aliyuncs.com/api/v1" {
		t.Fatalf("APIBaseURL = %q", api)
	}
	if _, err := OpenAIBaseURL("", "cn-beijing"); err == nil {
		t.Fatal("expected empty workspace error")
	}
	if _, err := APIBaseURL("ws-demo", "bogus"); err == nil {
		t.Fatal("expected unsupported region error")
	}
}

func TestAPIEndpoint(t *testing.T) {
	cases := []struct {
		base, suffix, want string
	}{
		{"https://ws-demo.cn-beijing.maas.aliyuncs.com/api/v1", "/services/audio/tts/SpeechSynthesizer", "https://ws-demo.cn-beijing.maas.aliyuncs.com/api/v1/services/audio/tts/SpeechSynthesizer"},
		{"https://ws-demo.cn-beijing.maas.aliyuncs.com/api/v1/", "services/audio/tts/SpeechSynthesizer", "https://ws-demo.cn-beijing.maas.aliyuncs.com/api/v1/services/audio/tts/SpeechSynthesizer"},
		{"https://proxy.example", "/services/audio/tts/SpeechSynthesizer", "https://proxy.example/api/v1/services/audio/tts/SpeechSynthesizer"},
		{"https://proxy.example/custom", "/services/audio/tts/SpeechSynthesizer", "https://proxy.example/custom/api/v1/services/audio/tts/SpeechSynthesizer"},
		{"https://proxy.example/api/v1/services/audio/tts/SpeechSynthesizer", "/services/audio/tts/SpeechSynthesizer", "https://proxy.example/api/v1/services/audio/tts/SpeechSynthesizer"},
		{"http://127.0.0.1:8080", "/services/audio/tts/SpeechSynthesizer", "http://127.0.0.1:8080/api/v1/services/audio/tts/SpeechSynthesizer"},
	}
	for _, tc := range cases {
		if got := APIEndpoint(tc.base, tc.suffix); got != tc.want {
			t.Fatalf("APIEndpoint(%q, %q) = %q; want %q", tc.base, tc.suffix, got, tc.want)
		}
	}
}
