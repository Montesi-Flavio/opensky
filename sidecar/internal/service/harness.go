package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/agenthost"
	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/harnessdispatch"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

func envBoolEnabled(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func newHarnessCoordinator(cfg config.Config) *harnessdispatch.Coordinator {
	hostDir := filepath.Join(cfg.DataDir, "agent-host")
	supervisor, err := agenthost.NewSupervisor(agenthost.Options{
		Dir:               hostDir,
		EntryPath:         strings.TrimSpace(os.Getenv("ICODE_DIVE_AGENT_HOST_ENTRY")),
		NodeRuntime:       strings.TrimSpace(os.Getenv("ICODE_DIVE_AGENT_HOST_NODE")),
		ElectronRunAsNode: envBoolEnabled("ICODE_DIVE_AGENT_HOST_NODE_ELECTRON"),
	})
	var host harnessdispatch.Host
	if err == nil {
		host = supervisor
	}
	coordinator := harnessdispatch.New(harnessdispatch.Options{
		Host:       host,
		DataDir:    cfg.DataDir,
		PolicyMode: cfg.Policy,
	})
	if supervisor != nil {
		supervisor.SetEventHandler(coordinator.HandleHostEvent)
	}
	return coordinator
}

func mapHarnessChoiceEvent(event harnessdispatch.ChoiceEvent) *live.HarnessChoice {
	choice := &live.HarnessChoice{
		Status:             event.Status,
		PendingID:          event.PendingID,
		Question:           event.Question,
		OriginalText:       event.OriginalText,
		FinalPrompt:        event.FinalPrompt,
		DefaultWorkspaceID: event.DefaultWorkspaceID,
		DefaultHarness:     event.DefaultHarness,
		WorkspaceID:        event.WorkspaceID,
		WorkspaceName:      event.WorkspaceName,
		Harness:            event.Harness,
		HarnessLabel:       event.HarnessLabel,
		SessionID:          event.SessionID,
		Message:            event.Message,
	}
	if event.VisualContext != nil {
		context := &live.HarnessVisualContext{
			WindowID:    event.VisualContext.WindowID,
			WindowTitle: event.VisualContext.WindowTitle,
			ProcessName: event.VisualContext.ProcessName,
			FrameID:     event.VisualContext.FrameID,
			FramePath:   event.VisualContext.FramePath,
			CapturedAt:  event.VisualContext.CapturedAt,
			Source:      event.VisualContext.Source,
		}
		for _, element := range event.VisualContext.Elements {
			context.Elements = append(context.Elements, live.HarnessContextElement{
				ID:   element.ID,
				Role: element.Role,
				Name: element.Name,
			})
		}
		choice.VisualContext = context
	}
	for _, option := range event.Workspaces {
		choice.Workspaces = append(choice.Workspaces, live.HarnessWorkspaceOption{
			ID:   option.ID,
			Name: option.Name,
		})
	}
	for _, option := range event.Harnesses {
		choice.Harnesses = append(choice.Harnesses, live.HarnessOption{
			ID:        option.ID,
			Label:     option.Label,
			Available: option.Available,
			Reason:    option.Reason,
			Detail:    option.Detail,
		})
	}
	return choice
}

func mapHarnessStatusEvent(event harnessdispatch.StatusEvent) *live.HarnessStatus {
	return &live.HarnessStatus{
		State:         event.State,
		WorkspaceID:   event.WorkspaceID,
		WorkspaceName: event.WorkspaceName,
		Harness:       event.Harness,
		HarnessLabel:  event.HarnessLabel,
		SessionID:     event.SessionID,
		ExitCode:      event.ExitCode,
		Error:         event.Error,
	}
}

func (s *Service) attachHarnessEmitters() {
	if s.harness == nil || s.live == nil {
		return
	}
	s.harness.SetEmitters(
		func(event harnessdispatch.ChoiceEvent) {
			s.live.Emit(live.Event{
				Type:          live.EventHarnessChoice,
				HarnessChoice: mapHarnessChoiceEvent(event),
			})
		},
		func(event harnessdispatch.StatusEvent) {
			s.live.Emit(live.Event{
				Type:          live.EventHarnessStatus,
				HarnessStatus: mapHarnessStatusEvent(event),
			})
		},
	)
}

// ResolveHarnessChoice resolves a pending target choice from the desktop UI.
// The model uses resolve_harness_choice for voice actions; both paths reach
// the same single-use pending state.
func (s *Service) ResolveHarnessChoice(
	ctx context.Context,
	in harnessdispatch.ResolveInput,
) (harnessdispatch.DispatchResult, error) {
	if s.harness == nil {
		return harnessdispatch.DispatchResult{}, &Error{
			Code:    CodeInvalidParams,
			Message: "coding harness dispatch is not configured",
		}
	}
	result, err := s.harness.ResolveChoice(ctx, in)
	if err != nil {
		return harnessdispatch.DispatchResult{}, &Error{
			Code:    CodeInvalidParams,
			Message: err.Error(),
		}
	}
	return result, nil
}
