package config

import (
	"testing"
	"time"
)

func TestParseDisabledFeatures(t *testing.T) {
	features, err := ParseDisabledFeatures("")
	if err != nil || features == nil || !features.StaleCheck || !features.Verifier || !features.Fencing || !features.RiskGate {
		t.Fatalf("defaults = %+v err=%v", features, err)
	}
	features, err = ParseDisabledFeatures("verifier, stale")
	if err != nil {
		t.Fatal(err)
	}
	if features.Verifier || features.StaleCheck || !features.Fencing || !features.RiskGate {
		t.Fatalf("parsed features = %+v", features)
	}
	if _, err := ParseDisabledFeatures("unknown"); err == nil {
		t.Fatal("expected unknown feature error")
	}
}

func TestDefaultConfigIncludesReliabilitySettings(t *testing.T) {
	cfg := Default()
	if cfg.ClarifyGate != ClarifyEnforce || cfg.ClarifyTimeout <= 0 || cfg.GroundingTimeout <= 0 {
		t.Fatalf("unexpected stability defaults: %+v", cfg)
	}
	if cfg.GroundingAPIKeyEnv != "ICODE_DIVE_GROUNDING_API_KEY" || cfg.ClarifyAPIKeyEnv != "ICODE_DIVE_CLARIFY_API_KEY" {
		t.Fatalf("unexpected key env names: %+v", cfg)
	}
	if cfg.GroundingMode != GroundingPrefer || cfg.GroundingTimeout != 20*time.Second || cfg.GroundingMaxWidth != 1280 {
		t.Fatalf("unexpected grounding defaults: %+v", cfg)
	}
	if mode, err := ParseGroundingMode("require"); err != nil || mode != GroundingRequire {
		t.Fatalf("ParseGroundingMode require = %q err=%v", mode, err)
	}
	if _, err := ParseGroundingMode("bogus"); err == nil {
		t.Fatal("expected invalid grounding mode error")
	}
}

func TestDefaultConfigIncludesProviderPresets(t *testing.T) {
	cfg := Default()
	if cfg.AgentProvider != ProviderMiniMax || cfg.SpeechProvider != "" {
		t.Fatalf("unexpected provider defaults: agent=%q speech=%q", cfg.AgentProvider, cfg.SpeechProvider)
	}
	if cfg.DeepSeekBaseURL != "https://api.deepseek.com" || cfg.DeepSeekModel != "deepseek-flash" ||
		cfg.DeepSeekReasoningEffort != "low" || !cfg.DeepSeekThinking ||
		cfg.DeepSeekMaxTokens <= 0 || cfg.DeepSeekTimeout <= 0 ||
		cfg.DeepSeekAPIKeyEnv != "ICODE_DIVE_DEEPSEEK_API_KEY" || cfg.DeepSeekTTSVoice != "stella" {
		t.Fatalf("unexpected deepseek defaults: %+v", cfg)
	}
	if cfg.ClaudeBaseURL != "https://api.anthropic.com" || cfg.ClaudeModel != "claude-opus-5-6" ||
		cfg.ClaudeEffort != "medium" || cfg.ClaudeMaxTokens <= 0 || cfg.ClaudeTimeout <= 0 ||
		cfg.ClaudeAPIKeyEnv != "ICODE_DIVE_CLAUDE_API_KEY" {
		t.Fatalf("unexpected claude defaults: %+v", cfg)
	}
	if cfg.QwenRegion != "cn-beijing" || cfg.QwenModel != "qwen3.8-max" ||
		cfg.QwenReasoningEffort != "medium" || cfg.QwenMaxTokens <= 0 || cfg.QwenTimeout <= 0 ||
		cfg.QwenAPIKeyEnv != "ICODE_DIVE_QWEN_API_KEY" ||
		cfg.QwenASRModel != "qwen-audio-3.1-asr-flash" ||
		cfg.QwenTTSModel != "qwen-audio-3.1-tts-plus" ||
		cfg.QwenTTSVoice != "longanhuan_v3.1" {
		t.Fatalf("unexpected qwen defaults: %+v", cfg)
	}
	agent, speech, err := ResolveProviders("", "")
	if err != nil || agent != ProviderMiniMax || speech != ProviderMiniMax {
		t.Fatalf("ResolveProviders defaults = %q %q %v", agent, speech, err)
	}
	agent, speech, err = ResolveProviders("deepseek", "")
	if err != nil || agent != ProviderDeepSeek || speech != ProviderDeepSeek {
		t.Fatalf("ResolveProviders deepseek = %q %q %v", agent, speech, err)
	}
	agent, speech, err = ResolveProviders("minimax", "deepseek")
	if err != nil || agent != ProviderMiniMax || speech != ProviderDeepSeek {
		t.Fatalf("ResolveProviders mixed = %q %q %v", agent, speech, err)
	}
	agent, speech, err = ResolveProviders("qwen", "")
	if err != nil || agent != ProviderQwen || speech != ProviderQwen {
		t.Fatalf("ResolveProviders qwen = %q %q %v", agent, speech, err)
	}
	agent, speech, err = ResolveProviders("deepseek", "qwen")
	if err != nil || agent != ProviderDeepSeek || speech != ProviderQwen {
		t.Fatalf("ResolveProviders mixed qwen = %q %q %v", agent, speech, err)
	}
	agent, speech, err = ResolveProviders("claude", "qwen")
	if err != nil || agent != ProviderClaude || speech != ProviderQwen {
		t.Fatalf("ResolveProviders claude+qwen = %q %q %v", agent, speech, err)
	}
	if _, _, err := ResolveProviders("claude", ""); err == nil {
		t.Fatal("expected claude to require an explicit speech provider")
	}
	if _, _, err := ResolveProviders("minimax", "claude"); err == nil {
		t.Fatal("expected claude to be rejected as a speech provider")
	}
	if _, _, err := ResolveProviders("kimi", ""); err == nil {
		t.Fatal("expected unknown provider error")
	}
}
