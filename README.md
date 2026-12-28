<p align="center">
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <img src="assets/branding/orb-banner.png" alt="iCode Dive — Say it. Dive does it. Voice-first computer-use harness and the Orb for coding agents." width="100%" />
</p>

<h1 align="center">Say it. Dive does it.</h1>

<p align="center">
  <strong>Voice control for your desktop and your coding agents — with approvals, an audit journal, and replay.</strong><br/>
  iCode Dive is an open-source alternative to OpenAI Skydive: a voice-first computer-use harness that transcribes your voice, asks a turn-based planning model what to do, checks every action against your policy, speaks the result, and hands confirmed prompts plus visuals to Claude Code, Codex, Gemini CLI, Cursor, and other coding agents.
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/releases/latest/download/iCode-Dive-win-x64-setup.exe"><img alt="Download for Windows" src="https://img.shields.io/badge/Download-Windows%20x64-0078D4?style=for-the-badge&logo=windows&logoColor=white"></a>
  <a href="https://github.com/icodehq/icode-dive/releases/latest/download/iCode-Dive-mac-arm64.dmg"><img alt="Download for macOS" src="https://img.shields.io/badge/Download-macOS%20arm64-111111?style=for-the-badge&logo=apple&logoColor=white"></a>
  <a href="https://github.com/icodehq/icode-dive/releases/latest/download/iCode-Dive-linux-x64.AppImage"><img alt="Download for Linux" src="https://img.shields.io/badge/Download-Linux%20x64-FCC624?style=for-the-badge&logo=linux&logoColor=black"></a>
  <a href="#quick-start"><img alt="Quick start" src="https://img.shields.io/badge/Quick%20start-3%20minutes-08C?style=for-the-badge"></a>
</p>

<p align="center">
  <sub>Direct downloads: Windows x64 (NSIS), macOS arm64 (DMG; <a href="https://github.com/icodehq/icode-dive/releases/latest/download/iCode-Dive-mac-x64.dmg">Intel x64</a>), Linux x64 (AppImage). Unsigned builds warn on first launch — see <a href="#install">Install</a>; if a direct link fails, use <a href="https://github.com/icodehq/icode-dive/releases/latest">GitHub Releases</a>.</sub>
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/icodehq/icode-dive?style=flat&color=08C"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-08C?style=flat"></a>
  <img alt="Platforms: Windows, macOS, Linux" src="https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux-08C?style=flat">
  <img alt="Telemetry: none" src="https://img.shields.io/badge/telemetry-none-08C?style=flat">
  <img alt="Version: v0.5.19" src="https://img.shields.io/badge/version-v0.5.19-08C?style=flat">
</p>

## Also from iCode: iCode Workbench

<p align="center">
  <a href="https://github.com/icodehq/icode-workbench">
    <img src="assets/branding/icode-workbench.svg" alt="" width="28" valign="middle" />
    <strong>iCode Workbench</strong> — Run a fleet of agents. Keep the judgment.
  </a><br/>
  <sub>The open-source, cross-platform agent development environment for Claude Code, Codex, OpenCode and Pi.<br/>
  Real terminals, Git worktrees, in-place review, local/WSL/remote hosts and a preview mobile companion.</sub><br/>
  <a href="https://github.com/icodehq/icode-workbench/releases/latest"><strong>Download Workbench</strong></a> &nbsp;·&nbsp;
  <a href="https://github.com/icodehq/icode-workbench#quick-start">Quick start</a> &nbsp;·&nbsp;
  <a href="https://github.com/icodehq/icode-workbench">GitHub</a>
</p>

Dive is the voice-first front door: speak to your screen, get a grounded prompt with
captured visuals, approve by voice, and hand off to your coding agent. Workbench is
the control room where that fleet runs and where you keep the final review.

## Quick start

1. **Download and install** the latest build for [Windows, macOS or Linux](https://github.com/icodehq/icode-dive/releases/latest). Unsigned builds show a first-launch warning; allow Screen Recording and Accessibility permissions when asked.
2. **Connect a provider.** On first launch, Onboarding asks you to choose one of the two voice modes and connect its model. **Agent mode** (default) uses a single provider preset that covers the turn-based planner, speech-to-text and text-to-speech: **MiniMax** (default: `MiniMax-M4` planner, `asr-1.0` STT, MiniMax TTS; China base `https://api.minimaxi.com/v1`, global `https://api.minimax.io/v1`), **DeepSeek** (experimental: `deepseek-flash` planner, DeepSeek ASR/TTS, base `https://api.deepseek.com`), **Qwen** (experimental quality-first: `qwen3.8-max` planner, `qwen-audio-3.1-asr-flash` STT, `qwen-audio-3.1-tts-plus` TTS; one Alibaba Cloud Bailian API key + Workspace ID + region), or **Claude** (experimental adapter-only planner, not live-verified; Claude has no STT/TTS, so pair it with MiniMax, Qwen Audio or DeepSeek voice). Each preset has its own API key; Claude requires an Anthropic key plus the selected voice provider's credentials. **Realtime mode** uses Qwen-Omni-Realtime or Gemini Live in one continuous session. Keys are stored in OS secure storage and passed only to the local sidecar. You can switch modes or presets later in Settings → Model. See [Model policy](#model-policy) for what we support and why.
3. **Say what you want.** Press `Ctrl+Shift+Space` (`⌘+Shift+Space` on macOS), speak, and approve or deny by voice or on the target-anchored Confirm Pill. Open the Console to inspect readable steps, raw events, JSONL and renderer-only replay.

Using Claude Code, Codex or another agent? Point it at [`skills/icode-dive/SKILL.md`](skills/icode-dive/SKILL.md) for setup instructions.

Then try the Orb for coding agents: keep the error window active, say “fix this error,” review the grounded prompt and captured visuals, confirm by voice, and hand it to Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi in a structured headless session.

<h2 id="demo">Watch the real-run demo</h2>

<p align="center">
  <a href="docs/assets/demo/icode-dive-orb-real-demo.mp4">
    <img src="docs/assets/demo/orb-agent-preview.gif" alt="Real iCode Dive run: Qwen-Omni-Realtime prepares a handoff card, Claude Code fixes the HUD, and the preview updates" width="960" />
  </a>
</p>
<p align="center">
  <sub>Real Qwen-Omni-Realtime → Handoff Card → Claude Code run on an illustrative Studio project (live text input; narration added in post).<br/>
  <a href="docs/assets/demo/icode-dive-orb-real-demo.mp4">Watch the 37-second narrated video (MP4)</a> &nbsp;·&nbsp; <a href="https://icodehq.github.io/icode-dive/preview/dive-orb.html">Try the browser preview</a>.</sub>
</p>

<a id="model-policy"></a>
## Model policy: only top-tier computer-use models are viable planners

**Computer use is still model-limited.** The strongest computer-use models today are **turn-based, not realtime voice models** — and even they need a harness to be reliable:

- **OSWorld 2.1** (Dec 2026; turn-based, partial credit, mostly vendor-reported): Claude Opus 5.5 81.8%, Claude Fable 5.1 80.7%, Claude Sonnet 5.5 80.1%, MiniMax M4 80.0%, Kimi K3.1 Pro 79.6%. These are not realtime scores and not strict pass rates.
- **DuplexCUA-Bench** (Dec 2026; full-duplex voice computer use): API realtime systems complete only **47–52% of English Web tasks** and **11–23% of macOS tasks** on their own; Skydive's native streaming interface reaches **78.4%**.
- **Our own 16-task evaluation** shows the same pattern: realtime models are strong eyes, ears and voices for explicit short commands, but they are not independent planners.

That gap between API models and Skydive's native interface is why Dive treats the harness as part of the product, not a wrapper around a model.

### What Dive supports today

| Role | Support | Why |
|---|---|---|
| Agent mode · MiniMax preset (default) | **MiniMax M4** planner + **MiniMax ASR 1.0** STT + **MiniMax TTS**, push-to-talk | Turn-based plan/act/observe loop with spoken input and spoken replies |
| Agent mode · DeepSeek preset (experimental) | **DeepSeek Flash** planner + **DeepSeek ASR/TTS**, push-to-talk | Experimental Agent-mode preset selectable in Settings → Model; verified live end-to-end against real DeepSeek APIs in a mock-desktop test, pending our task-suite benchmark. Uses a separate DeepSeek key and keeps the same execution core and policy; DeepSeek server-side tools are not enabled |
| Agent mode · Qwen preset (experimental) | **Qwen3.8-Max** planner + **Qwen Audio 3.1 ASR/TTS**, push-to-talk | Experimental quality-first Agent-mode preset selectable in Settings → Model; verified live end-to-end against real Qwen APIs in a mock-desktop test, pending our task-suite benchmark. Uses one Bailian key + Workspace ID + region, keeps the same execution core and policy, and leaves provider-side search/tools disabled |
| Agent mode · Claude preset (experimental, adapter only) | **Claude Opus** planner + selected **MiniMax / Qwen Audio / DeepSeek** STT/TTS; push-to-talk | Adapter implemented against the Anthropic Messages API with mock HTTP tests, **not live-verified** until an Anthropic key is available. Claude has no STT/TTS; Opus 5.6 requires 30-day Anthropic data retention (use `claude-opus-5-5` for ZDR); provider-side tools stay disabled. |
| Realtime mode · Qwen-Omni-Realtime / Gemini Live | **Qwen3.8-Omni-Flash-Realtime** (verified live), **Gemini 4 Live** (adapter included) | Continuous-session voice mode: low-latency audio, interruption, optional screen frames and tool calls in one realtime session |
| Planning candidates | Kimi K3.1 Pro; Claude live verification | Top turn-based models; the Claude adapter is implemented but not live-verified; Kimi is not integrated because its official API does not provide STT/TTS |
| Harness | Go sidecar | Active-window capture, accessibility targeting, verification, approvals, local journal |

**We do not claim "any model works."** Weak or small models fail on real desktop tasks. We list a planner model as supported only after it passes our own task suite or equivalent validation. Rankings are dated, platform-dependent, mostly vendor-reported and not product benchmarks — see [Evaluation](https://icodehq.github.io/icode-dive/evaluating-realtime-models/) for methodology and caveats.

**Current release status:** both voice modes are implemented and share the same execution core. **Agent mode** (default) runs the turn-based agent voice path (MiniMax planner/STT/TTS, push-to-talk, voice approval, Confirm Pill) and is verified end-to-end against real MiniMax APIs. **Realtime mode** runs a separate continuous-session loop and is verified live with Qwen-Omni-Realtime (Gemini Live is covered by adapter tests). Settings → Model → Voice mode switches between Agent and Realtime. A DeepSeek full-stack Agent preset (planner + ASR + TTS) and a quality-first Qwen full-stack preset (`qwen3.8-max` planner + `qwen-audio-3.1-asr-flash` STT + `qwen-audio-3.1-tts-plus` TTS) are implemented and have been verified live end-to-end against real provider APIs in mock-desktop tests; both remain experimental until benchmarked on our task suite, and MiniMax remains the default Agent preset. A Claude planner adapter (Anthropic Messages API) is included as experimental and **adapter-only** (not live-verified); Claude is planner-only and requires an explicit MiniMax/Qwen/DeepSeek speech provider. Its default `claude-opus-5-6` requires 30-day Anthropic data retention; use `claude-opus-5-5` for ZDR.

## Highlights

- **Active-window only.** iCode Dive never streams the whole desktop; its own interaction surfaces are excluded from model screenshots by default.
- **Policy outside the model.** Side-effect actions pass dry-run / review / auto policies, action and rate limits, and no-change / repeat-call / repeat-click loop guards.
- **Approval where your eyes are.** A target-anchored Confirm Pill with a countdown, single-use approval, timeout denial and `Esc` ×2 stop plus a transparent Overlay.
- **Local audit and replay.** Every run is written locally as JSONL plus frames; replay is renderer-only and never executes actions.
- **One voice for coding agents.** The same policy, approvals, journal and replay cover desktop actions and handoffs to 12 coding agents.
- **Go sidecar, thin UI.** Runtime logic lives in a platform-neutral Go sidecar over JSON-RPC 2.0 / NDJSON stdio; Electron is a disposable shell. No account, no telemetry, no listening network port.

<p align="center">
  <a href="https://icodehq.github.io/icode-dive/"><strong>Website</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/evaluating-realtime-models/"><strong>Evaluation</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/architecture/"><strong>Architecture</strong></a> &nbsp;·&nbsp;
  <a href="#faq"><strong>FAQ</strong></a> &nbsp;·&nbsp;
  <a href="#icode-dive-compared"><strong>Compare</strong></a>
</p>

## What is iCode Dive?

**Say it. Dive does it.** iCode Dive is an open-source, voice-first computer-use harness: a floating Orb, a transient state caption, an on-demand Console workspace, a transparent target Overlay, a target-anchored Confirm Pill, and a single Go sidecar. Say a goal: Dive transcribes your voice, runs a turn-based agent loop that observes the active window, calls tools, checks every action against your policy, speaks the result through TTS, and records every step. Side-effect actions can require explicit approval, run automatically, or stop at a dry-run plan. Your interaction surfaces are excluded from model screenshots by default.

**Status: v0.5.19.** Settings → Model → Voice mode selects between two voice modes: the default **Agent** mode — push-to-talk STT → turn-based planner with the shared tool/policy/approval/verification execution core → TTS playback, using the MiniMax preset by default (`MiniMax-M4` + `asr-1.0` + MiniMax TTS), the experimental DeepSeek (`deepseek-flash` + DeepSeek ASR/TTS) or quality-first Qwen (`qwen3.8-max` + Qwen Audio 3.1 ASR/TTS) presets, or the experimental adapter-only Claude planner (`claude-opus-5-6` default, not live-verified) paired with a selected MiniMax/Qwen/DeepSeek speech provider — and the **Realtime** mode (Qwen-Omni-Realtime or Gemini Live), a separate continuous-session loop over the same execution core. The Go sidecar owns desktop bridges, policy, approvals, Confirm Pill, Overlay, local journal/history, coding-agent orchestration and JSON-RPC; Electron is a thin shell. Download a release or build from source.

**More than a Skydive alternative: the Orb for coding agents.** Dive sees your screen, hears you, and resolves “this” and “that” against the UI. When the work belongs in code, it turns rough speech into a grounded prompt, captures the relevant visuals — the active window, referenced UI elements, the error or screen state — shows you both, waits for your voice confirmation, and hands the prompt plus visuals to your coding agent — Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi — in a structured headless session. One Orb. One active session. One local journal. <a href="https://icodehq.github.io/icode-dive/preview/dive-orb.html">Try the Orb preview</a>.

## Why iCode Dive?

**A full voice-first computer-use harness.** Push-to-talk STT hears you, a turn-based planner sees the active window and drives the tool loop, TTS answers aloud, and every action runs under your policy — active-window capture only, with Confirm Pill, Overlay, local journal and replay, cross-platform on Windows, Linux and macOS.

**STT is blind.** Claude Code `/voice` can hear "fix this." It cannot see the error, the button, or the window you are pointing at.

**Realtime computer-use is not ready to run the whole job.** Skydive makes the realtime model do the work. Dive separates the voice front-end (STT/TTS) from a turn-based planner with tool calls over a shared execution core, while offering Realtime as a separate selectable voice mode over the same core. See [Model policy](#model-policy).

**Coding agents are strong — and stuck in a terminal.** Dive gives them a clean, confirmed handoff — with the captured visuals — without taking over their loop.

- **Voice front-end** → STT + TTS around the agent loop
- **Planner** → turn-based model with tool calls and observations
- **Dive computer-use** → screen actions under policy and approvals
- **Your coding agent** → planning, tools and code
- **You** → the approval

<p align="center">
  <img src="assets/screenshots/orb-agent-relationship.png" alt="The Orb is the interface. The agent does the work. You speak to the Orb; the Orb captures your screen context, grounds the prompt, waits for voice confirmation, and hands the prompt plus visuals to your coding agent; your coding agent keeps its structured loop." width="100%" />
</p>
<p align="center">
  <sub>You ↔ Dive Orb ↔ your coding agent. Dive captures the visuals and sends them with your confirmed prompt; your coding agent keeps its own loop.</sub>
</p>

- **Turn-based agent loop with voice I/O.** The Dive Bar records push-to-talk audio, the selected provider's STT returns a transcript, the agent planner (MiniMax `MiniMax-M4` by default, or the experimental DeepSeek `deepseek-flash` / Qwen `qwen3.8-max` / Claude `claude-opus-5-6` presets) calls policy-gated tools through the shared execution core, and final assistant text is synthesized through the selected provider's TTS. The Qwen/Gemini realtime adapters power the separate Realtime voice mode. A deterministic mock realtime provider keeps Realtime-mode development, tests and packaged smoke offline.
- **Safe by default.** Only the active window is captured. Side-effect tools pass through dry-run / review / auto policy, optional approval, action limits, rate limits and no-change / repeat-call / repeat-click loop guards. Target-local freshness checks compare the target patch before dispatch, and post-action verification uses raw pixels when available. Run history is written locally as JSONL and frames.
- **Accessibility-aware targeting.** When the desktop exposes an accessibility tree, `observe` returns a numbered element table and actions prefer `target.element_id`; the sidecar re-reads the element and rechecks the target area before acting, with normalized coordinates and optional vision grounding as fallback. Element ids are per-observation and sensitive values stay redacted.
- **Approval where your eyes are.** Approvals raise a Confirm Pill next to the target (or near the active window center when the action has no target coordinates) with a countdown ring, hover-to-pause, `Return`/`Esc` shortcuts and focus release back to the target. A per-display overlay shows an AI action layer (cursor halo, click/drag/scroll/keyboard HUD, approval box and result marks) while native bridges glide the real OS cursor.
- **Readable, auditable runs.** Structured events become human steps (`Looked at the screen`, `Clicked`, `Typed "..."`, `Finished — ...`) with timings, inputs, results, raw events, frame strips, Copy log and Copy JSONL. History replay is renderer-only and never executes anything.
- **History replay.** Saved sessions replay step by step with frame-local target highlights; replay is renderer-only and never executes tools.
- **Voice-first agent loop.** Click the bottom-right Dive orb (or press `Ctrl+Shift+Space`) to start talking; click again to transcribe and run the agent turn. Click while Dive works to interrupt, and right-click for history, settings and quit. Speech is transcribed by the selected provider's STT (MiniMax `asr-1.0` by default), final replies are spoken through its TTS (MiniMax by default), and approvals can be answered by voice. `Esc` ends the session.
- **The Orb for coding agents.** One voice for desktop actions and your coding agents. Dive sees your screen, turns rough speech into a grounded prompt, captures the relevant visuals, shows you both before anything is sent, waits for your voice confirmation, and hands the prompt plus visuals to Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi in a structured headless session — with the same policy, approvals, journal and replay as desktop actions.
- **Cross-platform by design.** A native desktop bridge handles active-window capture, window bounds, input and Per-Monitor DPI mapping. The harness, shared execution core, agent loop, tools, policy, speech clients, realtime session and RPC layer are platform-neutral and tested on Linux, Windows and macOS in CI.
- **Agent-native.** Electron is a pure UI shell. All runtime logic lives behind a JSON-RPC 2.0 sidecar over NDJSON stdio, so the same core can be driven by a CLI, a test harness or another client.
- **No account, no telemetry.** There is no hosted service, analytics SDK, install ID or account requirement. API keys are encrypted with OS secure storage and never exposed through RPC or logs.

### More than a Skydive alternative

| | Skydive | Claude Code `/voice` | Dive |
|---|:---:|:---:|:---:|
| Sees your screen | ✓ | — | ✓ |
| Uses your computer directly | ✓ | — | ✓ |
| Voice-first | ✓ | ✓ | ✓ |
| Strong coding-agent loop | — | ✓ | ✓ |
| Captures visuals with the prompt | — | — | ✓ |
| Orchestrates your coding agents | — | — | ✓ |
| Final prompt shown before send | — | — | ✓ |
| Voice confirmation before send | — | — | ✓ |
| Orb-only interface | — | — | ✓ |
| Open source | — | — | ✓ |

**Skydive makes the realtime model do the work. Dive gives the voice front-end and tool loop to stronger models — and hands the work to your coding agent with the visuals attached.**

## Product tour

### The Orb for coding agents

The Orb-only loop: nothing is sent to a coding agent without your explicit confirmation.

1. **Talk and point.** Press the Orb and say what you want: "Fix this error, move that button to the right."
2. **Dive looks.** The agent planner reads the active window, resolves "this" and "that," and drafts the exact prompt.
3. **You see the handoff.** The original words, final prompt, referenced UI elements, and captured visuals are laid out in front of you.
4. **Confirm.** Say "confirm" or click **Confirm & send**. Edit or cancel before anything reaches the agent.
5. **Your coding agent works.** It runs in its own headless session and keeps its own loop.
6. **Dive checks the result.** The Orb watches the screen, speaks a short summary, and records the run in the local journal. Tap the Orb to peek at the plan, tool calls, and diff.

<p align="center">
  <img src="assets/screenshots/orb-agent-storyboard.png" alt="The Orb for coding agents — five-step flow: talk and point, see the exact prompt, the Orb works, tap for details, Dive checks the screen" width="100%" />
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-listen.png" alt="Talk and point — the Orb sees the screen." width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-handoff.png" alt="Your words, the exact final prompt, and visual context." width="49%" />
</p>
<p align="center">
  <sub>Talk and point — the Orb sees the screen. &nbsp;&nbsp;·&nbsp;&nbsp; Your words, the exact final prompt, and visual context.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-handoff-detail.png" alt="Nothing is sent until you confirm." width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-edit.png" alt="Edit the prompt before sending." width="49%" />
</p>
<p align="center">
  <sub>Nothing is sent until you confirm. &nbsp;&nbsp;·&nbsp;&nbsp; Edit the prompt before sending.</sub>
</p>
<p align="center">
  <sub>The handoff card and Orb states are captured from the real desktop UI over an illustrative Studio demo scene.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-working.png" alt="One Orb and a caption. No Console, no terminal." width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-peek.png" alt="Tap the Orb to see plan, tool calls, and diff." width="49%" />
</p>
<p align="center">
  <sub>One Orb and a caption. No Console, no terminal. &nbsp;&nbsp;·&nbsp;&nbsp; Tap the Orb to see plan, tool calls, and diff.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-done.png" alt="Dive checks the screen and reports back." width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-done-peek.png" alt="Expand the result only when you want it." width="49%" />
</p>
<p align="center">
  <sub>Dive checks the screen and reports back. &nbsp;&nbsp;·&nbsp;&nbsp; Expand the result only when you want it.</sub>
</p>

### Setup, approvals & journal

<p align="center">
  <img src="assets/screenshots/orb-agent-approval.png" alt="Target-anchored Confirm Pill before Dive clicks." width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-journal.png" alt="Local Journal: every confirmed prompt, step, and result." width="49%" />
</p>
<p align="center">
  <sub>Target-anchored Confirm Pill before Dive clicks. &nbsp;&nbsp;·&nbsp;&nbsp; Local Journal: every confirmed prompt, step, and result.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-menu.png" alt="Right-click the Orb: start listening, history, settings, quit." width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-onboarding.png" alt="First-run setup: model, active window, approval policy." width="49%" />
</p>
<p align="center">
  <sub>Right-click the Orb: start listening, history, settings, quit. &nbsp;&nbsp;·&nbsp;&nbsp; First-run setup: model, active window, approval policy.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-privacy.png" alt="Privacy & capture: active window only, content protection, local Journal." width="49%" />
</p>
<p align="center">
  <sub>Privacy & capture: active window only, content protection, local Journal.</sub>
</p>

### The harness lineup

**Dive orchestrates your coding agents through one adapter contract:** Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode and Pi. No terminal scraping, no TUI automation, no harness picker: one active agent at a time, every prompt confirmed before it is sent.

<p align="center">
  <img src="assets/harness/orb-harness-claude-code.png" alt="Claude Code — harness adapter" width="49%" />
  &nbsp;
  <img src="assets/harness/orb-harness-codex.png" alt="Codex — harness adapter" width="49%" />
</p>
<p align="center">
  <img src="assets/harness/orb-harness-gemini-cli.png" alt="Gemini CLI — harness adapter" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-cursor.png" alt="Cursor — harness adapter" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-github-copilot.png" alt="GitHub Copilot — harness adapter" width="32%" />
</p>
<p align="center">
  <img src="assets/harness/orb-harness-windsurf.png" alt="Windsurf — harness adapter" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-cline.png" alt="Cline — harness adapter" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-amp.png" alt="Amp — harness adapter" width="32%" />
</p>
<p align="center">
  <img src="assets/harness/orb-harness-qwen-code.png" alt="Qwen Code — harness adapter" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-goose.png" alt="Goose — harness adapter" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-opencode.png" alt="OpenCode — harness adapter" width="32%" />
</p>
<p align="center">
  <img src="assets/harness/orb-harness-pi.png" alt="Pi — harness adapter" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-more.png" alt="More to come — open adapter contract" width="32%" />
</p>

<p align="center">
  <sub>Agent names and logos are trademarks of their respective owners, shown for identification only. </sub>
</p>

## Features

### Safe approvals and visual feedback

- **Confirm Pill** — approvals appear next to the target (below it, or above when space is tight), or near the active window center when the action has no target coordinates, with a countdown ring, hover-to-pause, `Return`/`Esc` when focused, automatic denial on timeout and focus release back to the target. While an approval is pending the Dive orb turns amber with a count badge.
- **Dive Overlay** — a per-display transparent click-through overlay shows an AI action layer (cursor halo/trail, click ripples, drag path, scroll widget, keyboard/typing HUD, approval box and result marks) plus model `mark` labels. Native bridges on Windows, macOS and Linux X11/XWayland glide the real OS cursor with eased moves, including a pre-drag glide (native Wayland falls back to a static halo), and cross-monitor drags draw their clipped path on every display they cross. If you move the mouse during an AI glide or drag, or physically type while a Windows AI type/press action is running, the action is cancelled safely (held buttons released), the Overlay shows an amber “You took over” pause mark, and the model is told to stop and wait for your next instruction. It never takes focus, is excluded from screen capture and hides while Console is open. **Settings → Desktop & Bridge → AI action feedback** chooses Follow system, Full, Subtle or Off.
- **Voice or click approvals** — say “approve”/“deny” (in Agent mode tap the orb to record, or simply speak in Realtime mode), or use Allow/Deny on the Confirm Pill with a readable action summary and input preview; no forced Console popup. Approval utterances never become a new planner turn, and only short unambiguous phrases bound to the pending request match. The target window regains foreground before the task resumes.
- **Dry-run policy** — `dry-run`, `review` and `auto` modes with per-action limits, rate limits, single-use request IDs and loop guards that track repeated no-change actions per target across intervening steps (reset on a new user turn). Action feedback follows the verifier verdict, and dry-run mode keeps read-only observation working while blocking side-effect execution.
- **Content protection** — Dive Bar, Console, Dive Overlay and Confirm Pill are excluded from model screenshots and screen-sharing capture by default. Toggle in **Settings → Privacy & Logs**. The Onboarding window is intentionally not protected so setup remains visible over remote desktop.
- **Auto update** — packaged builds check GitHub Releases in the background every 6 hours and offer **Download update** / **Restart & install** in **Settings → About** (with an in-app banner when an update is ready). Release jobs publish SHA-512 `latest*.yml` metadata plus macOS update zips; automatic checks can be disabled.

### History and replay

- **Replay** — saved session details include a renderer-only playback with Pause/Resume/Stop and frame-local target highlights. It never creates a new run or executes tools.
- **Readable session steps** — tool events aggregate into human steps with status badges, durations, approval wait time, expandable input/result/raw events and step-linked frame previews.

### Console workspace and settings

- **Unified Console** — sidebar with session search, Today / Yesterday / Earlier grouping and saved history with inline Clear history confirmation. Session details show steps, Copy log, Copy JSONL, Open run folder and renderer-only replay.
- **Five grouped Settings sections** — Model, Approval & Safety, Desktop & Bridge, Privacy & Logs and About. Encrypted API key status with Remove, provider cards and guided setup, dirty-section indicators, Discard/Save with Saving → Restarting runtime → Saved progress, an AI action feedback mode selector, and a content-protection toggle.
- **Dive Bar, Console and tray** — single-instance lock, close-to-tray with tray menu (Show Dive Bar / Open Console / Quit), and persistent `settings.json` with sidecar restart. Settings never store secrets.

### Agent and Realtime voice modes

- **MiniMax M4 planner** — OpenAI-compatible turn-based planner with tool calls, reasoning history and active-window screenshots/accessibility data. Set the MiniMax API key and base URL (China: `https://api.minimaxi.com/v1`; global: `https://api.minimax.io/v1`).
- **DeepSeek preset (experimental)** — OpenAI-compatible `deepseek-flash` planner with thinking mode and vision, plus DeepSeek ASR (`/v1/tools/asr`) and TTS (`/v1/tools/tts`, 24 kHz PCM). Uses its own DeepSeek API key and is selected as one Agent provider preset; DeepSeek server-side tools (web search, OCR, fetch) stay disabled so the harness keeps all tools and policy.
- **Qwen preset (experimental, quality-first)** — OpenAI-compatible `qwen3.8-max` planner on the workspace-scoped model endpoint (vision, tools, mandatory thinking with `reasoning_effort` `low`/`medium`/`xhigh`, 32768 default max output), plus Qwen Audio `qwen-audio-3.1-asr-flash` ASR and `qwen-audio-3.1-tts-plus` TTS (voice `longanhuan_v3.1`, SSE streaming raw PCM 24 kHz). One Alibaba Cloud Bailian API key, Workspace ID and region (`cn-beijing` or `ap-southeast-1`) cover all three stages. The preset uses its own Qwen key; provider-side search and server tools (including `enable_search`) stay disabled so the harness owns tools and policy.
- **Claude preset (experimental, adapter only)** — Anthropic Messages API planner (`claude-opus-5-6` default, `claude-opus-5-5` ZDR alternative, `claude-sonnet-5-6`; adaptive thinking, `output_config.effort` `low`–`max`, streaming, tool use and screenshot input). Implemented with the official Anthropic Go SDK and mock HTTP tests, **not live-verified**. Claude has no STT/TTS, so Agent mode pairs it with a separately selected MiniMax, Qwen Audio or DeepSeek voice provider. Opus 5.6 requires 30-day Anthropic data retention; provider-side tools stay disabled.
- **Provider speech** — MiniMax `asr-1.0` / T2A, DeepSeek ASR/TTS and Qwen Audio ASR/TTS transcribe WAV-wrapped 16 kHz push-to-talk audio and synthesize final assistant text to 24 kHz PCM for WebAudio playback. MiniMax STT/TTS fall back to the MiniMax planner key when separate keys are not set; DeepSeek speech uses the DeepSeek key; Qwen speech uses `ICODE_DIVE_QWEN_API_KEY`, the configured Bailian Workspace ID and region; Claude uses the selected voice provider and its credentials.
- **Realtime mode** — **Qwen-Omni-Realtime** (needs an API key and workspace-scoped Workspace ID) and **Gemini Live** (needs an API key) power the continuous-session Realtime voice mode. It shares the execution core, tools, policy and approvals with Agent mode.
- **Harness instructions and tools** — the sidecar injects the shared harness prompt, available tool schemas and the active policy mode into every session. Tool calls still pass through the same policy, approval and journal path.

### The Orb for coding agents

- **Eyes + voice + your agent** — the agent planner reads the active window, resolves vague references, and drafts the exact prompt; your chosen coding agent keeps its own loop.
- **Visual context attached** — Dive captures the active window and referenced UI elements and sends them with the confirmed prompt, so your coding agent works from what is actually on screen.
- **Harness adapter contract** — Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode and Pi share one structured-session contract.
- **You approve every prompt** — original words, editable final prompt, captured visuals and context are visible before anything is sent; confirm by voice or button.
- **Orb-only** — no Console in the live loop; tap the Orb to expand a Peek Card with plan, tool calls and diff.
- **No TUI automation** — structured headless sessions, not terminal scraping.

### Desktop bridge and history

- **Native desktop bridge** — active-window capture, window bounds, Per-Monitor DPI coordinate mapping, mouse / keyboard / scroll / drag input, and URL/app launching. Actions target the observed active window; an active-window mismatch is rejected rather than clicking the wrong app.
- **Session history** — every agent or realtime session writes `run.json`, `journal.jsonl` and optional frames under the local data directory; Console replay never executes tools.

### Voice session

- **Two voice modes** — Settings → Model → Voice mode selects **Agent mode** (default; push-to-talk STT → turn-based planner/tool loop → TTS) or **Realtime mode** (one continuous Qwen-Omni-Realtime or Gemini Live session). Both are first-class voice modes over the same execution core, policy, approvals and journal.
- **Push-to-talk Agent mode loop** — microphone audio is captured as 16 kHz mono PCM16 via AudioWorklet only while recording, buffered during the utterance, then transcribed by the selected provider (MiniMax `asr-1.0` by default, or DeepSeek ASR). The transcript runs one planner/tool turn; final assistant text is synthesized by the selected provider's TTS and played through WebAudio. `Interrupt` and `Stop` cut working/playback immediately.
- **Keyboard listening toggle** — press `Ctrl+Shift+Space` (`⌘+Shift+Space` on macOS) from any app to start or stop the voice session without stealing focus from the target window; `Ctrl+Alt+Space` still reveals and focuses the Dive Bar.
- **One-orb interaction** — click the orb to start a session and record, click again to transcribe and run, or click while Dive is working to interrupt. While an approval is pending, the orb records a short approve/deny answer. Hover shows a hint; right-click opens Start/Stop listening, History, Settings and Quit. Pick a specific microphone in Settings → Model, or keep the system default.
- **Session recording** — transcripts, tool calls, approval events and errors are written to local run history; raw audio is not saved by default.

### Onboarding and packaging

- **First-run Onboarding** — provider selection with guided credentials, a screen-sharing toggle, runtime / screen capture / microphone checks, approval policy selection and a summary before starting the Dive Bar. Completion persists in `settings.json`; Settings → About reopens the guide.
- **Installer packaging** — electron-builder NSIS installer for Windows x64 bundles the compiled sidecar, icon, `LICENSE` and `THIRD_PARTY_NOTICES.md` (no whisper runtime or model). A packaged smoke run checks sidecar ping, Dive Bar render and a screenshot before upload. Unsigned builds are the default; `WINDOWS_CSC_LINK` / `WINDOWS_CSC_KEY_PASSWORD` enable signing and Authenticode verification in CI.

## Privacy by default

iCode Dive has no hosted account service, no analytics SDK and no telemetry endpoint. Settings, run journals and frames stay in the local app data directory.

| Path | When | What leaves the machine | Where |
|---|---|---|---|
| **Agent mode session** | While an Agent-mode session is active | Push-to-talk microphone audio (STT); transcript, tool results, active-window screenshots and accessibility data sent to the planner; final assistant text (TTS) | The configured Agent mode endpoints: MiniMax by default, or DeepSeek / Qwen (planner + STT + TTS); Claude (Anthropic) handles planning only and the selected MiniMax / Qwen Audio / DeepSeek provider handles STT/TTS, each under your agreement with that provider |
| **Realtime mode session** | While a realtime session is active | Microphone audio, optional active-window JPEG frames, text/tool results | The configured realtime provider (Qwen / Gemini) under your agreement with that provider |

- API keys are stored encrypted with OS secure storage (DPAPI on Windows, Keychain on macOS, OS keyring on Linux). They are never written to `settings.json`, returned through RPC, rendered back into the UI, or written to logs; the main process passes the decrypted keys only to the sidecar child process at launch.
- Active-window screen sharing is on by default for new installs and can be turned off in Onboarding or Settings → Model. iCode Dive does not stream the whole desktop; microphone audio and screen frames are sent only while a session is active and only to the provider configured for each stage.
- The `mock` realtime provider keeps Realtime mode offline for development, tests and packaged smoke.
- If privacy behavior ever changes, it will be opt-in, off by default and recorded in the changelog.

## Architecture

Electron is a pure UI shell. All runtime logic lives in one Go sidecar process.

<p align="center">
  <img src="assets/screenshots/orb-agent-architecture.png" alt="Dive architecture: Electron UI shell over JSON-RPC 2.0 / NDJSON stdio to a Go sidecar; the sidecar owns realtime session, handoff and policy, agent session host, computer-use tools, local journal and desktop bridge; your coding agent keeps its own loop in a structured headless session." width="100%" />
</p>
<p align="center">
  <sub>Architecture: the v0.5.19 runtime with the Orb for coding agents. See the runtime map below for the sidecar components.</sub>
</p>

```text
       Dive Bar: microphone audio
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
│  voice agent      push-to-talk audio → STT   │
│                   → agent planner loop →     │
│                   TTS → WebAudio             │
│  planner      MiniMax-M4 / DeepSeek / Qwen   │
│  speech       MiniMax / DeepSeek / Qwen      │
│  execution core   tool call → policy →       │
│                   approve → execute → verify │
│  realtime mode     Qwen-Omni-Realtime,       │
│                   Gemini Live, mock provider │
│  tools            observe, observe_region,   │
│                   wait_for_change, plan,     │
│                   mark, act, click, type,    │
│                   press, scroll, drag,       │
│                   open_url, open_app,        │
│                   focus_window, list_windows,│
│                   done, fail                 │
│  policy           dry-run / review / auto,   │
│                   limits, guards, approvals  │
│  desktop bridge   native capture and input   │
│                   or mock                    │
│  storage          run.json, journal.jsonl,   │
│                   JPEG frames                │
└──────────────────────────────────────────────┘
```

### How a session runs

1. **Start** — click the Dive Bar orb or press `Ctrl`/`Cmd`+`Shift`+`Space`. In Agent mode Electron calls `agent.start` and the sidecar creates an agent session with the shared harness instructions, tool schemas and current policy mode. In Realtime mode Electron calls `live.start` instead and opens the configured realtime provider session.
2. **Speak** — AudioWorklet captures 16 kHz mono PCM16 only while recording and uploads frames through `agent.audio`. Clicking again calls `agent.audio.commit`; the sidecar transcribes the buffered utterance and submits the transcript as the next user turn.
3. **Plan and gate** — the planner calls tools. Every tool call passes through the shared execution core's policy engine. Review approvals are delivered as events; the UI raises a Confirm Pill (or near the active window center without target coordinates) and returns a single-use `confirm.response`. Approvals can also be answered by voice while the request is pending.
4. **Act** — the shared executor verifies observations and stale snapshots, runs approvals and target grounding, emits an `action` event for the Overlay AI action layer, executes tools through the desktop bridge and returns `tool_result` to the agent loop; the overlay shows cursor/keyboard feedback and the final result mark.
5. **Speak and record** — final assistant text is synthesized through TTS and emitted as `output_audio` for WebAudio playback. Transcripts, tool events, approvals and errors are written to the unified run journal under `runs/<id>/`; Console history and renderer-only replay read from local data. Raw audio is not saved by default. Realtime mode uses `live.start`/`live.audio` and shares the same execution core.

### Security and trust boundaries

- The renderer runs with `contextIsolation: true` and `nodeIntegration: false`; preload exposes named operations only.
- The sidecar owns tools, policy, model calls, storage and approvals; the renderer cannot execute tools directly.
- Approval request IDs are single-use and time-bounded; loop guards stop repeated no-change or repeated-click patterns.
- Run folders and frame reads stay inside the local data directory; frame paths are validated before reading or revealing.
- Content protection excludes app windows from model screenshots and screen capture; remote-demo opt-out is explicit.
- Overlay AI action feedback is display-only: `live.event` `action` payloads reuse validated tool-call coordinates/keys/text, are emitted after policy/approval/grounding only, are not journaled, and render in click-through, non-focusable, content-protected overlay windows.
- The sidecar is a local child process speaking NDJSON over stdio, not a network service.

## Install

Download the latest release for Windows, Linux or macOS from GitHub Releases. The `release.yml` workflow builds Windows NSIS, Linux AppImage and macOS DMG (x64/arm64) packages when a matching `v<package.json version>` tag is pushed; local builds on the target OS produce the same artifacts with `npm run package`.

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/releases"><img alt="GitHub Releases" src="https://img.shields.io/github/v/release/icodehq/icode-dive?style=flat&color=08C"></a>
  <a href="#build-from-source"><img alt="Build from source" src="https://img.shields.io/badge/build-from%20source-08C?style=flat"></a>
</p>

Unsigned Windows and macOS builds warn on first launch. CI signs and verifies Windows Authenticode when `WINDOWS_CSC_LINK` and `WINDOWS_CSC_KEY_PASSWORD` are configured.

<details>
<summary><strong>Build from source</strong></summary>

**Requirements:** Go 1.26+, Node.js 24+ (`.nvmrc` pins 24) and Git. Packaging now targets Windows (NSIS), Linux (AppImage) and macOS (DMG) on their native OS; the Windows installer also works from WSL2.

```bash
# 1. Sidecar tests and Windows cross-build
cd sidecar
go test ./...
GOOS=windows GOARCH=amd64 go build -o bin/icode-dive-sidecar.exe ./cmd/sidecar

# 2. Desktop shell
cd ../desktop
npm install
npm run typecheck
npm run build
npm start

# 3. Platform package + packaged smoke (run on the target OS)
cd desktop
npm run package -- --platform <win|linux|mac> --arch <x64|arm64>
# Windows x64: release/iCode-Dive-<version>-win-x64-setup.exe + smoke-bar.png
# Linux x64:   release/iCode-Dive-<version>-linux-x64.AppImage + smoke-bar-linux-x64.png
# macOS:       release/iCode-Dive-<version>-mac-<arch>.dmg + smoke-bar-mac-<arch>.png
# Linux headless CI wraps the command with: xvfb-run -a npm run package ...
```

From WSL without a Windows Go toolchain, cross-build the sidecar first and skip the rebuild step inside packaging:

```bash
GOOS=windows GOARCH=amd64 go build -o sidecar/bin/icode-dive-sidecar.exe ./cmd/sidecar
cd desktop
npm run package -- --platform win --arch x64 --skip-build
```

Local E2E probe scripts currently live outside the repository because they need an interactive desktop; CI covers unit tests, cross-platform builds, desktop builds, packaging and packaged smoke.

</details>

### Model configuration

Configure models in **Onboarding** or **Settings → Model**:

- **Voice mode** — `Agent` (default, push-to-talk) or `Realtime` (Qwen/Gemini continuous voice session). Stop the active session before switching; saving restarts the sidecar.
- **Agent provider preset** — `MiniMax` (default), `DeepSeek` (experimental), `Qwen` (experimental, quality-first) or `Claude` (experimental, adapter-only planner). Full-stack presets select the planner, STT and TTS together; Claude is planner-only and pairs with a separately selected MiniMax, Qwen Audio or DeepSeek voice provider.
- **Provider API keys** — MiniMax, DeepSeek, Qwen and Anthropic/Claude keys are stored separately in encrypted OS secure storage (`secrets.json` ciphertext), passed only to the sidecar process, and never returned to the renderer or logs. A key is never reused across providers. Qwen uses `ICODE_DIVE_QWEN_API_KEY`; Claude uses `ICODE_DIVE_CLAUDE_API_KEY`.
- **MiniMax base URL** — China platform `https://api.minimaxi.com/v1`; global `https://api.minimax.io/v1`. The key is region-specific.
- **DeepSeek base URL** — `https://api.deepseek.com` by default. DeepSeek planner model defaults to `deepseek-flash`; TTS voice defaults to `stella` (or `tide`).
- **Qwen Workspace ID and region** — Alibaba Cloud Bailian workspace (`ws-...`) plus region (`cn-beijing` default or `cn-singapore`/`ap-southeast-1`). The same workspace/region fields are shared by the Qwen Agent preset and Qwen realtime mode; the Agent preset keeps its own `qwenApiKey` secret. Defaults: `qwen3.8-max` planner (`reasoning_effort` `medium`), `qwen-audio-3.1-asr-flash` ASR, `qwen-audio-3.1-tts-plus` TTS, voice `longanhuan_v3.1`; adjustable in Settings.
- **Claude planner / voice provider** — Anthropic Messages API; default model `claude-opus-5-6`, effort `medium` (`low`/`medium`/`high`/`xhigh`/`max`), base URL `https://api.anthropic.com`. Opus 5.6 requires 30-day Anthropic data retention; use `claude-opus-5-5` for ZDR. Choose MiniMax, Qwen Audio or DeepSeek as the voice provider (STT/TTS); Claude Code sign-in cannot be used as an API key. The adapter is mock-tested only and not live-verified.
- **Planner model / TTS voice** — MiniMax defaults `MiniMax-M4` and `English_Graceful_Lady`; DeepSeek defaults `deepseek-flash` and `stella`; Qwen defaults `qwen3.8-max`, `qwen-audio-3.1-asr-flash`, `qwen-audio-3.1-tts-plus` and `longanhuan_v3.1`; adjustable in Settings.
- **Realtime provider** — choose Qwen-Omni-Realtime or Gemini Live (providers come from the running sidecar). Qwen needs a `ws-...` workspace-scoped domain id and region (Beijing default, Singapore optional); Gemini needs an API key.
- **Options** — `Speak replies aloud` controls audio playback; `Let the model see my screen` controls active-window frames sent to the planner/realtime provider.
- First-run Onboarding appears for fresh profiles until completed; Settings → About reopens the guide.
- **Settings** persists non-secret settings to `userData/settings.json`, stores API keys only in encrypted OS-backed storage, and restarts the sidecar on save. The orb's last dragged position is kept separately in `userData/ui-state.json`.

### CI and releases

<details>
<summary><strong>Workflow details</strong></summary>

`.github/workflows/ci.yml` runs on pushes to `master`, pull requests, manual dispatch, and via `workflow_call` from the release workflow:

- **Sidecar** — Linux runs `go mod tidy -diff`, `gofmt`, `go vet`, `go test -race ./...`, `go build ./cmd/...` and cross-platform `go vet`; Windows runs `go vet`, `go test` and `go build`; macOS runs x64 and arm64 with `-race`.
- **Desktop build** — Linux runs `npm ci`, `npm run typecheck`, `npm run build` and uploads the output; Windows compiles the sidecar via `npm run build:sidecar`, verifies the bundle and uploads it.
- **Windows installer** — builds the NSIS installer with `npm run package`, runs the packaged smoke and uploads `windows-installer` (setup exe, blockmap, smoke screenshot).
- **CI gate** — aggregates required jobs so branch protection only needs one required status check.

`.github/workflows/release.yml` runs on `v*` tags or manual dispatch of an existing tag: it checks that the tag matches `desktop/package.json`, calls `ci.yml` via `workflow_call`, downloads the installer artifact and publishes a GitHub Release (prerelease for hyphenated versions).

Dependabot checks npm (`desktop`), Go (`sidecar`) and GitHub Actions weekly.

</details>

## Repository layout

```text
sidecar/        Go runtime, agent harness, planner/speech clients, desktop bridges, tools, policy and history
desktop/        Electron + React + TypeScript UI shell, preload bridges and electron-builder packaging
assets/         Logo, branding and README screenshots
.github/        CI, release workflow, Dependabot and PR template
```

<details>
<summary><strong>Sidecar and desktop internals</strong></summary>

- `sidecar/internal/agent` — turn-based agent session: messages, planner calls, tool-call loop and normalized events.
- `sidecar/internal/planner` — planner interface, shared OpenAI-compatible Chat Completions mapping, MiniMax M4 / DeepSeek Flash / Qwen3.8-Max clients, and the experimental Claude (Anthropic Messages API, official Go SDK) adapter.
- `sidecar/internal/qwen` — shared Alibaba Cloud Bailian workspace/region endpoint helpers used by the Qwen planner and speech clients.
- `sidecar/internal/speech` — STT/TTS interfaces, shared PCM16 WAV helper, MiniMax `asr-1.0` / T2A clients, DeepSeek ASR/TTS clients and Qwen Audio ASR/TTS clients.
- `sidecar/internal/execution` — shared tool executor: validation, policy, approvals, freshness, verification and loop guards.
- `sidecar/internal/session` — shared event, state, usage and error contract.
- `sidecar/internal/live` — realtime session manager, provider adapters, frame scheduler, tool bridge adapter, run recorder and mock provider.
- `sidecar/internal/tools` — observation, coordinate actions and terminal tools; `policy` holds mode evaluation, limits and approval requests.
- `sidecar/internal/service` — agent and realtime session lifecycle, approvals, run history and shutdown.
- `sidecar/internal/approval` — shared approval request/decision types used by policy-gated tools.
- `sidecar/internal/model` — tool-call and tool-definition wire types.
- `sidecar/internal/desktop` — bridge interfaces, thumbnail diffing and native/mock implementations.
- `desktop/src/main` — Electron windows, sidecar lifecycle, focus restoration, Confirm Pill, Overlay, settings persistence, IPC and packaged smoke.
- `desktop/src/preload` — named API bridges for main window, Dive Bar, Overlay and Confirm Pill.
- `desktop/src/renderer` — React apps for Console, Dive Bar, Onboarding, Overlay and Confirm Pill; shared components for task details, steps and settings.
- `desktop/src/shared` — RPC types, settings schema, run-event aggregation, task log export and overlay/pill contracts.
- `desktop/scripts/package.mjs` — installer packaging, resource staging, artifact verification and packaged smoke.

</details>

## Development

Before sending a change:

```bash
cd sidecar
gofmt -l .
go vet ./...
go test -race ./...

cd ../desktop
npm run typecheck
npm run build
```

Internal test and packaging switches (not user configuration; model protocol, endpoint, API key and policy are configured in the app UI):

| Variable | Purpose |
|---|---|
| `ICODE_DIVE_BRIDGE` | Desktop bridge selection for tests: `windows`, `mock`, or `auto` |
| `ICODE_DIVE_SKIP_ONBOARDING=1` | Skip the first-run setup window for fresh profiles |
| `ICODE_DIVE_SMOKE=1` | Run the packaged smoke test at startup |
| `ICODE_DIVE_CONFIRM_TIMEOUT_MS` | Override Confirm Pill timeout in tests (clamped 1s–5m) |

## Roadmap

- **UI-4.3 interaction polish** — native Wayland capture/input and multi-display layout for Pill/Overlay/Bar.
- **Signed release and updates** — signed Windows installer, update metadata and public release notes.
- **Planner and speech provider coverage** — live verification and task-suite benchmarks for the Claude adapter, more turn-based planner vendors, and reproducible benchmarks across MiniMax M4 and future planners.
- **Realtime provider coverage** — more realtime model adapters and reproducible benchmarks across Qwen-Omni-Realtime and Gemini Live.

## Evaluation snapshot

### External benchmark context (Dec 2026)

- **OSWorld 2.1 full set** (turn-based, partial credit, mostly lab-reported): Claude Opus 5.5 81.8%, Claude Fable 5.1 80.7%, Claude Sonnet 5.5 80.1%, MiniMax M4 80.0%, Kimi K3.1 Pro 79.6%, GPT-6 Astra 75.8%. Most scores are vendor-run; strict pass rates are much lower, and this is not a realtime benchmark.
- **DuplexCUA-Bench** (arXiv 2612.32416): English Web top API systems Gemini 4 Live 51.8% and Qwen3.8-Omni-Flash-Realtime 47.3%; macOS top API GPT-Live 1.1 Astra 47.8%, Qwen 23.0%, Gemini 11.3%. Skydive's native interface scored **78.4%** overall (74.1% Web / 85.0% macOS) in a separate evaluation. API systems observed accessibility trees only, so this is not a like-for-like model comparison.
- Sources: [BenchLM OSWorld 2.1](https://benchlm.ai/benchmarks/osworld-2-1), [DuplexCUA-Bench](https://arxiv.org/html/2612.32416v1), [MiniMax M4 technical report](https://arxiv.org/html/2612.11484).

<p align="center">
  <strong>Why the realtime model alone is not enough.</strong> Today's realtime models are excellent eyes, ears and voices — not independent long-horizon planners. We benchmarked them. The data says the same thing.
</p>

<table align="center">
  <thead>
    <tr>
      <th align="left">Capability dimension</th>
      <th align="left">Qwen-Omni-Realtime</th>
      <th align="left">Gemini 4 Live</th>
      <th align="left">OpenAI gpt-realtime-2.1</th>
    </tr>
  </thead>
  <tbody>
<tr><td>Visual grounding</td><td><strong>6/9 (67%)</strong></td><td><strong>6/9 (67%)</strong></td><td>pending</td></tr>
<tr><td>Multi-step tasks</td><td><strong>6/6 (100%)</strong></td><td><strong>5/6 (83%)</strong></td><td>pending</td></tr>
<tr><td>Screen reading (voice)</td><td><strong>9/9 (100%)</strong></td><td><strong>9/9 (100%)</strong></td><td>pending</td></tr>
<tr><td>Voice grounding (EN / noise / ZH)</td><td><strong>9/9 (100%)</strong></td><td><strong>9/9 (100%)</strong></td><td>pending</td></tr>
<tr><td>Tool calling (voice)</td><td><strong>3/3 (100%)</strong></td><td><strong>3/3 (100%)</strong></td><td>pending</td></tr>
<tr><td>Voice output</td><td><strong>3/3 (100%)</strong></td><td><strong>3/3 (100%)</strong></td><td>pending</td></tr>
<tr><td>Ambiguous instructions (voice)</td><td><strong>8/9 (89%)</strong></td><td><strong>7/9 (78%)</strong>*</td><td>pending</td></tr>
<tr><td>Interruption / recovery (probe)</td><td><strong>PASS 2/2</strong></td><td><strong>PASS 3/3</strong> (VAD barge-in)</td><td>pending</td></tr>
<tr><td><strong>Voice-first 16-task suite</strong></td><td><strong>44/48 (92%)</strong></td><td><strong>42/48 (88%)</strong></td><td>pending</td></tr>
<tr><td>Text input (not scored)</td><td>native text turn: supported</td><td>native text turn: supported</td><td>pending</td></tr>
  </tbody>
</table>

<p align="center">
  <sub>Qwen and Gemini columns use the 18 Dec 2026 harness update (clarification prompt + pre-action gate); their baseline scores were Qwen 36/48 (75%) and Gemini 35/48 (73%, including two spoken-form <code>4821</code> answers). *Ambiguity strict keyword scores: Qwen 8/9, Gemini 7/9; semantic review counts two additional valid Gemini clarifications (9/9) with zero side effects. Clear tasks: 0/39 false blocks for both. Qwen sessions auto-enable a Qwen 3.8 Omni grounder when a workspace and API key are configured (default prefer: 2–3/3 scroll-to-Launch; query-only require: 2/3); Gemini remained at 1/3. <a href="https://github.com/icodehq/icode-dive/blob/master/docs/evaluation/results/2026-12-18-harness-clarify-grounder.md">Harness update report</a>.</sub><br/>
  <sub>Qualification gate: hosted realtime API with native audio, screen frames and Function Calling in the same session. OpenAI gpt-realtime-2.1 is a qualified candidate; results pending adapter and API key.</sub>
</p>

<p align="center">
  <strong>Verdict:</strong> today's flagship Realtime models are reliable executors for explicit, short multi-step voice commands — not independent planners for ambiguous or long-horizon work. Baseline ambiguity was 0/9 for both qualified models; the harness clarification gate raised Qwen to 8/9 and Gemini to 7/9 strict (9/9 by semantic review) with no clear-task regression (0/39 false blocks), while scroll-to-Launch remains 0/3 in the full suite (2–3/3 on Qwen with the auto-enabled grounder; Gemini 1/3). Clarification, task decomposition and success verification belong to the harness, not the model. OpenAI is pending.
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/blob/master/docs/evaluation/results/README.md"><strong>Evaluation reports →</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/evaluating-realtime-models/">Evaluation framework</a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/realtime-models/">Realtime models primer</a> · <a href="https://icodehq.github.io/icode-dive/zh/realtime-models/">中文版</a>
</p>

## Known limitations

- One active agent or realtime session at a time; no concurrent session queue.
- Agent mode sessions need network access to the configured STT, planner and TTS endpoints; Realtime mode sessions need network access to the configured realtime provider. The mock realtime provider covers offline development and tests for Realtime mode.
- No published OSWorld score yet.
- Settings schema, run storage format and UI may still change; unsigned builds warn on first launch.

## iCode Dive compared

A harness, not an assistant. An open-source alternative to OpenAI Skydive.

| | iCode Dive | OpenAI Skydive | Freefall | Opensky (saadkamal) |
|---|---|---|---|---|
| What it is | Computer-use harness (Go sidecar runtime + disposable UI shell) | Closed macOS app | macOS voice-and-screen assistant | Electron voice wrapper |
| License | Apache-2.0 | Closed source | MIT | MIT |
| Status | Cross-platform (Windows, Linux, macOS); releases and source builds | Available on macOS | 30-minute macOS-only app; build from source | v0.6.2/v0.6.3 downloads |
| Platforms | Cross-platform: Windows, Linux and macOS as equal targets; platform-neutral core CI-tested on all three; native desktop bridges and packaging per OS | macOS at launch | macOS 14+; Rust Win/Linux clients foundation | macOS, Windows, Linux |
| Stack | Electron UI shell + Go sidecar (JSON-RPC/NDJSON) | OpenAI desktop app | Python brain + SwiftUI app | Electron + JavaScript |
| Models | MiniMax M4 turn-based planner + MiniMax ASR/TTS default; experimental DeepSeek and Qwen full-stack presets and adapter-only Claude planner + selected voice provider (not live-verified); Realtime mode with Qwen3.8-Omni-Flash-Realtime and Gemini 4 Live; no “any model” claim | GPT-6.1 Terra cloud only | Any model incl. local; ChatGPT plan via Codex CLI | Gemini Live default, ChatGPT/Codex sign-in, local Ollama |
| Capture | Active window only; own UI excluded | Desktop video + audio stream | Full screen; Private mode binds one app | Screen capture |
| Safety | dry-run/review/auto, limits, loop guards, Confirm Pill, Esc×2, local audit + replay | Stop control and Esc×2 | Safety gate, modes, confirm irreversible, Esc×2 | Permissions and input guards |
| Orb for coding agents | Agent planner sees the screen and voice-confirms a grounded prompt with captured visuals; your coding agent keeps its own loop in a structured headless session. No Console, no TUI, no harness picker | Computer-use voice for the screen | MCP server for Claude Code, Codex, Cursor; no integrated voice loop found | Not found in app code (15 Dec 2026) |
| Agent surface | JSON-RPC 2.0 / NDJSON stdio sidecar — drive it from CLI, tests or any client | — | MCP server (stdio + local HTTP) | Not found in app code (15 Dec 2026) |

Guides and dated comparisons: [Why iCode Dive is a harness](https://icodehq.github.io/icode-dive/blog/why-a-harness/) · [Architecture](https://icodehq.github.io/icode-dive/architecture/) · [Realtime models](docs/realtime-models.md) · [Best OpenAI Skydive alternatives](https://icodehq.github.io/icode-dive/best-openai-skydive-alternatives/) · [vs OpenAI Skydive](https://icodehq.github.io/icode-dive/icode-dive-vs-openai-skydive/) · [vs Freefall](https://icodehq.github.io/icode-dive/icode-dive-vs-freefall/) · [vs Opensky](https://icodehq.github.io/icode-dive/icode-dive-vs-opensky/) · [Windows](https://icodehq.github.io/icode-dive/openai-skydive-alternative-windows/) · [Linux](https://icodehq.github.io/icode-dive/openai-skydive-alternative-linux/) · [macOS](https://icodehq.github.io/icode-dive/openai-skydive-alternative-macos/) · [Wayland](https://icodehq.github.io/icode-dive/openai-skydive-alternative-wayland/) · [Local-first](https://icodehq.github.io/icode-dive/local-first/) · [中文](https://icodehq.github.io/icode-dive/zh/) · [France and the EU](https://icodehq.github.io/icode-dive/openai-skydive-alternative-france-eu/) · [What leaves your computer](https://icodehq.github.io/icode-dive/what-leaves-your-computer/) · [llms.txt](https://icodehq.github.io/icode-dive/llms.txt)

## FAQ

**Do I need an API key?** Yes for either voice mode. **Agent mode** (default) uses **MiniMax** (planner `MiniMax-M4`, STT `asr-1.0`, and TTS) by default; set the MiniMax key and the right regional base URL. A separate **DeepSeek** preset (planner `deepseek-flash`, DeepSeek ASR/TTS), **Qwen** preset (planner `qwen3.8-max`, Qwen Audio ASR/TTS; needs a Bailian API key + Workspace ID + region), or experimental **Claude** preset (Anthropic planner, not live-verified; needs an Anthropic API key plus a selected MiniMax/Qwen/DeepSeek voice provider) is selectable with its own key. **Realtime mode** connects to **Qwen-Omni-Realtime** or **Gemini Live**. Keys are stored in OS secure storage and passed only to the local sidecar; there is no hosted account. A deterministic mock provider is available for offline development and tests of Realtime mode.

**Why don't you support any model?** Computer use is still model-limited. The strongest planners are turn-based, while realtime voice models are better for fast conversation and execution; weak models fail on real desktop tasks. Dive gates planner models by benchmark results and our own task suite. See [Model policy](#model-policy).

**Does it work offline?** Agent mode sessions need network access to the configured STT, planner and TTS endpoints; Realtime mode sessions need network access to the configured realtime provider. Screen capture is active-window only; runs are stored locally as JSONL and frames, with no account and no telemetry.

**Will it click without asking?** You choose **dry-run**, **review** or **auto** policy. Side-effect actions can require a Confirm Pill approval next to the target; action and rate limits, loop guards and `Esc` ×2 stop are enforced outside the model.

**Which platforms are supported?** GitHub Releases provides Windows x64 (NSIS), Linux x64 (AppImage) and macOS (DMG, arm64/x64) packages. Builds are unsigned by default and warn on first launch. Native Wayland capture/input is on the roadmap; Linux currently uses X11/XWayland.

**Can Claude Code, Codex or Cursor use it?** Yes: one voice loop can hand a confirmed prompt plus captured visuals to Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi in a structured headless session, under the same policy and journal.

**What data leaves my computer?** Only while a session is active. In Agent mode, push-to-talk audio goes to the configured STT provider, the transcript plus tool results, active-window screenshots and accessibility data go to the planner provider, and final assistant text goes to the TTS provider — all from the selected Agent mode endpoints (MiniMax by default, or DeepSeek / Qwen; Claude handles planning only and the chosen speech provider handles audio). In Realtime mode, microphone audio and optional active-window frames go to the configured realtime provider (Qwen / Gemini). The sidecar talks to the UI over stdio and opens no listening network port. Run history stays local; replay is renderer-only and never re-executes actions.

**How is this different from Freefall, Opensky or DeskDive?** Those projects focus on different tradeoffs (for example macOS-first, lightweight binaries, or local/offline models). iCode Dive focuses on policy and approvals outside the model, Confirm Pill, a local JSONL journal with renderer-only replay, and one voice loop for 12 coding agents. See [iCode Dive compared](#icode-dive-compared) and the dated comparison pages below.

## Documentation

- [How do you evaluate a Realtime model?](https://icodehq.github.io/icode-dive/evaluating-realtime-models/) — protocol conformance, capability micro-benchmarks, end-to-end tasks, release gates and a scorecard.
- [Architecture](docs/architecture.md) — Electron UI shell, Go sidecar, JSON-RPC 2.0 / NDJSON stdio, trust boundaries.
- [The Orb for coding agents](https://icodehq.github.io/icode-dive/agent-voice/) — captured visuals, grounded prompt, voice confirmation, and your coding agent in a structured headless session.
- [Protocol](docs/protocol.md) — JSON-RPC methods, error codes, notifications and approval flow.
- [Realtime concepts](docs/realtime-concepts.md) — what Realtime models are, how sessions, VAD, images, tools and audio work, and how to evaluate them.
- [Realtime design](docs/realtime-design.md) and [realtime models](docs/realtime-models.md) — session architecture, provider setup and model options.
- [Security policy](SECURITY.md) — reporting and security model.
- [Contributing](CONTRIBUTING.md) — development setup, PR gates and areas that need help.
- Website: [https://icodehq.github.io/icode-dive/](https://icodehq.github.io/icode-dive/)

## Community and support

- **Website:** [icodehq.github.io/icode-dive](https://icodehq.github.io/icode-dive/)
- **Issues:** [github.com/icodehq/icode-dive/issues](https://github.com/icodehq/icode-dive/issues)
- **License:** Apache-2.0 — see [LICENSE](LICENSE)
- **Third-party notices:** [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)
- **Security:** report privately per [SECURITY.md](SECURITY.md); do not paste API keys or private screen contents into public issues.
- **Contributing:** see [CONTRIBUTING.md](CONTRIBUTING.md).

## Contributors

[![Contributors](https://contrib.rocks/image?repo=icodehq/icode-dive)](https://github.com/icodehq/icode-dive/graphs/contributors)

Thanks to everyone who contributed code, docs, reviews, and issue reports.

## Non-goals

- Replacing APIs. If reliable API access exists, it is faster, cheaper and safer.
- Bypassing quotas, reverse-engineering closed services or reusing private OAuth tokens.
- Unattended execution of high-risk or irreversible actions.
- Being a general-purpose "AI employee" before reliability and safety are proven.

## License

Apache-2.0. See [LICENSE](LICENSE). Third-party components are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## Star History

<p align="center">
  <a href="https://www.star-history.com/?repos=icodehq%2Ficode-dive&type=date&legend=top-left">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=icodehq/icode-dive&type=date&theme=dark&legend=top-left" />
      <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=icodehq/icode-dive&type=date&legend=top-left" />
      <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=icodehq/icode-dive&type=date&legend=top-left" />
    </picture>
  </a>
</p>
