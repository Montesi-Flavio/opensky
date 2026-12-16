# iCode Dive sidecar protocol

The Go sidecar is the runtime boundary. Clients — the Electron shell, a test harness
or another agent — talk to it with **JSON-RPC 2.0 over NDJSON stdio**. Every frame is
one JSON object followed by a newline on the sidecar's stdin/stdout. The sidecar does
not open a network port.

The wire types live in `sidecar/internal/rpc/protocol.go` and `server.go`.

## Envelope

Request:

```json
{"jsonrpc":"2.0","id":1,"method":"task.submit","params":{"text":"Type Alice in the Name field"}}
```

Response:

```json
{"jsonrpc":"2.0","id":1,"result":{"taskId":"task_1"}}
```

Error:

```json
{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"invalid params","data":{}}}
```

Notification (no `id`, server → client):

```json
{"jsonrpc":"2.0","method":"event","params":{"taskId":"task_1","event":{"type":"tool_call"}}}
```

Standard JSON-RPC error codes are used (`-32700` parse error, `-32600` invalid
request, `-32601` method not found, `-32602` invalid params, `-32603` internal error)
plus application errors:

| Code | Meaning |
|---:|---|
| `-32001` | task busy |
| `-32002` | task not found |
| `-32003` | approval not found |
| `-32004` | voice session busy |
| `-32005` | voice session not found |
| `-32006` | run not found |
| `-32007` | preview not found |

## Methods

| Method | Purpose |
|---|---|
| `ping` | Liveness check for the sidecar process. |
| `config.get` | Read non-secret configuration/settings from the sidecar. |
| `window.active` | Query the current active-window observation/bounds used by the desktop bridge. |
| `window.focus` | Return focus to the target window before an action or approval resumes. |
| `model.check` | Check the configured model endpoint: availability, vision capability and latency without exposing credentials. Asynchronous. |
| `task.submit` | Submit a task (text, policy/mode, model settings) to the harness loop. One active task at a time. |
| `confirm.response` | Answer an approval request by single-use request ID (`allow`/`deny`). |
| `stop` | Stop the current task and cancel pending work. |
| `preview.start` | Start an isolated dry-run preview session: read-only tools run, side-effect tools become planned steps, no journal is written. |
| `preview.cancel` | Cancel a running preview session. |
| `runs.list` | List saved runs from the local data directory. |
| `runs.get` | Read one run's metadata, steps, journal and frame references. |
| `runs.clear` | Clear saved run history. |
| `voice.start` | Start a push-to-talk voice session (STT provider, language, model settings). |
| `voice.pcm` | Stream 16 kHz mono PCM16 audio chunks into the active voice session. |
| `voice.stop` | End recording and finalize transcription/submission according to settings. |
| `voice.cancel` | Cancel the active voice session and discard audio. |

## Server notifications

| Notification | Purpose |
|---|---|
| `event` | Structured harness events for a task: `tool_call`, `state`, `frame`, `tool_result`, `plan_updated`, `mark`, `approval_request`, `approval_resolved`, `run_end`, and related events. |
| `preview.event` | Events for an isolated preview session. |
| `preview.end` | Preview finished; includes the preview result object. |
| `ptt.event` | Global push-to-talk hook state from the sidecar/host. |
| `voice.event` | Voice session state and transcript/partial transcript events. |

## Approvals

A side-effect action in `review` mode raises an `approval_request` event carrying a
request ID and a readable action summary. The client answers with `confirm.response`
once; the sidecar enforces single-use IDs and a timeout. In `dry-run` mode preview
sessions never raise approvals. In `auto` mode policy limits and loop guards still
apply.

## What is deliberately not in the protocol

- No network listener, HTTP server or remote auth surface. The sidecar is a child
  process over stdio.
- No raw model provider credentials in RPC responses. API keys stay in OS secure
  storage / the process environment handed to the sidecar at launch.
- No arbitrary shell tool in the MVP tool set. Tools are observation, coordinate
  input, app/URL launch, wait/mark, coding-agent calls, and done/fail.

## Agent voice

Agent voice runs inside the same task loop: a call to Claude Code, Codex, Gemini CLI,
Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi is a
tool step recorded in the same run journal, gated by the same policy
and approval flow, and replayed in the same renderer-only history. See
[Agent voice](https://icodehq.github.io/icode-dive/agent-voice/).

## Related

- [Architecture](architecture.md)
- [Agent voice](https://icodehq.github.io/icode-dive/agent-voice/)
- [README · Model configuration](../README.md#model-configuration)
- [README · Voice configuration](../README.md#voice-configuration)
- [SECURITY.md](../SECURITY.md)
