# iCode Dive - Claude Code Guide

@AGENTS.md

## Pull Request Checklist

Before finishing a task or opening a PR against `master`, ensure the relevant verification gates from `.github/PULL_REQUEST_TEMPLATE.md` pass:

- `cd sidecar && gofmt -l . && go vet ./... && go test -race ./...`
- `cd desktop && npm run typecheck && npm run build`
- Call out any trust-boundary impact (capture scope, approval flow, tool schema, RPC method, storage path, key handling) explicitly.
