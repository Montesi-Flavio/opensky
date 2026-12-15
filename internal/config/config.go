package config

const (
	Version              = "0.1.0-phase0b"
	Mode                 = "mock"
	ModeOpenAICompatible = "openai-compatible"
	Model                = "mock-model"
)

// Config is the minimal sidecar configuration exposed over RPC.
type Config struct {
	Version  string `json:"version"`
	Mode     string `json:"mode"`
	Model    string `json:"model"`
	BaseURL  string `json:"baseUrl,omitempty"`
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
