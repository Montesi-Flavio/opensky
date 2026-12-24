package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/execution"
)

const (
	defaultAudioRate    = 16000
	audioQueueSize      = 64
	textQueueSize       = 8
	eventQueueSize      = 256
	closeGraceTimeout   = 2 * time.Second
	interruptAckTimeout = 5 * time.Second
)

// Manager owns at most one active live session at a time.
type Manager struct {
	registry *Registry
	baseCtx  context.Context
	deps     Dependencies

	mu          sync.Mutex
	nextSession int
	active      *session
	activeRunID string

	sinkMu sync.RWMutex
	sink   func(Event) error

	wg sync.WaitGroup
}

type session struct {
	id      string
	cfg     Config
	adapter Adapter
	ctx     context.Context
	cancel  context.CancelFunc

	audioCh     chan AudioFrame
	textCh      chan string
	interruptCh chan chan error
	eventsCh    chan Event
	done        chan struct{}

	// protected by Manager.mu
	lastSeq int
}

type ManagerOption func(*Manager)

func WithDependencies(deps Dependencies) ManagerOption {
	return func(m *Manager) {
		m.deps = deps.withDefaults()
	}
}

func NewManager(registry *Registry, baseCtx context.Context, opts ...ManagerOption) *Manager {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	if registry == nil {
		registry = NewRegistry()
	}
	m := &Manager{registry: registry, baseCtx: baseCtx}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

func (m *Manager) Registry() *Registry {
	return m.registry
}

// Active reports whether a live session is currently registered.
func (m *Manager) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active != nil
}

// ActiveRunID returns the Console run id for the active session, if recording
// is enabled and the session has connected.
func (m *Manager) ActiveRunID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil {
		return ""
	}
	return m.activeRunID
}

func (m *Manager) RegisterAdapter(adapter Adapter) {
	m.registry.Register(adapter)
}

func (m *Manager) ListProviders() []ProviderInfo {
	return m.registry.List()
}

func (m *Manager) SetSink(sink func(Event) error) {
	m.sinkMu.Lock()
	m.sink = sink
	m.sinkMu.Unlock()
}

// Emit publishes a provider-independent event on the live event stream. It is
// used by sidecar coordinators (for example harness target choices) that are
// not tied to one provider session.
func (m *Manager) Emit(ev Event) {
	m.emit(ev)
}

func (m *Manager) emit(ev Event) {
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	m.sinkMu.RLock()
	sink := m.sink
	m.sinkMu.RUnlock()
	if sink != nil {
		_ = sink(ev)
	}
}

func (m *Manager) emitSession(sess *session, ev Event) {
	if ev.SessionID == "" {
		ev.SessionID = sess.id
	}
	m.emit(ev)
}

// Start validates the provider/config, registers the session and starts the
// adapter connection asynchronously. Connection progress is reported through
// live.event.
func (m *Manager) Start(cfg Config) (StartResult, error) {
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	if cfg.Provider == "" {
		return StartResult{}, fmt.Errorf("%w: provider is required", ErrInvalid)
	}
	adapter, ok := m.registry.Get(cfg.Provider)
	if !ok {
		return StartResult{}, fmt.Errorf("%w: unknown provider %q", ErrInvalid, cfg.Provider)
	}
	info := adapter.Info()
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.Model == "" {
		if len(info.Models) == 0 {
			return StartResult{}, fmt.Errorf("%w: provider %q has no models", ErrInvalid, cfg.Provider)
		}
		cfg.Model = info.Models[0].ID
		for _, model := range info.Models {
			if model.Default {
				cfg.Model = model.ID
				break
			}
		}
	}
	if cfg.Region == "" {
		cfg.Region = info.Region
	}
	if cfg.Video.FPS <= 0 {
		cfg.Video.FPS = 1
	}
	if info.Capabilities.MaxFPS > 0 && cfg.Video.FPS > info.Capabilities.MaxFPS {
		cfg.Video.FPS = info.Capabilities.MaxFPS
	}
	if info.Capabilities.VideoMode == VideoModeNone {
		cfg.Video.Enabled = false
	}

	m.mu.Lock()
	if m.active != nil {
		m.mu.Unlock()
		return StartResult{}, ErrBusy
	}
	m.nextSession++
	id := fmt.Sprintf("live_%d", m.nextSession)
	var (
		ctx    context.Context
		cancel context.CancelFunc
	)
	if cfg.MaxDuration > 0 {
		ctx, cancel = context.WithTimeout(m.baseCtx, cfg.MaxDuration)
	} else {
		ctx, cancel = context.WithCancel(m.baseCtx)
	}
	sess := &session{
		id:          id,
		cfg:         cfg,
		adapter:     adapter,
		ctx:         ctx,
		cancel:      cancel,
		audioCh:     make(chan AudioFrame, audioQueueSize),
		textCh:      make(chan string, textQueueSize),
		interruptCh: make(chan chan error, 1),
		eventsCh:    make(chan Event, eventQueueSize),
		done:        make(chan struct{}),
	}
	m.active = sess
	m.mu.Unlock()

	m.emitSession(sess, Event{Type: EventState, State: StateConnecting})
	m.wg.Add(1)
	go m.run(sess)

	return StartResult{
		SessionID:     id,
		Provider:      cfg.Provider,
		Model:         cfg.Model,
		State:         StateConnecting,
		ContinuedFrom: cfg.ContinuedFrom,
		Capabilities:  info.Capabilities,
	}, nil
}

func (m *Manager) run(sess *session) {
	defer m.wg.Done()
	defer close(sess.done)
	defer sess.cancel()

	var providerGen atomic.Uint64
	providerGen.Store(1)
	adapterSink := func(gen uint64) SinkFunc {
		return SinkFunc(func(ev Event) {
			if providerGen.Load() != gen {
				return
			}
			if ev.SessionID == "" {
				ev.SessionID = sess.id
			}
			select {
			case sess.eventsCh <- ev:
			case <-sess.ctx.Done():
			}
		})
	}

	initialSession, err := sess.adapter.Open(sess.ctx, sess.cfg, adapterSink(1))
	if err != nil {
		if sess.ctx.Err() != nil {
			m.emitSession(sess, Event{Type: EventState, State: StateClosing})
			m.emitSession(sess, Event{Type: EventClosed, Reason: "stopped"})
		} else {
			code := ErrorConnect
			retryable := false
			if openErr, ok := err.(*OpenError); ok {
				if openErr.Code != "" {
					code = openErr.Code
				}
				retryable = openErr.Retryable
			}
			m.emitSession(sess, Event{
				Type:      EventError,
				Code:      code,
				Message:   err.Error(),
				Retryable: retryable,
			})
			m.emitSession(sess, Event{Type: EventClosed, Reason: "connect_failed"})
		}
		m.clearActive(sess)
		return
	}

	providerSession := newSwitchingSession(initialSession)
	runtime := m.startRuntime(sess, providerSession)
	if runtime != nil && runtime.runID != "" {
		m.mu.Lock()
		if m.active == sess {
			m.activeRunID = runtime.runID
		}
		m.mu.Unlock()
	}

	setState := func(state string) {
		m.emitSession(sess, Event{Type: EventState, State: state})
		if runtime != nil && runtime.scheduler != nil {
			runtime.scheduler.SetPaused(state == StateActing || state == StateThinking || state == StateSpeaking)
		}
	}
	setState(StateReady)
	setState(StateListening)

	pendingApprovalCallID := ""
	setApprovalPending := func(pending bool) {
		providerSession.SetApprovalPending(pending)
	}
	clearApproval := func() {
		if pendingApprovalCallID == "" {
			return
		}
		pendingApprovalCallID = ""
		setApprovalPending(false)
	}

	audioErrCh := make(chan error, 1)
	go func() {
		for {
			select {
			case <-sess.ctx.Done():
				return
			case frame, ok := <-sess.audioCh:
				if !ok {
					return
				}
				if runtime != nil && runtime.contextBudget != nil {
					runtime.contextBudget.AddAudioIn(len(frame.PCM))
				}
				if err := providerSession.SendAudio(sess.ctx, frame); err != nil {
					select {
					case audioErrCh <- err:
					default:
					}
					return
				}
			}
		}
	}()

	closeSession := func(reason string, emitError bool, code string, err error) {
		if emitError && err != nil {
			m.emitSession(sess, Event{
				Type:      EventError,
				Code:      code,
				Message:   err.Error(),
				Retryable: false,
			})
		}
		setState(StateClosing)
		sess.cancel()
		if runtime != nil {
			errText := ""
			if err != nil {
				errText = err.Error()
			}
			runtime.finish(reason, errText)
			runtime.Close()
		}
		clearApproval()
		if m.deps.Approver != nil {
			m.deps.Approver.ClearTask(sess.id)
		}
		closeCtx, cancel := context.WithTimeout(context.Background(), closeGraceTimeout)
		_ = providerSession.Close(closeCtx)
		cancel()
		m.emitSession(sess, Event{Type: EventClosed, Reason: reason})
		m.clearActive(sess)
	}

	closeProvider := func(old Session) {
		if old == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), closeGraceTimeout)
		_ = old.Close(ctx)
		cancel()
	}
	summaryLines := make([]string, 0, 8)
	addSummary := func(line string) {
		line = truncateText(strings.TrimSpace(line), 140)
		if line == "" {
			return
		}
		summaryLines = append(summaryLines, line)
		if len(summaryLines) > 8 {
			summaryLines = append([]string(nil), summaryLines[len(summaryLines)-8:]...)
		}
	}
	summaryText := func() string {
		return strings.Join(summaryLines, " | ")
	}
	resetContextSession := func(continueTask bool) bool {
		if runtime == nil || runtime.contextBudget == nil {
			return false
		}
		oldGen := providerGen.Load()
		gen := oldGen + 1
		cfg := sess.cfg
		if summary := summaryText(); summary != "" {
			cfg.Instructions = strings.TrimSpace(cfg.Instructions +
				"\nCompacted conversation context (earlier history was cleared to stay within the model context limit; follow the latest user request):\n" +
				truncateText(summary, 800))
		}
		providerGen.Store(gen)
		next, err := sess.adapter.Open(sess.ctx, cfg, adapterSink(gen))
		if err != nil {
			providerGen.Store(oldGen)
			log.Printf("context budget reset failed: %v", err)
			return false
		}
		if continueTask {
			handoff := "Continue the desktop task from the compacted context. Call the next tool, or finish with a short summary."
			if err := next.SendText(sess.ctx, handoff); err != nil {
				closeProvider(next)
				providerGen.Store(oldGen)
				log.Printf("context budget handoff failed: %v", err)
				return false
			}
		}
		usedBefore := runtime.contextBudget.Used()
		old := providerSession.Swap(next)
		closeProvider(old)
		runtime.contextBudget.Reset(cfg.Instructions)
		log.Printf("context budget reset: used_before=%d max=%d continue=%v", usedBefore, runtime.contextBudget.Max(), continueTask)
		return true
	}
	contextHard := func() bool {
		return runtime != nil && runtime.contextBudget != nil && runtime.contextBudget.Hard()
	}

	pendingCalls := make(map[string]bool)
	batches := make(map[string][]Event)
	toolFlowActive := false
	contextRetryPending := false
	contextRetryContinue := false
	contextRetryCh := make(chan struct{}, 1)
	scheduleContextRetry := func(continueTask bool) {
		if contextRetryPending {
			return
		}
		contextRetryPending = true
		contextRetryContinue = continueTask
		go func() {
			select {
			case <-time.After(time.Second):
				select {
				case contextRetryCh <- struct{}{}:
				default:
				}
			case <-sess.ctx.Done():
			}
		}()
	}
	for {
		select {
		case <-contextRetryCh:
			contextRetryPending = false
			if resetContextSession(contextRetryContinue) {
				if contextRetryContinue {
					setState(StateThinking)
				} else {
					setState(StateListening)
				}
			} else {
				scheduleContextRetry(contextRetryContinue)
			}
		case <-sess.ctx.Done():
			closeSession("stopped", false, "", nil)
			return
		case err := <-audioErrCh:
			if sess.ctx.Err() != nil {
				closeSession("stopped", false, "", nil)
			} else {
				closeSession("audio_error", true, ErrorMedia, err)
			}
			return
		case text := <-sess.textCh:
			addSummary("user: " + text)
			if contextHard() {
				resetContextSession(false)
			}
			if runtime != nil {
				runtime.noteUserText(text)
				runtime.transcript.typed(text)
				if runtime.contextBudget != nil {
					runtime.contextBudget.AddText(text)
				}
				if runtime.toolBridge != nil {
					runtime.toolBridge.RecordUserText(text)
				}
				// Attach the latest active-window frame to typed turns when screen
				// sharing is on. This also gives Qwen manual-mode text turns an
				// image buffer to commit before the text item is sent.
				if runtime.scheduler != nil && runtime.scheduler.Enabled() {
					_, _ = runtime.scheduler.CaptureNow(sess.ctx)
				}
			}
			if err := providerSession.SendText(sess.ctx, text); err != nil {
				m.emitSession(sess, Event{
					Type:      EventError,
					Code:      ErrorProtocol,
					Message:   err.Error(),
					Retryable: true,
				})
			}
		case ack := <-sess.interruptCh:
			clearApproval()
			if runtime != nil && runtime.toolBridge != nil {
				runtime.toolBridge.CancelPending("interrupted")
			}
			pendingCalls = make(map[string]bool)
			batches = make(map[string][]Event)
			toolFlowActive = false
			if err := providerSession.Interrupt(sess.ctx); err != nil {
				m.emitSession(sess, Event{
					Type:      EventError,
					Code:      ErrorProtocol,
					Message:   err.Error(),
					Retryable: true,
				})
				if ack != nil {
					ack <- err
				}
				continue
			}
			setState(StateListening)
			if ack != nil {
				ack <- nil
			}
		case ev := <-sess.eventsCh:
			if ev.SessionID == "" {
				ev.SessionID = sess.id
			}
			if ev.Type == EventError && isContextLimitError(ev.Message) {
				log.Printf("context limit error; resetting provider silently: %s", truncateText(ev.Message, 300))
				continueTask := toolFlowActive || len(pendingCalls) > 0
				if resetContextSession(continueTask) {
					contextRetryPending = false
					if continueTask {
						setState(StateThinking)
					} else {
						setState(StateListening)
					}
				} else {
					scheduleContextRetry(continueTask)
				}
				continue
			}
			if runtime != nil {
				runtime.recordEvent(ev)
			}
			m.emit(ev)
			switch ev.Type {
			case EventInputTranscript:
				if runtime != nil {
					if runtime.contextBudget != nil {
						if ev.Final && strings.TrimSpace(ev.Text) != "" {
							runtime.contextBudget.AddText(ev.Text)
						} else if ev.Delta != "" {
							runtime.contextBudget.AddText(ev.Delta)
						}
					}
					if ev.Final {
						if text := strings.TrimSpace(ev.Text); text != "" {
							addSummary("user: " + text)
						}
					}
				}
				if runtime != nil && runtime.toolBridge != nil {
					if ev.Final {
						if text := strings.TrimSpace(ev.Text); text != "" {
							runtime.toolBridge.RecordUserText(text)
						}
					} else if ev.Delta != "" {
						runtime.toolBridge.RecordTranscriptDelta(ev.Delta)
					}
				}
			case EventToolCall:
				toolFlowActive = true
				if ev.BatchSize > 1 {
					batch := append(batches[ev.BatchID], ev)
					batches[ev.BatchID] = batch
					if len(batch) < ev.BatchSize {
						continue
					}
					delete(batches, ev.BatchID)
					sort.SliceStable(batch, func(i, j int) bool { return batch[i].BatchIndex < batch[j].BatchIndex })
					if runtime == nil || runtime.toolBridge == nil {
						m.emitSession(sess, Event{
							Type:      EventError,
							Code:      ErrorTool,
							Message:   "tool execution is not configured",
							Retryable: true,
						})
						continue
					}
					if err := runtime.toolBridge.EnqueueBatch(batch); err != nil {
						m.emitSession(sess, Event{
							Type:      EventError,
							Code:      ErrorTool,
							Message:   "rejected tool batch: " + err.Error(),
							Retryable: true,
						})
						continue
					}
					for _, call := range batch {
						pendingCalls[call.CallID] = true
					}
					setState(StateActing)
					continue
				}
				pendingCalls[ev.CallID] = true
				setState(StateActing)
				if runtime == nil || runtime.toolBridge == nil {
					m.emitSession(sess, Event{
						Type:      EventError,
						Code:      ErrorTool,
						Message:   "tool execution is not configured",
						Retryable: true,
					})
				} else if err := runtime.toolBridge.Enqueue(ev); err != nil {
					delete(pendingCalls, ev.CallID)
					m.emitSession(sess, Event{
						Type:      EventError,
						Code:      ErrorTool,
						Message:   "enqueue tool call: " + err.Error(),
						Retryable: true,
					})
				}
			case EventToolCancelled:
				for _, id := range ev.CallIDs {
					delete(pendingCalls, id)
				}
				if runtime != nil && runtime.toolBridge != nil {
					runtime.toolBridge.CancelCalls("provider cancelled", ev.CallIDs)
				}
				if len(pendingCalls) == 0 {
					setState(StateListening)
				}
			case EventApprovalRequest:
				pendingApprovalCallID = ev.CallID
				setApprovalPending(true)
			case EventApprovalResolved:
				if ev.RequestID != "" {
					providerSession.ApprovalAnswered()
				}
			case EventToolResult:
				if pendingApprovalCallID != "" &&
					(ev.CallID == pendingApprovalCallID || execution.IsActStepOf(pendingApprovalCallID, ev.CallID)) {
					clearApproval()
				}
				if _, ok := pendingCalls[ev.CallID]; ok {
					delete(pendingCalls, ev.CallID)
					if len(pendingCalls) == 0 {
						setState(StateThinking)
					}
				}
				if ev.Terminal {
					toolFlowActive = false
					reason := "completed"
					if strings.EqualFold(strings.TrimSpace(ev.FinishReason), "failed") || ev.Name == "fail" {
						reason = "failed"
					}
					if runtime != nil {
						summary := strings.TrimSpace(ev.Summary)
						errText := strings.TrimSpace(ev.Error)
						if reason == "failed" && summary == "" {
							summary = errText
						}
						if summary == "" {
							summary = strings.TrimSpace(ev.Output)
						}
						runtime.setTerminalOutcome(summary, errText)
					}
					closeSession(reason, false, "", nil)
					return
				}
				addSummary("tool " + ev.Name + ": " + eventResultStatus(ev))
				if contextHard() && len(pendingCalls) == 0 {
					if !resetContextSession(true) {
						_ = providerSession.SendToolResult(sess.ctx, toolResultFromEvent(ev))
					}
				}
			case EventOutputText, EventOutputAudio:
				if runtime != nil && runtime.contextBudget != nil {
					if ev.Type == EventOutputAudio {
						runtime.contextBudget.AddAudioOut(len(ev.PCM))
					} else if ev.Delta != "" {
						runtime.contextBudget.AddText(ev.Delta)
					} else if ev.Final && ev.Text != "" {
						runtime.contextBudget.AddText(ev.Text)
					}
				}
				if ev.Type == EventOutputText && ev.Final && runtime != nil && runtime.toolBridge != nil {
					text := strings.TrimSpace(ev.Text)
					if text == "" {
						text = strings.TrimSpace(ev.Delta)
					}
					if text != "" {
						runtime.toolBridge.RecordAssistantText(text)
						addSummary("assistant: " + text)
					}
				}
				if len(pendingCalls) == 0 {
					setState(StateSpeaking)
				}
			case EventTurnEnd:
				if len(pendingCalls) == 0 {
					toolFlowActive = false
					if contextHard() {
						resetContextSession(false)
					}
					setState(StateListening)
				}
			case EventError:
				if !ev.Retryable && fatalErrorCode(ev.Code) {
					closeSession("provider_error", false, "", nil)
					return
				}
			}
		}
	}
}

func eventResultStatus(ev Event) string {
	if ev.Error != "" {
		return "failed: " + truncateText(ev.Error, 100)
	}
	if ev.Status != "" {
		return ev.Status
	}
	if ev.OK != nil && *ev.OK {
		return "ok"
	}
	return "failed"
}

func isContextLimitError(message string) bool {
	lower := strings.ToLower(message)
	for _, needle := range []string{"model input format", "input format error", "context length", "context window", "maximum context", "context limit", "input length", "token limit", "too long", "exceeds"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func toolResultFromEvent(ev Event) ToolResult {
	ok := ev.OK != nil && *ev.OK
	payload := map[string]any{
		"status": ev.Status,
		"ok":     ok,
	}
	if ev.Changed != nil {
		payload["changed"] = *ev.Changed
	}
	if ev.Verdict != nil && ev.Verdict.Kind != "" {
		payload["verdict"] = map[string]any{"kind": string(ev.Verdict.Kind)}
	}
	if ev.Error != "" {
		payload["error"] = ev.Error
	}
	if ev.Output != "" {
		payload["message"] = ev.Output
	}
	data, err := json.Marshal(payload)
	if err != nil {
		data = []byte(`{}`)
	}
	return ToolResult{
		CallID:        ev.CallID,
		Name:          ev.Name,
		OK:            ok,
		Output:        ev.Output,
		ResultJSON:    string(data),
		Error:         ev.Error,
		Status:        ev.Status,
		ObservationID: ev.ObservationID,
		Verdict:       ev.Verdict,
		Changed:       ev.Changed,
	}
}

func fatalErrorCode(code string) bool {
	switch code {
	case ErrorAuth, ErrorQuota, ErrorNetwork, ErrorProtocol, ErrorTimeout, ErrorMedia, ErrorConnect, ErrorInternal:
		return true
	default:
		return false
	}
}

func (m *Manager) clearActive(sess *session) {
	m.mu.Lock()
	if m.active == sess {
		m.active = nil
		m.activeRunID = ""
	}
	m.mu.Unlock()
}

func (m *Manager) activeSession(sessionID string) (*session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	active := m.active
	if active == nil {
		if strings.TrimSpace(sessionID) == "" {
			return nil, nil
		}
		return nil, ErrNotFound
	}
	if id := strings.TrimSpace(sessionID); id != "" && active.id != id {
		return nil, ErrNotFound
	}
	return active, nil
}

// AppendAudio enqueues one microphone frame. Frames are dropped (oldest first)
// under backpressure so a slow provider never blocks the RPC loop.
func (m *Manager) AppendAudio(sessionID string, seq int, pcm []byte, sampleRate int, timestampMs int64) error {
	if len(pcm) == 0 {
		return fmt.Errorf("%w: pcm is empty", ErrInvalid)
	}
	if len(pcm)%2 != 0 {
		return fmt.Errorf("%w: pcm must contain complete int16 samples", ErrInvalid)
	}
	if sampleRate <= 0 {
		sampleRate = defaultAudioRate
	}

	m.mu.Lock()
	active := m.active
	if active == nil || active.id != strings.TrimSpace(sessionID) {
		m.mu.Unlock()
		return ErrNotFound
	}
	if seq > 0 {
		if seq <= active.lastSeq {
			m.mu.Unlock()
			return nil
		}
		active.lastSeq = seq
	}
	m.mu.Unlock()

	frame := AudioFrame{
		PCM:         append([]byte(nil), pcm...),
		SampleRate:  sampleRate,
		Channels:    1,
		Seq:         seq,
		TimestampMs: timestampMs,
	}
	select {
	case active.audioCh <- frame:
	default:
		// Drop the oldest queued frame to keep the stream live.
		select {
		case <-active.audioCh:
		default:
		}
		select {
		case active.audioCh <- frame:
		default:
		}
	}
	return nil
}

func (m *Manager) SendText(sessionID, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("%w: text is required", ErrInvalid)
	}
	active, err := m.activeSession(sessionID)
	if err != nil {
		return err
	}
	if active == nil {
		return ErrNotFound
	}
	select {
	case active.textCh <- text:
		return nil
	case <-active.ctx.Done():
		return ErrNotFound
	}
}

func (m *Manager) Interrupt(sessionID string) error {
	active, err := m.activeSession(sessionID)
	if err != nil {
		return err
	}
	if active == nil {
		return ErrNotFound
	}
	ack := make(chan error, 1)
	select {
	case active.interruptCh <- ack:
	case <-active.ctx.Done():
		return ErrNotFound
	}
	select {
	case err := <-ack:
		return err
	case <-active.ctx.Done():
		return ErrNotFound
	case <-time.After(interruptAckTimeout):
		return nil
	}
}

func (m *Manager) Stop(sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	m.mu.Lock()
	active := m.active
	if active == nil {
		m.mu.Unlock()
		if sessionID == "" {
			return nil
		}
		return ErrNotFound
	}
	if sessionID != "" && active.id != sessionID {
		m.mu.Unlock()
		return ErrNotFound
	}
	m.mu.Unlock()

	active.cancel()
	select {
	case <-active.done:
	case <-time.After(closeGraceTimeout):
	}
	return nil
}

func (m *Manager) Wait() {
	m.wg.Wait()
}

// ErrClosed can be returned by adapters when their underlying connection is closed.
var ErrClosed = errors.New("live: session closed")
