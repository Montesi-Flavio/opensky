# ADR 0001: Turn-based agent harness with a shared execution core

- Status: Accepted; implemented (2026-12-24)
- Date: 2026-12-24

## Context

Before this change, the shipped runtime was realtime-only: one Qwen-Omni-Realtime or Gemini Live
session owns microphone audio, spoken replies, optional screen frames and
policy-gated tool calls. That path is useful for low-latency voice interaction,
but it is a weak autonomous planner. External computer-use benchmarks and our
own evaluation show the same boundary:

- The strongest computer-use models today are turn-based, not realtime voice
  models.
- Realtime APIs score well below native streaming interfaces on full-duplex
  computer-use evaluations.
- Mixing realtime provider mechanics (audio, frames, provider-managed context,
  frame scheduling, approval suppression) with the agent loop makes the loop,
  context model and safety boundary hard to evolve.

The tool execution, policy, approval, verification, desktop bridge, journal and
replay code is valuable and should not be duplicated per model or session
paradigm.

## Decision

Separate three concerns:

1. **Turn-based agent harness (core product path).**
   The harness is a coding-agent-style agent loop. It owns the conversation
   messages, task state, context compaction, planner calls, tool-call loop and
   terminal outcome. The planner model is stateless per request.
2. **Shared execution core.**
   Tools, observation, policy, approvals, target freshness checks, verification,
   desktop bridge, journal, frames, replay and normalized events are
   implemented once and used by any session loop. Models never execute tools
   directly.
3. **Realtime voice mode (separate session loop).**
   The existing Qwen/Gemini live path is a first-class voice mode selected
   alongside Agent mode. It shares the execution core but does not share the
   agent loop or its context model.

Voice is a front-end concern:

```text
push-to-talk audio -> STT -> user message -> agent harness -> TTS
```

The turn-based agent harness is the default voice mode. Realtime mode is a
first-class system mode, and neither mode's mechanics should drive the shared
execution core or force coupling into the other mode.

## Target architecture

```text
Voice/UI front-end (Electron, thin)
  push-to-talk -> STT -> user message
  assistant text -> TTS
  Confirm Pill / Orb / Console / Overlay / replay
                    |
                    | JSON-RPC / normalized events
                    v
Go sidecar
  Session manager / RPC facade
    |- AgentSession (default) -- turn-based agent loop
    `- RealtimeSession (separate mode) -- existing Qwen/Gemini live session
                    |
                    v
  Shared execution core
    tools / observation / policy / approvals / verification
    desktop bridge / journal / frames / replay / event contract
```

### Package boundaries

- `internal/agent`: turn-based agent loop, task state, context compaction,
  terminal outcome and approval wait.
- `internal/planner`: turn-based planner interfaces and provider clients
  (Claude, MiniMax, Kimi, OpenAI-compatible, Gemini).
- `internal/speech`: STT/TTS interfaces and adapters.
- `internal/execution`: shared `ToolExecutor` (validation, policy, approvals,
  freshness, execution, verification, loop guards) and result encoding.
- `internal/session`: shared event/state/error contract aliased by the
  Realtime mode as `live.Event`.
- `internal/tools`, `internal/desktop`, `internal/policy`, `internal/approval`,
  `internal/verify`, `internal/store`, `internal/grounding`,
  `internal/clarification`: shared implementations.
- `internal/realtime` (or the existing realtime-only portion of `internal/live`):
  Qwen/Gemini live adapters, frame scheduler, provider context budget and
  approval suppression.
- `internal/protocol`, `internal/rpcapi`, `internal/service`: wire contract and
  service facade.

The shared core is a set of packages and contracts, not a god package or a
driver abstraction over both session loops.

### Agent loop

```text
receive user message (voice transcript or text)
  -> append user message + task state
  -> call planner with system prompt, messages, tool schemas, observation
  -> stream text to UI
  -> if tool calls: validate -> execute via shared core -> append results and
     new observation -> call planner again
  -> if final text with no tool calls: speak via TTS, wait for next user input
  -> done / fail / clarify terminal tools end or pause the run
```

The harness owns messages and context; providers do not own conversation state.
The initial implementation uses push-to-talk STT rather than always-open mic.

### Realtime mode

Realtime stays a separate session loop and uses the shared execution core for
all tool calls. It keeps realtime-only concerns (live audio/video, provider
context budget, frame scheduler, approval-mode suppression) out of the agent
loop. It is not the default path for serious multi-step computer use.

### Model policy

Only top-tier turn-based computer-use models are qualified as planners. The
planner registry is gated: candidates are evaluated on our task suite before
being listed as supported. See `README.md#model-policy`.

## Migration phases

1. **Phase 0**: ADR and architecture docs; update `AGENTS.md`.
2. **Phase 1**: extract shared tool execution from `live.ToolBridge`; realtime
   path uses it; no user-visible behavior change.
3. **Phase 2**: agent loop with mock planner/STT/TTS + fixture desktop, text-only
   input; prove loop, approvals, journal and replay.
4. **Phase 3**: one real turn-based planner + real observation/tool loop,
   text-only; measure success/latency/cost on a task suite.
5. **Phase 4**: push-to-talk STT + TTS + audio RPC/UI.
6. **Phase 5**: benchmark agent vs realtime; choose default; publish supported
   models and an unedited demo.

Each phase leaves `master` runnable. Do not combine the loop rewrite with real
provider wiring or UI redesign in one phase.

## Consequences

- `AGENTS.md`'s realtime-only rule is replaced by: no new realtime-only coupling;
  shared tool execution stays model/session agnostic; Agent and Realtime are
  both first-class voice modes.
- Trust boundary expands when the cascade path ships: audio goes to STT,
  transcript + active-window screenshot/AX go to the planner, assistant text
  goes to TTS. Documentation and security reviews must be updated with that
  change.
- Realtime providers power the Realtime voice mode; Agent mode remains the default.
- The shared core must be tested independently from any model or voice provider.

## Implementation status (2026-12-24)

The shared execution core, turn-based agent mode, MiniMax planner/STT/TTS
clients, voice RPC/UI and Settings → Model → Voice mode switch are implemented.
Agent mode was verified end-to-end with real MiniMax APIs; Realtime mode was
verified live with Qwen-Omni-Realtime (Gemini Live is covered by adapter tests).
The realtime loops remain separate from the agent loop and share
`internal/execution`.
