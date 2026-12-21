# MyGo Phase 0 报告

状态：自动化验证已通过；真实桌面/音频手动验收待完成。
日期：2026-12-21
实现目录：`desktop-go/`（`cmd/dive-probe`）

## 自动化结果

| 检查 | 结果 |
|---|---|
| Go toolchain | 1.27.3（`GOTOOLCHAIN=auto` 自动获取） |
| MyGo | `github.com/egoist/mygo v1.0.0-beta.14` |
| `gofmt -l .` | 通过 |
| `go vet ./...` | 通过 |
| `go test -race ./...` | 通过（desktopui / audio / sidecarclient） |
| `CGO_ENABLED=0` 六目标交叉编译 | 通过：darwin amd64/arm64、windows amd64/arm64、linux amd64/arm64 |
| 二进制大小（Linux amd64 probe，`-trimpath`） | ~19 MB |
| 真实 sidecar RPC probe | 通过：`ping`、`config.get`、`window.active`、正常退出（shutdown ~1ms） |
| 透明 Overlay Alpha=0 像素测试 | 通过（`ui.Tester`） |
| Fake 麦克风采集（16 kHz PCM16，RMS/帧数） | 通过 |
| JSON-RPC 乱序响应/通知/错误/超时测试 | 通过 |
| Sidecar 子进程启动/关闭测试 | 通过（测试二进制 helper 模拟） |

### 本机 WSL 限制

当前 WSL 环境：

- 缺少 `libgtk-4.so.1`（GTK 4.14+），真实窗口探针在 `mygo.App.Run` 初始化时失败：
  `cannot load libgtk-4.so.1`
- 没有可用的音频输入设备，`dive-probe audio` 返回清晰的
  `audiocapture: no audio input device available` 错误（符合预期）

因此真实窗口/音频行为需要在带 GTK 4 + 音频设备的 Linux、Windows 10/11、macOS 14+ 上运行手动验收；不能在本次 WSL 自动结果中据此判定失败。

## 手动验收矩阵（待填写）

| 项目 | Windows 10/11 | macOS 14+ | Linux X11 | Linux Wayland |
|---|---|---|---|---|
| Overlay：透明、置顶、点击穿透、不抢焦点 | 待测 | 待测 | 待测 | 待测 |
| Overlay：逐显示器 bounds/DPI | 待测 | 待测 | 待测 | 待测 |
| Content protection 截屏/录屏排除 | 待测 | 待测 | 待测 | 待测 |
| Bar：透明、拖动、tooltip、3s 点击穿透切换 | 待测 | 待测 | 待测 | 待测 |
| Host：托盘/菜单、全局快捷键 `CmdOrCtrl+Shift+Space` | 待测 | 待测 | 待测 | 待测 |
| Host：`--secrets` OS 凭据读写 | 待测 | 待测 | 待测 | 待测 |
| Audio：设备枚举、采集、播放、权限错误 | 待测 | 待测 | 待测 | 待测 |
| Sidecar：真实二进制 probe | 待测 | 待测 | 待测 | 待测 |

## 手动验收命令

```bash
cd desktop-go

# Overlay
go run ./cmd/dive-probe overlay --duration 6s

# Bar
go run ./cmd/dive-probe bar --duration 8s

# Host + tray/shortcut/content protection + optional OS secrets
go run ./cmd/dive-probe host --duration 8s --secrets

# Combined host + overlays
go run ./cmd/dive-probe all --duration 6s

# Audio capture + playback
go run ./cmd/dive-probe audio --duration 3s --play

# Existing sidecar child process
(cd ../sidecar && go build -o bin/icode-dive-sidecar ./cmd/sidecar)
go run ./cmd/dive-probe sidecar --binary ../sidecar/bin/icode-dive-sidecar --bridge mock
```

## Phase 0 结论（待手动矩阵后填写）

- 继续 / 调整 / 停止：待定
- 已知需求修改：
- 备注：
