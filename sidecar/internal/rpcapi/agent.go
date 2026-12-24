package rpcapi

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

func registerAgent(srv *rpc.Server, svc *service.Service) {
	handle(srv, protocol.MethodAgentStart, func(_ context.Context, p protocol.AgentStartParams) (protocol.AgentStartResult, *rpc.Error) {
		result, err := svc.StartAgent(p)
		if err != nil {
			return protocol.AgentStartResult{}, toRPCError(err)
		}
		return result, nil
	})

	handleAsync(srv, protocol.MethodAgentText, func(ctx context.Context, p protocol.AgentTextParams) (protocol.OkResult, *rpc.Error) {
		if err := svc.SendAgentText(ctx, p.SessionID, p.Text); err != nil {
			return protocol.OkResult{}, toRPCError(err)
		}
		return protocol.OkResult{OK: true}, nil
	})

	handle(srv, protocol.MethodAgentAudio, func(_ context.Context, p protocol.AgentAudioParams) (protocol.OkResult, *rpc.Error) {
		if strings.TrimSpace(p.SessionID) == "" {
			return protocol.OkResult{}, &rpc.Error{Code: rpc.CodeInvalidParams, Message: "sessionId is required"}
		}
		raw, err := base64.StdEncoding.DecodeString(p.PCM)
		if err != nil {
			return protocol.OkResult{}, &rpc.Error{Code: rpc.CodeInvalidParams, Message: "pcm must be base64"}
		}
		if err := svc.AppendAgentAudio(p.SessionID, p.Seq, raw, p.SampleRate, p.TimestampMs); err != nil {
			return protocol.OkResult{}, toRPCError(err)
		}
		return protocol.OkResult{OK: true}, nil
	})

	handleAsync(srv, protocol.MethodAgentAudioCommit, func(ctx context.Context, p protocol.AgentAudioCommitParams) (protocol.AgentAudioCommitResult, *rpc.Error) {
		result, err := svc.CommitAgentAudio(ctx, p.SessionID)
		if err != nil {
			return protocol.AgentAudioCommitResult{}, toRPCError(err)
		}
		return result, nil
	})

	handle(srv, protocol.MethodAgentInterrupt, func(_ context.Context, p protocol.AgentInterruptParams) (protocol.OkResult, *rpc.Error) {
		if err := svc.InterruptAgent(p.SessionID); err != nil {
			return protocol.OkResult{}, toRPCError(err)
		}
		return protocol.OkResult{OK: true}, nil
	})

	handle(srv, protocol.MethodAgentStop, func(_ context.Context, p protocol.AgentStopParams) (protocol.AgentStopResult, *rpc.Error) {
		result, err := svc.StopAgent(p.SessionID)
		if err != nil {
			return protocol.AgentStopResult{}, toRPCError(err)
		}
		return result, nil
	})
}
