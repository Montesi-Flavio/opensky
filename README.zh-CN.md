<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

<p align="center">
  <img src="assets/branding/orb-banner.png" alt="iCode Dive——一句话，Dive 搞定。语音优先的 computer-use harness，以及给 coding agents 用的 Orb。" width="100%" />
</p>

<h1 align="center">一句话，Dive 搞定。</h1>

<p align="center">
  <strong>用嘴控制桌面和你的 coding agents——每次操作先过策略、在你眼前确认，全程可查、可回放。</strong><br/>
  iCode Dive 是 OpenAI Skydive 的开源替代：语音优先的 computer-use harness。它把语音转写成文字，交给回合制规划模型判断下一步，按你的策略检查动作，合成语音回复，并把确认后的 Prompt 和视觉上下文交给 Claude Code、Codex、Gemini CLI、Cursor 等 coding agent。
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/releases/latest/download/iCode-Dive-win-x64-setup.exe"><img alt="下载 Windows 版" src="https://img.shields.io/badge/%E4%B8%8B%E8%BD%BD-Windows%20x64-0078D4?style=for-the-badge&logo=windows&logoColor=white"></a>
  <a href="https://github.com/icodehq/icode-dive/releases/latest/download/iCode-Dive-mac-arm64.dmg"><img alt="下载 macOS 版" src="https://img.shields.io/badge/%E4%B8%8B%E8%BD%BD-macOS%20arm64-111111?style=for-the-badge&logo=apple&logoColor=white"></a>
  <a href="https://github.com/icodehq/icode-dive/releases/latest/download/iCode-Dive-linux-x64.AppImage"><img alt="下载 Linux 版" src="https://img.shields.io/badge/%E4%B8%8B%E8%BD%BD-Linux%20x64-FCC624?style=for-the-badge&logo=linux&logoColor=black"></a>
  <a href="#快速开始"><img alt="快速开始" src="https://img.shields.io/badge/%E5%BF%AB%E9%80%9F%E5%BC%80%E5%A7%8B-3%20%E5%88%86%E9%92%9F-08C?style=for-the-badge"></a>
</p>

<p align="center">
  <sub>直接下载：Windows x64（NSIS）、macOS arm64（DMG；<a href="https://github.com/icodehq/icode-dive/releases/latest/download/iCode-Dive-mac-x64.dmg">Intel x64</a>）、Linux x64（AppImage）。默认未签名，首次启动会提示——见 <a href="#安装">安装</a>；直链失效时请用 <a href="https://github.com/icodehq/icode-dive/releases/latest">GitHub Releases</a>。</sub>
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/icodehq/icode-dive?style=flat&color=08C"></a>
  <a href="LICENSE"><img alt="许可证：Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-08C?style=flat"></a>
  <img alt="平台：Windows、macOS、Linux" src="https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux-08C?style=flat">
  <img alt="遥测：无" src="https://img.shields.io/badge/telemetry-none-08C?style=flat">
  <img alt="版本：v0.5.13" src="https://img.shields.io/badge/version-v0.5.13-08C?style=flat">
</p>

## 快速开始

1. **下载并安装**：[Windows、macOS 或 Linux 最新构建](https://github.com/icodehq/icode-dive/releases/latest)。默认未签名，首次启动会提示；按需允许屏幕录制和无障碍权限。
2. **选择语音模式并连接模型**：首次启动的 Onboarding 会让你选择语音模式并填写对应配置。**Agent 模式（默认）** 使用 MiniMax API key 和 Base URL（中国站 `https://api.minimaxi.com/v1`，国际站 `https://api.minimax.io/v1`），驱动回合制 planner（`MiniMax-M4`）、语音转写（`asr-1.0`）和语音合成；**实时模式（可选）** 使用 Qwen-Omni-Realtime 或 Gemini Live。API key 保存在系统安全存储中，只会传给本地 sidecar。之后可在 设置 → 模型 中切换模式。模型支持与限制见[模型策略](#model-policy)。
3. **说出需求**：按 `Ctrl+Shift+Space`（macOS 为 `⌘+Shift+Space`），说话，用语音或目标旁的 Confirm Pill 批准/拒绝。打开 Console 查看可读步骤、原始事件、JSONL 和只读回放。

使用 Claude Code、Codex 或其他 agent？把 [`skills/icode-dive/SKILL.md`](skills/icode-dive/SKILL.md) 指给它获取安装说明。

然后试试给 coding agents 的 Orb：保持报错窗口在最前，说“把这个报错修一下”，确认它整理的 Prompt 和捕获的视觉上下文，再语音确认，交给 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode 或 Pi 在结构化 headless session 中执行。

<h2 id="demo">看真实运行演示</h2>

<p align="center">
  <a href="docs/assets/demo/icode-dive-orb-real-demo.mp4">
    <img src="docs/assets/demo/orb-agent-preview.gif" alt="真实 iCode Dive 运行：Qwen-Omni-Realtime 生成 Handoff 卡片，Claude Code 修复 HUD，预览自动更新" width="960" />
  </a>
</p>
<p align="center">
  <sub>真实 Qwen-Omni-Realtime → Handoff 卡片 → Claude Code 运行，Studio 为演示项目（使用 live.text 文字输入；旁白为后期添加）。<br/>
  <a href="docs/assets/demo/icode-dive-orb-real-demo.mp4">观看 37 秒带旁白视频（MP4）</a> &nbsp;·&nbsp; <a href="https://icodehq.github.io/icode-dive/zh/preview/dive-orb.html">体验 Orb 原型</a>。</sub>
</p>

<a id="model-policy"></a>
## 模型策略：只有顶级 computer-use 模型才能作为 planner

**电脑操作仍然受模型能力限制。** 今天最强的 computer-use 模型是**回合制（turn-based）模型，而不是 realtime 语音模型**，而且即使它们也需要 harness 才能可靠工作：

- **OSWorld 2.1**（2026 年 12 月；回合制、partial credit、多为厂商自报）：Claude Opus 5.5 81.8%、Claude Fable 5.1 80.7%、Claude Sonnet 5.5 80.1%、MiniMax M4 80.0%、Kimi K3.1 Pro 79.6%。这些不是 realtime 成绩，也不是严格通过率。
- **DuplexCUA-Bench**（2026 年 12 月；全双工语音 computer use）：API realtime 系统单独使用时，英文 Web 任务完成率只有 **47–52%**，macOS 只有 **11–23%**；Skydive 原生流式界面达到 **78.4%**。
- **我们自己的 16 项任务评估**也说明同样的问题：realtime 模型是很好的眼睛、耳朵和声音，能执行明确的短指令，但不是独立的 planner。

API 模型和 Skydive 原生界面之间的差距，正是 Dive 把 harness 当作产品的一部分、而不是模型外面一层包装的原因。

### 当前 Dive 支持什么

| 角色 | 支持 | 原因 |
|---|---|---|
| 语音 Agent（默认） | **MiniMax M4** planner + **MiniMax ASR 1.0** STT + **MiniMax TTS**，按键说话 | 回合制 plan/act/observe 循环，语音输入与语音回复 |
| 可选实时语音路径 | **Qwen3.8-Omni-Flash-Realtime**（已真实联调）、**Gemini 4 Live**（已接入适配器） | 单会话内低延迟音频、打断、屏幕帧和工具调用 |
| 规划候选 | Claude Opus 5.5、Claude Sonnet 5.5、Kimi K3.1 Pro | 顶级回合制模型；厂商接入会逐步推进，MiniMax M4 是首个已发布 planner |
| Harness | Go sidecar | 活动窗口捕获、无障碍定位、验证、审批、本地 journal |

**我们不宣称“任何模型都能用”。** 弱模型或小模型在真实桌面任务上会失败；只有通过我们自己任务集或同等验证的 planner 模型才会被列为支持。模型排名有日期、依赖平台、多为厂商自报，也不是产品基准——方法和限制见[评估](https://icodehq.github.io/icode-dive/zh/evaluating-realtime-models/)。

**当前版本状态：** 回合制语音 Agent 路径（MiniMax planner/STT/TTS、按键说话、语音审批、Confirm Pill）已实现，并用真实 MiniMax API 完成端到端验证；可选实时路径已实现，并用真实 Qwen-Omni-Realtime 完成联调（Gemini Live 有适配器测试覆盖）。可在 设置 → 模型 → 语音模式 中切换。下一步是接入更多 planner 厂商。

## 核心特性

- **只看活动窗口**：不推流整个桌面；自己的交互界面默认不会进入模型截图。
- **策略在模型之外**：副作用动作经过 dry-run / review / auto 策略、单次与频率限制，以及无变化 / 重复调用 / 重复点击循环保护。
- **审批就在你眼前**：目标锚定的 Confirm Pill 带倒计时、单次审批、超时拒绝，`Esc` ×2 急停，另有透明 Overlay。
- **本地审计与回放**：每次运行本地保存 JSONL 和画面帧；回放只渲染，不重新执行动作。
- **一个声音调度 coding agents**：同一套策略、审批、日志和回放覆盖桌面操作与 12 个 coding agent 的 handoff。
- **Go sidecar + 薄 UI**：运行时逻辑在平台中立的 Go sidecar 中，通过 JSON-RPC 2.0 / NDJSON stdio 通信；Electron 只是可替换的壳。无账号、无遥测、不开放监听端口。

<p align="center">
  <a href="https://icodehq.github.io/icode-dive/zh/"><strong>官网</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/zh/evaluating-realtime-models/"><strong>评估</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/zh/architecture/"><strong>架构</strong></a> &nbsp;·&nbsp;
  <a href="#常见问题"><strong>常见问题</strong></a> &nbsp;·&nbsp;
  <a href="#icode-dive-对比"><strong>对比</strong></a>
</p>

## 什么是 iCode Dive？

**一句话，Dive 搞定。** iCode Dive 是一个开源、语音优先的 computer-use harness：悬浮 Orb、临时状态 caption、按需 Console 工作区、透明目标 Overlay、锚定目标的 Confirm Pill，以及单个 Go sidecar。说一个目标：Dive 转写你的语音，运行回合制 Agent 循环观察活动窗口、调用工具、按策略检查动作、通过 TTS 语音回复，并记录每一步。副作用动作可以要求显式审批、自动执行，或停在 dry-run 计划。你的交互界面默认不会进入模型截图。

**状态：v0.5.13。** 在 设置 → 模型 → 语音模式 中可选择默认的 **Agent** 路径——按键说话 STT（MiniMax `asr-1.0`）→ 回合制 planner（`MiniMax-M4`）与共享工具/策略/审批/验证执行核心 → TTS 播放——或可选的 **Realtime** 路径（Qwen-Omni-Realtime 或 Gemini Live），后者作为独立会话循环保留。Go sidecar 负责桌面 bridge、策略、审批、Confirm Pill、Overlay、本地 journal/历史、coding-agent 编排与 JSON-RPC；Electron 只是薄壳。下载 release 或从源码构建。

**不止是 Skydive 替代品：给 coding agents 用的 Orb。** Dive 看你的屏幕、听你说话，并把“这个”和“那个”对应到 UI。任务落在代码里时，它把模糊口语变成 grounded Prompt，捕获相关视觉上下文——活动窗口、引用的 UI 元素、报错或屏幕状态——把两者摊开给你看，等你语音确认，再把 Prompt 和视觉上下文交给你的 coding agent——Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode 或 Pi——在一个结构化 headless session 里执行。一个 Orb。一个 active session。一份本地 journal。<a href="https://icodehq.github.io/icode-dive/zh/preview/dive-orb.html">体验 Orb 原型</a>。

## 为什么选择 iCode Dive？

**完整的语音优先 computer-use harness。** 按键说话 STT 听你说话，回合制 planner 看活动窗口并驱动工具循环，TTS 语音回复，所有动作都在你的策略下执行——只捕获活动窗口，带 Confirm Pill、Overlay、本地 journal 和回放，Windows、Linux、macOS 跨平台。

**STT 是瞎的。** Claude Code `/voice` 能听见“把这个修一下”，但它看不见报错、按钮，也看不见你正指着的那个窗口。

**realtime computer-use 还扛不起整件事。** Skydive 让 realtime 模型自己干活；Dive 把语音前端（STT/TTS）与回合制 planner + 工具循环分开，运行在共享执行核心之上，realtime 路径作为可选项保留。见[模型策略](#model-policy)。

**coding agents 很强，但被困在终端里。** Dive 给它们一个干净、经过确认、并附带视觉上下文的 handoff，同时不接管它们的循环。

- **语音前端** → 围绕 Agent 循环的 STT + TTS
- **Planner** → 带工具调用与观察的回合制模型
- **Dive computer-use** → 策略与审批下的屏幕操作
- **你的 coding agent** → 规划、工具和代码
- **你** → 批准

<p align="center">
  <img src="assets/screenshots/orb-agent-relationship.png" alt="The Orb is the interface. The agent does the work. 你对 Orb 说话；Orb 捕获屏幕上下文、生成 grounded Prompt、等待语音确认，再把 Prompt 和视觉上下文交给你的 coding agent；你的 coding agent 保持自己的结构化循环。" width="100%" />
</p>
<p align="center">
  <sub>你 ↔ Dive Orb ↔ 你的 coding agent。Dive 捕获视觉上下文并随确认后的 Prompt 一起发送；你的 coding agent 保持自己的循环。</sub>
</p>

- **回合制 Agent 循环 + 语音输入输出。** Dive Bar 录制按键说话音频，MiniMax STT 返回转写，Agent planner（`MiniMax-M4`）通过共享执行核心调用受策略约束的工具，最终回复由 MiniMax TTS 合成。Qwen/Gemini realtime 适配器继续作为独立可选会话循环保留。确定性的 mock realtime provider 让实时路径的开发、测试和打包 smoke 可以离线运行。
- **默认安全。** 只捕获活动窗口。副作用工具经过 dry-run / review / auto 策略、可选审批、操作次数限制、频率限制以及无变化 / 重复调用 / 重复点击循环保护。执行前会做目标区域级新鲜度校验，动作后优先用原始像素验证。运行历史以 JSONL 和画面帧形式保存在本地。
- **可访问性感知的目标。** 平台提供辅助功能树时，`observe` 会返回编号元素表，动作优先使用 `target.element_id`；sidecar 在执行前重读元素并复校验目标区域，归一化坐标和可选视觉 grounding 作为回退。元素 id 只属于当前观测，敏感值不会返回给模型。
- **在你视线所在之处审批。** 审批会在目标旁边弹出 Confirm Pill（没有目标坐标时靠近活动窗口中心），带倒计时环、悬停暂停、`Return`/`Esc` 快捷键，并把焦点还给目标窗口。逐显示器 Overlay 会展示 AI 动作层（光标光环、点击/拖拽/滚动/键盘 HUD、审批框和结果标记），Windows、macOS 和 Linux X11/XWayland 上会平滑移动真实光标。
- **可读、可审计的运行记录。** 结构化事件会聚合成人类可读步骤（`已查看屏幕`、`已点击`、`已输入 "..."`、`已完成 — ...`），包含耗时、输入、结果、原始事件、帧条、Copy log 和 Copy JSONL。历史回放只在渲染层进行，永不执行任何操作。
- **历史回放。** 已保存的会话可以逐步回放，带帧内目标高亮；回放只在渲染层运行，永不执行工具。
- **语音优先的 Agent 循环。** 点击右下角 Dive 悬浮球（或按 `Ctrl+Shift+Space`）开始说话；再点一次即可转写并运行 Agent 回合。Dive 工作时点击可打断，右键打开历史记录、设置和退出。语音由 MiniMax `asr-1.0` 转写，最终回复由 MiniMax TTS 播放，审批也可以语音回答。`Esc` 结束会话。
- **The Orb for coding agents。** 一个声音，同时驱动桌面操作和你的 coding agents。Dive 看你的屏幕，把模糊口语变成 grounded Prompt，捕获相关视觉上下文，把两者在发送前摊开给你看，等你语音确认，再把 Prompt 和视觉上下文交给 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode 或 Pi 的结构化 headless session——沿用和桌面操作相同的策略、审批、journal 和回放。
- **跨平台设计。** 原生桌面 bridge 负责活动窗口捕获、窗口边界、输入和 Per-Monitor DPI 映射。harness、共享执行核心、Agent 循环、工具、策略、语音客户端、实时会话和 RPC 层与平台无关，并在 CI 中于 Linux、Windows 和 macOS 上测试。
- **Agent-native。** Electron 是纯 UI 壳。所有运行时逻辑都在 NDJSON stdio 之上的 JSON-RPC 2.0 sidecar 后面，因此同一个核心可以被 CLI、测试 harness 或其他客户端驱动。
- **无账号、无遥测。** 没有托管服务、分析 SDK、安装 ID 或账号要求。API key 使用操作系统安全存储加密，永不出现在 RPC 或日志中。

### 不止是 Skydive 替代品

| | Skydive | Claude Code `/voice` | Dive |
|---|:---:|:---:|:---:|
| 看得见屏幕 | ✓ | — | ✓ |
| 直接操作你的电脑 | ✓ | — | ✓ |
| 语音优先 | ✓ | ✓ | ✓ |
| 强 coding-agent 循环 | — | ✓ | ✓ |
| 随 Prompt 发送视觉上下文 | — | — | ✓ |
| 编排你的 coding agents | — | — | ✓ |
| 发送前展示最终 Prompt | — | — | ✓ |
| 发送前语音确认 | — | — | ✓ |
| Orb-only 界面 | — | — | ✓ |
| 开源 | — | — | ✓ |

**Skydive 让 realtime 模型自己干活。Dive 把语音前端和工具循环交给更合适的模型，并把视觉上下文一起交给你的 coding agent。**

## 产品导览

### The Orb for coding agents

Orb-only 循环：没有你的明确确认，任何内容都不会发给 coding agent。

1. **对着 Orb 说，顺便指。** 按一下 Orb：“把这个报错修一下，顺便把那个按钮移到右边。”
2. **Dive 看。** Agent planner 读取当前窗口，理解“这个”和“那个”，生成精确 Prompt。
3. **你看到 handoff。** 原话、最终 Prompt、引用的 UI 元素和捕获的视觉上下文全部摊开。
4. **确认。** 说“确认”，或点击 **确认并发送**。发送前可以改，也可以取消。
5. **你的 coding agent 干活。** 它在自己的 headless session 里运行，保持自己的 loop。
6. **Dive 看结果。** Orb 看屏幕，用一句话汇报，并记录到本地 journal。点一下 Orb 可以展开 Plan、Tool calls 和 diff。

<p align="center">
  <img src="assets/screenshots/orb-agent-storyboard.png" alt="The Orb for coding agents — 五步流程：说话指屏幕、看到精确 Prompt、Orb 工作、点开细节、Dive 看屏幕验证" width="100%" />
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-listen.png" alt="说话指屏幕——Orb 看得见界面。" width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-handoff.png" alt="原话、最终 Prompt、视觉上下文，全部摊开。" width="49%" />
</p>
<p align="center">
  <sub>说话指屏幕——Orb 看得见界面。 &nbsp;&nbsp;·&nbsp;&nbsp; 原话、最终 Prompt、视觉上下文，全部摊开。</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-handoff-detail.png" alt="确认之前，什么都不会发给 coding agent。" width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-edit.png" alt="发送前改 Prompt 或取消 handoff。" width="49%" />
</p>
<p align="center">
  <sub>确认之前，什么都不会发给 coding agent。 &nbsp;&nbsp;·&nbsp;&nbsp; 发送前改 Prompt 或取消 handoff。</sub>
</p>
<p align="center">
  <sub>Handoff 卡片与 Orb 状态取自真实桌面界面，Studio 窗口为演示场景。</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-working.png" alt="一个 Orb 加一条 caption。没有 Console，没有终端。" width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-peek.png" alt="点一下 Orb，看 Plan、Tool calls 和 diff。" width="49%" />
</p>
<p align="center">
  <sub>一个 Orb 加一条 caption。没有 Console，没有终端。 &nbsp;&nbsp;·&nbsp;&nbsp; 点一下 Orb，看 Plan、Tool calls 和 diff。</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-done.png" alt="Dive 看屏幕验证并汇报结果。" width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-done-peek.png" alt="想看结果细节时，再展开。" width="49%" />
</p>
<p align="center">
  <sub>Dive 看屏幕验证并汇报结果。 &nbsp;&nbsp;·&nbsp;&nbsp; 想看结果细节时，再展开。</sub>
</p>

### 设置、审批与 Journal

<p align="center">
  <img src="assets/screenshots/orb-agent-approval.png" alt="Dive 点击之前，目标旁弹出 Confirm Pill。" width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-journal.png" alt="本地 Journal：每个确认过的 Prompt、步骤和结果。" width="49%" />
</p>
<p align="center">
  <sub>Dive 点击之前，目标旁弹出 Confirm Pill。 &nbsp;&nbsp;·&nbsp;&nbsp; 本地 Journal：每个确认过的 Prompt、步骤和结果。</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-menu.png" alt="右键 Orb：开始聆听、历史、设置、退出。" width="49%" />
  &nbsp;
  <img src="assets/screenshots/orb-agent-onboarding.png" alt="首次设置：模型、活动窗口、审批策略。" width="49%" />
</p>
<p align="center">
  <sub>右键 Orb：开始聆听、历史、设置、退出。 &nbsp;&nbsp;·&nbsp;&nbsp; 首次设置：模型、活动窗口、审批策略。</sub>
</p>

<p align="center">
  <img src="assets/screenshots/orb-agent-privacy.png" alt="隐私与捕获：仅活动窗口、内容保护、本地 Journal。" width="49%" />
</p>
<p align="center">
  <sub>隐私与捕获：仅活动窗口、内容保护、本地 Journal。</sub>
</p>

### Harness 阵容

**Dive 通过一套适配器契约编排你的 coding agents：** Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode 和 Pi。不抓终端、不操作 TUI、不用选 harness：同一时间只有一个 active agent，每次发送前都由你确认。

<p align="center">
  <img src="assets/harness/orb-harness-claude-code.png" alt="Claude Code——harness 适配器" width="49%" />
  &nbsp;
  <img src="assets/harness/orb-harness-codex.png" alt="Codex——harness 适配器" width="49%" />
</p>
<p align="center">
  <img src="assets/harness/orb-harness-gemini-cli.png" alt="Gemini CLI——harness 适配器" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-cursor.png" alt="Cursor——harness 适配器" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-github-copilot.png" alt="GitHub Copilot——harness 适配器" width="32%" />
</p>
<p align="center">
  <img src="assets/harness/orb-harness-windsurf.png" alt="Windsurf——harness 适配器" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-cline.png" alt="Cline——harness 适配器" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-amp.png" alt="Amp——harness 适配器" width="32%" />
</p>
<p align="center">
  <img src="assets/harness/orb-harness-qwen-code.png" alt="Qwen Code——harness 适配器" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-goose.png" alt="Goose——harness 适配器" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-opencode.png" alt="OpenCode——harness 适配器" width="32%" />
</p>
<p align="center">
  <img src="assets/harness/orb-harness-pi.png" alt="Pi——harness 适配器" width="32%" />
  &nbsp;
  <img src="assets/harness/orb-harness-more.png" alt="更多即将支持——开放适配器契约" width="32%" />
</p>

<p align="center">
  <sub>Agent 名称与 logo 是各自所有者的商标，仅用于识别。</sub>
</p>

## 功能

### 安全审批与视觉反馈

- **Confirm Pill** — 审批会在目标旁边弹出（默认在下方，空间不足时在上方），没有目标坐标时则锚定活动窗口中心；带倒计时环、悬停暂停、聚焦时 `Return`/`Esc`、超时自动拒绝，以及把焦点还给目标。审批等待期间 Dive 悬浮球变为琥珀色并显示数字角标。
- **Dive Overlay** — 逐显示器的透明点击穿透浮层，展示 AI 动作层（光环/轨迹、点击波纹、拖拽路径、滚动指示器、键盘/输入 HUD、审批框和结果标记）以及模型 `mark` 标签。Windows、macOS 和 Linux X11/XWayland 上会用缓动移动真实光标（含拖拽前滑行；原生 Wayland 降级为静态光环），跨显示器拖拽会在经过的每块屏幕上绘制裁剪后的路径。如果 AI 滑行或拖拽时你动了鼠标，或 Windows 上 AI 输入/按键时你物理敲了键盘，当前动作会安全取消（自动松开按住的键），Overlay 显示琥珀色“已由你接管”暂停标记，模型会收到停下并等待你下一步指令的结果。它从不抢焦点，默认被排除在屏幕捕获之外，并在 Console 打开时隐藏。**Settings → 桌面与桥接 → AI 动作反馈** 可选择跟随系统、完整、精简或关闭。
- **语音或点击审批** — 说“批准”/“拒绝”（Agent 模式下点击悬浮球录音，实时模式下直接说即可），或在 Confirm Pill 上点击允许/拒绝；附带可读的操作摘要和输入预览，不会强制弹出 Console。审批语音不会变成新的 planner 回合，只匹配与当前请求绑定的简短明确短语。任务恢复前，目标窗口会重新获得前台焦点。
- **Dry-run 策略** — `dry-run`、`review` 和 `auto` 模式，支持单次操作限制、频率限制、一次性请求 ID 和循环保护：按动作签名跨中间步骤统计重复的无变化操作，并在用户新一轮说话时重置。动作结果与校验结论保持一致。dry-run 模式保持只读观察可用，同时阻止副作用执行。
- **内容保护** — Dive Bar、Console、Dive Overlay 和 Confirm Pill 默认不会出现在模型截图和屏幕共享捕获中。可在 **Settings → 隐私与日志** 中切换。Onboarding 窗口有意不启用保护，以便在远程桌面中仍能看到设置流程。
- **自动更新** — 打包版本每 6 小时在后台检查 GitHub Releases，并在 **设置 → 关于** 提供 **下载更新** / **重启并安装**（有新版本时主界面也会显示提示条）。发布流程会生成并校验 SHA-512 的 `latest*.yml` 元数据和 macOS 更新 zip；也可以关闭自动检查。

### 历史与回放

- **Replay** — 已保存的会话详情包含仅渲染层的回放，支持暂停/继续/停止以及帧内目标高亮。它不会创建新运行，也不会执行工具。
- **可读会话步骤** — 工具事件聚合成人类可读步骤，带状态徽标、耗时、审批等待时间、可展开的输入/结果/原始事件以及步骤关联的帧预览。

### Console 工作区与设置

- **统一 Console** — 侧边栏支持会话搜索、今天 / 昨天 / 更早分组、已保存历史和内联的“清除历史记录”确认。会话详情展示步骤、Copy log、Copy JSONL、打开运行文件夹和仅渲染层 replay。
- **五个分组 Settings** — 模型、审批与安全、桌面与桥接、隐私与日志、关于。包含加密 API key 状态与移除、提供商卡片与引导设置、未保存分组提示、放弃/保存（保存中 → 重启运行时 → 已保存进度）、AI 动作反馈模式选择以及内容保护开关。
- **Dive Bar、Console 和托盘** — 单实例锁、关闭到托盘并带托盘菜单（显示 Dive Bar / 打开控制台 / 退出），以及会重启 sidecar 的持久化 `settings.json`。Settings 从不保存密钥。

### 语音 Agent 与实时提供商

- **MiniMax M4 planner** — OpenAI 兼容的回合制 planner，支持工具调用、推理历史以及活动窗口截图/无障碍数据。需要配置 MiniMax API key 和 Base URL（中国站 `https://api.minimaxi.com/v1`，国际站 `https://api.minimax.io/v1`）。
- **MiniMax 语音** — `asr-1.0` 转写 WAV 封装的 16 kHz 按键说话音频；TTS 把最终回复合成为 24 kHz PCM 交给 WebAudio 播放。没有单独配置 STT/TTS key 时会回退到 planner key。
- **可选实时路径** — **Qwen-Omni-Realtime**（需要 API key 和 workspace 作用域 Workspace ID）和 **Gemini Live**（需要 API key）继续作为独立实时会话循环保留。
- **Harness 指令与工具** — sidecar 会把共享 harness 提示词、可用工具 schema 和当前策略模式注入每个会话。工具调用仍然经过同一套策略、审批和 journal 路径。

### The Orb for coding agents

- **眼睛 + 规划 + 你的 agent** — Agent planner 读取活动窗口、消解模糊指代，生成精确 Prompt；你选择的 coding agent 保持自己的 loop。
- **附带视觉上下文** — Dive 捕获活动窗口和引用的 UI 元素，随确认后的 Prompt 一起发送，让你的 coding agent 从真实屏幕状态开始工作。
- **Harness 适配器契约** — Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode 和 Pi 共享一套结构化 session 契约。
- **每个 Prompt 都由你确认** — 原话、可编辑的最终 Prompt、捕获的视觉上下文在发送前全部可见；可用语音或按钮确认后发送。
- **Orb-only** — 实时流程里没有 Console；点 Orb 展开 Peek Card，查看 Plan、Tool calls 和 diff。
- **不操作 TUI** — 结构化 headless session，不读终端、不模拟按键。

### 桌面桥接与历史

- **原生桌面 bridge** — 活动窗口捕获、窗口边界、Per-Monitor DPI 坐标映射、鼠标 / 键盘 / 滚动 / 拖拽输入，以及 URL/应用启动。操作只针对观察到的活动窗口；如果活动窗口不匹配，会直接拒绝，而不是点到错误的应用。
- **会话历史** — 每个 Agent 或实时会话都在本地数据目录下写入 `run.json`、`journal.jsonl` 和可选画面帧；Console replay 永不执行工具。

### 语音会话

- **按键说话的 Agent 循环** — 麦克风音频只在录音时通过 AudioWorklet 捕获为 16 kHz 单声道 PCM16，说完后由 MiniMax `asr-1.0` 转写。转写结果运行一个 planner/工具回合；最终回复由 MiniMax TTS 合成并通过 WebAudio 播放。`Interrupt` 和 `Stop` 会立即切断工作或播放。
- **键盘开关聆听** — 在任意应用中按 `Ctrl+Shift+Space`（macOS 上为 `⌘+Shift+Space`）即可开启或停止语音会话，不会抢走目标窗口焦点；`Ctrl+Alt+Space` 仍用于显示并聚焦 Dive Bar。
- **单悬浮球交互** — 点击悬浮球开始会话并录音，再点一次转写并运行；Dive 正在工作时点击可打断。等待审批时，悬浮球会录制简短的批准/拒绝回答。悬停显示提示，右键打开开始/停止聆听、历史记录、设置和退出。可以在设置 → 模型中选择指定麦克风，或保持系统默认。
- **会话记录** — 转写、工具调用、审批事件和错误都会写入本地运行历史；原始音频默认不保存。

### Onboarding 与打包

- **首次运行 Onboarding** — 提供商选择与凭据引导、屏幕共享开关、运行时 / 屏幕捕获 / 麦克风检查、审批策略选择以及启动 Dive Bar 前的摘要。完成后持久化在 `settings.json`；设置 → 关于可重新打开向导。
- **安装包打包** — electron-builder Windows x64 NSIS 安装包会捆绑编译好的 sidecar、图标、`LICENSE` 和 `THIRD_PARTY_NOTICES.md`（不包含 whisper 运行时或模型）。打包后的 smoke 会在上传前检查 sidecar ping、Dive Bar 渲染并截图。默认是未签名构建；配置 `WINDOWS_CSC_LINK` / `WINDOWS_CSC_KEY_PASSWORD` 后，CI 会启用签名和 Authenticode 校验。

## 默认隐私

iCode Dive 没有托管账号服务、分析 SDK 或遥测端点。设置、运行 journal 和画面帧都保存在本地应用数据目录中。

| 路径 | 时机 | 离开本机的数据 | 去向 |
|---|---|---|---|
| **Agent 语音会话** | 语音 Agent 会话进行期间 | 按键说话麦克风音频（STT）；转写文本、活动窗口截图和无障碍数据发给 planner；最终回复文本（TTS） | 你所配置的 MiniMax STT、planner、TTS 端点，受你与 MiniMax 之间的协议约束 |
| **可选 Realtime 会话** | 实时会话进行期间 | 麦克风音频、可选的活动窗口 JPEG 画面帧、文本/工具结果 | 你所配置的实时模型提供商（Qwen / Gemini），受你与该提供商之间的协议约束 |

- API key 使用操作系统安全存储加密保存（Windows DPAPI、macOS Keychain、Linux OS keyring）。它们永远不会写入 `settings.json`、通过 RPC 返回、回显到 UI 或写入日志；主进程只在启动时把解密后的 key 传递给 sidecar 子进程。
- 新安装默认开启活动窗口屏幕共享，可在 Onboarding 或 Settings → 模型 中关闭。iCode Dive 不会流式传输整个桌面；麦克风音频和画面帧只在会话进行期间发送，并且只发往对应阶段配置的提供商。
- `mock` 实时提供商让可选的实时路径可以离线开发和测试。
- 如果隐私行为发生变化，将会是显式选择、默认关闭，并记录在变更日志中。

## 架构

Electron 是纯 UI 壳。所有运行时逻辑都在一个 Go sidecar 进程中。

<p align="center">
  <img src="assets/screenshots/orb-agent-architecture.png" alt="Dive 架构：Electron UI 壳通过 JSON-RPC 2.0 / NDJSON stdio 连接 Go sidecar；sidecar 负责实时会话、handoff 与策略、agent session host、computer-use 工具、本地 journal 与桌面 bridge；你的 coding agent 在结构化 headless session 里保持自己的循环。" width="100%" />
</p>
<p align="center">
  <sub>v0.5.13 运行时：默认语音 Agent 路径，加上可选的实时会话路径。下方为 sidecar 组件结构。</sub>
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
│  planner          MiniMax-M4 (turn-based)    │
│  speech           MiniMax asr-1.0 + TTS      │
│  execution core   tool call → policy →       │
│                   approve → execute → verify │
│  optional realtime Qwen-Omni-Realtime,       │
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

### 会话如何运行

1. **启动** — 点击 Dive Bar 悬浮球或按 `Ctrl`/`Cmd`+`Shift`+`Space`。Agent 模式下 Electron 调用 `agent.start`，sidecar 使用共享 harness 指令、工具 schema 和当前策略模式创建 Agent 会话；实时模式下 Electron 改为调用 `live.start`，打开配置的实时模型提供商会话。
2. **说话** — AudioWorklet 只在录音时捕获 16 kHz 单声道 PCM16，并通过 `agent.audio` 上传。再点一次调用 `agent.audio.commit`；sidecar 转写缓冲语音并把转写结果作为下一条用户消息提交。
3. **规划与过闸** — planner 发起工具调用，每次调用都经过共享执行核心的策略引擎。审查模式的审批以事件形式下发；UI 弹出 Confirm Pill（无目标坐标时靠近活动窗口中心），并返回一次性的 `confirm.response`。等待审批时也可以用语音回答。
4. **执行** — 共享执行器校验观察结果与过期快照、完成审批和目标定位，发出 `action` 事件驱动 Overlay AI 动作层，然后通过桌面 bridge 执行工具并把 `tool_result` 回传给 Agent 循环；Overlay 展示光标/键盘反馈与最终结果标记。
5. **语音回复与记录** — 最终回复由 TTS 合成并以 `output_audio` 发出给 WebAudio 播放。转写、工具事件、审批和错误写入 `runs/<id>/` 下的统一运行 journal；Console 历史和仅渲染层 replay 读取本地数据。原始音频默认不保存。可选实时路径使用 `live.start`/`live.audio`，共享同一执行核心。

### 安全与信任边界

- 渲染进程运行在 `contextIsolation: true` 和 `nodeIntegration: false` 下；preload 只暴露命名操作。
- sidecar 拥有工具、策略、模型调用、存储和审批；渲染进程不能直接执行工具。
- 审批请求 ID 一次性且有超时；循环保护会阻止重复无变化或重复点击模式。
- 运行文件夹和画面帧读取限制在本地数据目录内；读取或显示前会校验帧路径。
- 内容保护会把应用窗口排除在模型截图和屏幕捕获之外；远程演示的退出是显式选项。
- Overlay 的 AI 操作反馈只用于展示：`live.event` 的 `action` 载荷复用已校验工具调用的坐标、按键与输入文本，只在策略/审批/目标定位通过后发出，不写入 journal，并渲染在可点击穿透、不可聚焦、受内容保护的 Overlay 窗口中。
- sidecar 是本地子进程，通过 stdio 使用 NDJSON，而不是网络服务。

## 安装

从 GitHub Releases 下载 Windows、Linux 或 macOS 的最新发行版。推送匹配的 `v<package.json version>` tag 时，`release.yml` 工作流会构建 Windows NSIS、Linux AppImage 和 macOS DMG（x64/arm64）包；在目标操作系统上本地运行 `npm run package` 会得到相同产物。

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/releases"><img alt="GitHub Releases" src="https://img.shields.io/github/v/release/icodehq/icode-dive?style=flat&color=08C"></a>
  <a href="#从源码构建"><img alt="从源码构建" src="https://img.shields.io/badge/build-from%20source-08C?style=flat"></a>
</p>

未签名的 Windows 和 macOS 构建会在首次启动时警告。配置 `WINDOWS_CSC_LINK` 和 `WINDOWS_CSC_KEY_PASSWORD` 后，CI 会签名并校验 Windows Authenticode。

<details>
<summary><strong>从源码构建</strong></summary>

**要求：** Go 1.26+、Node.js 24+（`.nvmrc` 固定 24）和 Git。打包目标为 Windows（NSIS）、Linux（AppImage）和 macOS（DMG）及其原生系统；Windows 安装包也可以在 WSL2 中构建。

```bash
# 1. Sidecar 测试与 Windows 交叉编译
cd sidecar
go test ./...
GOOS=windows GOARCH=amd64 go build -o bin/icode-dive-sidecar.exe ./cmd/sidecar

# 2. 桌面壳
cd ../desktop
npm install
npm run typecheck
npm run build
npm start

# 3. 平台打包 + 打包后 smoke（在目标 OS 上运行）
cd desktop
npm run package -- --platform <win|linux|mac> --arch <x64|arm64>
# Windows x64: release/iCode-Dive-<version>-win-x64-setup.exe + smoke-bar.png
# Linux x64:   release/iCode-Dive-<version>-linux-x64.AppImage + smoke-bar-linux-x64.png
# macOS:       release/iCode-Dive-<version>-mac-<arch>.dmg + smoke-bar-mac-<arch>.png
# Linux 无头 CI 使用：xvfb-run -a npm run package ...
```

在 WSL 中没有 Windows Go 工具链时，先交叉编译 sidecar，并在打包时跳过重建：

```bash
GOOS=windows GOARCH=amd64 go build -o sidecar/bin/icode-dive-sidecar.exe ./cmd/sidecar
cd desktop
npm run package -- --platform win --arch x64 --skip-build
```

本地 E2E 探测脚本目前不在仓库内，因为它们需要交互式桌面；CI 覆盖单元测试、跨平台构建、桌面构建、打包和打包后 smoke。

</details>

### 模型配置

在 **Onboarding** 或 **Settings → 模型** 中配置模型：

- **语音模式** — `Agent`（默认，MiniMax 按键说话）或 `Realtime`（Qwen/Gemini 连续语音会话）。切换前请停止当前会话；保存设置会重启 sidecar。
- **MiniMax API key** — 默认驱动回合制 planner、STT 和 TTS。使用操作系统安全存储加密保存（`secrets.json` 密文），只传递给 sidecar 进程，永不返回给渲染进程或日志。
- **MiniMax Base URL** — 中国站 `https://api.minimaxi.com/v1`，国际站 `https://api.minimax.io/v1`。API key 与区域绑定。
- **Planner 模型 / TTS 音色** — 默认 `MiniMax-M4` 和 `English_Graceful_Lady`，可在 Settings 调整。
- **可选实时提供商** — 选择 Qwen-Omni-Realtime 或 Gemini Live（提供商列表来自运行中的 sidecar）。Qwen 需要 `ws-...` Workspace ID 和区域（默认北京，可选新加坡）；Gemini 需要 API key。
- **选项** — `朗读回复` 控制语音播放；`让模型查看我的屏幕` 控制发送给 planner/实时提供商的活动窗口画面。
- 全新配置在完成前会显示首次运行 Onboarding；设置 → 关于可重新打开向导。
- **Settings** 把非敏感设置持久化到 `userData/settings.json`，API key 只保存在受操作系统加密保护的存储中，并在保存时重启 sidecar。悬浮球最后拖动到的位置单独保存在 `userData/ui-state.json`。

### CI 与发布

<details>
<summary><strong>工作流细节</strong></summary>

`.github/workflows/ci.yml` 在推送到 `master`、拉取请求、手动触发以及通过 `workflow_call` 由发布工作流调用时运行：

- **Sidecar** — Linux 运行 `go mod tidy -diff`、`gofmt`、`go vet`、`go test -race ./...`、`go build ./cmd/...` 和跨平台 `go vet`；Windows 运行 `go vet`、`go test` 和 `go build`；macOS 运行 x64 和 arm64 的 `-race`。
- **桌面构建** — Linux 运行 `npm ci`、`npm run typecheck`、`npm run build` 并上传产物；Windows 通过 `npm run build:sidecar` 编译 sidecar，校验包并上传。
- **Windows 安装包** — 使用 `npm run package` 构建 NSIS 安装包，运行打包后 smoke 并上传 `windows-installer`（setup exe、blockmap、smoke 截图）。
- **CI gate** — 聚合必需任务，使分支保护只需要一个必需状态检查。

`.github/workflows/release.yml` 在 `v*` tag 或手动触发已有 tag 时运行：检查 tag 是否匹配 `desktop/package.json`，通过 `workflow_call` 调用 `ci.yml`，下载安装包产物并发布 GitHub Release（带连字符的版本为 prerelease）。

Dependabot 每周检查 npm（`desktop`）、Go（`sidecar`）和 GitHub Actions。

</details>

## 仓库结构

```text
sidecar/        Go 运行时、Agent harness、planner/语音客户端、桌面桥接、工具、策略和历史
desktop/        Electron + React + TypeScript UI 壳、preload bridge 与 electron-builder 打包
assets/         Logo、品牌素材与 README 截图
.github/        CI、发布工作流、Dependabot 和 PR 模板
```

<details>
<summary><strong>Sidecar 与桌面内部结构</strong></summary>

- `sidecar/internal/agent` — 回合制 Agent 会话：消息、planner 调用、工具调用循环和标准化事件。
- `sidecar/internal/planner` — planner 接口和 MiniMax M4 OpenAI 兼容客户端。
- `sidecar/internal/speech` — STT/TTS 接口和 MiniMax `asr-1.0` / T2A 客户端。
- `sidecar/internal/execution` — 共享工具执行器：校验、策略、审批、新鲜度、验证和循环保护。
- `sidecar/internal/session` — 共享事件、状态、用量和错误契约。
- `sidecar/internal/live` — 可选实时会话管理器、提供商适配器、帧调度器、工具 bridge 适配器、运行记录器和 mock 提供商。
- `sidecar/internal/tools` — 观察、坐标操作和终端工具；`policy` 负责模式评估、限制和审批请求。
- `sidecar/internal/service` — Agent 与实时会话生命周期、审批、运行历史和关闭。
- `sidecar/internal/approval` — 受策略约束工具使用的共享审批请求/决策类型。
- `sidecar/internal/model` — 工具调用和工具定义线协议类型。
- `sidecar/internal/desktop` — bridge 接口、缩略图 diff 以及原生/mock 实现。
- `desktop/src/main` — Electron 窗口、sidecar 生命周期、焦点恢复、Confirm Pill、Overlay、设置持久化、IPC 和打包后 smoke。
- `desktop/src/preload` — 主窗口、Dive Bar、Overlay 和 Confirm Pill 的命名 API bridge。
- `desktop/src/renderer` — Console、Dive Bar、Onboarding、Overlay 和 Confirm Pill 的 React 应用；任务详情、步骤和设置的共享组件。
- `desktop/src/shared` — RPC 类型、设置 schema、运行事件聚合、任务日志导出和 overlay/pill 契约。
- `desktop/scripts/package.mjs` — 安装包打包、资源暂存、产物校验和打包后 smoke。

</details>

## 开发

提交改动前：

```bash
cd sidecar
gofmt -l .
go vet ./...
go test -race ./...

cd ../desktop
npm run typecheck
npm run build
```

内部测试与打包开关（不是用户配置；模型协议、端点、API key 和策略都在应用 UI 中配置）：

| 变量 | 用途 |
|---|---|
| `ICODE_DIVE_BRIDGE` | 测试用桌面 bridge 选择：`windows`、`mock` 或 `auto` |
| `ICODE_DIVE_SKIP_ONBOARDING=1` | 对全新配置跳过首次设置窗口 |
| `ICODE_DIVE_SMOKE=1` | 启动时运行打包后 smoke 测试 |
| `ICODE_DIVE_CONFIRM_TIMEOUT_MS` | 测试中覆盖 Confirm Pill 超时（限制在 1s–5m） |

## 路线图

- **UI-4.3 交互打磨** — 原生 Wayland 捕获/输入，以及 Pill/Overlay/Bar 的多显示器布局。
- **签名发布与更新** — 签名 Windows 安装包、更新元数据和公开 release notes。
- **Planner 与语音提供商覆盖** — 更多回合制 planner 厂商，以及跨 MiniMax M4 和后续 planner 的可复现基准。
- **Realtime 提供商覆盖** — 更多实时模型适配器，以及跨 Qwen-Omni-Realtime 和 Gemini Live 的可复现基准。

## 评估快照

### 外部基准背景（2026 年 12 月）

- **OSWorld 2.1 完整集**（回合制、partial credit、多为厂商自报）：Claude Opus 5.5 81.8%、Claude Fable 5.1 80.7%、Claude Sonnet 5.5 80.1%、MiniMax M4 80.0%、Kimi K3.1 Pro 79.6%、GPT-6 Astra 75.8%。多数为厂商自测，严格通过率远低于 partial credit，且这不是 realtime 基准。
- **DuplexCUA-Bench**（arXiv 2612.32416）：英文 Web 最高的 API 系统是 Gemini 4 Live 51.8% 和 Qwen3.8-Omni-Flash-Realtime 47.3%；macOS 最高 API 是 GPT-Live 1.1 Astra 47.8%，Qwen 23.0%，Gemini 11.3%。Skydive 原生界面在单独评估中为 **78.4%**（Web 74.1% / macOS 85.0%）。API 系统只观察无障碍树，因此这不是同条件模型对比。
- 来源：[BenchLM OSWorld 2.1](https://benchlm.ai/benchmarks/osworld-2-1)、[DuplexCUA-Bench](https://arxiv.org/html/2612.32416v1)、[MiniMax M4 技术报告](https://arxiv.org/html/2612.11484)。

<p align="center">
  <strong>为什么只靠 realtime 模型不够。</strong> 今天的 realtime 模型是优秀的眼睛、耳朵和嘴——还不是独立的长链路规划者。我们评测过，数据说的也是同一件事。
</p>

<table align="center">
  <thead>
    <tr>
      <th align="left">能力维度</th>
      <th align="left">Qwen-Omni-Realtime</th>
      <th align="left">Gemini 4 Live</th>
      <th align="left">OpenAI gpt-realtime-2.1</th>
    </tr>
  </thead>
  <tbody>
<tr><td>视觉定位</td><td><strong>6/9（67%）</strong></td><td><strong>6/9（67%）</strong></td><td>待测</td></tr>
<tr><td>多步任务</td><td><strong>6/6（100%）</strong></td><td><strong>5/6（83%）</strong></td><td>待测</td></tr>
<tr><td>屏幕阅读（语音）</td><td><strong>9/9（100%）</strong></td><td><strong>9/9（100%）</strong></td><td>待测</td></tr>
<tr><td>语音定位（英文 / 噪声 / 中文）</td><td><strong>9/9（100%）</strong></td><td><strong>9/9（100%）</strong></td><td>待测</td></tr>
<tr><td>工具调用（语音）</td><td><strong>3/3（100%）</strong></td><td><strong>3/3（100%）</strong></td><td>待测</td></tr>
<tr><td>语音输出</td><td><strong>3/3（100%）</strong></td><td><strong>3/3（100%）</strong></td><td>待测</td></tr>
<tr><td>歧义指令处理（语音）</td><td><strong>8/9（89%）</strong></td><td><strong>7/9（78%）</strong>*</td><td>待测</td></tr>
<tr><td>打断 / 恢复（探测）</td><td><strong>PASS 2/2</strong></td><td><strong>PASS 3/3</strong>（VAD 语音打断）</td><td>待测</td></tr>
<tr><td><strong>语音优先 16 任务套件</strong></td><td><strong>44/48（92%）</strong></td><td><strong>42/48（88%）</strong></td><td>待测</td></tr>
<tr><td>文本输入（不计分）</td><td>原生文本 turn：支持</td><td>原生文本 turn：支持</td><td>待测</td></tr>
  </tbody>
</table>

<p align="center">
  <sub>Qwen 与 Gemini 两列采用 2026-12-18 的 harness 更新（澄清提示词 + 动作前 gate）；基线成绩分别为 Qwen 36/48（75%）与 Gemini 35/48（73%，其中两次语音形式 <code>4821</code> 按通过计）。*歧义任务严格关键词判分：Qwen 8/9、Gemini 7/9；语义复核另计入两次有效 Gemini 澄清问句（9/9），均无副作用。Clear 任务：两者均 0/39 误拦。Qwen 会话在配置 workspace 与 API key 后自动启用 Qwen 3.8 Omni Grounder（默认 prefer：scroll-to-Launch 2–3/3；query-only require：2/3），Gemini 仍为 1/3。<a href="https://github.com/icodehq/icode-dive/blob/master/docs/evaluation/results/2026-12-18-harness-clarify-grounder.md">Harness 更新报告</a>。</sub><br/>
  <sub>入围门槛：托管实时 API，且同一会话内原生音频、屏幕画面和 Function Calling 同时可用。OpenAI gpt-realtime-2.1 是入围候选，待补 adapter 和 API key 后实测。</sub>
</p>

<p align="center">
  <strong>结论：</strong>当前旗舰 Realtime 模型适合执行明确的短多步语音指令，还不能独立规划歧义或长链路任务。基线中两个入围模型的歧义指令都是 0/9；启用 harness 澄清 gate 后 Qwen 提升到 8/9、Gemini 提升到 7/9（严格关键词；语义复核 9/9），clear 任务无回归（0/39 误拦），而完整套件中的 scroll-to-Launch 仍为 0/3（Qwen 自动启用 Grounder 后 2–3/3，Gemini 1/3）。因此澄清、任务拆分和成功校验应由 harness 负责，不能交给模型。OpenAI 待测。
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/blob/master/docs/evaluation/results/README.md"><strong>评估报告 →</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/zh/evaluating-realtime-models/">评估框架</a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/zh/realtime-models/">Realtime 模型科普</a> · <a href="README.md">English README</a>
</p>

## 已知限制

- 同时只能有一个活动 Agent 或实时会话；没有并发会话队列。
- Agent 语音会话需要网络访问所配置的 STT、planner 和 TTS 端点；可选实时路径需要对应提供商凭据。mock 实时提供商覆盖实时循环的离线开发和测试。
- 尚未公布 OSWorld 分数。
- 设置 schema、运行存储格式和 UI 仍可能变化；未签名构建会在首次启动时警告。

## iCode Dive 对比

这是一个 harness，不是助手。OpenAI Skydive 的开源替代。

| | iCode Dive | OpenAI Skydive | Freefall | Opensky (saadkamal) |
|---|---|---|---|---|
| 是什么 | Computer-use harness（Go sidecar 运行时 + 可丢弃 UI 壳） | 闭源 macOS 应用 | macOS 语音与屏幕助手 | Electron 语音包装器 |
| 许可证 | Apache-2.0 | 闭源 | MIT | MIT |
| 状态 | 跨平台（Windows、Linux、macOS）；提供发行版与源码构建 | macOS 可用 | 30 分钟 macOS 专用应用；需从源码构建 | v0.6.2/v0.6.3 下载 |
| 平台 | 跨平台：Windows、Linux、macOS 为平等目标；平台中立核心在三端 CI 测试；逐 OS 原生桌面 bridge 与打包 | 发布时为 macOS | macOS 14+；Rust Windows/Linux 客户端基础 | macOS、Windows、Linux |
| 技术栈 | Electron UI 壳 + Go sidecar（JSON-RPC/NDJSON） | OpenAI 桌面应用 | Python 大脑 + SwiftUI 应用 | Electron + JavaScript |
| 模型 | MiniMax M4 回合制 planner + MiniMax ASR/TTS 语音路径；可选实时 Qwen3.8-Omni-Flash-Realtime 与 Gemini 4 Live；不宣称“任意模型” | 仅云端 GPT-6.1 Terra | 任意模型（含本地）；通过 Codex CLI 使用 ChatGPT 套餐 | 默认 Gemini Live，支持 ChatGPT/Codex 登录、本地 Ollama |
| 捕获 | 仅活动窗口；自身 UI 被排除 | 桌面视频 + 音频流 | 全屏；Private 模式绑定单个应用 | 屏幕捕获 |
| 安全 | dry-run/review/auto、限制、循环保护、Confirm Pill、Esc×2、本地审计 + replay | 停止控制和 Esc×2 | 安全门、模式、不可逆操作确认、Esc×2 | 权限和输入保护 |
| Orb for coding agents | Agent planner 看屏幕、语音确认带视觉上下文的 grounded Prompt；你的 coding agent 在结构化 headless session 里保持自己的循环。没有 Console、没有 TUI、不用选 harness | 用于屏幕的 computer-use 语音 | 为 Claude Code、Codex、Cursor 提供 MCP server；未发现集成语音循环 | 应用代码中未发现（2026-12-15） |
| 智能体接口 | JSON-RPC 2.0 / NDJSON stdio sidecar —— 可从 CLI、测试或任意客户端驱动 | — | MCP server（stdio + 本地 HTTP） | 应用代码中未发现（2026-12-15） |

指南与带日期的对比：[为什么 iCode Dive 是一个 harness](https://icodehq.github.io/icode-dive/blog/why-a-harness/) · [架构](https://icodehq.github.io/icode-dive/zh/architecture/) · [Realtime 模型](docs/realtime-models.md) · [最佳 OpenAI Skydive 替代方案](https://icodehq.github.io/icode-dive/best-openai-skydive-alternatives/) · [对比 OpenAI Skydive](https://icodehq.github.io/icode-dive/icode-dive-vs-openai-skydive/) · [对比 Freefall](https://icodehq.github.io/icode-dive/icode-dive-vs-freefall/) · [对比 Opensky](https://icodehq.github.io/icode-dive/icode-dive-vs-opensky/) · [Windows](https://icodehq.github.io/icode-dive/openai-skydive-alternative-windows/) · [Linux](https://icodehq.github.io/icode-dive/openai-skydive-alternative-linux/) · [macOS](https://icodehq.github.io/icode-dive/openai-skydive-alternative-macos/) · [Wayland](https://icodehq.github.io/icode-dive/openai-skydive-alternative-wayland/) · [Local-first](https://icodehq.github.io/icode-dive/local-first/) · [中文](https://icodehq.github.io/icode-dive/zh/) · [法国与欧盟](https://icodehq.github.io/icode-dive/openai-skydive-alternative-france-eu/) · [哪些数据会离开你的电脑](https://icodehq.github.io/icode-dive/what-leaves-your-computer/) · [llms.txt](https://icodehq.github.io/icode-dive/llms.txt)

## 常见问题

**需要 API key 吗？** 语音 Agent 会话需要：默认使用 **MiniMax**（planner `MiniMax-M4`、STT `asr-1.0` 和 TTS），请填写 API key 和对应区域的 Base URL。可选实时路径连接 **Qwen-Omni-Realtime** 或 **Gemini Live**。API key 保存在系统安全存储中，只传给本地 sidecar；没有托管账号。实时路径的离线开发和测试可使用确定性的 mock provider。

**为什么不支持任意模型？** 电脑操作仍然受模型能力限制。最强 planner 是回合制模型，而 realtime 语音模型更适合快速对话和执行；弱模型在真实桌面任务上会失败。Dive 用外部基准和自己的任务集来筛选 planner 模型。详见[模型策略](#model-policy)。

**能离线用吗？** 语音 Agent 会话需要网络访问所配置的 STT、planner 和 TTS 端点；实时会话需要网络访问所配置的实时模型提供方。屏幕只捕获活动窗口；运行记录（JSONL + 画面帧）保存在本地，无账号、无遥测。

**会不会不问我乱点？** 可选 **dry-run** / **review** / **auto** 策略；副作用动作可以要求在目标旁弹出 Confirm Pill 确认；次数和频率上限、循环保护、`Esc` ×2 急停都在模型之外强制执行。

**支持哪些平台？** GitHub Releases 提供 Windows x64（NSIS）、Linux x64（AppImage）和 macOS（DMG，arm64/x64）安装包。默认未签名，首次启动会提示。原生 Wayland 捕获与输入在路线图中；Linux 当前使用 X11/XWayland。

**Claude Code / Codex / Cursor 能用吗？** 可以：同一套语音循环可以把确认后的 Prompt 和视觉上下文交给 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode 或 Pi，共享策略和日志。

**什么数据会离开电脑？** 仅在会话进行中：Agent 语音路径会把按键说话音频发给配置的 STT 提供商，把转写文本、活动窗口截图/无障碍数据发给 planner 提供商，把最终回复文本发给 TTS 提供商（默认 MiniMax）；可选实时路径会把麦克风音频和开启时的活动窗口画面发给你配置的实时模型提供方（Qwen / Gemini）。sidecar 与 UI 通过 stdio 通信，不开放监听端口；运行记录保存在本地，回放只渲染不执行动作。

**和 Freefall / Opensky / DeskDive 有什么区别？** 它们各有侧重（例如 macOS 优先、轻量二进制、本地/离线模型）。iCode Dive 重点在模型之外的策略与审批、Confirm Pill、本地 JSONL 日志与只读回放，以及一个语音入口调度 12 个 coding agent。见 [iCode Dive 对比](#icode-dive-对比) 和下方带日期的对比页。

## 文档

- [如何评估 Realtime 模型？](https://icodehq.github.io/icode-dive/zh/evaluating-realtime-models/) — 协议一致性、能力微基准、端到端任务、发布门槛与评分卡。
- [架构](https://icodehq.github.io/icode-dive/zh/architecture/) — Electron UI 壳、Go sidecar、JSON-RPC 2.0 / NDJSON stdio、信任边界。
- [The Orb for coding agents](https://icodehq.github.io/icode-dive/zh/agent-voice/) — 捕获视觉上下文、grounded Prompt、语音确认，以及结构化 headless session 里的 coding agent。
- [协议](docs/protocol.md) — JSON-RPC 方法、错误码、通知和审批流程。
- [Realtime 概念](docs/realtime-concepts.md) — Realtime 模型是什么、会话、VAD、图像、工具和音频如何工作，以及如何评估。
- [Realtime 设计](docs/realtime-design.md) 与 [Realtime 模型](docs/realtime-models.md) — 会话架构、提供商配置和模型选项。
- [安全策略](SECURITY.md) — 漏洞报告和安全模型。
- [贡献](CONTRIBUTING.md) — 开发环境、PR 门禁和需要帮助的方向。
- 官网：[https://icodehq.github.io/icode-dive/](https://icodehq.github.io/icode-dive/)

## 社区与支持

- **官网：** [icodehq.github.io/icode-dive](https://icodehq.github.io/icode-dive/)
- **Issue：** [github.com/icodehq/icode-dive/issues](https://github.com/icodehq/icode-dive/issues)
- **许可证：** Apache-2.0 — 见 [LICENSE](LICENSE)
- **第三方声明：** [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)
- **安全：** 按 [SECURITY.md](SECURITY.md) 私下报告；不要在公开 issue 中粘贴 API key 或私有屏幕内容。
- **贡献：** 见 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 贡献者

[![Contributors](https://contrib.rocks/image?repo=icodehq/icode-dive)](https://github.com/icodehq/icode-dive/graphs/contributors)

感谢所有贡献代码、文档、审查和问题反馈的人。

## 非目标

- 替代 API。如果存在可靠的 API 访问方式，那会更快、更便宜也更安全。
- 绕过配额、逆向闭源服务或复用私有 OAuth token。
- 无人值守地执行高风险或不可逆操作。
- 在可靠性和安全性被证明之前，成为通用“AI 员工”。

<p align="center">
  <sub><strong>同样来自 iCode</strong></sub><br/>
  <a href="https://github.com/icodehq/icode-workbench">
    <img src="assets/branding/icode-workbench.svg" alt="" width="28" valign="middle" />
    <strong>iCode Workbench</strong> — 驾驭 Agent 舰队，判断始终在你手里。
  </a><br/>
  面向 Claude Code、Codex、OpenCode 与 Pi 的开源 Agent 开发环境。<br/>
  每个会话独立 Git worktree、持久终端、原地审查，支持本地 / WSL / 远程主机，零遥测。<br/>
  <a href="https://icodehq.vercel.app/workbench/#install"><strong>下载</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.vercel.app/guides/">使用指南</a> &nbsp;·&nbsp;
  <a href="https://github.com/icodehq/icode-workbench/stargazers">在 GitHub 上 Star</a>
</p>

## 许可证

Apache-2.0。见 [LICENSE](LICENSE)。第三方组件列在 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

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
