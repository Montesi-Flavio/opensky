package rpcapi

import (
	"errors"

	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

func toRPCError(err error) *rpc.Error {
	var svcErr *service.Error
	if errors.As(err, &svcErr) {
		data := map[string]any{"code": svcErr.Code}
		switch svcErr.Code {
		case service.CodeInvalidParams:
			return &rpc.Error{Code: rpc.CodeInvalidParams, Message: svcErr.Message, Data: data}
		case service.CodeApprovalNotFound:
			return &rpc.Error{Code: rpc.CodeApprovalNotFound, Message: svcErr.Message, Data: data}
		case service.CodeLiveBusy:
			return &rpc.Error{Code: rpc.CodeLiveBusy, Message: svcErr.Message, Data: data}
		case service.CodeLiveNotFound:
			return &rpc.Error{Code: rpc.CodeLiveNotFound, Message: svcErr.Message, Data: data}
		case service.CodeAgentBusy:
			return &rpc.Error{Code: rpc.CodeAgentBusy, Message: svcErr.Message, Data: data}
		case service.CodeAgentNotFound:
			return &rpc.Error{Code: rpc.CodeAgentNotFound, Message: svcErr.Message, Data: data}
		case service.CodeSpeechUnavailable:
			return &rpc.Error{Code: rpc.CodeSpeechUnavailable, Message: svcErr.Message, Data: data}
		case service.CodeRunNotFound:
			return &rpc.Error{Code: rpc.CodeRunNotFound, Message: svcErr.Message, Data: data}
		}
	}
	return &rpc.Error{
		Code:    rpc.CodeInternalError,
		Message: "internal error",
		Data:    map[string]any{"detail": err.Error()},
	}
}
