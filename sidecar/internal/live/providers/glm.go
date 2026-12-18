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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	glmDefaultModel     = "glm-realtime-flash"
	glmDefaultEndpoint  = "wss://open.bigmodel.cn/api/paas/v4/realtime"
	glmInputAudioRate   = 16000
	glmOutputAudioRate  = 24000
	glmChunkBytes       = 3200 // 100ms @ 16k mono PCM16
	glmHandshakeTimeout = 15 * time.Second
	glmWriteTimeout     = 5 * time.Second
	glmMaxMessageBytes  = 4 << 20
)

// GLMAdapter implements live.Adapter for Zhipu GLM-Realtime over WebSocket.
type GLMAdapter struct{}

func NewGLMAdapter() *GLMAdapter { return &GLMAdapter{} }

func (a *GLMAdapter) Info() live.ProviderInfo {
	return live.ProviderInfo{
		ID:     "glm",
		Name:   "GLM-Realtime",
		Region: "cn",
		Models: []live.ModelInfo{
			{ID: "glm-realtime-flash", Label: "GLM-Realtime Flash (9B)", Default: true},
			{ID: "glm-realtime-air", Label: "GLM-Realtime Air (32B)"},
		},
		Capabilities: live.Capabilities{
			Transports:   []string{"websocket"},
			AudioInRates: []int{glmInputAudioRate},
			AudioOut:     true,
			VideoMode:    live.VideoModeFrames,
			MaxFPS:       2,
			ToolCalling:  true,
			VADModes:     []string{"server", "client"},
			MaxContext:   32768,
			KeepAlive:    "heartbeat",
		},
		DocsURL:    "https://docs.bigmodel.cn/cn/guide/models/sound-and-video/glm-realtime",
		ConsoleURL: "https://open.bigmodel.cn/",
	}
}

func (a *GLMAdapter) Open(ctx context.Context, cfg live.Config, sink live.Sink) (live.Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if sink == nil {
		return nil, fmt.Errorf("%w: sink is required", live.ErrInvalid)
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("%w: glm api key is required", live.ErrInvalid)
	}
	endpoint := strings.TrimSpace(cfg.BaseURL)
	if endpoint == "" {
		endpoint = glmDefaultEndpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "ws" && parsed.Scheme != "wss") || parsed.Host == "" {
		return nil, fmt.Errorf("%w: invalid glm websocket URL", live.ErrInvalid)
	}
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = glmHandshakeTimeout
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
		return nil, &live.OpenError{Code: code, Message: "glm connect failed: " + glmSanitize(err.Error()), Retryable: code == live.ErrorNetwork || code == live.ErrorTimeout}
	}
	conn.SetReadLimit(glmMaxMessageBytes)
	sessCtx, cancel := context.WithCancel(ctx)
	s := &glmSession{
		cfg: cfg, ctx: sessCtx, cancel: cancel, conn: conn, sink: sink,
		toolNames: make(map[string]string),
		done:      make(chan struct{}),
	}
	if err := s.handshake(); err != nil {
		s.cancel()
		_ = conn.Close()
		return nil, err
	}
	go s.readLoop()
	return s, nil
}

type glmSession struct {
	cfg    live.Config
	ctx    context.Context
	cancel context.CancelFunc
	conn   *websocket.Conn
	sink   live.Sink

	writeMu sync.Mutex
	closing atomic.Bool
	once    sync.Once
	done    chan struct{}

	audioMu    sync.Mutex
	audioBuf   []byte
	chunkCount int
	lastFrame  []byte

	activeResponse bool
	toolNames      map[string]string
}

type glmEnvelope struct {
	Type       string          `json:"type"`
	ItemID     string          `json:"item_id,omitempty"`
	CallID     string          `json:"call_id,omitempty"`
	Name       string          `json:"name,omitempty"`
	Delta      string          `json:"delta,omitempty"`
	Text       string          `json:"text,omitempty"`
	Transcript string          `json:"transcript,omitempty"`
	Arguments  string          `json:"arguments,omitempty"`
	Error      *glmError       `json:"error,omitempty"`
	Item       *glmItem        `json:"item,omitempty"`
	Response   *glmResponse    `json:"response,omitempty"`
	Session    json.RawMessage `json:"session,omitempty"`
}

type glmItem struct {
	ID        string `json:"id,omitempty"`
	Type      string `json:"type,omitempty"`
	Name      string `json:"name,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

type glmResponse struct {
	ID     string `json:"id,omitempty"`
	Status string `json:"status,omitempty"`
}

type glmError struct {
	Code    any    `json:"code,omitempty"`
	Type    string `json:"type,omitempty"`
	Message string `json:"message,omitempty"`
}

func (s *glmSession) handshake() error {
	deadline := time.Now().Add(glmHandshakeTimeout)
	created := false
	for !created {
		_ = s.conn.SetReadDeadline(deadline)
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			return glmReadError("handshake", err)
		}
		var env glmEnvelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch env.Type {
		case "session.created":
			created = true
		case "error":
			return glmOpenErrorFromEvent(env.Error)
		}
	}
	if err := s.sendJSON(s.sessionUpdate()); err != nil {
		return &live.OpenError{Code: live.ErrorNetwork, Message: "glm session.update failed: " + glmSanitize(err.Error())}
	}
	for {
		_ = s.conn.SetReadDeadline(deadline)
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			return glmReadError("handshake", err)
		}
		var env glmEnvelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch env.Type {
		case "session.updated":
			_ = s.conn.SetReadDeadline(time.Time{})
			return nil
		case "error":
			return glmOpenErrorFromEvent(env.Error)
		}
	}
}

func glmEnrichParameters(schema map[string]any) map[string]any {
	if schema == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	copySchema := deepCopyMap(schema)
	var walk func(map[string]any)
	walk = func(m map[string]any) {
		if props, ok := m["properties"].(map[string]any); ok {
			for k, v := range props {
				if pm, ok := v.(map[string]any); ok {
					if _, has := pm["description"]; !has {
						pm["description"] = k + " parameter"
					}
					walk(pm)
				}
			}
		}
		if items, ok := m["items"].(map[string]any); ok {
			walk(items)
		}
	}
	walk(copySchema)
	return copySchema
}

func deepCopyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch x := v.(type) {
		case map[string]any:
			out[k] = deepCopyMap(x)
		case []any:
			arr := make([]any, len(x))
			for i, item := range x {
				if im, ok := item.(map[string]any); ok {
					arr[i] = deepCopyMap(im)
				} else {
					arr[i] = item
				}
			}
			out[k] = arr
		default:
			out[k] = v
		}
	}
	return out
}

func (s *glmSession) sessionUpdate() map[string]any {
	model := strings.TrimSpace(s.cfg.Model)
	if model == "" {
		model = glmDefaultModel
	}
	instructions := strings.TrimSpace(s.cfg.Instructions)
	if instructions == "" {
		instructions = "You are iCode Dive, a voice-first computer-use harness."
	}
	tools := make([]map[string]any, 0, len(s.cfg.Tools))
	for _, tool := range s.cfg.Tools {
		tools = append(tools, map[string]any{
			"type":        "function",
			"name":        tool.Name,
			"description": tool.Description,
			"parameters":  glmEnrichParameters(tool.InputSchema),
		})
	}
	session := map[string]any{
		"model":               model,
		"voice":               "tongtong",
		"input_audio_format":  "pcm16",
		"output_audio_format": "pcm",
		"instructions":        instructions,
		"turn_detection": map[string]any{
			"type": "server_vad", "create_response": true, "interrupt_response": true,
		},
		"beta_fields": map[string]any{"chat_mode": "video_passive", "tts_source": "e2e"},
		"tools":       tools,
	}
	return map[string]any{"type": "session.update", "session": session}
}

func (s *glmSession) readLoop() {
	defer close(s.done)
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			if s.closing.Load() || s.ctx.Err() != nil {
				return
			}
			s.emit(live.Event{Type: live.EventError, Code: live.ErrorNetwork, Message: "glm connection closed: " + glmSanitize(err.Error())})
			return
		}
		s.handleEvent(data)
	}
}

func (s *glmSession) handleEvent(data []byte) {
	var env glmEnvelope
	if json.Unmarshal(data, &env) != nil {
		s.emit(live.Event{Type: live.EventError, Code: live.ErrorProtocol, Message: "glm returned invalid event"})
		return
	}
	switch env.Type {
	case "response.created":
		s.activeResponse = true
	case "conversation.item.input_audio_transcription.completed":
		s.emit(live.Event{Type: live.EventInputTranscript, ItemID: env.ItemID, Role: "user", Text: firstNonEmpty(env.Transcript, env.Text), Final: true})
	case "response.text.delta":
		if env.Delta != "" {
			s.emit(live.Event{Type: live.EventOutputText, ItemID: env.ItemID, Delta: env.Delta})
		}
	case "response.text.done":
		s.emit(live.Event{Type: live.EventOutputText, ItemID: env.ItemID, Text: firstNonEmpty(env.Text, env.Transcript, env.Delta), Final: true})
	case "response.audio.delta":
		if s.cfg.OutputAudio && env.Delta != "" {
			if pcm, err := base64.StdEncoding.DecodeString(env.Delta); err == nil && len(pcm) > 0 {
				s.emit(live.Event{Type: live.EventOutputAudio, ItemID: env.ItemID, PCM: pcm, SampleRate: glmOutputAudioRate})
			}
		}
	case "response.audio.done":
		if s.cfg.OutputAudio {
			s.emit(live.Event{Type: live.EventOutputAudio, ItemID: env.ItemID, SampleRate: glmOutputAudioRate, Final: true})
		}
	case "response.output_item.added", "response.output_item.done":
		if env.Item != nil && env.Item.Type == "function_call" {
			if env.Item.CallID != "" {
				s.toolNames[env.Item.CallID] = env.Item.Name
			}
			if env.Item.ID != "" {
				s.toolNames[env.Item.ID] = env.Item.Name
			}
		}
	case "response.function_call_arguments.done":
		name := env.Name
		if name == "" && env.CallID != "" {
			name = s.toolNames[env.CallID]
		}
		args := json.RawMessage(strings.TrimSpace(env.Arguments))
		if len(args) == 0 {
			args = json.RawMessage("{}")
		} else if !json.Valid(args) {
			quoted, _ := json.Marshal(env.Arguments)
			args = json.RawMessage(quoted)
		}
		s.emit(live.Event{Type: live.EventToolCall, ItemID: env.ItemID, CallID: env.CallID, Name: name, Arguments: args})
	case "response.done":
		if s.activeResponse {
			s.activeResponse = false
			reason := "completed"
			if env.Response != nil && env.Response.Status != "" && env.Response.Status != "completed" {
				reason = env.Response.Status
			}
			s.emit(live.Event{Type: live.EventTurnEnd, Reason: reason})
		}
	case "response.cancelled":
		if s.activeResponse {
			s.activeResponse = false
			s.emit(live.Event{Type: live.EventTurnEnd, Reason: "cancelled"})
		}
	case "error":
		code, retryable, msg := classifyGLMError(env.Error)
		s.emit(live.Event{Type: live.EventError, Code: code, Message: msg, Retryable: retryable})
	default:
	}
}

func (s *glmSession) sendJSON(v any) error {
	if s.closing.Load() {
		return live.ErrClosed
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.closing.Load() {
		return live.ErrClosed
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(glmWriteTimeout))
	if err := s.conn.WriteMessage(websocket.TextMessage, data); err != nil {
		return fmt.Errorf("write glm event: %w", err)
	}
	return nil
}

func (s *glmSession) SendAudio(_ context.Context, frame live.AudioFrame) error {
	if len(frame.PCM) == 0 || len(frame.PCM)%2 != 0 {
		return fmt.Errorf("%w: invalid pcm frame", live.ErrInvalid)
	}
	if frame.SampleRate != 0 && frame.SampleRate != glmInputAudioRate {
		return fmt.Errorf("%w: glm expects 16 kHz PCM input", live.ErrUnsupported)
	}
	s.audioMu.Lock()
	s.audioBuf = append(s.audioBuf, frame.PCM...)
	var chunks [][]byte
	for len(s.audioBuf) >= glmChunkBytes {
		chunk := make([]byte, glmChunkBytes)
		copy(chunk, s.audioBuf[:glmChunkBytes])
		s.audioBuf = s.audioBuf[glmChunkBytes:]
		chunks = append(chunks, chunk)
	}
	frameCopy := s.lastFrame
	s.audioMu.Unlock()
	for _, chunk := range chunks {
		s.audioMu.Lock()
		if len(frameCopy) > 0 && s.chunkCount%5 == 0 {
			_ = s.sendJSON(map[string]any{"type": "input_audio_buffer.append_video_frame", "video_frame": base64.StdEncoding.EncodeToString(frameCopy)})
		}
		s.audioMu.Unlock()
		if err := s.sendJSON(map[string]any{"type": "input_audio_buffer.append", "audio": base64.StdEncoding.EncodeToString(chunk)}); err != nil {
			return err
		}
		s.audioMu.Lock()
		s.chunkCount++
		s.audioMu.Unlock()
	}
	return nil
}

func (s *glmSession) SendFrame(_ context.Context, frame live.ImageFrame) error {
	if len(frame.JPEG) == 0 {
		return fmt.Errorf("%w: empty image frame", live.ErrInvalid)
	}
	copied := append([]byte(nil), frame.JPEG...)
	s.audioMu.Lock()
	s.lastFrame = copied
	s.audioMu.Unlock()
	return s.sendJSON(map[string]any{"type": "input_audio_buffer.append_video_frame", "video_frame": base64.StdEncoding.EncodeToString(copied)})
}

func (s *glmSession) SendText(_ context.Context, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("%w: text is required", live.ErrInvalid)
	}
	if err := s.sendJSON(map[string]any{"type": "conversation.item.create", "item": map[string]any{
		"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": text}},
	}}); err != nil {
		return err
	}
	return s.sendJSON(map[string]any{"type": "response.create"})
}

func (s *glmSession) SendToolResult(ctx context.Context, result live.ToolResult) error {
	output := result.Output
	if strings.TrimSpace(result.ResultJSON) != "" {
		output = result.ResultJSON
	} else if !result.OK && strings.TrimSpace(result.Error) != "" {
		output = result.Error
	}
	if strings.TrimSpace(output) == "" {
		output = "{}"
	}
	item := map[string]any{"type": "function_call_output", "output": output}
	if result.CallID != "" {
		item["call_id"] = result.CallID
	}
	if err := s.sendJSON(map[string]any{"type": "conversation.item.create", "item": item}); err != nil {
		return err
	}
	return s.sendJSON(map[string]any{"type": "response.create"})
}

func (s *glmSession) Interrupt(_ context.Context) error {
	return s.sendJSON(map[string]any{"type": "response.cancel"})
}

func (s *glmSession) Close(ctx context.Context) error {
	s.once.Do(func() {
		s.closing.Store(true)
		_ = s.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		_ = s.conn.Close()
		s.cancel()
	})
	if ctx != nil {
		select {
		case <-s.done:
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return nil
}

func (s *glmSession) emit(ev live.Event) {
	if s.sink != nil {
		s.sink.Emit(ev)
	}
}

func glmReadError(stage string, err error) error {
	code := live.ErrorNetwork
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		code = live.ErrorTimeout
	}
	return &live.OpenError{Code: code, Message: fmt.Sprintf("glm %s failed: %s", stage, glmSanitize(err.Error())), Retryable: code == live.ErrorNetwork || code == live.ErrorTimeout}
}

func glmOpenErrorFromEvent(e *glmError) error {
	code, retryable, msg := classifyGLMError(e)
	return &live.OpenError{Code: code, Message: msg, Retryable: retryable}
}

func classifyGLMError(e *glmError) (string, bool, string) {
	if e == nil {
		return live.ErrorProtocol, false, "glm error"
	}
	raw := strings.ToLower(fmt.Sprintf("%v %s %s", e.Code, e.Type, e.Message))
	msg := strings.TrimSpace(e.Message)
	if msg == "" {
		msg = strings.TrimSpace(e.Type)
	}
	if msg == "" {
		msg = "glm request failed"
	}
	if e.Code != nil {
		msg = fmt.Sprintf("%v: %s", e.Code, msg)
	}
	msg = glmSanitize(msg)
	switch {
	case strings.Contains(raw, "auth"), strings.Contains(raw, "401"), strings.Contains(raw, "403"), strings.Contains(raw, "forbidden"), strings.Contains(raw, "api key"), strings.Contains(raw, "1113"):
		return live.ErrorAuth, false, msg
	case strings.Contains(raw, "quota"), strings.Contains(raw, "rate"), strings.Contains(raw, "429"), strings.Contains(raw, "1201"):
		return live.ErrorQuota, true, msg
	case strings.Contains(raw, "timeout"), strings.Contains(raw, "504"):
		return live.ErrorTimeout, true, msg
	default:
		return live.ErrorProtocol, false, msg
	}
}

func glmSanitize(message string) string {
	message = strings.Join(strings.Fields(strings.TrimSpace(message)), " ")
	r := []rune(message)
	if len(r) > 512 {
		message = string(r[:512])
	}
	return message
}

var _ = model.ToolDefinition{}
