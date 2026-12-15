package config

import (
	"os"
	"path/filepath"
	"time"
)

const (
	Version              = "0.1.0-phase3a"
	Mode                 = "mock"
	ModeOpenAICompatible = "openai-compatible"
	BridgeAuto           = "auto"
	BridgeMock           = "mock"
	BridgeWindows        = "windows"
	Model                = "mock-model"

	PolicyDryRun = "dry-run"
	PolicyReview = "review"
	PolicyAuto   = "auto"
)

// Config is the minimal sidecar configuration exposed over RPC.
type Config struct {
	Version  string `json:"version"`
	Mode     string `json:"mode"`
	Model    string `json:"model"`
	BaseURL  string `json:"baseUrl,omitempty"`
	Bridge   string `json:"bridge,omitempty"`
	Policy   string `json:"policy"`
	MaxSteps int    `json:"-"`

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
		MaxSteps:          8,
		MaxDuration:       5 * time.Minute,
		MaxActions:        50,
		MinActionInterval: 250 * time.Millisecond,
		ApprovalTimeout:   5 * time.Minute,
		ContextTokens:     32000,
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
