// Package app contains the Go desktop host core: paths, settings, secret
// storage and sidecar orchestration.
package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// AppDirName matches the Electron package name so the Go host reads the same
// userData directory, settings and run history.
const AppDirName = "icode-dive-desktop"

type Paths struct {
	UserDataDir    string `json:"userDataDir"`
	DataDir        string `json:"dataDir"`
	LogsDir        string `json:"logsDir"`
	SettingsFile   string `json:"settingsFile"`
	SecretsFile    string `json:"secretsFile"`
	UIStateFile    string `json:"uiStateFile"`
	SidecarLogFile string `json:"sidecarLogFile"`
}

type PathOptions struct {
	GOOS    string
	Env     map[string]string
	HomeDir string
}

func ResolvePaths(opts PathOptions) (Paths, error) {
	userDataDir, err := ResolveUserDataDir(opts)
	if err != nil {
		return Paths{}, err
	}
	return Paths{
		UserDataDir:    userDataDir,
		DataDir:        filepath.Join(userDataDir, "data"),
		LogsDir:        filepath.Join(userDataDir, "logs"),
		SettingsFile:   filepath.Join(userDataDir, "settings.json"),
		SecretsFile:    filepath.Join(userDataDir, "secrets.json"),
		UIStateFile:    filepath.Join(userDataDir, "ui-state.json"),
		SidecarLogFile: filepath.Join(userDataDir, "logs", "sidecar.log"),
	}, nil
}

func ResolveUserDataDir(opts PathOptions) (string, error) {
	if override := strings.TrimSpace(envValue(opts.Env, "ICODE_DIVE_USER_DATA_DIR")); override != "" {
		return filepath.Clean(override), nil
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	home := strings.TrimSpace(opts.HomeDir)
	if home == "" {
		home = strings.TrimSpace(envValue(opts.Env, "HOME"))
	}
	if home == "" && opts.Env == nil {
		if resolved, err := os.UserHomeDir(); err == nil {
			home = resolved
		}
	}
	switch goos {
	case "windows":
		base := strings.TrimSpace(envValue(opts.Env, "APPDATA"))
		if base == "" {
			base = strings.TrimSpace(envValue(opts.Env, "LOCALAPPDATA"))
		}
		if base == "" && opts.Env == nil {
			if dir, err := os.UserConfigDir(); err == nil {
				base = dir
			}
		}
		if base == "" {
			return "", errors.New("cannot resolve APPDATA for userData directory")
		}
		return filepath.Join(base, AppDirName), nil
	case "darwin":
		if home == "" {
			return "", errors.New("cannot resolve home directory for userData directory")
		}
		return filepath.Join(home, "Library", "Application Support", AppDirName), nil
	default:
		if xdg := strings.TrimSpace(envValue(opts.Env, "XDG_CONFIG_HOME")); xdg != "" {
			return filepath.Join(xdg, AppDirName), nil
		}
		if home == "" {
			return "", errors.New("cannot resolve home directory for userData directory")
		}
		return filepath.Join(home, ".config", AppDirName), nil
	}
}

func (p Paths) EnsureDirs() error {
	if strings.TrimSpace(p.UserDataDir) == "" {
		return errors.New("userData directory is empty")
	}
	if err := os.MkdirAll(p.DataDir, 0o755); err != nil {
		return err
	}
	return os.MkdirAll(p.LogsDir, 0o755)
}

func SidecarExecutableName(goos string) string {
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos == "windows" {
		return "icode-dive-sidecar.exe"
	}
	return "icode-dive-sidecar"
}

type SidecarBinaryOptions struct {
	GOOS         string
	Env          map[string]string
	IsPackaged   bool
	ResourcesDir string
	AppDir       string
}

// ResolveSidecarBinary mirrors desktop/src/main/platform.ts: env override,
// packaged resources/sidecar/<name>, or dev ../sidecar/bin/<name>.
func ResolveSidecarBinary(opts SidecarBinaryOptions) string {
	if override := strings.TrimSpace(envValue(opts.Env, "ICODE_DIVE_SIDECAR")); override != "" {
		return override
	}
	name := SidecarExecutableName(opts.GOOS)
	if opts.IsPackaged && strings.TrimSpace(opts.ResourcesDir) != "" {
		return filepath.Join(opts.ResourcesDir, "sidecar", name)
	}
	if strings.TrimSpace(opts.AppDir) != "" {
		return filepath.Clean(filepath.Join(opts.AppDir, "..", "sidecar", "bin", name))
	}
	return name
}

func EnvMap(environ []string) map[string]string {
	out := make(map[string]string, len(environ))
	for _, entry := range environ {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		out[key] = value
	}
	return out
}

func envValue(env map[string]string, key string) string {
	if env == nil {
		return os.Getenv(key)
	}
	if value, ok := env[key]; ok {
		return value
	}
	// Windows environment variables are case-insensitive in practice.
	upperKey := strings.ToUpper(key)
	for candidate, value := range env {
		if strings.ToUpper(candidate) == upperKey {
			return value
		}
	}
	return ""
}
