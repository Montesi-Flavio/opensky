package config

import (
	"os"
	"path/filepath"
	"time"
)

const (
	Version                 = "0.2.0"
	Mode                    = "mock"
	ModeOpenAICompatible    = "openai-compatible"
	ModeAnthropicCompatible = "anthropic-compatible"
	STTModeLocalWhisper     = "local-whisper"
	BridgeAuto              = "auto"
	BridgeMock              = "mock"
	BridgeWindows           = "windows"
	BridgeLinux             = "linux"
	BridgeMacOS             = "macos"
	Model                   = "mock-model"

	PolicyDryRun = "dry-run"
	PolicyReview = "review"
	PolicyAuto   = "auto"
)

// Config is the minimal sidecar configuration exposed over RPC.
type Config struct {
	Version string `json:"version"`
	Mode    string `json:"mode"`
	Model   string `json:"model"`
	BaseURL string `json:"baseUrl,omitempty"`
	Bridge  string `json:"bridge,omitempty"`
	Policy  string `json:"policy"`
	// MaxSteps caps model iterations per task; 0 means unlimited, leaving the
	// task timeout, action limit and loop guards to bound the run.
	MaxSteps int `json:"-"`

	MaxOutputTokens  int    `json:"-"`
	AnthropicVersion string `json:"-"`
	AuthScheme       string `json:"-"`

	STTProvider      string        `json:"sttProvider,omitempty"`
	STTModel         string        `json:"sttModel,omitempty"`
	STTBaseURL       string        `json:"sttBaseUrl,omitempty"`
	STTLanguage      string        `json:"-"`
	STTTimeout       time.Duration `json:"-"`
	VoiceMaxDuration time.Duration `json:"-"`

	MaxDuration       time.Duration `json:"-"`
	MaxActions        int           `json:"-"`
	MinActionInterval time.Duration `json:"-"`
	ApprovalTimeout   time.Duration `json:"-"`
	ContextTokens     int           `json:"-"`

	DataDir string `json:"-"`
}

func Default() Config {
	return Config{
		Version:           Version,
		Mode:              Mode,
		Model:             Model,
		Bridge:            BridgeAuto,
		Policy:            PolicyReview,
		MaxSteps:          0,
		MaxOutputTokens:   8192,
		AnthropicVersion:  "2023-06-01",
		AuthScheme:        "x-api-key",
		MaxDuration:       5 * time.Minute,
		MaxActions:        50,
		MinActionInterval: 250 * time.Millisecond,
		ApprovalTimeout:   5 * time.Minute,
		ContextTokens:     32000,
		STTProvider:       Mode,
		STTModel:          "mock-stt",
		STTTimeout:        15 * time.Second,
		VoiceMaxDuration:  60 * time.Second,
		DataDir:           DefaultDataDir(),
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
