# OpenSky — Design Draft

> **DRAFT — proposals, not commitments.** Interfaces, architecture, platforms
> and scope may change or be dropped. Nothing in this document is implemented
> yet.

## 1. Problem and positioning

Computer-use agents aim to turn natural-language goals into completed tasks on
a computer: see the screen, plan steps, operate the GUI and verify the result.

OpenSky's intended position is:

- **Local-first** — local models should be a usable default path.
- **Cross-platform** — Linux (Wayland/X11), Windows and macOS.
- **Safe by default** — least privilege, approval gates, dry-run, audit log.
- **Agent-native** — CLI and MCP as primary interfaces, not only a desktop app.
- **Reproducible** — benchmarks and task scripts published alongside results.

These are hypotheses to validate during prototyping, not settled facts.

## 2. Proposed architecture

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

Key design questions still to validate:

- True streaming perception vs. change-gated screenshots.
- Accessibility-tree-first vs. vision-first target resolution.
- Single-process core vs. UI + local daemon split.
- How much state/history to keep locally.

## 3. Proposed delegation modes

| Mode | Proposed behaviour | Posts input? |
|---|---|---|
| **Dry-run** | Plans every step and shows where it would act | Never |
| **Review** | Shows the next action and waits for approval before desktop input | Only after approval |
| **Auto** | Runs inside allowlisted apps; sends, deletes and purchases still require confirmation | Allowlisted actions only |

Whether Review or Dry-run is the default, and whether Auto ships in v0.1, is
still undecided.

## 4. Example target workflow

> "Take the screenshots in Downloads, rename them by date and move them into
> `~/Pictures/Projects`."

1. Capture only the active Finder window.
2. Planner proposes file operations; the safety gate checks each one.
3. In Review mode, the user approves before input is posted.
4. Executor performs the action and verifies the result from a fresh
   observation.
5. Local audit log records actions, decisions and timings.

This workflow is illustrative only; it is not implemented.

## 5. Platform plan (proposed)

| Platform | Candidate capture | Candidate input | Status |
|---|---|---|---|
| Linux (Wayland / X11) | PipeWire / XDG portal / X11 | ydotool / XTest | Proposed |
| Windows | DXGI / Win32 | SendInput | Proposed |
| macOS | ScreenCaptureKit | Accessibility / CGEvent | Proposed |

Platform priority, backends and permission flows are open questions.

## 6. Safety and privacy draft

Candidate rules:

- Capture the active window by default; full-screen capture is opt-in.
- Allowlisting and excluding apps; mask sensitive regions before data leaves
  the machine.
- Confirmation before sends, deletes, purchases and permission changes.
- Dry-run never posts input.
- Global stop mechanism (`Esc` twice or a CLI command).
- Keys in OS keychain or environment variables, never in logs.
- No telemetry by default; only the configured model provider receives data.
- Local JSONL audit log with replay.

A threat model and data-flow document have not been written yet.

## 7. Draft CLI and MCP surface

These names and flags are placeholders:

```bash
sky doctor
sky run --mode dry-run "group the files in Downloads by type"
sky run --mode review "..."
sky status
sky stop
sky replay runs/latest.jsonl
sky mcp
```

Draft MCP integrations:

```bash
claude mcp add opensky -- sky mcp
```

```toml
# ~/.codex/config.toml (draft)
[mcp_servers.opensky]
command = "sky"
args = ["mcp"]
```

MCP tool names, scope and authentication are not decided.

## 8. Candidate model providers

| Provider | Mode | Notes |
|---|---|---|
| Ollama / vLLM / LM Studio | local | Candidate default path |
| OpenAI Realtime / Responses | cloud | Opt-in |
| Gemini Live / Computer Use | cloud | Opt-in |
| Anthropic | cloud | Opt-in |
| OpenRouter / OpenAI-compatible | cloud/local | Bring your own key |

Support, ordering and priority may change after prototyping.

## 9. Research notes: adjacent projects

Snapshot from public READMEs in December 2026. This is research material, not
a public comparison claim. Some entries are unverified and may change.

| | OpenAI Skydive | opensky | freefall | OpenSkydive | OpenSky (goal) |
|---|---|---|---|---|---|
| Open source | ❌ | ✅ MIT | ✅ MIT | ✅ MIT | ? |
| Platforms | macOS | macOS / Windows / Linux (Electron) | macOS | macOS | Linux / Windows / macOS |
| Local models | ❌ | ✅ optional | ✅ optional | ✅ local-first | ✅ intended |
| Per-app allowlist / capture masking | ❌ | — | ✅ target-app mode | ⚠️ sensitive-app blocklist | intended |
| MCP / CLI for agents | ❌ | ❌ | ✅ MCP | ❌ | intended |
| Dry-run + local audit log | ❌ | — | ✅ | — | intended |

Other observed patterns:

- OpenAI Skydive: streaming video + audio, GPT-6.1 Terra, macOS only, quota
  shared with ChatGPT/Codex.
- opendyv: Rust cross-platform client, but depends on a reverse-engineered
  Skydive protocol and ChatGPT OAuth session — not a model to copy.
- Thin wrappers (skydive-cli, skydive-skill, skydive-usage) automate the
  official app or query internal endpoints; fragile and ToS-sensitive.

## 10. Benchmark plan

Once a prototype exists, publish:

- Task scripts and fixtures.
- Machine, OS, model and provider configuration.
- Success rate, median time, human takeovers and failure cases.
- Raw JSONL results.

No numbers are currently available.

## 11. Open questions

- **Stack:** Python core + native helpers, Rust core, TypeScript/Tauri, or Go?
- **First platform:** Linux, Windows, macOS, or a shared core?
- **Product form:** CLI + daemon first, or a lightweight desktop UI?
- **Capture/input backends:** which APIs per platform?
- **Approval model:** default mode, confirmation rules, allowlist design.
- **CLI name and MCP tool surface:** `sky` is a placeholder.
- **Distribution:** installers, package managers, signing.
- **License:** Apache-2.0 is the current intention, not finalized.
- **Telemetry and retention:** confirm the exact policy and document it.
- **Benchmark methodology:** what counts as task success and takeover?

## 12. Decision process

When a decision is made or an earlier proposal is overturned, record it as an
ADR under `docs/adr/` (for example `0001-language-and-runtime.md`). The README
should only describe what is currently true; proposals stay in this draft.
