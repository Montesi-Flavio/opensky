# Realtime 模型概念整理

本文梳理“Realtime 模型”这一类模型的基本概念、工作方式、协议机制、能力分层和工程坑，作为 iCode Dive 选型与实现的共同背景。具体厂商/模型清单见 [realtime-models.md](realtime-models.md)，iCode Dive 的会话架构见 [realtime-design.md](realtime-design.md)。

## 1. 一句话定义

> **Realtime 模型**是一类通过持久连接持续接收音频（以及可选的画面、文字）流，原生理解音频并低延迟地直接输出语音、文字或工具调用的多模态模型。

它解决的不是“把语音转成文字再调用聊天模型”，而是让模型直接参与实时对话：

```text
麦克风音频流 ─┐
画面帧       ─┼─→ Realtime 模型 ─→ 音频流 / 文本 / 工具调用
文字输入     ─┘
```

对 iCode Dive 来说，Realtime 模型是会话里的“耳朵、眼睛、嘴巴和决策者”；Go sidecar 是负责工具执行、策略、审批和记录的身体与神经系统。

## 2. 术语边界

| 术语 | 含义 | 注意事项 |
|---|---|---|
| **Realtime 模型** | 原生流式音频交互模型，支持实时输入/输出、会话状态和打断 | 不是所有支持音频的模型都是 Realtime |
| **Omni 模型** | 任意模态输入、任意模态输出（文本/图像/音频/视频） | Omni 可以是普通 Chat 模型，不一定是 Realtime |
| **Native audio / Speech-to-speech** | 模型直接理解音频并直接生成语音，不经过 ASR 文本瓶颈 | 与级联 ASR→LLM→TTS 相对 |
| **Streaming（流式）** | 输入输出按增量小块传输 | 流式不等于全双工 |
| **Full-duplex（全双工）** | 模型说话时仍能听，用户可随时打断（barge-in） | 通常需要 VAD、回声消除和播放控制配合 |
| **Realtime API** | 暴露 Realtime 模型的传输与事件协议（WebSocket / WebRTC） | 是接口，不是模型本身 |
| **VAD** | Voice Activity Detection，判断用户何时开始/停止说话 | 分服务端 VAD 与客户端/手动模式 |
| **Turn / Commit** | 一次“用户发言回合”的边界；commit 后缓冲区内容成为用户消息 | 不同厂商细节不同 |
| **Barge-in** | 用户打断模型当前输出 | 需要客户端停止播放并通知模型取消 |
| **Transcript** | 音频对应的文字转写（输入和输出各一份） | 转写适合显示/审计，不等于模型实际“内部语言” |

容易混淆的例子：

- **Qwen-Omni-Realtime**：Realtime 模型 ✅
- **Gemini Live**：Realtime 模型 ✅
- **OpenAI Realtime / GPT-Realtime**：Realtime 模型 ✅
- **Qwen3.8-Omni-Flash 的普通 Chat Completions 形态**：Omni 模型，但不是 Realtime ❌
- **Whisper + 文本大模型 + TTS**：级联语音方案，不是 Realtime 模型 ❌

## 3. 和传统语音助手的本质区别

### 3.1 级联方案

```text
麦克风 → ASR 识别 → 转写文本 → 文本 LLM → 回复文本 → TTS 合成 → 喇叭
```

特点：

- 每一段都是独立推理，延迟串联叠加
- 模型只拿到 ASR 转写文本，丢失语气、停顿、情绪、背景音
- 错误逐级放大：识别错一个字，后面全错
- 难以自然打断，通常必须等模型说完
- 需要分别维护 ASR、LLM、TTS 三套配置与计费

### 3.2 原生 Realtime 方案

```text
音频流 / 图片帧 / 文字 → 多模态主干模型 → 音频 / 文字 / 工具调用
```

特点：

- 音频直接进入模型，语气、语速、情绪等信息得以保留
- 音频增量输出，首响应延迟一般明显更低
- 原生支持回合检测与打断
- 可以在同一会话中混合处理语音、画面和工具调用
- 同一个模型同时承担感知、对话和决策

### 3.3 对比

| 维度 | 级联 ASR→LLM→TTS | 原生 Realtime |
|---|---|---|
| 延迟 | 高，多段叠加 | 低 |
| 声音理解 | 只理解转写文本 | 直接理解音频与副语言信息 |
| 打断 / 全双工 | 很难 | 原生支持 |
| 文本/复杂规划能力 | 强，文本 LLM 成熟 | 通常弱一些 |
| 可控性与可调试性 | 高 | 较低，协议与状态复杂 |
| 多模态 | 需要额外拼接 | 音频/图/文/视频统一处理 |
| 成本 | 多家分别计费 | 按音频/token 计费，长会话较贵 |
| 工程复杂度 | 服务多 | 单一模型，但事件协议细节多 |

## 4. 模型内部大致如何工作

Realtime 模型并不是在内部偷偷跑 Whisper + TTS，而是把音频作为模型的原生输入输出模态：

1. **音频编码**：连续波形被切成小帧（常见 20 ms 一帧），再编码为音频 token 或特征表示
2. **多模态主干（Transformer）**：音频 token、图像 token、文字 token 进入同一个上下文，统一建模
3. **音频解码/声码器**：模型生成的音频 token 还原为 PCM 波形（常见 24 kHz 输出）
4. **工具决策**：模型在生成过程中发出结构化 tool call，等待客户端回传结果后继续
5. **会话状态**：上下文在服务端持续累积，包含音频 token、图片 token、文字和工具结果

### 4.1 音频格式的直观数字

常见约定：

- 输入：16 kHz、单声道、PCM16
- 输出：24 kHz、单声道、PCM16
- 20 ms 输入帧 = 16,000 × 0.02 × 2 字节 = **640 字节**
- 1 秒输入约 32 KB；1 秒输出约 48 KB

不同厂商会允许/使用不同采样率、压缩格式（如 Opus）或传输方式（WebSocket JSON base64 / WebRTC 二进制轨）。

### 4.2 Token 与上下文

- 1 秒音频通常会编码成几十个音频 token（不同模型编码率不同）
- 图片也会消耗视觉 token；分辨率越高耗用越多
- 音频、图片、文字、工具结果都进入上下文窗口
- 会话越长，上下文越大、成本越高，最终触发截断或时长上限
- 因此 harness 一般只持久化文字事件和少量关键帧，而不是无限保存原始音频

## 5. 一次 Realtime 会话的生命周期

Realtime 会话建立在持久连接上（通常 WebSocket，也有 WebRTC）：

```text
1. 建立连接
2. 握手/配置（session.update）
3. 持续输入：音频帧 / 图片帧 / 文字 / 工具结果
4. 持续输出：文字 delta / 音频 delta / tool_call / turn_end / usage / error
5. 结束：停止 / 超时 / 错误
```

### 5.1 配置阶段

`session.update` 一般会设置：

- 系统指令（instructions / system prompt）
- 可用工具定义（tools / function declarations）
- 输出模态（如 `["text"]` 或 `["text", "audio"]`）
- 音色（voice）
- 输入/输出音频格式
- 回合检测模式（`server_vad`、`semantic_vad`、`manual` 等）
- 其他能力开关（转写、视频聚合、搜索/MCP 等）

握手成功（如 `session.updated`）后才能发送输入，这是很多协议错误的原因之一。

### 5.2 输入与输出事件

典型客户端 → 服务端事件：

- `input_audio_buffer.append`：追加一段音频（base64 PCM16）
- `input_audio_buffer.commit`：手动提交音频回合
- `input_image_buffer.append`：追加图片到图片缓冲区（部分厂商）
- `conversation.item.create`：创建文字消息或 `function_call_output`
- `response.create`：请求模型开始生成回复
- `response.cancel`：打断/取消当前回复

典型服务端 → 客户端事件：

- `session.created` / `session.updated`
- `input_audio_buffer.speech_started` / `speech_stopped` / `committed`
- `conversation.item.input_audio_transcription.*`
- `response.created` / `response.done`
- `response.text.delta` / `response.audio.delta` / `response.audio_transcript.delta`
- `response.function_call_arguments.delta` / `.done`
- `error`、`usage`

不同厂商的事件名不同，但语义基本对应：**输入缓冲状态、回合、回复流、工具调用、错误和用量**。这就是 iCode Dive 需要 provider adapter 的原因。

## 6. 关键机制详解

### 6.1 VAD 与回合检测

- **server_vad**：服务端判断用户语音开始/结束，自动 commit 成用户消息并触发模型回复
- **semantic_vad**：不仅看静音时长，还结合语义判断一句话是否说完（并非所有厂商支持）
- **manual**：客户端显式发送 commit / response.create，适合按键说话、纯文字输入、精确控制回合
- **静音等待/endpointing**：太短容易截断用户思考，太长交互变慢
- **回声问题**：外放时模型自己的语音会被麦克风再次采集，需要回声消除（AEC）或建议戴耳机

### 6.2 音频缓冲、图片缓冲与 commit

这是 Realtime 协议里最容易踩坑的部分：

- 音频通常进入输入音频缓冲区；`commit` 后会生成一个用户消息 item 并清空/消费缓冲区
- 部分模型（典型如 Qwen-Omni-Realtime）的图片不是独立消息，而是通过 `input_image_buffer.append` 追加到**音频时间线**上
- 图片缓冲区和音频缓冲区一起被 `commit` 提交
- 因此这类模型要求：发图前当前缓冲区里必须有音频；VAD 自动 commit 后如果还要继续发图，需要重新补音频
- 纯文字输入 + 图片时，如果协议只支持 audio+image buffer，就需要 manual commit 流程，或者使用支持 message item 中直接带图的厂商

### 6.3 工具调用循环

Realtime 模型的 tool calling 与文本模型语义相同，只是发生在流式会话中：

```text
模型输出 function_call (call_id, name, arguments)
        ↓
harness 执行策略、审批、桌面操作
        ↓
客户端发送 function_call_output (call_id, result)
        ↓
模型继续同一回合（可继续调用工具/语音回复）
```

注意点：

- 模型经常在工具调用前只看到文字结果，需要 harness 主动把最新截图再喂回去
- 多步 computer-use 容易出现重复点击、错误坐标、无变化重试，需要 loop guard 和清晰错误反馈
- 不同厂商的参数/事件格式、工具结果回传方式、是否支持并行工具调用都不同

### 6.4 图片/画面输入

有两种常见模式：

- **实时媒体输入**：通过视频轨或 realtime input 持续发送图片/视频帧（如 Gemini Live）
- **图片缓冲区**：通过 `input_image_buffer.append` 把图片挂到音频时间线（如 Qwen-Omni-Realtime）

工程上通常限制：

- 1 FPS 左右（更高帧率收益低、token 成本高）
- 720p 左右分辨率，JPEG 压缩
- 只捕获活动窗口，且排除应用自己的 UI（Dive Bar / Console / Overlay / Pill）
- 画面尽量作为“当前回合的上下文”发送，而不是无限堆积

### 6.5 中断（Interrupt）与播放控制

原生 Realtime 支持打断，但客户端也必须配合：

- 收到用户打断/点击 Interrupt 时停止本地音频播放队列
- 向服务端发送取消/截断事件
- 清空或丢弃当前回复的剩余音频 delta
- 处理网络抖动时的音频排队，避免延迟越积越大

### 6.6 上下文、转写与持久化

- 服务端会话上下文包含历史音频/图片/文字 item，长会话会触发上限或成本增长
- transcript 是给人和审计看的文字副本，简化了 UI 与历史记录
- **原始音频默认不保存**；iCode Dive 只保存事件日志 `run.json` / `journal.jsonl` 和关键帧
- 回放历史时没有原始音频，只有文本和事件（除非产品明确要存音频）

## 7. 能力分层与模型路线

### 7.1 按能力层级

- **L1：原生实时音视频**：音频 + 画面流式输入，语音/文字输出，可打断，可工具调用  
  例：Qwen-Omni-Realtime、Gemini Live、OpenAI Realtime、Doubao Seed Realtime
- **L2：实时音频，图片单独输入**：音频实时，图像作为独立 item/帧  
- **L3：非实时 Omni 对话模型**：可传一段音频/图片并返回文本/音频，但不是持续流式会话  
  例：Qwen3.8-Omni-Flash、Qwen3.5-Omni 的普通 Chat Completions 形态
- **L4：纯 ASR / TTS**：只做识别或语音合成  
  例：Whisper、各类语音识别/合成服务

### 7.2 主流厂商路线

详细官方来源矩阵见 [realtime-models.md](realtime-models.md)。当前常见选项：

| 模型 / 平台 | 接入形态 | 输入 | 输出 | 特点 |
|---|---|---|---|---|
| **Qwen-Omni-Realtime**（阿里云百炼） | WebSocket，需 Workspace ID + API Key | 16 kHz PCM、图片帧、文字 | 文字、24 kHz PCM、工具调用 | 中文场景强；图像走 audio 时间线 + commit |
| **Gemini Live**（Google） | WebSocket，API Key | 音频、图片/视频帧、文字 | 音频（`AUDIO`）、文字、工具调用 | 多模态均衡，输入输出项较直接 |
| **OpenAI Realtime / GPT-Realtime** | WebSocket / WebRTC | 音频、图片、文字 | 音频、文字、工具调用 | 原生 speech-to-speech 代表，WebRTC 生态成熟 |
| **Doubao Seed Realtime**（字节） | WebSocket | 16 kHz PCM、图片帧（≤2 FPS） | PCM、文字、工具调用 | 国内低延迟实时对话 |
| **StepFun realtime** | WebSocket | 音频、文字 | 文字 + 音频 | 国内实时语音模型 |
| **本地开源候选** | 自托管 | 音频/视频 | 文字/音频 | MiniCPM-o、Qwen3-Omni 等，需要 GPU 与自建推理 |

## 8. 工程难点与常见故障

| 现象 | 底层原因 | 解决方向 |
|---|---|---|
| 模型“瞎点”/答非所问 | 没有把屏幕帧发送给模型，或屏幕共享关闭 | 明确开关、默认开启、每次 observe/动作后回传最新帧 |
| `append image before append audio` | 图像缓冲区为空/已 commit，仍发图片 | 保证当前缓冲区有音频（如发图前补静音）、跟踪 commit |
| VAD 后协议报错 | 服务端自动 commit 清空缓冲区 | 跟踪 `input_audio_buffer.committed` 状态，或切 manual 模式 |
| 纯文字带图无效 | 该厂商图片只能随音频缓冲 commit | 用 manual commit 流程，或选支持 message 内图片的厂商 |
| 模型重复点击 | 工具循环缺少反馈或模型规划弱 | loop guard、每步截图回传、清晰错误提示 |
| 模型自问自答/无法打断 | 回声消除不足、未取消音频队列 | AEC、耳机提示、打断时停止播放并 cancel response |
| 长会话变慢/贵/断 | 音频与图片 token 填满上下文 | 限制会话时长、控制帧率/分辨率、压缩历史 |
| 延迟高 | VAD 静音等待 + 网络 + 首包音频生成 | 调 VAD 参数、就近区域、减少图片分辨率、流式播放 |

## 9. 如何评估一个 Realtime 模型

选型时不要只看“支不支持实时”，建议按这几个维度实测：

1. **延迟**：首字/首音频延迟（TTFA）、打断响应延迟
2. **语音质量**：自然度、音色、情感、语速、中文/多语言表现
3. **听觉理解**：口音、噪声、远场、多人声、长句
4. **视觉 grounding**：看屏幕能否准确理解并定位 UI 元素
5. **工具调用**：工具选择准确率、参数正确率、多步任务成功率、重复失败率
6. **协议能力**：VAD/手动模式、图像/视频输入方式、转写、打断、用量返回
7. **上下文与成本**：最大时长、上下文限制、音频/图片计费、并发限制
8. **接入与合规**：地区可用性、Workspace/Key 申请、网络稳定性、数据流向

## 10. iCode Dive 中的对应实现

```text
Dive Bar (React)
  ├─ 单悬浮球 + 临时状态气泡 + 右键菜单
  ├─ 麦克风 AudioWorklet → 16 kHz PCM16 帧
  └─ WebAudio 播放 24 kHz 音频
            │ JSON-RPC over NDJSON stdio
            ▼
Go sidecar
  ├─ internal/live/manager      会话管理、事件分发
  ├─ internal/live/providers    qwen / gemini / mock 适配器
  ├─ internal/live/frame_scheduler 活动窗口抓帧 + JPEG 编码 + 发帧
  ├─ internal/live/tool_bridge  工具调用 → policy → 审批 → 执行 → 回传
  └─ internal/live/runtime      run.json / journal.jsonl 记录
            │
            ▼
Realtime 模型（Qwen-Omni-Realtime / Gemini Live / Mock）
```

核心原则：

- **Realtime 模型负责**：听、看、说、决定调用什么工具
- **sidecar 负责**：工具执行、策略、审批、协议适配、画面调度、审计和回放
- **Electron 负责**：采集、播放、Dive Bar / Console / Overlay / Confirm Pill

## 11. 参考

- [Realtime 模型矩阵（官方来源核对）](realtime-models.md)
- [Live / Realtime 模式设计](realtime-design.md)
- [架构](architecture.md)
- [Sidecar 协议](protocol.md)
- [Qwen-Omni-Realtime 客户端事件](https://www.alibabacloud.com/help/en/model-studio/client-events)
- [Qwen-Omni-Realtime 访问指南](https://help.aliyun.com/zh/model-studio/omni-realtime-websocket-access)
- [Gemini Live API](https://ai.google.dev/gemini-api/docs/live)
