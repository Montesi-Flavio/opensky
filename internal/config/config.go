package config

const (
	Version = "0.1.0-phase0a"
	Mode    = "mock"
	Model   = "mock-model"
)

// Config is the minimal Phase 0A sidecar configuration exposed over RPC.
type Config struct {
	Version  string `json:"version"`
	Mode     string `json:"mode"`
	Model    string `json:"model"`
	MaxSteps int    `json:"-"`
}

func Default() Config {
	return Config{
		Version:  Version,
		Mode:     Mode,
		Model:    Model,
		MaxSteps: 8,
	}
}
