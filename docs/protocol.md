# iCode Dive sidecar protocol

The Go sidecar is the runtime boundary. Clients — the Electron shell, a test
harness or another agent — talk to it with **JSON-RPC 2.0 over NDJSON stdio**.
Every frame is one JSON object followed by a newline on the sidecar's
stdin/stdout. The sidecar does not open a network port.

The wire contract is defined once in `sidecar/internal/protocol` (method names,
JSON-RPC payload types and event types). The generic JSON-RPC transport lives
in `sidecar/internal/rpc`. The TypeScript declarations in
`desktop/src/shared/protocol.gen.ts` are generated from the Go contract by
`sidecar/cmd/protocol-ts` and checked in CI.

## Envelope

Request:

```json
{"jsonrpc":"2.0","id":1,"method":"live.start","params":{"provider":"qwen","model":"qwen3.8-omni-flash-realtime","region":"cn-beijing","workspaceId":"ws-...","outputAudio":true,"video":{"enabled":false}}}
```

Response:

```json
{"jsonrpc":"2.0","id":1,"result":{"sessionId":"live_1","provider":"qwen","model":"qwen3.8-omni-flash-realtime","state":"connecting"}}
```

Error:

```json
{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"sessionId is required","data":{"code":"invalid_params"}}}
```

Notification (no `id`, server → client):

```json
{"jsonrpc":"2.0","method":"live.event","params":{"type":"state","sessionId":"live_1","state":"listening"}}
```

Standard JSON-RPC error codes are used (`-32700` parse error, `-32600` invalid
request, `-32601` method not found, `-32602` invalid params, `-32603` internal error)
plus application errors:

| Code | Data `code` | Meaning |
|---:|---|---|
| `-32003` | `approval_not_found` | approval request not found or already resolved |
| `-32006` | `run_not_found` | saved run not found |
| `-32008` | `live_busy` | a realtime session is already active, or an agent session blocks starting realtime |
| `-32009` | `live_not_found` | realtime session not found or provider unavailable |
| `-32010` | `agent_busy` | an agent session is already active, or a realtime session blocks starting an agent |
| `-32011` | `agent_not_found` | agent session not found |
| `-32012` | `speech_unavailable` | speech transcription is not configured |

## Methods

| Method | Purpose |
|---|---|
| `ping` | Liveness check for the sidecar process. Returns `version` and `protocolVersion`; the sidecar increments `protocolVersion` on incompatible contract changes. |
| `config.get` | Read non-secret configuration (version, bridge, policy) from the sidecar. |
| `window.active` | Query the current active-window observation/bounds used by the desktop bridge. |
| `window.focus` | Return focus to the target window before an approval resumes. |
| `live.providers.list` | List registered realtime providers (`qwen`, `gemini`, `claude`; plus `mock` with `--enable-mock-provider`), their models, regions and capabilities. |
| `live.start` | Start a realtime session: `provider`, optional `model`, `region`, `workspaceId`, `instructions`, `vadMode`, `outputAudio`, `fileSearch` (opt-in; declares and allows the `find_files` tool for this session), `saveTranscript` (journal what is said, as text), `continueRunId` or `continueRecent` (see [Continuing a conversation](#continuing-a-conversation)), `video` (`enabled`, `fps`, `maxWidth`, `quality`). The provider API key is read from the sidecar's `ICODE_DIVE_LIVE_API_KEY` environment variable. One active session at a time. |
| `live.audio` | Append a microphone chunk to the active session: `sessionId`, `seq`, base64 16 kHz mono PCM16 `pcm`, `sampleRate`, `timestampMs`. |
| `live.text` | Send typed user text to the active session: `sessionId`, `text`. Starts a model response in text-only sessions. |
| `live.interrupt` | Interrupt the current model response/playback: `sessionId`. |
| `live.stop` | End the active session and finalize the recorded run: `sessionId`. |
| `agent.start` | Start one turn-based agent session: `planner` (registered planner id; `minimax` is registered at sidecar startup using `ICODE_DIVE_PLANNER_API_KEY`, `deepseek` using `ICODE_DIVE_DEEPSEEK_API_KEY`, `qwen` when a Bailian Workspace ID or Qwen planner base override is configured using `ICODE_DIVE_QWEN_API_KEY`, and experimental/adapter-only `claude` using `ICODE_DIVE_CLAUDE_API_KEY` — mock-tested only, not live-verified; test harnesses may register `mock`), optional `model`, optional `instructions`, and `fileSearch`, `saveTranscript`, `continueRunId`, `continueRecent` as in `live.start` (all off by default). One active session across realtime and agent modes. Returns `sessionId`, `mode: "agent"`, `planner`, `model`, `state`. **Trust boundary:** planner requests send the transcript, tool results, active-window screenshots and accessibility data to the selected planner provider. DeepSeek server-side tools (web search, OCR, fetch), Qwen provider-side search/tools (`enable_search`) and Claude provider-side tools are never enabled; the harness owns all tools and policy. Qwen workspace IDs are validated as hostname-safe labels and regions are allow-listed before workspace-scoped URL derivation; Claude ignores ambient `ANTHROPIC_*` credentials and uses only an explicit validated base URL. |
| `agent.text` | Send typed user text to the active agent session: `sessionId`, `text`. Runs the planner/tool loop until final text, a terminal tool, or an error. (Internal/evaluation helper; the product voice path uses `agent.audio` + `agent.audio.commit`.) |
| `agent.audio` | Append one push-to-talk microphone chunk to the active agent session: `sessionId`, `seq`, base64 16 kHz mono PCM16 `pcm`, `sampleRate`, `timestampMs`. Audio is buffered until commit; max 500 s / 50 MB. |
| `agent.audio.commit` | End the current utterance: the sidecar converts buffered PCM to WAV, calls the configured speech-to-text endpoint, emits `state: "transcribing"` and submits the transcript to the agent planner loop. Returns `ok`, `sessionId`, `transcript`. The active speech provider is selected at sidecar startup with `--speech-provider minimax|deepseek|qwen` (empty follows `--agent-provider`, default `minimax`; `--agent-provider claude` requires an explicit speech provider). MiniMax uses `asr-1.0` at `ICODE_DIVE_STT_BASE_URL` with `ICODE_DIVE_STT_API_KEY` (falling back to the MiniMax planner key); China keys need `https://api.minimaxi.com/v1`. DeepSeek uses `/v1/tools/asr` at the DeepSeek base URL with `ICODE_DIVE_DEEPSEEK_API_KEY` and accepts 16-bit PCM WAV or Ogg Opus (≤8 MiB, ≤120 s). Qwen uses `qwen-audio-3.1-asr-flash` at the workspace-scoped DashScope multimodal-generation endpoint with `ICODE_DIVE_QWEN_API_KEY`, the configured Bailian Workspace ID and region, and accepts 16-bit PCM WAV (≤300 s; base64 request bounded to 10 MiB). **Trust boundary:** microphone audio is sent to the configured speech-to-text provider. |
| `agent.interrupt` | Cancel the current agent planner/tool turn: `sessionId`. |
| `agent.stop` | End the active agent session and finalize the recorded run: `sessionId`. |
| `confirm.response` | Answer an approval request by single-use request ID (`requestId`, `allow`, optional `always`); returns `grantId` when `always` saved a grant. |
| `approvals.grants.list` | List the standing "always allow" grants (`id`, `tool`, `app`, `title`, `createdAt`, `lastUsedAt`, `uses`), newest first. |
| `approvals.grants.revoke` | Revoke one grant (`id`) or all of them (`all: true`); returns `revoked`. |
| `harness.choice.resolve` | Resolve a pending coding-Harness target choice: `pendingId`, `action` (`confirm`, `select`, `cancel`, `choose_folder`, `select_folder`), optional candidate `workspaceId`/`harness`, optional `prompt` to replace the pending final prompt from the trusted desktop handoff card, and `path` only for the trusted desktop folder picker. Returns the resulting binding and started state. |
| `runs.list` | List saved sessions/runs (realtime and agent) from the local data directory. |
| `runs.get` | Read one run's metadata, steps, journal and frame references. |
| `runs.clear` | Clear saved run history (the active realtime or agent run is preserved). |

The desktop selects one session mode in Settings (`voiceMode: "agent" | "realtime"`)
and calls only the corresponding RPC family for a session. The sidecar still
accepts both families and enforces mutual exclusion: an active agent session
blocks `live.start` (`live_busy`), and an active realtime session blocks
`agent.start` (`agent_busy`). Both modes execute tools through the same shared
execution core and approval flow.

Agent provider presets are selected at sidecar startup (`--agent-provider` and
`--speech-provider`) and exposed to the renderer as `agentProvider` in settings;
the renderer passes that id as `agent.start.planner`. The sidecar registers
`minimax`, `deepseek` and experimental adapter-only `claude` planners, and
registers `qwen` when a Bailian Workspace ID (or Qwen planner base override) is
configured. `claude` requires an explicit `--speech-provider` (`minimax`,
`deepseek` or `qwen`) because Claude has no STT/TTS. Their keys are separate:
`ICODE_DIVE_PLANNER_API_KEY` for MiniMax, `ICODE_DIVE_DEEPSEEK_API_KEY` for
DeepSeek (planner and DeepSeek speech), `ICODE_DIVE_QWEN_API_KEY` for Qwen
(planner and Qwen speech), and `ICODE_DIVE_CLAUDE_API_KEY` for the Claude
planner. A key is never reused across providers. The Claude adapter does not use
ambient `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN` or `ANTHROPIC_BASE_URL`; the
desktop passes `--claude-model` (default `claude-opus-5-6`), `--claude-effort`
(default `medium`), `--claude-base-url` (default `https://api.anthropic.com`)
and the sidecar validates them. Its request mapping (`--claude-max-tokens`
64000 default, 300 s timeout) is mock-tested only and has not been verified
against a live Anthropic endpoint. Qwen planner/ASR/TTS also use the
`--qwen-workspace-id` (`ws-...`) and `--qwen-region` (`cn-beijing` default or
`ap-southeast-1`); defaults are `qwen3.8-max`, `qwen-audio-3.1-asr-flash` and
`qwen-audio-3.1-tts-plus` with voice `longanhuan_v3.1`, and the planner defaults
to `reasoning_effort=medium` with `max_tokens=32768`. The desktop's Qwen Agent
preset shares its workspace/region fields with Qwen realtime mode but stores its
API key as a separate `qwenApiKey` secret. DeepSeek has no realtime voice model,
so Realtime mode remains Qwen-Omni-Realtime or Gemini Live.

## Server notifications

| Notification | Purpose |
|---|---|
| `live.event` | Provider-neutral session events for both realtime and agent sessions (see below). |

### `live.event` types

| Type | Payload highlights |
|---|---|
| `state` | `sessionId`, `state`: `connecting`, `ready`, `listening`, `transcribing`, `speaking`, `thinking`, `acting`, `idle`, `closing`, `closed` |
| `input_transcript` | `role`, `text`/`delta`, `final` |
| `output_text` | `text`/`delta`, `final` |
| `output_audio` | base64 `pcm` (PCM16 24 kHz), `sampleRate`. For agent sessions the sidecar synthesizes final assistant text through the active speech provider and emits this event before the turn ends: MiniMax T2A (`ICODE_DIVE_TTS_API_KEY` falls back to the MiniMax planner key; `ICODE_DIVE_TTS_BASE_URL` for region), with `--speech-provider deepseek`, DeepSeek `/v1/tools/tts` (`ICODE_DIVE_DEEPSEEK_API_KEY`, voice `stella` or `tide`), or with `--speech-provider qwen`, Qwen `qwen-audio-3.1-tts-plus` SSE PCM (`ICODE_DIVE_QWEN_API_KEY`, Workspace ID/region, voice `longanhuan_v3.1`; long text is split at sentence boundaries into bounded requests and concatenated). **Trust boundary:** assistant text is sent to the configured TTS provider. |
| `tool_call` | `callId`, `name`, `arguments` |
| `action` | `callId`, `name`, `input`, `action`: `windowId`, `windowRect`, normalized `target`/`to`/`cursorStart` (0–1000), optional desktop-pixel `bounds`, `button`, `count`, `direction`, `amount`, `keys`, `text`, `durationMs`, optional `glideMs` |
| `tool_result` | `callId`, `name`, `ok`, `status`, `output`/`error`, `observationId`, `verdict`, `target`, `question`, `options`, `data`, `changed` (the provider receives the structured result JSON, including optional `elements`/`windows`/`steps`/`data`; the UI event keeps the compact fields) |
| `tool_cancelled` | `callIds`, `reason` |
| `clarification` | `callId`, `status`, `question`, `options` |
| `approval_request` | `requestId`, `callId`, `name`, `reason`, `input`, `app`/`appTitle` (target process name and window title), `grantable` |
| `approval_resolved` | `requestId`, `callId`, `name`, `allowed`, `reason` (the user's reason, `approval timed out`, `cancelled`, `always allowed from now on`, or `always allowed` without a request when a grant answered), `app`, `grantId` |
| `harness_choice` | `harnessChoice`: `status` (`pending`, `needs_folder`, `resolved`, `cancelled`, `error`), `pendingId`, `question`, `originalText`, `finalPrompt`, `visualContext` (`windowId`, `windowTitle`, `processName`, `frameId`, non-sensitive `elements`, `capturedAt`, `source`; plus `framePath` for the local desktop UI only), short-name `workspaces` (`id`, `name`), `harnesses` (`id`, `label`, `available`, `reason`), default/selected IDs and message. Voice and the Orb handoff card resolve the same pending ID. |
| `harness_status` | `harnessStatus`: active `state` (`running`, `completed`, `failed`, `cancelled`), short `workspaceName`, `harnessLabel`, `workspaceId`, `harness`, `sessionId`, optional `exitCode`/`error`. |
| `turn_end` | `reason` |
| `usage` | token/audio/image usage report |
| `error` | `code` (`auth`, `quota`, `network`, `protocol`, `timeout`, `media`, `tool`, `connect`, `internal`), `message`, `retryable` |
| `closed` | session closed; includes `reason` (for example `completed`, `failed`, `stopped`, `provider_error`, `closed`) |

For a realtime session, a `tool_result` is returned to the provider and the
model continues the turn. For an agent session, the tool result is appended to
the planner conversation and the agent loop calls the planner again (unless the
tool is terminal or the loop stops). In both cases clients receive the event
for UI and journal purposes, and the shared execution core enforces policy,
approvals, stale-target checks and verification. The `confirm.response` RPC
resolves an `approval_request` from the UI before the tool executes;
the decision, or the timeout, is then emitted and journaled as
`approval_resolved`, before the action runs.

Coding-Harness dispatch uses the same event channel for its handoff
confirmation state. The model tool `dispatch_harness_task` never starts a
coding agent directly: it always returns a `needs_choice` result with a
single-use `pending_id` and emits `harness_choice` containing the user's
original words, an editable final prompt, and captured active-window context
(window title, referenced non-sensitive element names, and a frame path for
the local desktop UI). `resolve_harness_choice` accepts only `confirm`,
`select`, `choose_folder`, or `cancel`, never accepts a filesystem path, and
cannot rewrite the final prompt. A model-mediated start requires a later user
turn than the one that created the pending choice. The trusted desktop handoff
card resolves through `harness.choice.resolve` against the same pending ID;
that RPC is the only path that may carry folder-picker paths or replace the
final `prompt` after the user edits it. `harness_choice` and `harness_status`
are emitted on `live.event`; the model only sees opaque workspace IDs and
short display names, while absolute workspace paths remain in the sidecar
registry and `framePath` stays local to the desktop UI. This handoff
confirmation is separate from side-effect action approval.

`action` is emitted for click, scroll, drag, type, press, open_url and open_app
immediately before the desktop bridge executes them, only after policy checks,
stale-observation checks, approval and target grounding have passed. For drag,
`glideMs` (when present) is the pointer glide from the current cursor to the
drag start that runs before the drag itself (`durationMs`); platforms without
pointer animation ignore it and the overlay omits the pre-glide phase when
`cursorStart` is absent. `cursorStart` is reported by bridges implementing the
optional cursor locator (Windows, macOS, Linux X11/XWayland); native Wayland
omits it and falls back to a static target halo.

The `drag` tool also takes an optional `path`: up to 200 waypoints
(`{x, y}`, normalized 0-1000 in the latest full frame) between `from` and `to`.
The button stays pressed along the polyline, which the bridges follow at
constant speed in steps of about 12 px, so the model can draw freehand strokes,
curves and shapes in paint or whiteboard apps (one drag per stroke; `act` can
batch several). Without `duration_ms` a path drag lasts 40 ms per point
(400-5000 ms). `path` is not offered when the grounding mode requires
`target.query`, and it cannot be combined with `frame_id` targets. The `action`
event of such a drag carries the waypoints as `path` (same coordinates as
`target` and `to`) so the overlay draws the real stroke; policy, approvals and
destructive-word checks are unchanged (`drag` is still the tool name), and the
verifier's region covers the whole stroke.

The `draw` tool draws a whole figure on the sheet of Paint (Windows). Its
`strokes` (up to 40 of `kind` `line`, `curve`, `rectangle` or `ellipse`) are in
coordinates of the model's own: the sidecar finds the sheet through
accessibility, then scales the figure to `size` percent of it (default 70) and
places it at `position` (default `center`), keeping its proportions. `add` draws
in the coordinates of the last figure. `beside` (`left` or `right`) puts a new
subject, in coordinates of its own, next to the last figure and what was added to it:
on the same ground, `size` percent as tall (default 50), and on the other side
when the one asked for has less than half the room. `depth` draws the figure as a solid: the
sidecar projects its closed shapes to the upper right and leaves out the hidden
edges. If another tool is selected the sidecar first clicks the brush button.
The mouse follows exact screen pixels; the `action` events carry the same route
rounded to 0-1000. The call is one action for policy, approval and
limits; each click and stroke still emits its own `action` event, named `click`
or `drag`, with the call's `callId`.

If physical user input interrupts a pointer glide or drag, or physical
keyboard activity interrupts a `type`/`press` action on Windows, the existing
`tool_result` is returned with `ok: false`, `status: "cancelled"` and an error
starting `"cancelled: user took over input"`; the model is instructed to stop
and wait for the user's next instruction. This reuses the existing
`tool_result` shape and adds no JSON-RPC method or event type. It is a
display-only notification for the Overlay AI action layer and is not persisted
to the run journal. It does not change the JSON-RPC method set or approval flow:
rejected, denied, stale or ungrounded calls emit no `action` event, and the
following `tool_result` (including its `verdict`) supplies the final ok/warning/
error state. Keys and typed text in `action` duplicate the tool arguments already
delivered on `tool_call`; overlay windows are click-through, non-focusable and
content-protected.

### Continuing a conversation

Every `live.start` opens a new provider session. With `continueRunId` the
sidecar adds the record of that saved run, and of the runs it continued, to the
session's instructions. With `continueRecent` it does so for the latest run, if
that was with the same provider and ended at most 30 minutes ago; otherwise the
session starts empty. `continueRunId` wins when both are set, and an unknown run
is an error. The result's `continuedFrom`, also saved in `run.json`, names the
run that was continued.

The record holds what was said and the actions with their arguments and
outcome, newest 8,000 characters; results' texts and frames are left out. What
was said is only there for runs started with `saveTranscript`, which journals
`user_text` and `assistant_text` entries (`text`); other runs contribute the
first request, the actions and the summary. The record is marked as reference,
not instructions, and earlier approvals do not carry over: each action still
passes policy and approval. All three parameters are off by default.

## Approvals

A side-effect action in `review` mode raises an `approval_request` event with a
request ID and readable action summary. The client answers with `confirm.response`
once; the sidecar enforces single-use IDs and a timeout. In `auto` mode policy
limits and loop guards still apply.

A `grantable` request may be answered with `allow: true, always: true`: the
sidecar then saves a standing grant for that tool (`click`, `type`, `press`,
`scroll`, `drag`, ...) in that application, keyed by its lowercased process name
(`hrclient.exe`), in `approval_grants.json` in the data directory. Later
ordinary review approvals for the same tool in the same application are
answered by the grant without asking (an `approval_resolved` with `grantId`
and no `approval_request`). Only the plain review approval is grantable:
sensitive (Win key, Alt+F4, Ctrl+Shift+Esc) and destructive approvals (delete,
send, pay, shell commands, ...; `del` in typed text only where it can be a
command, since it is a common Italian and Spanish word) and `open_app`/`open_url` always ask, and an
action without a known target process cannot be granted. A grant covers the
whole application, so for a browser it covers every site. Grants are revoked
with `approvals.grants.revoke`; a revocation applies from the next action. In `dry-run` mode side-effect tools are
blocked or planned without execution.

During a live session, while an approval is pending the sidecar tells the
provider session to suppress/cancel model responses so the user's spoken
decision is transcribed without becoming a model turn. Electron's main process
matches a short, unambiguous final input transcript (`approve`/`allow`/`yes`… or
`deny`/`no`/`cancel`…, and the Chinese equivalents `批准`/`允许`/`确认`/`可以`…
or `拒绝`/`取消`/`不批准`…) against the pending request and resolves it through
the same single-use `confirm.response` path as the Allow/Deny controls. Longer
sentences, questions and negated approvals never match, so unrelated speech
cannot authorize an action. UI controls and keyboard shortcuts remain as a
fallback.

## What is deliberately not in the protocol

- No network listener, HTTP server or remote auth surface. The sidecar is a child
  process over stdio.
- No raw provider credentials in RPC responses. The live API key stays in OS secure
  storage and is passed to the sidecar only through its process environment at
  launch.
- No arbitrary shell tool in the tool set. Tools are observation (active-window
  frame/ROI plus optional accessibility element table), element/coordinate
  input, focus/window listing, app/URL launch, wait/mark, the policy-preserving
  `act` batch envelope and done/fail.
- No accessibility handles in RPC. Element ids are scoped to the latest
  `observe` result; the sidecar re-reads and revalidates them before dispatch
  and returns `stale_target` when they changed. Accessibility goes through
  `ElementInspector` in the sidecar, not through client payloads. After `type`,
  the focused field (never a password field) is read back on Windows; when it
  does not hold the typed text the `tool_result` fails and its `error` quotes
  the end of the field. When `target` is a text field but the focus is on another
  kind of control (a popup opened), nothing is typed and the call is rejected. A
  `click` on a whole list, tree or table is rejected too when another item lies
  in its middle.

## Related

- [Architecture](architecture.md)
- [Realtime design](realtime-design.md)
- [Realtime models](realtime-models.md)
- [README · Realtime model configuration](../README.md#realtime-model-configuration)
- [SECURITY.md](../SECURITY.md)
