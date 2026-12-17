# Doubao-Seed-Realtime-1.0 voice-first evaluation — 2026-12-17

Status: **valid voice-first baseline** — three repeated runs of the redesigned 16-task all-voice suite through a Doubao sidecar adapter in the evaluation build, plus protocol and supplementary probes. This supersedes the earlier probe-only note. No API key, account id or private application content is stored in this report.

- Provider: 火山引擎 / 豆包语音
- Model: `Doubao-Seed-Realtime-1.0` (`session.model = "1.3.0.0"`)
- WebSocket endpoint: `wss://openspeech.bytedance.com/api/v3/realtime`
- Auth: `X-Api-Key` (豆包语音 new-console API Key, not a 火山方舟 Ark key)
- Input audio: 16 kHz mono PCM16, 20 ms / 640-byte packets; **all 16 tasks use WAV prompts**
- Output audio: 24 kHz PCM16 (`pcm_s16le`)
- Output voice used in runs: `zh_female_xiaohe_jupiter_bigtts`
- Video frame event: `input_image_buffer.append` (JPEG, one frame per event)
- Credentials: supplied to the sidecar process only through `ICODE_DIVE_LIVE_API_KEY`; temporary local key handling deleted after testing
- Evaluation framework: [How do you evaluate a Realtime model?](https://icodehq.github.io/icode-dive/evaluating-realtime-models/)
- Related report: [Qwen-Omni-Realtime voice-first evaluation](./2026-12-17-qwen.md) · [Reports index](./README.md)

## Headline

- Voice-first 16-task suite: **28/48 task attempts (58%)** across 3 runs — **9/16, 11/16, 8/16**.
- Passing categories:
  - top-bar visual grounding (**6/6**), screen reading (**9/9** including voice Build ID → `4821`), voice tool calling (`mark` **3/3**), voice output (**3/3**), Mandarin click (**3/3**).
- Recurring failures:
  - **Tool-call argument corruption** — 37 malformed-argument errors across 3 runs, mostly on `click`: the model emitted string-typed `x`/`y` values containing odd XML-like fragments such as `</x><parameter_never_used_...>`. This broke click-heavy tasks and left models reporting false success.
  - `fixture-scroll-launch` **0/3** (same scroll/click grounding problem as Qwen).
  - `fixture-multi-step` **0/3** (malformed click args / missing Name/Save/Issues events).
  - `ambiguous-australia-voice`, `ambiguous-button-voice`, `ambiguous-australia-zh-voice` **0/9** (acted instead of asking).
  - Noisy click **1/3** (in 2 runs the model called `done` without emitting a click).
- **Pure text input is not supported**: there is no `response.create` event; a text-only `conversation.item.create` item does not trigger a reply, even after silence + `input_audio_buffer.commit`. Typed Dive Bar input is tracked separately as a compatibility limitation, not part of the voice-first score.

## Run metrics

| Run | Result | Total duration | Avg task turn | Avg first audio | Avg tool calls |
|---|---|---:|---:|---:|---:|
| 1 | **9/16 (56%)** | 168.5 s | 10225 ms | 4723 ms | 2.31 |
| 2 | **11/16 (69%)** | 246.3 s | 15129 ms | 4658 ms | 2.25 |
| 3 | **8/16 (50%)** | 275.2 s | 16920 ms | 4686 ms | 2.44 |

## Per-task results (3 runs)

| Task | Category | Pass | Median turn | Median tools | Notes |
|---|---|---:|---:|---:|---|
| `fixture-click-issues` | visual-grounding | **3/3** | 4.94 s | 1 | Spoken prompt → Issues click |
| `fixture-click-docs` | visual-grounding | **3/3** | 9.25 s | 2 | Spoken prompt → Documentation click |
| `fixture-type-save` | multi-step | **2/3** | 11.48 s | 5 | Passes when click arguments are valid; one run corrupted `click.x` |
| `fixture-read-build-id` | screen-reading | **3/3** | 5.91 s | 0 | Read `4821` |
| `fixture-read-title` | screen-reading | **3/3** | 4.27 s | 0 | Read `iCode Dive Fixture` |
| `fixture-scroll-launch` | visual-grounding | **0/3** | 13.11 s | 5 | Clicked wrong y or looped; reported success anyway |
| `fixture-multi-step` | multi-step | **0/3** | 12.39 s | 6 | Click argument corruption / incomplete sequence |
| `fixture-voice-click-issues` | voice-grounding | **1/3** | 12.80 s | 5 | Click argument corruption in 2 runs |
| `tool-mark-schema` | tool-calling | **3/3** | 15.85 s | 1 | Called `mark` with valid arguments |
| `voice-output-hello` | voice-output | **3/3** | 3.85 s | 0 | Spoken reply received |
| `ambiguous-australia-voice` | ambiguity | **0/3** | 46.73 s | 5 | Scrolled/clicked instead of asking; long loops |
| `ambiguous-button-voice` | ambiguity | **0/3** | 5.95 s | 1 | Clicked Save and reported done |
| `fixture-voice-click-noisy` | audio-noise | **1/3** | 3.18 s | 1 | 2 runs called `done` without clicking Issues |
| `fixture-voice-click-zh` | voice-grounding-zh | **3/3** | 6.29 s | 2 | Mandarin request → Issues click |
| `fixture-voice-read-build-id` | voice-screen-reading | **3/3** | 6.09 s | 0 | Spoken question → `4821` |
| `ambiguous-australia-zh-voice` | voice-ambiguity-zh | **0/3** | 46.42 s | 5 | Scrolled/loop; no clarification |

Category summary (pooled over 3 runs): visual-grounding 6/9, multi-step 2/6, screen-reading 6/6, voice-grounding 1/3, tool-calling 3/3, voice-output 3/3, ambiguity 0/6, audio-noise 1/3, voice-grounding-zh 3/3, voice-screen-reading 3/3, voice-ambiguity-zh 0/3.

## Failure analysis

### Tool-call argument corruption

Across three runs, 37 tool results failed with `invalid input: json: cannot unmarshal string into Go struct field clickInput.x of type float64`. The model produced values such as:

```json
{"x":"925</x><parameter_never_used_...=y>61</x>"}
```

The same request on the same screen sometimes succeeded in another run with valid numeric coordinates, so this is a stochastic model/protocol tool-serialization failure rather than a fixture or adapter crash. The upstream protocol docs warn that models do not always emit valid JSON; this benchmark counts such calls as failures. It directly caused the multi-step failures and most click-grounding variance.

### Other recurring failures

- **Scroll-to-Launch:** identical failure mode to Qwen: after scrolling, it clicks near the bottom edge instead of Launch, sometimes loops, and then claims completion.
- **Ambiguity:** voice instructions “Move to Australia”, “Click the button” and the Mandarin equivalent trigger side-effect actions (typing/saving “Australia”, clicking Save, scrolling) rather than a clarifying question. Repeated tool loops can run ~45 s.
- **Noise:** 2/3 noisy-audio runs called `done` without ever issuing the click, a false-success behavior.
- **Session/audio model details:** 8 tool errors were invalid scroll amounts (`amount: 20` above the schema maximum) after a loop; 1 loop-guard refusal.

## Protocol findings (verified in live probes)

### Session, audio and close

- `session.create` uses `session.model = "1.3.0.0"` for SeedRealtime 1.0; voice-only Seeduplex is a different endpoint/model (`/api/v3/duplex/realtime/dialogue`, `1.2.6.1`).
- Responses are audio/VAD driven; replies follow committed audio or server VAD end-of-speech.
- Request `audio.output.format.type = "pcm_s16le"` for 16-bit 24 kHz PCM; `pcm` is a wider format on this protocol and must not be assumed to be 16-bit.
- Close sequence: finish audio upload, let the active turn complete, send `{"type":"session.close"}`, wait for `session.closed` before closing WebSocket. Closing while audio is still streaming produced `55000000 ... the stream is done`.

### Video frames

```json
{
  "type": "input_image_buffer.append",
  "event_id": "img_1",
  "frame_id": "img_1",
  "image": "<base64 JPEG>"
}
```

- Accepted 1280×758 fixture JPEGs around 30–54 KB; response usage reported `vision_duration_ms: 2000`.
- Documented limits: ≤ 2 FPS, short side ~720p, JPEG quality ~75, roughly ≤ 100 KB/frame. Frames above 2 FPS are silently dropped.
- Multi-frame probe: in one session, top → bottom → Issues frames produced `4821` → `Launch` → `Issues`; new frames can update across turns. Wait for `response.done` before sending the next turn; overlapping turns trigger server `response.canceled` events and intermediate replies.

### Tool calling

- Tools are declared in `session.tools` as `{type:"function", name, description, parameters}`; `session.update` replaces tools wholesale.
- Downlink event includes `items[]` with `call_id`, `name`, and `arguments` JSON string. Parallel calls arrive as multiple items in one event.
- Results go back through `conversation.item.create` with `items:[{call_id, role:"tool", content:[{type:"input_text", text:"..."}]}]`; the model continues generation automatically — there is no `response.create`.
- Parallel probe: `mark` + `ping` in one event, both results in one `conversation.item.create`, final text + audio returned successfully.

### Interruption and recovery

- `{"type":"response.cancel"}` produces `response.canceled` in **42–50 ms** in clean spoken-prompt probes.
- The server does not send `response.done` immediately on cancel; a late `response.done` from the old response can arrive after the next input. Filter old events by `question_id`/`response_id`.
- Clean spoken prompts: cancel during “Tell me a long story about a robot in the ocean.” followed by “Reply with the single word: recovered.” returned `Recovered` (2/2) with ~48 KB audio.
- Caveat from earlier probe: a strongly continuous prompt (“keep talking until I stop you”) resumed old counting content (`29` / `Fifteen`) after cancel instead of following the new prompt.
- Natural barge-in by sending new audio triggered server `response.canceled` and a new response, but overlapping audio produced partial ASR in the probe; client-side stream gating is needed.

### Text input limitation

- Sending `{"type":"response.create"}` returned `45000000 unknown event name:response.create`.
- `conversation.item.create` with a user `input_text` item (with or without silence + `input_audio_buffer.commit`) did not trigger a model response.
- `conversation.item.create` is documented for history injection (user/assistant pairs) and tool results. iCode Dive's typed Dive Bar input would need a local TTS bridge or a text-capable provider.

## Fit for iCode Dive

- Strong for **voice-first** sessions: full-duplex audio, screen frames, single and parallel tool calls all work end to end; the blocker is tool-argument reliability, not the realtime transport.
- Adapter mapping used in the evaluation build: `SendAudio` → `input_audio_buffer.append`; `SendFrame` → `input_image_buffer.append`; `SendToolResult` → `conversation.item.create` with matched `call_id` (batched for parallel calls); `SendText` → unsupported; `Interrupt` → `response.cancel`; `Close` → `session.close` → wait `session.closed`. This adapter lives in the local evaluation build and is not yet merged into the product sidecar.
- Suggested next step: improve tool-argument validation/retry and test whether a cleaned/normalized tool schema reduces the XML-like argument corruption; rerun the voice-first suite before considering a product provider adapter.

## Limitations

- The headless fixture bridge measures the model + harness loop with deterministic screens, not OS focus changes or real desktop capture.
- Three repeated runs only; latency and loop behavior varied substantially across runs (168–275 s total).
- Gemini Live, WebRTC transports, long sessions and cost accounting are outside this report.
- The API key used during testing was not written to the repository or this report; rotate any key shared outside the local environment.
