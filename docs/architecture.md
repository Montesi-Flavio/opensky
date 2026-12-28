# iCode Dive architecture

> **Agent harness (2026-12-24):** the default voice mode is the turn-based
> agent harness over the shared execution core
> (`internal/agent` + `internal/planner` + `internal/speech` +
> `internal/execution`). Realtime mode is a separate first-class session loop
> using the same execution core. See
> [`docs/adr/0001-turn-based-agent-harness.md`](adr/0001-turn-based-agent-harness.md).
> The realtime sections below document Realtime mode and the shared components.
> The desktop picks one of the two voice modes per session in Settings → Model
> (`voiceMode: "agent" | "realtime"`); modes are never mixed inside one session.

iCode Dive is a voice-first computer-use harness. The default Dive Bar path is
push-to-talk: microphone audio -> transcription -> turn-based planner with
policy-gated tools -> TTS playback. Agent mode uses one full-stack preset for all
three stages: MiniMax by default (MiniMax M4 planner, `asr-1.0` STT, MiniMax
TTS), DeepSeek (experimental: `deepseek-flash` planner, DeepSeek ASR/TTS), or
Qwen (experimental quality-first: `qwen3.8-max` planner, Qwen Audio 3.1 ASR/TTS
with one Bailian API key + Workspace ID + region). The experimental Claude
adapter (`claude-opus-5-6` default, not live-verified) is planner-only and pairs
with a separately selected MiniMax, Qwen Audio or DeepSeek voice provider.
Realtime mode (Qwen-Omni-Realtime or Gemini Live) is a separate first-class
session loop that handles microphone audio, spoken replies, optional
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
│  planner / speech   MiniMax/DeepSeek/Qwen/   │
│                      Claude (planner only)  │
│  execution core     tool call → policy →     │
│                     approve → execute →      │
│                     observe → verify         │
│  realtime mode      Qwen-Omni-Realtime,      │
│                     Gemini Live, mock        │
│  tools              observe, observe_region, │
│                     wait_for_change, plan,   │
│                     mark, act, click, type,  │
│                     press, scroll, drag,     │
│                     draw,                    │
│                     open_url, open_app,      │
│                     focus_window,            │
│                     list_windows, find_files │
│                     (opt-in), done, fail     │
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
  TTS audio from the selected MiniMax, DeepSeek, Qwen or Claude preset (Claude uses a separately selected speech provider); **Realtime** streams 16 kHz PCM16 continuously through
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
- `sidecar/internal/planner` — planner contract, shared OpenAI-compatible Chat
  Completions request/response mapping, MiniMax M4 / DeepSeek Flash /
  Qwen3.8-Max clients (tool calls, images, reasoning history), and the
  experimental Claude adapter using the official Anthropic Go SDK (Messages API,
  adaptive thinking, `output_config.effort`, streaming, replayable provider
  thinking state, tool results and screenshot input; mock-tested only, not
  live-verified). DeepSeek's server-side tools, Qwen's provider-side
  search/tools and Claude provider-side tools are not enabled; all tools stay in
  the harness.
- `sidecar/internal/qwen` — workspace/region validation and endpoint helpers for
  Alibaba Cloud Bailian's workspace-scoped Qwen endpoints.
- `sidecar/internal/speech` — STT/TTS contracts, shared PCM16 WAV helper, MiniMax
  `asr-1.0` / T2A clients, DeepSeek ASR/TTS clients and Qwen Audio ASR/TTS
  clients (24 kHz PCM output).
- `sidecar/internal/execution` — shared tool executor: validation, policy,
  approvals, target freshness, execution, verification and loop guards.
- `sidecar/internal/session` — shared event, state, usage and error contract
  aliased as `live.Event` for Realtime sessions.
- `sidecar/internal/live` — realtime session manager, provider-neutral
  events, frame scheduler, tool bridge adapter over `internal/execution`,
  runtime recorder and offline mock provider.
  With `--enable-mock-provider --mock-script <file>` the mock answers given
  texts with the tool calls in the file, for replays without a model; they go
  through the same policy, approvals and checks. The shells never pass
  `--mock-script`.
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
- `sidecar/internal/grounding/local` — local `target.query` grounding on the
  Windows desktop bridge (on by default, `--local-grounding=false` or
  `ICODE_DIVE_LOCAL_GROUNDING=0` to disable). It is tried before any vision
  grounder. Windows OCR (`Windows.Media.Ocr`, the user's profile languages)
  reads the fresh window capture at about 2560 and 5120 px on the long side
  and gives the position, because it measures where text is drawn. UI
  Automation names and rectangles of the window's on-screen, enabled controls
  are used to choose among several OCR matches (the nearest one wins) and,
  alone, when OCR finds nothing (icons, unreadable text). UI Automation
  rectangles are not trusted first: Chromium/WebView2 report them unzoomed,
  10% off in a page zoomed to 90%. A label inside a longer OCR line, a static
  element whose name only contains the query, or a button whose name is
  mostly other words ("Riprendi · In pausa" for "Pausa") is not a match, and
  several equally good places fail as `target_low_confidence` instead of
  guessing. Matching ignores case, punctuation and role words such as
  "button" or "pulsante", but the query must be the text shown on screen,
  not a translation. Local grounding alone never enables the query-only
  schema (`--grounding-mode=require`), since it cannot find unlabeled icons.
  Before any grounder, a query that is exactly the label of one control in the
  latest element table, with or without a role word, resolves to that control;
  anything weaker, ambiguous or outside the ROI goes to the grounder. Queries
  that name no control ("button", "cursor") fail as `target_invalid`.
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
  Realtime model share the same dispatch tools. Workspace paths stay in the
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
`PrintWindow` draws from the `GetWindowRect` corner, invisible resize borders
included, so the capture is cropped to the DWM extended frame bounds that
define the window rectangle; frame pixels then line up with screen pixels
(they were 7-8 px off before).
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

- **Element tables are active-window scoped.** `observe` and, after acting, the
  action tools may return numbered elements (`e1`, `e2`, ...) read from the
  active window's accessibility tree. Actions return none while screen sharing
  is off.
  Inputs are capped at 150 elements, sorted with dialog/menu/popover/sheet
  layers first; elements whose center is outside the active window are dropped.
  Password/secure fields are marked `sensitive` and their value is never sent
  to the model.
- **Element ids are presentation references, not handles.** Before dispatch the
  sidecar re-reads the live element list and matches role/name/layer/rect; a
  changed or missing control returns `stale_target` and requires a fresh
  `observe`. An id is looked up in the table the model had when it sent the
  call, also when an earlier call has refreshed the table since. No accessibility pointer crosses the JSON-RPC boundary.
- **Spatial targets are checked against the frame the model saw.** Point,
  bounds, grounding-query and element targets compare the target patch (actual
  pixels, not the 64×36 thumbnail) before dispatch. Approval waits re-capture
  and reject if the target area changed. A stale target refreshes the model
  frame and returns a recoverable error.
- **A moving page does not block every action.** When the window as a whole
  differs from what the model saw, but it is the same window at the same place, a
  call still runs if it does not depend on the change: `open_url`, `open_app`
  and `focus_window`; a `scroll` at a point; `type` into a text field that looks
  the same; keys without a target while the same control has the focus.
  Otherwise the window is captured twice more, 120 ms apart, and compared
  leaving out the areas that move (a video), up to 60% of it. Any other change is
  refused as stale. The check after an approval works the same way.
- **Strokes of one drawing may touch.** A drag with a `path` sent together with
  the stroke before it, or following a step of the same `act`, is checked
  against the screen that action left, not the older frame the model saw. It is
  refused if that stroke failed, if anything else changed, or if another window
  is in front. A drag without a `path` keeps the stricter check.
- **The drawing sheet is found, not guessed (Windows, Paint only).** The bridge
  reads the rectangle of Paint's sheet and the selected tool from its
  accessibility tree (`SheetLocator`), which nothing else in the capture scope
  changes. `draw` places figures on it, off the edge by 5%, and refuses strokes
  that would leave it. A `drag` that starts on the sheet and ends outside is
  refused too, with the sheet's position. Other apps have no sheet: `draw` is
  refused there and `drag` is unchanged.
- **Post-action observation is adaptive.** Action tools wait at least the
  configured settle delay, then poll (bounded by `SettleMax`, production default
  `1200 ms`) for a visible change and a short stabilization interval instead of
  capturing once at a fixed 150 ms. The OS verifier compares raw pixels over
  the target ROI when available; thumbnails remain only for legacy/fixture
  snapshots.
- **Typed text is read back (Windows).** `type` reads the focused control
  through UI Automation before and after typing (`FocusedTextReader`) and
  compares the text before the caret with what it typed, ignoring white space
  and typographic punctuation. A match gives a `confirmed` verdict with source
  `readback`; a field that holds something else fails the call (and stops an
  `act`) with the last 160 characters it reads, so the model does not report
  success or type over it. Only the foreground window's focused control is read,
  at most the length of the typed text plus 64 characters; password fields are
  never read, and a field that cannot tell (not readable, emptied by a submit,
  another field) leaves the visual verdict in place. A field that reads the same
  as before gives an `uncertain` verdict. When the target is a text field but a
  button, list item or the like has the focus, nothing is typed. The excerpt goes to the
  model and the local run journal. The check is off when the verifier is.
- **Bare desktop (Windows).** With the desktop or the taskbar in front there is no
  window to observe. `open_app`, `open_url` and `focus_window` still run, with
  the usual policy and approval; any other action is refused and the error says
  to open or focus a window first. Screen sharing waits for a window instead of
  switching off. With no foreground window at all (locked screen) everything is
  refused, as before.
- **Keys without a text field report the text they produced.** When the focus is
  not in a text field (a calculator), `type` and Enter compare the window's
  accessibility labels before and after, and the result quotes up to four new
  ones ("Converti da 1.258 Ore"), so that a wrong mode does not go unnoticed.
  Protected controls are left out, and nothing is quoted while screen sharing
  is off.
- **`done` does not cover a failed action.** When the last action of the user's
  request failed or was rejected, the first `done` is refused with that error;
  the model has to finish, `fail`, or confirm with a second `done`. Input meant
  for a window the model has not seen since switching to it is rejected.
- **Element positions follow the page zoom (Windows).** A WebView2 page zoomed by
  its application can report its elements at their unzoomed positions. When the
  document is its pane at another scale, the element table is corrected by that
  factor. `type` and `press` do not click a target that already has the focus.
- **Windows typing inserts or uses real keys.** A focused multi-line edit
  control (`Edit`/`RichEdit*`, such as Notepad's) gets the whole text in one
  undoable `EM_REPLACESEL` message, because the Windows 11 Notepad loses fast
  keys; the clipboard is not used. Everywhere else, characters on the target's keyboard layout
  are sent as key presses; only the others (AltGr symbols, emoji, input-method
  languages, Caps Lock on) are injected as Unicode, one at a time, because a
  busy application can read the last injected character for all queued ones.
- **Crop mapping is explicit.** `observe_region` keeps the full-window action
  coordinate system and returns a crop frame id. Passing `target.frame_id` with
  a point maps normalized crop coordinates back into the full window before
  targeting; unknown/expired ids are rejected.
- **`act` is a policy-preserving batch.** The live bridge expands each
  `act` step into a normal tool call, so policy, approvals, target freshness,
  post-action verification and journal/event reporting remain per-step. It
  stops on the first failure and never adds an arbitrary shell tool.
- **Calls sent together.** Models often send a click, the text and Enter at once,
  before seeing what the first one did. A `type` or `press` queued before the
  previous action finished is checked against the screen that action left, not
  the older one the model was shown, provided the same window is in front.
  Any other change, another window or a pointer action is still refused as
  stale, and keyboard input after a failed action is refused. Policy and
  approvals apply to each call as usual.
- **`done` after a failed action** is refused, and refused once more if no
  action has succeeded since; a third call passes, because the result may be
  there anyway.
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
3. **Plan and gate** — in Agent mode the selected planner (`MiniMax-M4` by
   default, or DeepSeek `deepseek-flash` / Qwen `qwen3.8-max` / Claude
   `claude-opus-5-6`, the last adapter-only and not live-verified) runs the tool-call loop; final
   assistant text is synthesized to the selected provider's TTS. In Realtime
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
   The decision (or its timeout) is emitted and
   journaled as `approval_resolved`; Settings → Approval & safety lists the
   approvals of the last 40 saved sessions from these journals (read through
   `runs.list`/`runs.get`). The Confirm Pill's **Always** answer saves a
   standing grant for that tool in that application (by process name) in
   `<dataDir>/approval_grants.json`; later plain review approvals for it are
   answered without asking and journaled as `approval_resolved` with a
   `grantId`. Sensitive and destructive approvals and `open_app`/`open_url`
   are never grantable. Settings → Approval & safety lists the grants and
   revokes them (`approvals.grants.list` / `approvals.grants.revoke`).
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
5. **Record** — the runtime writes run metadata, tool events, approval events
   and errors to `runs/<id>/run.json` and `journal.jsonl`, plus the transcript
   of both sides when the session asks for it (`saveTranscript`). A later session
   of either mode can continue a saved one: its text and actions then go to that
   session's provider as part of the instructions
   (`internal/service/conversation.go`). Console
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
  Gemini Live finalizes transcripts only at the end of a turn, which waits for
  the action being approved, so its adapter finalizes an answer after a 700 ms
  pause instead. Words transcribed within 600 ms of the request, and any earlier
  speech, never answer it. Gemini responses are not suppressed: a cancellation
  by the server waits up to 3 s for the user's decision, and an identical call
  sent again while the first is pending is answered by the first one's result.
- Run folders and frame reads stay inside the local data directory; frame paths
  are validated before reading or revealing.
- Content protection excludes app windows from model screenshots and screen
  capture. On Windows the sidecar also never treats a window of the app or of
  its child processes (the Flutter shell's Dive Bar, Overlay and Confirm Pill
  popups) as the active window to capture or act on.
- Local grounding reads the active window's accessibility tree and runs OCR on
  a fresh capture of that window, entirely on this machine: nothing
  is sent anywhere and nothing is stored. Only the matched label and its
  bounds enter the tool result. It runs only after the action passed
  validation, policy and approval, like any grounder.
- `open_app` takes an absolute executable path or, on Windows, the name of an
  installed app. A name is matched (case, spaces and punctuation ignored, but
  not `+` and `#`: "Notepad" is not "Notepad++") against the `.lnk`, `.url` and
  `.appref-ms` shortcuts of the user's and the shared Start menu and desktop,
  against the shell's Applications folder, which also has the Store apps
  ("Blocco note"), also by the English name in their package id ("Notepad"),
  and, for common Windows programs, by their English or Italian name whatever
  language Windows lists them in ("Esplora file" for "File Explorer"),
  then against `.exe` programs on `PATH`. Only an exact name, or the single app
  whose name contains it, is launched (`ShellExecute` on the shortcut or on
  `shell:AppsFolder\<id>`). Otherwise nothing is launched and the
  error lists up to five similar app names (edit-distance similarity),
  so a misheard name ("DigiPresenza" for "DGPresenze") needs a second,
  exact call. Only those matching names are disclosed to the model, and the
  launch still goes through policy and approval.
  - On Windows, an app that is already open is not started again: after the
    same approval, its front-most window (restored if minimized) is brought to
    the front, and the result says so and lists the titles of its other
    windows. Windows are matched by AppUserModelID, then by executable. The
    tool's `new_window: true` input, or any `args`, starts the app anyway.
    After a start, the app's new window is awaited (up to 4 s) and brought to
    the front if Windows left it behind, on any display; if that fails, the result names the
    window so that the model focuses it instead of opening the app again.
- File search is opt-in (Settings → Privacy → File search, sent as
  `live.start` `fileSearch`; off by default). Without it the session neither
  declares nor executes `find_files`, and a failed `open_app` path only tells
  the model not to guess. With it:
  - `find_files` searches file and folder names, never contents, and returns
    matching paths with size and date. By default it walks the user's profile
    (six levels, skipping hidden folders and `AppData`) and the program install
    folders (Program Files, `AppData\Local\Programs`; `/Applications` on
    macOS, `/opt` and `/usr/share/applications` on Linux); with `folder` it
    walks only that absolute folder, a drive root included. Symlinks and
    junctions are not followed, and each search is bounded to 300,000 entries
    and 6 seconds. It is read-only in policy, so it runs without approval; the
    names and paths it returns are sent to the model provider.
  - A failed `open_app` (relative, missing or folder path) lists up to five
    `.exe` paths whose name matches, from the named folder (or its parent,
    never a drive root), Program Files, `AppData\Local\Programs`, Desktop and
    Downloads.
  - Launching a found program still goes through `open_app`, policy and
    approval.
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
  or logs; the main process passes the decrypted MiniMax, DeepSeek, Qwen,
  Anthropic/Claude and realtime/STT/TTS keys to the sidecar child only through
  its environment at launch. `ICODE_DIVE_PLANNER_API_KEY` is used only for
  MiniMax; DeepSeek planner and speech use `ICODE_DIVE_DEEPSEEK_API_KEY`; Qwen
  planner and speech use `ICODE_DIVE_QWEN_API_KEY`; Claude uses
  `ICODE_DIVE_CLAUDE_API_KEY`. The Claude adapter ignores ambient
  `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN` and `ANTHROPIC_BASE_URL` values and
  uses only its explicit configuration. A full-stack speech provider key is never
  reused for a different provider. In Agent mode, push-to-talk audio goes to the
  selected STT provider, the transcript plus tool results, active-window
  screenshots and accessibility data goes to the selected planner provider, and
  final assistant text goes to its TTS provider. In Realtime mode, microphone
  audio and optional active-window frames go to the configured realtime
  provider. The selected `voiceMode` and `agentProvider` are UI/desktop state and
  never let the renderer choose arbitrary endpoints or execute tools; DeepSeek
  server-side tools, Qwen provider-side search/tools and Claude provider-side
  tools are disabled. Qwen workspace IDs are validated as hostname-safe labels
  and regions are allow-listed before URL derivation; Claude base URLs are
  validated by the sidecar. DeepSeek is not a Realtime provider. When Claude is
  selected, the planner ignores `ANTHROPIC_*` ambient credentials and requires an
  explicit MiniMax, Qwen Audio or DeepSeek speech provider; default
  `claude-opus-5-6` requires 30-day Anthropic data retention (use
  `claude-opus-5-5` for ZDR).

See [SECURITY.md](../SECURITY.md) and
[What leaves your computer](https://icodehq.github.io/icode-dive/what-leaves-your-computer/).

## More

- [Protocol reference](protocol.md)
- [ADR 0001: Turn-based agent harness](adr/0001-turn-based-agent-harness.md)
- [Realtime design](realtime-design.md)
- [Realtime models](realtime-models.md)
- [README](../README.md)
