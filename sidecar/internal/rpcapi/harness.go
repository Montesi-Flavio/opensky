package rpcapi

import (
	"context"

	"github.com/icodehq/icode-dive/sidecar/internal/harnessdispatch"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

func registerHarness(srv *rpc.Server, svc *service.Service) {
	handle(srv, protocol.MethodHarnessChoiceResolve, func(ctx context.Context, p protocol.HarnessChoiceResolveParams) (protocol.HarnessChoiceResolveResult, *rpc.Error) {
		result, err := svc.ResolveHarnessChoice(ctx, harnessdispatch.ResolveInput{
			PendingID:   p.PendingID,
			Action:      p.Action,
			WorkspaceID: p.WorkspaceID,
			Harness:     p.Harness,
			Prompt:      p.Prompt,
			Path:        p.Path,
			TrustedUI:   true,
		})
		if err != nil {
			return protocol.HarnessChoiceResolveResult{}, toRPCError(err)
		}
		return protocol.HarnessChoiceResolveResult{
			OK:             true,
			Status:         result.Status,
			PendingID:      result.PendingID,
			Question:       result.Question,
			RequiresFolder: result.RequiresFolder,
			Started:        result.Started,
			WorkspaceID:    result.WorkspaceID,
			WorkspaceName:  result.WorkspaceName,
			Harness:        result.Harness,
			HarnessLabel:   result.HarnessLabel,
			SessionID:      result.SessionID,
			Message:        result.Message,
		}, nil
	})
}
