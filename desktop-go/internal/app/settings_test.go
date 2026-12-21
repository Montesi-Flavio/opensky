package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDefaultSettingsAndNormalize(t *testing.T) {
	defaults := DefaultSettings()
	if defaults.Version != 1 || defaults.Policy != PolicyReview || defaults.LiveFPS != 1 ||
		defaults.LiveRegion != "cn-beijing" || !defaults.ContentProtection ||
		defaults.ActionFeedback != ActionFeedbackAuto || defaults.Language != LanguageSystem {
		t.Fatalf("unexpected defaults: %+v", defaults)
	}

	normalized := NormalizeSettingsJSON([]byte(`{
		"liveProvider":"  QWEN ",
		"liveModel":" qwen3.8 ",
		"liveRegion":"  ",
		"liveWorkspaceId":" ws-123 ",
		"liveInputDeviceId":" mic-1 ",
		"liveVideoEnabled":false,
		"liveSpeakReplies":false,
		"liveFps":2.9,
		"policy":"not-a-policy",
		"contentProtection":false,
		"actionFeedback":"subtle",
		"onboardingComplete":true,
		"language":"zh-CN",
		"unknownField":"ignored"
	}`))
	if normalized.LiveProvider != "qwen" || normalized.LiveModel != "qwen3.8" {
		t.Fatalf("provider/model not normalized: %+v", normalized)
	}
	if normalized.LiveRegion != "cn-beijing" || normalized.LiveWorkspaceID != "ws-123" ||
		normalized.LiveInputDeviceID != "mic-1" {
		t.Fatalf("trim/default failed: %+v", normalized)
	}
	if normalized.LiveVideoEnabled || normalized.LiveSpeakReplies || normalized.LiveFPS != 2 {
		t.Fatalf("bool/fps normalization failed: %+v", normalized)
	}
	if normalized.Policy != PolicyReview || normalized.ContentProtection ||
		normalized.ActionFeedback != ActionFeedbackSubtle || !normalized.OnboardingComplete ||
		normalized.Language != LanguageChinese {
		t.Fatalf("enum/bool normalization failed: %+v", normalized)
	}

	wrongTypes := NormalizeSettingsJSON([]byte(`{
		"liveProvider":123,
		"liveVideoEnabled":"no",
		"liveFps":-4,
		"policy":"auto",
		"language":"fr"
	}`))
	if wrongTypes.LiveProvider != "" || !wrongTypes.LiveVideoEnabled || wrongTypes.LiveFPS != 1 ||
		wrongTypes.Policy != PolicyAuto || wrongTypes.Language != LanguageSystem {
		t.Fatalf("wrong-type normalization failed: %+v", wrongTypes)
	}
	if got := NormalizeSettingsJSON([]byte(`not-json`)); !reflect.DeepEqual(got, defaults) {
		t.Fatalf("invalid JSON should return defaults: %+v", got)
	}
}

func TestSettingsFileRoundTripAndLegacyScrub(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	settings := DefaultSettings()
	settings.LiveProvider = "qwen"
	settings.LiveWorkspaceID = "ws-test"
	settings.OnboardingComplete = true
	if err := SaveSettingsFile(path, settings); err != nil {
		t.Fatalf("SaveSettingsFile: %v", err)
	}
	loaded := LoadSettingsFile(path)
	if !reflect.DeepEqual(loaded, settings) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", loaded, settings)
	}

	legacy := `{"version":1,"policy":"auto","apiKeyEnv":"ICODE_DIVE_LIVE_API_KEY"}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded = LoadSettingsFile(path)
	if loaded.Policy != PolicyAuto {
		t.Fatalf("policy = %q, want auto", loaded.Policy)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rewritten map[string]any
	if err := json.Unmarshal(raw, &rewritten); err != nil {
		t.Fatalf("scrubbed settings invalid JSON: %v", err)
	}
	if _, exists := rewritten["apiKeyEnv"]; exists {
		t.Fatalf("legacy apiKeyEnv was not scrubbed: %s", raw)
	}
	if got := LoadSettingsFile(filepath.Join(t.TempDir(), "missing.json")); !reflect.DeepEqual(got, DefaultSettings()) {
		t.Fatalf("missing file should return defaults: %+v", got)
	}
}

func TestValidateSettingsAndArgs(t *testing.T) {
	valid := DefaultSettings()
	if err := ValidateSettings(valid); err != nil {
		t.Fatalf("default settings invalid: %v", err)
	}
	qwenMissing := valid
	qwenMissing.LiveProvider = "qwen"
	if err := ValidateSettings(qwenMissing); err == nil || !strings.Contains(err.Error(), "Workspace ID") {
		t.Fatalf("expected Qwen workspace error, got %v", err)
	}
	badFPS := valid
	badFPS.LiveFPS = 61
	if err := ValidateSettings(badFPS); err == nil || !strings.Contains(err.Error(), "liveFps") {
		t.Fatalf("expected liveFps error, got %v", err)
	}
	badPolicy := valid
	badPolicy.Policy = "anything"
	if err := ValidateSettings(badPolicy); err == nil || !strings.Contains(err.Error(), "unsupported policy") {
		t.Fatalf("expected policy error, got %v", err)
	}

	args := BuildSidecarArgs(valid, map[string]string{"ICODE_DIVE_BRIDGE": "mock"}, "/tmp/data")
	want := []string{"--policy", "review", "--data-dir", "/tmp/data", "--bridge", "mock"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %v, want %v", args, want)
	}
	args = BuildSidecarArgs(valid, map[string]string{}, "/tmp/data")
	if args[len(args)-1] != "auto" {
		t.Fatalf("default bridge arg = %v", args)
	}

	storePath := filepath.Join(t.TempDir(), "settings.json")
	store := NewSettingsStore(storePath)
	if store.Current().Policy != PolicyReview {
		t.Fatalf("unexpected initial settings: %+v", store.Current())
	}
	next := DefaultSettings()
	next.Policy = PolicyAuto
	if err := store.Save(next); err != nil {
		t.Fatalf("Save: %v", err)
	}
	reloaded := NewSettingsStore(storePath)
	if reloaded.Current().Policy != PolicyAuto {
		t.Fatalf("saved policy not reloaded: %+v", reloaded.Current())
	}
	bad := next
	bad.Policy = "bad"
	if err := store.Save(bad); err == nil {
		t.Fatal("expected invalid settings save to fail")
	}
}

func TestLegacyElectronSecretDetection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.json")
	if found, err := HasLegacyElectronSecret(path); err != nil || found {
		t.Fatalf("missing file: found=%v err=%v", found, err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"liveApiKey":{"encrypted":"abc","updatedAt":"x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if found, err := HasLegacyElectronSecret(path); err != nil || !found {
		t.Fatalf("encrypted file: found=%v err=%v", found, err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if found, err := HasLegacyElectronSecret(path); err != nil || found {
		t.Fatalf("empty file: found=%v err=%v", found, err)
	}
}

func TestMemorySecretStore(t *testing.T) {
	store := &MemorySecretStore{}
	if store.HasLiveAPIKey() {
		t.Fatal("empty store should not have key")
	}
	if err := store.SetLiveAPIKey("  sk-test  "); err != nil {
		t.Fatalf("SetLiveAPIKey: %v", err)
	}
	if !store.HasLiveAPIKey() {
		t.Fatal("key should be configured")
	}
	key, err := store.GetLiveAPIKey()
	if err != nil || key != "sk-test" {
		t.Fatalf("GetLiveAPIKey = %q, %v", key, err)
	}
	if err := store.SetLiveAPIKey("  "); err == nil {
		t.Fatal("empty key should fail")
	}
	if err := store.ClearLiveAPIKey(); err != nil {
		t.Fatalf("ClearLiveAPIKey: %v", err)
	}
	if store.HasLiveAPIKey() {
		t.Fatal("key should be cleared")
	}
}
