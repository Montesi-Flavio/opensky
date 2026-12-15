package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/voice"
)

const (
	defaultVoiceMaxDuration = 60 * time.Second
	defaultSTTTimeout       = 15 * time.Second
)

type VoiceStartResult struct {
	SessionID string `json:"sessionId"`
	State     string `json:"state"`
}

type VoiceStopResult struct {
	OK        bool   `json:"ok"`
	SessionID string `json:"sessionId,omitempty"`
}

type VoiceCancelResult struct {
	OK bool `json:"ok"`
}

type voiceSession struct {
	id         string
	pcm        []byte
	processing bool
	cancel     context.CancelFunc
	stopAt     time.Time
}

type voiceManager struct {
	baseCtx     context.Context
	transcriber voice.Transcriber
	maxPCMBytes int
	sttTimeout  time.Duration
	wg          sync.WaitGroup

	mu          sync.Mutex
	nextSession int
	active      *voiceSession

	sinkMu sync.RWMutex
	sink   func(voice.Event) error
}

func newVoiceManager(cfg config.Config, baseCtx context.Context) *voiceManager {
	maxDuration := cfg.VoiceMaxDuration
	if maxDuration <= 0 {
		maxDuration = defaultVoiceMaxDuration
	}
	sttTimeout := cfg.STTTimeout
	if sttTimeout <= 0 {
		sttTimeout = defaultSTTTimeout
	}
	maxPCMBytes64 := int64(maxDuration) * int64(voice.SampleRate*2) / int64(time.Second)
	if maxPCMBytes64 < voice.BytesPerFrame {
		maxPCMBytes64 = voice.BytesPerFrame
	}
	return &voiceManager{
		baseCtx:     baseCtx,
		transcriber: voice.MockTranscriber{},
		maxPCMBytes: int(maxPCMBytes64),
		sttTimeout:  sttTimeout,
	}
}

func (m *voiceManager) SetTranscriber(t voice.Transcriber) {
	if t == nil {
		return
	}
	m.mu.Lock()
	m.transcriber = t
	m.mu.Unlock()
}

func (m *voiceManager) SetSink(sink func(voice.Event) error) {
	m.sinkMu.Lock()
	m.sink = sink
	m.sinkMu.Unlock()
}

func (m *voiceManager) emit(ev voice.Event) {
	m.sinkMu.RLock()
	sink := m.sink
	m.sinkMu.RUnlock()
	if sink != nil {
		_ = sink(ev)
	}
}

func (m *voiceManager) Start(sampleRate, channels int, format string) (VoiceStartResult, error) {
	if sampleRate != voice.SampleRate || channels != voice.Channels || format != voice.Format {
		return VoiceStartResult{}, &Error{
			Code: CodeInvalidParams,
			Message: fmt.Sprintf(
				"unsupported audio format; expected %d Hz, %d channel, %s",
				voice.SampleRate, voice.Channels, voice.Format,
			),
		}
	}
	m.mu.Lock()
	if m.active != nil {
		m.mu.Unlock()
		return VoiceStartResult{}, &Error{Code: CodeVoiceBusy, Message: "a voice session is already active"}
	}
	m.nextSession++
	session := &voiceSession{id: fmt.Sprintf("voice_%d", m.nextSession)}
	m.active = session
	id := session.id
	m.mu.Unlock()

	m.emit(voice.Event{Type: voice.EventState, SessionID: id, State: voice.StateListening})
	return VoiceStartResult{SessionID: id, State: voice.StateListening}, nil
}

func (m *voiceManager) AppendPCM(sessionID string, pcm []byte) error {
	if strings.TrimSpace(sessionID) == "" {
		return &Error{Code: CodeInvalidParams, Message: "sessionId is required"}
	}
	if len(pcm) == 0 {
		return &Error{Code: CodeInvalidParams, Message: "pcm is empty"}
	}
	if len(pcm)%2 != 0 {
		return &Error{Code: CodeInvalidParams, Message: "pcm must contain complete int16 samples"}
	}

	m.mu.Lock()
	active := m.active
	if active == nil || active.id != sessionID || active.processing {
		m.mu.Unlock()
		return &Error{Code: CodeVoiceNotFound, Message: "voice session is not listening"}
	}
	if len(active.pcm)+len(pcm) > m.maxPCMBytes {
		id := active.id
		m.active = nil
		m.mu.Unlock()
		m.emit(voice.Event{
			Type:      voice.EventError,
			SessionID: id,
			Code:      voice.CodeVoiceTooLong,
			Message:   "recording exceeded maximum duration",
		})
		m.emit(voice.Event{Type: voice.EventState, SessionID: id, State: voice.StateIdle})
		return &Error{Code: CodeInvalidParams, Message: "recording exceeded maximum duration"}
	}
	active.pcm = append(active.pcm, pcm...)
	m.mu.Unlock()
	return nil
}

func (m *voiceManager) Stop(sessionID string) (VoiceStopResult, error) {
	if strings.TrimSpace(sessionID) == "" {
		return VoiceStopResult{}, &Error{Code: CodeInvalidParams, Message: "sessionId is required"}
	}
	m.mu.Lock()
	active := m.active
	if active == nil || active.id != sessionID {
		m.mu.Unlock()
		return VoiceStopResult{}, &Error{Code: CodeVoiceNotFound, Message: "voice session not found"}
	}
	if active.processing {
		id := active.id
		m.mu.Unlock()
		return VoiceStopResult{OK: true, SessionID: id}, nil
	}
	active.processing = true
	active.stopAt = time.Now()
	pcm := active.pcm
	active.pcm = nil
	ctx, cancel := context.WithTimeout(m.baseCtx, m.sttTimeout)
	active.cancel = cancel
	transcriber := m.transcriber
	session := active
	m.wg.Add(1)
	m.mu.Unlock()

	m.emit(voice.Event{Type: voice.EventState, SessionID: session.id, State: voice.StateProcessing})
	go m.process(session, ctx, cancel, transcriber, pcm)
	return VoiceStopResult{OK: true, SessionID: session.id}, nil
}

func (m *voiceManager) process(
	session *voiceSession,
	ctx context.Context,
	cancel context.CancelFunc,
	transcriber voice.Transcriber,
	pcm []byte,
) {
	defer m.wg.Done()
	defer cancel()

	trimmed, err := voice.TrimSilence(pcm)
	if err != nil {
		if ctx.Err() != nil {
			m.finishCanceled(session)
			return
		}
		if errors.Is(err, voice.ErrNoSpeech) {
			m.finish(session, voice.Event{
				Type:      voice.EventError,
				SessionID: session.id,
				Code:      voice.CodeNoSpeech,
				Message:   "No speech detected",
			})
			return
		}
		m.finish(session, voice.Event{
			Type:      voice.EventError,
			SessionID: session.id,
			Code:      voice.CodeInvalidAudio,
			Message:   "Invalid audio input",
		})
		return
	}

	text, err := transcriber.Transcribe(ctx, voice.AudioClip{
		PCM:        trimmed.PCM,
		SampleRate: voice.SampleRate,
	})
	if err != nil {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				m.finish(session, voice.Event{
					Type:      voice.EventError,
					SessionID: session.id,
					Code:      voice.CodeSTTFailed,
					Message:   "transcription timed out",
				})
			} else {
				m.finishCanceled(session)
			}
			return
		}
		m.finish(session, voice.Event{
			Type:      voice.EventError,
			SessionID: session.id,
			Code:      voice.CodeSTTFailed,
			Message:   truncateVoiceError(err.Error()),
		})
		return
	}

	text = strings.TrimSpace(text)
	if text == "" {
		m.finish(session, voice.Event{
			Type:      voice.EventError,
			SessionID: session.id,
			Code:      voice.CodeEmptyTranscript,
			Message:   "No speech recognized",
		})
		return
	}

	processingMs := int(time.Since(session.stopAt).Milliseconds())
	if processingMs < 0 {
		processingMs = 0
	}
	m.finish(session, voice.Event{
		Type:         voice.EventTranscript,
		SessionID:    session.id,
		Text:         text,
		Final:        true,
		DurationMs:   trimmed.DurationMs,
		ProcessingMs: processingMs,
	})
}

// finish emits the final event(s) and then voice_state idle, but only if this
// session is still the active one.
func (m *voiceManager) finish(session *voiceSession, ev voice.Event) {
	m.mu.Lock()
	if m.active != session {
		m.mu.Unlock()
		return
	}
	m.active = nil
	m.mu.Unlock()

	m.emit(ev)
	m.emit(voice.Event{Type: voice.EventState, SessionID: session.id, State: voice.StateIdle})
}

// finishCanceled clears the active session without emitting a transcript when
// the session was canceled or the sidecar is shutting down.
func (m *voiceManager) finishCanceled(session *voiceSession) {
	m.mu.Lock()
	if m.active == session {
		m.active = nil
	}
	m.mu.Unlock()
}

func (m *voiceManager) Cancel(sessionID string) (VoiceCancelResult, error) {
	m.mu.Lock()
	active := m.active
	if active == nil {
		m.mu.Unlock()
		return VoiceCancelResult{OK: true}, nil
	}
	if strings.TrimSpace(sessionID) != "" && active.id != sessionID {
		m.mu.Unlock()
		return VoiceCancelResult{}, &Error{Code: CodeVoiceNotFound, Message: "voice session not found"}
	}
	m.active = nil
	cancel := active.cancel
	id := active.id
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.emit(voice.Event{Type: voice.EventState, SessionID: id, State: voice.StateIdle})
	return VoiceCancelResult{OK: true}, nil
}

func (m *voiceManager) Wait() {
	m.wg.Wait()
}

func truncateVoiceError(message string) string {
	message = strings.TrimSpace(message)
	runes := []rune(message)
	if len(runes) > 300 {
		message = string(runes[:300])
	}
	if message == "" {
		message = "speech recognition failed"
	}
	return message
}
