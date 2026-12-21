package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/desktop-go/internal/sidecarclient"
)

type HostOptions struct {
	Paths           Paths
	SidecarBinary   string
	Env             []string
	Secrets         SecretStore
	LogWriter       io.Writer
	OnStatus        func(sidecarclient.Status)
	OnConfigChanged func(*sidecarclient.ConfigView)
	OnLiveEvent     func(json.RawMessage)
}

// Host owns the Phase 1 host core: paths, settings, secrets and sidecar
// supervisor. Window/tray/update layers build on top of it.
type Host struct {
	paths      Paths
	settings   *SettingsStore
	secrets    SecretStore
	supervisor *sidecarclient.Supervisor
	env        []string
}

func NewHost(opts HostOptions) (*Host, error) {
	if strings.TrimSpace(opts.Paths.UserDataDir) == "" {
		return nil, errors.New("userData directory is required")
	}
	if strings.TrimSpace(opts.SidecarBinary) == "" {
		return nil, errors.New("sidecar binary is required")
	}
	if err := opts.Paths.EnsureDirs(); err != nil {
		return nil, fmt.Errorf("create host directories: %w", err)
	}
	if opts.Secrets == nil {
		opts.Secrets = NewMyGoSecretStore()
	}
	env := opts.Env
	if env == nil {
		env = os.Environ()
	}
	host := &Host{
		paths:    opts.Paths,
		settings: NewSettingsStore(opts.Paths.SettingsFile),
		secrets:  opts.Secrets,
		env:      append([]string(nil), env...),
	}
	host.supervisor = sidecarclient.NewSupervisor(sidecarclient.SupervisorOptions{
		Binary:          opts.SidecarBinary,
		LogPath:         opts.Paths.SidecarLogFile,
		LogWriter:       opts.LogWriter,
		Launch:          host.launchConfig,
		OnStatus:        opts.OnStatus,
		OnConfigChanged: opts.OnConfigChanged,
		OnLiveEvent:     opts.OnLiveEvent,
	})
	return host, nil
}

func (h *Host) Paths() Paths {
	return h.paths
}

func (h *Host) Settings() *SettingsStore {
	return h.settings
}

func (h *Host) Secrets() SecretStore {
	return h.secrets
}

func (h *Host) Supervisor() *sidecarclient.Supervisor {
	return h.supervisor
}

func (h *Host) Snapshot() SettingsSnapshot {
	return SettingsSnapshot{
		Settings:             h.settings.Current(),
		LiveAPIKeyConfigured: h.secrets.HasLiveAPIKey(),
		DataDir:              h.paths.DataDir,
	}
}

func (h *Host) launchConfig() (sidecarclient.LaunchConfig, error) {
	settings := h.settings.Current()
	args := BuildSidecarArgs(settings, EnvMap(h.env), h.paths.DataDir)
	apiKey, err := h.secrets.GetLiveAPIKey()
	if err != nil {
		return sidecarclient.LaunchConfig{}, fmt.Errorf("read live API key: %w", err)
	}
	childEnv := removeEnvKey(h.env, "ICODE_DIVE_LIVE_API_KEY")
	if key := strings.TrimSpace(apiKey); key != "" {
		childEnv = append(childEnv, "ICODE_DIVE_LIVE_API_KEY="+key)
	}
	return sidecarclient.LaunchConfig{Args: args, Env: childEnv}, nil
}

func (h *Host) Start() error {
	return h.supervisor.Start()
}

func (h *Host) StartAndWait(ctx context.Context, pingTimeout time.Duration) error {
	if err := h.supervisor.Start(); err != nil {
		return err
	}
	if err := h.supervisor.WaitForPing(ctx, pingTimeout); err != nil {
		return err
	}
	return h.supervisor.RefreshConfig(ctx)
}

func (h *Host) RefreshConfig(ctx context.Context) error {
	return h.supervisor.RefreshConfig(ctx)
}

func (h *Host) Shutdown() error {
	return h.supervisor.Shutdown()
}

func removeEnvKey(environ []string, key string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, entry := range environ {
		name, _, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(name, key) {
			continue
		}
		out = append(out, entry)
	}
	return out
}
