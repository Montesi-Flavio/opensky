package app

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	PolicyDryRun = "dry-run"
	PolicyReview = "review"
	PolicyAuto   = "auto"

	ActionFeedbackAuto   = "auto"
	ActionFeedbackFull   = "full"
	ActionFeedbackSubtle = "subtle"
	ActionFeedbackOff    = "off"

	LanguageSystem  = "system"
	LanguageEnglish = "en"
	LanguageChinese = "zh-CN"
)

// Settings mirrors desktop/src/shared/settings.ts AppSettings.
type Settings struct {
	Version            int    `json:"version"`
	LiveProvider       string `json:"liveProvider"`
	LiveModel          string `json:"liveModel"`
	LiveRegion         string `json:"liveRegion"`
	LiveWorkspaceID    string `json:"liveWorkspaceId"`
	LiveInputDeviceID  string `json:"liveInputDeviceId"`
	LiveVideoEnabled   bool   `json:"liveVideoEnabled"`
	LiveSpeakReplies   bool   `json:"liveSpeakReplies"`
	LiveFPS            int    `json:"liveFps"`
	Policy             string `json:"policy"`
	ContentProtection  bool   `json:"contentProtection"`
	ActionFeedback     string `json:"actionFeedback"`
	OnboardingComplete bool   `json:"onboardingComplete"`
	Language           string `json:"language"`
}

type SettingsSnapshot struct {
	Settings             Settings `json:"settings"`
	LiveAPIKeyConfigured bool     `json:"liveApiKeyConfigured"`
	DataDir              string   `json:"dataDir,omitempty"`
}

func DefaultSettings() Settings {
	return Settings{
		Version:            1,
		LiveProvider:       "",
		LiveModel:          "",
		LiveRegion:         "cn-beijing",
		LiveWorkspaceID:    "",
		LiveInputDeviceID:  "",
		LiveVideoEnabled:   true,
		LiveSpeakReplies:   true,
		LiveFPS:            1,
		Policy:             PolicyReview,
		ContentProtection:  true,
		ActionFeedback:     ActionFeedbackAuto,
		OnboardingComplete: false,
		Language:           LanguageSystem,
	}
}

func NormalizeSettingsJSON(data []byte) Settings {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return DefaultSettings()
	}
	return normalizeSettingsMap(raw)
}

func normalizeSettingsMap(raw map[string]json.RawMessage) Settings {
	defaults := DefaultSettings()
	if len(raw) == 0 {
		return defaults
	}
	settings := defaults
	settings.LiveProvider = strings.ToLower(strings.TrimSpace(rawString(raw, "liveProvider", defaults.LiveProvider)))
	settings.LiveModel = strings.TrimSpace(rawString(raw, "liveModel", defaults.LiveModel))
	settings.LiveRegion = strings.TrimSpace(rawString(raw, "liveRegion", defaults.LiveRegion))
	if settings.LiveRegion == "" {
		settings.LiveRegion = defaults.LiveRegion
	}
	settings.LiveWorkspaceID = strings.TrimSpace(rawString(raw, "liveWorkspaceId", defaults.LiveWorkspaceID))
	settings.LiveInputDeviceID = strings.TrimSpace(rawString(raw, "liveInputDeviceId", defaults.LiveInputDeviceID))
	settings.LiveVideoEnabled = rawBool(raw, "liveVideoEnabled", defaults.LiveVideoEnabled)
	settings.LiveSpeakReplies = rawBool(raw, "liveSpeakReplies", defaults.LiveSpeakReplies)
	settings.LiveFPS = rawPositiveInt(raw, "liveFps", defaults.LiveFPS)
	policy := rawString(raw, "policy", defaults.Policy)
	switch policy {
	case PolicyDryRun, PolicyReview, PolicyAuto:
		settings.Policy = policy
	default:
		settings.Policy = defaults.Policy
	}
	settings.ContentProtection = rawBool(raw, "contentProtection", defaults.ContentProtection)
	feedback := rawString(raw, "actionFeedback", defaults.ActionFeedback)
	switch feedback {
	case ActionFeedbackAuto, ActionFeedbackFull, ActionFeedbackSubtle, ActionFeedbackOff:
		settings.ActionFeedback = feedback
	default:
		settings.ActionFeedback = defaults.ActionFeedback
	}
	settings.OnboardingComplete = rawBool(raw, "onboardingComplete", defaults.OnboardingComplete)
	language := rawString(raw, "language", defaults.Language)
	switch language {
	case LanguageSystem, LanguageEnglish, LanguageChinese:
		settings.Language = language
	default:
		settings.Language = defaults.Language
	}
	return settings
}

func rawString(raw map[string]json.RawMessage, key, fallback string) string {
	value, ok := raw[key]
	if !ok {
		return fallback
	}
	var decoded string
	if err := json.Unmarshal(value, &decoded); err != nil {
		return fallback
	}
	return decoded
}

func rawBool(raw map[string]json.RawMessage, key string, fallback bool) bool {
	value, ok := raw[key]
	if !ok {
		return fallback
	}
	var decoded bool
	if err := json.Unmarshal(value, &decoded); err != nil {
		return fallback
	}
	return decoded
}

func rawPositiveInt(raw map[string]json.RawMessage, key string, fallback int) int {
	value, ok := raw[key]
	if !ok {
		return fallback
	}
	var decoded float64
	if err := json.Unmarshal(value, &decoded); err != nil {
		return fallback
	}
	if math.IsNaN(decoded) || math.IsInf(decoded, 0) {
		return fallback
	}
	truncated := math.Trunc(decoded)
	if truncated <= 0 || truncated > float64(math.MaxInt) {
		return fallback
	}
	return int(truncated)
}

func LoadSettingsFile(filePath string) Settings {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return DefaultSettings()
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return DefaultSettings()
	}
	settings := normalizeSettingsMap(raw)
	if _, legacy := raw["apiKeyEnv"]; legacy {
		_ = SaveSettingsFile(filePath, settings)
	}
	return settings
}

func SaveSettingsFile(filePath string, settings Settings) error {
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	temp := filePath + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, filePath); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

func ValidateSettings(settings Settings) error {
	switch settings.Policy {
	case PolicyDryRun, PolicyReview, PolicyAuto:
	default:
		return fmt.Errorf("unsupported policy: %s", settings.Policy)
	}
	if len(settings.LiveProvider) > 64 || len(settings.LiveWorkspaceID) > 128 {
		return fmt.Errorf("realtime provider settings are too long")
	}
	if len(settings.LiveInputDeviceID) > 256 {
		return fmt.Errorf("microphone device id is too long")
	}
	if settings.LiveFPS <= 0 || settings.LiveFPS > 60 {
		return fmt.Errorf("liveFps must be between 0 and 60")
	}
	if settings.LiveProvider == "qwen" && strings.TrimSpace(settings.LiveWorkspaceID) == "" {
		return fmt.Errorf("Qwen-Omni-Realtime requires a Workspace ID (starts with ws-).")
	}
	return nil
}

func BuildSidecarArgs(settings Settings, env map[string]string, dataDir string) []string {
	bridge := strings.TrimSpace(envValue(env, "ICODE_DIVE_BRIDGE"))
	if bridge == "" {
		bridge = "auto"
	}
	return []string{
		"--policy", settings.Policy,
		"--data-dir", dataDir,
		"--bridge", bridge,
	}
}

// SettingsStore persists settings.json and keeps the current value in memory.
type SettingsStore struct {
	mu       sync.RWMutex
	path     string
	settings Settings
}

func NewSettingsStore(path string) *SettingsStore {
	return &SettingsStore{
		path:     path,
		settings: LoadSettingsFile(path),
	}
}

func (s *SettingsStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *SettingsStore) Current() Settings {
	if s == nil {
		return DefaultSettings()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

func (s *SettingsStore) Save(next Settings) error {
	if err := ValidateSettings(next); err != nil {
		return err
	}
	next.Version = 1
	if err := SaveSettingsFile(s.path, next); err != nil {
		return err
	}
	s.mu.Lock()
	s.settings = next
	s.mu.Unlock()
	return nil
}
