# iCode Dive architecture

> **Agent harness (2026-12-24):** the product voice path is now the turn-based
> agent harness over the shared execution core
> (`internal/agent` + `internal/planner` + `internal/speech` +
> `internal/execution`). The realtime voice path remains available as an
> optional separate session loop using the same execution core. See
> [`docs/adr/0001-turn-based-agent-harness.md`](adr/0001-turn-based-agent-harness.md).
> The realtime sections below document the optional realtime path and the
> shared components. The desktop picks one mode per session in Settings → Model
> (`voiceMode: "agent" | "realtime"`); modes are never mixed inside one session.

iCode Dive is a voice-first computer-use harness. The default Dive Bar path is
push-to-talk: microphone audio -> MiniMax transcription -> turn-based planner
(MiniMax M4) with policy-gated tools -> MiniMax TTS playback. The earlier
realtime path (Qwen-Omni-Realtime or Gemini Live) remains available as an
optional session loop that handles microphone audio, spoken replies, optional
active-window frames and tool calls in a single session. Electron is only a UI
shell; the runtime lives in one Go sidecar. The boundary between them is
JSON-RPC 2.0 over NDJSON stdio.

```text
       Dive Bar: 16 kHz microphone audio
                  │
                  ▼
┌──────────────────────────────────────────────┐
│ Electron UI shell (React renderer + preload) │
│  Dive Bar · Console · Dive Overlay ·         │
│  Confirm Pill · Onboarding · Tray            │
└──────────────────┬───────────────────────────┘
                   │ JSON-RPC 2.0 over NDJSON stdio
                   ▼
┌──────────────────────────────────────────────┐
│ Go sidecar                                   │
│  voice agent        push-to-talk audio → STT │
│                     → agent planner loop →   │
│                     TTS → WebAudio           │
│  planner / speech   MiniMax-M4, asr-1.0, TTS │
│  execution core     tool call → policy →     │
│                     approve → execute →      │
│                     observe → verify         │
│  optional realtime  Qwen-Omni-Realtime,      │
│                     Gemini Live, mock        │
│  tools              observe, observe_region, │
│                     wait_for_change, plan,   │
│                     mark, act, click, type,  │
│                     press, scroll, drag,     │
│                     open_url, open_app,      │
│                     focus_window, list_windows,│
│                     done, fail               │
│  policy             dry-run / review / auto, │
│                     limits, guards, approvals│
│  desktop bridge     native capture and input │
│                     or mock                  │
│  storage            run.json, journal.jsonl, │
│                     JPEG frames              │
└──────────────────────────────────────────────┘
```

## Components

### Electron UI shell (`desktop/`)

- React + TypeScript renderer (`desktop/src/renderer`), main process
  (`desktop/src/main`) and named preload bridges (`desktop/src/preload`).
- Owns windows, the Dive Bar, Console workspace, Dive Overlay, Confirm Pill,
  first-run Onboarding and the tray.
- `contextIsolation: true`, `nodeIntegration: false`; the renderer cannot execute
  tools or open provider sessions directly.
- `desktop/src/shared/protocol.gen.ts` is generated from the Go protocol contract;
  `desktop/src/main/rpcBridge.ts` exposes the sidecar RPC surface to renderer
  windows through one `dive:rpc` channel with a per-window allowlist.
- The Dive Bar is a single compact floating orb (68 px) with no text input or
  persistent panel. Settings → Model → Voice mode selects one session mode:
  **Agent** (default) records push-to-talk audio (`agent.audio` →
  `agent.audio.commit`), transcribes it, runs the planner/tool loop and plays
  MiniMax TTS audio; **Realtime** streams 16 kHz PCM16 continuously through
  `live.audio` and plays provider audio. Both use AudioWorklet capture and
  WebAudio playback. A transient
  single caption bubble shows listening/thinking/acting/speaking state, a
  transcript, tool status, approval prompt, error or offline hint; there is no
  idle caption. Hovering shows a short hint in a separate click-through,
  non-focusable tooltip window (so showing the hint never resizes the Bar
  window or causes hover flicker), and right-clicking (or Shift+F10 / the
  Context Menu key while the orb is focused) opens a custom menu (start/stop
  listening, history, settings, quit). Hover uses a subtle ring rather than
  scaling the orb; only a left-button press scales it slightly, and menu
  opening fades/slides without a pop-in zoom. The transparent window
  resizes to its content; dragging the orb moves it anywhere inside the work
  area (no corner snap), and captions/menus open inward based on the nearest
  screen half. The orb's placement (anchor + screen center) is persisted in
  `userData/ui-state.json` and restored on the next launch (clamped to the
  current monitor work area). Approvals use the
  Confirm Pill with voice or Allow/Deny; while one is pending the orb turns amber
  with a count badge. On Windows the Bar window is a tool window, so it is
  excluded from the Alt+Tab switcher.
- Focus is handed back to the target window before an approval resumes.
- Keyboard listening toggle: `CommandOrControl+Shift+Space` is a global shortcut
  that sends `dive:bar-toggle-listening` to the Dive Bar renderer without
  stealing focus from the target window (`Ctrl+Alt+Space` still reveals/focuses
  the Bar). In Agent mode it starts or commits push-to-talk recording (and
  interrupts active work); in Realtime mode it starts or stops the live session.
  The renderer also handles the same chord locally if global registration fails.
- Realtime mode voice barge-in: while assistant TTS audio is playing, the renderer keeps the
  microphone upload gated for echo protection but watches the gated signal with
  an echo-aware detector (`desktop/src/renderer/live/bargeIn.ts`) against the
  playback envelope. Sustained speech above the estimated self-echo stops local
  playback, awaits `live.interrupt`, then flushes the buffered speech frames.
  While the mic is open during thinking/acting, the same detector cancels
  in-flight response/tool work; open-mic barge-in uses a rolling ambient-noise
  floor (measured while frames stream normally) and a longer sustain window so
  background noise and TTS tails do not interrupt tool work. Barge-in is
  disabled while an approval is pending so spoken approvals still reach the
  approval parser. Agent mode uses push-to-talk; starting a recording or
  clicking the orb stops local playback, and `agent.interrupt` cancels the
  current planner/tool turn.
- Dive Overlay draws an AI action layer from `live.event` `action` reports: a
  cursor halo with fading trail, click/double/right ripples, drag path, scroll
  widget, keyboard keycaps and typing stream HUD, amber approval box, subtle
  grounded-target outline, and success/warning/error result marks. It does not
  draw a second cursor arrow: native input bridges glide the real system cursor
  with eased moves (Windows `SendInput`, macOS CoreGraphics, Linux X11/XTest;
  180 ms for click/scroll, an optional 180 ms pre-drag glide before the eased
  drag path), so the overlay halo tracks the visible OS pointer. Drag reports carry `glideMs` and the overlay waits for
  the pre-glide before drawing the path; typing HUD fast-forwards remaining
  text when `tool_result` arrives. Action visuals start only after validation,
  stale checks, approvals and target grounding, and rejected or stale calls
  emit no `action` event. If the user moves the pointer during an AI glide or
  drag, or types on the keyboard while an AI keyboard action is about to start
  or between typing chunks, the bridge stops the action (releasing any held
  button), the tool bridge returns a cancelled `tool_result` telling the model
  to stop and wait, and the overlay hides active visuals and shows an amber
  “You took over” pause mark. Drags that cross monitor boundaries are routed to every
  intersecting per-display overlay window with the same timeline; only the
  destination display shows the label, drop ripple and result mark, while other
  displays show only the clipped path and moving halo. Native Wayland cannot
  query or move the global cursor, so the Linux bridge falls back to static
  target visuals without glide/takeover.
- Settings → Desktop & Bridge exposes an AI action feedback mode: Follow system
  (default, uses `prefers-reduced-motion`), Full (keeps all animation even when
  the OS asks for reduced motion), Subtle (static halo/labels/HUD/approval box/
  result marks, no trail, ripples or loops) and Off (hides the action layer;
  Confirm Pill still handles approvals). The preference is desktop-only and
  persisted in `settings.json`. Overlay windows remain click-through,
  non-focusable and content-protected.
- Own UI surfaces are excluded from model screenshots and screen capture by default
  (Settings → Privacy & Logs).
- Auto-update (`desktop/src/main/updater.ts`) runs only in packaged builds via
  `electron-updater` and the embedded `app-update.yml` (GitHub Releases
  `icodehq/icode-dive`). It checks in the background every 6 hours by default,
  downloads only on user action, and restarts/installs on request. Release jobs
  generate and validate `latest.yml`, `latest-linux.yml`, `latest-mac.yml` (and
  the macOS update zips/blockmaps) before publishing.

### Go sidecar (`sidecar/`)

- `sidecar/internal/agent` — turn-based agent session: planner calls, tool-call
  loop, terminal outcome and normalized events.
- `sidecar/internal/planner` — planner contract and MiniMax M4 OpenAI-compatible
  client (tool calls, images, reasoning history).
- `sidecar/internal/speech` — STT/TTS contracts and MiniMax `asr-1.0` / T2A
  clients (PCM16 WAV wrapping, 24 kHz PCM output).
- `sidecar/internal/execution` — shared tool executor: validation, policy,
  approvals, target freshness, execution, verification and loop guards.
- `sidecar/internal/session` — shared event, state, usage and error contract
  aliased by the realtime path as `live.Event`.
- `sidecar/internal/live` — optional realtime session manager, provider-neutral
  events, frame scheduler, tool bridge adapter over `internal/execution`,
  runtime recorder and offline mock provider.
- `sidecar/internal/live/providers` — native WebSocket adapters for
  Qwen-Omni-Realtime and Gemini Live,
  including audio, image frames, transcripts, tool calls and error mapping. The
  Qwen adapter prepends a short silent PCM frame before images when no recent
  audio was appended, reconciles `response.output` tool arguments with
  `arguments.done`, `output_item.done` and streamed argument deltas so a
  truncated snapshot does not discard a complete call, and closes missing
  trailing braces only when a truncated argument value is complete and the
  repaired object validates. Interrupts are only sent as `response.cancel` for
  an active response; a cancel that would land before `response.created` is
  deferred until the response is created, and the provider's harmless
  `Cannot cancel response before response.created` error is ignored.
- `sidecar/internal/live/media` — active-window screenshot capture/encoding helpers,
  including re-encoding frames that exceed a provider's base64 image limit instead
  of dropping them.
- `sidecar/internal/tools` — observation, accessibility element targets,
  coordinate/grounding fallback, target-local freshness checks, adaptive
  post-action observation, focus/window tools, the `act` batch envelope and
  terminal tools. Element targets are re-read against a fresh accessibility
  scan before dispatch; spatial targets compare the actual target-region pixels
  against the last frame the model saw. `observe_region` frames stay in the
  full-window coordinate system but expose `target.frame_id` crop mapping.
- `sidecar/internal/grounding` — optional OpenAI-compatible vision adapter that
  resolves `target.query` to viewport coordinates; it requests normalized
  0–1000 coordinates from the grounder with a 20 s request timeout and accepts
  0–1 or legacy pixel fallbacks while rejecting malformed answers (which are
  not cached).
- `sidecar/internal/clarification` — deterministic and optional model-assisted
  ambiguity detection for the pre-action clarification gate.
- `sidecar/internal/verify` — post-action verdicts (`confirmed` /
  `contradicted` / `uncertain`). Raw captured frames are compared over the
  target ROI when available, with the thumbnail diff retained as a bounded
  fallback for fixture/mock snapshots.
- `sidecar/internal/policy` — dry-run / review / auto mode evaluation, limits,
  loop guards and approval requests.
- `sidecar/internal/approval` — shared request/decision/pending broker types used
  by the service and live tool bridge.
- `sidecar/internal/desktop` — bridge interfaces, thumbnail/raw-region diffing,
  accessibility element inspection (`ElementInspector` where the platform
  exposes a tree), window enumeration (`WindowLister`), geometry and
  native/mock/fixture implementations (Windows/Linux X11/XWayland/macOS).
- `sidecar/internal/service` — agent and realtime session lifecycle
  (`agent.start`/`live.start`), shared harness instructions and tool schemas,
  approvals, run history, window queries and shutdown.
- `sidecar/internal/store` — run metadata, JSONL journal and frame storage.
- `sidecar/internal/model` — tool-call and tool-definition wire types.
- `sidecar/internal/protocol` — single source of truth for RPC method names,
  payload types and event types.
- `sidecar/internal/rpc` — generic JSON-RPC 2.0 server/client over NDJSON stdio.
- `sidecar/internal/rpcapi` — typed handler binding from the protocol contract to
  the service facade.
- `sidecar/internal/eval` and `sidecar/cmd/dive-bench` — headless fixture-based
  evaluation harness and CLI.
- `sidecar/cmd/protocol-ts` — generates `desktop/src/shared/protocol.gen.ts` from
  the Go protocol contract.
- `sidecar/cmd/sidecar` — process entry point, flags and provider registration.

### Agent Host (`agent-host/`)

- Standalone Node/TypeScript service, independent of Electron and the Go
  sidecar. It owns coding-agent CLI detection, process/session truth, native
  session IDs, structured event parsing, and the profile-scoped local socket
  protocol (socket/token permissions, versioned hello, incarnation IDs,
  bounded replay and client backpressure).
- Adapter-contract harness catalog: Claude Code, Codex, OpenCode, Gemini CLI,
  Qwen Code and Cursor are the current structured adapters. Each adapter
  declares prompt input, streaming/tool-event support, resume mode, permission
  modes and cancellation; fixed argv with no shell and bounded process-tree
  cancellation. The sidecar caches detection and only exposes available
  adapters with capabilities. See [`docs/agent-host.md`](agent-host.md).
- The Go sidecar wraps the host through `internal/agenthost` (client/lazy
  supervisor) and `internal/harnessdispatch` (workspace registry, one active
  binding, pending target choice, durable session mapping). The realtime model
  uses `dispatch_harness_task` / `resolve_harness_choice` /
  `get_harness_task_status` / `stop_harness_task`; every model dispatch produces
  a confirmation card with the original words, an editable final prompt, and
  captured active-window context, confirmed by voice or button and emitted as
  `live.event` `harness_choice` / `harness_status`. The agent planner and the
  optional realtime model share the same dispatch tools. Workspace paths stay in the
  sidecar, the frame path stays local to the desktop UI, and the model only sees
  opaque IDs and short names. There is no task queue or
  worktree layer, and headless per-action approvals remain harness-owned. The
  host deliberately knows nothing about policy or approvals.

### Platform layers

The Go harness, agent loop, planner/speech clients, shared execution core,
tools, policy, realtime adapters, storage and RPC layer are platform-neutral
and CI-tested on Windows, Linux and macOS. Desktop bridges sit
behind `sidecar/internal/desktop` interfaces; Windows, Linux and macOS are equal
targets. Native bridges live in `internal/desktop/windows` (Win32),
`internal/desktop/linux` (X11/XWayland via XTEST) and `internal/desktop/macos`
(CoreGraphics/ApplicationServices). On Windows, active-window observation is
read-only while a shell surface is foreground (Alt+Tab/Task View, Start, taskbar)
and only recovers focus from a hidden, cloaked or own-process window, so
background polling never cancels the system window switcher. Window frames are
captured with `PrintWindow` (with a screen `BitBlt` fallback) so only the target
window is rendered: the Dive Bar, Overlay, Confirm Pill and any overlapping
application never appear in model screenshots or affect action verification.
The shared pointer motion core in `internal/desktop` implements eased
click/scroll glide, drag pre-glide, drag paths and the 12 px user-takeover
verification for all native bridges. On Windows, keyboard takeover uses a
lazy low-level keyboard hook (`WH_KEYBOARD_LL`) that ignores injected events
and records only the timestamp of physical keydowns; `type` checks it before
starting and between input chunks, and `press` checks it before sending. If
the hook cannot be installed it degrades gracefully, and non-Windows platforms
keep pointer-only takeover for now. Windows reads the cursor with
`GetCursorPos` and injects `SendInput` in virtual-desktop coordinates; macOS
reads `CGEventGetLocation` and posts CoreGraphics mouse events in Quartz global
points; Linux X11/XWayland uses `QueryPointer` and XTEST in root pixels. The
sidecar reports the cursor start point and drag `glideMs` so the overlay halo
and drag path stay in sync with the real OS cursor. During those glides and
drags each bridge compares the actual cursor with the expected step position;
a deviation over 12 px is treated as user takeover and aborts the action safely
(after releasing any held mouse button). Native Wayland cannot query or move
the global pointer and falls back to static target visuals without takeover.

## Tool execution reliability and accessibility boundary

- **Element tables are active-window scoped.** `observe` may return numbered
  elements (`e1`, `e2`, ...) read from the active window's accessibility tree.
  Inputs are capped at 150 elements, sorted with dialog/menu/popover/sheet
  layers first; elements whose center is outside the active window are dropped.
  Password/secure fields are marked `sensitive` and their value is never sent
  to the model.
- **Element ids are presentation references, not handles.** Before dispatch the
  sidecar re-reads the live element list and matches role/name/layer/rect; a
  changed or missing control returns `stale_target` and requires a fresh
  `observe`. No accessibility pointer crosses the JSON-RPC boundary.
- **Spatial targets are checked against the frame the model saw.** Point,
  bounds, grounding-query and element targets compare the target patch (actual
  pixels, not the 64×36 thumbnail) before dispatch. Approval waits re-capture
  and reject if the target area changed. A stale target refreshes the model
  frame and returns a recoverable error.
- **Post-action observation is adaptive.** Action tools wait at least the
  configured settle delay, then poll (bounded by `SettleMax`, production default
  `1200 ms`) for a visible change and a short stabilization interval instead of
  capturing once at a fixed 150 ms. The OS verifier compares raw pixels over
  the target ROI when available; thumbnails remain only for legacy/fixture
  snapshots.
- **Crop mapping is explicit.** `observe_region` keeps the full-window action
  coordinate system and returns a crop frame id. Passing `target.frame_id` with
  a point maps normalized crop coordinates back into the full window before
  targeting; unknown/expired ids are rejected.
- **`act` is a policy-preserving batch.** The live bridge expands each
  `act` step into a normal tool call, so policy, approvals, target freshness,
  post-action verification and journal/event reporting remain per-step. It
  stops on the first failure and never adds an arbitrary shell tool.
- **Focus/window/app controls.** `list_windows` is read-only; `focus_window`
  and `open_app` by name are side-effect tools subject to the same policy and
  approval model. App-name resolution is best effort per platform and falls
  back to explicit paths.

Packaging builds Windows NSIS, Linux AppImage and macOS DMG (x64 and arm64)
artifacts in CI.

## How a session runs

The desktop selects one mode per session in Settings → Model (`voiceMode`). Both
modes share the same execution core, approval flow, journal and replay.

1. **Start** — click the Dive Bar orb (or press `Ctrl`/`Cmd`+`Shift`+`Space`).
   In **Agent** mode (default) Electron calls `agent.start`; the sidecar creates
   an agent session with the shared harness instructions, tool schemas and the
   active policy mode. In **Realtime** mode Electron calls `live.start` instead
   and opens the configured provider WebSocket. One active session is allowed
   across both modes (`agent_busy` / `live_busy`).
2. **Speak** — Agent mode records push-to-talk 16 kHz mono PCM16 through
   `agent.audio`, then `agent.audio.commit` wraps it in WAV and sends it to the
   configured STT provider. The transcript becomes the next user turn. Realtime
   mode streams 16 kHz mono PCM16 continuously through `live.audio`; the provider
   emits live input transcripts, text deltas, PCM16 24 kHz spoken audio and/or
   tool calls. `live.text` remains available for programmatic text-only turns.
3. **Plan and gate** — in Agent mode the planner (`MiniMax-M4` by default) runs
   the tool-call loop; final assistant text is synthesized to TTS. In Realtime
   mode the provider decides the next step directly. In both modes every tool
   call passes through the policy engine. Review approvals are delivered as
   `approval_request` events; the UI raises a Confirm Pill (target-anchored when
   coordinates are available, otherwise near the active window center) and the
   orb shows an amber pending badge. The user can answer by voice (`approve` /
   `deny`, `批准` / `拒绝`) or with the Allow/Deny controls; either path returns a
   single-use `confirm.response`. In Agent mode the orb records an approval
   utterance; the sidecar routes it as `input_transcript` instead of a new
   planner turn. In Realtime mode the provider response for the approval
   utterance is suppressed.
4. **Act** — the shared executor validates the call, checks stale targets,
   runs approvals and target grounding, emits an `action` live event
   (normalized target/from/to, cursor start, button/count/direction/keys/text)
   immediately before the desktop bridge executes it, then returns a
   `tool_result` that updates the overlay result mark with the execution status
   and verification verdict. If physical user input interrupts a pointer
   action, the result is `status: cancelled` with a “user took over input”
   error and the model is instructed to stop and wait for the user instead of
   retrying. In Agent mode the tool result is appended to the planner
   conversation and the loop continues until final text, a terminal tool or an
   error; terminal `done` / `fail` tools end the turn while keeping the session
   ready for the next utterance. In Realtime mode terminal tools end the live
   session and finalize the run.
5. **Record** — the runtime writes run metadata, transcripts, tool events,
   approval events and errors to `runs/<id>/run.json` and `journal.jsonl`; Console
   history and renderer-only replay read from local data. Raw audio is not saved
   by default.

## Security and trust boundaries

- The renderer runs with `contextIsolation: true` and `nodeIntegration: false`;
  preload exposes named operations only.
- The sidecar owns tools, policy, agent/provider sessions, storage and
  approvals; the renderer cannot execute tools directly.
- Approval request IDs are single-use and time-bounded; loop guards stop repeated
  no-change or repeated-click patterns. No-change counts are tracked per action
  signature across intervening observations in a bounded recent history, and reset
  on a new user turn; a contradicted verification verdict counts as no visible
  change, and `expected_effect` wording is ignored when comparing repeated
  actions. After verification, the tool result's `changed` flag and summary text
  follow the verifier verdict so a stale tool-side diff cannot report "No visible
  change detected" alongside a confirmed verdict.
- Updater IPC is accepted only from the main Console window; the UpdaterService
  keeps auto-check preferences in desktop-updates.json, logs to logs/updater.log,
  and relies on HTTPS metadata with SHA-512 verification from electron-updater.
  Release metadata is assembled and verified by desktop/scripts/merge-update-metadata.cjs
  before upload; no new network listener is opened.
- Voice approval does not let the model approve itself: in Agent mode the
  sidecar routes the approval utterance to `input_transcript` without adding it
  to the planner conversation; in Realtime mode the provider response for that
  utterance is suppressed/cancelled. The Electron main process matches only
  short unambiguous transcript phrases bound to the pending request ID, and
  confirmation still goes through the trusted UI `confirm.response` path
  (including focus restore and pill cleanup). UI controls remain available as
  fallback.
- Run folders and frame reads stay inside the local data directory; frame paths
  are validated before reading or revealing.
- Content protection excludes app windows from model screenshots and screen
  capture.
- The `action` live event carries the coordinates, button/direction/keys and
  text needed for the overlay HUD, reusing arguments already present in the
  `tool_call`. It is emitted only on local stdio/IPC after validation,
  stale checks, approvals and grounding, is not written to `run.json` or
  `journal.jsonl`, and is rendered in click-through, non-focusable,
  content-protected overlay windows. It never feeds policy or approval
  decisions. The AI action feedback mode lives in the existing desktop
  `settings.json`; changing it only updates overlay presentation and does not
  alter tool execution, approvals, capture scope or key handling. User
  takeover detection reads the current cursor position only while an AI
  pointer action is in flight (Windows `GetCursorPos`, macOS
  `CGEventGetLocation`, Linux `XQueryPointer`); the cursor position itself is
  not stored or sent anywhere, and only the standard cancelled `tool_result` is
  journaled. Windows keyboard takeover uses a local `WH_KEYBOARD_LL` hook while
  the sidecar runs, filters injected events and stores only the latest physical
  keydown timestamp—never key codes, text or window content; if the hook is
  blocked the feature is disabled without affecting pointer takeover.
- The sidecar is a local child process speaking NDJSON over stdio, not a network
  service.
- API keys are stored with OS secure storage and never written to settings, RPC
  or logs; the main process passes the decrypted planner (and optional
  live/STT/TTS) keys to the sidecar child only through its environment at
  launch. In Agent mode, push-to-talk audio goes to the STT provider, the
  transcript plus active-window screenshots/accessibility data goes to the
  planner provider, and final assistant text goes to the TTS provider. In
  Realtime mode, microphone audio and optional active-window frames go to the
  configured realtime provider. The selected `voiceMode` is UI/desktop state and
  never lets the renderer choose arbitrary endpoints or execute tools.

See [SECURITY.md](../SECURITY.md) and
[What leaves your computer](https://icodehq.github.io/icode-dive/what-leaves-your-computer/).

## More

- [Protocol reference](protocol.md)
- [ADR 0001: Turn-based agent harness](adr/0001-turn-based-agent-harness.md)
- [Realtime design](realtime-design.md)
- [Realtime models](realtime-models.md)
- [README](../README.md)
