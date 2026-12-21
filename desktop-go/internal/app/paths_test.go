package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveUserDataDirPlatforms(t *testing.T) {
	cases := []struct {
		name string
		opts PathOptions
		want string
	}{
		{
			name: "windows",
			opts: PathOptions{GOOS: "windows", Env: map[string]string{"APPDATA": `C:\Users\me\AppData\Roaming`}},
			want: filepath.Join(`C:\Users\me\AppData\Roaming`, AppDirName),
		},
		{
			name: "darwin",
			opts: PathOptions{GOOS: "darwin", HomeDir: "/Users/me"},
			want: filepath.Join("/Users/me", "Library", "Application Support", AppDirName),
		},
		{
			name: "linux xdg",
			opts: PathOptions{GOOS: "linux", Env: map[string]string{"XDG_CONFIG_HOME": "/home/me/.config-custom"}},
			want: filepath.Join("/home/me/.config-custom", AppDirName),
		},
		{
			name: "linux default",
			opts: PathOptions{GOOS: "linux", HomeDir: "/home/me", Env: map[string]string{}},
			want: filepath.Join("/home/me", ".config", AppDirName),
		},
		{
			name: "override",
			opts: PathOptions{GOOS: "linux", Env: map[string]string{"ICODE_DIVE_USER_DATA_DIR": "/tmp/custom-dive"}},
			want: "/tmp/custom-dive",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveUserDataDir(tc.opts)
			if err != nil {
				t.Fatalf("ResolveUserDataDir: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolvePathsAndEnsureDirs(t *testing.T) {
	root := t.TempDir()
	paths, err := ResolvePaths(PathOptions{
		GOOS: "linux",
		Env:  map[string]string{"ICODE_DIVE_USER_DATA_DIR": root},
	})
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	if paths.DataDir != filepath.Join(root, "data") || paths.LogsDir != filepath.Join(root, "logs") {
		t.Fatalf("unexpected paths: %+v", paths)
	}
	if paths.SettingsFile != filepath.Join(root, "settings.json") ||
		paths.SecretsFile != filepath.Join(root, "secrets.json") ||
		paths.UIStateFile != filepath.Join(root, "ui-state.json") ||
		paths.SidecarLogFile != filepath.Join(root, "logs", "sidecar.log") {
		t.Fatalf("unexpected file paths: %+v", paths)
	}
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
}

func TestResolveSidecarBinary(t *testing.T) {
	if got := ResolveSidecarBinary(SidecarBinaryOptions{
		GOOS: "windows",
		Env:  map[string]string{"ICODE_DIVE_SIDECAR": "/custom/bin"},
	}); got != "/custom/bin" {
		t.Fatalf("env override = %q", got)
	}
	got := ResolveSidecarBinary(SidecarBinaryOptions{
		GOOS:         "windows",
		Env:          map[string]string{},
		IsPackaged:   true,
		ResourcesDir: `C:\Program Files\Dive\resources`,
	})
	if !strings.HasSuffix(got, filepath.Join("sidecar", "icode-dive-sidecar.exe")) {
		t.Fatalf("packaged sidecar = %q", got)
	}
	got = ResolveSidecarBinary(SidecarBinaryOptions{
		GOOS:   "linux",
		Env:    map[string]string{},
		AppDir: "/repo/desktop",
	})
	want := filepath.Clean("/repo/desktop/../sidecar/bin/icode-dive-sidecar")
	if got != want {
		t.Fatalf("dev sidecar = %q, want %q", got, want)
	}
}
