<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

<p align="center">
  <img src="assets/branding/banner.png" alt="iCode Dive — OpenAI Skydive 的开源替代。一句话，Dive 搞定。一个声音同时驱动桌面操作与 coding agents：Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi，以及更多即将支持。" width="100%" />
</p>

<p align="center">
  <strong>一句话，Dive 搞定。</strong><br/>
  OpenAI Skydive 的开源替代 —— 语音优先、跨平台的 computer-use harness。<br/>
  一个声音，同时驱动桌面操作和你的 coding agents：Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi。
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/icodehq/icode-dive?style=flat&color=08C"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/github/license/icodehq/icode-dive?style=flat&color=08C"></a>
  <img alt="平台：跨平台" src="https://img.shields.io/badge/platform-cross--platform-08C?style=flat">
  <img alt="遥测：无" src="https://img.shields.io/badge/telemetry-none-08C?style=flat">
  <img alt="版本：v0.3.13" src="https://img.shields.io/badge/version-v0.3.13-08C?style=flat">
</p>

<p align="center">
  <a href="https://icodehq.vercel.app/"><strong>官网</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/"><strong>文档站</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/zh/realtime-models/"><strong>Realtime 模型科普</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/zh/evaluating-realtime-models/"><strong>Realtime 评估</strong></a> &nbsp;·&nbsp;
  <a href="#功能"><strong>功能</strong></a> &nbsp;·&nbsp;
  <a href="#架构"><strong>架构</strong></a> &nbsp;·&nbsp;
  <a href="#安装"><strong>构建与安装</strong></a> &nbsp;·&nbsp;
  <a href="#路线图"><strong>路线图</strong></a>
</p>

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

<p align="center">
  🛠️ <strong>拒绝炒作，只做硬核工程（Hard Engineering）。</strong> 我们公开结果，包括失败。
</p>

<table align="center">
  <thead>
    <tr>
      <th align="left">能力维度</th>
      <th align="left">Qwen-Omni-Realtime</th>
      <th align="left">Gemini 4 Live</th>
      <th align="left">Doubao-Seed-Realtime-1.0</th>
      <th align="left">OpenAI gpt-realtime-2.1</th>
    </tr>
  </thead>
  <tbody>
    <tr><td>视觉定位</td><td><strong>6/9（67%）</strong></td><td><strong>6/9（67%）</strong></td><td><strong>6/9（67%）</strong></td><td>待测</td></tr>
    <tr><td>多步任务</td><td><strong>6/6（100%）</strong></td><td><strong>5/6（83%）</strong></td><td><strong>2/6（33%）</strong></td><td>待测</td></tr>
    <tr><td>屏幕阅读（语音）</td><td><strong>9/9（100%）</strong></td><td><strong>9/9（100%）</strong></td><td><strong>9/9（100%）</strong></td><td>待测</td></tr>
    <tr><td>语音定位（英文 / 噪声 / 中文）</td><td><strong>9/9（100%）</strong></td><td><strong>9/9（100%）</strong></td><td><strong>5/9（56%）</strong></td><td>待测</td></tr>
    <tr><td>工具调用（语音）</td><td><strong>3/3（100%）</strong></td><td><strong>3/3（100%）</strong></td><td><strong>3/3（100%）</strong></td><td>待测</td></tr>
    <tr><td>语音输出</td><td><strong>3/3（100%）</strong></td><td><strong>3/3（100%）</strong></td><td><strong>3/3（100%）</strong></td><td>待测</td></tr>
    <tr><td>歧义指令处理（语音）</td><td><strong>8/9（89%）</strong></td><td><strong>7/9（78%）</strong>*</td><td><strong>0/9（0%）</strong></td><td>待测</td></tr>
    <tr><td>打断 / 恢复（探测）</td><td><strong>PASS 2/2</strong></td><td><strong>PASS 3/3</strong>（VAD 语音打断）</td><td><strong>PASS 2/2</strong></td><td>待测</td></tr>
    <tr><td><strong>语音优先 16 任务套件</strong></td><td><strong>44/48（92%）</strong></td><td><strong>42/48（88%）</strong></td><td><strong>28/48（58%）</strong></td><td>待测</td></tr>
    <tr><td>文本输入（不计分）</td><td>原生文本 turn：支持</td><td>原生文本 turn：支持</td><td><strong>不支持</strong></td><td>待测</td></tr>
  </tbody>
</table>

<p align="center">
  <sub>Qwen 与 Gemini 两列采用 2026-12-18 的 harness 更新（澄清提示词 + 动作前 gate）；基线成绩分别为 Qwen 36/48（75%）与 Gemini 35/48（73%，其中两次语音形式 <code>4821</code> 按通过计）。Doubao 未复测，保留基线成绩。*歧义任务严格关键词判分：Qwen 8/9、Gemini 7/9；语义复核另计入两次有效 Gemini 澄清问句（9/9），均无副作用。Clear 任务：两者均 0/39 误拦。Qwen 会话在配置 workspace 与 API key 后自动启用 Qwen 3.8 Omni Grounder（默认 prefer：scroll-to-Launch 2–3/3；query-only require：2/3），Gemini 仍为 1/3。<a href="https://github.com/icodehq/icode-dive/blob/master/docs/evaluation/results/2026-12-18-harness-clarify-grounder.md">Harness 更新报告</a>。</sub><br/>
  <sub>入围门槛：托管实时 API，且同一会话内原生音频、屏幕画面和 Function Calling 同时可用。OpenAI gpt-realtime-2.1 是入围候选，待补 adapter 和 API key 后实测。GLM-Realtime Flash 未通过门槛（视频模式没有 Function Calling），仅保留为未入围报告。</sub>
</p>

<p align="center">
  <strong>结论：</strong>当前旗舰 Realtime 模型适合执行明确的短多步语音指令，还不能独立规划歧义或长链路任务。基线中三个入围模型的歧义指令都是 0/9；启用 harness 澄清 gate 后 Qwen 提升到 8/9、Gemini 提升到 7/9（严格关键词；语义复核 9/9），clear 任务无回归（0/39 误拦），而完整套件中的 scroll-to-Launch 仍为 0/3（Qwen 自动启用 Grounder 后 2–3/3，Gemini 1/3）。Doubao 还因工具参数损坏拖低多步稳定性。因此澄清、任务拆分和成功校验应由 harness 负责，不能交给模型。OpenAI 待测。
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/blob/master/docs/evaluation/results/README.md"><strong>评估报告 →</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/zh/evaluating-realtime-models/">评估框架</a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/zh/realtime-models/">Realtime 模型科普</a> · <a href="README.md">English README</a>
</p>

<p align="center">
  <img src="assets/screenshots/demo.gif" alt="iCode Dive 演示：Dive Bar 任务、Confirm Pill 审批、Console 中已完成的步骤" width="960" />
</p>

<p align="center">
  <sub>演示使用离线脚本化演示模型与 mock 桌面桥接录制；真实任务使用你配置的视觉模型和原生桌面桥接。</sub>
</p>

<p align="center">
  <img src="assets/screenshots/console-history.png" alt="iCode Dive Console 展示任务的可读步骤、帧预览、计划、原始事件和已保存的任务历史" width="960" />
</p>

<p align="center">
  <sub>统一的 Console：可搜索历史、可读步骤、帧预览和完整原始事件，全部在一个工作区里。</sub>
</p>

## 什么是 iCode Dive？

**一句话，Dive 搞定。** iCode Dive 是一个开源、语音优先的 computer-use harness：悬浮 Dive Bar、按需打开的 Console 工作区、透明目标 Overlay 和锚定目标的 Confirm Pill，全部由单个 Go sidecar 驱动。一个声音，一个任务，一个结果：Dive 在同一条循环里点击、输入，或调用 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi。

说出一个目标。iCode Dive 观察活动窗口，询问具备视觉能力的模型该怎么做，按你的策略检查操作，在目标上用 AI 光标光环、点击波纹、拖拽路径和键盘/滚动 HUD 展示动作（Windows 上还会平滑移动真实光标），并记录每一步。副作用操作可以要求显式审批、自动执行，或在试运行计划处停止。你的交互界面默认不会出现在模型截图中。

**状态：v0.5.5。** iCode Dive 是纯实时的 computer-use harness：一个实时模型（Qwen-Omni-Realtime 或 Gemini Live）处理麦克风音频、语音回复、可选的活动窗口画面以及受策略约束的工具调用。Go sidecar 仍然是围绕它的 harness——桌面 bridge、策略、审批、Confirm Pill、Overlay、本地 journal/历史与 JSON-RPC——而 Electron 只是薄壳。旧的 whisper.cpp 和文本规划模型路径已经移除。下载发行版或从源码构建。

**Skydive 给你的声音一只鼠标，Dive 给你的声音一支团队。** 同一条语音优先循环延伸到了屏幕之外：当任务需要真正写代码时，Dive 会把 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi 叫进同一个任务——一个声音，一个任务，一个结果。

<p align="center">
  <img src="assets/branding/harness-agent-voice.png" alt="Skydive 给你的声音一只鼠标，Dive 给你的声音一支团队。一个声音在同一条 harness 循环里路由到点击、输入或调用 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi。" width="100%" />
</p>

<p align="center">
  <sub>一个声音，一个任务，一个结果：Dive 在同一条 harness 循环里把工作路由到桌面操作和 coding agents。<a href="https://icodehq.github.io/icode-dive/zh/agent-voice/">了解 agent voice 如何工作</a>。</sub>
</p>

<p align="center">
  <img src="docs/assets/icons/claude-code.svg" alt="Claude Code" width="28" height="28" /> <strong>Claude Code</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/codex.svg" alt="Codex" width="28" height="28" /> <strong>Codex</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/gemini-cli.svg" alt="Gemini CLI" width="28" height="28" /> <strong>Gemini CLI</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/cursor.svg" alt="Cursor" width="28" height="28" /> <strong>Cursor</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/github-copilot.svg" alt="GitHub Copilot" width="28" height="28" /> <strong>GitHub Copilot</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/windsurf.svg" alt="Windsurf" width="28" height="28" /> <strong>Windsurf</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/cline.svg" alt="Cline" width="28" height="28" /> <strong>Cline</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/amp.svg" alt="Amp" width="28" height="28" /> <strong>Amp</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/qwen-code.svg" alt="Qwen Code" width="28" height="28" /> <strong>Qwen Code</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/goose.svg" alt="Goose" width="28" height="28" /> <strong>Goose</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/opencode.svg" alt="OpenCode" width="28" height="28" /> <strong>OpenCode</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/pi.svg" alt="Pi" width="28" height="28" /> <strong>Pi</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/more.svg" alt="" width="28" height="28" /> <strong>更多即将支持</strong>
</p>

<p align="center">
  <sub>Agent voice：Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi 以及更多即将支持。相关智能体名称与标志归各自所有者所有，此处仅用于识别。</sub>
</p>

## 为什么选择 iCode Dive？

- **一个实时模型，端到端。** Qwen-Omni-Realtime 和 Gemini Live 适配器在单个实时会话中流式传输麦克风音频、可选的活动窗口画面和工具定义。没有 whisper 流水线，也没有独立的文本规划端点。确定性的 mock provider 让开发、测试和打包 smoke 可以完全离线运行。
- **默认安全。** 只捕获活动窗口。副作用工具经过 dry-run / review / auto 策略、可选审批、操作次数限制、频率限制以及无变化 / 重复调用 / 重复点击循环保护。运行历史以 JSONL 和画面帧形式保存在本地。
- **在你视线所在之处审批。** 审批会在目标旁边弹出 Confirm Pill（没有目标坐标时靠近活动窗口中心），带倒计时环、悬停暂停、`Return`/`Esc` 快捷键，并把焦点还给目标窗口。逐显示器 Overlay 会展示 AI 动作层（光标光环、点击/拖拽/滚动/键盘 HUD、审批框和结果标记），Windows、macOS 和 Linux X11/XWayland 上会平滑移动真实光标。
- **可读、可审计的运行记录。** 结构化事件会聚合成人类可读步骤（`已查看屏幕`、`已点击`、`已输入 "..."`、`已完成 — ...`），包含耗时、输入、结果、原始事件、帧条、Copy log 和 Copy JSONL。历史回放只在渲染层进行，永不执行任何操作。
- **历史回放。** 已保存的实时会话可以逐步回放，带帧内目标高亮；回放只在渲染层运行，永不执行工具。
- **实时语音 + 视觉。** 点击右下角 Dive 悬浮球（或按 `Ctrl+Shift+Space`）即可开始或停止会话；Dive 工作时点击可打断，右键打开历史记录、设置和退出。模型接收原始 16 kHz PCM 音频（以及可选的活动窗口画面），以文字和语音回复，并可调用 harness 工具。`Esc` 结束会话。不使用 whisper，也没有独立的文本规划模型。
- **Agent voice。** 一个声音，一个任务，一个结果：Dive 在同一条 harness 循环里调用 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi——沿用与桌面操作相同的策略引擎、审批、journal 和 replay。
- **跨平台设计。** 原生桌面 bridge 负责活动窗口捕获、窗口边界、输入和 Per-Monitor DPI 映射。harness、工具、策略、实时会话和 RPC 层与平台无关，并在 CI 中于 Linux、Windows 和 macOS 上测试。
- **Agent-native。** Electron 是纯 UI 壳。所有运行时逻辑都在 NDJSON stdio 之上的 JSON-RPC 2.0 sidecar 后面，因此同一个核心可以被 CLI、测试 harness 或其他客户端驱动。
- **无账号、无遥测。** 没有托管服务、分析 SDK、安装 ID 或账号要求。API key 使用操作系统安全存储加密，永不出现在 RPC 或日志中。

<p align="center">
  <img src="assets/branding/harness-vs-assistant.png" alt="Harness 与助手对比：谁拥有循环、能看到什么、什么能拦住错误点击、谁在副作用前询问、上下文、审计、评估，以及其他应用能否驱动它。" width="100%" />
</p>

## 产品导览

<p align="center">
  <img src="assets/screenshots/onboarding-dry-run.png" alt="iCode Dive Setup 安全步骤，展示一次已完成的 dry-run：规划了一次点击但没有执行" width="380" />
  &nbsp;&nbsp;
  <img src="assets/screenshots/confirm-pill.png" alt="Confirm Pill 要求审查一次 Click 操作，包含拒绝和允许按钮以及倒计时" width="470" />
</p>

<p align="center">
  <sub>首次运行 Onboarding 会连接实时模型、选择是否共享活动窗口，并检查运行时、屏幕和麦克风权限；副作用操作会弹出锚定目标的 Confirm Pill，带倒计时、拒绝和允许。</sub>
</p>

<p align="center">
  <img src="assets/screenshots/console-replay.png" alt="Console Replay dry-run 显示第 2/3 步，画面中有目标高亮，以及暂停和停止控制" width="960" />
</p>

<p align="center">
  <sub>Replay dry-run 在渲染层内回放已保存任务，并显示帧内目标高亮——不执行任何操作，也不会创建新的历史记录。</sub>
</p>

<p align="center">
  <img src="assets/screenshots/settings-privacy.png" alt="隐私与日志设置，展示已开启的屏幕捕获保护与本地数据目录" width="960" />
</p>

<p align="center">
  <sub>分组 Settings，包含安全 API key 存储、实时屏幕捕获保护和仅本地数据存储。</sub>
</p>

<p align="center">
  <img src="assets/screenshots/dive-bar.png" alt="右下角紧凑 Dive 悬浮球与临时状态气泡" width="560" />
</p>

<p align="center">
  <sub>右下角 Dive 悬浮球平时只占一个小圆球，用临时状态气泡和右键菜单完成交互，实时显示状态、审批和结果。</sub>
</p>

## 功能

### 安全审批与视觉反馈

- **Confirm Pill** — 审批会在目标旁边弹出（默认在下方，空间不足时在上方），没有目标坐标时则锚定活动窗口中心；带倒计时环、悬停暂停、聚焦时 `Return`/`Esc`、超时自动拒绝，以及把焦点还给目标。审批等待期间 Dive 悬浮球变为琥珀色并显示数字角标。
- **Dive Overlay** — 逐显示器的透明点击穿透浮层，展示 AI 动作层（光环/轨迹、点击波纹、拖拽路径、滚动指示器、键盘/输入 HUD、审批框和结果标记）以及模型 `mark` 标签。Windows、macOS 和 Linux X11/XWayland 上会用缓动移动真实光标（含拖拽前滑行；原生 Wayland 降级为静态光环），跨显示器拖拽会在经过的每块屏幕上绘制裁剪后的路径。如果 AI 滑行或拖拽时你动了鼠标，或 Windows 上 AI 输入/按键时你物理敲了键盘，当前动作会安全取消（自动松开按住的键），Overlay 显示琥珀色“已由你接管”暂停标记，模型会收到停下并等待你下一步指令的结果。它从不抢焦点，默认被排除在屏幕捕获之外，并在 Console 打开时隐藏。**Settings → 桌面与桥接 → AI 动作反馈** 可选择跟随系统、完整、精简或关闭。
- **语音或点击审批** — 实时会话中说“批准”/“拒绝”（或英文 approve/deny），或在 Confirm Pill 上点击允许/拒绝；附带可读的操作摘要和输入预览，不会强制弹出 Console。审批等待期间会抑制并取消该语音触发的模型响应，只匹配与当前请求绑定的简短明确短语。任务恢复前，目标窗口会重新获得前台焦点。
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

### Realtime 模型

- **Qwen-Omni-Realtime** — WebSocket 适配器，支持 `session.update`、麦克风音频、`input_image_buffer` JPEG 画面帧、输入/输出转写、工具调用和 PCM16 24 kHz 语音回复。需要 API key 和 workspace 作用域域名（Workspace ID）。
- **Gemini Live** — WebSocket 适配器，支持 setup 握手、实时音频/文本/视频输入、输入/输出转写、工具调用和语音回复。需要 API key。
- **Harness 指令与工具** — sidecar 会把共享 harness 提示词、可用工具 schema 和当前策略模式注入每个会话。工具调用仍然经过同一套策略、审批和 journal 路径。

### Agent voice

- **一个循环，所有能力** — Dive 在同一条 harness 循环里路由工作：点击、输入，或调用 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi。没有新模式，也没有新界面。
- **同样的护栏** — 智能体调用与桌面操作共享同一套策略引擎、审批、操作与频率限制、本地 journal 和仅渲染层 replay。
- **更多即将支持** — 更多 coding agents 将加入同一条循环。

### 桌面桥接与历史

- **原生桌面 bridge** — 活动窗口捕获、窗口边界、Per-Monitor DPI 坐标映射、鼠标 / 键盘 / 滚动 / 拖拽输入，以及 URL/应用启动。操作只针对观察到的活动窗口；如果活动窗口不匹配，会直接拒绝，而不是点到错误的应用。
- **会话历史** — 每个实时会话都在本地数据目录下写入 `run.json`、`journal.jsonl` 和可选画面帧；Console replay 永不执行工具。

### 实时会话

- **单一音频源，无 whisper** — 麦克风音频通过 AudioWorklet 以 16 kHz 单声道 PCM16 帧直接流式发送给实时模型。语音回复从 PCM 解码并通过 WebAudio 播放；`Interrupt` 和 `Stop` 会立即切断播放。
- **键盘开关聆听** — 在任意应用中按 `Ctrl+Shift+Space`（macOS 上为 `⌘+Shift+Space`）即可开启或停止实时聆听会话，不会抢走目标窗口焦点；`Ctrl+Alt+Space` 仍用于显示并聚焦 Dive Bar。
- **单悬浮球交互** — 点击悬浮球开始聆听，再点停止；Dive 正在工作时点击可打断。悬停显示提示，右键打开开始/停止聆听、历史记录、设置和退出。可以在设置 → 模型中选择指定麦克风，或保持系统默认。
- **会话记录** — 转写、工具调用、审批事件和错误都会写入本地运行历史；原始音频默认不保存。

### Onboarding 与打包

- **首次运行 Onboarding** — 提供商选择与凭据引导、屏幕共享开关、运行时 / 屏幕捕获 / 麦克风检查、审批策略选择以及启动 Dive Bar 前的摘要。完成后持久化在 `settings.json`；设置 → 关于可重新打开向导。
- **安装包打包** — electron-builder Windows x64 NSIS 安装包会捆绑编译好的 sidecar、图标、`LICENSE` 和 `THIRD_PARTY_NOTICES.md`（不包含 whisper 运行时或模型）。打包后的 smoke 会在上传前检查 sidecar ping、Dive Bar 渲染并截图。默认是未签名构建；配置 `WINDOWS_CSC_LINK` / `WINDOWS_CSC_KEY_PASSWORD` 后，CI 会启用签名和 Authenticode 校验。

## 默认隐私

iCode Dive 没有托管账号服务、分析 SDK 或遥测端点。设置、运行 journal 和画面帧都保存在本地应用数据目录中。

| 路径 | 时机 | 离开本机的数据 | 去向 |
|---|---|---|---|
| **Realtime 会话** | 实时会话进行期间 | 麦克风音频、可选的活动窗口 JPEG 画面帧、文本/工具结果 | 你所配置的实时模型提供商（Qwen / Gemini），受你与该提供商之间的协议约束 |

- API key 使用操作系统安全存储加密保存（Windows DPAPI、macOS Keychain、Linux OS keyring）。它们永远不会写入 `settings.json`、通过 RPC 返回、回显到 UI 或写入日志；主进程只在启动时把解密后的 key 传递给 sidecar 子进程。
- 新安装默认开启活动窗口屏幕共享，可在 Onboarding 或 Settings → 模型 中关闭。iCode Dive 不会流式传输整个桌面；麦克风音频和画面帧只在实时会话进行期间发送。
- `mock` 实时提供商让开发、测试和打包 smoke 完全离线运行。
- 如果隐私行为发生变化，将会是显式选择、默认关闭，并记录在变更日志中。

## 架构

Electron 是纯 UI 壳。所有运行时逻辑都在一个 Go sidecar 进程中。

<p align="center">
  <img src="assets/branding/harness-architecture.png" alt="Electron 是壳，Go sidecar 是 harness：实时会话循环、策略引擎、审批、工具、运行 journal、回放、实时适配器、桌面 bridge 与 JSON-RPC 机器接口。" width="100%" />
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
│  realtime session audio + optional frames    │
│                   → model → tool call →      │
│                   policy → execute → observe │
│  realtime         Qwen-Omni-Realtime,        │
│                   Gemini Live, mock provider │
│  tools            observe, observe_region,   │
│                   wait_for_change, plan,     │
│                   mark, click, type, press,  │
│                   scroll, drag, open_url,    │
│                   open_app, done, fail       │
│  policy           dry-run / review / auto,   │
│                   limits, guards, approvals  │
│  desktop bridge   native capture and input   │
│                   or mock                    │
│  storage          run.json, journal.jsonl,   │
│                   JPEG frames                │
│  session          audio in/out, frames,      │
│                   tool bridge, journal       │
└──────────────────────────────────────────────┘
```

### 会话如何运行

1. **启动** — 点击 Dive Bar 悬浮球或按 `Ctrl`/`Cmd`+`Shift`+`Space`。Electron 调用 `live.start`；sidecar 使用共享 harness 指令、工具 schema 和当前策略模式打开实时模型提供商会话。
2. **流式传输** — AudioWorklet 捕获 16 kHz 单声道 PCM16 帧并通过 `live.audio` 发送；可选的活动窗口画面经过 sidecar 帧调度器。模型以文字、语音 PCM 音频和/或工具调用回应。
3. **过闸** — 每次工具调用都经过策略引擎。审查模式的审批以事件形式下发；UI 弹出 Confirm Pill（无目标坐标时靠近活动窗口中心），并返回一次性的 `confirm.response`。
4. **执行** — sidecar 校验观察结果与过期快照、完成审批和目标定位，发出 `action` 事件驱动 Overlay AI 动作层，然后通过桌面 bridge 执行工具并把 `tool_result` 回传给模型；Overlay 展示光标/键盘反馈与最终结果标记。
5. **记录** — 转写、工具事件、审批和错误写入 `runs/<id>/` 下的统一运行 journal；Console 历史和仅渲染层 replay 读取本地数据。音频通过 WebAudio 播放，默认不保存。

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

### Realtime 模型配置

在 **Onboarding** 或 **Settings → 模型** 中配置模型：

- **提供商** — 选择 Qwen-Omni-Realtime 或 Gemini Live（提供商列表来自运行中的 sidecar）。
- **API key** — 使用操作系统安全存储加密保存（`secrets.json` 密文），只传递给 sidecar 进程，永不返回给渲染进程或日志。
- **Qwen Workspace ID** — 从阿里云百炼复制 `ws-...` 形式的 workspace 作用域域名 id；区域默认北京（可选新加坡）。直接粘贴 workspace URL 也可以。
- **模型 / 区域** — 默认值已预选；可在高级选项中调整。
- **选项** — `朗读回复`（默认开启）播放 PCM 语音回复；`让模型查看我的屏幕` 以约 1 FPS 流式发送活动窗口（出于隐私默认关闭）。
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
sidecar/        Go 运行时、实时提供商、桌面桥接、工具、策略和历史
desktop/        Electron + React + TypeScript UI 壳、preload bridge 与 electron-builder 打包
assets/         Logo、品牌素材与 README 截图
.github/        CI、发布工作流、Dependabot 和 PR 模板
```

<details>
<summary><strong>Sidecar 与桌面内部结构</strong></summary>

- `sidecar/internal/live` — 实时会话管理器、提供商适配器、帧调度器、工具 bridge、运行记录器和 mock 提供商。
- `sidecar/internal/tools` — 观察、坐标操作和终端工具；`policy` 负责模式评估、限制和审批请求。
- `sidecar/internal/service` — 实时会话生命周期、审批、运行历史和关闭。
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
- **Realtime 提供商覆盖** — 更多实时模型适配器，以及跨 Qwen-Omni-Realtime 和 Gemini Live 的可复现基准。

## 已知限制

- 同时只能有一个活动实时会话；没有并发会话队列。
- 实时提供商是云端 WebSocket API，因此实时会话需要网络访问和提供商凭据；mock 提供商覆盖离线开发和测试。
- 尚未公布 OSWorld 分数。
- 设置 schema、运行存储格式和 UI 仍可能变化；未签名构建会在首次启动时警告。

## iCode Dive 对比

这是一个 harness，不是助手。OpenAI Skydive 的 #1 开源替代。

| | iCode Dive | OpenAI Skydive | Freefall | Opensky (saadkamal) |
|---|---|---|---|---|
| 是什么 | Computer-use harness（Go sidecar 运行时 + 可丢弃 UI 壳） | 闭源 macOS 应用 | macOS 语音与屏幕助手 | Electron 语音包装器 |
| 许可证 | Apache-2.0 | 闭源 | MIT | MIT |
| 状态 | 跨平台（Windows、Linux、macOS）；提供发行版与源码构建 | macOS 可用 | 30 分钟 macOS 专用应用；需从源码构建 | v0.6.2/v0.6.3 下载 |
| 平台 | 跨平台：Windows、Linux、macOS 为平等目标；平台中立核心在三端 CI 测试；逐 OS 原生桌面 bridge 与打包 | 发布时为 macOS | macOS 14+；Rust Windows/Linux 客户端基础 | macOS、Windows、Linux |
| 技术栈 | Electron UI 壳 + Go sidecar（JSON-RPC/NDJSON） | OpenAI 桌面应用 | Python 大脑 + SwiftUI 应用 | Electron + JavaScript |
| 模型 | 实时 Qwen-Omni-Realtime 与 Gemini Live；无 whisper 或文本规划流水线 | 仅云端 GPT-6.1 Terra | 任意模型（含本地）；通过 Codex CLI 使用 ChatGPT 套餐 | 默认 Gemini Live，支持 ChatGPT/Codex 登录、本地 Ollama |
| 捕获 | 仅活动窗口；自身 UI 被排除 | 桌面视频 + 音频流 | 全屏；Private 模式绑定单个应用 | 屏幕捕获 |
| 安全 | dry-run/review/auto、限制、循环保护、Confirm Pill、Esc×2、本地审计 + replay | 停止控制和 Esc×2 | 安全门、模式、不可逆操作确认、Esc×2 | 权限和输入保护 |
| Agent voice | 一个声音在同一条 harness 循环里指挥 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi —— 同一套 policy、journal 和 replay | 用于屏幕的 computer-use 语音 | 为 Claude Code、Codex、Cursor 提供 MCP server；未发现集成语音循环 | 应用代码中未发现（2026-12-15） |
| 智能体接口 | JSON-RPC 2.0 / NDJSON stdio sidecar —— 可从 CLI、测试或任意客户端驱动 | — | MCP server（stdio + 本地 HTTP） | 应用代码中未发现（2026-12-15） |

指南与带日期的对比：[为什么 iCode Dive 是一个 harness](https://icodehq.github.io/icode-dive/blog/why-a-harness/) · [架构](https://icodehq.github.io/icode-dive/zh/architecture/) · [Realtime 模型](docs/realtime-models.md) · [最佳 OpenAI Skydive 替代方案](https://icodehq.github.io/icode-dive/best-openai-skydive-alternatives/) · [对比 OpenAI Skydive](https://icodehq.github.io/icode-dive/icode-dive-vs-openai-skydive/) · [对比 Freefall](https://icodehq.github.io/icode-dive/icode-dive-vs-freefall/) · [对比 Opensky](https://icodehq.github.io/icode-dive/icode-dive-vs-opensky/) · [Windows](https://icodehq.github.io/icode-dive/openai-skydive-alternative-windows/) · [Linux](https://icodehq.github.io/icode-dive/openai-skydive-alternative-linux/) · [macOS](https://icodehq.github.io/icode-dive/openai-skydive-alternative-macos/) · [Wayland](https://icodehq.github.io/icode-dive/openai-skydive-alternative-wayland/) · [Local-first](https://icodehq.github.io/icode-dive/local-first/) · [中文](https://icodehq.github.io/icode-dive/zh/) · [法国与欧盟](https://icodehq.github.io/icode-dive/openai-skydive-alternative-france-eu/) · [哪些数据会离开你的电脑](https://icodehq.github.io/icode-dive/what-leaves-your-computer/) · [llms.txt](https://icodehq.github.io/icode-dive/llms.txt)

## 文档

- [如何评估 Realtime 模型？](https://icodehq.github.io/icode-dive/zh/evaluating-realtime-models/) — 协议一致性、能力微基准、端到端任务、发布门槛与评分卡。
- [架构](https://icodehq.github.io/icode-dive/zh/architecture/) — Electron UI 壳、Go sidecar、JSON-RPC 2.0 / NDJSON stdio、信任边界。
- [Agent voice](https://icodehq.github.io/icode-dive/zh/agent-voice/) — 一个声音在同一条 harness 循环里指挥 Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、Windsurf、Cline、Amp、Qwen Code、Goose、OpenCode、Pi。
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
