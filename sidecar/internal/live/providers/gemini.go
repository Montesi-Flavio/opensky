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
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

const (
	geminiDefaultModel     = "gemini-4-live"
	geminiEndpointBase     = "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent"
	geminiHandshakeTimeout = 15 * time.Second
	geminiWriteTimeout     = 5 * time.Second
	geminiMaxMessageBytes  = 4 << 20
	geminiInputAudioRate   = 16000
)

var geminiModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// GeminiAdapter implements live.Adapter for the Gemini Live API WebSocket
// protocol (setup / setupComplete / realtimeInput / serverContent).
type GeminiAdapter struct{}

func NewGeminiAdapter() *GeminiAdapter { return &GeminiAdapter{} }

// SupportsStepSessions enables per-step manual context handoffs for Gemini:
// each tool result starts a fresh connection with only the compact task state
// and latest screen.
func (a *GeminiAdapter) SupportsStepSessions() bool { return true }

func (a *GeminiAdapter) Info() live.ProviderInfo {
	return live.ProviderInfo{
		ID:     "gemini",
		Name:   "Gemini Live",
		Region: "global",
		Models: []live.ModelInfo{
			{ID: geminiDefaultModel, Label: "Gemini 4 Live", Default: true},
		},
		Capabilities: live.Capabilities{
			Transports:        []string{"websocket"},
			AudioInRates:      []int{geminiInputAudioRate},
			AudioOut:          true,
			VideoMode:         live.VideoModeFrames,
			MaxFPS:            1,
			ToolCalling:       true,
			VADModes:          []string{"auto"},
			InactivityLimitMs: int64((120 * time.Second).Milliseconds()),
			KeepAlive:         "frames",
		},
		DocsURL:    "https://aistudio.google.com/docs/live-api",
		ConsoleURL: "https://aistudio.google.com/apikey",
	}
}

func (a *GeminiAdapter) Open(ctx context.Context, cfg live.Config, sink live.Sink) (live.Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if sink == nil {
		return nil, fmt.Errorf("%w: sink is required", live.ErrInvalid)
	}
	endpoint, model, err := geminiEndpoint(cfg)
	if err != nil {
		return nil, err
	}
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = geminiHandshakeTimeout
	conn, resp, err := dialer.DialContext(ctx, endpoint, http.Header{})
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
			Message:   "gemini connect failed: " + sanitizeGeminiMessage(err.Error()),
			Retryable: code == live.ErrorNetwork || code == live.ErrorTimeout,
		}
	}
	conn.SetReadLimit(geminiMaxMessageBytes)

	sessCtx, cancel := context.WithCancel(ctx)
	session := &geminiSession{
		cfg:       cfg,
		model:     model,
		ctx:       sessCtx,
		cancel:    cancel,
		conn:      conn,
		sink:      sink,
		toolNames: make(map[string]string),
		done:      make(chan struct{}),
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

func geminiEndpoint(cfg live.Config) (string, string, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return "", "", fmt.Errorf("%w: gemini api key is required", live.ErrInvalid)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = geminiDefaultModel
	}
	model = strings.TrimPrefix(model, "models/")
	if !geminiModelPattern.MatchString(model) {
		return "", "", fmt.Errorf("%w: invalid gemini model %q", live.ErrInvalid, model)
	}
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = geminiEndpointBase
	} else {
		parsed, err := url.Parse(base)
		if err != nil || (parsed.Scheme != "ws" && parsed.Scheme != "wss") || parsed.Host == "" {
			return "", "", fmt.Errorf("%w: invalid gemini websocket base URL", live.ErrInvalid)
		}
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	endpoint := base + sep + "key=" + url.QueryEscape(strings.TrimSpace(cfg.APIKey))
	return endpoint, model, nil
}

type geminiSession struct {
	cfg    live.Config
	model  string
	ctx    context.Context
	cancel context.CancelFunc
	conn   *websocket.Conn
	sink   live.Sink

	lastInputText  string
	lastOutputText string
	toolNames      map[string]string
	toolSeq        int

	writeMu sync.Mutex
	closing atomic.Bool
	once    sync.Once
	done    chan struct{}
}

type geminiServerMessage struct {
	SetupComplete        *struct{}                   `json:"setupComplete,omitempty"`
	ServerContent        *geminiContent              `json:"serverContent,omitempty"`
	ToolCall             *geminiToolCall             `json:"toolCall,omitempty"`
	ToolCallCancellation *geminiToolCallCancellation `json:"toolCallCancellation,omitempty"`
	GoAway               json.RawMessage             `json:"goAway,omitempty"`
	Error                *geminiError                `json:"error,omitempty"`
}

type geminiToolCallCancellation struct {
	IDs []string `json:"ids"`
}

type geminiContent struct {
	InputTranscription  *geminiText `json:"inputTranscription,omitempty"`
	OutputTranscription *geminiText `json:"outputTranscription,omitempty"`
	ModelTurn           *geminiTurn `json:"modelTurn,omitempty"`
	TurnComplete        bool        `json:"turnComplete,omitempty"`
}

type geminiText struct {
	Text string `json:"text"`
}

type geminiTurn struct {
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	InlineData *struct {
		Data     string `json:"data"`
		MimeType string `json:"mimeType"`
	} `json:"inlineData,omitempty"`
	Text string `json:"text,omitempty"`
}

type geminiToolCall struct {
	FunctionCalls []geminiFunctionCall `json:"functionCalls"`
}

type geminiFunctionCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type geminiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
}

func (s *geminiSession) handshake() error {
	setup := map[string]any{
		"model": "models/" + s.model,
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
		},
		"inputAudioTranscription":  map[string]any{},
		"outputAudioTranscription": map[string]any{},
	}
	if strings.TrimSpace(s.cfg.Instructions) != "" {
		setup["systemInstruction"] = map[string]any{
			"parts": []map[string]any{{"text": s.cfg.Instructions}},
		}
	}
	if len(s.cfg.Tools) > 0 {
		declarations := make([]map[string]any, 0, len(s.cfg.Tools))
		for _, tool := range s.cfg.Tools {
			parameters := tool.InputSchema
			if parameters == nil {
				parameters = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			declarations = append(declarations, map[string]any{
				"name":        tool.Name,
				"description": tool.Description,
				"parameters":  sanitizeGeminiSchema(parameters),
			})
		}
		setup["tools"] = []map[string]any{{"functionDeclarations": declarations}}
	}
	if err := s.sendJSON(map[string]any{"setup": setup}); err != nil {
		return &live.OpenError{
			Code:      live.ErrorNetwork,
			Message:   "gemini setup failed: " + sanitizeGeminiMessage(err.Error()),
			Retryable: true,
		}
	}
	deadline := time.Now().Add(geminiHandshakeTimeout)
	for {
		_ = s.conn.SetReadDeadline(deadline)
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			code := live.ErrorNetwork
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				code = live.ErrorTimeout
			}
			return &live.OpenError{
				Code:      code,
				Message:   "gemini setup failed: " + sanitizeGeminiMessage(err.Error()),
				Retryable: code == live.ErrorNetwork || code == live.ErrorTimeout,
			}
		}
		var msg geminiServerMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			return &live.OpenError{Code: live.ErrorProtocol, Message: "gemini returned invalid setup JSON"}
		}
		if msg.SetupComplete != nil {
			_ = s.conn.SetReadDeadline(time.Time{})
			return nil
		}
		if msg.Error != nil {
			code, retryable, message := classifyGeminiError(msg.Error)
			return &live.OpenError{Code: code, Message: message, Retryable: retryable}
		}
	}
}

func (s *geminiSession) readLoop() {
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
				Message:   "gemini connection closed: " + sanitizeGeminiMessage(err.Error()),
				Retryable: false,
			})
			return
		}
		s.handleEventData(data)
	}
}

func (s *geminiSession) handleEventData(data []byte) {
	var msg geminiServerMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		s.emit(live.Event{
			Type:      live.EventError,
			Code:      live.ErrorProtocol,
			Message:   "gemini returned an invalid event",
			Retryable: false,
		})
		return
	}
	if msg.Error != nil {
		code, retryable, message := classifyGeminiError(msg.Error)
		s.emit(live.Event{Type: live.EventError, Code: code, Message: message, Retryable: retryable})
		return
	}
	if msg.ToolCallCancellation != nil {
		ids := append([]string(nil), msg.ToolCallCancellation.IDs...)
		s.emit(live.Event{Type: live.EventToolCancelled, CallIDs: ids})
		return
	}
	if msg.ToolCall != nil {
		batchSize := len(msg.ToolCall.FunctionCalls)
		batchID := ""
		if batchSize > 1 {
			s.toolSeq++
			batchID = fmt.Sprintf("gemini_batch_%d", s.toolSeq)
		}
		for index, call := range msg.ToolCall.FunctionCalls {
			id := strings.TrimSpace(call.ID)
			if id == "" {
				s.toolSeq++
				id = fmt.Sprintf("gemini_call_%d", s.toolSeq)
			}
			name := strings.TrimSpace(call.Name)
			if name == "" {
				name = "tool"
			}
			s.toolNames[id] = name
			args := call.Args
			if len(args) == 0 {
				args = json.RawMessage("{}")
			} else if !json.Valid(args) {
				quoted, _ := json.Marshal(string(args))
				args = json.RawMessage(quoted)
			}
			s.emit(live.Event{
				Type:       live.EventToolCall,
				CallID:     id,
				Name:       name,
				Arguments:  args,
				BatchID:    batchID,
				BatchIndex: index,
				BatchSize:  batchSize,
			})
		}
		return
	}
	if msg.ServerContent == nil {
		return
	}
	content := msg.ServerContent
	if content.InputTranscription != nil && content.InputTranscription.Text != "" {
		full, delta := mergeGeminiTranscript(s.lastInputText, content.InputTranscription.Text)
		s.lastInputText = full
		if delta != "" {
			s.emit(live.Event{
				Type:  live.EventInputTranscript,
				Role:  "user",
				Delta: delta,
				Final: false,
			})
		}
	}
	if content.OutputTranscription != nil && content.OutputTranscription.Text != "" {
		full, delta := mergeGeminiTranscript(s.lastOutputText, content.OutputTranscription.Text)
		s.lastOutputText = full
		if delta != "" {
			s.emit(live.Event{
				Type:  live.EventOutputText,
				Delta: delta,
				Final: false,
			})
		}
	}
	if content.ModelTurn != nil && s.cfg.OutputAudio {
		for _, part := range content.ModelTurn.Parts {
			if part.InlineData == nil || part.InlineData.Data == "" {
				continue
			}
			if pcm, err := base64.StdEncoding.DecodeString(part.InlineData.Data); err == nil && len(pcm) > 0 {
				s.emit(live.Event{
					Type:       live.EventOutputAudio,
					PCM:        pcm,
					SampleRate: 24000,
				})
			}
		}
	}
	if content.TurnComplete {
		if s.lastInputText != "" {
			s.emit(live.Event{
				Type:  live.EventInputTranscript,
				Role:  "user",
				Text:  s.lastInputText,
				Final: true,
			})
			s.lastInputText = ""
		}
		if s.lastOutputText != "" {
			s.emit(live.Event{
				Type:  live.EventOutputText,
				Text:  s.lastOutputText,
				Final: true,
			})
			s.lastOutputText = ""
		}
		s.emit(live.Event{Type: live.EventTurnEnd, Reason: "completed"})
	}
}

func mergeGeminiTranscript(previous, chunk string) (string, string) {
	if chunk == "" {
		return previous, ""
	}
	if strings.HasPrefix(chunk, previous) {
		return chunk, strings.TrimPrefix(chunk, previous)
	}
	if previous != "" && strings.HasPrefix(previous, chunk) {
		return previous, ""
	}
	return previous + chunk, chunk
}

func (s *geminiSession) sendJSON(v any) error {
	if err := s.ctx.Err(); err != nil {
		return err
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
	_ = s.conn.SetWriteDeadline(time.Now().Add(geminiWriteTimeout))
	if err := s.conn.WriteMessage(websocket.TextMessage, data); err != nil {
		return fmt.Errorf("write gemini event: %w", err)
	}
	return nil
}

func (s *geminiSession) SendAudio(_ context.Context, frame live.AudioFrame) error {
	if len(frame.PCM) == 0 || len(frame.PCM)%2 != 0 {
		return fmt.Errorf("%w: invalid pcm frame", live.ErrInvalid)
	}
	if frame.SampleRate != 0 && frame.SampleRate != geminiInputAudioRate {
		return fmt.Errorf("%w: gemini live expects 16 kHz PCM input", live.ErrUnsupported)
	}
	return s.sendJSON(map[string]any{
		"realtimeInput": map[string]any{
			"audio": map[string]any{
				"data":     base64.StdEncoding.EncodeToString(frame.PCM),
				"mimeType": fmt.Sprintf("audio/pcm;rate=%d", geminiInputAudioRate),
			},
		},
	})
}

func (s *geminiSession) SendFrame(_ context.Context, frame live.ImageFrame) error {
	if len(frame.JPEG) == 0 {
		return fmt.Errorf("%w: empty image frame", live.ErrInvalid)
	}
	return s.sendJSON(map[string]any{
		"realtimeInput": map[string]any{
			"video": map[string]any{
				"data":     base64.StdEncoding.EncodeToString(frame.JPEG),
				"mimeType": "image/jpeg",
			},
		},
	})
}

func (s *geminiSession) SendText(_ context.Context, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("%w: text is required", live.ErrInvalid)
	}
	return s.sendJSON(map[string]any{
		"realtimeInput": map[string]any{"text": text},
	})
}

// SendStepContext delivers the latest screenshot and compact handoff text as a
// single complete user turn. Gemini's realtimeInput streams are transient and
// expect activity detection; clientContent with turnComplete is the reliable
// way to start a turn in a headless step session.
func (s *geminiSession) SendStepContext(_ context.Context, text string, frame *live.ImageFrame) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("%w: text is required", live.ErrInvalid)
	}
	parts := make([]map[string]any, 0, 2)
	if frame != nil && len(frame.JPEG) > 0 {
		parts = append(parts, map[string]any{
			"inlineData": map[string]any{
				"mimeType": "image/jpeg",
				"data":     base64.StdEncoding.EncodeToString(frame.JPEG),
			},
		})
	}
	parts = append(parts, map[string]any{"text": text})
	return s.sendJSON(map[string]any{
		"clientContent": map[string]any{
			"turns": []map[string]any{{
				"role":  "user",
				"parts": parts,
			}},
			"turnComplete": true,
		},
	})
}

func (s *geminiSession) SendToolResult(_ context.Context, result live.ToolResult) error {
	name := result.Name
	if name == "" {
		name = s.toolNames[result.CallID]
	}
	response := map[string]any{}
	payload := strings.TrimSpace(result.ResultJSON)
	if result.OK {
		if payload != "" {
			response["result"] = payload
		} else {
			response["result"] = result.Output
		}
	} else if payload != "" {
		response["error"] = payload
	} else if result.Error != "" {
		response["error"] = result.Error
	} else {
		response["error"] = "tool failed"
	}
	return s.sendJSON(map[string]any{
		"toolResponse": map[string]any{
			"functionResponses": []map[string]any{{
				"name":     name,
				"id":       result.CallID,
				"response": response,
			}},
		},
	})
}

func (s *geminiSession) Interrupt(_ context.Context) error {
	// Gemini Live handles barge-in through its own VAD/activity detection.
	return nil
}

func (s *geminiSession) Close(ctx context.Context) error {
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

func (s *geminiSession) emit(ev live.Event) {
	if s.sink != nil {
		s.sink.Emit(ev)
	}
}

func classifyGeminiError(gemErr *geminiError) (code string, retryable bool, message string) {
	if gemErr == nil {
		return live.ErrorProtocol, false, "gemini error"
	}
	raw := strings.ToLower(strings.Join([]string{gemErr.Status, gemErr.Message, fmt.Sprint(gemErr.Code)}, " "))
	msg := strings.TrimSpace(gemErr.Message)
	if msg == "" {
		msg = strings.TrimSpace(gemErr.Status)
	}
	if msg == "" {
		msg = "gemini request failed"
	}
	msg = sanitizeGeminiMessage(msg)
	switch {
	case gemErr.Code == http.StatusUnauthorized,
		gemErr.Code == http.StatusForbidden,
		strings.Contains(raw, "unauthorized"),
		strings.Contains(raw, "forbidden"),
		strings.Contains(raw, "api key"),
		strings.Contains(raw, "permission"):
		return live.ErrorAuth, false, msg
	case gemErr.Code == http.StatusTooManyRequests,
		strings.Contains(raw, "quota"),
		strings.Contains(raw, "rate limit"),
		strings.Contains(raw, "resource_exhausted"):
		return live.ErrorQuota, true, msg
	case gemErr.Code == http.StatusGatewayTimeout, strings.Contains(raw, "timeout"):
		return live.ErrorTimeout, true, msg
	default:
		return live.ErrorProtocol, false, msg
	}
}

func sanitizeGeminiSchema(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			if key == "additionalProperties" || key == "$schema" {
				continue
			}
			out[key] = sanitizeGeminiSchema(child)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, child := range typed {
			out[i] = sanitizeGeminiSchema(child)
		}
		return out
	default:
		return value
	}
}

func sanitizeGeminiMessage(message string) string {
	message = strings.Join(strings.Fields(strings.TrimSpace(message)), " ")
	runes := []rune(message)
	if len(runes) > 512 {
		message = string(runes[:512])
	}
	return message
}
