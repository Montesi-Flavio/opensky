# Realtime / Omni model matrix (official-source check)

Checked: **2026-12-16**. This page records what could be verified on vendor-official pages. Where a page did not state a fact (price, sample rate, tool calling), it is marked **unverified** instead of filled from third-party posts.

Legend:

- **L1** — native audio + video (frames) realtime / full-duplex, with live session
- **L2** — realtime audio, screen frames as separate image items or screenshots
- **L3** — non-realtime omni / audio-capable chat model
- **L4** — dedicated speech-to-text (ASR) endpoint

## Summary

| Layer | Vendor / model | Input | Output | Transport | Tools | Official limits / notes | Official source |
|---|---|---|---|---|---|---|---|
| L1 | **Alibaba Qwen-Omni-Realtime**: `qwen3.8-omni-flash-realtime`, `qwen3.5-omni-plus-realtime`, `qwen3.5-omni-flash-realtime` | audio + video (WebRTC video track), text/events | text + audio; video output unsupported | WebSocket, WebRTC, AOQ | Function Calling/MCP **not stated** on the WebRTC page — verify separately | WebRTC supports VAD mode only (`server_vad` example); camera example 640×480 @ 2 fps (max 2); video via media track, not `input_image_buffer`; workspace-specific domain required | [Realtime API overview](https://www.alibabacloud.com/help/zh/model-studio/realtime-api-overview), [Omni Realtime WebRTC](https://www.alibabacloud.com/help/zh/model-studio/omni-realtime-webrtc-access) |
| L1 | **ByteDance Doubao-Seed-Realtime-1.0** (session `model = "1.3.0.0"`) | `pcm` or `speech_opus` **16 kHz**, PNG/JPEG frames ≤ **2 FPS** | `pcm` (32-bit), `pcm_s16le`, or `ogg_opus` **24 kHz** | WSS `wss://openspeech.bytedance.com/api/v3/realtime` | JSON-Schema `tools`; result via `conversation.item.create` with `role: "tool"` and same `call_id` | 64K tokens (instructions + history + tool results); max 20 conversation rounds; 20 ms (640 B) recommended input chunks; keepalive with `input_audio_mute.commit` / `input_audio_unmute.commit`; frames >2 FPS silently dropped; 720p recommended; ASR subtitle events (`conversation.item.input_audio_transcription.*`) do not control playback; price not on page | [Seed-Realtime docs](https://docs.volcengine.com/docs/doubao-voice/seedrealtime?lang=zh) |
| L1 | **Google Gemini Live** `gemini-4-live` | raw 16-bit PCM **16 kHz** LE; JPEG images ≤ **1 FPS**; text | raw 16-bit PCM **24 kHz** LE; text | stateful WebSocket (WSS); ephemeral tokens recommended | Function calling + Google Search | Sliding-window context compression and session resumption documented on the official session-management page (both enabled by the sidecar); 1 FPS cap observed in third-party app code, not this page | [Gemini Live API](https://aistudio.google.com/docs/live-api) |
| L1 (local) | **OpenBMB MiniCPM-o 4.5** (9B, Apache-2.0) | audio + video stream | text / audio | local inference; official concurrent API exists | — | Open weights; full-duplex; local GPU needed; official API details/pricing not reverified here | [Technical report](https://openbmb.cn/newsroom/minicpm-o-4-5-technical-report) |
| L1 (local) | **Alibaba Qwen3-Omni 30B-A3B** (Apache-2.0) | audio + video + text | text / audio | self-host via vLLM-Omni / SGLang-Omni | — | Open-source model; not an official hosted realtime endpoint | [GitHub](https://github.com/QwenLM/Qwen3-Omni) |
| L2 | **OpenAI GPT-Realtime-2.1**: `gpt-realtime-2.1`, `gpt-realtime-2.1-mini` | text, audio, image | text, audio | only `v1/realtime` endpoint listed | function calling | 128K context, 32K max output; audio sample-rate details are not on the model page (the separate GPT-Live page specifies PCM16 24/16 kHz or G.711 8 kHz) | [Model page](https://developers.openai.com/api/docs/models/gpt-realtime-2.1), [Models](https://developers.openai.com/api/docs/models) |
| L2 | **OpenAI GPT-Live-1.1** `gpt-live-1.1` | audio (no image input described) | audio + transcript deltas | WSS `wss://api.openai.com/v1/live/sessions`; WebRTC recommended | delegated Responses backend tools | PCM16 mono 24 kHz default or 16 kHz, or G.711 μ-law/A-law 8 kHz; format fixed at session start; raw base64; must wait for `session.started` before sending audio | [Voice WebSocket guide](https://developers.openai.com/api/docs/guides/voice-websockets.md?api=live) |
| L2 | **StepFun realtime**: `stepaudio-3-realtime-preview`, `stepaudio-2.5-realtime`, `step-1o-audio`, `step-audio-2`, `step-audio-2-mini`, `step-audio-r1.5` | text + audio | text + audio | WS `wss://api.stepfun.com/v1/realtime` | `function` and `retrieval` tools | modalities fixed to `["text","audio"]`; PCM16 in/out; no video modality; sample rate and limits not on page | [Realtime chat docs](https://platform.stepfun.com/docs/zh/api-reference/realtime/chat) |
| L3 | **Alibaba Qwen3.8-Omni-Flash** `qwen3.8-omni-flash` | text, image, audio, video | text | OpenAI-compatible Chat Completions `/chat/completions`, Responses API | Function Calling + web search | 1M context; audio up to 3 h; video up to 2 h; base64 <10 MB; `input_audio` supported; regions include Beijing, Singapore, Hong Kong, Tokyo, Frankfurt, Virginia; price not on page | [Qwen-Omni docs](https://help.aliyun.com/zh/model-studio/qwen-omni) |
| L3 | **Alibaba Qwen3.5-Omni-Plus / Flash** `qwen3.5-omni-plus`, `qwen3.5-omni-flash` | text, image, audio, video | text + audio, or text | OpenAI-compatible Chat Completions; audio output requires `stream: true` | not stated on the page for this family | audio up to 3 h; video up to 1 h; 113 input languages/dialects; 36 output languages/dialects; 55 voices; Function Calling not explicitly stated | [Qwen-Omni docs](https://help.aliyun.com/zh/model-studio/qwen-omni) |
| L3 | **Xiaomi MiMo ASR** `mimo-v2.5-asr` | audio via OpenAI-compatible chat `input_audio` | text | **OpenAI-compatible `/chat/completions`**, base `https://api.xiaomimimo.com/v1` | n/a (ASR model) | 8K context, 2K max output, 100 RPM / 10K TPM; ¥0.5/h ($0.074/h); streaming output listed; `asr_options.language = auto/zh/en`; model page uses WAV base64 data URL; MiMo-V2.5-Pro/V2.5 retired 2026-10-21 | [Model page](https://mimo.mi.com/models/zh-CN/mimo-v2.5-asr) |
| L4 | **Tencent Hunyuan Hy-ASR 3.0** (`engine_model_type=Hy-ASR`) | audio | text | WebSocket realtime ASR | n/a | only real-time WS on the page; 16k mono PCM only; <5 min; 9 major Chinese dialect regions; context + hotwords; 20 free concurrent channels; no speaker separation/word replacement/noise threshold; TokenHub OpenAI-compatible Chat has **no `input_audio`** | [Hunyuan ASR](https://cloud.tencent.com/document/product/1093/135476), [TokenHub chat fields](https://cloud.tencent.com/document/product/1823/135872) |
| L4 | **MiniMax ASR** `asr-1.0` | audio file | text (json / verbose_json / srt / vtt) | `POST https://api.minimax.cn/v1/speech_to_text`, multipart; **not** `/v1/audio/transcriptions` | n/a | wav/aiff/flac/alac(m4a)/mp3/aac/opus/ogg; no bare PCM; 500 s / 50 MB; language is an HTTP `language` header (BCP-47); `stream=true` streams output text via SSE (`json` only), not streaming audio input; M-series OpenAI-compatible Chat has **no audio input** | [MiniMax STT](https://platform.minimax.cn/docs/guides/speech-to-text), [MiniMax Chat API](https://platform.minimax.cn/docs/api-reference/text-openai-api) |
| L4 | **DeepSeek ASR** | audio file | text | `POST https://api.deepseek.com/v1/tools/asr`, multipart `file` only | n/a | 16-bit PCM WAV (8k–48k) or Ogg Opus; ≤8 MiB; ≤120 s; non-streaming; no model field; no language param; 50 concurrent; ¥0.78/h list, ¥0.39/h limited-time | [DeepSeek ASR](https://api-docs.deepseek.com/zh-cn/guides/asr/) |
| L4 | **Kimi (Moonshot)** | — | — | — | — | **Official Kimi API does not support TTS or ASR** ("Kimi API 目前不支持 TTS 或 ASR"); Kimi K3 is text/image/video → text; Kimi-Audio is open-source only | [Kimi API capabilities](https://www.kimi.ai/zh-hans/help/kimi-api/api-model-capabilities) |

## Integration protocols (read from official docs on 2026-12-16)

### Alibaba Qwen-Omni-Realtime — WebSocket

- **Endpoint**
  - Beijing: `wss://{WorkspaceId}.cn-beijing.maas.aliyuncs.com/api-ws/v1/realtime?model=<model>`
  - Singapore: `wss://{WorkspaceId}.ap-southeast-1.maas.aliyuncs.com/api-ws/v1/realtime?model=<model>`
  - `qwen3.8-omni-flash-realtime` requires the workspace-specific domain (legacy `dashscope.aliyuncs.com` only for older models).
- **Auth**: `Authorization: Bearer <API_KEY>` in the WebSocket handshake; key must match region/workspace; keep long-lived keys server-side.
- **Flow**
  1. connect → wait `session.created`
  2. send `session.update` (example: `{"type":"session.update","session":{"modalities":["text","audio"],"voice":"Tina","turn_detection":{"type":"server_vad"}}}`); `turn_detection: null` switches to manual mode; `silence_duration_ms` 200–6000, default 800
  3. wait `session.updated`
  4. VAD mode: `input_audio_buffer.speech_started` → `input_audio_buffer.append` (Base64 audio; up to 15 MiB per event) → `speech_stopped` → `committed` → `conversation.item.created`; server auto-creates response. Manual mode: append → `input_audio_buffer.commit` → `committed` → `response.create`
  5. response events: `response.output_item.added`, `response.content_part.added`, `response.audio_transcript.delta/done`, `response.audio.delta/done` (Base64 in `delta`), `response.text.delta`, `response.done`
  6. tools: `response.function_call_arguments.delta/done` (`call_id`) → wait for `response.done` with `status: "completed"` and dispatch calls from the final `response.output` snapshot. The adapter keeps `arguments.done`, `response.output_item.done`, and streamed `response.function_call_arguments.delta` fragments as fallbacks, because Qwen can return a truncated or string-wrapped `arguments` field in `response.output`; the first complete JSON object wins. If every candidate is truncated after a complete JSON value and only lost trailing `}`/`]` closers, the adapter appends the missing closers when the repaired object validates; truncation inside a string or number is still rejected with a retry hint instead of executing. → execute → `conversation.item.create` item `{"type":"function_call_output","call_id":"...","output":"..."}` → wait for the server's `conversation.item.created` receipt for that `function_call_output` → `response.create`. Do not send `response.create` before the receipt: doing so can race item registration and fail with `Unknown function call id`. If the provider still rejects a receipt (`Unknown function call id`, or no receipt within 10 s), keep the tool already executed, retire the rejected receipt, send a user-role `[TOOL_OUTPUT_STATUS]` message containing the local result, and continue without retrying the action.
- **Interrupt**: `response.cancel` is sent only when a response is active. If a `response.create` is still waiting for `response.created`, the interrupt is remembered and the cancel is sent as soon as `response.created` arrives; an interrupt with no active response skips `response.cancel`, and Qwen's harmless `Cannot cancel response before response.created` error is ignored. Late audio/text outputs, argument events and function calls for the interrupted response are dropped until its `response.done`, which is reported as `turn_end` reason `cancelled`.
- **Audio**: SDK fields `input_audio_config` / `output_audio_config` (`type`: `pcm`/`wav`; `sample_rate`: 8000/16000/24000/48000, default 16000); output `modalities` `["text"]` or `["text","audio"]`; default voice Tina for Qwen3.8/3.5.
- **Input transcription (optional)**: `enable_input_audio_transcription` with model `qwen3-asr-flash-realtime`; completion event `conversation.item.input_audio_transcription.completed` (`transcript`).
- **Video**: `append_video()` Base64 JPG/JPEG, recommended 480P/720P, max 1080P; Base64 ≤256 KB per image (original ≤190 KB recommended); about 1 image/sec. Frames that exceed the 256 KB base64 limit (for example detailed maps) are re-encoded at lower quality/scale to fit instead of being dropped, so the model keeps receiving frames and the stale-observation guard can keep advancing. WebRTC uses a video media track; WebRTC supports VAD mode only (`server_vad`); camera example 640×480 @2fps (max 2).
- **Docs**: [WebSocket access](https://help.aliyun.com/zh/model-studio/omni-realtime-websocket-access), [WebSocket Python SDK](https://help.aliyun.cn/zh/model-studio/realtime-websocket-python-sdk-qwen-omni-realtime), [WebRTC access](https://help.aliyun.com/zh/model-studio/omni-realtime-webrtc-access), [Auth overview](https://help.aliyun.cn/zh/model-studio/realtime-websocket-access)

### ByteDance Doubao-Seed-Realtime-1.0 — WebSocket

- **Endpoint**: `wss://openspeech.bytedance.com/api/v3/realtime`; header `X-Api-Key`.
- **Session**: `session.create` → `session.created` (`session.id`); `session.update` → `session.updated`; `session.close` → `session.closed`. SeedRealtime page uses session `model = "1.3.0.0"`; the generic access doc mentions full-duplex `1.2.6.1` — use the model-specific page value.
- **Framing**: one JSON event per WebSocket text message; optional `event_id`; audio Base64 in `audio`/`delta`; no binary channel.
- **Audio**: input PCM/Opus mono 16 kHz int16 LE; 20 ms = 640 B Base64; send at real-time pace. `input_audio_buffer.append`; `input_audio_buffer.commit` → `committed`; when muted use `input_audio_mute.commit` / `input_audio_unmute.commit`. Output configured in `session.audio.output`; default Ogg Opus; Base64 delta.
- **Events**: `conversation.item.input_audio_transcription.started/delta/completed/failed` (subtitles only, do not control playback), `response.output_text.delta/done`, `response.output_audio.started/delta/done`, `response.cancel` (old `ClientInterrupt`), `response.done`, `error`.
- **Video**: `input_image_buffer.append`, PNG/JPEG, ≤2 FPS (gateway silently drops excess), 720p recommended, ≤~100 KB/frame; max 20 conversation rounds / 64K tokens.
- **Tools**: JSON-Schema `tools` in `session.update` (full overwrite); `response.function_call_arguments.done` → execute → `conversation.item.create` with `role: "tool"`, same `call_id`; parallel calls aggregate before returning; serialize result as JSON string in `output`.
- **Limits**: Seeduplex QPM 60/min, TPM 100K/min; SeedRealtime default concurrency 5; 10 min without interaction → code `45000003`.
- **Docs**: [Seed-Realtime](https://docs.volcengine.com/docs/doubao-voice/seedrealtime?lang=zh), [Access must-read](https://docs.volcengine.com/docs/doubao-voice/access-must-read?lang=zh)

### Google Gemini Live — WebSocket

- **Endpoint**
  - API key: `wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key=YOUR_API_KEY`
  - Ephemeral token: `...BidiGenerateContentConstrained?access_token={short-lived-token}` (v1beta)
- **Setup** (wait for top-level `setupComplete` before sending input):
  ```json
  {"setup":{"model":"models/gemini-4-live","generationConfig":{"responseModalities":["AUDIO"]},"outputAudioTranscription":{},"systemInstruction":{"parts":[{"text":"..."}]}}}
  ```
- **Input**
  - audio: `{"realtimeInput":{"audio":{"data":"<base64>","mimeType":"audio/pcm;rate=16000"}}}` (raw 16-bit PCM, 16 kHz LE)
  - image/video frame: `{"realtimeInput":{"video":{"data":"<base64>","mimeType":"image/jpeg"}}}` (JPEG/PNG, ≤1 FPS)
  - text: `{"realtimeInput":{"text":"..."}}`
- **Output / events**: `serverContent.modelTurn.parts[].inlineData.data` (24 kHz PCM Base64), `serverContent.inputTranscription.text`, `serverContent.outputTranscription.text`, `serverContent.turnComplete`, top-level `goAway`, `toolCall`.
- **Tools**: `toolCall.functionCalls[]` (`name`, `id`, `args`) → reply `{"toolResponse":{"functionResponses":[{"name":"...","id":"...","response":{...}}]}}` preserving `name` and `id`.
- **Timeout**: no post-setup client message or active model output for 120 s → close `1008` / HTTP 409 (`POLICY_VIOLATION`); Ping/Pong does not reset; close cleanly with `1000`.
- **Docs**: [Live API overview](https://aistudio.google.com/docs/live-api), [WebSocket tutorial](https://aistudio.google.com/docs/live-api/get-started-websocket.md)

### OpenAI Realtime / GPT-Live

- **GPT-Realtime-2.1**: `wss://api.openai.com/v1/realtime?model=gpt-realtime-2.1`; Bearer API key (or ephemeral token for browser via WebSocket subprotocols).
  - Handshake: receive `session.created`; send `session.update`; wait `session.updated`.
  - `session.update.session`: `audio.input.format` (`{"type":"audio/pcm","rate":24000}` / `audio/pcmu` / `audio/pcma`), `noise_reduction`, `transcription`, `turn_detection` (`server_vad` / `semantic_vad`), `audio.output.format/voice`, `output_modalities` (`["text"]` or `["audio"]`), `instructions`, `tools`, `tool_choice`, `max_output_tokens`.
  - Input audio: `{"type":"input_audio_buffer.append","audio":"<base64>"}` (no ack).
  - Images (no native video): `conversation.item.create` with user message content `{"type":"input_image","image_url":"data:image/png;base64,...","detail":"auto"}`; delete old with `conversation.item.delete`.
  - Client events: `input_audio_buffer.commit/clear`, `conversation.item.create/retrieve/truncate/delete`, `response.create`, `response.cancel`, `output_audio_buffer.clear`.
  - Server events: `response.output_text.delta`, `response.audio.delta`, `response.output_item.added`, `response.done`, `conversation.item.input_audio_transcription.*`, `error`.
  - Model page: text/audio/image input, text/audio output; `v1/realtime` only; 128K context, 32K output; tool calling.
- **GPT-Live-1.1**: `wss://api.openai.com/v1/live/sessions`; send `session.start`, wait `session.started`; audio PCM16 mono 24 kHz default or 16 kHz, or G.711 8 kHz, fixed at session start, raw Base64; `session.input_audio.append`; output `session.output_audio.delta`; WebRTC recommended; no image input described.
- **Docs**: [Voice WebSocket guide](https://developers.openai.com/api/docs/guides/voice-websockets.md?api=live), [Client events](https://developers.openai.com/api/reference/resources/realtime/client-events), [Server events](https://developers.openai.com/api/reference/resources/realtime/server-events), [GPT-Realtime-2.1](https://developers.openai.com/api/docs/models/gpt-realtime-2.1)

### StepFun Realtime — WebSocket

- **Endpoint**: `wss://api.stepfun.com/v1/realtime`; header `Authorization: Bearer <STEP_API_KEY>`; model passed as connection parameter.
- **Models**: `stepaudio-3-realtime-preview`, `stepaudio-2.5-realtime`, `step-1o-audio`, `step-audio-2`, `step-audio-2-mini`, `step-audio-r1.5`.
- **Flow**: server sends `session.created`; client `session.update` (`modalities` fixed `["text","audio"]`, `instructions`, `voice`, `input_audio_format: "pcm16"`, `output_audio_format: "pcm16"`, optional `turn_detection` `{"type":"server_vad","prefix_padding_ms":500,"silence_duration_ms":100,"energy_awakeness_threshold":2500}`, `tools` function/retrieval) → `session.updated`.
- **Audio**: `input_audio_buffer.append` (`audio` Base64 PCM16); `input_audio_buffer.commit` → `committed`; `input_audio_buffer.clear` → `cleared`; `response.create` / `response.cancel`.
- **Events**: `response.created`, `response.output_item.added`, `response.content_part.added`, `response.audio.delta/done`, `response.audio_transcript.delta/done`, `response.text.delta/done`, `response.thinking.delta/done`, `response.done`, `input_audio_buffer.speech_started/stopped`, `conversation.item.input_audio_transcription.completed`, `error`.
- **Tools**: declared in `session.update`; the page does not document dedicated tool-call stream events or tool output item types — verify before implementing.
- **Docs**: [Realtime chat](https://platform.stepfun.com/docs/zh/api-reference/realtime/chat)

### Quick paths for non-realtime / ASR providers

- **Xiaomi MiMo `mimo-v2.5-asr`**: OpenAI-compatible `POST https://api.xiaomimimo.com/v1/chat/completions`, `model: "mimo-v2.5-asr"`, user content `{"type":"input_audio","input_audio":{"data":"data:audio/wav;base64,..."}}`, `asr_options: {"language":"auto|zh|en"}` (in SDK `extra_body`); 8K ctx, ¥0.5/h. Docs: [model](https://mimo.mi.com/models/zh-CN/mimo-v2.5-asr), [guide](https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/audio/Speech-Recognition)
- **DeepSeek ASR**: `POST https://api.deepseek.com/v1/tools/asr`, multipart `file` only, Bearer key; WAV/Ogg Opus, ≤8 MiB/120 s, non-streaming. Docs: [ASR](https://api-docs.deepseek.com/zh-cn/guides/asr/)
- **MiniMax ASR**: `POST https://api.minimax.cn/v1/speech_to_text`, multipart `model=asr-1.0` + `file`, language in HTTP header `language`; 500 s/50 MB; `stream=true` only streams output text (SSE `json`). Docs: [STT](https://platform.minimax.cn/docs/guides/speech-to-text)
- **Tencent Hunyuan Hy-ASR 3.0**: WebSocket realtime ASR, `engine_model_type=Hy-ASR`, 16k mono PCM, <5 min, context + hotwords; TokenHub OpenAI-compatible Chat does not accept `input_audio`. Docs: [Hunyuan ASR](https://cloud.tencent.com/document/product/1093/135476), [TokenHub chat](https://cloud.tencent.com/document/product/1823/135872)
- **Alibaba Qwen3.8-Omni-Flash / Qwen3.5-Omni (non-realtime)**: OpenAI-compatible Chat Completions at `https://{WorkspaceId}.cn-beijing.maas.aliyuncs.com/compatible-mode/v1`, content `{"type":"input_audio","input_audio":{"data":"<url-or-base64>","format":"wav"}}`; video `video_url` or image list; `modalities:["text"]` for text-only. Docs: [Qwen-Omni](https://help.aliyun.com/zh/model-studio/qwen-omni)

## Unverified / needs a follow-up check

- **Qwen-Omni-Realtime Function Calling / MCP**: listed in secondary coverage, but not stated on the official WebRTC access page checked here.
- **Qwen-Omni-Realtime pricing** and full model limits: official page points to the Model Studio console; not numeric on the page.
- **Doubao-Seed-Realtime-1.0 pricing**: not shown on the official SeedRealtime page checked here (secondary sources mention ~¥0.196/min).
- **Gemini Live context window/compression**: the official [session-management page](https://aistudio.google.com/docs/live-api/session-management) documents `contextWindowCompression` with `slidingWindow`, which triggers at 80% of the context window by default and trims to half of that. Without compression, audio-only sessions stop at 15 minutes and audio+video sessions at 2 minutes. With compression, the page says sessions can run "an unlimited amount of time", but each connection is still capped at about 60 minutes. The sidecar enables compression with the server defaults, and session resumption: it keeps the latest resumable handle and moves to a new connection when the server sends `goAway` (at the first resumable point, or just before the deadline) or the connection drops; a turn or tool call that the handle does not cover ends as interrupted/cancelled. The context window size itself is still not stated.
- **StepFun realtime sample rate / limits**: not stated on the checked page.
- **OpenBMB MiniCPM-o 4.5 official API URL / pricing**: official newsroom says an API is available; reconfirm endpoint and quota before listing as a selectable provider.
- **GPT-Realtime-2.1 audio sample rates**: not on the model page; confirm against the Realtime audio-format guide.
- **OpenRouter model metadata** (e.g. `openai/gpt-6.3-astra` lists audio input, `qwen/qwen3.8-omni-flash` lists text/image/audio/video input) is useful for discovery, but **modality metadata in the aggregator is not proof of a realtime endpoint**. Treat OpenRouter as a discovery/aggregator source, not an authoritative realtime list.

## Product notes for iCode Dive

- Since v0.3.0, iCode Dive is realtime-only: **Qwen-Omni-Realtime** (WebSocket) and **Gemini Live** (WSS) are the shipped adapters; a deterministic mock provider covers offline development, tests and packaged smoke. The legacy whisper/push-to-talk and text-planning paths were removed.
- Qwen-Omni-Realtime: microphone PCM16 16 kHz, spoken PCM16 24 kHz replies, optional active-window JPEG frames via `input_image_buffer.append` (a short silent audio frame is prepended when no recent audio was sent), function calls and tool results over WebSocket. Needs an API key and Workspace ID. Tool results are acknowledged via `conversation.item.created` before the next `response.create`; rejected tool receipts are retired and reported to the model as `[TOOL_OUTPUT_STATUS]` context rather than retrying the side effect. A `Response request cancelled by new input` error event and a `Cannot cancel response before response.created` error event are treated as normal barge-in/protocol races, not session failures.
- Gemini Live: setup handshake with audio responses, realtime audio/video/text input, transcripts, function calls and tool responses. Needs an API key.
- **Future adapter candidates**, in order:
  1. **Domestic**: Doubao-Seed-Realtime-1.0 — cap screen frames at 1 FPS (hard max 2), keep sessions short (64K context).
  2. **Overseas**: GPT-Realtime-2.1 — audio realtime + image items (no native video); keep only recent images and delete old image items.
  3. **Local**: MiniCPM-o 4.5 / Qwen3-Omni via self-host.
- Keep action execution behind iCode Dive's policy engine (`dry-run` / `review` / `auto`), Confirm Pill, action limits, journal and replay. Provider function calls map to those tools; no provider receives direct OS control.
- Store keys only in the main process/sidecar secure storage; never in the renderer or logs. Realtime providers receive mic audio and optional active-window frames while a session is active — active-window capture is the default.
