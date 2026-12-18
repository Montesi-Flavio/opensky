package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

const (
	doubaoDefaultModel     = "1.3.0.0"
	doubaoDefaultEndpoint  = "wss://openspeech.bytedance.com/api/v3/realtime"
	doubaoDefaultVoice     = "zh_female_xiaohe_jupiter_bigtts"
	doubaoInputAudioRate   = 16000
	doubaoOutputAudioRate  = 24000
	doubaoHandshakeTimeout = 15 * time.Second
	doubaoWriteTimeout     = 5 * time.Second
	doubaoMaxMessageBytes  = 4 << 20
)

var doubaoModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// DoubaoAdapter implements live.Adapter for ByteDance Doubao-Seed-Realtime-1.0
// over its JSON Realtime WebSocket protocol.
type DoubaoAdapter struct{}

func NewDoubaoAdapter() *DoubaoAdapter { return &DoubaoAdapter{} }

func (a *DoubaoAdapter) Info() live.ProviderInfo {
	return live.ProviderInfo{
		ID:     "doubao",
		Name:   "Doubao-Seed-Realtime",
		Region: "cn-beijing",
		Models: []live.ModelInfo{
			{ID: doubaoDefaultModel, Label: "Doubao SeedRealtime 1.0", Default: true},
		},
		Capabilities: live.Capabilities{
			Transports:    []string{"websocket"},
			AudioInRates:  []int{doubaoInputAudioRate},
			AudioOut:      true,
			VideoMode:     live.VideoModeFrames,
			MaxFPS:        2,
			ToolCalling:   true,
			ParallelTools: true,
			VADModes:      []string{"server"},
			MaxContext:    65536,
			KeepAlive:     "mute",
		},
		DocsURL:    "https://docs.volcengine.com/docs/doubao-voice/end-to-end-real-time-voice-full-duplex-version?lang=zh",
		ConsoleURL: "https://console.volcengine.com/speech/new/setting/apikeys",
	}
}

func (a *DoubaoAdapter) Open(ctx context.Context, cfg live.Config, sink live.Sink) (live.Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if sink == nil {
		return nil, fmt.Errorf("%w: sink is required", live.ErrInvalid)
	}
	endpoint, err := doubaoEndpoint(cfg)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(cfg.APIKey)
	if key == "" {
		return nil, fmt.Errorf("%w: doubao api key is required", live.ErrInvalid)
	}
	headers := http.Header{}
	headers.Set("X-Api-Key", key)
	headers.Set("X-Api-Connect-Id", fmt.Sprintf("icode-dive-%d", time.Now().UnixNano()))
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = doubaoHandshakeTimeout
	conn, resp, err := dialer.DialContext(ctx, endpoint, headers)
	if err != nil {
		code := live.ErrorNetwork
		if resp != nil {
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			switch resp.StatusCode {
			case http.StatusUnauthorized, http.StatusForbidden:
				code = live.ErrorAuth
			case http.StatusTooManyRequests:
				code = live.ErrorQuota
			case http.StatusBadRequest, http.StatusNotFound:
				code = live.ErrorProtocol
			}
		} else {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				code = live.ErrorTimeout
			}
		}
		return nil, &live.OpenError{
			Code:      code,
			Message:   "doubao connect failed: " + doubaoSanitize(err.Error()),
			Retryable: code == live.ErrorNetwork || code == live.ErrorTimeout,
		}
	}
	conn.SetReadLimit(doubaoMaxMessageBytes)

	sessCtx, cancel := context.WithCancel(ctx)
	session := &doubaoSession{
		cfg:          cfg,
		ctx:          sessCtx,
		cancel:       cancel,
		conn:         conn,
		sink:         sink,
		pendingCalls: make(map[string]bool),
		toolResults:  make(map[string]live.ToolResult),
		closedCh:     make(chan struct{}),
		done:         make(chan struct{}),
	}
	if err := session.handshake(); err != nil {
		session.cancel()
		_ = conn.Close()
		return nil, err
	}
	go session.readLoop()
	return session, nil
}

func doubaoEndpoint(cfg live.Config) (string, error) {
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = doubaoDefaultModel
	}
	if !doubaoModelPattern.MatchString(model) {
		return "", fmt.Errorf("%w: invalid doubao model %q", live.ErrInvalid, model)
	}
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = doubaoDefaultEndpoint
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "ws" && parsed.Scheme != "wss") || parsed.Host == "" {
		return "", fmt.Errorf("%w: invalid doubao websocket URL", live.ErrInvalid)
	}
	if strings.Contains(base, "?") {
		return "", fmt.Errorf("%w: doubao base URL must not include a query string", live.ErrInvalid)
	}
	return base, nil
}

type doubaoSession struct {
	cfg    live.Config
	ctx    context.Context
	cancel context.CancelFunc
	conn   *websocket.Conn
	sink   live.Sink

	writeMu sync.Mutex
	closing atomic.Bool
	once    sync.Once
	done    chan struct{}

	closedOnce sync.Once
	closedCh   chan struct{}
	closedAt   time.Time

	imageSeq atomic.Uint64

	// readLoop-owned state
	activeResponse bool

	// tool batching (shared with SendToolResult)
	toolMu       sync.Mutex
	pendingCalls map[string]bool
	toolResults  map[string]live.ToolResult
	toolOrder    []string
}

type doubaoEnvelope struct {
	Type       string           `json:"type"`
	EventID    string           `json:"event_id,omitempty"`
	ItemID     string           `json:"item_id,omitempty"`
	QuestionID string           `json:"question_id,omitempty"`
	ResponseID string           `json:"response_id,omitempty"`
	Delta      string           `json:"delta,omitempty"`
	Text       string           `json:"text,omitempty"`
	Transcript string           `json:"transcript,omitempty"`
	CallID     string           `json:"call_id,omitempty"`
	Name       string           `json:"name,omitempty"`
	Arguments  string           `json:"arguments,omitempty"`
	Items      []doubaoCallItem `json:"items,omitempty"`
	Error      *doubaoError     `json:"error,omitempty"`
	Response   *doubaoResponse  `json:"response,omitempty"`
}

type doubaoCallItem struct {
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Type      string `json:"type,omitempty"`
}

type doubaoResponse struct {
	ID     string `json:"id,omitempty"`
	Status string `json:"status,omitempty"`
}

type doubaoError struct {
	Code    any    `json:"code,omitempty"`
	Type    string `json:"type,omitempty"`
	Message string `json:"message,omitempty"`
}

func doubaoVoice() string {
	if v := strings.TrimSpace(os.Getenv("ICODE_DIVE_DOUBAO_VOICE")); v != "" {
		return v
	}
	return doubaoDefaultVoice
}

func (s *doubaoSession) sessionCreate() map[string]any {
	model := strings.TrimSpace(s.cfg.Model)
	if model == "" {
		model = doubaoDefaultModel
	}
	tools := make([]map[string]any, 0, len(s.cfg.Tools))
	for _, tool := range s.cfg.Tools {
		parameters := tool.InputSchema
		if parameters == nil {
			parameters = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		tools = append(tools, map[string]any{
			"type":        "function",
			"name":        tool.Name,
			"description": tool.Description,
			"parameters":  parameters,
		})
	}
	instructions := strings.TrimSpace(s.cfg.Instructions)
	if instructions == "" {
		instructions = "You are iCode Dive, a voice-first computer-use harness."
	}
	video := map[string]any{"frame_format": "JPEG", "frame_rate": 2}
	if s.cfg.Video.Enabled && s.cfg.Video.FPS > 0 && s.cfg.Video.FPS < 2 {
		video["frame_rate"] = s.cfg.Video.FPS
	}
	return map[string]any{
		"type": "session.create",
		"session": map[string]any{
			"model":        model,
			"instructions": instructions,
			"audio": map[string]any{
				"input":  map[string]any{"format": map[string]any{"type": "pcm", "rate": doubaoInputAudioRate}},
				"output": map[string]any{"format": map[string]any{"type": "pcm_s16le", "rate": doubaoOutputAudioRate}, "voice": doubaoVoice()},
			},
			"tools": tools,
		},
		"extension": map[string]any{
			"video":  video,
			"asr":    map[string]any{},
			"tts":    map[string]any{},
			"dialog": map[string]any{},
		},
	}
}

func (s *doubaoSession) handshake() error {
	if err := s.writeJSON(s.sessionCreate()); err != nil {
		return &live.OpenError{Code: live.ErrorNetwork, Message: "doubao session.create failed: " + doubaoSanitize(err.Error())}
	}
	deadline := time.Now().Add(doubaoHandshakeTimeout)
	_ = s.conn.SetReadDeadline(deadline)
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			return doubaoReadError("handshake", err)
		}
		var env doubaoEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			return &live.OpenError{Code: live.ErrorProtocol, Message: "doubao invalid handshake JSON"}
		}
		switch env.Type {
		case "session.created":
			_ = s.conn.SetReadDeadline(time.Time{})
			return nil
		case "error":
			return doubaoOpenErrorFromEvent(env.Error)
		default:
			// ignore housekeeping events before session.created
		}
	}
}

func (s *doubaoSession) readLoop() {
	defer close(s.done)
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			if s.closing.Load() || s.ctx.Err() != nil {
				return
			}
			s.emit(live.Event{
				Type:      live.EventError,
				Code:      live.ErrorNetwork,
				Message:   "doubao connection closed: " + doubaoSanitize(err.Error()),
				Retryable: false,
			})
			return
		}
		s.handleEventData(data)
	}
}

func (s *doubaoSession) handleEventData(data []byte) {
	var env doubaoEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		s.emit(live.Event{Type: live.EventError, Code: live.ErrorProtocol, Message: "doubao returned invalid event"})
		return
	}
	switch env.Type {
	case "response.created":
		s.activeResponse = true
	case "conversation.item.input_audio_transcription.delta":
		text := firstNonEmpty(env.Delta, env.Transcript, env.Text)
		if text != "" {
			s.emit(live.Event{Type: live.EventInputTranscript, ItemID: firstNonEmpty(env.ItemID, env.QuestionID), Role: "user", Delta: text, Text: text, Final: false})
		}
	case "conversation.item.input_audio_transcription.completed":
		s.emit(live.Event{Type: live.EventInputTranscript, ItemID: firstNonEmpty(env.ItemID, env.QuestionID), Role: "user", Text: firstNonEmpty(env.Transcript, env.Text, env.Delta), Final: true})
	case "response.output_text.delta":
		if env.Delta != "" {
			s.emit(live.Event{Type: live.EventOutputText, ItemID: firstNonEmpty(env.ItemID, env.ResponseID, env.QuestionID), Delta: env.Delta})
		}
	case "response.output_text.done":
		s.emit(live.Event{Type: live.EventOutputText, ItemID: firstNonEmpty(env.ItemID, env.ResponseID, env.QuestionID), Text: firstNonEmpty(env.Text, env.Transcript, env.Delta), Final: true})
	case "response.output_audio.delta":
		if s.cfg.OutputAudio && env.Delta != "" {
			if pcm, err := base64.StdEncoding.DecodeString(env.Delta); err == nil && len(pcm) > 0 {
				s.emit(live.Event{Type: live.EventOutputAudio, ItemID: firstNonEmpty(env.ItemID, env.ResponseID, env.QuestionID), PCM: pcm, SampleRate: doubaoOutputAudioRate, Final: false})
			}
		}
	case "response.output_audio.done":
		if s.cfg.OutputAudio {
			s.emit(live.Event{Type: live.EventOutputAudio, ItemID: firstNonEmpty(env.ItemID, env.ResponseID, env.QuestionID), SampleRate: doubaoOutputAudioRate, Final: true})
		}
	case "response.function_call_arguments.done":
		calls := env.Items
		if len(calls) == 0 && env.CallID != "" {
			calls = []doubaoCallItem{{CallID: env.CallID, Name: env.Name, Arguments: env.Arguments}}
		}
		s.toolMu.Lock()
		for _, call := range calls {
			if strings.TrimSpace(call.CallID) == "" {
				continue
			}
			s.pendingCalls[call.CallID] = true
		}
		s.toolMu.Unlock()
		for _, call := range calls {
			if strings.TrimSpace(call.CallID) == "" {
				continue
			}
			args := json.RawMessage(strings.TrimSpace(call.Arguments))
			if len(args) == 0 {
				args = json.RawMessage("{}")
			} else if !json.Valid(args) {
				quoted, _ := json.Marshal(call.Arguments)
				args = json.RawMessage(quoted)
			}
			s.emit(live.Event{
				Type:      live.EventToolCall,
				ItemID:    firstNonEmpty(env.ItemID, env.ResponseID, env.QuestionID),
				CallID:    call.CallID,
				Name:      call.Name,
				Arguments: args,
			})
		}
	case "response.done":
		if s.activeResponse {
			s.activeResponse = false
			reason := "completed"
			if env.Response != nil && env.Response.Status != "" && env.Response.Status != "completed" {
				reason = env.Response.Status
			}
			s.emit(live.Event{Type: live.EventTurnEnd, Reason: reason})
		}
	case "response.canceled":
		if s.activeResponse {
			s.activeResponse = false
			s.emit(live.Event{Type: live.EventTurnEnd, Reason: "cancelled"})
		}
	case "session.closed":
		s.signalClosed()
	case "error":
		code, retryable, message := classifyDoubaoError(env.Error)
		s.emit(live.Event{Type: live.EventError, Code: code, Message: message, Retryable: retryable})
	default:
		// housekeeping events: session.*, input_audio_buffer.*, output_audio.started, usage etc.
	}
}

func (s *doubaoSession) signalClosed() {
	s.closedOnce.Do(func() {
		s.closedAt = time.Now()
		close(s.closedCh)
	})
}

func (s *doubaoSession) writeJSON(v any) error {
	if s.closing.Load() {
		return live.ErrClosed
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal doubao event: %w", err)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.closing.Load() {
		return live.ErrClosed
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(doubaoWriteTimeout))
	if err := s.conn.WriteMessage(websocket.TextMessage, data); err != nil {
		return fmt.Errorf("write doubao event: %w", err)
	}
	return nil
}

func (s *doubaoSession) writeJSONUnchecked(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(doubaoWriteTimeout))
	return s.conn.WriteMessage(websocket.TextMessage, data)
}

func (s *doubaoSession) SendAudio(_ context.Context, frame live.AudioFrame) error {
	if len(frame.PCM) == 0 || len(frame.PCM)%2 != 0 {
		return fmt.Errorf("%w: invalid pcm frame", live.ErrInvalid)
	}
	if frame.SampleRate != 0 && frame.SampleRate != doubaoInputAudioRate {
		return fmt.Errorf("%w: doubao expects 16 kHz PCM input", live.ErrUnsupported)
	}
	return s.writeJSON(map[string]any{
		"type":  "input_audio_buffer.append",
		"audio": base64.StdEncoding.EncodeToString(frame.PCM),
	})
}

func (s *doubaoSession) SendFrame(_ context.Context, frame live.ImageFrame) error {
	if len(frame.JPEG) == 0 {
		return fmt.Errorf("%w: empty image frame", live.ErrInvalid)
	}
	seq := s.imageSeq.Add(1)
	id := fmt.Sprintf("img_%d", seq)
	return s.writeJSON(map[string]any{
		"type":     "input_image_buffer.append",
		"event_id": id,
		"frame_id": id,
		"image":    base64.StdEncoding.EncodeToString(frame.JPEG),
	})
}

func (s *doubaoSession) SendText(_ context.Context, text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%w: text is required", live.ErrInvalid)
	}
	return fmt.Errorf("%w: Doubao-Seed-Realtime-1.0 does not support typed text turns", live.ErrUnsupported)
}

func (s *doubaoSession) SendToolResult(ctx context.Context, result live.ToolResult) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	output := result.Output
	if strings.TrimSpace(result.ResultJSON) != "" {
		output = result.ResultJSON
	} else if !result.OK && strings.TrimSpace(result.Error) != "" {
		output = result.Error
	}
	if strings.TrimSpace(output) == "" {
		output = "{}"
	}
	if strings.TrimSpace(result.CallID) == "" {
		return fmt.Errorf("%w: tool result requires callId", live.ErrInvalid)
	}

	s.toolMu.Lock()
	if _, ok := s.pendingCalls[result.CallID]; !ok {
		if _, seen := s.toolResults[result.CallID]; !seen {
			s.toolOrder = append(s.toolOrder, result.CallID)
		}
	}
	if _, seen := s.toolResults[result.CallID]; !seen {
		// only append to order if not already recorded
	}
	s.toolResults[result.CallID] = live.ToolResult{
		CallID: result.CallID,
		Name:   result.Name,
		OK:     result.OK,
		Output: output,
	}
	delete(s.pendingCalls, result.CallID)
	if len(s.pendingCalls) > 0 {
		s.toolMu.Unlock()
		return nil
	}
	// All known calls in the batch have results; send them together.
	items := make([]map[string]any, 0, len(s.toolResults))
	seen := make(map[string]bool)
	for _, id := range s.toolOrder {
		if seen[id] {
			continue
		}
		tr, ok := s.toolResults[id]
		if !ok {
			continue
		}
		seen[id] = true
		items = append(items, map[string]any{
			"call_id": id,
			"role":    "tool",
			"content": []any{map[string]any{"type": "input_text", "text": tr.Output}},
		})
	}
	// Include any results not in order (defensive).
	for id, tr := range s.toolResults {
		if seen[id] {
			continue
		}
		items = append(items, map[string]any{
			"call_id": id,
			"role":    "tool",
			"content": []any{map[string]any{"type": "input_text", "text": tr.Output}},
		})
	}
	s.toolResults = make(map[string]live.ToolResult)
	s.toolOrder = nil
	s.toolMu.Unlock()

	return s.writeJSON(map[string]any{
		"type":  "conversation.item.create",
		"items": items,
	})
}

func (s *doubaoSession) Interrupt(_ context.Context) error {
	return s.writeJSON(map[string]any{"type": "response.cancel"})
}

func (s *doubaoSession) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.once.Do(func() {
		s.closing.Store(true)
		_ = s.writeJSONUnchecked(map[string]any{"type": "session.close"})
		wait := time.NewTimer(1200 * time.Millisecond)
		defer wait.Stop()
		select {
		case <-s.closedCh:
		case <-ctx.Done():
		case <-wait.C:
		case <-s.done:
		}
		s.cancel()
		_ = s.conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(time.Second),
		)
		_ = s.conn.Close()
	})
	select {
	case <-s.done:
	case <-ctx.Done():
	case <-time.After(1500 * time.Millisecond):
	}
	return nil
}

func (s *doubaoSession) emit(ev live.Event) {
	if s.sink != nil {
		s.sink.Emit(ev)
	}
}

func doubaoReadError(stage string, err error) error {
	code := live.ErrorNetwork
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		code = live.ErrorTimeout
	}
	return &live.OpenError{
		Code:      code,
		Message:   fmt.Sprintf("doubao %s failed: %s", stage, doubaoSanitize(err.Error())),
		Retryable: code == live.ErrorNetwork || code == live.ErrorTimeout,
	}
}

func doubaoOpenErrorFromEvent(err *doubaoError) error {
	code, retryable, message := classifyDoubaoError(err)
	return &live.OpenError{Code: code, Message: message, Retryable: retryable}
}

func doubaoErrorCodeString(code any) string {
	switch v := code.(type) {
	case string:
		return v
	case float64:
		return fmt.Sprintf("%.0f", v)
	default:
		return ""
	}
}

func classifyDoubaoError(err *doubaoError) (code string, retryable bool, message string) {
	if err == nil {
		return live.ErrorProtocol, false, "doubao error"
	}
	codeStr := doubaoErrorCodeString(err.Code)
	raw := strings.ToLower(strings.Join([]string{codeStr, err.Type, err.Message}, " "))
	msg := strings.TrimSpace(err.Message)
	if msg == "" {
		msg = strings.TrimSpace(err.Type)
	}
	if msg == "" {
		msg = "doubao request failed"
	}
	if codeStr != "" {
		msg = codeStr + ": " + msg
	}
	msg = doubaoSanitize(msg)
	switch {
	case strings.Contains(raw, "auth"), strings.Contains(raw, "401"), strings.Contains(raw, "403"), strings.Contains(raw, "forbidden"), strings.Contains(raw, "api key"), strings.Contains(raw, "api-key"):
		return live.ErrorAuth, false, msg
	case strings.Contains(raw, "quota"), strings.Contains(raw, "rate"), strings.Contains(raw, "429"), strings.Contains(raw, "concurrent"):
		return live.ErrorQuota, true, msg
	case strings.Contains(raw, "timeout"), strings.Contains(raw, "504"), strings.Contains(raw, "stream recv timeout"), strings.Contains(raw, "50000000"):
		return live.ErrorTimeout, true, msg
	default:
		return live.ErrorProtocol, false, msg
	}
}

func doubaoSanitize(message string) string {
	message = strings.Join(strings.Fields(strings.TrimSpace(message)), " ")
	runes := []rune(message)
	if len(runes) > 512 {
		message = string(runes[:512])
	}
	return message
}
