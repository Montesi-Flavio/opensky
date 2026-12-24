// Package rpcapi wires the protocol method table to the service facade. It is
// the only package that knows both the wire contract and the harness service.
package rpcapi

import (
	"context"
	"encoding/json"

	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

// Register attaches every sidecar RPC method to srv.
func Register(srv *rpc.Server, svc *service.Service) {
	registerConfig(srv, svc)
	registerWindow(srv, svc)
	registerRuns(srv, svc)
	registerLive(srv, svc)
	registerAgent(srv, svc)
	registerHarness(srv, svc)
}

// handle decodes the params into the protocol DTO before calling fn. It is the
// one place where JSON-RPC params become Go types.
func handle[P any, R any](
	srv *rpc.Server,
	name protocol.MethodName,
	fn func(context.Context, P) (R, *rpc.Error),
) {
	srv.Handle(string(name), func(ctx context.Context, raw json.RawMessage) (any, *rpc.Error) {
		var params P
		if rpcErr := rpc.DecodeParams(raw, &params); rpcErr != nil {
			return nil, rpcErr
		}
		return fn(ctx, params)
	})
}

// handleAsync is like handle but runs the handler on its own goroutine, so a
// planner/STT call that waits on the network does not block stop, interrupt or
// approval responses behind it.
func handleAsync[P any, R any](
	srv *rpc.Server,
	name protocol.MethodName,
	fn func(context.Context, P) (R, *rpc.Error),
) {
	srv.HandleAsync(string(name), func(ctx context.Context, raw json.RawMessage) (any, *rpc.Error) {
		var params P
		if rpcErr := rpc.DecodeParams(raw, &params); rpcErr != nil {
			return nil, rpcErr
		}
		return fn(ctx, params)
	})
}
