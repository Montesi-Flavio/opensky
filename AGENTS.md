# iCode Dive (`icodehq/icode-dive`) - Agent & Contributor Guide

iCode Dive is an open-source (Apache-2.0), voice-first computer-use harness built on a Go 1.26+ sidecar and a thin Node.js 24+ Electron shell. It has two first-class voice modes over a shared execution core: the default turn-based agent harness (push-to-talk STT -> planner/tool loop -> TTS) and Realtime mode (Qwen-Omni-Realtime or Gemini Live, a separate continuous-session loop); see [`docs/adr/0001-turn-based-agent-harness.md`](docs/adr/0001-turn-based-agent-harness.md).

## Architecture Boundaries

- **`sidecar/` (Go 1.26+)**: Owns the harness runtime, native desktop bridges, policy checks, approvals, Confirm Pill, Overlay, local task journal/history, model clients, and JSON-RPC surface. Read [`docs/architecture.md`](docs/architecture.md) and [`docs/protocol.md`](docs/protocol.md) before changing the sidecar/RPC boundary.
- **`desktop/` (Node.js 24+, Electron)**: Thin UI shell for the floating Dive Bar, Console workspace, Overlay, and Confirm Pill. Interaction surfaces are excluded from model screenshots by default.
- **`agent-host/` (Node.js 24+, TypeScript)**: Independent local Agent Host service for coding-agent CLI detection, headless session/incarnation lifecycle, structured output parsing, and the profile-scoped authenticated socket protocol. It imports neither Electron nor the Go sidecar; see `docs/agent-host.md`.
- **Session architecture**: Do not add new realtime-only coupling. Tool execution, observation, policy, approvals, verification, journal and capture must stay independent of any model or session loop. The default voice mode is the turn-based agent harness (push-to-talk STT -> agent loop -> planner with tool calls -> TTS) over a shared execution core; Realtime mode is a separate session mode using the same core. New voice/planner work belongs in `internal/agent`, `internal/planner`, `internal/speech` and `internal/execution`, not in the Realtime session loop. Do not reintroduce standalone legacy `whisper.cpp`/text-planning pipelines outside that architecture.

## Trust Boundary & Security Rules

- Any change to capture scope, approval flow, tool schemas, JSON-RPC methods, storage paths, or key handling MUST be called out explicitly in the PR description and accompanied by matching updates in `docs/`.
- Never commit or paste API keys, tokens, private repository content, or personal screenshots.
- Keep pull requests narrowly scoped (one concern per PR) and branch from `master`.

## Verification Gates (from `CONTRIBUTING.md` & `.github/workflows/ci.yml`)

### Go Sidecar (`sidecar/`)
```bash
cd sidecar
gofmt -l .
go vet ./...
go test -race ./...
go build ./cmd/...
```

### Desktop Shell (`desktop/`)
```bash
cd desktop
npm ci
npm run typecheck
npm run build
```
