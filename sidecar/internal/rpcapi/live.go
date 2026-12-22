package rpcapi

import (
	"context"
	"encoding/base64"
	"os"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

func registerLive(srv *rpc.Server, svc *service.Service) {
	handle(srv, protocol.MethodLiveProvidersList, func(_ context.Context, _ protocol.EmptyParams) (protocol.LiveProvidersListResult, *rpc.Error) {
		return protocol.LiveProvidersListResult{Providers: svc.ListLiveProviders()}, nil
	})

	handle(srv, protocol.MethodLiveStart, func(_ context.Context, p protocol.LiveStartParams) (protocol.LiveStartResult, *rpc.Error) {
		result, err := svc.StartConversation(live.Config{
			Provider:       p.Provider,
			Model:          p.Model,
			Region:         p.Region,
			WorkspaceID:    p.WorkspaceID,
			APIKey:         os.Getenv("ICODE_DIVE_LIVE_API_KEY"),
			Instructions:   p.Instructions,
			VADMode:        p.VADMode,
			OutputAudio:    p.OutputAudio,
			FileSearch:     p.FileSearch,
			Video:          p.Video,
			SaveTranscript: p.SaveTranscript,
		}, p.ContinueRunID, p.ContinueRecent)
		if err != nil {
			return protocol.LiveStartResult{}, toRPCError(err)
		}
		return result, nil
	})

	handle(srv, protocol.MethodLiveAudio, func(_ context.Context, p protocol.LiveAudioParams) (protocol.OkResult, *rpc.Error) {
		if strings.TrimSpace(p.SessionID) == "" {
			return protocol.OkResult{}, &rpc.Error{Code: rpc.CodeInvalidParams, Message: "sessionId is required"}
		}
		raw, err := base64.StdEncoding.DecodeString(p.PCM)
		if err != nil {
			return protocol.OkResult{}, &rpc.Error{Code: rpc.CodeInvalidParams, Message: "pcm must be base64"}
		}
		if err := svc.AppendLiveAudio(p.SessionID, p.Seq, raw, p.SampleRate, p.TimestampMs); err != nil {
			return protocol.OkResult{}, toRPCError(err)
		}
		return protocol.OkResult{OK: true}, nil
	})

	handle(srv, protocol.MethodLiveText, func(_ context.Context, p protocol.LiveTextParams) (protocol.OkResult, *rpc.Error) {
		if err := svc.SendLiveText(p.SessionID, p.Text); err != nil {
			return protocol.OkResult{}, toRPCError(err)
		}
		return protocol.OkResult{OK: true}, nil
	})

	handle(srv, protocol.MethodLiveInterrupt, func(_ context.Context, p protocol.LiveInterruptParams) (protocol.OkResult, *rpc.Error) {
		if err := svc.InterruptLive(p.SessionID); err != nil {
			return protocol.OkResult{}, toRPCError(err)
		}
		return protocol.OkResult{OK: true}, nil
	})

	handle(srv, protocol.MethodLiveStop, func(_ context.Context, p protocol.LiveStopParams) (protocol.LiveStopResult, *rpc.Error) {
		result, err := svc.StopLive(p.SessionID)
		if err != nil {
			return protocol.LiveStopResult{}, toRPCError(err)
		}
		return result, nil
	})

	handle(srv, protocol.MethodConfirmResponse, func(_ context.Context, p protocol.ConfirmParams) (protocol.ConfirmResult, *rpc.Error) {
		if p.Allow == nil {
			return protocol.ConfirmResult{}, &rpc.Error{Code: rpc.CodeInvalidParams, Message: "allow is required"}
		}
		result, err := svc.Confirm(p.RequestID, *p.Allow, p.Always)
		if err != nil {
			return protocol.ConfirmResult{}, toRPCError(err)
		}
		return result, nil
	})

	handle(srv, protocol.MethodGrantsList, func(_ context.Context, _ protocol.EmptyParams) (protocol.GrantsListResult, *rpc.Error) {
		return svc.ListGrants(), nil
	})

	handle(srv, protocol.MethodGrantsRevoke, func(_ context.Context, p protocol.GrantsRevokeParams) (protocol.GrantsRevokeResult, *rpc.Error) {
		result, err := svc.RevokeGrants(p.ID, p.All)
		if err != nil {
			return protocol.GrantsRevokeResult{}, toRPCError(err)
		}
		return result, nil
	})
}
