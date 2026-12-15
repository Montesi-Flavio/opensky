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

The same environment variables as the Electron shell apply: `ICODE_DIVE_SIDECAR`,
`ICODE_DIVE_POLICY`, `ICODE_DIVE_BRIDGE`, `ICODE_DIVE_PTT=off`, and the
`ICODE_DIVE_STT_*` variables read by the sidecar.

Data and logs go to `%APPDATA%\dev.opensky\icode_dive_desktop\` (`data/`, `logs/sidecar.log`).

## Known differences from the Electron shell

- Microphone capture uses the `record` plugin instead of WebRTC, so echo
  cancellation and noise suppression depend on the platform's capture stack.
- Only the Windows runner is generated. `flutter create --platforms=linux,macos .`
  adds the others; macOS also needs the microphone entitlement.
