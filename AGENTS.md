# iCode Dive (`icodehq/icode-dive`) - Agent & Contributor Guide

iCode Dive is an open-source (Apache-2.0), voice-first, realtime computer-use harness built on a Go 1.26+ sidecar and a thin Node.js 24+ Electron shell.

## Architecture Boundaries

- **`sidecar/` (Go 1.26+)**: Owns the harness runtime, native desktop bridges, policy checks, approvals, Confirm Pill, Overlay, local task journal/history, realtime model clients, and JSON-RPC surface. Read [`docs/architecture.md`](docs/architecture.md) and [`docs/protocol.md`](docs/protocol.md) before changing the sidecar/RPC boundary.
- **`desktop/` (Node.js 24+, Electron)**: Thin UI shell for the floating Dive Bar, Console workspace, Overlay, and Confirm Pill. Interaction surfaces are excluded from model screenshots by default.
- **`agent-host/` (Node.js 24+, TypeScript)**: Independent local Agent Host service for coding-agent CLI detection, headless session/incarnation lifecycle, structured output parsing, and the profile-scoped authenticated socket protocol. It imports neither Electron nor the Go sidecar; see `docs/agent-host.md`.
- **Realtime-only loop**: Microphone audio, spoken replies, optional active-window frames, and policy-gated tool calls run through a single realtime model (Qwen-Omni-Realtime or Gemini Live). Legacy `whisper.cpp` and text-planning model paths have been removed; do not reintroduce them into runtime code.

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
