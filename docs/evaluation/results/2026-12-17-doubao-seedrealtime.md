# Doubao-Seed-Realtime-1.0 protocol and capability probe — 2026-12-17

Status: **valid integration probe, not a full 16-task benchmark**. Verifies the ByteDance Doubao SeedRealtime 1.0 WebSocket protocol against the iCode Dive requirements: audio, screen frames, tool calling, multi-frame updates, parallel tools and interruption. No API key or account data is stored in this report.

- Provider: 火山引擎 / 豆包语音
- Model: `Doubao-Seed-Realtime-1.0` (`session.model = "1.3.0.0"`)
- WebSocket endpoint: `wss://openspeech.bytedance.com/api/v3/realtime`
- Auth: `X-Api-Key` (豆包语音 new-console API Key, not a 火山方舟 Ark key)
- Input audio: 16 kHz mono PCM16, 20 ms / 640-byte packets
- Output audio: 24 kHz PCM16 (`pcm_s16le`), requested explicitly
- Output voice used in probes: `zh_female_xiaohe_jupiter_bigtts`
- Video frame event: `input_image_buffer.append` (JPEG, one frame per event)
- Credentials: supplied to the probe process only through an environment variable; the temporary local key file was deleted after testing
- Related report: [Qwen-Omni-Realtime full evaluation](./2026-12-17-qwen.md)

## Summary

| Capability | Result | Probe evidence |
|---|---|---|
| WebSocket handshake / `session.create` | **PASS** | `session.created` returned a `session.id` |
| Audio input + output | **PASS** | 16k PCM streamed at 20 ms pacing; transcription and 24 kHz spoken reply received |
| Screen-frame understanding | **PASS** | Top fixture JPEG + “Read the Build ID…” → text `4821`, 105,903 bytes output audio; `vision_duration_ms: 2000` |
| Screen + tool calling | **PASS** | Voice prompt to find Save and call `mark` → `mark {x:396,y:393,label:"Save"}`; tool result accepted; model auto-continued with final text + audio |
| Parallel tool calls | **PASS** | One `response.function_call_arguments.done` event with `mark` + `ping`; both results sent in one `conversation.item.create`; final reply + 94,212 bytes audio |
| Multi-frame updates in one session | **PASS** | Top frame → `4821`; bottom frame → `Launch`; Issues frame → `Issues` |
| Programmatic interrupt + follow-up | **PASS (with caveat)** | `response.cancel` → `response.canceled` in 42–57 ms; clean prompts recovered with “Recovered” + ~48 KB audio in 2/2 runs |
| Natural barge-in (new audio while model speaks) | **PARTIAL** | Server auto-cancelled the active response, but overlapping audio/ASR timing needs client-side gating |
| `session.close` → `session.closed` | **PASS** | Normal close returned `session.closed`; closing while audio is still streaming can return `55000000 the stream is done` |
| **Pure text input** | **NOT SUPPORTED** | `response.create` → `45000000 unknown event name:response.create`; `conversation.item.create` user `input_text` does not trigger a response, even with silence + `input_audio_buffer.commit` |

## Protocol findings

### Session, audio and close

- `session.create` uses `session.model = "1.3.0.0"` for SeedRealtime 1.0. The voice-only Seeduplex model is a different endpoint/model (`/api/v3/duplex/realtime/dialogue`, `1.2.6.1`) and should not be mixed with the video model.
- The server is audio/VAD driven: replies are produced after audio is committed or server VAD detects end of speech. Text is not a turn trigger.
- Requesting `audio.output.format.type = "pcm_s16le"` yields 16-bit 24 kHz PCM; `pcm` is a wider format on ByteDance's protocol and should not be assumed to be 16-bit.
- Close sequence: finish sending audio, let the active turn complete, send `{"type":"session.close"}`, then wait for `session.closed` before closing the WebSocket. Sending `session.close` while the audio stream is still active produced an error event `55000000 rpc error: code = 13 desc = the stream is done`.

### Video frames

- Frames are uploaded as independent JSON events:

```json
{
  "type": "input_image_buffer.append",
  "event_id": "img_1",
  "frame_id": "img_1",
  "image": "<base64 JPEG>"
}
```

- Fixture JPEGs of 1280×758 at roughly 30–54 KB were accepted. The response usage reported `vision_duration_ms: 2000`, confirming the image was consumed.
- Documented limits: ≤ 2 FPS, short side ~720p, JPEG quality ~75, roughly ≤ 100 KB per frame. Frames above 2 FPS are silently dropped by the gateway.
- Frames update between turns in the same session: sending a new top/bottom/Issues frame changed the model's answer in the next turn.
- The probe intentionally overlapped a new turn with an unfinished one and observed extra server `response.canceled` events and intermediate replies; a production adapter should wait for `response.done` / audio completion before starting the next frame+audio turn.

### Tool calling

- Tools are declared in `session.tools` with standard JSON Schema (`type: "function"`, `name`, `description`, `parameters`). Documentation notes `session.update` replaces the tools array wholesale.
- Downlink event shape:

```json
{
  "type": "response.function_call_arguments.done",
  "items": [
    {
      "call_id": "1ff41ccf-...",
      "name": "mark",
      "arguments": "{\"label\":\"Save\",\"x\":396,\"y\":393}"
    }
  ]
}
```

- Tool results are returned with `conversation.item.create`:

```json
{
  "type": "conversation.item.create",
  "items": [
    {
      "call_id": "1ff41ccf-...",
      "role": "tool",
      "content": [
        { "type": "input_text", "text": "{\"ok\":true}" }
      ]
    }
  ]
}
```

- After all matching tool results are sent, the model continues generation automatically. No `response.create` event exists in this protocol.
- Parallel calls arrive as multiple `items` in one `response.function_call_arguments.done`; all `call_id` results can be sent together in one `conversation.item.create` call.
- In the screen + tool probe, the model located the Save button and produced normalized coordinates `x=396, y=393` (the button center is around `x=406, y=396`), then answered that the marker was placed after the tool result was returned.

### Interruption and recovery

- `{"type":"response.cancel"}` produces `response.canceled`. Confirmation latency in probes was **42–57 ms** (observed 42, 43, 48, 50, 52, 55, 56, 57 ms).
- The server does **not** send `response.done` immediately on cancel. After the next user audio is sent, a late `response.done` from the old response can arrive before the new `response.created`; adapters should filter events by `question_id`/`response_id`.
- With clean single-sentence prompts (“Tell me a long story about a robot in the ocean.” / “Count slowly from one to thirty.”), cancel followed by “Reply with the single word: recovered.” returned `Recovered` / `Recovered.` plus ~48 KB of audio in 2/2 runs.
- A caveat: when the first prompt explicitly said “keep talking until I stop you”, the next turn after cancel resumed the old counting task (“29” / “Fifteen”) in 2 attempts instead of answering the new prompt. Do not rely on `response.cancel` alone to clear a strongly primed continuous-output task.
- Natural barge-in by sending new audio while the model was speaking caused the server to emit `response.canceled` and start a new response, but the overlapping audio produced partial ASR text (`Reply with the sing.`) in the probe. Client-side gating of the outgoing stream is required for reliable voice barge-in.

### Text input limitation

Three text-input attempts were made:

1. `conversation.item.create` with a user `input_text` item: no response.
2. Same item plus `{"type":"response.create"}`: server error `{"code":"45000000","message":"unknown event name:response.create","type":"Bad Request"}`.
3. Same item plus a 20 ms silent audio frame and `input_audio_buffer.commit`: `input_audio_buffer.committed` arrived, but the model did not respond.

`conversation.item.create` is documented for history injection (user/assistant pairs) and tool results, not for triggering a turn. **Pure text turns are not supported by this protocol as tested.** For iCode Dive's typed Dive Bar input, either synthesize the text to 16 kHz audio (TTS bridge) or keep typed turns on a text-capable provider such as Qwen-Omni-Realtime.

## Fit for iCode Dive

- Strong candidate for a **voice-first** realtime provider: full-duplex audio, screen-frame input, function calling and parallel tool calls all worked with the real API.
- `live.Adapter` mapping would use: `SendAudio` → `input_audio_buffer.append`; `SendFrame` → `input_image_buffer.append`; `SendText` → unsupported without a TTS bridge; `SendToolResult` → `conversation.item.create` (`role: "tool"`, matched `call_id`); `Interrupt` → `response.cancel`; `Close` → `session.close` → wait `session.closed`.
- Capabilities for a Doubao adapter: WebSocket, 16 kHz audio input, 24 kHz audio output, frames mode, MaxFPS 2, tool calling, server VAD.
- The existing 16-task Qwen suite has not been run against Doubao yet. A fair comparison needs audio versions of the text tasks or a decision to evaluate only the voice subset (text input is the main blocker).

## Limitations of this probe

- Ad-hoc protocol probes, not the formal 16-task fixture suite; no ambiguity/noise/Mandarin/scorecard comparison yet.
- Fixture images and audio came from deterministic local files; this was not a real desktop run.
- All probes were run once or twice on 17 Dec 2026 against the live API; model behavior can vary across runs.
- The API key used during testing was not written to the repository or this report; temporary local credential handling was deleted after the probes. Rotate any key that was shared outside the local environment.
