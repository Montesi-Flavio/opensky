<p align="center">
  <img src="assets/logo/opensky-banner.png" alt="OpenSky — the open-source, local-first computer-use runtime" width="100%">
</p>

# OpenSky

**OpenAI Skydive is closed, macOS-only, cloud-only and tied to a ChatGPT plan.
OpenSky is the open-source alternative: local-first, cross-platform and safe by default.**

OpenSky started right after OpenAI Skydive's launch. We are building a
computer-use runtime that turns a spoken or typed goal into completed desktop
actions — on Linux, Windows and macOS, with local models, explicit permissions
and an agent-native CLI/MCP interface.

**Status:** early development — design draft and first prototype in progress.
There is no installable release yet.

## Why OpenSky?

Skydive proved one thing: people want to tell the computer what to do and watch
it get done. OpenSky is an open-source attempt to make that idea practical.
Our design targets:

- **Local-first** — local models (Ollama / vLLM / LM Studio) are a primary path,
  not an afterthought; cloud providers are opt-in.
- **Cross-platform** — Linux (Wayland/X11), Windows and macOS, without Electron.
- **Safe by default** — active-window capture, per-app permissions, dry-run,
  confirmation for sends/deletes/payments, local audit log and a global stop.
- **Agent-native** — CLI and MCP, so other agents can use the same runtime and
  safety model.
- **Measured, not hyped** — we will publish the test setup and raw results
  behind every performance or success-rate claim.

## What works today

Nothing yet. This repository currently contains the design draft.

The first prototype will target:

- [ ] active-window capture and input on Linux and Windows
- [ ] a plan → validate → execute → verify loop
- [ ] dry-run and a confirmation gate for sensitive actions
- [ ] one local model provider (Ollama)
- [ ] local audit log and `Esc` kill switch
- [ ] CLI: `sky doctor`, `sky run --dry-run`, `sky stop`

macOS, MCP and benchmark results follow once the prototype is reliable.

## How it will work

```text
Screen + voice/text
        │
        ▼
Perception  ── active window → accessibility tree / OCR / vision model
        │
        ▼
Planner  ◄──►  Fast decider
        │  one validated command per line
        ▼
Safety gate  ── policy → risk score → human confirmation
        │
        ▼
Executor  ── accessibility API / native input events
        │
        ▼
Fresh observation → verify → next step
```

## Non-goals

- Replacing APIs. If reliable API access exists, it is faster, cheaper and safer.
- Bypassing quotas, reverse-engineering closed services or reusing private OAuth
  tokens.
- Unattended execution of high-risk or irreversible actions.
- Being a general-purpose "AI employee" before reliability and safety are proven.

## Get involved

- Watch or star the repository to follow progress.
- Open an issue with a use case, an app you want supported, or a safety concern.
- Contributions and design feedback are welcome as the first prototype lands.

## License

Intended license: Apache-2.0. A `LICENSE` file will be added before any code is
published.
