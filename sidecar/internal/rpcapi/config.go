package rpcapi

import (
	"context"

	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

func registerConfig(srv *rpc.Server, svc *service.Service) {
	handle(srv, protocol.MethodPing, func(_ context.Context, _ protocol.EmptyParams) (protocol.PingResult, *rpc.Error) {
		return svc.Ping(), nil
	})

	handle(srv, protocol.MethodConfigGet, func(_ context.Context, _ protocol.EmptyParams) (protocol.ConfigResult, *rpc.Error) {
		cfg := svc.Config()
		return protocol.ConfigResult{
			Version: cfg.Version,
			Bridge:  cfg.Bridge,
			Policy:  cfg.Policy,
		}, nil
	})
}
