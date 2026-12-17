package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

// Claude has no realtime audio API, so this adapter turns the live session
// into turn-based Messages API calls: typed text (or speech transcribed by a
// local Whisper, see claude_stt.go) plus the latest screen frame go in as a
// user turn, the reply streams back as output text, and tool_use blocks go
// through the sidecar's tool bridge like any other live tool call.

const (
	claudeDefaultModel = "claude-opus-5-5"
	claudeMaxTokens    = 16000
	// Screenshots pile up in the conversation; past this many the next user
	// turn starts a fresh conversation from a text summary of the old one.
	claudeMaxHistoryImages = 20
	claudeSummaryLines     = 40
	claudeSummaryLineRunes = 400
)

var claudeModelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

const claudeSystemSuffix = `

You are talking to the user through iCode Dive, a small bar on their desktop.
Each user turn is text they typed or speech transcribed on their computer, often
with a screenshot of their active window. Your replies are shown as text in the
bar: keep them short. Use the tools to act on the computer; every action goes
through the user's approval policy.`

const claudeDefaultInstructions = `You are iCode Dive, a desktop assistant that can see the user's active window and operate the computer with tools.`

// ClaudeAdapter implements live.Adapter on top of the Claude Messages API.
type ClaudeAdapter struct {
	// newSTT builds the speech-to-text engine for a session; nil disables voice.
	newSTT func() speechToText
}

func NewClaudeAdapter() *ClaudeAdapter {
	return &ClaudeAdapter{newSTT: whisperFromEnv}
}

func (a *ClaudeAdapter) Info() live.ProviderInfo {
	return live.ProviderInfo{
		ID:     "claude",
		Name:   "Claude",
		Region: "global",
		Models: []live.ModelInfo{
			{ID: claudeDefaultModel, Label: "Claude Opus 5.5", Default: true},
			{ID: "claude-sonnet-5-5", Label: "Claude Sonnet 5.5"},
			{ID: "claude-haiku-5-5", Label: "Claude Haiku 5.5"},
		},
		Capabilities: live.Capabilities{
			Transports:    []string{"https"},
			AudioInRates:  []int{sttSampleRate},
			AudioOut:      false,
			VideoMode:     live.VideoModeFrames,
			MaxFPS:        1,
			ToolCalling:   true,
			ParallelTools: true,
			VADModes:      []string{"local"},
			MaxContext:    1000000,
			KeepAlive:     "none",
		},
		DocsURL:      "https://platform.claude.com/docs",
		ConsoleURL:   "https://platform.claude.com/",
		Experimental: true,
	}
}

func (a *ClaudeAdapter) Open(ctx context.Context, cfg live.Config, sink live.Sink) (live.Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if sink == nil {
		return nil, fmt.Errorf("%w: sink is required", live.ErrInvalid)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = claudeDefaultModel
	}
	if !claudeModelPattern.MatchString(model) {
		return nil, fmt.Errorf("%w: invalid claude model %q", live.ErrInvalid, model)
	}
	// With no key the SDK falls back to ANTHROPIC_API_KEY or an `ant auth
	// login` profile.
	var opts []option.RequestOption
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		opts = append(opts, option.WithAPIKey(key))
	}
	if base := strings.TrimSpace(cfg.BaseURL); base != "" {
		opts = append(opts, option.WithBaseURL(base))
	}
	instructions := strings.TrimSpace(cfg.Instructions)
	if instructions == "" {
		instructions = claudeDefaultInstructions
	}

	sessCtx, cancel := context.WithCancel(ctx)
	s := &claudeSession{
		model:        model,
		client:       anthropic.NewClient(opts...),
		system:       instructions + claudeSystemSuffix,
		tools:        claudeTools(cfg),
		sink:         sink,
		ctx:          sessCtx,
		cancel:       cancel,
		pendingCalls: make(map[string]string),
		toolResults:  make(map[string]live.ToolResult),
		kick:         make(chan struct{}, 1),
		done:         make(chan struct{}),
	}
	if a.newSTT != nil {
		if stt := a.newSTT(); stt != nil {
			s.speech = newSpeechInput(sessCtx, stt, s.onTranscript, s.emit)
		}
	}
	go s.loop()
	return s, nil
}

func claudeTools(cfg live.Config) []anthropic.BetaToolUnionParam {
	out := make([]anthropic.BetaToolUnionParam, 0, len(cfg.Tools))
	for _, def := range cfg.Tools {
		schema := anthropic.BetaToolInputSchemaParam{ExtraFields: map[string]any{}}
		for key, value := range def.InputSchema {
			switch key {
			case "type", "$schema":
			case "properties":
				schema.Properties = value
			case "required":
				schema.Required = toStrings(value)
			default:
				schema.ExtraFields[key] = value
			}
		}
		if schema.Properties == nil {
			schema.Properties = map[string]any{}
		}
		tool := anthropic.BetaToolParam{
			Name:        def.Name,
			InputSchema: schema,
			// Tool inputs stream as they are generated; truncated or invalid
			// JSON is caught before a tool runs (see validToolInput).
			EagerInputStreaming: anthropic.Bool(true),
		}
		if def.Description != "" {
			tool.Description = anthropic.String(def.Description)
		}
		out = append(out, anthropic.BetaToolUnionParam{OfTool: &tool})
	}
	return out
}

func toStrings(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

type claudeSession struct {
	model  string
	client anthropic.Client
	system string
	tools  []anthropic.BetaToolUnionParam
	sink   live.Sink
	ctx    context.Context
	cancel context.CancelFunc
	speech *speechInput

	mu sync.Mutex
	// history only ever grows (and is replaced whole on a reset), so earlier
	// turns, thinking blocks included, are sent back unchanged.
	history       []anthropic.BetaMessageParam
	historyImages int
	// The next user message: tool results first, then text and images.
	outResults []anthropic.BetaContentBlockParamUnion
	outOther   []anthropic.BetaContentBlockParamUnion
	wantTurn   bool
	// Tool calls of the last reply still waiting for their results, by id.
	pendingCalls map[string]string
	callOrder    []string
	toolResults  map[string]live.ToolResult
	interrupted  bool
	busy         bool
	turnCancel   context.CancelFunc
	latestFrame  *live.ImageFrame
	sentFrame    string
	transcript   []string
	closed       bool
	speechWarned bool

	kick chan struct{}
	done chan struct{}
	once sync.Once
}

func (s *claudeSession) emit(ev live.Event) {
	if s.sink != nil {
		s.sink.Emit(ev)
	}
}

func (s *claudeSession) poke() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *claudeSession) loop() {
	defer close(s.done)
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.kick:
			for s.runTurn() {
			}
		}
	}
}

func (s *claudeSession) SendAudio(_ context.Context, frame live.AudioFrame) error {
	if len(frame.PCM) == 0 || len(frame.PCM)%2 != 0 {
		return fmt.Errorf("%w: invalid pcm frame", live.ErrInvalid)
	}
	if frame.SampleRate != 0 && frame.SampleRate != sttSampleRate {
		return fmt.Errorf("%w: claude voice input expects 16 kHz PCM", live.ErrUnsupported)
	}
	if s.speech == nil {
		s.mu.Lock()
		warned := s.speechWarned
		s.speechWarned = true
		s.mu.Unlock()
		if !warned {
			s.warnNoSpeech()
		}
		return nil
	}
	s.speech.Feed(frame.PCM)
	return nil
}

func (s *claudeSession) warnNoSpeech() {
	s.emit(live.Event{
		Type:      live.EventError,
		Code:      live.ErrorMedia,
		Message:   "Claude has no realtime voice: set ICODE_DIVE_WHISPER_BIN and ICODE_DIVE_WHISPER_MODEL to a local whisper.cpp, or type in the bar.",
		Retryable: true,
	})
}

func (s *claudeSession) SendFrame(_ context.Context, frame live.ImageFrame) error {
	if len(frame.JPEG) == 0 {
		return fmt.Errorf("%w: empty image frame", live.ErrInvalid)
	}
	copied := frame
	s.mu.Lock()
	s.latestFrame = &copied
	s.mu.Unlock()
	return nil
}

func (s *claudeSession) SendText(_ context.Context, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("%w: text is required", live.ErrInvalid)
	}
	s.addUserText(text)
	return nil
}

func (s *claudeSession) onTranscript(text string) {
	s.emit(live.Event{Type: live.EventInputTranscript, Role: "user", Text: text, Final: true})
	s.addUserText(text)
}

func (s *claudeSession) addUserText(text string) {
	s.mu.Lock()
	s.outOther = append(s.outOther, anthropic.NewBetaTextBlock(text))
	s.noteLocked("User: " + text)
	s.interrupted = false
	s.wantTurn = true
	s.mu.Unlock()
	s.poke()
}

func (s *claudeSession) SendToolResult(_ context.Context, result live.ToolResult) error {
	s.mu.Lock()
	name, ok := s.pendingCalls[result.CallID]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	if result.Name == "" {
		result.Name = name
	}
	s.toolResults[result.CallID] = result
	delete(s.pendingCalls, result.CallID)
	status := "ok"
	if !result.OK {
		status = "failed: " + result.Error
	}
	s.noteLocked(fmt.Sprintf("Tool %s %s %s", result.Name, status, result.Output))
	if len(s.pendingCalls) == 0 {
		blocks := make([]anthropic.BetaContentBlockParamUnion, 0, len(s.callOrder))
		for _, id := range s.callOrder {
			blocks = append(blocks, claudeToolResultBlock(s.toolResults[id]))
		}
		s.outResults = append(blocks, s.outResults...)
		s.callOrder = nil
		s.toolResults = make(map[string]live.ToolResult)
		if !s.interrupted {
			s.wantTurn = true
		}
	}
	s.mu.Unlock()
	s.poke()
	return nil
}

func claudeToolResultBlock(result live.ToolResult) anthropic.BetaContentBlockParamUnion {
	if result.OK {
		output := result.Output
		if strings.TrimSpace(output) == "" {
			output = "ok"
		}
		return anthropic.NewBetaToolResultBlock(result.CallID, output, false)
	}
	errText := strings.TrimSpace(result.Error)
	if errText == "" {
		errText = "tool failed"
	}
	if result.Output != "" {
		errText += "\n" + result.Output
	}
	return anthropic.NewBetaToolResultBlock(result.CallID, errText, true)
}

func (s *claudeSession) Interrupt(_ context.Context) error {
	s.mu.Lock()
	s.interrupted = true
	s.wantTurn = false
	cancel := s.turnCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (s *claudeSession) Close(ctx context.Context) error {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		s.cancel()
		if s.speech != nil {
			s.speech.Close()
		}
	})
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-s.done:
	case <-ctx.Done():
	}
	return nil
}

// noteLocked keeps a short plain-text log used to summarize the conversation
// when it is reset.
func (s *claudeSession) noteLocked(line string) {
	line = strings.Join(strings.Fields(line), " ")
	if runes := []rune(line); len(runes) > claudeSummaryLineRunes {
		line = string(runes[:claudeSummaryLineRunes]) + "…"
	}
	s.transcript = append(s.transcript, line)
	if len(s.transcript) > claudeSummaryLines {
		s.transcript = s.transcript[len(s.transcript)-claudeSummaryLines:]
	}
}

type claudeTurn struct {
	params  anthropic.BetaMessageNewParams
	user    anthropic.BetaMessageParam
	results []anthropic.BetaContentBlockParamUnion
	images  int
}

// runTurn sends one request if one is due. It reports whether it ran, so the
// loop can look again for input that arrived meanwhile.
func (s *claudeSession) runTurn() bool {
	s.mu.Lock()
	if s.closed || s.busy || !s.wantTurn || len(s.pendingCalls) > 0 ||
		(len(s.outResults) == 0 && len(s.outOther) == 0) {
		s.mu.Unlock()
		return false
	}
	turn := s.prepareTurnLocked()
	turnCtx, cancel := context.WithCancel(s.ctx)
	s.busy = true
	s.wantTurn = false
	s.turnCancel = cancel
	s.mu.Unlock()

	s.emit(live.Event{Type: live.EventState, State: live.StateThinking})
	message, err := s.stream(turnCtx, turn.params)
	interrupted := turnCtx.Err() != nil && s.ctx.Err() == nil
	cancel()

	s.mu.Lock()
	s.busy = false
	s.turnCancel = nil
	s.mu.Unlock()

	switch {
	case s.ctx.Err() != nil:
		return false
	case interrupted:
		s.keepResults(turn)
		s.emit(live.Event{Type: live.EventTurnEnd, Reason: "interrupted"})
	case err != nil:
		s.keepResults(turn)
		code, retryable, msg := classifyClaudeError(err)
		s.emit(live.Event{Type: live.EventError, Code: code, Message: msg, Retryable: retryable})
		if retryable {
			s.emit(live.Event{Type: live.EventTurnEnd, Reason: "error"})
		}
	default:
		s.finishTurn(turn, message)
	}
	return true
}

func (s *claudeSession) prepareTurnLocked() claudeTurn {
	if len(s.outResults) == 0 && s.historyImages > claudeMaxHistoryImages {
		s.resetLocked()
	}
	blocks := append([]anthropic.BetaContentBlockParamUnion{}, s.outResults...)
	blocks = append(blocks, s.outOther...)
	images := 0
	for _, block := range s.outOther {
		if block.OfImage != nil {
			images++
		}
	}
	if frame := s.latestFrame; frame != nil && frame.Hash != s.sentFrame {
		blocks = append(blocks, anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
			Data:      base64.StdEncoding.EncodeToString(frame.JPEG),
			MediaType: anthropic.BetaBase64ImageSourceMediaTypeImageJPEG,
		}))
		images++
		s.sentFrame = frame.Hash
	}
	turn := claudeTurn{
		user:    anthropic.NewBetaUserMessage(blocks...),
		results: s.outResults,
		images:  images,
	}
	s.outResults = nil
	s.outOther = nil

	messages := make([]anthropic.BetaMessageParam, 0, len(s.history)+1)
	messages = append(messages, s.history...)
	messages = append(messages, turn.user)
	turn.params = anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(s.model),
		MaxTokens: claudeMaxTokens,
		System:    []anthropic.BetaTextBlockParam{{Text: s.system}},
		Messages:  messages,
		Tools:     s.tools,
		// Effort defaults differ by model; this is an interactive assistant.
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortMedium},
		// Caches the tools, system prompt and conversation so far.
		CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
	}
	if claudeHasServerFallback(s.model) {
		// A request a safety classifier declines is answered by a fallback
		// model in the same call instead of stopping with a refusal.
		turn.params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		turn.params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}
	return turn
}

func claudeHasServerFallback(model string) bool {
	return !strings.Contains(model, "haiku")
}

// resetLocked starts a new conversation that opens with a summary of the old
// one, so screenshots do not pile up without bound.
func (s *claudeSession) resetLocked() {
	summary := "Earlier in this session (summary, screenshots omitted):\n" + strings.Join(s.transcript, "\n")
	s.history = nil
	s.historyImages = 0
	s.sentFrame = ""
	s.outOther = append([]anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(summary)}, s.outOther...)
}

// keepResults puts back the tool results of a turn that did not complete: the
// next request must still answer those tool calls. Text and screenshots of the
// failed or interrupted turn are dropped.
func (s *claudeSession) keepResults(turn claudeTurn) {
	if len(turn.results) == 0 {
		return
	}
	s.mu.Lock()
	s.outResults = append(append([]anthropic.BetaContentBlockParamUnion{}, turn.results...), s.outResults...)
	s.mu.Unlock()
}

func (s *claudeSession) stream(ctx context.Context, params anthropic.BetaMessageNewParams) (*anthropic.BetaMessage, error) {
	stream := s.client.Beta.Messages.NewStreaming(ctx, params)
	defer stream.Close()
	message := anthropic.BetaMessage{}
	for stream.Next() {
		event := stream.Current()
		if err := message.Accumulate(event); err != nil {
			return nil, err
		}
		if delta, ok := event.AsAny().(anthropic.BetaRawContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(anthropic.BetaTextDelta); ok && text.Text != "" {
				s.emit(live.Event{Type: live.EventOutputText, ItemID: message.ID, Delta: text.Text})
			}
		}
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	return &message, nil
}

func (s *claudeSession) finishTurn(turn claudeTurn, message *anthropic.BetaMessage) {
	var reply strings.Builder
	type call struct {
		id, name string
		input    json.RawMessage
	}
	var calls []call
	for _, block := range message.Content {
		switch variant := block.AsAny().(type) {
		case anthropic.BetaTextBlock:
			reply.WriteString(variant.Text)
		case anthropic.BetaToolUseBlock:
			calls = append(calls, call{id: variant.ID, name: variant.Name, input: json.RawMessage(variant.JSON.Input.Raw())})
		}
	}
	s.emit(live.Event{Type: live.EventUsage, Usage: &live.Usage{
		InputTokens:  int(message.Usage.InputTokens + message.Usage.CacheReadInputTokens + message.Usage.CacheCreationInputTokens),
		OutputTokens: int(message.Usage.OutputTokens),
		Images:       turn.images,
	}})

	switch message.StopReason {
	case anthropic.BetaStopReasonRefusal:
		s.keepResults(turn)
		s.emit(live.Event{Type: live.EventOutputText, ItemID: message.ID, Text: "Claude declined this request.", Final: true})
		s.emit(live.Event{Type: live.EventTurnEnd, Reason: "refusal"})
		return
	case anthropic.BetaStopReasonMaxTokens:
		if len(calls) > 0 {
			// A tool call may be cut off: run none of them.
			s.keepResults(turn)
			s.emit(live.Event{Type: live.EventError, Code: live.ErrorProtocol, Message: "Claude's reply was cut off before its action was complete.", Retryable: true})
			s.emit(live.Event{Type: live.EventTurnEnd, Reason: "max_tokens"})
			return
		}
	}

	s.mu.Lock()
	s.history = append(s.history, turn.user, message.ToParam())
	s.historyImages += turn.images
	if text := strings.TrimSpace(reply.String()); text != "" {
		s.noteLocked("Assistant: " + text)
	}
	for _, c := range calls {
		s.pendingCalls[c.id] = c.name
		s.callOrder = append(s.callOrder, c.id)
	}
	s.mu.Unlock()

	if text := strings.TrimSpace(reply.String()); text != "" {
		s.emit(live.Event{Type: live.EventOutputText, ItemID: message.ID, Text: text, Final: true})
	}
	for _, c := range calls {
		if !validToolInput(c.input) {
			// Answer it here; the bridge never sees a malformed call.
			_ = s.SendToolResult(context.Background(), live.ToolResult{
				CallID: c.id, Name: c.name, OK: false,
				Error: "INVALID_JSON: the tool input was not a complete JSON object; send the call again.",
			})
			continue
		}
		s.emit(live.Event{Type: live.EventToolCall, CallID: c.id, Name: c.name, Arguments: c.input})
	}
	if len(calls) == 0 {
		s.emit(live.Event{Type: live.EventTurnEnd, Reason: "completed"})
	}
}

func validToolInput(raw json.RawMessage) bool {
	var obj map[string]any
	return json.Unmarshal(raw, &obj) == nil
}

func classifyClaudeError(err error) (code string, retryable bool, message string) {
	message = sanitizeGeminiMessage(err.Error())
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.StatusCode == http.StatusUnauthorized, apiErr.StatusCode == http.StatusForbidden:
			return live.ErrorAuth, false, "Claude rejected the API key: " + message
		case apiErr.StatusCode == http.StatusTooManyRequests, apiErr.StatusCode == 529:
			return live.ErrorQuota, true, message
		case apiErr.StatusCode >= 500:
			return live.ErrorNetwork, true, message
		default:
			return live.ErrorProtocol, false, message
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return live.ErrorTimeout, true, message
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return live.ErrorNetwork, true, message
	}
	if strings.Contains(strings.ToLower(message), "api key") || strings.Contains(strings.ToLower(message), "credential") {
		return live.ErrorAuth, false, message
	}
	return live.ErrorNetwork, true, message
}
