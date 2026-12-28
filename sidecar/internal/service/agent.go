package service

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/execution"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/speech"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type activeAgentSession struct {
	id      string
	runID   string
	runDir  string
	session *agent.Session
	journal *live.EventJournal

	mu                sync.Mutex
	meta              store.RunMeta
	finished          bool
	approvalCallID    string
	approvalRequestID string

	ctx    context.Context
	cancel context.CancelFunc

	audioMu       sync.Mutex
	audioPCM      []byte
	audioRate     int
	audioChannels int
}

const (
	// agentRunText names a run until the user says something.
	agentRunText = "Agent session"

	// agentRunMode is the mode of agent runs in the history, where realtime
	// runs have their provider.
	agentRunMode = "agent"

	maxAgentAudioBytes   = 50 * 1024 * 1024
	maxAgentAudioSeconds = 500.0
)

// RegisterAgentPlanner registers one turn-based planner client by id. Real
// provider adapters and test mocks register through this seam.
func (s *Service) RegisterAgentPlanner(id string, p planner.Planner) {
	if s == nil || p == nil {
		return
	}
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return
	}
	s.plannersMu.Lock()
	if s.planners == nil {
		s.planners = make(map[string]planner.Planner)
	}
	s.planners[id] = p
	s.plannersMu.Unlock()
}

func (s *Service) agentPlanner(id string) (planner.Planner, bool) {
	s.plannersMu.RLock()
	p, ok := s.planners[strings.ToLower(strings.TrimSpace(id))]
	s.plannersMu.RUnlock()
	return p, ok
}

func (s *Service) activeAgentRunID() string {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if s.activeAgent == nil {
		return ""
	}
	return s.activeAgent.runID
}

// StartAgent creates one turn-based agent session, recording it in the local
// run store and routing its events through the shared live.event sink.
func (s *Service) StartAgent(params protocol.AgentStartParams) (protocol.AgentStartResult, error) {
	plannerID := strings.ToLower(strings.TrimSpace(params.Planner))
	if plannerID == "" {
		return protocol.AgentStartResult{}, &Error{Code: CodeInvalidParams, Message: "planner is required"}
	}
	p, ok := s.agentPlanner(plannerID)
	if !ok {
		return protocol.AgentStartResult{}, &Error{Code: CodeInvalidParams, Message: fmt.Sprintf("unknown planner %q", params.Planner)}
	}
	modelID := strings.TrimSpace(params.Model)
	if modelID == "" {
		switch plannerID {
		case "minimax":
			modelID = s.cfg.PlannerModel
		case "deepseek":
			modelID = s.cfg.DeepSeekModel
		case "qwen":
			modelID = s.cfg.QwenModel
		case "claude":
			modelID = s.cfg.ClaudeModel
		}
	}

	continuedFrom, conversation, err := s.earlierConversation(agentRunMode, params.ContinueRunID, params.ContinueRecent)
	if err != nil {
		return protocol.AgentStartResult{}, err
	}

	s.sessionMu.Lock()
	if s.activeAgent != nil {
		s.sessionMu.Unlock()
		return protocol.AgentStartResult{}, &Error{Code: CodeAgentBusy, Message: "an agent session is already active"}
	}
	if s.live != nil && s.live.Active() {
		s.sessionMu.Unlock()
		return protocol.AgentStartResult{}, &Error{Code: CodeAgentBusy, Message: "a realtime session is already active"}
	}

	id := fmt.Sprintf("agent_%d", time.Now().UnixNano())
	runDir := filepath.Join(s.cfg.DataDir, "runs", id)
	if err := store.WriteRunMeta(runDir, store.RunMeta{
		RunID:     id,
		TaskID:    id,
		Text:      agentRunText,
		StartedAt: time.Now().UTC(),
		Policy:    s.cfg.Policy,
		Mode:      agentRunMode,
		Model:     modelID,

		ContinuedFrom: continuedFrom,
	}); err != nil {
		s.sessionMu.Unlock()
		return protocol.AgentStartResult{}, fmt.Errorf("write agent run metadata: %w", err)
	}
	journal, err := store.NewFileJournal(filepath.Join(runDir, "journal.jsonl"))
	if err != nil {
		s.sessionMu.Unlock()
		return protocol.AgentStartResult{}, fmt.Errorf("open agent journal: %w", err)
	}
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: filepath.Join(runDir, "frames")})
	if err != nil {
		_ = journal.Close()
		s.sessionMu.Unlock()
		return protocol.AgentStartResult{}, fmt.Errorf("open agent frame store: %w", err)
	}

	state := tools.NewRunState()
	grounder, definitionOptions := s.groundingForSession(live.Config{})
	definitionOptions.FileSearch = params.FileSearch
	registry := s.registry
	if !params.FileSearch {
		// Searching the disks is opt-in, as in realtime sessions.
		registry = registry.Without(tools.FindFilesToolName)
	}
	env := tools.ToolEnv{
		Desktop:           s.bridge,
		Frames:            frames,
		State:             state,
		SettleDelay:       tools.DefaultActionSettle,
		SettleMax:         tools.DefaultActionSettleMax,
		Grounder:          grounder,
		DefinitionOptions: definitionOptions,
		SkipReadBack:      !s.features.Verifier,
	}
	agentCtx, agentCancel := context.WithCancel(s.baseCtx)
	active := &activeAgentSession{
		id:      id,
		runID:   id,
		runDir:  runDir,
		journal: live.NewEventJournal(journal, id, params.SaveTranscript),
		ctx:     agentCtx,
		cancel:  agentCancel,
		meta: store.RunMeta{
			RunID:     id,
			TaskID:    id,
			Text:      agentRunText,
			StartedAt: time.Now().UTC(),
			Policy:    s.cfg.Policy,
			Mode:      agentRunMode,
			Model:     modelID,

			ContinuedFrom: continuedFrom,
		},
	}
	emit := func(ev live.Event) { s.handleAgentEvent(active, ev) }
	exec := execution.NewExecutor(id, execution.Dependencies{
		Bridge:   s.bridge,
		Tools:    registry,
		Approver: s.approver,
		Grants:   s.approver,
		PolicyConfig: policy.Config{
			Mode:              policy.Mode(s.cfg.Policy),
			MaxActions:        s.cfg.MaxActions,
			MinActionInterval: s.cfg.MinActionInterval,
			SkipRiskClass:     !s.features.RiskGate,
		},
		SettleDelay:     tools.DefaultActionSettle,
		SettleMax:       tools.DefaultActionSettleMax,
		Grounder:        grounder,
		ClarifyMode:     s.clarifyMode,
		ClarifyAnalyzer: s.clarifyAnalyzer,
		DisableStale:    !s.features.StaleCheck,
		DisableVerifier: !s.features.Verifier,
		DisableFencing:  !s.features.Fencing,
	}, state, env, emit, execution.Options{
		ApprovalTimeout: s.cfg.ApprovalTimeout,
	})

	instructions := strings.TrimSpace(params.Instructions)
	if instructions == "" {
		instructions = defaultLiveInstructions + "\nCurrent policy mode: " + s.cfg.Policy + "."
		if params.FileSearch {
			instructions += "\n" + fileSearchInstructions
		}
		if grounder != nil {
			instructions += "\n" + groundingInstructions
		}
	}
	instructions += conversation
	agentSess, err := agent.NewSession(agent.Config{
		SessionID:    id,
		Instructions: instructions,
		Planner:      p,
		Executor:     exec,
		Tools:        registry,
		ToolOptions:  definitionOptions,
		State:        state,
		Emit:         emit,
	})
	if err != nil {
		agentCancel()
		_ = journal.Close()
		s.sessionMu.Unlock()
		return protocol.AgentStartResult{}, err
	}
	active.session = agentSess
	s.activeAgent = active
	s.sessionMu.Unlock()

	s.handleAgentEvent(active, live.Event{
		Type:      live.EventState,
		SessionID: id,
		State:     live.StateReady,
	})
	return protocol.AgentStartResult{
		SessionID: id,
		Mode:      agentRunMode,
		Planner:   plannerID,
		Model:     modelID,
		State:     live.StateReady,

		ContinuedFrom: continuedFrom,
	}, nil
}

// SetAgentTranscriber configures the speech-to-text implementation used by
// agent.audio.commit.
func (s *Service) SetAgentTranscriber(tr speech.Transcriber) {
	if s == nil {
		return
	}
	s.transcriberMu.Lock()
	s.transcriber = tr
	s.transcriberMu.Unlock()
}

func (s *Service) agentTranscriber() speech.Transcriber {
	s.transcriberMu.RLock()
	tr := s.transcriber
	s.transcriberMu.RUnlock()
	return tr
}

// SetAgentSynthesizer configures the text-to-speech implementation used to
// speak agent final answers.
func (s *Service) SetAgentSynthesizer(synth speech.Synthesizer) {
	if s == nil {
		return
	}
	s.synthesizerMu.Lock()
	s.synthesizer = synth
	s.synthesizerMu.Unlock()
}

func (s *Service) agentSynthesizer() speech.Synthesizer {
	s.synthesizerMu.RLock()
	synth := s.synthesizer
	s.synthesizerMu.RUnlock()
	return synth
}

// AppendAgentAudio buffers one push-to-talk PCM16 mono 16 kHz chunk for the
// active agent session until agent.audio.commit.
func (s *Service) AppendAgentAudio(sessionID string, seq int, pcm []byte, sampleRate int, timestampMs int64) error {
	sessionID = strings.TrimSpace(sessionID)
	s.sessionMu.Lock()
	active := s.activeAgent
	s.sessionMu.Unlock()
	if active == nil || active.id != sessionID {
		return &Error{Code: CodeAgentNotFound, Message: "agent session not found"}
	}
	if len(pcm) == 0 {
		return nil
	}
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	const channels = 1
	active.audioMu.Lock()
	defer active.audioMu.Unlock()
	if active.audioRate != 0 && active.audioRate != sampleRate {
		return &Error{Code: CodeInvalidParams, Message: "audio sample rate changed during utterance; commit or stop the session"}
	}
	if active.audioChannels != 0 && active.audioChannels != channels {
		return &Error{Code: CodeInvalidParams, Message: "audio channel count changed during utterance"}
	}
	if len(active.audioPCM)+len(pcm) > maxAgentAudioBytes {
		return &Error{Code: CodeInvalidParams, Message: "captured audio exceeds 50 MB; shorten the utterance"}
	}
	total := len(active.audioPCM) + len(pcm)
	seconds := float64(total) / float64(sampleRate*channels*2)
	if seconds > maxAgentAudioSeconds {
		return &Error{Code: CodeInvalidParams, Message: "captured audio exceeds 500 seconds"}
	}
	active.audioRate = sampleRate
	active.audioChannels = channels
	active.audioPCM = append(active.audioPCM, pcm...)
	return nil
}

// CommitAgentAudio ends the current push-to-talk utterance, transcribes it
// through the configured STT provider, and submits the transcript to the agent.
func (s *Service) CommitAgentAudio(ctx context.Context, sessionID string) (protocol.AgentAudioCommitResult, error) {
	sessionID = strings.TrimSpace(sessionID)
	s.sessionMu.Lock()
	active := s.activeAgent
	s.sessionMu.Unlock()
	if active == nil || active.id != sessionID {
		return protocol.AgentAudioCommitResult{}, &Error{Code: CodeAgentNotFound, Message: "agent session not found"}
	}
	active.audioMu.Lock()
	pcm := append([]byte(nil), active.audioPCM...)
	rate := active.audioRate
	channels := active.audioChannels
	active.audioPCM = nil
	active.audioRate = 0
	active.audioChannels = 0
	active.audioMu.Unlock()
	if len(pcm) == 0 {
		return protocol.AgentAudioCommitResult{}, &Error{Code: CodeInvalidParams, Message: "no audio captured"}
	}
	if rate <= 0 {
		rate = 16000
	}
	if channels <= 0 {
		channels = 1
	}
	tr := s.agentTranscriber()
	if tr == nil {
		return protocol.AgentAudioCommitResult{}, &Error{Code: CodeSpeechUnavailable, Message: "speech transcription is not configured"}
	}
	s.handleAgentEvent(active, live.Event{
		Type:      live.EventState,
		SessionID: active.id,
		State:     live.StateTranscribing,
	})
	transcript, err := tr.Transcribe(ctx, speech.AudioClip{
		PCM:        pcm,
		SampleRate: rate,
		Channels:   channels,
		Format:     "pcm16",
	})
	if err != nil {
		s.handleAgentEvent(active, live.Event{
			Type:      live.EventError,
			SessionID: active.id,
			Code:      live.ErrorInternal,
			Message:   "transcription failed: " + err.Error(),
			Retryable: true,
		})
		s.handleAgentEvent(active, live.Event{Type: live.EventState, SessionID: active.id, State: live.StateReady})
		return protocol.AgentAudioCommitResult{}, err
	}
	text := strings.TrimSpace(transcript.Text)
	if text == "" {
		s.handleAgentEvent(active, live.Event{
			Type:      live.EventError,
			SessionID: active.id,
			Code:      live.ErrorInternal,
			Message:   "transcription returned empty text",
			Retryable: true,
		})
		s.handleAgentEvent(active, live.Event{Type: live.EventState, SessionID: active.id, State: live.StateReady})
		return protocol.AgentAudioCommitResult{}, &Error{Code: CodeInvalidParams, Message: "transcription returned empty text"}
	}
	active.mu.Lock()
	approvalPending := active.approvalCallID != ""
	active.mu.Unlock()
	if approvalPending {
		// While an approval is pending, the utterance is a deterministic
		// approve/deny answer handled by the trusted UI, not a new task turn.
		s.handleAgentEvent(active, live.Event{
			Type:      live.EventInputTranscript,
			SessionID: active.id,
			Text:      text,
			Final:     true,
		})
		s.handleAgentEvent(active, live.Event{
			Type:      live.EventState,
			SessionID: active.id,
			State:     live.StateThinking,
		})
		return protocol.AgentAudioCommitResult{OK: true, SessionID: active.id, Transcript: text}, nil
	}
	if err := active.session.SubmitUserText(ctx, text); err != nil {
		return protocol.AgentAudioCommitResult{}, err
	}
	return protocol.AgentAudioCommitResult{OK: true, SessionID: active.id, Transcript: text}, nil
}

// SendAgentText submits one user message to the active agent session.
func (s *Service) SendAgentText(ctx context.Context, sessionID, text string) error {
	sessionID = strings.TrimSpace(sessionID)
	s.sessionMu.Lock()
	active := s.activeAgent
	s.sessionMu.Unlock()
	if active == nil || active.id != sessionID {
		return &Error{Code: CodeAgentNotFound, Message: "agent session not found"}
	}
	return active.session.SubmitUserText(ctx, text)
}

// InterruptAgent cancels the current agent planner/tool turn.
func (s *Service) InterruptAgent(sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	s.sessionMu.Lock()
	active := s.activeAgent
	s.sessionMu.Unlock()
	if active == nil || active.id != sessionID {
		return &Error{Code: CodeAgentNotFound, Message: "agent session not found"}
	}
	active.session.Interrupt()
	return nil
}

// StopAgent closes the active agent session and finalizes its run record.
func (s *Service) StopAgent(sessionID string) (protocol.AgentStopResult, error) {
	sessionID = strings.TrimSpace(sessionID)
	s.sessionMu.Lock()
	active := s.activeAgent
	if active == nil || active.id != sessionID {
		s.sessionMu.Unlock()
		return protocol.AgentStopResult{}, &Error{Code: CodeAgentNotFound, Message: "agent session not found"}
	}
	s.activeAgent = nil
	s.sessionMu.Unlock()
	s.finishAgent(active, "stopped")
	return protocol.AgentStopResult{OK: true, SessionID: sessionID}, nil
}

func (s *Service) finishAgent(active *activeAgentSession, reason string) {
	if active == nil {
		return
	}
	if active.session != nil {
		active.session.Close()
	}
	if active.cancel != nil {
		active.cancel()
	}
	active.audioMu.Lock()
	active.audioPCM = nil
	active.audioRate = 0
	active.audioChannels = 0
	active.audioMu.Unlock()
	active.mu.Lock()
	active.approvalCallID = ""
	active.approvalRequestID = ""
	if !active.finished {
		active.finished = true
		now := time.Now().UTC()
		active.meta.FinishedAt = &now
		active.meta.FinishReason = reason
		_ = store.WriteRunMeta(active.runDir, active.meta)
	}
	active.mu.Unlock()
	s.handleAgentEvent(active, live.Event{
		Type:      live.EventClosed,
		SessionID: active.id,
		Reason:    reason,
	})
	if active.journal != nil {
		active.mu.Lock()
		active.journal.Close(active.id, reason)
		active.mu.Unlock()
	}
}

func (s *Service) handleAgentEvent(active *activeAgentSession, ev live.Event) {
	if active == nil {
		return
	}
	if ev.SessionID == "" {
		ev.SessionID = active.id
	}
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	active.mu.Lock()
	if active.journal != nil {
		active.journal.Record(ev)
	}
	if ev.Type == live.EventInputTranscript && ev.Final && strings.TrimSpace(ev.Text) != "" && active.meta.Text == agentRunText {
		active.meta.Text = truncateRunText(ev.Text, 120)
		if !active.finished {
			_ = store.WriteRunMeta(active.runDir, active.meta)
		}
	}
	switch ev.Type {
	case live.EventApprovalRequest:
		active.approvalCallID = ev.CallID
		active.approvalRequestID = ev.RequestID
	case live.EventApprovalResolved:
		// Also when the approval was for a step of act, whose result has the id
		// of act itself: the next utterance is a request again.
		active.approvalCallID = ""
		active.approvalRequestID = ""
	case live.EventToolResult:
		if active.approvalCallID != "" && ev.CallID == active.approvalCallID {
			active.approvalCallID = ""
			active.approvalRequestID = ""
		}
	}
	active.mu.Unlock()
	s.emitSessionEvent(ev)
	if ev.Type == live.EventOutputText && ev.Final && strings.TrimSpace(ev.Text) != "" {
		speak := true
		if ev.Data != nil {
			if v, ok := ev.Data["speak"].(bool); ok {
				speak = v
			}
		}
		if speak {
			s.speakAgentText(active, ev.Text)
		}
	}
}

func (s *Service) speakAgentText(active *activeAgentSession, text string) {
	synth := s.agentSynthesizer()
	if synth == nil || active == nil {
		return
	}
	ctx := active.ctx
	if ctx == nil {
		ctx = s.baseCtx
	}
	audio, err := synth.Synthesize(ctx, text)
	if err != nil {
		active.mu.Lock()
		finished := active.finished
		active.mu.Unlock()
		if finished || ctx.Err() != nil {
			return
		}
		s.handleAgentEvent(active, live.Event{
			Type:      live.EventError,
			SessionID: active.id,
			Code:      live.ErrorInternal,
			Message:   "speech synthesis failed: " + err.Error(),
			Retryable: true,
		})
		return
	}
	active.mu.Lock()
	finished := active.finished
	active.mu.Unlock()
	if finished || len(audio.PCM) == 0 || ctx.Err() != nil {
		return
	}
	s.handleAgentEvent(active, live.Event{
		Type:      live.EventState,
		SessionID: active.id,
		State:     live.StateSpeaking,
	})
	s.handleAgentEvent(active, live.Event{
		Type:       live.EventOutputAudio,
		SessionID:  active.id,
		PCM:        audio.PCM,
		SampleRate: audio.SampleRate,
	})
}

func truncateRunText(value string, maxRunes int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= maxRunes {
		return string(runes)
	}
	return string(runes[:maxRunes]) + "…"
}
