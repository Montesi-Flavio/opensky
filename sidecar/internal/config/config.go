package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	Version       = "0.5.19"
	BridgeAuto    = "auto"
	BridgeMock    = "mock"
	BridgeFixture = "fixture"
	BridgeWindows = "windows"
	BridgeLinux   = "linux"
	BridgeMacOS   = "macos"

	PolicyDryRun = "dry-run"
	PolicyReview = "review"
	PolicyAuto   = "auto"

	ClarifyOff     = "off"
	ClarifyShadow  = "shadow"
	ClarifyEnforce = "enforce"

	GroundingOff     = "off"
	GroundingPrefer  = "prefer"
	GroundingRequire = "require"

	ProviderMiniMax  = "minimax"
	ProviderDeepSeek = "deepseek"
	ProviderQwen     = "qwen"
	ProviderClaude   = "claude"
)

// ParseAgentProvider normalizes an agent planner provider preset id.
func ParseAgentProvider(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ProviderMiniMax:
		return ProviderMiniMax, nil
	case ProviderDeepSeek:
		return ProviderDeepSeek, nil
	case ProviderQwen:
		return ProviderQwen, nil
	case ProviderClaude:
		return ProviderClaude, nil
	default:
		return "", fmt.Errorf("unknown provider %q (want minimax, deepseek, qwen, or claude)", raw)
	}
}

// ParseSpeechProvider normalizes a speech-to-text/text-to-speech provider
// preset id. Claude is planner-only and cannot be a speech provider.
func ParseSpeechProvider(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ProviderMiniMax:
		return ProviderMiniMax, nil
	case ProviderDeepSeek:
		return ProviderDeepSeek, nil
	case ProviderQwen:
		return ProviderQwen, nil
	default:
		return "", fmt.Errorf("unknown speech provider %q (want minimax, deepseek, or qwen)", raw)
	}
}

// ResolveProviders resolves the agent provider and speech provider preset.
// An empty speech provider follows the agent provider for full-stack presets;
// Claude is planner-only, so it requires an explicit speech provider.
func ResolveProviders(agentRaw, speechRaw string) (string, string, error) {
	agent, err := ParseAgentProvider(agentRaw)
	if err != nil {
		return "", "", fmt.Errorf("agent provider: %w", err)
	}
	if strings.TrimSpace(speechRaw) == "" {
		if agent == ProviderClaude {
			return "", "", fmt.Errorf("speech provider is required when agent provider is %s", ProviderClaude)
		}
		return agent, agent, nil
	}
	speech, err := ParseSpeechProvider(speechRaw)
	if err != nil {
		return "", "", fmt.Errorf("speech provider: %w", err)
	}
	return agent, speech, nil
}

// Features controls safety mechanisms that can be disabled for evaluation
// ablation. Production defaults enable all of them.
type Features struct {
	StaleCheck bool
	Verifier   bool
	Fencing    bool
	RiskGate   bool
}

func DefaultFeatures() Features {
	return Features{StaleCheck: true, Verifier: true, Fencing: true, RiskGate: true}
}

// ParseDisabledFeatures returns the default feature set with the named
// features disabled.
func ParseGroundingMode(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", GroundingPrefer:
		return GroundingPrefer, nil
	case GroundingRequire:
		return GroundingRequire, nil
	case GroundingOff:
		return GroundingOff, nil
	default:
		return "", fmt.Errorf("unknown grounding mode %q (want off, prefer, or require)", raw)
	}
}

func ParseDisabledFeatures(raw string) (*Features, error) {
	features := DefaultFeatures()
	for _, part := range strings.Split(raw, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name == "" {
			continue
		}
		switch name {
		case "stale":
			features.StaleCheck = false
		case "verifier":
			features.Verifier = false
		case "fencing":
			features.Fencing = false
		case "risk":
			features.RiskGate = false
		default:
			return nil, fmt.Errorf("unknown feature %q (want stale, verifier, fencing, or risk)", name)
		}
	}
	return &features, nil
}

// Config is the minimal sidecar configuration exposed over RPC.
type Config struct {
	Version string `json:"version"`
	Bridge  string `json:"bridge,omitempty"`
	Policy  string `json:"policy"`

	MaxDuration       time.Duration `json:"-"`
	MaxActions        int           `json:"-"`
	MinActionInterval time.Duration `json:"-"`
	ApprovalTimeout   time.Duration `json:"-"`
	DataDir           string        `json:"-"`

	Features *Features `json:"-"`

	GroundingURL           string        `json:"-"`
	GroundingModel         string        `json:"-"`
	GroundingAPIKeyEnv     string        `json:"-"`
	GroundingTimeout       time.Duration `json:"-"`
	GroundingMinConfidence float64       `json:"-"`
	GroundingMaxWidth      int           `json:"-"`
	GroundingMode          string        `json:"-"`
	// LocalGrounding locates target.query labels on this machine (Windows
	// UI Automation, then Windows OCR) before any grounding model.
	LocalGrounding bool `json:"-"`

	ClarifyGate      string        `json:"-"`
	ClarifyURL       string        `json:"-"`
	ClarifyModel     string        `json:"-"`
	ClarifyAPIKeyEnv string        `json:"-"`
	ClarifyTimeout   time.Duration `json:"-"`
	ClarifyLogprobs  bool          `json:"-"`
	ClarifyThreshold float64       `json:"-"`

	AgentProvider  string `json:"-"`
	SpeechProvider string `json:"-"`

	PlannerBaseURL             string        `json:"-"`
	PlannerModel               string        `json:"-"`
	PlannerReasoningEffort     string        `json:"-"`
	PlannerMaxCompletionTokens int           `json:"-"`
	PlannerTimeout             time.Duration `json:"-"`
	PlannerAPIKeyEnv           string        `json:"-"`

	DeepSeekBaseURL         string        `json:"-"`
	DeepSeekModel           string        `json:"-"`
	DeepSeekReasoningEffort string        `json:"-"`
	DeepSeekThinking        bool          `json:"-"`
	DeepSeekMaxTokens       int           `json:"-"`
	DeepSeekTimeout         time.Duration `json:"-"`
	DeepSeekAPIKeyEnv       string        `json:"-"`
	DeepSeekTTSVoice        string        `json:"-"`

	QwenWorkspaceID     string        `json:"-"`
	QwenRegion          string        `json:"-"`
	QwenBaseURL         string        `json:"-"`
	QwenModel           string        `json:"-"`
	QwenReasoningEffort string        `json:"-"`
	QwenMaxTokens       int           `json:"-"`
	QwenTimeout         time.Duration `json:"-"`
	QwenAPIKeyEnv       string        `json:"-"`
	QwenASRModel        string        `json:"-"`
	QwenTTSModel        string        `json:"-"`
	QwenTTSVoice        string        `json:"-"`

	ClaudeBaseURL   string        `json:"-"`
	ClaudeModel     string        `json:"-"`
	ClaudeEffort    string        `json:"-"`
	ClaudeMaxTokens int           `json:"-"`
	ClaudeTimeout   time.Duration `json:"-"`
	ClaudeAPIKeyEnv string        `json:"-"`

	STTBaseURL   string        `json:"-"`
	STTModel     string        `json:"-"`
	STTLanguage  string        `json:"-"`
	STTTimeout   time.Duration `json:"-"`
	STTAPIKeyEnv string        `json:"-"`

	TTSBaseURL    string        `json:"-"`
	TTSModel      string        `json:"-"`
	TTSVoice      string        `json:"-"`
	TTSSampleRate int           `json:"-"`
	TTSTimeout    time.Duration `json:"-"`
	TTSAPIKeyEnv  string        `json:"-"`
}

func featureDefaults() *Features {
	f := DefaultFeatures()
	return &f
}

func Default() Config {
	return Config{
		Version:                Version,
		Bridge:                 BridgeAuto,
		Policy:                 PolicyReview,
		MaxDuration:            30 * time.Minute,
		MaxActions:             50,
		MinActionInterval:      250 * time.Millisecond,
		ApprovalTimeout:        5 * time.Minute,
		DataDir:                DefaultDataDir(),
		Features:               featureDefaults(),
		GroundingAPIKeyEnv:     "ICODE_DIVE_GROUNDING_API_KEY",
		GroundingTimeout:       20 * time.Second,
		GroundingMinConfidence: 0.55,
		GroundingMaxWidth:      1280,
		GroundingMode:          GroundingPrefer,
		LocalGrounding:         true,
		ClarifyGate:            ClarifyEnforce,
		ClarifyAPIKeyEnv:       "ICODE_DIVE_CLARIFY_API_KEY",
		ClarifyTimeout:         3 * time.Second,

		AgentProvider:  ProviderMiniMax,
		SpeechProvider: "",

		PlannerBaseURL:             "https://api.minimax.io/v1",
		PlannerModel:               "MiniMax-M4",
		PlannerReasoningEffort:     "low",
		PlannerMaxCompletionTokens: 8192,
		PlannerTimeout:             180 * time.Second,
		PlannerAPIKeyEnv:           "ICODE_DIVE_PLANNER_API_KEY",

		DeepSeekBaseURL:         "https://api.deepseek.com",
		DeepSeekModel:           "deepseek-flash",
		DeepSeekReasoningEffort: "low",
		DeepSeekThinking:        true,
		DeepSeekMaxTokens:       16384,
		DeepSeekTimeout:         180 * time.Second,
		DeepSeekAPIKeyEnv:       "ICODE_DIVE_DEEPSEEK_API_KEY",
		DeepSeekTTSVoice:        "stella",

		QwenRegion:          "cn-beijing",
		QwenModel:           "qwen3.8-max",
		QwenReasoningEffort: "medium",
		QwenMaxTokens:       32768,
		QwenTimeout:         180 * time.Second,
		QwenAPIKeyEnv:       "ICODE_DIVE_QWEN_API_KEY",
		QwenASRModel:        "qwen-audio-3.1-asr-flash",
		QwenTTSModel:        "qwen-audio-3.1-tts-plus",
		QwenTTSVoice:        "longanhuan_v3.1",

		ClaudeBaseURL:   "https://api.anthropic.com",
		ClaudeModel:     "claude-opus-5-6",
		ClaudeEffort:    "medium",
		ClaudeMaxTokens: 64000,
		ClaudeTimeout:   300 * time.Second,
		ClaudeAPIKeyEnv: "ICODE_DIVE_CLAUDE_API_KEY",

		STTBaseURL:   "https://api.minimax.io/v1",
		STTModel:     "asr-1.0",
		STTTimeout:   120 * time.Second,
		STTAPIKeyEnv: "ICODE_DIVE_STT_API_KEY",

		TTSBaseURL:    "https://api.minimax.io/v1",
		TTSModel:      "speech-2.8-turbo",
		TTSVoice:      "English_Graceful_Lady",
		TTSSampleRate: 24000,
		TTSTimeout:    60 * time.Second,
		TTSAPIKeyEnv:  "ICODE_DIVE_TTS_API_KEY",
	}
}

func DefaultDataDir() string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "iCode Dive")
	}
	if dir, err := os.UserCacheDir(); err == nil {
		return filepath.Join(dir, "iCode Dive")
	}
	return filepath.Join(os.TempDir(), "iCode Dive")
}
