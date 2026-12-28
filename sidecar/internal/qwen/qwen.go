// Package qwen contains shared endpoint helpers for Alibaba Cloud Model Studio
// (Bailian) Qwen models. Qwen Agent planner, ASR, TTS and realtime sessions all
// use a workspace-scoped regional host and a single API key for that region.
package qwen

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

const (
	RegionBeijing   = "cn-beijing"
	RegionSingapore = "ap-southeast-1"
	DefaultRegion   = RegionBeijing

	beijingHost   = "cn-beijing.maas.aliyuncs.com"
	singaporeHost = "ap-southeast-1.maas.aliyuncs.com"
)

var workspacePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)

// ValidateWorkspace checks a Bailian workspace id used as the hostname label in
// workspace-scoped Qwen endpoints.
func ValidateWorkspace(workspace string) error {
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		return fmt.Errorf("qwen: workspace ID is required")
	}
	if !workspacePattern.MatchString(workspace) {
		return fmt.Errorf("qwen: invalid workspace ID %q", workspace)
	}
	return nil
}

// NormalizeRegion maps the region aliases accepted by the desktop UI and CLI
// to the canonical values used in Qwen workspace hosts.
func NormalizeRegion(region string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(region)) {
	case "", "cn", RegionBeijing, "beijing", "china":
		return RegionBeijing, nil
	case "cn-singapore", "singapore", RegionSingapore, "intl":
		return RegionSingapore, nil
	default:
		return "", fmt.Errorf("qwen: unsupported region %q (want %s or %s)", region, RegionBeijing, RegionSingapore)
	}
}

// Host returns the Model Studio host for a canonical region.
func Host(region string) (string, error) {
	normalized, err := NormalizeRegion(region)
	if err != nil {
		return "", err
	}
	if normalized == RegionSingapore {
		return singaporeHost, nil
	}
	return beijingHost, nil
}

// OpenAIBaseURL returns the OpenAI-compatible Chat Completions base URL for a
// Qwen workspace.
func OpenAIBaseURL(workspace, region string) (string, error) {
	workspace = strings.TrimSpace(workspace)
	if err := ValidateWorkspace(workspace); err != nil {
		return "", err
	}
	host, err := Host(region)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("https://%s.%s/compatible-mode/v1", workspace, host), nil
}

// APIBaseURL returns the native DashScope API base URL for a Qwen workspace.
func APIBaseURL(workspace, region string) (string, error) {
	workspace = strings.TrimSpace(workspace)
	if err := ValidateWorkspace(workspace); err != nil {
		return "", err
	}
	host, err := Host(region)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("https://%s.%s/api/v1", workspace, host), nil
}

// APIEndpoint resolves a DashScope API path such as
// /services/audio/tts/SpeechSynthesizer from a base URL that may already
// include /api/v1 or the full target path.
func APIEndpoint(baseURL, suffix string) string {
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if suffix == "" {
		return endpoint
	}
	if !strings.HasPrefix(suffix, "/") {
		suffix = "/" + suffix
	}
	if strings.HasSuffix(endpoint, suffix) {
		return endpoint
	}
	if strings.HasSuffix(endpoint, "/api/v1") {
		return endpoint + suffix
	}
	if parsed, err := url.Parse(endpoint); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		return endpoint + "/api/v1" + suffix
	}
	return endpoint + suffix
}
