# Realtime model evaluation reports

Reports for the iCode Dive Realtime evaluation framework. The core suite is **voice-first**: all 16 tasks use 16 kHz audio prompts; typed text input is tracked separately as an input-modality compatibility check. All reports are sanitized: no API keys, account ids or private application content.

| Date | Model | Scope | Result | Report |
|---|---|---|---|---|
| 2026-12-17 | Qwen-Omni-Realtime | Voice-first 16-task suite × 3 runs, spoken interruption/recovery probes | 12/16 (75%) per run — 36/48 | [Qwen evaluation](./2026-12-17-qwen.md) |
| 2026-12-17 | Doubao-Seed-Realtime-1.0 | Voice-first 16-task suite × 3 runs, protocol probes, spoken interruption/recovery | 28/48 (58%) — runs 9/16, 11/16, 8/16 | [Doubao evaluation](./2026-12-17-doubao-seedrealtime.md) |
| 2026-12-18 | GLM-Realtime Flash | Voice-first 16-task suite × 3 runs, protocol probes | 15/48 (31%) — 5/16 per run | [GLM-Realtime evaluation](./2026-12-18-glm-realtime.md) |

Text input compatibility: Qwen-Omni-Realtime natively supports typed turns; Doubao-Seed-Realtime-1.0 does not (`response.create` is not part of its protocol) and would need a TTS bridge; GLM text-item attempts returned empty responses.

Evaluation framework: [How do you evaluate a Realtime model?](https://icodehq.github.io/icode-dive/evaluating-realtime-models/)
