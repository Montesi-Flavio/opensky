# iCode Dive — Flutter desktop shell

Flutter port of the Electron shell in `../desktop`. Like the Electron shell it is
a pure UI: all logic stays in the Go sidecar, which it starts and drives over
JSON-RPC 2.0 on NDJSON stdio. The sidecar protocol is unchanged.

Like upstream v0.3, the app is **realtime-only**: one realtime model (Qwen-Omni
Realtime, Gemini Live, or the offline Mock Live) handles audio, optional
active-window frames and policy-gated tool calls through the sidecar's `live.*`
methods (`live.providers.list`, `live.start`, `live.audio`, `live.text`,
`live.interrupt`, `live.stop`, notifications on `live.event`). There is no
whisper/speech-to-text step, push-to-talk, text planning model, `task.submit`,
dry-run preview or model check any more.

**Claude (fork addition, experimental).** The sidecar also lists a `claude`
provider (`internal/live/providers/claude.go`). Claude has no realtime audio
API, so this provider is turn-based: each typed turn (or spoken one, see below)
goes to the Claude Messages API with the latest active-window frame, the reply
streams back as text (no spoken replies), and `tool_use` blocks run through the
same policy/approval tool bridge as the other providers. Models: Claude Opus 5.5
(default), Sonnet 5.5, Haiku 5.5; the key comes from the Claude Console and is
stored like the other live keys. Voice input needs a local
[whisper.cpp](https://github.com/ggml-org/whisper.cpp) binary and model:
set `ICODE_DIVE_WHISPER_BIN` and `ICODE_DIVE_WHISPER_MODEL` (optionally
`ICODE_DIVE_WHISPER_LANG`, default `auto`) before starting the app. Without
them the mic shows a hint and only typed turns work.

| Electron (`../desktop`)                         | Flutter (`lib/`)                                               |
| ----------------------------------------------- | -------------------------------------------------------------- |
| `src/main/sidecar.ts`                           | `src/sidecar_client.dart`                                      |
| `src/main/main.ts` (windows, tray, hotkey)      | `src/shell/shell_controller.dart`, `windows/runner/dive_shell.*` |
| `src/main/main.ts` (paths, args, power blocker) | `src/paths.dart`, `src/keep_awake.dart`, `main.dart`           |
| `src/main/overlay.ts`, `confirmPill.ts`         | `src/shell/overlay_manager.dart`, `confirm_pill_manager.dart`  |
| `src/shared/rpc.ts`, `bar.ts`, `overlay.ts`, `pill.ts` | `src/models.dart`, `src/shell/protocol.dart`            |
| `src/renderer/App.tsx` (Console)                | `src/app_controller.dart`, `src/console/console_page.dart`     |
| `ConsoleSidebar.tsx`, `TaskDetail.tsx`          | `src/console/console_sidebar.dart`, `task_detail.dart`         |
| `src/main/settings.ts` + `SettingsView.tsx`     | `src/settings.dart`, `src/settings_meta.dart`, `src/console/settings_view.dart` |
| `BarApp.tsx`, `PillApp.tsx`, `OverlayApp.tsx`   | `src/popups/bar_app.dart`, `pill_app.dart`, `overlay_app.dart` |
| `runModel.ts`, `taskLog.ts`, `RunSteps.tsx`     | `src/run_model.dart`, `src/task_log.dart`, `src/ui/run_steps.dart` |
| `live/liveController.ts` + `pcm-worklet.js`     | `src/live_controller.dart` (`record` plugin, PCM16 at 16 kHz, 20 ms frames) |
| `<audio>` playback of `output_audio`            | `windows/runner/audio_output.*` (waveOut, via `audio.play`/`audio.stop` on `dive/shell`) |
| `OnboardingApp.tsx` (setup guide)               | `src/onboarding/onboarding_page.dart`, `onboarding_host.dart`  |
| `src/main/secrets.ts` (`safeStorage`)           | `src/secrets.dart` + DPAPI in `windows/runner/dive_shell.cpp`  |
| `TitleBar.tsx`                                  | `src/console/title_bar.dart`                                   |

Preload disappears: the Console's Dart code talks to the sidecar directly.

## Windows and processes

On first launch the main window shows the **setup guide** in four steps: Model
(realtime provider, API key, Qwen workspace ID and region, screen sharing),
Environment (runtime, screen capture and microphone checks), Safety (approval
policy) and Done; closing it quits, finishing it starts the app. **Settings →
About → Open setup guide** runs it again, and closing it then returns to the
Console. Electron uses a separate window for the guide; here it takes over the
main window (520×600, not resizable) because the main engine already owns the
sidecar and the realtime session.

After that, like the Electron shell, the app starts with the **Dive Bar** at the
top of the primary screen. The mic button (or typing in the bar) opens a realtime
session; the bar shows the transcript, the model's state, **Interrupt**/**Stop**
and the approval card, and `Esc` stops the session. The **Console** window opens
from the bar (History, Settings), from the tray icon, or with a second launch of
the exe. Closing the
Console hides it to the tray; **Quit** in the tray menu exits. `Ctrl+Alt+Space`
shows and focuses the Dive Bar, and only one instance runs at a time.

The Dive Bar, the Confirm Pill and the Dive Overlay (one per display) each run
in **their own process**: the main process starts the same exe again with
`--dive-popup=<id>` and drives it over a pipe (`windows/runner/popup_*`). Flutter
engines in one process share ANGLE's D3D11 device, and their raster threads
crash when two windows draw at once, so popups cannot be extra engines in the
main process. A job object ends the popup processes with the main one, and a
popup that crashes is started again.

The Console window is frameless, with its own title bar (drag, double-click to
maximize, minimize/maximize/close). The native side removes the caption in
`WM_NCCALCSIZE` and keeps the resize borders.

The Console engine owns all the state (sidecar, realtime session, approvals);
popups only render what it sends them (`src/shell/protocol.dart`) and report
clicks back. In Electron the Bar renderer owns the `LiveController`; here the
main engine owns it (`AppController`) because the bar is a separate process, and
the bar drives it with `liveMic`/`liveText`/`liveInterrupt`/`liveStop` requests
while the main engine forwards every `live.event` (except audio) to it.

Every window is excluded from screen capture (`WDA_EXCLUDEFROMCAPTURE`) so the
model never sees it. Turn this off in **Settings → Privacy & Logs**, or for one
launch with `ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1` (demos, recordings,
screenshots).

## Requirements

- Flutter 3.50+ (Dart 3.14+)
- Visual Studio with the **Desktop development with C++** workload
- Windows **Developer Mode** on (plugins need symlinks): `start ms-settings:developers`
- Go 1.26+ to build the sidecar

## Run

```bash
# 1. Build the sidecar
cd ../sidecar && go build -o bin/icode-dive-sidecar.exe ./cmd/sidecar

# 2. Run the app (debug finds ../sidecar/bin automatically)
cd ../desktop_flutter
flutter run -d windows

# Tests (one of them starts the real sidecar with the mock bridge)
flutter analyze
flutter test

# Release build; the sidecar is copied to build/windows/x64/runner/Release/sidecar/
flutter build windows --release
```

### Smoke test

`tool/smoke.ps1` checks a release build the way `desktop/scripts/package.mjs`
checks the Electron package: it starts the exe with `ICODE_DIVE_SMOKE=1`, the
mock bridge and a throwaway profile (`--user-data-dir=`), and the app checks
that the sidecar answers and that the Dive Bar exists and renders. It saves a PNG of the bar
(`build/windows/x64/runner/smoke/smoke-bar.png`), prints `ICODE_DIVE_SMOKE_OK`
or `ICODE_DIVE_SMOKE_FAILED: …` and exits with 0 or 1.

```powershell
flutter build windows --release
powershell -ExecutionPolicy Bypass -File tool\smoke.ps1
```

## Settings and history

**Settings** in the Console has the groups Model (provider, API key, Qwen
workspace ID, readiness line, advanced model/region, spoken replies, screen
sharing), Approval & Safety, Desktop & Bridge, Privacy & Logs and About, and
saves to `settings.json`; saving restarts the sidecar with the new flags
(`--policy`, `--data-dir`, `--bridge`). It is refused while a realtime session
is active.

The **live API key** is entered in the setup guide or in Settings → Model. It is
encrypted with Windows DPAPI (current user) into `secrets.json` (`liveApiKey`)
and never written to `settings.json`, logs or the screen; the sidecar gets it in
its own environment as `ICODE_DIVE_LIVE_API_KEY`. An old `apiKeyEnv` field is
removed from `settings.json` on load. Mock Live needs no key.

Environment variables do not override the saved model settings. Only these
launch switches remain: `ICODE_DIVE_SIDECAR`, `ICODE_DIVE_BRIDGE`,
`ICODE_DIVE_CONFIRM_TIMEOUT_MS`, `ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1`,
`ICODE_DIVE_SKIP_ONBOARDING=1` and `ICODE_DIVE_SMOKE=1` (both skip the setup
guide; the second runs the smoke test, with `ICODE_DIVE_SMOKE_SCREENSHOT=<png>`).
`--user-data-dir=<folder>` uses another profile instead of `%APPDATA%`, with its
own single-instance lock. Release builds only look for the sidecar next to the
exe (`sidecar/`); debug builds use `../sidecar/bin/` of this repo.

The Console sidebar lists the last 100 saved sessions from the sidecar data
directory, grouped by day and searchable (`/`). A session shows its
readable steps, frames, plan and raw events, with **Copy log**, **Copy JSONL**
and **Open folder**. **Replay dry-run** steps through a saved run (900 ms per
step, pause/stop, click a step to jump) and rings each click target on its frame;
nothing is clicked or typed.

Everything lives in `%APPDATA%\dev.opensky\icode_dive_desktop\`: `settings.json`,
`secrets.json`, `data/` (runs and frames) and `logs/sidecar.log`. It is separate from the
Electron shell's `%APPDATA%\icode-dive-desktop\`.

## Known differences from the Electron shell

- Each popup is a separate process (see above), so the app uses more memory
  than one process with several windows would.
- There is no installer yet: upstream packages Electron with NSIS
  (`electron-builder`); here the release folder is the app. The smoke test is
  ported (`tool/smoke.ps1`).
- Microphone capture uses the `record` plugin instead of WebRTC, so echo
  cancellation and noise suppression depend on the platform's capture stack.
- Spoken replies (`output_audio`) play through native waveOut in the runner
  instead of Web Audio.
- The realtime session lives in the main engine, not in the Dive Bar (see
  above).
- Only the Windows runner is generated. `flutter create --platforms=linux,macos .`
  adds the others; macOS also needs the microphone entitlement, and the popup
  windows, tray and hotkey are Windows-only.
