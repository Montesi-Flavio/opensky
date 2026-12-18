package rpcapi

import (
	"context"

	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

func registerRuns(srv *rpc.Server, svc *service.Service) {
	handle(srv, protocol.MethodRunsList, func(_ context.Context, p protocol.RunsListParams) (protocol.RunsListResult, *rpc.Error) {
		result, err := svc.ListRuns(p.Limit)
		if err != nil {
			return protocol.RunsListResult{}, toRPCError(err)
		}
		return result, nil
	})

	handle(srv, protocol.MethodRunsGet, func(_ context.Context, p protocol.RunsGetParams) (protocol.RunsGetResult, *rpc.Error) {
		result, err := svc.GetRun(p.RunID)
		if err != nil {
			return protocol.RunsGetResult{}, toRPCError(err)
		}
		return result, nil
	})

	handle(srv, protocol.MethodRunsClear, func(_ context.Context, _ protocol.EmptyParams) (protocol.RunsClearResult, *rpc.Error) {
		result, err := svc.ClearRuns()
		if err != nil {
			return protocol.RunsClearResult{}, toRPCError(err)
		}
		return result, nil
	})
}
