# Agent Host (independent Node/TypeScript service)

The Agent Host is a standalone local service under `agent-host/`. It does not
import Electron or the Go sidecar; it owns coding-agent CLI detection,
process/session truth and structured event parsing, and exposes a versioned
local NDJSON protocol over a profile-scoped socket. The Go sidecar is its only
client and wraps it for voice-driven Harness dispatch.

## Process model

- Executable bundle: `agent-host/dist/index.js` (CommonJS, Node 24).
- Required environment: `ICODE_DIVE_AGENT_HOST_DIR`.
- Optional endpoint override: `ICODE_DIVE_AGENT_HOST_SOCKET`.
- Default POSIX endpoint: `$XDG_RUNTIME_DIR/icode-dive/<profile-hash>/agent-host.sock`
  with a short per-profile fallback under the system temp directory.
- Default Windows endpoint: `\\.\pipe\icode-dive-agent-host-<profile-hash>`.
- Files in the host directory: `token` (`0600`), `meta.json`, `host.log`.
- Startup refuses a non-socket path, a live listener, or a socket whose
  recorded owner is still alive. Stale socket cleanup only removes a socket
  that actively refuses connections and whose recorded PID is dead.
- Permissions are verified, not assumed: the host directory must be `0700` on
  POSIX and the token `0600`; the socket is tightened to `0600` after listen.

The sidecar supervisor launches the host lazily on the first coding-harness
request. Development uses the system `node` runtime; the packaged desktop
supplies its embedded Node runtime path (`ELECTRON_RUN_AS_NODE=1`); the host
itself remains free of Electron imports and is also usable with a bundled Node
or Node SEA runtime. The desktop sets `ICODE_DIVE_AGENT_HOST_ENTRY`,
`ICODE_DIVE_AGENT_HOST_NODE`, and `ICODE_DIVE_AGENT_HOST_NODE_ELECTRON`; the
sidecar sets `ICODE_DIVE_AGENT_HOST_DIR` under its data directory and reads the
socket from `meta.json`.

## Protocol v2

Frames are newline-delimited JSON with a 4 MiB per-frame limit. Every
connection begins with `hello` (`protocolVersion`, 32-byte hex `token`,
`clientId`); token comparison is constant-time, version mismatch returns a
structured `UNSUPPORTED_VERSION`, and unauthenticated requests are rejected.

Harness IDs are runtime catalog strings (`harness` on every request) rather
than a protocol enum. `listHarnesses` returns each adapter's tier and
capabilities: `promptInput`, `streaming`, `toolEvents`, `resume`,
`permissionModes`, and `cancel`. `detectHarnesses` probes availability/version;
sidecar caches detection and treats `unavailable`, `needs_auth`,
`version_unsupported`, and `detection_failed` distinctly.

Requests:

| Method | Purpose |
|---|---|
| `createOrAttach` | Idempotently create a harness process or attach to an existing durable session. Params: `sessionId`, `harness`, absolute `cwd`, `prompt` (required unless `attachOnly`), optional `resumeSessionId`, `permissionMode`, `env`, `attachOnly`. Returns session info, `created`, and a bounded event snapshot. A prompt on a live session returns `SESSION_LIVE`; it is never silently dropped. |
| `kill` | Cancel a live incarnation. Requires both `sessionId` and `incarnationId`; stale incarnations are rejected with `STALE_INCARNATION`. Terminates the process tree. |
| `listSessions` | List retained sessions, live count, and connected clients. |
| `sessionSnapshot` | Read current session info and its bounded replay snapshot. |
| `listHarnesses` | List catalog entries with tier and capabilities. |
| `detectHarnesses` | Probe one or all harness executables for availability and version. |
| `shutdownIfIdle` | Shut down only when no live sessions or other clients remain. |
| `shutdown` | Request clean host shutdown and remove socket/token/meta files. |
| `ping` | Host identity liveness check. |

Events broadcast to authenticated clients:

- `spawned`: `sessionId`, `incarnationId`, `pid`
- `agent-event`: ordered `seq` + typed payload (`native_session`,
  `text_delta`, `text_final`, `tool`, `error`)
- `exit`: `exitCode`, signal, `requested`, final status
- `lagged`: emitted when a slow client's droppable event queue is trimmed; the
  client must request a snapshot. Control events and responses are never dropped.

Session IDs are durable identities; incarnation IDs name one real process
lifetime. A live session attaches by session ID without spawning a second
process. A later `createOrAttach` on an exited session starts a new incarnation
and rotates the incarnation ID; events and controls from older incarnations
are rejected.

Permission modes are `read_only`, `workspace_write`, and `unattended`. Each
adapter maps only the modes it supports; unsupported modes fail with
`UNSUPPORTED_PERMISSION_MODE` and never widen permissions. `unattended` is
selected only by sidecar policy, never by the voice model. Mid-run steering and
graceful interrupts are not part of v2; sidecar stops a live turn through
`kill`.

## Harness adapters

Adapters live under `agent-host/src/adapters/` and share one contract:
catalog metadata, capability flags, argv construction, and a line parser that
normalizes provider output into `native_session` / `text_delta` / `text_final`
/ `tool` / `error`. Prompts go over stdin unless the adapter declares
`promptInput: "argv"`; argv is fixed by the adapter and never goes through a
shell. Native session IDs are emitted to the client and can be passed back as
`resumeSessionId`.

Current catalog:

| ID | Label | Tier | Prompt | Resume | Permission modes | Notes |
|---|---|---|---|---|---|---|
| `claude` | Claude Code | structured | stdin | explicit (`--resume`) | read_only, workspace_write, unattended | `--permission-mode plan/acceptEdits`; unattended uses `--dangerously-skip-permissions` |
| `codex` | Codex | structured | stdin | explicit (`exec resume`) | read_only, workspace_write, unattended | sandbox read-only / workspace-write; unattended adds `--approve-for-me` |
| `opencode` | OpenCode | structured | argv (positional) | explicit (`--session`) | workspace_write, unattended | `run --format json --agent build`; unattended adds `--auto`; positional message required by the real CLI |
| `gemini` | Gemini CLI | structured | argv (`-p`) | explicit (`--resume`) | read_only, workspace_write, unattended | `--output-format stream-json`; `--approval-mode plan/auto_edit/yolo` |
| `qwen` | Qwen Code | structured | stdin | explicit (`--resume`) | read_only, workspace_write, unattended | `--output-format stream-json --include-partial-messages`; `--approval-mode plan/auto-edit/yolo` |
| `cursor` | Cursor | structured | argv (positional) | explicit (`--resume`) | read_only, workspace_write | `cursor-agent --print --output-format stream-json --trust --mode plan/agent`; no unattended mapping |

Gemini, Cursor and OpenCode take the prompt in argv because their documented
headless entry points do; the capability is exposed so the sidecar/UI can avoid
treating it as a private stdin session. Cursor's CLI has known trust/resume/hang quirks
and should be verified against the installed version before promotion beyond
the adapter tests. Other listed products (Copilot CLI, Amp, Goose, Pi,
Windsurf, Cline) need separate adapters and real-version verification; the
host does not scrape TUIs or drive IDE GUIs.

Cancellation kills the process tree (Unix process group; Windows `taskkill /T`
and `.cmd` shim handling). Stdout/stderr, event replay and client queues are
bounded.

Harness availability is detected by PATH/PATHEXT resolution plus a 5-second
bounded version probe. Login-shell PATH resolution for GUI-launched sidecar
processes is still a follow-up; the desktop can supply an environment or
executable override.

## Sidecar integration

- `sidecar/internal/agenthost` is the Go NDJSON client and lazy supervisor:
  spawn/reconnect, profile-scoped directory/token, handshake/version checks,
  event subscription, and request forwarding.
- `sidecar/internal/harnessdispatch` owns the voice-facing control plane:
  workspace registry (short names only), one active binding
  (`workspace + harness + sessionId`), one pending target choice, durable
  session/native-session mapping, and host events. State is stored at
  `<dataDir>/harness-state.json` (`0600`); workspace paths never cross into the
  model or desktop choice payloads.
- Realtime tools: `dispatch_harness_task`, `resolve_harness_choice`,
  `get_harness_task_status`, `stop_harness_task`. The model receives only
  opaque IDs and short names. A first dispatch or ambiguous/switch request
  returns `needs_choice`; the model speaks the short question and waits for an
  explicit `resolve_harness_choice`. An already-bound follow-up starts directly
  on the same durable session. Folder selection paths are accepted only from
  the trusted desktop RPC `harness.choice.resolve`, never from a model tool.
- Events `harness_choice` and `harness_status` are emitted on `live.event` so
  the Orb can show the same short-name options and active binding as the speech
  model. Voice and desktop clicks resolve the same single-use pending ID.
- One live Harness task is allowed at a time; there is no task queue, worktree,
  or fleet UI. Headless adapters use the Harness's own permission system; Dive
  target confirmation is separate from per-action approval, and per-action
  approval bridges (hooks/plugins/PTY) remain future work.

## Scope boundary

The host owns process/session truth only. It does not make policy, workspace
selection, approval, review, Git worktree, merge/push, or voice decisions, and
it does not store the durable workspace/session registry. Those remain in the
Go control plane.

## Verification

```bash
cd agent-host
npm ci
npm run typecheck
npm run build
npm test
```
