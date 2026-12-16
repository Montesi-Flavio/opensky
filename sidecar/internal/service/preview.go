package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type PreviewStartResult struct {
	PreviewID string `json:"previewId"`
	Accepted  bool   `json:"accepted"`
}

type PreviewCancelResult struct {
	OK bool `json:"ok"`
}

type PreviewEvent struct {
	PreviewID string      `json:"previewId"`
	Event     agent.Event `json:"event"`
}

type PreviewEnd struct {
	PreviewID    string `json:"previewId"`
	DryRun       bool   `json:"dryRun"`
	PlannedCount int    `json:"plannedCount"`
	Summary      string `json:"summary,omitempty"`
	Error        string `json:"error,omitempty"`
	FinishReason string `json:"finishReason,omitempty"`
	Cancelled    bool   `json:"cancelled,omitempty"`
}

const CodePreviewNotFound = "preview_not_found"

// StartPreview runs a dry-run preview session. Side-effecting tools are
// intercepted as planned steps and never executed; no approval prompt is
// requested and no run history or journal is written.
func (s *Service) StartPreview(text string, sink func(previewID string, ev agent.Event) error, onEnd func(PreviewEnd)) (PreviewStartResult, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return PreviewStartResult{}, &Error{Code: CodeInvalidParams, Message: "text is required"}
	}

	s.mu.Lock()
	if s.active != nil || s.preview != nil || (s.live != nil && s.live.Active()) {
		s.mu.Unlock()
		return PreviewStartResult{}, &Error{Code: CodeTaskBusy, Message: "a task is already running"}
	}

	s.nextPreview++
	previewID := "preview_" + itoa(s.nextPreview)
	framesDir := filepath.Join(s.cfg.DataDir, "previews", previewID)
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: framesDir})
	if err != nil {
		s.mu.Unlock()
		return PreviewStartResult{}, err
	}

	timeout := s.cfg.MaxDuration
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(s.baseCtx, timeout)
	preview := &activeTask{id: previewID, cancel: cancel}
	s.preview = preview
	s.wg.Add(1)

	env := tools.ToolEnv{
		Desktop:     s.bridge,
		Frames:      frames,
		State:       tools.NewRunState(),
		SettleDelay: tools.DefaultActionSettle,
	}
	engine := policy.New(policy.Config{
		Mode:              policy.Mode(s.cfg.Policy),
		MaxActions:        s.cfg.MaxActions,
		MinActionInterval: s.cfg.MinActionInterval,
	})
	loop := agent.NewLoop(
		s.modelClient,
		s.registry,
		env,
		nil,
		s.cfg.MaxSteps,
		agent.WithPolicy(engine, nil),
		agent.WithContext(agent.ContextConfig{
			MaxTokens:       s.cfg.ContextTokens,
			KeepRecentUnits: agent.DefaultKeepRecentUnits,
		}),
	)
	s.mu.Unlock()

	go func() {
		cleanupFrames := func() {
			_ = os.RemoveAll(filepath.Dir(framesDir))
		}
		defer s.wg.Done()
		defer cancel()
		defer cleanupFrames()
		defer s.clearPreview(preview)

		ended := false
		emitEnd := func(end PreviewEnd) {
			cleanupFrames()
			ended = true
			if onEnd != nil {
				onEnd(end)
			}
		}
		result := loop.Run(ctx, agent.Task{ID: previewID, Text: text, DryRun: true}, func(ev agent.Event) error {
			var sinkErr error
			if sink != nil {
				sinkErr = sink(previewID, ev)
			}
			if ev.Type == agent.EventRunEnd {
				emitEnd(PreviewEnd{
					PreviewID:    previewID,
					DryRun:       true,
					PlannedCount: ev.PlannedCount,
					Summary:      ev.Summary,
					Error:        ev.Error,
					FinishReason: string(ev.FinishReason),
					Cancelled:    ev.FinishReason == agent.FinishStopped,
				})
			}
			return sinkErr
		})
		if !ended {
			emitEnd(PreviewEnd{
				PreviewID:    previewID,
				DryRun:       true,
				PlannedCount: result.PlannedCount,
				Summary:      result.Summary,
				Error:        result.Error,
				FinishReason: string(result.FinishReason),
				Cancelled:    result.FinishReason == agent.FinishStopped,
			})
		}
	}()

	return PreviewStartResult{PreviewID: previewID, Accepted: true}, nil
}

func (s *Service) CancelPreview(previewID string) (PreviewCancelResult, error) {
	previewID = strings.TrimSpace(previewID)
	if previewID == "" {
		return PreviewCancelResult{}, &Error{Code: CodeInvalidParams, Message: "previewId is required"}
	}
	s.mu.Lock()
	preview := s.preview
	s.mu.Unlock()
	if preview == nil || preview.id != previewID {
		return PreviewCancelResult{}, &Error{Code: CodePreviewNotFound, Message: "preview is not running"}
	}
	preview.cancel()
	return PreviewCancelResult{OK: true}, nil
}

func (s *Service) clearPreview(preview *activeTask) {
	s.mu.Lock()
	if s.preview == preview {
		s.preview = nil
	}
	s.mu.Unlock()
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for value > 0 {
		i--
		buf[i] = byte('0' + value%10)
		value /= 10
	}
	return string(buf[i:])
}
