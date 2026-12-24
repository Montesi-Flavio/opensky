# Security policy

iCode Dive is a computer-use harness: it can capture the active window, read text on
screen, and send mouse, keyboard, scroll and drag input. Treat every bug in that path
as security-sensitive until proven otherwise.

## Supported versions

Security fixes land on `master`; there are no maintained release branches yet.

## Reporting a vulnerability

Please report vulnerabilities privately through GitHub's **Security → Report a
vulnerability** flow on [icodehq/icode-dive](https://github.com/icodehq/icode-dive).
If private reporting is unavailable, open an issue that describes only the affected
component and ask for a private channel — do not paste exploit details, API keys,
private screen contents or run journals into a public issue.

Include, when you can:

- the affected commit, component (sidecar, policy, desktop bridge, voice, RPC,
  renderer/preload) and platform;
- a minimal reproduction or test case;
- the impact you believe it has;
- whether the issue requires a malicious model, a malicious local client, or only
  normal model behaviour.

We aim to acknowledge reports within a few days and will credit reporters who want
credit.

## Security model and trust boundaries

The design is documented in [README.md](README.md#security-and-trust-boundaries) and
[docs/architecture.md](docs/architecture.md). The short version:

- **Electron is a UI shell.** `contextIsolation` is on, `nodeIntegration` is off, and
  the preload exposes named operations only. The sidecar owns tools, policy, model
  calls, storage and approvals.
- **The sidecar is a local child process.** It speaks JSON-RPC 2.0 over NDJSON stdio.
  It is not a network service and does not listen on a port.
- **The Agent Host is a separate local Node service.** `agent-host/` owns coding-agent
  CLI processes and session truth over a profile-scoped local socket or Windows
  named pipe. It does not import Electron or the sidecar and opens no network port.
  On POSIX the host directory is `0700`, its 32-byte token and socket are `0600`,
  and the versioned `hello` handshake uses constant-time token comparison; frames
  are capped at 4 MiB. Durable `sessionId` and per-process `incarnationId` are
  distinct, and stale incarnations are rejected for input and cancellation. Fixed
  adapter argv is used with no shell; cancellation kills the process tree.
- **Voice Harness dispatch keeps paths out of the model.** The sidecar
  `internal/harnessdispatch` registry stores workspace absolute paths and reports
  only opaque `workspaceId` values plus short display names to the active agent
  planner or realtime model and desktop choice card. A new folder enters only through the trusted desktop
  folder picker or a validated folder path on `harness.choice.resolve`; model tools
  (`dispatch_harness_task`, `resolve_harness_choice`, etc.) reject paths and
  select only catalogued IDs. Pending choices are single-use and time-bounded;
  model-mediated confirmation must arrive in a later user turn than the dispatch
  request, while the trusted desktop UI resolves through `harness.choice.resolve`.
  One live Harness task is allowed at a time. Target confirmation is **not**
  permission approval: Harness permission modes are mapped by each adapter, the
  agent planner or realtime model cannot select `unattended`, and per-action approvals inside headless
  Harnesses remain the Harness's own responsibility until a hooks/plugin approval
  bridge is added. Workspace/session state is stored at
  `<dataDir>/harness-state.json` with mode `0600`.
- **The Agent Host is launched lazily by the Go sidecar.** The sidecar sets the
  host profile directory and supplies a Node runtime (development `node`, packaged
  desktop embedded Node via `ELECTRON_RUN_AS_NODE=1`); the host itself stays a
  separate process and protocol. The bundled desktop copies `agent-host/dist` and
  its runtime dependency outside the app asar.
- **Active-window capture is the default boundary.** iCode Dive does not stream the
  whole desktop. In Agent mode the microphone is captured only while push-to-talk
  recording is active; in Realtime mode it streams only while that session is
  active. Dive Bar, Console, Overlay and Confirm Pill are excluded from model
  screenshots and screen-sharing capture by default.
- **Accessibility data stays in the active window.** Optional element tables are
  read from the active window only, capped at 150 items, drop off-window
  elements, and redact values for secure/password fields. Element ids are
  re-read and revalidated in the sidecar before any action; no native
  accessibility handle crosses the RPC boundary.
- **Side-effect tools pass through policy.** Dry-run / review / auto modes, per-action
  limits, rate limits, loop guards and single-use time-bounded approvals are enforced
  in the sidecar, not by prompt instructions.
- **Approvals are single-use and time-bounded.** A reply cannot approve a different
  action or replay an earlier approval.
- **Keys use OS secure storage.** DPAPI on Windows, Keychain on macOS, OS keyring on
  Linux. Planner, STT, TTS and optional realtime keys are not written to
  `settings.json`, returned through RPC, rendered back into the UI or written to
  logs; the main process passes them to the local sidecar only through its child
  environment.
- **Model data flows are mode-specific.** In Agent mode, push-to-talk audio goes to
  the configured STT provider, the transcript plus active-window screenshots and
  accessibility data goes to the planner provider, and final assistant text goes
  to the TTS provider. In Realtime mode, microphone audio and optional active-window
  frames go to the configured realtime provider. Both modes share policy, approvals,
  verification and journal; the desktop selects one mode per session and the
  renderer cannot choose arbitrary endpoints.
- **No account, no analytics SDK, no telemetry endpoint.** Run journals, settings and
  frames stay in the local app data directory.
- **Run folders stay inside the data directory.** Frame paths are validated before
  reading or revealing.
- **Overlay action visuals are display-only.** `live.event` `action` payloads reuse
  the validated tool call's normalized coordinates, keys and typed text, are emitted
  only after policy/approval/grounding, are not written to the run journal, and render
  in click-through, non-focusable, content-protected overlay windows. They never
  authorize or modify an action.
- **User takeover checks are read-only.** While an AI pointer glide or drag is in
  flight, the native bridge reads the cursor position (Windows `GetCursorPos`, macOS
  `CGEventGetLocation`, Linux `XQueryPointer`) to detect physical pointer movement
  and cancel the action; the cursor position itself is not stored or transmitted
  beyond the standard cancelled `tool_result`. Native Wayland cannot query the
  global pointer and uses the static overlay fallback. On Windows, keyboard
  takeover uses a local `WH_KEYBOARD_LL` hook that ignores injected events and
  records only the latest physical keydown timestamp—never key codes, text or
  window content; if the hook is blocked, keyboard takeover is disabled and
  pointer takeover still works.

## Out of scope

- Risks that only exist after a user intentionally configures a malicious model
  endpoint, installs a modified sidecar, or runs with a permissive policy.
- Vulnerabilities in upstream model providers, OS components or third-party binaries
  not bundled by this repository (report those to their maintainers).
- Screen content visible to a model you chose to send it to. Read
  [What leaves your computer](https://icodehq.github.io/icode-dive/what-leaves-your-computer/)
  before using a cloud endpoint.

## Hardening checklist for users

- Keep the default **review** policy for side-effect actions; use **dry-run** when
  trying a new model or a new app.
- Use **dry-run** or a local/self-hosted STT, planner and TTS setup if speech or
  screen context should not leave the machine.
- Keep **content protection** enabled and exclude sensitive apps from the active
  window you expose to a model.
- Press `Esc` twice to stop a task immediately; close the microphone to end a voice
  session.
