// Package protocol defines the wire contract between the Electron shell and
// the Go sidecar: JSON-RPC method names, payload structs and event names.
//
// This package is the single source of truth for the client/server boundary.
// TypeScript definitions under desktop/src/shared are generated from these
// declarations by cmd/protocol-ts.
//
//go:generate go run ../../cmd/protocol-ts -out ../../../desktop/src/shared/protocol.gen.ts
package protocol

// ProtocolVersion is bumped whenever the wire contract makes an incompatible
// change. It is returned by ping so the desktop shell can detect a stale
// sidecar binary during development.
const ProtocolVersion = 1

// EventLiveEvent is the JSON-RPC notification method used for provider-neutral
// session events.
const EventLiveEvent = "live.event"

// MethodName is a JSON-RPC method registered by the sidecar.
type MethodName string

// JSON-RPC methods exposed by the sidecar.
const (
	MethodPing                 MethodName = "ping"
	MethodConfigGet            MethodName = "config.get"
	MethodWindowActive         MethodName = "window.active"
	MethodWindowFocus          MethodName = "window.focus"
	MethodRunsList             MethodName = "runs.list"
	MethodRunsGet              MethodName = "runs.get"
	MethodRunsClear            MethodName = "runs.clear"
	MethodLiveProvidersList    MethodName = "live.providers.list"
	MethodLiveStart            MethodName = "live.start"
	MethodLiveAudio            MethodName = "live.audio"
	MethodLiveText             MethodName = "live.text"
	MethodLiveInterrupt        MethodName = "live.interrupt"
	MethodLiveStop             MethodName = "live.stop"
	MethodAgentStart           MethodName = "agent.start"
	MethodAgentText            MethodName = "agent.text"
	MethodAgentAudio           MethodName = "agent.audio"
	MethodAgentAudioCommit     MethodName = "agent.audio.commit"
	MethodAgentInterrupt       MethodName = "agent.interrupt"
	MethodAgentStop            MethodName = "agent.stop"
	MethodConfirmResponse      MethodName = "confirm.response"
	MethodGrantsList           MethodName = "approvals.grants.list"
	MethodGrantsRevoke         MethodName = "approvals.grants.revoke"
	MethodHarnessChoiceResolve MethodName = "harness.choice.resolve"
)

// MethodKind describes whether the caller expects a JSON-RPC response.
type MethodKind string

const (
	KindRequest      MethodKind = "request"
	KindNotification MethodKind = "notification"
)

// MethodSpec describes one method for registration checks, documentation and
// TypeScript generation. Params and Result are zero values of the DTO types; a
// nil value means the method has no payload in that direction.
type MethodSpec struct {
	Name   MethodName
	Kind   MethodKind
	Async  bool
	Params any
	Result any
}

// Methods is the complete sidecar RPC surface.
var Methods = []MethodSpec{
	{Name: MethodPing, Kind: KindRequest, Params: EmptyParams{}, Result: PingResult{}},
	{Name: MethodConfigGet, Kind: KindRequest, Params: EmptyParams{}, Result: ConfigResult{}},
	{Name: MethodWindowActive, Kind: KindRequest, Params: EmptyParams{}, Result: WindowInfo{}},
	{Name: MethodWindowFocus, Kind: KindRequest, Params: WindowFocusParams{}, Result: OkResult{}},
	{Name: MethodRunsList, Kind: KindRequest, Params: RunsListParams{}, Result: RunsListResult{}},
	{Name: MethodRunsGet, Kind: KindRequest, Params: RunsGetParams{}, Result: RunsGetResult{}},
	{Name: MethodRunsClear, Kind: KindRequest, Params: EmptyParams{}, Result: RunsClearResult{}},
	{Name: MethodLiveProvidersList, Kind: KindRequest, Params: EmptyParams{}, Result: LiveProvidersListResult{}},
	{Name: MethodLiveStart, Kind: KindRequest, Params: LiveStartParams{}, Result: LiveStartResult{}},
	{Name: MethodLiveAudio, Kind: KindNotification, Params: LiveAudioParams{}, Result: OkResult{}},
	{Name: MethodLiveText, Kind: KindRequest, Params: LiveTextParams{}, Result: OkResult{}},
	{Name: MethodLiveInterrupt, Kind: KindRequest, Params: LiveInterruptParams{}, Result: OkResult{}},
	{Name: MethodLiveStop, Kind: KindRequest, Params: LiveStopParams{}, Result: LiveStopResult{}},
	{Name: MethodAgentStart, Kind: KindRequest, Params: AgentStartParams{}, Result: AgentStartResult{}},
	{Name: MethodAgentText, Kind: KindRequest, Params: AgentTextParams{}, Result: OkResult{}},
	{Name: MethodAgentAudio, Kind: KindNotification, Params: AgentAudioParams{}, Result: OkResult{}},
	{Name: MethodAgentAudioCommit, Kind: KindRequest, Params: AgentAudioCommitParams{}, Result: AgentAudioCommitResult{}},
	{Name: MethodAgentInterrupt, Kind: KindRequest, Params: AgentInterruptParams{}, Result: OkResult{}},
	{Name: MethodAgentStop, Kind: KindRequest, Params: AgentStopParams{}, Result: AgentStopResult{}},
	{Name: MethodConfirmResponse, Kind: KindRequest, Params: ConfirmParams{}, Result: ConfirmResult{}},
	{Name: MethodGrantsList, Kind: KindRequest, Params: EmptyParams{}, Result: GrantsListResult{}},
	{Name: MethodGrantsRevoke, Kind: KindRequest, Params: GrantsRevokeParams{}, Result: GrantsRevokeResult{}},
	{Name: MethodHarnessChoiceResolve, Kind: KindRequest, Params: HarnessChoiceResolveParams{}, Result: HarnessChoiceResolveResult{}},
}

// MethodNames returns the names in declaration order.
func MethodNames() []MethodName {
	names := make([]MethodName, 0, len(Methods))
	for _, method := range Methods {
		names = append(names, method.Name)
	}
	return names
}
