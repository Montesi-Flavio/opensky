package config

import (
	"os"
	"path/filepath"
)

const (
	Version              = "0.1.0-phase0b2"
	Mode                 = "mock"
	ModeOpenAICompatible = "openai-compatible"
	BridgeAuto           = "auto"
	BridgeMock           = "mock"
	BridgeWindows        = "windows"
	Model                = "mock-model"
)

// Config is the minimal sidecar configuration exposed over RPC.
type Config struct {
	Version  string `json:"version"`
	Mode     string `json:"mode"`
	Model    string `json:"model"`
	BaseURL  string `json:"baseUrl,omitempty"`
	Bridge   string `json:"bridge,omitempty"`
	MaxSteps int    `json:"-"`
	DataDir  string `json:"-"`
}

func Default() Config {
	return Config{
		Version:  Version,
		Mode:     Mode,
		Model:    Model,
		Bridge:   BridgeAuto,
		MaxSteps: 8,
		DataDir:  DefaultDataDir(),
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
