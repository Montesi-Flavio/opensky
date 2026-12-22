package providers

import (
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
	"sort"
	"strconv"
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

	// Session resumption: a GoAway announces the end of the connection;
	// the session moves to a new one this long before the deadline at the
	// latest, sooner when the server reports a resumable point.
	geminiResumeMargin   = 2 * time.Second
	geminiDefaultGoAway  = 10 * time.Second
	geminiResumeAttempts = 3
	geminiResumeBackoff  = 500 * time.Millisecond
	// An unannounced drop is resumed at most once per cooldown, so a server
	// that keeps closing the connection ends the session instead of looping.
	geminiResumeCooldown = 30 * time.Second
)

var geminiModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// GeminiAdapter implements live.Adapter for the Gemini Live API WebSocket
// protocol (setup / setupComplete / realtimeInput / serverContent).
type GeminiAdapter struct{}

func NewGeminiAdapter() *GeminiAdapter { return &GeminiAdapter{} }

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
	sessCtx, cancel := context.WithCancel(ctx)
	session := &geminiSession{
		cfg:            cfg,
		model:          model,
		endpoint:       endpoint,
		ctx:            sessCtx,
		cancel:         cancel,
		sink:           sink,
		toolNames:      make(map[string]string),
		pendingCalls:   make(map[string]json.RawMessage),
		abandonedCalls: make(map[string]struct{}),
		reissued:       make(map[string]string),
		done:           make(chan struct{}),
	}
	conn, err := session.connect("")
	if err != nil {
		cancel()
		return nil, err
	}
	session.conn.Store(conn)
	go session.readLoop()
	return session, nil
}

// dialGemini opens the WebSocket and maps failures to an OpenError.
func dialGemini(ctx context.Context, endpoint string) (*websocket.Conn, error) {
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
	return conn, nil
}

// connect dials and completes the setup handshake. An empty handle starts a
// new conversation; otherwise the server resumes the one the handle names.
func (s *geminiSession) connect(handle string) (*websocket.Conn, error) {
	conn, err := dialGemini(s.ctx, s.endpoint)
	if err != nil {
		return nil, err
	}
	watchStop := context.AfterFunc(s.ctx, func() {
		_ = conn.Close()
	})
	err = s.handshake(conn, handle)
	watchStop()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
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
	cfg      live.Config
	model    string
	endpoint string
	ctx      context.Context
	cancel   context.CancelFunc
	// conn is replaced when the session resumes on a new connection.
	conn atomic.Pointer[websocket.Conn]
	sink live.Sink

	// Read-loop state (also touched by the handshake that precedes it).
	lastOutputText string
	toolSeq        int
	turnActive     bool
	resumeHandle   string
	resumable      bool
	goAwayAt       time.Time
	lastResume     time.Time

	approval geminiApproval

	callsMu   sync.Mutex
	toolNames map[string]string
	// Calls sent to the model and not yet answered; on a resume that loses
	// them they move to abandonedCalls, whose late results are dropped.
	pendingCalls   map[string]json.RawMessage // arguments by call id
	abandonedCalls map[string]struct{}
	// reissued maps a pending call to the id the model sent it again under.
	reissued map[string]string

	writeMu sync.Mutex
	// resuming is non-nil while the read loop moves to a new connection,
	// and closed when it is done. Guarded by writeMu.
	resuming chan struct{}
	closing  atomic.Bool
	once     sync.Once
	done     chan struct{}
}

type geminiServerMessage struct {
	SetupComplete           *struct{}                      `json:"setupComplete,omitempty"`
	ServerContent           *geminiContent                 `json:"serverContent,omitempty"`
	ToolCall                *geminiToolCall                `json:"toolCall,omitempty"`
	ToolCallCancellation    *geminiToolCallCancellation    `json:"toolCallCancellation,omitempty"`
	SessionResumptionUpdate *geminiSessionResumptionUpdate `json:"sessionResumptionUpdate,omitempty"`
	GoAway                  *geminiGoAway                  `json:"goAway,omitempty"`
	Error                   *geminiError                   `json:"error,omitempty"`
}

type geminiSessionResumptionUpdate struct {
	NewHandle string `json:"newHandle"`
	Resumable bool   `json:"resumable"`
}

type geminiGoAway struct {
	TimeLeft string `json:"timeLeft"`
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

func (s *geminiSession) handshake(conn *websocket.Conn, handle string) error {
	// Asking for resumption makes the server send SessionResumptionUpdate
	// handles; with one, a new connection continues the same conversation
	// when the server ends this one (GoAway) or the network drops it.
	resumption := map[string]any{}
	if handle != "" {
		resumption["handle"] = handle
	}
	setup := map[string]any{
		"model": "models/" + s.model,
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
		},
		"inputAudioTranscription":  map[string]any{},
		"outputAudioTranscription": map[string]any{},
		// Audio and screen frames fill the context quickly. With a sliding
		// window the server drops the oldest turns when the context nears
		// its limit (server defaults for trigger and target), instead of
		// ending the session.
		"contextWindowCompression": map[string]any{
			"slidingWindow": map[string]any{},
		},
		"sessionResumption": resumption,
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
	if err := writeGeminiJSON(conn, map[string]any{"setup": setup}); err != nil {
		return &live.OpenError{
			Code:      live.ErrorNetwork,
			Message:   "gemini setup failed: " + sanitizeGeminiMessage(err.Error()),
			Retryable: true,
		}
	}
	deadline := time.Now().Add(geminiHandshakeTimeout)
	for {
		_ = conn.SetReadDeadline(deadline)
		_, data, err := conn.ReadMessage()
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
			_ = conn.SetReadDeadline(time.Time{})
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
		conn := s.conn.Load()
		if !s.goAwayAt.IsZero() {
			// Wake up before the server's deadline even if it sends nothing.
			_ = conn.SetReadDeadline(s.goAwayAt.Add(-geminiResumeMargin))
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			if s.closing.Load() || s.ctx.Err() != nil {
				return
			}
			if s.canResume() && s.resume() {
				continue
			}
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
		// After a GoAway, move at the first point the server reports as
		// resumable, so no turn or tool call is lost. If the move fails, the
		// old connection still works until the deadline.
		if !s.goAwayAt.IsZero() && s.resumable && !s.turnActive {
			s.resume()
		}
	}
}

// canResume reports whether a dropped connection may be resumed.
func (s *geminiSession) canResume() bool {
	if s.resumeHandle == "" {
		return false
	}
	return !s.goAwayAt.IsZero() || time.Since(s.lastResume) >= geminiResumeCooldown
}

// resume moves the session to a new connection with the latest resumption
// handle. It runs on the read loop. Meanwhile audio and frames are dropped and
// other sends wait for the new connection.
func (s *geminiSession) resume() bool {
	s.goAwayAt = time.Time{}
	s.lastResume = time.Now()
	resumed := make(chan struct{})
	s.writeMu.Lock()
	s.resuming = resumed
	s.writeMu.Unlock()
	defer func() {
		s.writeMu.Lock()
		s.resuming = nil
		s.writeMu.Unlock()
		close(resumed)
	}()

	var conn *websocket.Conn
	var err error
	for attempt := 0; attempt < geminiResumeAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-s.ctx.Done():
				return false
			case <-time.After(time.Duration(attempt) * geminiResumeBackoff):
			}
		}
		conn, err = s.connect(s.resumeHandle)
		if err == nil {
			break
		}
		var openErr *live.OpenError
		if s.ctx.Err() != nil || (errors.As(err, &openErr) && !openErr.Retryable) {
			break
		}
	}
	if err != nil {
		log.Printf("gemini session resumption failed: %s", sanitizeGeminiMessage(err.Error()))
		return false
	}
	old := s.conn.Swap(conn)
	// Close may have run between the swap and here; it then closed the old
	// connection, so close the new one too.
	if s.closing.Load() || s.ctx.Err() != nil {
		_ = conn.Close()
		return false
	}
	_ = old.Close()
	s.resumable = false
	s.abandonInFlight()
	log.Printf("gemini session resumed on a new connection")
	return true
}

// abandonInFlight ends the turn and the tool calls that a resume from an
// earlier point lost: the new connection will not continue them.
func (s *geminiSession) abandonInFlight() {
	s.callsMu.Lock()
	ids := make([]string, 0, len(s.pendingCalls))
	for id := range s.pendingCalls {
		ids = append(ids, id)
		s.abandonedCalls[id] = struct{}{}
	}
	clear(s.pendingCalls)
	clear(s.reissued)
	s.callsMu.Unlock()
	if len(ids) > 0 {
		sort.Strings(ids)
		s.emit(live.Event{Type: live.EventToolCancelled, CallIDs: ids})
	}
	if s.turnActive {
		s.finishTurn("interrupted")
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
	if update := msg.SessionResumptionUpdate; update != nil {
		s.resumable = update.Resumable && update.NewHandle != ""
		if s.resumable {
			s.resumeHandle = update.NewHandle
		}
	}
	if msg.GoAway != nil {
		timeLeft := parseGeminiTimeLeft(msg.GoAway.TimeLeft)
		s.goAwayAt = time.Now().Add(timeLeft)
		log.Printf("gemini goAway: connection ends in %s", timeLeft)
	}
	if msg.ToolCallCancellation != nil {
		s.cancelCalls(s.originalCallIDs(msg.ToolCallCancellation.IDs))
		return
	}
	if msg.ToolCall != nil {
		s.turnActive = true
		calls := make([]live.Event, 0, len(msg.ToolCall.FunctionCalls))
		for _, call := range msg.ToolCall.FunctionCalls {
			id := strings.TrimSpace(call.ID)
			if id == "" {
				s.toolSeq++
				id = fmt.Sprintf("gemini_call_%d", s.toolSeq)
			}
			name := strings.TrimSpace(call.Name)
			if name == "" {
				name = "tool"
			}
			args := call.Args
			if len(args) == 0 {
				args = json.RawMessage("{}")
			} else if !json.Valid(args) {
				quoted, _ := json.Marshal(string(args))
				args = json.RawMessage(quoted)
			}
			if s.adoptReissued(id, name, args) {
				continue
			}
			s.callsMu.Lock()
			s.toolNames[id] = name
			s.pendingCalls[id] = args
			s.callsMu.Unlock()
			calls = append(calls, live.Event{Type: live.EventToolCall, CallID: id, Name: name, Arguments: args})
		}
		batchID := ""
		if len(calls) > 1 {
			s.toolSeq++
			batchID = fmt.Sprintf("gemini_batch_%d", s.toolSeq)
		}
		for index, ev := range calls {
			ev.BatchID, ev.BatchIndex, ev.BatchSize = batchID, index, len(calls)
			s.emit(ev)
		}
		return
	}
	if msg.ServerContent == nil {
		return
	}
	content := msg.ServerContent
	if content.ModelTurn != nil || (content.OutputTranscription != nil && content.OutputTranscription.Text != "") {
		s.turnActive = true
	}
	if content.InputTranscription != nil && content.InputTranscription.Text != "" {
		if delta := s.addInputText(content.InputTranscription.Text); delta != "" {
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
		s.finishTurn("completed")
	}
}

// finishTurn emits the final transcripts and the end of the turn.
func (s *geminiSession) finishTurn(reason string) {
	s.turnActive = false
	if text := s.takeInputText(); text != "" {
		s.emit(live.Event{
			Type:  live.EventInputTranscript,
			Role:  "user",
			Text:  text,
			Final: true,
		})
	}
	if s.lastOutputText != "" {
		s.emit(live.Event{
			Type:  live.EventOutputText,
			Text:  s.lastOutputText,
			Final: true,
		})
		s.lastOutputText = ""
	}
	s.emit(live.Event{Type: live.EventTurnEnd, Reason: reason})
}

// parseGeminiTimeLeft reads a GoAway's protobuf duration such as "10s" or
// "1.5s", with a default when it is missing or unreadable.
func parseGeminiTimeLeft(value string) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseFloat(strings.TrimSuffix(value, "s"), 64); err == nil && seconds >= 0 {
		return time.Duration(seconds * float64(time.Second))
	}
	if d, err := time.ParseDuration(value); err == nil && d >= 0 {
		return d
	}
	return geminiDefaultGoAway
}

// originalCallIDs replaces the ids of calls sent again by those they repeat.
func (s *geminiSession) originalCallIDs(ids []string) []string {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	out := append([]string(nil), ids...)
	for original, again := range s.reissued {
		for i := range out {
			if out[i] == again {
				out[i] = original
			}
		}
	}
	return out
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

// sendJSON writes one client message. While the session resumes on a new
// connection, a droppable message (live audio or a frame) is dropped and any
// other waits for the new connection.
func (s *geminiSession) sendJSON(v any, droppable bool) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	for {
		s.writeMu.Lock()
		if s.closing.Load() {
			s.writeMu.Unlock()
			return live.ErrClosed
		}
		resuming := s.resuming
		if resuming == nil {
			break
		}
		s.writeMu.Unlock()
		if droppable {
			return nil
		}
		select {
		case <-resuming:
		case <-s.ctx.Done():
			return s.ctx.Err()
		}
	}
	defer s.writeMu.Unlock()
	return writeGeminiData(s.conn.Load(), data)
}

func writeGeminiJSON(conn *websocket.Conn, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeGeminiData(conn, data)
}

func writeGeminiData(conn *websocket.Conn, data []byte) error {
	_ = conn.SetWriteDeadline(time.Now().Add(geminiWriteTimeout))
	if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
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
	}, true)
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
	}, true)
}

func (s *geminiSession) SendText(_ context.Context, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("%w: text is required", live.ErrInvalid)
	}
	return s.sendJSON(map[string]any{
		"realtimeInput": map[string]any{"text": text},
	}, false)
}

func (s *geminiSession) SendToolResult(_ context.Context, result live.ToolResult) error {
	s.callsMu.Lock()
	if _, ok := s.abandonedCalls[result.CallID]; ok {
		// The call was lost in a resume and reported cancelled; the new
		// connection does not know it.
		delete(s.abandonedCalls, result.CallID)
		s.callsMu.Unlock()
		return nil
	}
	delete(s.pendingCalls, result.CallID)
	name := result.Name
	if name == "" {
		name = s.toolNames[result.CallID]
	}
	callID := result.CallID
	if again, ok := s.reissued[callID]; ok {
		delete(s.reissued, callID)
		callID = again
	}
	s.callsMu.Unlock()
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
				"id":       callID,
				"response": response,
			}},
		},
	}, false)
}

func (s *geminiSession) Interrupt(_ context.Context) error {
	// Gemini Live handles barge-in through its own VAD/activity detection.
	return nil
}

func (s *geminiSession) Close(ctx context.Context) error {
	s.once.Do(func() {
		s.closing.Store(true)
		s.cancel()
		conn := s.conn.Load()
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(time.Second),
		)
		_ = conn.Close()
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
