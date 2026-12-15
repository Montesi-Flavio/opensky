# iCode Dive — Flutter desktop shell

Flutter port of the Electron shell in `../desktop`. Like the Electron shell it is
a pure UI: all logic stays in the Go sidecar, which it starts and drives over
JSON-RPC 2.0 on NDJSON stdio. The sidecar protocol is unchanged.

| Electron (`../desktop`)                         | Flutter (`lib/`)                                               |
| ----------------------------------------------- | -------------------------------------------------------------- |
| `src/main/sidecar.ts`                           | `src/sidecar_client.dart`                                      |
| `src/main/main.ts` (paths, args, power blocker) | `src/paths.dart`, `src/keep_awake.dart`, `main.dart`           |
| `src/shared/rpc.ts`                             | `src/models.dart`                                              |
| `src/renderer/App.tsx` state                    | `src/app_controller.dart`                                      |
| `src/renderer/App.tsx` layout + `styles.css`    | `src/ui/`, `src/theme.dart`                                    |
| `src/main/settings.ts` + `SettingsModal.tsx`    | `src/settings.dart`, `src/ui/settings_dialog.dart`             |
| `HistoryModal.tsx`                              | `src/ui/history_dialog.dart`                                   |
| `runModel.ts` + `RunSteps.tsx`                  | `src/run_model.dart`, `src/ui/run_steps.dart`                  |
| `voice/voiceController.ts` + `pcm-worklet.js`   | `src/voice_controller.dart` (`record` plugin, PCM16 at 16 kHz) |

Preload/IPC disappears: Dart talks to the sidecar process directly.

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

**Settings** (top bar) edits the model, speech-to-text and behavior settings and
saves them to `settings.json`; saving restarts the sidecar with the new flags.
It is refused while a task or voice session is running. API keys are never
stored: the file only holds the *name* of the environment variable to read.
Environment variables (`ICODE_DIVE_PROVIDER`, `ICODE_DIVE_MODEL`,
`ICODE_DIVE_POLICY`, `ICODE_DIVE_PTT=off`, `ICODE_DIVE_STT_*`, …) still win over
the file, and the dialog lists the ones that are set. `ICODE_DIVE_SIDECAR` and
`ICODE_DIVE_BRIDGE` work as in the Electron shell. Local whisper is offered when
its `manifest.json` points at an installed binary and model, or when
`ICODE_DIVE_WHISPER_BIN`/`_MODEL` are set. Release builds only look next to the
exe (`sidecar/` and `whisper/`); debug builds use `../sidecar/bin/` of this repo.

**History** (top bar) lists the last 100 runs from the sidecar data directory,
with readable steps, approvals, frames and raw events, and can clear them.
**Check model** in the Runtime panel calls `model.check` on the running sidecar.

Everything lives in `%APPDATA%\dev.opensky\icode_dive_desktop\`: `settings.json`,
`data/` (runs and frames) and `logs/sidecar.log`. It is separate from the
Electron shell's `%APPDATA%\icode-dive-desktop\`.

## Known differences from the Electron shell

- No tray, Dive Bar or HUD: the app is a single window, and the readable step
  view is only in History (the main window keeps the raw timeline).
- The release build bundles the sidecar but not whisper; copy
  `sidecar/bin/whisper/` next to the exe as `whisper/` to use it.

- Microphone capture uses the `record` plugin instead of WebRTC, so echo
  cancellation and noise suppression depend on the platform's capture stack.
- Only the Windows runner is generated. `flutter create --platforms=linux,macos .`
  adds the others; macOS also needs the microphone entitlement.
