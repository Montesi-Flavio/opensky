# MyGo 全量迁移评估（iCode Dive 桌面端）

状态：Phase 0 探针完成（[`docs/mygo-phase0-report.md`](./mygo-phase0-report.md)）；Phase 1 host core 已实现，见 `desktop-go/internal/app`、`desktop-go/internal/sidecarclient` 与 `desktop-go/cmd/icode-dive`。
日期：2026-12-21
参考项目：
- MyGo: https://github.com/egoist/mygo （MIT；当前要求 Go 1.27.3+）
- Dive Makeup: https://github.com/web-casa/divemakeup （Apache-2.0；MyGo 原生 UI 参考实现）

## 1. 范围与假设

“全量迁移”指：移除 Electron / React / Vite / Node 运行时，桌面端宿主和全部窗口用 Go + MyGo 原生 `ui` / Canvas 重写；sidecar 暂时继续作为独立 Go 子进程保留。

当前规模（v0.5.5）：

| 部分 | 规模 |
|---|---:|
| `desktop/src/main` | ~5,000 行 TS |
| `desktop/src/preload` | ~390 行 |
| `desktop/src/renderer` | ~13,500 行 TSX/TS/CSS |
| `desktop/src/shared` | ~4,300 行 TS |
| `desktop/tests` | ~1,160 行（54 个测试） |
| Go sidecar | 保持现状，通过 NDJSON JSON-RPC 子进程接入 |

主要窗口：Console、Dive Bar、Onboarding、逐显示器 Overlay、Confirm Pill、Bar Tooltip。

## 2. 目标架构

```text
cmd/icode-dive/           Go + MyGo 主程序
internal/app/             生命周期、路径、设置、密钥、updater、单实例
internal/desktopui/       5 类窗口 + 托盘/快捷键/通知
internal/audio/           麦克风采集、播放、barge-in、设备选择
internal/sidecarclient/   子进程启动 + NDJSON JSON-RPC
sidecar/                  保持独立进程和现有协议
```

建议继续保留 sidecar 独立进程，维持崩溃隔离和现有 Go 测试边界。共享协议类型需从 `sidecar/internal/protocol` 抽公共包或保留 JSON 合同测试，避免 Go host 和 sidecar 漂移。

## 3. 分阶段计划与粗估

单人熟悉 Go + TypeScript 的粗估（不含真实三端硬件手测）：

| 阶段 | 内容 | 粗估 |
|---|---|---:|
| Phase 0 | PoC 与架构验证 | 1 周 |
| Phase 1 | Go host 骨架：生命周期、设置、密钥、sidecar、RPC、窗口基础、托盘/快捷键、系统集成、updater 基础 | 2–3 周 |
| Phase 2 | UI 基础设施：theme/tokens、通用组件、状态、i18n、IME、可访问性、动画、视图测试 | 2 周 |
| Phase 3 | Confirm Pill → Overlay → Dive Bar/Tooltip 原生化 | 2–3 周 |
| Phase 4 | Onboarding 原生重写 | 1–2 周 |
| Phase 5 | Console 工作区、TaskDetail/Replay、Settings 全部分组 | 4–6 周 |
| Phase 6 | 音频与 LiveController 迁移到 Go（替换 WebAudio/AudioWorklet） | 2–3 周 |
| Phase 7 | 打包、签名/公证、自动更新、旧 Electron 用户迁移、三端 QA | 4–6 周 |

总计约 **4–6 个月单人**；2 人并行约 **2.5–4 个月**。预计新增 20k–30k 行 Go。

## 4. Parity Checklist

### 4.1 窗口与桌面能力

| 能力 | 当前实现/对应文件 | 迁移验证点 |
|---|---|---|
| Console 窗口 | `windowManager.ts` + Console React | 标题栏拖动、最小化/最大化/关闭、侧边栏、任务详情、Settings、帧预览/Replay |
| Dive Bar | `windowManager.ts` + `BarApp.tsx` + `barTooltip.ts` | 透明、无边框、拖动/缩放、锚点/工作区 clamp、tooltip、点击穿透 forward、置顶 |
| Onboarding | `windowManager.ts` + `OnboardingApp.tsx` | 设备/权限检查、模型向导、locale、首启状态 |
| Overlay | `overlay.ts` + `OverlayApp/ActionItem` | 逐显示器窗口、透明 Alpha=0、非聚焦、忽略鼠标、置顶、多屏拖拽分割、动作 HUD |
| Confirm Pill | `confirmPill.ts` + `PillApp.tsx` | 目标锚定、倒计时、焦点、Return/Esc、窗口高度自适应、内容保护 |
| 内容保护 | `setContentProtection` 多处 | Windows/macOS/Linux 实际屏幕共享/截屏排除行为 |
| 托盘/菜单 | `windowManager.ts` | 菜单项、locale 更新、点击锚定、隐藏/退出 |
| 全局快捷键 | `main.ts` | `Ctrl/Cmd+Shift+Space` toggle，macOS/Windows/Linux 注册/注销/冲突 |
| 显示器/DPI | `overlay.ts`、`liveController.ts` | `screenToDipPoint` 等价的坐标/DPI 换算；显示器增删热更新 |
| 文件/系统 | `ipc/files.ts`、`ipc/system.ts` | 打开数据目录/reveal run、日志导出、框架 data URL、剪贴板、外部链接 |
| 单实例/生命周期 | `main.ts` | 单实例、退出清理、更新前退出、sidecar shutdown |

### 4.2 宿主与服务

| 能力 | 当前实现/对应文件 | 迁移验证点 |
|---|---|---|
| 设置读写 | `settings.ts` / `settingsService.ts` | JSON 格式兼容、迁移旧 `settings.json`、保存进度事件 |
| 系统密钥 | `secrets.ts`（Electron safeStorage） | 旧密文兼容或提示重新录入；不得落盘明文/日志 |
| Sidecar 子进程 | `sidecar.ts` / `sidecarSupervisor.ts` | spawn、环境变量 API key、NDJSON 分帧、超时、重启、stderr 日志 |
| RPC/IPC 路由 | `rpcBridge.ts`、`ipc/*`、`preload/*` | sender 身份校验、window kind 权限、live event 广播、typed client |
| 运行状态 | `uiState.ts`、`appPaths.ts` | `runs/`、frame 存储、`ui-state.json` 路径与格式兼容 |
| 自动更新 | `updater.ts` + electron-updater | 检查/下载/安装、自动检查偏好、SHA-512 元数据、跨 Electron 用户升级路径 |
| 日志/错误 | `main.ts`、`ipc/files.ts` | sidecar log、updater log、本地化错误消息 |

### 4.3 音频与实时链路

| 能力 | 当前实现 | 迁移验证点 |
|---|---|---|
| 麦克风采集 | Renderer `getUserMedia` + AudioWorklet | MyGo `plugins/audiocapture`（或 WebView 兜底）三端权限/设备 |
| 设备枚举/切换 | `SettingsView.tsx`、`liveController.ts` | 设备 ID 映射、默认设备变化、无设备/拒绝权限错误 |
| 重采样 | `pcm-worklet.js` 16 kHz mono | Go 侧等价的 20 ms PCM16 帧与时间戳 |
| 播放 | Renderer AudioContext | MyGo `audio.Player`、采样率、延迟、设备路由 |
| barge-in | `bargeIn.ts` + `liveController.ts` | 回声估计、候选帧、冷却、打断语义与现有测试对齐 |
| 实时状态机 | `liveController.ts`、`approvalCoordinator.ts` | 连接/停止/取消/接管/审批与 sidecar 事件顺序 |

### 4.4 打包与发布

- 目标：Windows NSIS x64、Linux AppImage x64、macOS DMG + zip（x64/arm64），共 18 个 release asset 级别。
- sidecar 二进制、LICENSE、THIRD_PARTY_NOTICES、icon、smoke 截图随包。
- 签名/公证：Windows 签名配置、macOS Developer ID/notarization、Linux 元数据校验。
- 更新元数据：替换 electron-builder/electron-updater 生成的 `latest*.yml` 流程。
- 用户迁移：保留 `appId: dev.icode.dive`、用户数据目录、设置与历史；旧 Electron 客户端不能直接自动升级成 MyGo 二进制，需一次性迁移/双轨发布设计。
- API key：旧 Electron safeStorage 密文迁移方案（兼容解密或重新录入）。

### 4.5 测试与质量门禁

- 迁移 54 个桌面单测：几何、action visuals、i18n、settings、voice approval、bar layout、tray、barge-in 等。
- MyGo `ui.Tester` 视图测试 + 关键界面截图基线（Bar、Overlay 动作、Pill、Settings、Onboarding）。
- 保留 sidecar `gofmt -l . && go vet ./... && go test -race ./... && go build ./cmd/...`。
- 三端打包 CI、sidecar 联调 smoke、真实 Windows/macOS/Linux 手测记录。
- Go toolchain 升级至 1.27.3+（当前本地 1.26.3），同步 CI/开发环境。

## 5. Phase 0 PoC 任务拆分

先在新分支/新目录做最小 Go + MyGo 工程，验证以下项后再决定继续：

1. 创建透明、置顶、非聚焦、点击穿透的逐显示器 Overlay 窗口并绘制 RGBA Alpha=0 画面。
2. 验证 Bar 的鼠标穿透/forward 事件、tooltip 悬停、拖动/缩放、多显示器锚点与 DPI 坐标。
3. 验证 `SetContentProtection` 在三端的实际效果（含 Linux Wayland/X11）。
4. 让 MyGo 宿主加载现有 Vite 构建产物（仅作过渡验证）或原生 `ui` 最小页面。
5. 验证 MyGo 音频采集/播放接口：16 kHz PCM16、设备枚举/切换、权限拒绝路径。
6. 用 Go 子进程启动现有 sidecar，完成 `ping`、`config.get`、`live.start`/`tool_result` 的 NDJSON RPC 往返。
7. 验证托盘、全局快捷键、系统密钥存储。
8. 验证最小安装包与更新流程（Windows NSIS / Linux AppImage / macOS DMG 至少各出一个可安装包）。
9. 记录性能基线：启动时间、常驻内存、打包体积、Overlay 帧率。

## 6. 主要风险

1. **音频链路（高）**：WebAudio/AudioWorklet/barge-in 迁 Go 的工作量与三端差异最大。
2. **透明/点击穿透/多显示器（高）**：需要逐项验证，尤其是 forward 事件、DPI 与多屏拖拽。
3. **视觉/交互回归（高）**：现有 5k 行 CSS 含大量动画、玻璃质感、HUD、reduced-motion；需设计 token 和截图回归。
4. **IME/输入体验（中高）**：Settings/Onboarding/Console 输入框中文输入与焦点行为。
5. **更新与密钥迁移（中高）**：旧 Electron 用户、API key、数据目录和发布资产切换。
6. **Go 版本与工具链（中）**：MyGo 要求 Go 1.27.3+，当前项目 Go 1.26.3。
7. **维护方式变化（中）**：UI 迭代、调试、设计协作全部转为 Go + MyGo。

## 6.1 Phase 1 进展

已完成 host core 首片（`desktop-go/internal/app` + `internal/sidecarclient` + `cmd/icode-dive`）：

- Electron 兼容路径解析（`icode-dive-desktop` userData、`data/`、`logs/`、settings/secrets/ui-state 文件）
- `settings.json` 规范化/校验/原子保存，旧 `apiKeyEnv` 字段清理
- OS 凭据存储封装（MyGo `Secrets`）、内存 store、旧 Electron `secrets.json` 检测
- Sidecar supervisor：子进程启动/日志、`ICODE_DIVE_LIVE_API_KEY` 注入、状态/配置/live.event 回调、ping、restart、shutdown
- `cmd/icode-dive --smoke` 无头联调真实 sidecar；默认模式打开最小原生状态窗口
- 自动化测试覆盖 paths/settings/secrets/host launch/supervisor 生命周期

仍待 Phase 1 后续：窗口管理/多窗口角色、托盘/全局快捷键、文件对话框/剪贴板/shell、更新检查/安装、完整 settings/IPC 服务层。

## 7. 建议

- 如果坚定去 Electron/Chromium 且能投入一个季度以上：按 Phase 0 → Phase 1 → Phase 3 → Phase 5/6 → Phase 7 推进，保留 Electron 版本并行对照，不直接删除 `desktop/`。
- 如果只想尽快减重：先用 MyGo WebView 宿主迁移（约 4–8 周），再按需把 Bar/Overlay/Pill 原生化，风险更低。
- Phase 0 PoC 不通过（音频或透明 Overlay 任一硬伤）时不要进入全量 UI 重写。
