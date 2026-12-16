# iCode Dive — Flutter desktop shell

Flutter port of the Electron shell in `../desktop`. Like the Electron shell it is
a pure UI: all logic stays in the Go sidecar, which it starts and drives over
JSON-RPC 2.0 on NDJSON stdio. The sidecar protocol is unchanged.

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
| `voice/voiceController.ts` + `pcm-worklet.js`   | `src/voice_controller.dart` (`record` plugin, PCM16 at 16 kHz) |

Preload disappears: the Console's Dart code talks to the sidecar directly.

## Windows and processes

Like the Electron shell, the app starts with the **Dive Bar** at the top of the
primary screen; the **Console** window opens from the bar (History, Settings,
Details), from the tray icon, or with a second launch of the exe. Closing the
Console hides it to the tray; **Quit** in the tray menu exits. `Ctrl+Alt+Space`
shows and focuses the Dive Bar, and only one instance runs at a time.

The Dive Bar, the Confirm Pill and the Dive Overlay (one per display) each run
in **their own process**: the main process starts the same exe again with
`--dive-popup=<id>` and drives it over a pipe (`windows/runner/popup_*`). Flutter
engines in one process share ANGLE's D3D11 device, and their raster threads
crash when two windows draw at once, so popups cannot be extra engines in the
main process. A job object ends the popup processes with the main one, and a
popup that crashes is started again.

The Console engine owns all the state (sidecar, voice, approvals) like
Electron's main process; popups only render what it sends them
(`src/shell/protocol.dart`) and report clicks back.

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

## Settings and history

**Settings** in the Console edits the model, speech-to-text, approval and
privacy settings and saves them to `settings.json`; saving restarts the sidecar
with the new flags. It is refused while a task or voice session is running. API
keys are never stored: the file only holds the *name* of the environment
variable to read. Environment variables (`ICODE_DIVE_PROVIDER`,
`ICODE_DIVE_MODEL`, `ICODE_DIVE_POLICY`, `ICODE_DIVE_PTT=off`,
`ICODE_DIVE_STT_*`, …) still win over the file, and the fields they set are
locked. `ICODE_DIVE_SIDECAR` and `ICODE_DIVE_BRIDGE` work as in the Electron
shell. Local whisper is offered when its `manifest.json` points at an installed
binary and model, or when `ICODE_DIVE_WHISPER_BIN`/`_MODEL` are set. Release
builds only look next to the exe (`sidecar/` and `whisper/`); debug builds use
`../sidecar/bin/` of this repo.

The Console sidebar lists the current task and the last 100 runs from the
sidecar data directory, grouped by day and searchable (`/`). A task shows its
readable steps, frames, plan and raw events, with **Copy log**, **Copy JSONL**
and **Open folder**.

Everything lives in `%APPDATA%\dev.opensky\icode_dive_desktop\`: `settings.json`,
`data/` (runs and frames) and `logs/sidecar.log`. It is separate from the
Electron shell's `%APPDATA%\icode-dive-desktop\`.

## Known differences from the Electron shell

- Each popup is a separate process (see above), so the app uses more memory
  than one process with several windows would.
- The release build bundles the sidecar but not whisper; copy
  `sidecar/bin/whisper/` next to the exe as `whisper/` to use it.
- Microphone capture uses the `record` plugin instead of WebRTC, so echo
  cancellation and noise suppression depend on the platform's capture stack.
- Only the Windows runner is generated. `flutter create --platforms=linux,macos .`
  adds the others; macOS also needs the microphone entitlement, and the popup
  windows, tray and hotkey are Windows-only.
