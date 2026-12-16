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
| `OnboardingApp.tsx` (setup guide)               | `src/onboarding/onboarding_page.dart`, `onboarding_host.dart`  |
| `src/main/secrets.ts` (`safeStorage`)           | `src/secrets.dart` + DPAPI in `windows/runner/dive_shell.cpp`  |
| `TitleBar.tsx`                                  | `src/console/title_bar.dart`                                   |

Preload disappears: the Console's Dart code talks to the sidecar directly.

## Windows and processes

On first launch the main window shows the **setup guide** (model and API key,
runtime and microphone check, a voice test, the approval policy and a dry run);
closing it quits, finishing it starts the app. **Settings → General → Open setup
guide** runs it again, and closing it then returns to the Console. Electron uses
a separate window for the guide; here it takes over the main window (520×600,
not resizable) because the main engine already owns the sidecar and the voice
session.

After that, like the Electron shell, the app starts with the **Dive Bar** at the
top of the primary screen; the **Console** window opens from the bar (History, Settings,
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

The Console window is frameless, with its own title bar (drag, double-click to
maximize, minimize/maximize/close). The native side removes the caption in
`WM_NCCALCSIZE` and keeps the resize borders.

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
# (and whisper to whisper/ when sidecar/bin/whisper was fetched)
flutter build windows --release
```

### Smoke test

`tool/smoke.ps1` checks a release build the way `desktop/scripts/package.mjs`
checks the Electron package: it starts the exe with `ICODE_DIVE_SMOKE=1`, the
mock bridge and a throwaway profile (`--user-data-dir=`), and the app checks
that the sidecar answers, that the Dive Bar exists and renders, and that
whisper.cpp is there. It saves a PNG of the bar
(`build/windows/x64/runner/smoke/smoke-bar.png`), prints `ICODE_DIVE_SMOKE_OK`
or `ICODE_DIVE_SMOKE_FAILED: …` and exits with 0 or 1.

```powershell
node ..\sidecar\scripts\fetch-whisper.mjs --platform win32-x64 --model base   # once
flutter build windows --release
powershell -ExecutionPolicy Bypass -File tool\smoke.ps1
```

## Settings and history

**Settings** in the Console edits the model, speech-to-text, approval and
privacy settings and saves them to `settings.json`; saving restarts the sidecar
with the new flags. It is refused while a task or voice session is running.

The **API key** is entered in the setup guide or in Settings → Model & Protocol.
It is encrypted with Windows DPAPI (current user) into `secrets.json` and never
written to `settings.json`, logs or the screen; the sidecar gets it in its own
environment as `ICODE_DIVE_API_KEY` (`--api-key-env`). An old `apiKeyEnv` field
is removed from `settings.json` on load.

Environment variables no longer override the saved model settings. Only these
launch switches remain: `ICODE_DIVE_SIDECAR`, `ICODE_DIVE_BRIDGE`,
`ICODE_DIVE_STT_PROVIDER`, `ICODE_DIVE_PTT=off`, `ICODE_DIVE_WHISPER_BIN`/`_MODEL`,
`ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1`, `ICODE_DIVE_SKIP_ONBOARDING=1` and
`ICODE_DIVE_SMOKE=1` (both skip the setup guide; the second runs the smoke test,
with `ICODE_DIVE_SMOKE_SCREENSHOT=<png>`). `--user-data-dir=<folder>` uses
another profile instead of `%APPDATA%`, with its own single-instance lock. Local whisper is offered when its `manifest.json` points at an installed
binary and model, or when `ICODE_DIVE_WHISPER_BIN`/`_MODEL` are set. Release
builds only look next to the exe (`sidecar/` and `whisper/`); debug builds use
`../sidecar/bin/` of this repo.

The Console sidebar lists the current task and the last 100 runs from the
sidecar data directory, grouped by day and searchable (`/`). A task shows its
readable steps, frames, plan and raw events, with **Copy log**, **Copy JSONL**
and **Open folder**. **Replay dry-run** steps through a saved run (900 ms per
step, pause/stop, click a step to jump) and rings each click target on its frame;
nothing is clicked or typed.

The setup guide's **dry run** uses the sidecar's `preview.start`: the guide
hides, the foreground window is observed once, and the planned actions come back
as `planned` steps ("Would click …") and as marks on the overlay. Nothing is
executed or saved to history. It needs a sidecar from upstream UI-4.2 or later.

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
- Only the Windows runner is generated. `flutter create --platforms=linux,macos .`
  adds the others; macOS also needs the microphone entitlement, and the popup
  windows, tray and hotkey are Windows-only.
