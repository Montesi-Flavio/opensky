package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/clarification"
	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	linuxbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/linux"
	macosbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/macos"
	winbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/windows"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	liveproviders "github.com/icodehq/icode-dive/sidecar/internal/live/providers"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/qwen"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/rpcapi"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
	"github.com/icodehq/icode-dive/sidecar/internal/speech"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

const shutdownTimeout = 2 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	defaults := config.Default()
	fs := flag.NewFlagSet("sidecar", flag.ContinueOnError)
	fs.SetOutput(stderr)
	bridgeName := fs.String("bridge", envOrDefault("ICODE_DIVE_BRIDGE", config.BridgeAuto), "desktop bridge: auto, mock, fixture, windows, linux, or macos")
	dataDir := fs.String("data-dir", envOrDefault("ICODE_DIVE_DATA_DIR", defaults.DataDir), "data directory for runs and frames")
	policyFlag := fs.String("policy", envOrDefault("ICODE_DIVE_POLICY", defaults.Policy), "policy mode: dry-run, review, or auto")
	maxDuration := fs.Duration("max-duration", defaults.MaxDuration, "maximum realtime session duration (0 disables)")
	maxActions := fs.Int("max-actions", defaults.MaxActions, "maximum side-effect actions per session")
	minActionInterval := fs.Duration("min-action-interval", defaults.MinActionInterval, "minimum interval between side-effect actions")
	approvalTimeout := fs.Duration("approval-timeout", defaults.ApprovalTimeout, "time to wait for approval responses")
	disableFeatures := fs.String("disable-features", envOrDefault("ICODE_DIVE_DISABLE_FEATURES", ""), "comma-separated safety features to disable for ablation: stale, verifier, fencing, risk")
	groundingURL := fs.String("grounding-url", envOrDefault("ICODE_DIVE_GROUNDING_URL", ""), "OpenAI-compatible vision endpoint for target.query grounding (empty disables)")
	groundingModel := fs.String("grounding-model", envOrDefault("ICODE_DIVE_GROUNDING_MODEL", ""), "vision model id for target.query grounding")
	groundingKeyEnv := fs.String("grounding-key-env", envOrDefault("ICODE_DIVE_GROUNDING_KEY_ENV", defaults.GroundingAPIKeyEnv), "environment variable holding the grounding API key")
	groundingTimeout := fs.Duration("grounding-timeout", defaults.GroundingTimeout, "grounding request timeout")
	groundingMinConfidence := fs.Float64("grounding-min-confidence", defaults.GroundingMinConfidence, "minimum grounding confidence (0-1)")
	groundingMaxWidth := fs.Int("grounding-max-width", defaults.GroundingMaxWidth, "maximum screenshot dimension sent to the grounding model")
	localGrounding := fs.Bool("local-grounding", envBoolDefault("ICODE_DIVE_LOCAL_GROUNDING", defaults.LocalGrounding), "locate target.query labels locally with Windows UI Automation and OCR before any grounding model (Windows desktop bridge only)")
	groundingMode := fs.String("grounding-mode", envOrDefault("ICODE_DIVE_GROUNDING_MODE", defaults.GroundingMode), "grounding target mode: prefer or require (query-only tool schema)")
	clarifyGate := fs.String("clarify-gate", envOrDefault("ICODE_DIVE_CLARIFY_GATE", defaults.ClarifyGate), "clarification gate mode: off, shadow, or enforce")
	clarifyURL := fs.String("clarify-url", envOrDefault("ICODE_DIVE_CLARIFY_URL", ""), "OpenAI-compatible text endpoint for model-assisted clarification (empty uses rules only)")
	clarifyModel := fs.String("clarify-model", envOrDefault("ICODE_DIVE_CLARIFY_MODEL", ""), "text model id for model-assisted clarification")
	clarifyKeyEnv := fs.String("clarify-key-env", envOrDefault("ICODE_DIVE_CLARIFY_KEY_ENV", defaults.ClarifyAPIKeyEnv), "environment variable holding the clarification API key")
	clarifyTimeout := fs.Duration("clarify-timeout", defaults.ClarifyTimeout, "clarification analyzer timeout")
	clarifyLogprobs := fs.Bool("clarify-logprobs", envBool("ICODE_DIVE_CLARIFY_LOGPROBS"), "decide model-assisted clarification from token log-probabilities (endpoint must support logprobs)")
	clarifyThreshold := fs.Float64("clarify-threshold", 0.5, "probability at or above which --clarify-logprobs asks for clarification (0-1)")
	agentProviderFlag := fs.String("agent-provider", envOrDefault("ICODE_DIVE_AGENT_PROVIDER", defaults.AgentProvider), "agent provider preset: minimax, deepseek, qwen, or claude")
	speechProviderFlag := fs.String("speech-provider", envOrDefault("ICODE_DIVE_SPEECH_PROVIDER", defaults.SpeechProvider), "speech provider preset: minimax, deepseek, or qwen (empty follows --agent-provider; required for claude)")
	plannerBaseURL := fs.String("planner-base-url", envOrDefault("ICODE_DIVE_PLANNER_BASE_URL", defaults.PlannerBaseURL), "MiniMax OpenAI-compatible planner base URL")
	plannerModel := fs.String("planner-model", envOrDefault("ICODE_DIVE_PLANNER_MODEL", defaults.PlannerModel), "MiniMax turn-based planner model id")
	plannerReasoningEffort := fs.String("planner-reasoning-effort", envOrDefault("ICODE_DIVE_PLANNER_REASONING_EFFORT", defaults.PlannerReasoningEffort), "MiniMax planner reasoning effort: low, medium, high, xhigh, or max")
	plannerMaxTokens := fs.Int("planner-max-tokens", envOrDefaultInt("ICODE_DIVE_PLANNER_MAX_TOKENS", defaults.PlannerMaxCompletionTokens), "MiniMax planner max completion tokens")
	plannerTimeout := fs.Duration("planner-timeout", defaults.PlannerTimeout, "MiniMax planner request timeout")
	plannerKeyEnv := fs.String("planner-key-env", envOrDefault("ICODE_DIVE_PLANNER_KEY_ENV", defaults.PlannerAPIKeyEnv), "environment variable holding the MiniMax API key")
	deepseekBaseURL := fs.String("deepseek-base-url", envOrDefault("ICODE_DIVE_DEEPSEEK_BASE_URL", defaults.DeepSeekBaseURL), "DeepSeek API base URL")
	deepseekModel := fs.String("deepseek-model", envOrDefault("ICODE_DIVE_DEEPSEEK_MODEL", defaults.DeepSeekModel), "DeepSeek planner model id")
	deepseekReasoningEffort := fs.String("deepseek-reasoning-effort", envOrDefault("ICODE_DIVE_DEEPSEEK_REASONING_EFFORT", defaults.DeepSeekReasoningEffort), "DeepSeek planner reasoning effort: low, high, or max (none disables thinking)")
	deepseekThinking := fs.Bool("deepseek-thinking", envOrDefaultBool("ICODE_DIVE_DEEPSEEK_THINKING", defaults.DeepSeekThinking), "enable DeepSeek thinking mode")
	deepseekMaxTokens := fs.Int("deepseek-max-tokens", envOrDefaultInt("ICODE_DIVE_DEEPSEEK_MAX_TOKENS", defaults.DeepSeekMaxTokens), "DeepSeek planner max output tokens")
	deepseekTimeout := fs.Duration("deepseek-timeout", defaults.DeepSeekTimeout, "DeepSeek planner request timeout")
	deepseekKeyEnv := fs.String("deepseek-key-env", envOrDefault("ICODE_DIVE_DEEPSEEK_KEY_ENV", defaults.DeepSeekAPIKeyEnv), "environment variable holding the DeepSeek API key (planner and DeepSeek speech)")
	deepseekTTSVoice := fs.String("deepseek-tts-voice", envOrDefault("ICODE_DIVE_DEEPSEEK_TTS_VOICE", defaults.DeepSeekTTSVoice), "DeepSeek text-to-speech voice id (stella or tide)")
	qwenWorkspaceID := fs.String("qwen-workspace-id", envOrDefault("ICODE_DIVE_QWEN_WORKSPACE_ID", defaults.QwenWorkspaceID), "Alibaba Cloud Bailian workspace ID for Qwen planner/ASR/TTS (ws-...)")
	qwenRegion := fs.String("qwen-region", envOrDefault("ICODE_DIVE_QWEN_REGION", defaults.QwenRegion), "Qwen region: cn-beijing or ap-southeast-1")
	qwenBaseURL := fs.String("qwen-base-url", envOrDefault("ICODE_DIVE_QWEN_BASE_URL", defaults.QwenBaseURL), "optional Qwen OpenAI-compatible planner base URL override")
	qwenModel := fs.String("qwen-model", envOrDefault("ICODE_DIVE_QWEN_MODEL", defaults.QwenModel), "Qwen planner model id")
	qwenReasoningEffort := fs.String("qwen-reasoning-effort", envOrDefault("ICODE_DIVE_QWEN_REASONING_EFFORT", defaults.QwenReasoningEffort), "Qwen planner reasoning effort: low, medium, or xhigh (maps high/max to xhigh)")
	qwenMaxTokens := fs.Int("qwen-max-tokens", envOrDefaultInt("ICODE_DIVE_QWEN_MAX_TOKENS", defaults.QwenMaxTokens), "Qwen planner max output tokens")
	qwenTimeout := fs.Duration("qwen-timeout", defaults.QwenTimeout, "Qwen planner request timeout")
	qwenKeyEnv := fs.String("qwen-key-env", envOrDefault("ICODE_DIVE_QWEN_KEY_ENV", defaults.QwenAPIKeyEnv), "environment variable holding the Qwen API key (planner, ASR and TTS)")
	qwenASRModel := fs.String("qwen-asr-model", envOrDefault("ICODE_DIVE_QWEN_ASR_MODEL", defaults.QwenASRModel), "Qwen speech-to-text model id")
	qwenTTSModel := fs.String("qwen-tts-model", envOrDefault("ICODE_DIVE_QWEN_TTS_MODEL", defaults.QwenTTSModel), "Qwen text-to-speech model id")
	qwenTTSVoice := fs.String("qwen-tts-voice", envOrDefault("ICODE_DIVE_QWEN_TTS_VOICE", defaults.QwenTTSVoice), "Qwen text-to-speech voice id")
	claudeBaseURL := fs.String("claude-base-url", envOrDefault("ICODE_DIVE_CLAUDE_BASE_URL", defaults.ClaudeBaseURL), "Claude Anthropic API base URL")
	claudeModel := fs.String("claude-model", envOrDefault("ICODE_DIVE_CLAUDE_MODEL", defaults.ClaudeModel), "Claude planner model id")
	claudeEffort := fs.String("claude-effort", envOrDefault("ICODE_DIVE_CLAUDE_EFFORT", defaults.ClaudeEffort), "Claude effort: low, medium, high, xhigh, or max")
	claudeMaxTokens := fs.Int("claude-max-tokens", envOrDefaultInt("ICODE_DIVE_CLAUDE_MAX_TOKENS", defaults.ClaudeMaxTokens), "Claude planner max output tokens")
	claudeTimeout := fs.Duration("claude-timeout", defaults.ClaudeTimeout, "Claude planner request timeout")
	claudeKeyEnv := fs.String("claude-key-env", envOrDefault("ICODE_DIVE_CLAUDE_KEY_ENV", defaults.ClaudeAPIKeyEnv), "environment variable holding the Anthropic API key for Claude")
	sttBaseURL := fs.String("stt-base-url", envOrDefault("ICODE_DIVE_STT_BASE_URL", envOrDefault("ICODE_DIVE_PLANNER_BASE_URL", defaults.STTBaseURL)), "MiniMax speech-to-text base URL")
	sttModel := fs.String("stt-model", envOrDefault("ICODE_DIVE_STT_MODEL", defaults.STTModel), "MiniMax speech-to-text model id")
	sttLanguage := fs.String("stt-language", envOrDefault("ICODE_DIVE_STT_LANGUAGE", defaults.STTLanguage), "optional MiniMax speech-to-text language (BCP-47; empty auto-detects)")
	sttTimeout := fs.Duration("stt-timeout", defaults.STTTimeout, "speech-to-text request timeout")
	sttKeyEnv := fs.String("stt-key-env", envOrDefault("ICODE_DIVE_STT_KEY_ENV", defaults.STTAPIKeyEnv), "environment variable holding the MiniMax speech-to-text API key (falls back to the MiniMax planner key)")
	ttsBaseURL := fs.String("tts-base-url", envOrDefault("ICODE_DIVE_TTS_BASE_URL", envOrDefault("ICODE_DIVE_PLANNER_BASE_URL", defaults.TTSBaseURL)), "MiniMax text-to-speech base URL")
	ttsModel := fs.String("tts-model", envOrDefault("ICODE_DIVE_TTS_MODEL", defaults.TTSModel), "MiniMax text-to-speech model id")
	ttsVoice := fs.String("tts-voice", envOrDefault("ICODE_DIVE_TTS_VOICE", defaults.TTSVoice), "MiniMax text-to-speech voice id")
	ttsSampleRate := fs.Int("tts-sample-rate", defaults.TTSSampleRate, "MiniMax text-to-speech PCM sample rate")
	ttsTimeout := fs.Duration("tts-timeout", defaults.TTSTimeout, "text-to-speech request timeout")
	ttsKeyEnv := fs.String("tts-key-env", envOrDefault("ICODE_DIVE_TTS_KEY_ENV", defaults.TTSAPIKeyEnv), "environment variable holding the MiniMax text-to-speech API key (falls back to the MiniMax planner key)")
	enableMockProvider := fs.Bool("enable-mock-provider", envBool("ICODE_DIVE_ENABLE_MOCK_PROVIDER"), "expose the offline mock realtime provider (demo/evaluation/conformance)")
	mockScript := fs.String("mock-script", "", "JSON file with the tool calls the mock provider answers given texts with; needs --enable-mock-provider (replays, see eval/desktop)")
	probeDesktop := fs.Bool("probe-desktop", false, "capture the active window once, print JSON metadata, and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	agentProvider, speechProvider, providerErr := config.ResolveProviders(*agentProviderFlag, *speechProviderFlag)
	if providerErr != nil {
		fmt.Fprintf(stderr, "provider config error: %v\n", providerErr)
		return 2
	}
	policyMode, err := policy.ParseMode(*policyFlag)
	if err != nil {
		fmt.Fprintf(stderr, "policy config error: %v\n", err)
		return 2
	}
	if *maxDuration < 0 || *maxActions < 0 || *minActionInterval < 0 || *approvalTimeout < 0 {
		fmt.Fprintln(stderr, "policy limits must not be negative")
		return 2
	}
	features, err := config.ParseDisabledFeatures(*disableFeatures)
	if err != nil {
		fmt.Fprintf(stderr, "feature config error: %v\n", err)
		return 2
	}
	clarifyMode, err := clarification.ParseMode(*clarifyGate)
	if err != nil {
		fmt.Fprintf(stderr, "clarification config error: %v\n", err)
		return 2
	}
	if *groundingTimeout <= 0 || *clarifyTimeout <= 0 || *plannerTimeout <= 0 || *deepseekTimeout <= 0 || *qwenTimeout <= 0 || *claudeTimeout <= 0 || *sttTimeout <= 0 || *ttsTimeout <= 0 {
		fmt.Fprintln(stderr, "model request timeouts must be positive")
		return 2
	}
	if *clarifyThreshold <= 0 || *clarifyThreshold > 1 {
		fmt.Fprintln(stderr, "clarification threshold must be in (0, 1]")
		return 2
	}
	if *plannerMaxTokens <= 0 {
		fmt.Fprintln(stderr, "planner-max-tokens must be positive")
		return 2
	}
	if *deepseekMaxTokens <= 0 {
		fmt.Fprintln(stderr, "deepseek-max-tokens must be positive")
		return 2
	}
	if *qwenMaxTokens <= 0 {
		fmt.Fprintln(stderr, "qwen-max-tokens must be positive")
		return 2
	}
	if *claudeMaxTokens <= 0 {
		fmt.Fprintln(stderr, "claude-max-tokens must be positive")
		return 2
	}
	if *ttsSampleRate <= 0 {
		fmt.Fprintln(stderr, "tts-sample-rate must be positive")
		return 2
	}
	if *groundingMinConfidence <= 0 || *groundingMinConfidence > 1 {
		fmt.Fprintln(stderr, "grounding-min-confidence must be between 0 and 1")
		return 2
	}
	if *groundingMaxWidth <= 0 {
		fmt.Fprintln(stderr, "grounding-max-width must be positive")
		return 2
	}
	parsedGroundingMode, err := config.ParseGroundingMode(*groundingMode)
	if err != nil {
		fmt.Fprintf(stderr, "grounding config error: %v\n", err)
		return 2
	}
	if err := validateModelEndpoint("grounding", *groundingURL, *groundingModel); err != nil {
		fmt.Fprintf(stderr, "grounding config error: %v\n", err)
		return 2
	}
	if err := validateModelEndpoint("clarification", *clarifyURL, *clarifyModel); err != nil {
		fmt.Fprintf(stderr, "clarification config error: %v\n", err)
		return 2
	}

	cfg := defaults
	cfg.AgentProvider = agentProvider
	cfg.SpeechProvider = speechProvider
	cfg.Policy = string(policyMode)
	cfg.MaxDuration = *maxDuration
	cfg.MaxActions = *maxActions
	cfg.MinActionInterval = *minActionInterval
	cfg.ApprovalTimeout = *approvalTimeout
	cfg.Features = features
	cfg.GroundingURL = strings.TrimSpace(*groundingURL)
	cfg.GroundingModel = strings.TrimSpace(*groundingModel)
	cfg.GroundingAPIKeyEnv = strings.TrimSpace(*groundingKeyEnv)
	cfg.GroundingTimeout = *groundingTimeout
	cfg.GroundingMinConfidence = *groundingMinConfidence
	cfg.GroundingMaxWidth = *groundingMaxWidth
	cfg.GroundingMode = parsedGroundingMode
	cfg.LocalGrounding = *localGrounding
	cfg.ClarifyGate = string(clarifyMode)
	cfg.ClarifyURL = strings.TrimSpace(*clarifyURL)
	cfg.ClarifyModel = strings.TrimSpace(*clarifyModel)
	cfg.ClarifyAPIKeyEnv = strings.TrimSpace(*clarifyKeyEnv)
	cfg.ClarifyTimeout = *clarifyTimeout
	cfg.ClarifyLogprobs = *clarifyLogprobs
	cfg.ClarifyThreshold = *clarifyThreshold
	cfg.PlannerBaseURL = strings.TrimSpace(*plannerBaseURL)
	cfg.PlannerModel = strings.TrimSpace(*plannerModel)
	cfg.PlannerReasoningEffort = strings.TrimSpace(*plannerReasoningEffort)
	cfg.PlannerMaxCompletionTokens = *plannerMaxTokens
	cfg.PlannerTimeout = *plannerTimeout
	cfg.PlannerAPIKeyEnv = strings.TrimSpace(*plannerKeyEnv)
	cfg.DeepSeekBaseURL = strings.TrimSpace(*deepseekBaseURL)
	cfg.DeepSeekModel = strings.TrimSpace(*deepseekModel)
	cfg.DeepSeekReasoningEffort = strings.TrimSpace(*deepseekReasoningEffort)
	cfg.DeepSeekThinking = *deepseekThinking
	cfg.DeepSeekMaxTokens = *deepseekMaxTokens
	cfg.DeepSeekTimeout = *deepseekTimeout
	cfg.DeepSeekAPIKeyEnv = strings.TrimSpace(*deepseekKeyEnv)
	cfg.DeepSeekTTSVoice = strings.TrimSpace(*deepseekTTSVoice)
	cfg.QwenWorkspaceID = strings.TrimSpace(*qwenWorkspaceID)
	cfg.QwenBaseURL = strings.TrimSpace(*qwenBaseURL)
	cfg.QwenModel = strings.TrimSpace(*qwenModel)
	cfg.QwenReasoningEffort = strings.TrimSpace(*qwenReasoningEffort)
	cfg.QwenMaxTokens = *qwenMaxTokens
	cfg.QwenTimeout = *qwenTimeout
	cfg.QwenAPIKeyEnv = strings.TrimSpace(*qwenKeyEnv)
	cfg.QwenASRModel = strings.TrimSpace(*qwenASRModel)
	cfg.QwenTTSModel = strings.TrimSpace(*qwenTTSModel)
	cfg.QwenTTSVoice = strings.TrimSpace(*qwenTTSVoice)
	cfg.ClaudeBaseURL = strings.TrimSpace(*claudeBaseURL)
	cfg.ClaudeModel = strings.TrimSpace(*claudeModel)
	cfg.ClaudeEffort = strings.TrimSpace(*claudeEffort)
	cfg.ClaudeMaxTokens = *claudeMaxTokens
	cfg.ClaudeTimeout = *claudeTimeout
	cfg.ClaudeAPIKeyEnv = strings.TrimSpace(*claudeKeyEnv)
	qwenRegionNormalized, qwenRegionErr := qwen.NormalizeRegion(*qwenRegion)
	if qwenRegionErr != nil {
		fmt.Fprintf(stderr, "qwen config error: %v\n", qwenRegionErr)
		return 2
	}
	cfg.QwenRegion = qwenRegionNormalized
	if agentProvider == config.ProviderQwen || speechProvider == config.ProviderQwen {
		if err := qwen.ValidateWorkspace(cfg.QwenWorkspaceID); err != nil {
			fmt.Fprintf(stderr, "qwen config error: %v\n", err)
			return 2
		}
	}
	cfg.STTBaseURL = strings.TrimSpace(*sttBaseURL)
	cfg.STTModel = strings.TrimSpace(*sttModel)
	cfg.STTLanguage = strings.TrimSpace(*sttLanguage)
	cfg.STTTimeout = *sttTimeout
	cfg.STTAPIKeyEnv = strings.TrimSpace(*sttKeyEnv)
	cfg.TTSBaseURL = strings.TrimSpace(*ttsBaseURL)
	cfg.TTSModel = strings.TrimSpace(*ttsModel)
	cfg.TTSVoice = strings.TrimSpace(*ttsVoice)
	cfg.TTSSampleRate = *ttsSampleRate
	cfg.TTSTimeout = *ttsTimeout
	cfg.TTSAPIKeyEnv = strings.TrimSpace(*ttsKeyEnv)
	if dir := strings.TrimSpace(*dataDir); dir != "" {
		cfg.DataDir = dir
	}

	resolvedBridge, activeBridge, bridgeErr := resolveBridge(*bridgeName)
	if bridgeErr != nil {
		fmt.Fprintf(stderr, "bridge config error: %v\n", bridgeErr)
		return 2
	}
	cfg.Bridge = resolvedBridge

	if *probeDesktop {
		return runProbeDesktop(activeBridge, cfg.DataDir, stdout, stderr)
	}

	svc := service.New(cfg, activeBridge)
	if *enableMockProvider {
		mock := live.NewMockAdapter()
		if *mockScript != "" {
			if mock, err = live.NewScriptedMockAdapter(*mockScript); err != nil {
				fmt.Fprintln(stderr, err)
				return 2
			}
		}
		svc.RegisterLiveAdapter(mock)
	}
	svc.RegisterLiveAdapter(liveproviders.NewQwenAdapter())
	svc.RegisterLiveAdapter(liveproviders.NewGeminiAdapter())
	svc.RegisterLiveAdapter(liveproviders.NewClaudeAdapter())
	minimaxPlanner, plannerErr := planner.NewMiniMax(planner.MiniMaxConfig{
		BaseURL:             cfg.PlannerBaseURL,
		Model:               cfg.PlannerModel,
		APIKey:              os.Getenv(cfg.PlannerAPIKeyEnv),
		ReasoningEffort:     cfg.PlannerReasoningEffort,
		MaxCompletionTokens: cfg.PlannerMaxCompletionTokens,
		Timeout:             cfg.PlannerTimeout,
	})
	if plannerErr != nil {
		fmt.Fprintf(stderr, "planner config error: %v\n", plannerErr)
		return 2
	}
	svc.RegisterAgentPlanner(config.ProviderMiniMax, minimaxPlanner)
	deepseekPlanner, deepseekErr := planner.NewDeepSeek(planner.DeepSeekConfig{
		BaseURL:         cfg.DeepSeekBaseURL,
		Model:           cfg.DeepSeekModel,
		APIKey:          os.Getenv(cfg.DeepSeekAPIKeyEnv),
		ReasoningEffort: cfg.DeepSeekReasoningEffort,
		DisableThinking: !cfg.DeepSeekThinking,
		MaxTokens:       cfg.DeepSeekMaxTokens,
		Timeout:         cfg.DeepSeekTimeout,
	})
	if deepseekErr != nil {
		fmt.Fprintf(stderr, "deepseek planner config error: %v\n", deepseekErr)
		return 2
	}
	svc.RegisterAgentPlanner(config.ProviderDeepSeek, deepseekPlanner)
	claudePlanner, claudeErr := planner.NewClaude(planner.ClaudeConfig{
		BaseURL:   cfg.ClaudeBaseURL,
		Model:     cfg.ClaudeModel,
		APIKey:    os.Getenv(cfg.ClaudeAPIKeyEnv),
		Effort:    cfg.ClaudeEffort,
		MaxTokens: cfg.ClaudeMaxTokens,
		Timeout:   cfg.ClaudeTimeout,
	})
	if claudeErr != nil {
		fmt.Fprintf(stderr, "claude planner config error: %v\n", claudeErr)
		return 2
	}
	svc.RegisterAgentPlanner(config.ProviderClaude, claudePlanner)
	if cfg.QwenWorkspaceID != "" || cfg.QwenBaseURL != "" {
		qwenPlanner, qwenErr := planner.NewQwen(planner.QwenConfig{
			WorkspaceID:     cfg.QwenWorkspaceID,
			Region:          cfg.QwenRegion,
			BaseURL:         cfg.QwenBaseURL,
			Model:           cfg.QwenModel,
			APIKey:          os.Getenv(cfg.QwenAPIKeyEnv),
			ReasoningEffort: cfg.QwenReasoningEffort,
			MaxTokens:       cfg.QwenMaxTokens,
			Timeout:         cfg.QwenTimeout,
		})
		if qwenErr != nil {
			fmt.Fprintf(stderr, "qwen planner config error: %v\n", qwenErr)
			return 2
		}
		svc.RegisterAgentPlanner(config.ProviderQwen, qwenPlanner)
	}

	var transcriber speech.Transcriber
	var synthesizer speech.Synthesizer
	switch cfg.SpeechProvider {
	case config.ProviderDeepSeek:
		key := strings.TrimSpace(os.Getenv(cfg.DeepSeekAPIKeyEnv))
		deepseekTranscriber, sttErr := speech.NewDeepSeekTranscriber(speech.DeepSeekTranscriberConfig{
			BaseURL: cfg.DeepSeekBaseURL,
			APIKey:  key,
			Timeout: cfg.STTTimeout,
		})
		if sttErr != nil {
			fmt.Fprintf(stderr, "speech config error: %v\n", sttErr)
			return 2
		}
		transcriber = deepseekTranscriber
		deepseekSynthesizer, ttsErr := speech.NewDeepSeekSynthesizer(speech.DeepSeekSynthesizerConfig{
			BaseURL: cfg.DeepSeekBaseURL,
			VoiceID: cfg.DeepSeekTTSVoice,
			APIKey:  key,
			Timeout: cfg.TTSTimeout,
		})
		if ttsErr != nil {
			fmt.Fprintf(stderr, "tts config error: %v\n", ttsErr)
			return 2
		}
		synthesizer = deepseekSynthesizer
	case config.ProviderQwen:
		key := strings.TrimSpace(os.Getenv(cfg.QwenAPIKeyEnv))
		qwenTranscriber, sttErr := speech.NewQwenTranscriber(speech.QwenTranscriberConfig{
			WorkspaceID: cfg.QwenWorkspaceID,
			Region:      cfg.QwenRegion,
			Model:       cfg.QwenASRModel,
			APIKey:      key,
			Timeout:     cfg.STTTimeout,
		})
		if sttErr != nil {
			fmt.Fprintf(stderr, "speech config error: %v\n", sttErr)
			return 2
		}
		transcriber = qwenTranscriber
		qwenSynthesizer, ttsErr := speech.NewQwenSynthesizer(speech.QwenSynthesizerConfig{
			WorkspaceID: cfg.QwenWorkspaceID,
			Region:      cfg.QwenRegion,
			Model:       cfg.QwenTTSModel,
			VoiceID:     cfg.QwenTTSVoice,
			APIKey:      key,
			Timeout:     cfg.TTSTimeout,
		})
		if ttsErr != nil {
			fmt.Fprintf(stderr, "tts config error: %v\n", ttsErr)
			return 2
		}
		synthesizer = qwenSynthesizer
	default:
		sttKey := strings.TrimSpace(os.Getenv(cfg.STTAPIKeyEnv))
		if sttKey == "" {
			sttKey = strings.TrimSpace(os.Getenv(cfg.PlannerAPIKeyEnv))
		}
		minimaxTranscriber, sttErr := speech.NewMiniMaxTranscriber(speech.MiniMaxTranscriberConfig{
			BaseURL:  cfg.STTBaseURL,
			Model:    cfg.STTModel,
			APIKey:   sttKey,
			Language: cfg.STTLanguage,
			Timeout:  cfg.STTTimeout,
		})
		if sttErr != nil {
			fmt.Fprintf(stderr, "speech config error: %v\n", sttErr)
			return 2
		}
		transcriber = minimaxTranscriber
		ttsKey := strings.TrimSpace(os.Getenv(cfg.TTSAPIKeyEnv))
		if ttsKey == "" {
			ttsKey = strings.TrimSpace(os.Getenv(cfg.PlannerAPIKeyEnv))
		}
		minimaxSynthesizer, ttsErr := speech.NewMiniMaxSynthesizer(speech.MiniMaxSynthesizerConfig{
			BaseURL:    cfg.TTSBaseURL,
			Model:      cfg.TTSModel,
			VoiceID:    cfg.TTSVoice,
			APIKey:     ttsKey,
			SampleRate: cfg.TTSSampleRate,
			Timeout:    cfg.TTSTimeout,
		})
		if ttsErr != nil {
			fmt.Fprintf(stderr, "tts config error: %v\n", ttsErr)
			return 2
		}
		synthesizer = minimaxSynthesizer
	}
	svc.SetAgentTranscriber(transcriber)
	svc.SetAgentSynthesizer(synthesizer)
	srv := buildServer(stdin, stdout, svc)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ctx)
	}()

	var serveErr error
	select {
	case serveErr = <-serveErrCh:
	case <-ctx.Done():
	}

	if err := svc.Shutdown(shutdownTimeout); err != nil {
		fmt.Fprintf(stderr, "shutdown timeout: %v\n", err)
		if serveErr == nil {
			serveErr = err
		}
	}
	if serveErr != nil {
		fmt.Fprintf(stderr, "rpc server error: %v\n", serveErr)
		return 1
	}
	return 0
}

func envOrDefault(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

// envBoolDefault reads a boolean environment variable, keeping fallback when
// it is unset or not a recognized value.
func envBoolDefault(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func envOrDefaultBool(key string, fallback bool) bool {
	value, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envOrDefaultInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func validateModelEndpoint(name, rawURL, model string) error {
	base := strings.TrimSpace(rawURL)
	model = strings.TrimSpace(model)
	if base == "" {
		if model != "" {
			return fmt.Errorf("%s model requires %s-url", name, name)
		}
		return nil
	}
	if model == "" {
		return fmt.Errorf("%s-url requires %s-model", name, name)
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("invalid %s-url %q", name, rawURL)
	}
	return nil
}

func resolveBridge(name string) (string, desktop.Bridge, error) {
	normalized := strings.ToLower(strings.TrimSpace(name))
	switch normalized {
	case config.BridgeAuto:
		switch runtime.GOOS {
		case "windows":
			return resolveBridge(config.BridgeWindows)
		case "linux":
			return resolveBridge(config.BridgeLinux)
		case "darwin":
			return resolveBridge(config.BridgeMacOS)
		default:
			return "", nil, fmt.Errorf("%w: no automatic desktop bridge for %s", desktop.ErrUnsupportedPlatform, runtime.GOOS)
		}
	case config.BridgeMock:
		return config.BridgeMock, desktop.NewMockBridge(), nil
	case config.BridgeFixture:
		bridge, err := desktop.NewFixtureBridge()
		if err != nil {
			return "", nil, err
		}
		return config.BridgeFixture, bridge, nil
	case config.BridgeWindows:
		bridge, err := winbridge.New()
		if err != nil {
			return "", nil, err
		}
		return config.BridgeWindows, bridge, nil
	case config.BridgeLinux:
		bridge, err := linuxbridge.New()
		if err != nil {
			return "", nil, err
		}
		return config.BridgeLinux, bridge, nil
	case config.BridgeMacOS:
		bridge, err := macosbridge.New()
		if err != nil {
			return "", nil, err
		}
		return config.BridgeMacOS, bridge, nil
	default:
		return "", nil, fmt.Errorf("unknown bridge %q (want %q, %q, %q, %q, %q, or %q)", name, config.BridgeAuto, config.BridgeMock, config.BridgeFixture, config.BridgeWindows, config.BridgeLinux, config.BridgeMacOS)
	}
}

func runProbeDesktop(bridge desktop.Bridge, dataDir string, stdout, stderr io.Writer) int {
	ctx := context.Background()
	window, err := bridge.ActiveWindow(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "probe active window: %v\n", err)
		return 1
	}
	capture, err := bridge.Capture(ctx, desktop.CaptureRequest{WindowID: window.ID})
	if err != nil {
		fmt.Fprintf(stderr, "probe capture: %v\n", err)
		return 1
	}
	if capture.Window.ID == "" {
		capture.Window = window
	}

	runID := fmt.Sprintf("probe-%d", time.Now().UnixMilli())
	framesDir := filepath.Join(dataDir, "runs", runID, "frames")
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: framesDir})
	if err != nil {
		fmt.Fprintf(stderr, "probe frame store: %v\n", err)
		return 1
	}
	frame, err := frames.Save(store.FrameMeta{
		WindowID: capture.Window.ID,
		Scale:    capture.Window.DPIScale,
	}, capture.Image)
	if err != nil {
		fmt.Fprintf(stderr, "probe save frame: %v\n", err)
		return 1
	}

	payload := struct {
		Window desktop.WindowInfo `json:"window"`
		Frame  desktop.Frame      `json:"frame"`
	}{
		Window: capture.Window,
		Frame:  frame,
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		fmt.Fprintf(stderr, "probe output: %v\n", err)
		return 1
	}
	return 0
}

func buildServer(in io.Reader, out io.Writer, svc *service.Service) *rpc.Server {
	srv := rpc.NewServer(in, out)
	svc.SetLiveSink(func(ev live.Event) error {
		return srv.Notify(protocol.EventLiveEvent, ev)
	})
	rpcapi.Register(srv, svc)
	return srv
}
