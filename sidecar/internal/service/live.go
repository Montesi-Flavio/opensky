package service

import (
	"errors"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

// LiveStopResult is returned by live.stop.
type LiveStopResult struct {
	OK        bool   `json:"ok"`
	SessionID string `json:"sessionId,omitempty"`
}

// RegisterLiveAdapter adds a live provider adapter. Built-in mock is registered
// at service construction; real providers are registered at startup.
func (s *Service) RegisterLiveAdapter(adapter live.Adapter) {
	if s.live != nil {
		s.live.RegisterAdapter(adapter)
	}
}

func (s *Service) SetLiveSink(sink func(live.Event) error) {
	if s.live != nil {
		s.live.SetSink(sink)
	}
}

func (s *Service) ListLiveProviders() []live.ProviderInfo {
	if s.live == nil {
		return nil
	}
	return s.live.ListProviders()
}

func (s *Service) StartLive(cfg live.Config) (live.StartResult, error) {
	s.mu.Lock()
	busy := s.active != nil || s.preview != nil
	s.mu.Unlock()
	if busy {
		return live.StartResult{}, &Error{Code: CodeTaskBusy, Message: "a task is already running"}
	}
	if s.live == nil {
		return live.StartResult{}, &Error{Code: CodeLiveNotFound, Message: "live mode is unavailable"}
	}
	if len(cfg.Tools) == 0 && s.registry != nil {
		cfg.Tools = s.registry.Definitions()
	}
	result, err := s.live.Start(cfg)
	if err != nil {
		return live.StartResult{}, mapLiveError(err)
	}
	return result, nil
}

func (s *Service) AppendLiveAudio(sessionID string, seq int, pcm []byte, sampleRate int, timestampMs int64) error {
	if s.live == nil {
		return &Error{Code: CodeLiveNotFound, Message: "live session not found"}
	}
	return mapLiveError(s.live.AppendAudio(sessionID, seq, pcm, sampleRate, timestampMs))
}

func (s *Service) SendLiveText(sessionID, text string) error {
	if s.live == nil {
		return &Error{Code: CodeLiveNotFound, Message: "live session not found"}
	}
	return mapLiveError(s.live.SendText(sessionID, text))
}

func (s *Service) InterruptLive(sessionID string) error {
	if s.live == nil {
		return &Error{Code: CodeLiveNotFound, Message: "live session not found"}
	}
	return mapLiveError(s.live.Interrupt(sessionID))
}

func (s *Service) StopLive(sessionID string) (LiveStopResult, error) {
	if s.live == nil {
		if strings.TrimSpace(sessionID) == "" {
			return LiveStopResult{OK: true}, nil
		}
		return LiveStopResult{}, &Error{Code: CodeLiveNotFound, Message: "live session not found"}
	}
	if err := mapLiveError(s.live.Stop(sessionID)); err != nil {
		return LiveStopResult{}, err
	}
	return LiveStopResult{OK: true, SessionID: strings.TrimSpace(sessionID)}, nil
}

func mapLiveError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, live.ErrBusy):
		return &Error{Code: CodeLiveBusy, Message: "a live session is already active"}
	case errors.Is(err, live.ErrNotFound):
		return &Error{Code: CodeLiveNotFound, Message: "live session not found"}
	case errors.Is(err, live.ErrInvalid):
		return &Error{Code: CodeInvalidParams, Message: err.Error()}
	default:
		return err
	}
}
