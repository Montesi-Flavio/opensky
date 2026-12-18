# Realtime model evaluation reports

Reports for the iCode Dive Realtime evaluation framework. The core suite is **voice-first**: all 16 tasks use 16 kHz audio prompts; typed text input is tracked separately as an input-modality compatibility check. All reports are sanitized: no API keys, account ids or private application content.

**Qualification gate:** a model enters the main scorecard only if its hosted realtime API supports native audio in/out, screen frames and structured Function Calling in the same session. GLM-Realtime Flash fails the gate (video mode lacks Function Calling) and is kept as a non-qualifying report. OpenAI `gpt-realtime-2.1` is a qualified candidate pending adapter and API key.

| Date | Model | Scope | Result | Report |
|---|---|---|---|---|
| 2026-12-17 | Qwen-Omni-Realtime | Voice-first 16-task suite × 3 runs, spoken interruption/recovery probes | 12/16 (75%) per run — 36/48 | [Qwen evaluation](./2026-12-17-qwen.md) |
| 2026-12-17 | Doubao-Seed-Realtime-1.0 | Voice-first 16-task suite × 3 runs, protocol probes, spoken interruption/recovery | 28/48 (58%) — runs 9/16, 11/16, 8/16 | [Doubao evaluation](./2026-12-17-doubao-seedrealtime.md) |
| 2026-12-18 | GLM-Realtime Flash | Voice-first 16-task suite × 3 runs, protocol probes — **not qualified** (video mode lacks Function Calling) | 15/48 (31%) — 5/16 per run | [GLM-Realtime evaluation](./2026-12-18-glm-realtime.md) |
| 2026-12-18 | Gemini 4 Live (`gemini-4-live`) | Voice-first 16-task suite × 3 runs, spoken barge-in/recovery (3/3) and text-input (2/2) probes on a Google AI Studio free-tier key | 35/48 (73%) — runs 12/16, 12/16, 11/16 | [Gemini 4 Live evaluation](./2026-12-18-gemini-live.md) |
| 2026-12-18 | Harness update (Gemini 4 Live + Qwen-Omni-Realtime) | Same 16-task suite × 3 repeats with clarification prompt/gate; optional Qwen 3.8 Omni grounder on scroll-to-Launch | **Qwen 44/48 (92%) · Gemini 42/48 (88%)**, ambiguity 0/9 → 8/9 and 7/9 strict, 0/39 clear false blocks | [Harness update](./2026-12-18-harness-clarify-grounder.md) |

Text input compatibility: Qwen-Omni-Realtime natively supports typed turns; Doubao-Seed-Realtime-1.0 does not (`response.create` is not part of its protocol) and would need a TTS bridge; GLM text-item attempts returned empty responses; Gemini 4 Live supports typed turns via `realtimeInput.text` (2/2 probe turns); OpenAI gpt-realtime-2.1 is pending.

Pending: OpenAI `gpt-realtime-2.1` — qualified candidate; adapter and API key not yet available.

Scoring note: Gemini 4 Live's corrected score is 35/48. The raw strict keyword check reported 33/48 because two answers were transcribed as the spoken form “Four eight two one.” instead of `4821`; the two answers were accepted as matching `4821`.

Evaluation framework: [How do you evaluate a Realtime model?](https://icodehq.github.io/icode-dive/evaluating-realtime-models/)
