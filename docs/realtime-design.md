# Live / Realtime 模式设计

Status: implemented in v0.3.0 (2026-12-17); updated 2026-12-24. This page records
the Realtime-mode session loop and provider-neutral protocol. iCode Dive has two
first-class voice modes over the shared execution core: Agent mode (default,
turn-based harness with MiniMax planner + STT/TTS) and Realtime mode (a separate
continuous-session loop selected by `voiceMode: "realtime"` in Settings). The
legacy whisper.cpp path was removed.

## Goals

- One internal protocol between Electron and the Go sidecar for every provider.
- Provider wire protocols stay inside adapters; UI and policy logic never branch on
  vendor event names.
- Preserve existing safety: every side-effect action goes through policy, approval,
  action limits, journal/replay.
- Capability-driven UI: frame rate, audio replies, tools and costs come from the
  provider profile, not hard-coded lists.
- Offline testing default: a deterministic mock provider keeps development, tests and
  packaged smoke offline; real providers are selected in Onboarding and Settings.

Non-goals (first version): WebRTC transport, provider-to-provider handoff,
multi-session concurrency, automatic payment/subscription management.

## Existing pieces to reuse

- `sidecar/internal/rpc` — JSON-RPC 2.0 over NDJSON stdio. Note `maxLineBytes = 10 MiB`.
- `desktop/src/renderer/public/worklets/pcm-worklet.js` — 16 kHz mono PCM16, 20 ms frames.
- `desktop/src/renderer/live/liveController.ts` — microphone capture through the
  shared AudioWorklet (`public/worklets/pcm-worklet.js`), WebAudio playback and
  session-event handling for the Dive Bar.
- `sidecar/internal/desktop.Bridge` — active-window metadata, capture, input,
  `WaitForChange`; the sidecar should own screen capture for Live mode.
- `sidecar/internal/tools.Registry` — tool schemas and execution.
- `sidecar/internal/policy.Engine` and `service.approvalBroker` — side-effect decisions
  and confirmations.
- `sidecar/internal/store` — journal and run metadata for audit/replay.
- `desktop/src/main/settings.ts` — OS-encrypted secret storage and sidecar launch args/env.

## Package layout

```
sidecar/internal/live/
  types.go          unified Event, AudioFrame, ImageFrame, ToolCall/Result, Error
  provider.go       Adapter / Session / Sink interfaces, ProviderInfo, Capabilities
  registry.go       provider registry + provider list for RPC
  manager.go        one active session lifecycle, event sink, waits (similar to voiceManager)
  controller.go     per-session event loop, AudioGate, FrameScheduler, ToolBridge, Meter
  media/
    audio.go        PCM16 validation, resampling (16k <-> 24k), base64 helpers
    image.go        capture -> JPEG (resize/quality), change hash, data URL
  providers/
    mock.go         in-memory fake for tests and UI development
    qwen.go         Qwen-Omni-Realtime WebSocket (first real adapter)
    gemini.go       Gemini Live WebSocket
    openai.go       GPT-Realtime-2.1 + GPT-Live (later)
    stepfun.go      StepFun realtime (later)
sidecar/internal/service/live.go   service facade (like voice.go)
```

## Unified Go interface

```go
type Adapter interface {
    Info() ProviderInfo
    Open(ctx context.Context, cfg Config, sink Sink) (Session, error)
}

type Session interface {
    SendAudio(ctx context.Context, frame AudioFrame) error
    SendFrame(ctx context.Context, frame ImageFrame) error
    SendText(ctx context.Context, text string) error
    SendToolResult(ctx context.Context, result ToolResult) error
    Interrupt(ctx context.Context) error
    Close(ctx context.Context) error
}

type Sink interface {
    Emit(Event) // called by adapter; controller serializes delivery to RPC
}

type Config struct {
    Provider    string
    Model       string
    Region      string
    WorkspaceID string // Qwen workspace-specific domain
    APIKey      string // injected by sidecar process env, never from renderer
    Instructions string
    Tools       []model.ToolDefinition
    VADMode     string // server | semantic | manual | local
    OutputAudio bool
    Video       VideoConfig // enabled, fps, maxWidth, quality
    MaxDuration time.Duration
}

type Capabilities struct {
    Transports      []string // websocket, webrtc
    AudioInRates    []int
    AudioOut        bool
    VideoMode       string   // frames | image_items | none
    MaxFPS          float64
    MaxImages       int      // image_items mode
    ToolCalling     bool
    ParallelTools   bool
    VADModes        []string
    MaxContext      int
    InactivityLimit time.Duration
    KeepAlive       string   // none | mute_commit | frame_keepalive
}
```

### Canonical media types

- `AudioFrame`: PCM16 mono 16 kHz, 20 ms (320 samples / 640 bytes), `Seq` and `TimestampMs`.
  Adapters resample to 24 kHz when the provider requires it (OpenAI Realtime / GPT-Live).
- `ImageFrame`: JPEG bytes + width/height + timestamp + window ID + optional hash.
  Adapters map it to provider format:
  - Qwen WS: `append_video` Base64 JPG/JPEG; WebRTC: video track.
  - SeedRealtime: `input_image_buffer.append`.
  - Gemini Live: `realtimeInput.video` image/jpeg.
  - OpenAI Realtime: `conversation.item.create` with `input_image` (adapter owns
    image item IDs and deletes old ones, keeping `Capabilities.MaxImages`).
  - StepFun / audio-only: reject frame scheduling (`VideoMode: none`).
- `ToolCall` / `ToolResult`: reuse `model.ToolCall` shape (`ID`, `Name`, `Input`
  JSON) and return `{CallID, Name, OK, Output, Error}`.

### Unified events

Types emitted by the controller on `live.event`:

| Type | Payload |
|---|---|
| `state` | `state`: `connecting / ready / listening / speaking / thinking / acting / idle` |
| `input_transcript` | `itemId`, `text`, `final` |
| `output_text` | `itemId`, `delta` or `text`, `final` |
| `output_audio` | `itemId`, `pcm` (Base64 in JSON), `sampleRate`, `final` |
| `tool_call` | `callId`, `name`, `arguments` |
| `tool_result` | `callId`, `name`, `ok`, `output`/`error` |
| `approval_request` | existing approval shape (`requestId`, `name`, `input`, `reason`) |
| `turn_end` | `turnId`, `reason` |
| `usage` | `tokens`, `audioMs`, `images`, `estimatedCostCny` |
| `error` | `code` (`auth/quota/network/protocol/timeout/media/tool`), `message`, `retryable` |
| `closed` | `reason` |

## Sidecar RPC surface

Client → sidecar:

- `live.providers.list` → provider profiles + capability + docs/console URLs.
- `live.start` → `{provider, model, region, workspaceId?, video:{enabled,fps}, outputAudio, vad}`.
  Returns `{sessionId, capabilities}`. Reject if another task/live session is active.
- `live.audio` notification → `{sessionId, seq, pcm(base64), sampleRate, timestampMs}`.
- `live.text` notification → optional typed input in the active session.
- `live.interrupt` → cancel current response / barge-in; waits for the provider cancel acknowledgement before returning.
- `live.stop` → graceful close (provider close + flush events + emit `closed`).
- `live.test` → provider handshake/key check, no media (optional, P1).

Sidecar → client:

- `live.event` (one notification carrying the normalized event above).

`live.audio` is intentionally a notification like `voice.pcm`; max frame is ~854 B
base64, well under the 10 MiB RPC line limit. Video frames never cross RPC — the
sidecar captures the active window locally.

## Session flow

```
renderer --live.start--> sidecar service.liveManager
                              |
                              +-- adapter.Open() -> session
                              +-- FrameScheduler (desktop.Bridge.Capture -> JPEG)
                              +-- AudioGate <-- live.audio notifications
                              +-- provider events -> normalize -> live.event
                              +-- tool_call -> ToolBridge -> policy/approval -> tools.Registry
                              +-- tool_result -> adapter.SendToolResult (+ post-action frame)
```

1. `live.start`: validate provider/model/region and key; create session ID; emit
   `state: connecting`; call `adapter.Open`; on ready emit `state: ready`.
2. Audio path: renderer `MicCapture` streams 16k PCM16 20 ms frames; sidecar
   validates monotonic `seq`, applies optional local VAD gate, forwards to adapter.
3. Frame path: controller captures active window via `desktop.Bridge.Capture` at the
   provider profile's max FPS (default 1, Seed ≤2, OpenAI image-items ≤0.5), encodes JPEG
   (≤1280 long edge, quality ~70), skips duplicate hashes, and calls `SendFrame`.
   Providers with per-image payload limits re-encode oversized frames smaller instead
   of rejecting them, so a detailed screen never leaves the model blind or stalls the
   stale-observation guard.
4. Events: adapter emits raw events; adapter translates to canonical events; controller
   forwards to renderer and updates state.
5. Tool calls: controller serializes tool execution; see ToolBridge below.
6. Stop/interrupt: `live.stop` closes provider, frame loop, mic routing and meter;
   `live.interrupt` cancels pending tool work, sends the provider-specific cancel,
   waits for the provider write to complete, and emits `state: listening`. The
   renderer's voice barge-in detector stops TTS locally, awaits `live.interrupt`,
   and then uploads the buffered utterance so `response.cancel` is ordered before
   the new user audio. Qwen drops any late audio/text/tool calls from the
   interrupted response after an explicit interrupt, defers `response.cancel`
   until `response.created` when a response is still being created, and skips
   the cancel when no response is active. Open-mic barge-in during tool work
   uses a rolling ambient-noise floor and longer sustain window so background
   noise does not cancel actions.

## ToolBridge

- Tool definitions come from `tools.Registry.Definitions()` so the model sees the same
  tools as the text agent. Realtime models get the existing schemas; adapter transforms
  them to provider tool schema.
- Before an action tool executes, ensure a fresh observation exists. The frame loop
  may record the captured frame into `tools.RunState` (same active window), or the
  bridge may run `observe` implicitly; existing action tools validate active-window
  observation and normalized 0–1000 coordinates.
- Policy: create a per-session `policy.Engine` from the same config (`Policy`,
  `MaxActions`, `MinActionInterval`). `dry-run` denies side effects; `review` and
  sensitive actions require approval via `service.approvalBroker`; the existing
  `confirm.response` RPC confirms; UI reuses the Confirm Pill for `approval_request`.
  Voice approval: while approval is pending, the provider session suppresses and
  cancels model responses (`ApprovalModeSession`); Electron main matches a short
  allow/deny transcript against the pending request and calls the same
  `ApprovalCoordinator`/`confirm.response` path, so focus restore and pill
  cleanup stay identical. Free-form sentences never match.
- Approval and provider timeouts: Gemini closes after 120 s with no client message;
  keep the frame/audio keepalive running while waiting or bound live approval timeout;
  if the session drops, emit `error` and stop cleanly rather than sending a stale result.
- After an action, emit `tool_result`, call `adapter.SendToolResult` with the matching
  provider `call_id`, and schedule an immediate post-action frame (for image-item
  providers this is the primary way the model sees the result).
- Terminal tools (`done`, `fail`) finalize the live run instead of re-prompting the
  model: do not send their output back to the provider; close the session with
  reason `completed`/`failed` and store the terminal summary/reason in `run.json`.
- Journal: create a per-session run directory/journal (like `SubmitTask`) and record
  normalized events/tool calls/results so Live sessions stay auditable and replayable.
  Avoid persisting continuous screen frames by default; keep only action-boundary
  frames if needed.

## AudioGate and voice output

- Reuse the existing 16 kHz worklet; extract shared `MicCapture` from `VoiceController`.
- Local VAD pre-gate suppresses silence to reduce cost (providers may bill silence),
  but keep short pre-roll; disable when provider semantic VAD is required? Provider
  profiles decide (`VADMode`).
- Text output is the default for the action loop. Audio output is opt-in per session:
  - renderer gets `output_audio` PCM frames (24k) and plays them via WebAudio;
  - `live.interrupt` / user speech stops playback immediately;
  - enable browser `echoCancellation` and/or an echo gate when audio output is on;
  - the renderer currently applies a half-duplex gate: microphone upload pauses
    while assistant audio is scheduled/playing plus a short tail, preventing the
    mic from feeding TTS playback back to the provider as new user input. The
    Interrupt control stops playback and reopens the mic immediately.
- Provider keepalive:
  - Gemini: always send audio/frames at least every 120 s; close cleanly with code 1000.
  - SeedRealtime: when muted send `input_audio_mute.commit`, resume with
    `input_audio_unmute.commit` (adapter handles it).
  - Qwen/OpenAI: provider defaults; still enforce session max duration.

## Settings and onboarding

New settings fields (main process, OS-encrypted key):

- `liveProvider` (`qwen`, `gemini`, `openai`, `stepfun`, `local`, `mock`)
- `liveModel`, `liveRegion`, `liveWorkspaceId` (required for Qwen)
- `liveVideoEnabled`, `liveFps` (clamped by profile), `liveOutputAudio`
- secret storage: `liveApiKey` (single active provider key; never in `settings.json` or logs)

Launch/restart: `settings.ts` stores the key in protected storage and injects it into the
sidecar process env (`ICODE_DIVE_LIVE_API_KEY`), similar to the existing model/STT keys.
`live.providers.list` gives the renderer the provider profiles (names, models, caps,
docs/console links, pricing hints). `live.test` performs a key/handshake check without sending media.

UI:

- Settings → Voice: "Live 模式" provider cards with capability badges
  (video / tools / audio reply), official docs + console links, privacy notice, cost estimate.
- Onboarding: the voice-mode step selects Agent or Realtime and connects its model.
- Bar: Live button/state (connecting/listening/speaking/acting), transcript captions,
  Stop/Interrupt, screen-sharing indicator, error banner.
- Do not render provider-specific options in renderer; render capability-driven controls only.

## Provider profiles (first cut)

| ID | Models | Transport | VideoMode | MaxFPS | Tools | Notes |
|---|---|---|---|---|---|---|
| `qwen` | `qwen3.8-omni-flash-realtime`, `qwen3.5-omni-plus-realtime`, `qwen3.5-omni-flash-realtime` | WS (WebRTC later) | frames | 1 | function_call (+MCP) | workspace domain; wait `session.updated` |
| `gemini` | `gemini-4-live` | WS | frames | 1 | function_call | setup/setupComplete; 120 s inactivity timeout |
| `openai` | `gpt-realtime-2.1`, `gpt-realtime-2.1-mini` | WS | image_items | 0.5 | function_call | no native video; delete old image items |
| `stepfun` | StepAudio realtime models | WS | none | 0 | function/retrieval | tool output flow needs verification |
| `mock` | `mock-live` | in-process | frames | 1 | yes | deterministic tests/UI dev |

## State machine

```
idle -> connecting -> ready -> listening <-> thinking <-> acting
                                  ^                 |
                                  +---- speaking <--+
any state -> closing -> closed
any state -> error -> closed (or retry policy)
```

One active runtime at a time: `live.start` must reject while a task or preview is
running (and `SubmitTask` must reject while Live is active), unless listen-only
mode is explicitly added later.

## Phased implementation

1. **P0 skeleton**: `internal/live` types/interfaces + mock adapter + manager/controller
   audio-only RPC; `MicCapture` extraction; Live UI state + Settings provider list.
2. **P1 Qwen WS**: real adapter handshake/session.update/audio/text + state; no video/tools.
3. **P2 frames + tools**: FrameScheduler + ToolBridge + policy/approval/journal; add
   Gemini as second adapter to prove the abstraction is not Qwen-shaped.
4. **P3**: additional providers (SeedRealtime, OpenAI Realtime, local MiniCPM-o), cost
   meter and provider-specific extensions.
5. **Tests**: mock adapter contract tests; golden event fixtures from official docs;
   RPC integration tests; renderer LiveController tests; no real provider keys in CI.

## Open questions

- Exact approval UX during a live session: reuse Confirm Pill 1:1 or add a compact
  in-bar approval card with a shorter timeout?
- Whether to expose provider-specific extensions (Qwen MCP, Seed proactivity,
  Gemini Google Search) in v1 or keep the UI to core capabilities.
- Whether Live sessions should create normal `runs` records (for history) or a
  separate `live_runs` history type.
- Local Omni (MiniCPM-o) hosting: sidecar child process vs user-managed vLLM/SGLang server.
