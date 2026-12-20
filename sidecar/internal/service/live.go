package service

import (
	"errors"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
)

// RegisterLiveAdapter adds a realtime provider adapter. Real providers are
// registered at startup; tests register the mock adapter explicitly.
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

const defaultLiveInstructions = `You are iCode Dive, a voice-first computer-use harness.
Listen to the user, look at shared screen frames when available, and use the provided tools when a desktop action is needed.
Before acting, observe the active window and use coordinates from the latest frame.
If the user's intent, target, or destination is ambiguous or missing, do not guess and do not call a side-effect tool; call ask_clarification with one concise question and wait for the user's answer. If a request could mean either a desktop action or a real-world action, ask which one the user means instead of refusing.
After each action, read the returned frame and verification verdict before deciding the next step.
A contradicted verdict or "No visible change detected" means the action did not produce the expected effect. Do not repeat the same action more than twice; observe the screen, choose a different approach, or stop and tell the user. When the page stops changing or the user's goal is met, stop acting and finish with a short summary instead of scrolling or pressing keys further.
All side-effect actions go through the harness policy and may require user approval.
Keep spoken replies short, natural and focused on the task. Use the user's language.`

func (s *Service) StartLive(cfg live.Config) (live.StartResult, error) {
	if s.live == nil {
		return live.StartResult{}, &Error{Code: CodeLiveNotFound, Message: "realtime session is unavailable"}
	}
	grounder, definitionOptions := s.groundingForSession(cfg)
	cfg.Grounder = grounder
	cfg.DefinitionOptions = definitionOptions
	if len(cfg.Tools) == 0 && s.registry != nil {
		cfg.Tools = s.registry.Definitions(definitionOptions)
	}
	if strings.TrimSpace(cfg.Instructions) == "" {
		cfg.Instructions = defaultLiveInstructions + "\nCurrent policy mode: " + s.cfg.Policy + "."
		if grounder != nil {
			cfg.Instructions += "\nA grounding model is available: for click/scroll/drag on visible labeled controls, use target.query with a short visible label instead of estimating target.point coordinates. Use point or bounds only when the target is unlabeled or the exact position is already known."
		}
	}
	if cfg.MaxDuration <= 0 {
		cfg.MaxDuration = s.cfg.MaxDuration
	}
	result, err := s.live.Start(cfg)
	if err != nil {
		return live.StartResult{}, mapLiveError(err)
	}
	return result, nil
}

func (s *Service) AppendLiveAudio(sessionID string, seq int, pcm []byte, sampleRate int, timestampMs int64) error {
	if s.live == nil {
		return &Error{Code: CodeLiveNotFound, Message: "realtime session not found"}
	}
	return mapLiveError(s.live.AppendAudio(sessionID, seq, pcm, sampleRate, timestampMs))
}

func (s *Service) SendLiveText(sessionID, text string) error {
	if s.live == nil {
		return &Error{Code: CodeLiveNotFound, Message: "realtime session not found"}
	}
	return mapLiveError(s.live.SendText(sessionID, text))
}

func (s *Service) InterruptLive(sessionID string) error {
	if s.live == nil {
		return &Error{Code: CodeLiveNotFound, Message: "realtime session not found"}
	}
	return mapLiveError(s.live.Interrupt(sessionID))
}

func (s *Service) StopLive(sessionID string) (protocol.LiveStopResult, error) {
	if s.live == nil {
		if strings.TrimSpace(sessionID) == "" {
			return protocol.LiveStopResult{OK: true}, nil
		}
		return protocol.LiveStopResult{}, &Error{Code: CodeLiveNotFound, Message: "realtime session not found"}
	}
	if err := mapLiveError(s.live.Stop(sessionID)); err != nil {
		return protocol.LiveStopResult{}, err
	}
	return protocol.LiveStopResult{OK: true, SessionID: strings.TrimSpace(sessionID)}, nil
}

func mapLiveError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, live.ErrBusy):
		return &Error{Code: CodeLiveBusy, Message: "a realtime session is already active"}
	case errors.Is(err, live.ErrNotFound):
		return &Error{Code: CodeLiveNotFound, Message: "realtime session not found"}
	case errors.Is(err, live.ErrInvalid):
		return &Error{Code: CodeInvalidParams, Message: err.Error()}
	default:
		return err
	}
}
