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
- **Active-window capture is the default boundary.** iCode Dive does not stream the
  whole desktop or microphone continuously. Dive Bar, Console, Overlay and Confirm
  Pill are excluded from model screenshots and screen-sharing capture by default.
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
  Linux. Keys are not written to `settings.json`, returned through RPC, rendered back
  into the UI or written to logs.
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
- Use **dry-run** or a local whisper.cpp/STT setup if speech should not leave the
  machine.
- Keep **content protection** enabled and exclude sensitive apps from the active
  window you expose to a model.
- Press `Esc` twice to stop a task immediately; close the microphone to end a voice
  session.
