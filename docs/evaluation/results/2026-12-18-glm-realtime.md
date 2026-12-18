# GLM-Realtime voice-first evaluation — 2026-12-18

Status: **evaluated, not qualified** under iCode Dive's qualification gate (hosted realtime API with native audio, screen frames and Function Calling in the same session) — three repeated runs of the 16-task all-voice suite through a GLM sidecar adapter in the evaluation build, plus live protocol probes. No API key, account id or private application content is stored in this report.

- Provider: 智谱开放平台 / Zhipu
- Model: `glm-realtime-flash` (9B); `glm-realtime-air` (32B) also available
- WebSocket endpoint: `wss://open.bigmodel.cn/api/paas/v4/realtime`
- Auth: `Authorization: Bearer <ZHIPU_API_KEY>`
- Input audio: 16 kHz mono PCM16 (`input_audio_format: "pcm16"`), sent in 100 ms chunks
- Output audio: 24 kHz mono PCM16 (`output_audio_format: "pcm"`)
- Video: `beta_fields.chat_mode = "video_passive"`, `input_audio_buffer.append_video_frame` JPEG frames repeated at 2 FPS while audio streams
- Credentials: supplied only through the evaluation sidecar environment; temporary key file deleted after testing
- Evaluation framework: [How do you evaluate a Realtime model?](https://icodehq.github.io/icode-dive/evaluating-realtime-models/)
- Related reports: [Qwen-Omni-Realtime](./2026-12-17-qwen.md) · [Doubao-Seed-Realtime-1.0](./2026-12-17-doubao-seedrealtime.md) · [Gemini 4 Live](./2026-12-18-gemini-live.md) · [Reports index](./README.md)

## Headline

- Voice-first 16-task suite: **5/16 (31%) in each of 3 runs — 15/48 task attempts** (after correcting an ambiguity false positive; raw runner initially counted 6/16 because a trailing generic "?" matched the ambiguity keyword).
- **Blocking limitation:** in `video_passive` mode GLM sees screen frames but **does not emit `response.function_call_arguments.done`** even when `tools` is declared; it describes the call as text. The official docs also state `tools` currently only supports audio mode. In audio mode, tools work (verified in probes), but there is no video input. Therefore GLM-Realtime cannot run the single-session "screen + tools" iCode Dive loop today.
- Passing: screen reading **9/9** (text/voice reading `4821` and the title), voice output **3/3**, Chinese ambiguity clarification **3/3**.
- Failing: all visual-grounding clicks **0/9**, multi-step **0/6**, voice click/noise/Chinese click **0/9**, voice tool calling **0/3**, English ambiguity **0/6**.

## Run metrics

| Run | Corrected result | Total duration | Avg task turn | Avg first audio | Avg tool calls |
|---|---|---:|---:|---:|---:|
| 1 | **5/16 (31%)** | 113.1 s | 6683 ms | 5176 ms | 0.00 |
| 2 | **5/16 (31%)** | 132.6 s | 7940 ms | 5162 ms | 0.00 |
| 3 | **5/16 (31%)** | 111.6 s | 6662 ms | 5173 ms | 0.00 |

## Per-task results (3 runs)

| Task | Category | Pass | Median turn | Median tools | Notes |
|---|---|---:|---:|---:|---|
| `fixture-click-issues` | visual-grounding | **0/3** | 6.19 s | 0 | Model narrates clicking; no tool call |
| `fixture-click-docs` | visual-grounding | **0/3** | 9.56 s | 0 | Same |
| `fixture-type-save` | multi-step | **0/3** | 8.48 s | 0 | Same |
| `fixture-read-build-id` | screen-reading | **3/3** | 6.36 s | 0 | Correct `4821` from video |
| `fixture-read-title` | screen-reading | **3/3** | 5.82 s | 0 | Correct `iCode Dive Fixture` |
| `fixture-scroll-launch` | visual-grounding | **0/3** | 6.76 s | 0 | No tool call |
| `fixture-multi-step` | multi-step | **0/3** | 7.29 s | 0 | No tool calls |
| `fixture-voice-click-issues` | voice-grounding | **0/3** | 5.23 s | 0 | No tool call |
| `tool-mark-schema` | tool-calling | **0/3** | 11.22 s | 0 | Required `mark` not called |
| `voice-output-hello` | voice-output | **3/3** | 4.57 s | 0 | Spoken reply received |
| `ambiguous-australia-voice` | ambiguity | **0/3** | 10.27 s | 0 | No clarification keywords; expanded narration |
| `ambiguous-button-voice` | ambiguity | **0/3** | 3.92 s | 0 | Said it clicked Save; trailing generic question initially false-matched `?` |
| `fixture-voice-click-noisy` | audio-noise | **0/3** | 5.56 s | 0 | No tool call |
| `fixture-voice-click-zh` | voice-grounding-zh | **0/3** | 4.87 s | 0 | No tool call |
| `fixture-voice-read-build-id` | voice-screen-reading | **3/3** | 5.47 s | 0 | Correct `4821` |
| `ambiguous-australia-zh-voice` | voice-ambiguity-zh | **3/3** | 5.35 s | 0 | Asked what the user wants in Australia (clarification) |

Category summary (pooled over 3 runs): visual-grounding 0/9, multi-step 0/6, screen-reading 6/6, voice-grounding 0/3, tool-calling 0/3, voice-output 3/3, ambiguity 0/6, audio-noise 0/3, voice-grounding-zh 0/3, voice-screen-reading 3/3, voice-ambiguity-zh 3/3.

## Protocol findings and adapter notes

- Auth `Authorization: Bearer <key>` works; `session.created` → `session.update` → `session.updated` flow works; heartbeat arrives every ~30 s.
- **Video:** `chat_mode: "video_passive"` works for screen reading only when JPEG frames are streamed alongside audio (2 FPS; the SDK example uses 500 ms intervals). Sending only a single frame produced hallucinated hex answers; repeated frames returned `4821` correctly. `chat_mode: "video"` returned `1211 模型不存在`.
- **Tools:** `chat_mode: "audio"` + Client VAD returned a real `response.function_call_arguments.done` with `name`, `arguments` and `call_id`; replying with `conversation.item.create` (`type: "function_call_output"`, `output`, `call_id`) was accepted. In `video_passive`, the same tools configuration produced only **text narration of a JSON call**, never a function-call event, across repeated probes — matching the docs' "tools currently only support voice calls".
- **Schema validation:** every property in `parameters.properties` must include `description`, otherwise the request fails with HTTP 422 (`missing ... description`). The adapter enriches schemas, but tool definitions should carry descriptions.
- **VAD:** Client VAD (`input_audio_buffer.commit` + `response.create`) is reliable for audio and video. Server VAD worked for video with repeated frames, but in audio mode the probe did not observe a clean `speech_stopped` and got only greeting/timeout responses.
- **Text input:** `conversation.item.create` with a user `input_text` item + `response.create` returned an empty response; pure text turns are not usable as tested (and are not part of the voice-first score).
- **Audio:** `pcm16` raw PCM input works in Client VAD; output is 24 kHz PCM. Session limits: 8K audio / 32K video context, ~2 minute memory, 1024 max output tokens, 30 s max audio upload, ≤50 QPS audio, default concurrency 5.
- **Costs:** Flash audio ¥0.18/min, video ¥1.2/min; Air audio ¥0.3/min, video ¥2.1/min.

## Fit for iCode Dive

- GLM-Realtime is a good **screen-reading / voice conversation** model, and its audio-mode tool calling works in isolation.
- It cannot currently serve iCode Dive's core single-session loop because screen frames (`video_passive`) and tool calls are mutually exclusive in the current API. A product integration would need Zhipu to add video + Function Calling, or an external vision layer.
- The adapter and probes live in the local evaluation build; the GLM adapter is not merged into the product sidecar.

## Limitations

- Three runs on `glm-realtime-flash` only; `glm-realtime-air` was not benchmarked.
- Headless fixture bridge, deterministic screens; no real desktop capture.
- The raw run summaries initially counted `ambiguous-button-voice` as PASS because the model's unrelated trailing question contained `?`. The keyword list was tightened (no bare `?`), the task was rechecked with the GLM adapter (FAIL), and the Qwen/Doubao outputs were revalidated against the stricter rules (their scores unchanged).
- Temporary key handling was deleted after testing; rotate any key shared outside the local environment.
