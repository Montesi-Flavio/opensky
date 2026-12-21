package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestHostWiresPathsSettingsSecretsAndSidecarLaunch(t *testing.T) {
	userData := t.TempDir()
	paths, err := ResolvePaths(PathOptions{
		GOOS: "linux",
		Env:  map[string]string{"ICODE_DIVE_USER_DATA_DIR": userData},
	})
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	if err := SaveSettingsFile(paths.SettingsFile, DefaultSettings()); err != nil {
		t.Fatalf("SaveSettingsFile: %v", err)
	}
	secrets := &MemorySecretStore{}
	if err := secrets.SetLiveAPIKey("sk-host-test"); err != nil {
		t.Fatalf("SetLiveAPIKey: %v", err)
	}
	host, err := NewHost(HostOptions{
		Paths:         paths,
		SidecarBinary: "/fake/sidecar",
		Env: []string{
			"PATH=/usr/bin",
			"ICODE_DIVE_BRIDGE=mock",
			"ICODE_DIVE_LIVE_API_KEY=stale-parent-key",
		},
		Secrets: secrets,
	})
	if err != nil {
		t.Fatalf("NewHost: %v", err)
	}
	if _, err := os.Stat(paths.DataDir); err != nil {
		t.Fatalf("data dir was not created: %v", err)
	}
	if _, err := os.Stat(paths.LogsDir); err != nil {
		t.Fatalf("logs dir was not created: %v", err)
	}

	launch, err := host.launchConfig()
	if err != nil {
		t.Fatalf("launchConfig: %v", err)
	}
	wantArgs := []string{"--policy", "review", "--data-dir", paths.DataDir, "--bridge", "mock"}
	if !slices.Equal(launch.Args, wantArgs) {
		t.Fatalf("args = %v, want %v", launch.Args, wantArgs)
	}
	var keyEntries []string
	for _, entry := range launch.Env {
		if strings.HasPrefix(entry, "ICODE_DIVE_LIVE_API_KEY=") {
			keyEntries = append(keyEntries, entry)
		}
	}
	if !slices.Equal(keyEntries, []string{"ICODE_DIVE_LIVE_API_KEY=sk-host-test"}) {
		t.Fatalf("child env key entries = %v", keyEntries)
	}
	snapshot := host.Snapshot()
	if !snapshot.LiveAPIKeyConfigured || snapshot.DataDir != paths.DataDir || snapshot.Settings.Policy != PolicyReview {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}

	secrets.ClearLiveAPIKey()
	launch, err = host.launchConfig()
	if err != nil {
		t.Fatalf("launchConfig without key: %v", err)
	}
	for _, entry := range launch.Env {
		if strings.HasPrefix(entry, "ICODE_DIVE_LIVE_API_KEY=") {
			t.Fatalf("stale API key leaked into child env: %q", entry)
		}
	}

	settings := host.Settings()
	next := settings.Current()
	next.Policy = PolicyDryRun
	if err := settings.Save(next); err != nil {
		t.Fatalf("settings Save: %v", err)
	}
	launch, err = host.launchConfig()
	if err != nil {
		t.Fatalf("launchConfig after save: %v", err)
	}
	if launch.Args[1] != PolicyDryRun {
		t.Fatalf("sidecar args after save = %v", launch.Args)
	}
	if _, err := os.Stat(filepath.Join(paths.LogsDir, "sidecar.log")); err == nil {
		// log is created when sidecar starts; host construction should not spawn it.
		t.Fatal("NewHost should not start the sidecar")
	}
}
