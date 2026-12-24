package rpc

import (
	"bytes"
	"encoding/json"
	"fmt"
)

const JSONRPCVersion = "2.0"

const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603

	// Application-specific server errors.
	CodeTaskBusy          = -32001
	CodeTaskNotFound      = -32002
	CodeApprovalNotFound  = -32003
	CodeVoiceBusy         = -32004
	CodeVoiceNotFound     = -32005
	CodeRunNotFound       = -32006
	CodePreviewNotFound   = -32007
	CodeLiveBusy          = -32008
	CodeLiveNotFound      = -32009
	CodeAgentBusy         = -32010
	CodeAgentNotFound     = -32011
	CodeSpeechUnavailable = -32012
)

type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf("rpc error %d: %s", e.Code, e.Message)
}

type Notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type resultResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result"`
}

type errorResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   *Error          `json:"error"`
}

// DecodeParams decodes an optional JSON object into dst. Missing or null params
// leave dst untouched.
func DecodeParams(raw json.RawMessage, dst any) *Error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return &Error{
			Code:    CodeInvalidParams,
			Message: "invalid params",
			Data:    map[string]any{"detail": err.Error()},
		}
	}
	return nil
}
