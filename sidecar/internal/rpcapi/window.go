package rpcapi

import (
	"context"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

func registerWindow(srv *rpc.Server, svc *service.Service) {
	handle(srv, protocol.MethodWindowActive, func(ctx context.Context, _ protocol.EmptyParams) (protocol.WindowInfo, *rpc.Error) {
		window, err := svc.ActiveWindow(ctx)
		if err != nil {
			return protocol.WindowInfo{}, toRPCError(err)
		}
		return window, nil
	})

	handle(srv, protocol.MethodWindowFocus, func(ctx context.Context, p protocol.WindowFocusParams) (protocol.OkResult, *rpc.Error) {
		if strings.TrimSpace(p.WindowID) == "" {
			return protocol.OkResult{}, &rpc.Error{Code: rpc.CodeInvalidParams, Message: "windowId is required"}
		}
		if err := svc.FocusWindow(ctx, p.WindowID); err != nil {
			return protocol.OkResult{}, toRPCError(err)
		}
		return protocol.OkResult{OK: true}, nil
	})
}
