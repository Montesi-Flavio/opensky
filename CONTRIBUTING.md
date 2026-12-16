# Contributing to iCode Dive

iCode Dive is an open-source computer-use harness (Apache-2.0). Issues, protocol
feedback, platform reports, docs fixes and pull requests are welcome. If you are
reporting a security issue, use [SECURITY.md](SECURITY.md) instead of a public issue.

## Before you start

- Read [README.md](README.md) for the architecture, features and current limits.
- Read [docs/architecture.md](docs/architecture.md) and [docs/protocol.md](docs/protocol.md)
  before changing the sidecar/RPC boundary.
- For larger changes, open an issue first and describe the problem, the affected
  component and the verification you plan to run.
- By contributing you agree that your contribution is licensed under Apache-2.0.

## Development setup

Requirements:

- Go 1.26+
- Node.js 24+ (`.nvmrc` pins 24)
- Git

Sidecar:

```bash
cd sidecar
gofmt -l .
go vet ./...
go test -race ./...
go build ./cmd/...
```

Desktop shell:

```bash
cd desktop
npm ci
npm run typecheck
npm run build
npm start
```

Windows installer packaging (Windows or WSL2):

```bash
node sidecar/scripts/fetch-whisper.mjs --platform win32-x64 --model base
cd desktop
npm run package -- --platform win --arch x64
```

The full CI definition is in `.github/workflows/ci.yml`; it runs Go tests with the
race detector, cross-platform builds, desktop typecheck/build and a packaged smoke
run.

## What to verify in a pull request

- Keep changes scoped; one concern per PR where possible.
- Add or update tests for sidecar, policy, protocol, store, voice or eval changes.
- Run the gates in the PR template before requesting review.
- For UI changes, include before/after screenshots or a short recording.
- Never paste API keys, tokens, private repository content or personal screenshots.
- If you change a trust boundary (capture scope, approval flow, tool schema, RPC
  method, storage path, key handling), call it out explicitly in the PR description
  and update the relevant doc.

## Areas that need help

- Native Linux and macOS desktop bridges and packaging (the harness, policy, model
  clients, voice and RPC layers are platform-neutral and CI-tested on all three).
- Additional model adapters and local-model recipes.
- Evaluation tasks, fixture coverage and reproducible benchmark runs.
- Documentation, screenshots and translations.

## Commit and branch conventions

- Branch from `master`; do not push directly to `master` unless you are the
  maintainer merging a reviewed change.
- Use clear commit messages in the imperative mood, for example
  `fix(policy): reject stale approval ids` or `docs: describe the RPC surface`.
- Reference the issue or discussion when one exists.

## Community

- GitHub Issues: bug reports, feature requests, setup questions and platform reports.
- Be specific and respectful; assume good faith and keep discussions on the technical
  problem.
