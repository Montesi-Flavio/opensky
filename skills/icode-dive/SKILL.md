---
name: icode-dive
description: Set up and use iCode Dive, an open-source voice-first computer-use harness with approvals, a local audit journal, renderer-only replay, and voice handoffs to coding agents such as Claude Code, Codex, and Cursor. Use when the user wants to install or launch iCode Dive, configure its realtime model, run a desktop task with approval, or hand captured screen context to a coding agent.
---

# iCode Dive

iCode Dive is a voice-first computer-use harness. It sees only the active window, asks a realtime model for the next action, checks every tool call against a dry-run / review / auto policy, shows a target-anchored Confirm Pill for side-effect actions, and records every run locally as JSONL plus frames. Replay is renderer-only and never re-executes actions.

## Before you start

- Check the user's platform (Windows, macOS, or Linux) and install the matching build from <https://github.com/icodehq/icode-dive/releases/latest>.
- Live sessions currently require **Qwen-Omni-Realtime** (with a Workspace ID) or **Gemini Live**. There is no whisper pipeline or local Ollama path in the current runtime.
- Builds are unsigned by default and warn on first launch. Explain the first-launch warning instead of bypassing OS security prompts.
- Never ask the user to paste API keys into chat. Point them to iCode Dive **Onboarding** or **Settings → Model**; keys are stored in OS secure storage by the app.

## Setup flow

1. Download and install the release for the user's platform.
2. Launch iCode Dive and complete Onboarding:
   - choose **Qwen-Omni-Realtime** or **Gemini Live**;
   - for Qwen, enter the workspace-scoped Workspace ID (`ws-...`);
   - leave "Let the model see my screen" off unless the user asks for screen context (active-window frames are optional).
3. Confirm the session shortcut: `Ctrl+Shift+Space` (`⌘+Shift+Space` on macOS).
4. Start with **review** or **dry-run** policy until the user is comfortable.
5. Keep `Esc` ×2 available as the emergency stop.

## Running a task

- Ask the user what they want done in their own words, then start a session and let them speak or type the goal.
- Before any side-effect action, show the model's plan / target and let the user approve or deny the Confirm Pill. Do not bypass or auto-approve policy prompts.
- After a run, suggest opening the Console to inspect readable steps, raw events, JSONL and replay.

## Handoff to coding agents

When the work belongs in a coding agent, use the Orb flow:

1. Keep the relevant window (for example, an error or test output) active.
2. Let the user say what they want, such as "fix this error".
3. Review the grounded prompt, referenced UI elements and captured visuals together with the user before anything is sent.
4. Send only after explicit user confirmation. iCode Dive can hand the confirmed prompt plus visuals to Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi in a structured headless session.
5. The coding agent keeps its own loop; iCode Dive keeps the policy, approvals, journal and replay.

## Boundaries

- Do not claim offline/local-model support for live sessions. Only the mock provider is offline (for development and tests).
- Do not claim signed builds or published OSWorld scores.
- Do not paste private screen contents, logs or keys into public issues.
- For details see <https://github.com/icodehq/icode-dive> and <https://github.com/icodehq/icode-dive#faq>.
