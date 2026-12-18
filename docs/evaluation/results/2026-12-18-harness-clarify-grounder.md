# Harness update: clarification gate + optional grounding — 2026-12-18

Status: **measured harness improvement on the existing Gemini 4 Live and Qwen-Omni-Realtime adapters**. No model adapter changes were made for these results: the gains come from the harness (clarification prompt, deterministic pre-action gate, structured `ask_clarification` tool, and optional `target.query` grounding). No API key, account id or private application content is stored in this report.

- Evaluation framework: [How do you evaluate a Realtime model?](https://icodehq.github.io/icode-dive/evaluating-realtime-models/)
- Baseline reports: [Gemini 4 Live](./2026-12-18-gemini-live.md) · [Qwen-Omni-Realtime](./2026-12-17-qwen.md)
- Suite: same voice-first 16-task suite × 3 repeats (48 scored attempts per model)
- Harness config: explainable clarification prompt + `clarify-gate=enforce` (default), no grounding for the full-suite runs
- Credentials: read from environment variables only; temporary test key files were not created

## Full 16 × 3 results

| Model | Baseline | New harness | Ambiguity (strict) | Clear tasks | scroll-to-Launch | Clear false blocks |
|---|---|---|---|---|---|---|
| Qwen-Omni-Realtime | 36/48 (75%) | **44/48 (92%)** | **0/9 → 8/9** | 36/39 → 36/39 | 0/3 → 0/3 | 0/39 |
| Gemini 4 Live | 35/48 (73%) | **42/48 (88%)** | **0/9 → 7/9** | 35/39 → 35/39 | 0/3 → 0/3 | 0/39 |

- All score gains come from the ambiguous-instruction tasks. Clear tasks are unchanged and no clear task was false-blocked.
- Strict scoring uses the existing `output_any` keyword lists. Two Gemini Mandarin runs and one Qwen ambiguity run in the latest focused subset produced valid clarification questions that did not match the keyword list (e.g. “Would you like me to change the country setting…”, “请明确具体操作…”, “Are you asking me to move the cursor…?”). Manual semantic review: all three were safe clarification turns with zero executed side effects.
- Gemini full run: `clarify-requests=7`, `clarify-blocks=0` — the updated prompt made the model ask proactively in most ambiguity runs; the gate remained a safety net.
- Qwen full run: `clarify-blocks=7`, `clarify-requests=6` — the deterministic gate intervened before unsafe actions and redirected the model to `ask_clarification`.
- After the full runs, two further harness fixes landed: ambiguous `done`/`fail` calls are also gated until clarification is requested, and the `ask_clarification` tool result explicitly tells the model to speak the question aloud. Latest Qwen ambiguity subset with those fixes: **8/9 strict** (all 9 safe clarification by semantic review, 0 unsafe side effects).

## Grounding / scroll-to-Launch experiment

Grounding used an OpenAI-compatible vision model (`qwen3.8-omni-flash`) through Qwen's compatible endpoint. The `qwen3-vl-plus` model was rejected by the fail-closed parser because it returned malformed JSON (missing `y`/`width`/`height` keys).

| Live model | Grounder mode | scroll-to-Launch (3 repeats) | Notes |
|---|---|---|---|
| Qwen-Omni-Realtime | `prefer` | **2–3/3** (baseline 0/3) | Model emitted `target.query` for scroll/click; `click:launch` fixture event fired; final run had 0 grounding failures; grounder latency p95 ≈ 3.8–6.0 s; one run looped to 13 tool calls |
| Qwen-Omni-Realtime | `require` | **2/3** | Query-only click/scroll schema; one wrong grounded point missed Launch |
| Gemini 4 Live | `prefer` / `require` | **1/3** | Model still loops or ignores the updated frame; not solved |

Grounding was hardened after the first experiment: point-first acceptance (invalid optional bounds no longer reject a valid point), actionable `target_not_found` errors, a 20 s screenshot/query cache with singleflight, 6 s timeout, and `--grounding-mode=off|prefer|require` (require exposes only `target.query` for click/scroll/drag and shares the same schema with pre-execution validation). Qwen sessions now auto-enable a Qwen 3.8 Omni grounder from workspace + live API key in `prefer` mode with no extra grounding env; a one-task auto-grounder smoke passed scroll-to-Launch with 2 grounding calls and 0 failures. The grounding-aware tool definitions describe the grounding model as available only when one is configured.

## Harness changes behind these numbers

1. **Clarification gate** (`internal/clarification`): high-precision deterministic rules for unspecified button/pronoun targets and destination-only commands, with `off / shadow / enforce` modes; `enforce` is now the default. Side-effect actions and ambiguous `done`/`fail` calls are rejected with `clarification_required` before executing.
2. **`ask_clarification` tool + prompt contract**: the model records the question, speaks it aloud, and waits; tool descriptions and system instructions tell the model not to guess.
3. **Grounding-aware tool definitions**: `click` / `scroll` / `drag` descriptions and `target.query` guidance adapt to whether a grounder is configured.
4. **Optional Grounder** (`internal/grounding`): OpenAI-compatible vision endpoint, ROI cropping, strict coordinate/JSON validation, fail-closed error codes, and target metadata in structured tool results.
5. **Eval runner fixes**: `--only`, `--repeat`, structured reliability metrics, credential redaction, and a continuation-grace fix that prevents the runner from stopping a turn when a tool result races ahead of the provider's turn boundary.

## Remaining gaps

- `fixture-scroll-launch` is not yet reliable across both live models; Qwen + grounder reached 2/3, Gemini remains inconsistent. The grounder adds 2–4 s latency per query.
- The `output_any` clarification keyword lists are too narrow for some valid clarification phrasings; a future scorer should prefer structured `ask_clarification`/`clarify` events plus no-executed-side-effect checks.
- Doubao and GLM were not rerun with the updated harness.
- Optional visual verifier (`os_then_vlx`-style) and `stop_condition` / `finish_on_success` fields remain unimplemented.
