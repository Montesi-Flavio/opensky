# iCode Dive architecture

iCode Dive is a computer-use harness. Electron is only a UI shell; the runtime lives in
one Go sidecar. The boundary between them is JSON-RPC 2.0 over NDJSON stdio.

```text
       Text or push-to-talk voice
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
│  harness loop     plan → tool call → policy  │
│                   → execute → observe        │
│  context budget   thumbnails, latest frame,  │
│                   compaction summaries        │
│  model clients    OpenAI-compatible,         │
│                   Anthropic-compatible, mock │
│  tools            observe, observe_region,   │
│                   wait_for_change, plan,     │
│                   mark, click, type, press,  │
│                   scroll, drag, open_url,    │
│                   open_app, done, fail       │
│  policy           dry-run / review / auto,   │
│                   limits, guards, approvals  │
│  desktop bridge   native capture and input   │
│                   or mock                    │
│  storage          run.json, journal.jsonl,   │
│                   JPEG frames; preview temp  │
│  voice            VAD/WAV, whisper.cpp, STT  │
│  agent voice   Claude Code, Codex, Cursor    │
│                Gemini CLI, Copilot, Windsurf │
│                Cline, Amp, Qwen, Goose       │
│                OpenCode, Pi, + more          │
└──────────────────────────────────────────────┘
```

## Components

### Electron UI shell (`desktop/`)

- React + TypeScript renderer (`desktop/src/renderer`), main process
  (`desktop/src/main`) and named preload bridges (`desktop/src/preload`).
- Owns windows, the Dive Bar, Console workspace, Dive Overlay, Confirm Pill,
  first-run Onboarding and the tray.
- `contextIsolation: true`, `nodeIntegration: false`; the renderer cannot execute
  tools or call the model directly.
- Focus is handed back to the target window before a task or approval resumes.
- Own UI surfaces are excluded from model screenshots and screen capture by default
  (Settings → Privacy & Logs).

### Go sidecar (`sidecar/`)

- `sidecar/internal/agent` — harness loop, structured events, context budget,
  compaction and loop guards.
- `sidecar/internal/tools` — observation, coordinate actions and terminal tools;
  `tools/policy` and `policy` hold mode evaluation, limits and approval requests.
- Agent voice — one voice, one task, one result: Claude Code, Codex, Gemini CLI,
  Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode and Pi
  are called inside the same harness loop, sharing policy, approvals, context
  budget, journal and replay. See https://icodehq.github.io/icode-dive/agent-voice/.
- `sidecar/internal/model` — streaming OpenAI-compatible Chat Completions and
  Anthropic-compatible Messages clients, plus an offline mock model and connectivity
  checks.
- `sidecar/internal/desktop` — bridge interfaces, thumbnail diffing, geometry and
  native/mock implementations. `cmd/fixture-app` is the evaluation target.
- `sidecar/internal/service` — task lifecycle, preview sessions, approvals, run
  history, voice sessions and shutdown.
- `sidecar/internal/store` — run metadata, JSONL journal and frame storage.
- `sidecar/internal/voice` — AudioWorklet protocol helpers, VAD/WAV encoding, the
  whisper.cpp process manager and an OpenAI-compatible STT client.
- `sidecar/internal/eval` and `cmd/dive-eval` — evaluation harness for fixed tasks.
- `sidecar/internal/rpc` — JSON-RPC 2.0 server/client types over NDJSON stdio.

### Platform layers

The Go harness, tools, policy, model clients, voice session, storage and RPC layer
are platform-neutral and CI-tested on Windows, Linux and macOS. Desktop bridges are
per OS and sit behind `sidecar/internal/desktop` interfaces; Windows, Linux and macOS
are equal targets. Native bridges live in `internal/desktop/windows` (Win32),
`internal/desktop/linux` (X11/XWayland via XTEST) and `internal/desktop/macos`
(CoreGraphics/ApplicationServices). Packaging builds Windows NSIS, Linux AppImage and
macOS DMG (x64 and arm64) artifacts in CI; native Wayland capture and input are the
remaining Linux bridge work.

## How a task runs

1. **Submit** from the Dive Bar by typing or releasing push-to-talk. Electron hands
   focus back to the target window before calling `task.submit`.
2. **Plan** — the model receives the task, recent history and the latest
   active-window frame. It returns text or tool calls through the configured
   streaming protocol.
3. **Gate** — the policy engine allows read-only tools, may require approval for
   side effects, or denies/limits actions. Review approvals are delivered as events;
   the UI raises a Confirm Pill or Bar approval card and returns a single-use
   `confirm.response`.
4. **Act** — the sidecar verifies the active window still matches the observation,
   runs pre-action waits, executes the tool through the desktop bridge and emits
   structured events (`tool_call`, `state`, `frame`, `tool_result`, `plan_updated`,
   `mark`, `approval_request`, `approval_resolved`, `run_end`).
5. **Remember** — only thumbnails and the latest frame stay in model context; older
   rounds compact into summaries that carry earlier summaries and failure evidence
   forward.
6. **Record** — every event is written to the run journal; settings, copy log, JSONL
   export and history replay read from local data.

### Preview sessions

Preview sessions use the same loop with a dry-run task: read-only tools run normally,
side-effecting tools are intercepted as planned steps, approvals are never requested,
no journal or run metadata is written, and temporary frames are cleaned before
`preview.end`.

## Security and trust boundaries

- The renderer runs with `contextIsolation: true` and `nodeIntegration: false`;
  preload exposes named operations only.
- The sidecar owns tools, policy, model calls, storage and approvals; the renderer
  cannot execute tools directly.
- Approval request IDs are single-use and time-bounded; loop guards stop repeated
  no-change or repeated-click patterns.
- Run folders and frame reads stay inside the local data directory; frame paths are
  validated before reading or revealing.
- Content protection excludes app windows from model screenshots and screen capture.
- The sidecar is a local child process speaking NDJSON over stdio, not a network
  service.
- API keys are stored with OS secure storage and never written to settings, RPC or
  logs.

See [SECURITY.md](../SECURITY.md) and
[What leaves your computer](https://icodehq.github.io/icode-dive/what-leaves-your-computer/).

## More

- [Protocol reference](protocol.md)
- [Evaluation protocol](evaluation.md)
- [README](../README.md)
