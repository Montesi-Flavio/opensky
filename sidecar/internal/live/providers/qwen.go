package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

const (
	qwenDefaultModel     = "qwen3.8-omni-flash-realtime"
	qwenBeijingHost      = "cn-beijing.maas.aliyuncs.com"
	qwenSingaporeHost    = "ap-southeast-1.maas.aliyuncs.com"
	qwenHandshakeTimeout = 15 * time.Second
	qwenWriteTimeout     = 5 * time.Second
	qwenMaxMessageBytes  = 2 << 20
	qwenOutputAudioRate  = 24000
	qwenInputAudioRate   = 16000
	qwenSilenceFrameSize = 640 // 20 ms of 16 kHz mono PCM16
	qwenCommitTimeout    = 3 * time.Second
)

var qwenWorkspacePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)
var qwenModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// QwenAdapter implements live.Adapter for Alibaba Qwen-Omni-Realtime over its
// native WebSocket event protocol.
type QwenAdapter struct{}

func NewQwenAdapter() *QwenAdapter { return &QwenAdapter{} }

func (a *QwenAdapter) Info() live.ProviderInfo {
	return live.ProviderInfo{
		ID:     "qwen",
		Name:   "Qwen-Omni-Realtime",
		Region: "cn",
		Models: []live.ModelInfo{
			{ID: qwenDefaultModel, Label: "Qwen3.8 Omni Flash Realtime", Default: true},
			{ID: "qwen3.5-omni-plus-realtime", Label: "Qwen3.5 Omni Plus Realtime"},
			{ID: "qwen3.5-omni-flash-realtime", Label: "Qwen3.5 Omni Flash Realtime"},
		},
		Capabilities: live.Capabilities{
			Transports:   []string{"websocket"},
			AudioInRates: []int{qwenInputAudioRate},
			AudioOut:     true,
			VideoMode:    live.VideoModeFrames,
			MaxFPS:       1,
			ToolCalling:  true,
			VADModes:     []string{"server"},
			KeepAlive:    "none",
		},
		DocsURL:    "https://help.aliyun.com/zh/model-studio/omni-realtime-websocket-access",
		ConsoleURL: "https://bailian.console.aliyun.com/",
	}
}

func (a *QwenAdapter) Open(ctx context.Context, cfg live.Config, sink live.Sink) (live.Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if sink == nil {
		return nil, fmt.Errorf("%w: sink is required", live.ErrInvalid)
	}
	endpoint, err := qwenEndpoint(cfg)
	if err != nil {
		return nil, err
	}

	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = qwenHandshakeTimeout
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
	headers.Set("User-Agent", "icode-dive/0.1")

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
			Message:   "qwen connect failed: " + sanitizeQwenMessage(err.Error()),
			Retryable: code == live.ErrorNetwork || code == live.ErrorTimeout,
		}
	}
	conn.SetReadLimit(qwenMaxMessageBytes)

	sessCtx, cancel := context.WithCancel(ctx)
	session := &qwenSession{
		cfg:        cfg,
		ctx:        sessCtx,
		cancel:     cancel,
		conn:       conn,
		sink:       sink,
		toolNames:  make(map[string]string),
		manualMode: isQwenManualVAD(cfg.VADMode),
		commitAck:  make(chan struct{}, 1),
		done:       make(chan struct{}),
	}

	watchStop := context.AfterFunc(sessCtx, func() {
		_ = conn.Close()
	})
	handshakeErr := session.handshake()
	watchStop()
	if handshakeErr != nil {
		session.cancel()
		_ = conn.Close()
		return nil, handshakeErr
	}

	go session.readLoop()
	return session, nil
}

func qwenEndpoint(cfg live.Config) (string, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return "", fmt.Errorf("%w: qwen api key is required", live.ErrInvalid)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = qwenDefaultModel
	}
	if !qwenModelPattern.MatchString(model) {
		return "", fmt.Errorf("%w: invalid qwen model %q", live.ErrInvalid, model)
	}

	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		workspace := strings.TrimSpace(cfg.WorkspaceID)
		if workspace == "" {
			return "", fmt.Errorf("%w: qwen workspaceId is required", live.ErrInvalid)
		}
		if !qwenWorkspacePattern.MatchString(workspace) {
			return "", fmt.Errorf("%w: invalid qwen workspaceId", live.ErrInvalid)
		}
		host, err := qwenHost(cfg.Region)
		if err != nil {
			return "", err
		}
		base = fmt.Sprintf("wss://%s.%s/api-ws/v1/realtime", workspace, host)
	} else {
		parsed, err := url.Parse(base)
		if err != nil || (parsed.Scheme != "ws" && parsed.Scheme != "wss") || parsed.Host == "" {
			return "", fmt.Errorf("%w: invalid qwen websocket base URL", live.ErrInvalid)
		}
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "model=" + url.QueryEscape(model), nil
}

// QwenCompatibleBaseURL returns the OpenAI-compatible base URL for a
// DashScope workspace and region.
func QwenCompatibleBaseURL(region, workspace string) (string, error) {
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		return "", fmt.Errorf("%w: qwen workspaceId is required", live.ErrInvalid)
	}
	if !qwenWorkspacePattern.MatchString(workspace) {
		return "", fmt.Errorf("%w: invalid qwen workspaceId", live.ErrInvalid)
	}
	host, err := qwenHost(region)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("https://%s.%s/compatible-mode/v1", workspace, host), nil
}

func qwenHost(region string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(region)) {
	case "", "cn", "cn-beijing", "beijing", "china":
		return qwenBeijingHost, nil
	case "cn-singapore", "singapore", "ap-southeast-1", "intl":
		return qwenSingaporeHost, nil
	default:
		return "", fmt.Errorf("%w: unsupported qwen region %q", live.ErrInvalid, region)
	}
}

type qwenSession struct {
	cfg    live.Config
	ctx    context.Context
	cancel context.CancelFunc
	conn   *websocket.Conn
	sink   live.Sink

	toolNames        map[string]string
	pendingToolCalls []live.Event
	manualMode       bool
	imageSeq         atomic.Uint64
	committedSeq     atomic.Uint64
	commitAck        chan struct{}

	writeMu sync.Mutex
	closing atomic.Bool
	once    sync.Once
	done    chan struct{}
}

type qwenEnvelope struct {
	Type       string          `json:"type"`
	EventID    string          `json:"event_id,omitempty"`
	ItemID     string          `json:"item_id,omitempty"`
	CallID     string          `json:"call_id,omitempty"`
	Name       string          `json:"name,omitempty"`
	Delta      string          `json:"delta,omitempty"`
	Transcript string          `json:"transcript,omitempty"`
	Text       string          `json:"text,omitempty"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	Error      *qwenError      `json:"error,omitempty"`
	Response   *qwenResponse   `json:"response,omitempty"`
	Item       *qwenItem       `json:"item,omitempty"`
	Part       json.RawMessage `json:"part,omitempty"`
}

type qwenResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type qwenItem struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	CallID string `json:"call_id"`
}

type qwenError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Param   string `json:"param"`
}

func (s *qwenSession) handshake() error {
	created := false
	for !created {
		env, err := s.readEnvelope(time.Now().Add(qwenHandshakeTimeout))
		if err != nil {
			return qwenReadError("handshake", err)
		}
		switch env.Type {
		case "session.created":
			created = true
		case "error":
			return qwenOpenErrorFromEvent(env.Error)
		default:
			// Ignore unrelated events that arrive before session.created.
		}
	}

	if err := s.sendJSON(qwenSessionUpdate(s.cfg)); err != nil {
		return &live.OpenError{Code: live.ErrorNetwork, Message: "qwen session.update failed: " + sanitizeQwenMessage(err.Error())}
	}
	for {
		env, err := s.readEnvelope(time.Now().Add(qwenHandshakeTimeout))
		if err != nil {
			return qwenReadError("handshake", err)
		}
		switch env.Type {
		case "session.updated":
			_ = s.conn.SetReadDeadline(time.Time{})
			return nil
		case "error":
			return qwenOpenErrorFromEvent(env.Error)
		default:
			// Some servers may emit session.created/resource events; wait for updated.
		}
	}
}

func isQwenManualVAD(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "manual", "none":
		return true
	default:
		return false
	}
}

func qwenSessionUpdate(cfg live.Config) map[string]any {
	session := map[string]any{}
	modalities := []string{"text"}
	if cfg.OutputAudio {
		modalities = []string{"text", "audio"}
		session["voice"] = "Tina"
		session["output_audio_config"] = map[string]any{"type": "pcm", "sample_rate": qwenOutputAudioRate}
	}
	session["modalities"] = modalities
	if strings.TrimSpace(cfg.Instructions) != "" {
		session["instructions"] = cfg.Instructions
	}
	switch strings.ToLower(strings.TrimSpace(cfg.VADMode)) {
	case "manual", "none":
		session["turn_detection"] = nil
	default:
		session["turn_detection"] = map[string]any{"type": "server_vad"}
	}
	if len(cfg.Tools) > 0 {
		tools := make([]map[string]any, 0, len(cfg.Tools))
		for _, tool := range cfg.Tools {
			parameters := tool.InputSchema
			if parameters == nil {
				parameters = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        tool.Name,
					"description": tool.Description,
					"parameters":  parameters,
				},
			})
		}
		session["tools"] = tools
	}
	return map[string]any{"type": "session.update", "session": session}
}

func (s *qwenSession) readEnvelope(deadline time.Time) (qwenEnvelope, error) {
	_ = s.conn.SetReadDeadline(deadline)
	_, data, err := s.conn.ReadMessage()
	if err != nil {
		return qwenEnvelope{}, err
	}
	var env qwenEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return qwenEnvelope{}, &qwenJSONError{err: err}
	}
	return env, nil
}

type qwenJSONError struct{ err error }

func (e *qwenJSONError) Error() string { return "invalid qwen event JSON: " + e.err.Error() }
func (e *qwenJSONError) Unwrap() error { return e.err }

func qwenReadError(stage string, err error) error {
	var jsonErr *qwenJSONError
	if errors.As(err, &jsonErr) {
		return &live.OpenError{Code: live.ErrorProtocol, Message: jsonErr.Error()}
	}
	code := live.ErrorNetwork
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		code = live.ErrorTimeout
	}
	return &live.OpenError{
		Code:      code,
		Message:   fmt.Sprintf("qwen %s failed: %s", stage, sanitizeQwenMessage(err.Error())),
		Retryable: code == live.ErrorNetwork || code == live.ErrorTimeout,
	}
}

func qwenOpenErrorFromEvent(qwenErr *qwenError) error {
	code, retryable, message := classifyQwenError(qwenErr)
	return &live.OpenError{Code: code, Message: message, Retryable: retryable}
}

func classifyQwenError(qwenErr *qwenError) (code string, retryable bool, message string) {
	if qwenErr == nil {
		return live.ErrorProtocol, false, "qwen error"
	}
	raw := strings.ToLower(strings.Join([]string{qwenErr.Type, qwenErr.Code, qwenErr.Message}, " "))
	switch {
	case strings.Contains(raw, "auth"),
		strings.Contains(raw, "invalid_api_key"),
		strings.Contains(raw, "unauthorized"),
		strings.Contains(raw, "forbidden"),
		strings.Contains(raw, "permission"),
		strings.Contains(raw, "401"),
		strings.Contains(raw, "403"):
		return live.ErrorAuth, false, qwenErrorMessage(qwenErr)
	case strings.Contains(raw, "quota"),
		strings.Contains(raw, "rate"),
		strings.Contains(raw, "limit"),
		strings.Contains(raw, "429"):
		return live.ErrorQuota, true, qwenErrorMessage(qwenErr)
	case strings.Contains(raw, "timeout"), strings.Contains(raw, "504"):
		return live.ErrorTimeout, true, qwenErrorMessage(qwenErr)
	default:
		return live.ErrorProtocol, false, qwenErrorMessage(qwenErr)
	}
}

func qwenErrorMessage(qwenErr *qwenError) string {
	if qwenErr == nil {
		return "qwen error"
	}
	msg := strings.TrimSpace(qwenErr.Message)
	if msg == "" {
		msg = strings.TrimSpace(qwenErr.Code)
	}
	if msg == "" {
		msg = strings.TrimSpace(qwenErr.Type)
	}
	if msg == "" {
		msg = "qwen request failed"
	}
	return sanitizeQwenMessage(msg)
}

func sanitizeQwenMessage(message string) string {
	message = strings.Join(strings.Fields(strings.TrimSpace(message)), " ")
	runes := []rune(message)
	if len(runes) > 512 {
		message = string(runes[:512])
	}
	return message
}

func (s *qwenSession) readLoop() {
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
				Message:   "qwen connection closed: " + sanitizeQwenMessage(err.Error()),
				Retryable: false,
			})
			return
		}
		s.handleEventData(data)
	}
}

func (s *qwenSession) handleEventData(data []byte) {
	var env qwenEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		s.emit(live.Event{
			Type:      live.EventError,
			Code:      live.ErrorProtocol,
			Message:   "qwen returned an invalid event",
			Retryable: false,
		})
		return
	}
	switch env.Type {
	case "conversation.item.input_audio_transcription.delta":
		text := firstNonEmpty(env.Delta, env.Transcript, env.Text)
		if text != "" {
			s.emit(live.Event{
				Type:   live.EventInputTranscript,
				ItemID: env.ItemID,
				Role:   "user",
				Delta:  text,
				Text:   text,
				Final:  false,
			})
		}
	case "conversation.item.input_audio_transcription.completed":
		s.emit(live.Event{
			Type:   live.EventInputTranscript,
			ItemID: env.ItemID,
			Role:   "user",
			Text:   firstNonEmpty(env.Transcript, env.Text),
			Final:  true,
		})
	case "response.text.delta", "response.output_text.delta":
		if env.Delta != "" {
			s.emit(live.Event{Type: live.EventOutputText, ItemID: env.ItemID, Delta: env.Delta})
		}
	case "response.text.done", "response.output_text.done":
		s.emit(live.Event{
			Type:   live.EventOutputText,
			ItemID: env.ItemID,
			Text:   firstNonEmpty(env.Text, env.Transcript, env.Delta),
			Final:  true,
		})
	case "response.audio_transcript.delta":
		if s.cfg.OutputAudio && env.Delta != "" {
			s.emit(live.Event{Type: live.EventOutputText, ItemID: env.ItemID, Delta: env.Delta})
		}
	case "response.audio_transcript.done":
		if s.cfg.OutputAudio {
			s.emit(live.Event{
				Type:   live.EventOutputText,
				ItemID: env.ItemID,
				Text:   firstNonEmpty(env.Transcript, env.Text),
				Final:  true,
			})
		}
	case "response.audio.delta", "response.output_audio.delta":
		if s.cfg.OutputAudio && env.Delta != "" {
			if pcm, err := base64.StdEncoding.DecodeString(env.Delta); err == nil && len(pcm) > 0 {
				s.emit(live.Event{
					Type:       live.EventOutputAudio,
					ItemID:     env.ItemID,
					PCM:        pcm,
					SampleRate: qwenOutputAudioRate,
					Final:      false,
				})
			}
		}
	case "response.audio.done", "response.output_audio.done":
		if s.cfg.OutputAudio {
			s.emit(live.Event{
				Type:       live.EventOutputAudio,
				ItemID:     env.ItemID,
				SampleRate: qwenOutputAudioRate,
				Final:      true,
			})
		}
	case "response.output_item.added", "response.output_item.done":
		if env.Item != nil {
			name := env.Item.Name
			if name == "" && env.Name != "" {
				name = env.Name
			}
			if name != "" {
				if env.Item.CallID != "" {
					s.toolNames[env.Item.CallID] = name
				}
				if env.Item.ID != "" {
					s.toolNames[env.Item.ID] = name
				}
			}
		}
	case "response.function_call_arguments.done":
		name := env.Name
		if name == "" && env.CallID != "" {
			name = s.toolNames[env.CallID]
		}
		if name == "" && env.ItemID != "" {
			name = s.toolNames[env.ItemID]
		}
		args := qwenToolArguments(env.Arguments)
		if len(args) == 0 || args[0] != '{' {
			log.Printf(
				"qwen tool arguments are not an object: call_id=%s name=%s raw=%q normalized=%q",
				env.CallID,
				name,
				truncateForLog(string(env.Arguments), 600),
				truncateForLog(string(args), 600),
			)
		}
		// Wait for response.done before executing the tool: Qwen can stream
		// text/audio alongside the function call, and returning function_call_output
		// before the response completes can be rejected as an unknown call id.
		s.pendingToolCalls = append(s.pendingToolCalls, live.Event{
			Type:      live.EventToolCall,
			ItemID:    env.ItemID,
			CallID:    env.CallID,
			Name:      name,
			Arguments: args,
		})
	case "input_audio_buffer.committed", "input_audio_buffer.cleared":
		select {
		case s.commitAck <- struct{}{}:
		default:
		}
	case "response.done":
		reason := "completed"
		if env.Response != nil && env.Response.Status != "" && env.Response.Status != "completed" {
			reason = env.Response.Status
		}
		for _, call := range s.pendingToolCalls {
			s.emit(call)
		}
		s.pendingToolCalls = nil
		s.emit(live.Event{Type: live.EventTurnEnd, Reason: reason})
	case "error":
		if env.Error != nil {
			log.Printf(
				"qwen error event: type=%s code=%s param=%s message=%q",
				env.Error.Type,
				env.Error.Code,
				env.Error.Param,
				truncateForLog(env.Error.Message, 600),
			)
		}
		code, retryable, message := classifyQwenError(env.Error)
		s.emit(live.Event{
			Type:      live.EventError,
			Code:      code,
			Message:   message,
			Retryable: retryable,
		})
	default:
		// session.*, response.output_item.*, conversation.item.*, speech_* etc.
		// are protocol housekeeping events for P1.
	}
}

func (s *qwenSession) sendJSON(v any) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal qwen event: %w", err)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.closing.Load() {
		return live.ErrClosed
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(qwenWriteTimeout))
	if err := s.conn.WriteMessage(websocket.TextMessage, data); err != nil {
		return fmt.Errorf("write qwen event: %w", err)
	}
	return nil
}

func (s *qwenSession) SendAudio(_ context.Context, frame live.AudioFrame) error {
	if len(frame.PCM) == 0 || len(frame.PCM)%2 != 0 {
		return fmt.Errorf("%w: invalid pcm frame", live.ErrInvalid)
	}
	if frame.SampleRate != 0 && frame.SampleRate != qwenInputAudioRate {
		return fmt.Errorf("%w: qwen expects 16 kHz PCM input", live.ErrUnsupported)
	}
	return s.sendPCM(frame.PCM)
}

func (s *qwenSession) sendPCM(pcm []byte) error {
	return s.sendJSON(map[string]any{
		"type":  "input_audio_buffer.append",
		"audio": base64.StdEncoding.EncodeToString(pcm),
	})
}

func (s *qwenSession) SendFrame(_ context.Context, frame live.ImageFrame) error {
	if len(frame.JPEG) == 0 {
		return fmt.Errorf("%w: empty image frame", live.ErrInvalid)
	}
	encoded := base64.StdEncoding.EncodeToString(frame.JPEG)
	if len(encoded) > 256*1024 {
		return fmt.Errorf("%w: qwen image frame exceeds the 256KB base64 limit", live.ErrInvalid)
	}
	// Qwen anchors images to the audio timeline and requires an audio append
	// in the current input buffer before each image. Server VAD can commit and
	// clear the buffer between frames (and text-only sessions have no mic
	// stream), so always prepend a short silent frame before the image.
	if err := s.sendPCM(make([]byte, qwenSilenceFrameSize)); err != nil {
		return err
	}
	if err := s.sendJSON(map[string]any{
		"type":  "input_image_buffer.append",
		"image": encoded,
	}); err != nil {
		return err
	}
	s.imageSeq.Add(1)
	return nil
}

func (s *qwenSession) SendText(ctx context.Context, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("%w: text is required", live.ErrInvalid)
	}
	if pending := s.imageSeq.Load(); s.manualMode && pending > s.committedSeq.Load() {
		if err := s.commitPendingImages(ctx); err != nil {
			return err
		}
		s.committedSeq.Store(pending)
	}
	if err := s.sendJSON(map[string]any{
		"type": "conversation.item.create",
		"item": map[string]any{
			"type": "message",
			"role": "user",
			"content": []map[string]any{
				{"type": "input_text", "text": text},
			},
		},
	}); err != nil {
		return err
	}
	return s.sendJSON(map[string]any{"type": "response.create"})
}

// commitPendingImages flushes frames appended by the scheduler into a user
// message item. Qwen only accepts image buffers through the audio commit
// path, so text-only sessions with screen sharing enabled use manual mode.
func (s *qwenSession) commitPendingImages(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-s.commitAck:
	default:
	}
	if err := s.sendJSON(map[string]any{"type": "input_audio_buffer.commit"}); err != nil {
		return err
	}
	timer := time.NewTimer(qwenCommitTimeout)
	defer timer.Stop()
	select {
	case <-s.commitAck:
		return nil
	case <-timer.C:
		return fmt.Errorf("qwen input_audio_buffer.commit timed out")
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return fmt.Errorf("qwen connection closed before image commit")
	}
}

func (s *qwenSession) SendToolResult(ctx context.Context, result live.ToolResult) error {
	output := result.Output
	if strings.TrimSpace(result.ResultJSON) != "" {
		output = result.ResultJSON
	} else if !result.OK && strings.TrimSpace(result.Error) != "" {
		output = result.Error
	}
	if pending := s.imageSeq.Load(); s.manualMode && pending > s.committedSeq.Load() {
		if err := s.commitPendingImages(ctx); err != nil {
			return err
		}
		s.committedSeq.Store(pending)
	}
	if err := s.sendJSON(map[string]any{
		"type": "conversation.item.create",
		"item": map[string]any{
			"type":    "function_call_output",
			"call_id": result.CallID,
			"output":  output,
		},
	}); err != nil {
		return err
	}
	return s.sendJSON(map[string]any{"type": "response.create"})
}

func (s *qwenSession) Interrupt(_ context.Context) error {
	return s.sendJSON(map[string]any{"type": "response.cancel"})
}

func (s *qwenSession) Close(ctx context.Context) error {
	s.once.Do(func() {
		s.closing.Store(true)
		s.cancel()
		_ = s.conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(time.Second),
		)
		_ = s.conn.Close()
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

func (s *qwenSession) emit(ev live.Event) {
	if s.sink != nil {
		s.sink.Emit(ev)
	}
}

func qwenToolArguments(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	original := append([]byte(nil), trimmed...)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return json.RawMessage(`{}`)
	}
	for i := 0; i < 3 && len(trimmed) > 0 && trimmed[0] == '"'; i++ {
		var decoded string
		if err := json.Unmarshal(trimmed, &decoded); err != nil {
			break
		}
		inner := bytes.TrimSpace([]byte(decoded))
		if len(inner) == 0 {
			return json.RawMessage(`{}`)
		}
		if !json.Valid(inner) {
			return json.RawMessage(original)
		}
		trimmed = inner
	}
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(append([]byte(nil), trimmed...))
}

func truncateForLog(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
