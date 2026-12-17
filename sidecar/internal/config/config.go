package config

import (
	"os"
	"path/filepath"
	"time"
)

const (
	Version       = "0.3.1"
	BridgeAuto    = "auto"
	BridgeMock    = "mock"
	BridgeWindows = "windows"
	BridgeLinux   = "linux"
	BridgeMacOS   = "macos"

	PolicyDryRun = "dry-run"
	PolicyReview = "review"
	PolicyAuto   = "auto"
)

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
}

func Default() Config {
	return Config{
		Version:           Version,
		Bridge:            BridgeAuto,
		Policy:            PolicyReview,
		MaxDuration:       30 * time.Minute,
		MaxActions:        50,
		MinActionInterval: 250 * time.Millisecond,
		ApprovalTimeout:   5 * time.Minute,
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
