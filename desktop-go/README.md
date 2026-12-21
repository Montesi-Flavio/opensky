# desktop-go — MyGo migration workspace

This module holds the standalone Phase 0 capability probes and the Phase 1 Go
host skeleton for evaluating a full MyGo migration of the iCode Dive desktop
shell. It does not modify the Electron `desktop/` app, the sidecar protocol, or
release packaging.

- MyGo version: `github.com/egoist/mygo v1.0.0-beta.14` (MIT)
- Go version: `1.27.3+` (MyGo minimum)
- Build: `CGO_ENABLED=0`, six desktop targets
- Reference implementation: [Dive Makeup](https://github.com/web-casa/divemakeup)

## Build and test

```bash
cd desktop-go
gofmt -l .
go vet ./...
go test -race ./...
go build ./cmd/dive-probe
./scripts/cross-build.sh
```

If the local Go toolchain is older than 1.27.3, `GOTOOLCHAIN=auto` downloads the
required toolchain from `go.mod`.

## Probes

Every subcommand writes one JSON report to stdout and exits non-zero on failure.

```bash
# Transparent, click-through, non-focusing per-display overlay
go run ./cmd/dive-probe overlay --duration 6s

# Floating Dive Bar probe: drag handle, native tooltip, 3s click-through toggle
go run ./cmd/dive-probe bar --duration 8s

# Host probe: displays/cursor, tray, global shortcut, optional content protection
# and OS credential-store round trip
go run ./cmd/dive-probe host --duration 8s --secrets

# Host + overlays on every display
go run ./cmd/dive-probe all --duration 6s

# Microphone capture + optional playback (real audio hardware)
go run ./cmd/dive-probe audio --duration 3s --play

# Spawn the existing sidecar binary and exercise ping/config.get/window.active
(cd ../sidecar && go build -o bin/icode-dive-sidecar ./cmd/sidecar)
go run ./cmd/dive-probe sidecar --binary ../sidecar/bin/icode-dive-sidecar --bridge mock
```

## Phase 1 host core

`cmd/icode-dive` is the minimal Go host skeleton:

- Electron-compatible userData paths (`icode-dive-desktop`), `settings.json`
  normalization/validation/atomic save, and `secrets.json` legacy detection
- OS credential store wrapper (`MyGo.Secrets`) plus memory store for tests
- Sidecar supervisor: process launch, `ICODE_DIVE_LIVE_API_KEY` injection,
  log file, status callbacks, ping/config refresh, restart, live-event
  forwarding and clean shutdown
- Minimal native status window in default mode

Headless host smoke (works without GTK/audio hardware):

```bash
cd desktop-go
(cd ../sidecar && go build -o /tmp/icode-dive-sidecar ./cmd/sidecar)
go run ./cmd/icode-dive --smoke --sidecar /tmp/icode-dive-sidecar --ping-timeout 10s
```

The smoke report verifies `ping`, `config.get`, `window.active`, settings
snapshot and clean sidecar shutdown. `go test -race ./...` covers paths,
settings compatibility, secret detection, supervisor lifecycle and probes.

## Phase 0 manual checks

Run the window probes on each target OS and record pass/fail:

- **overlay**: transparent pixels show the desktop; marker/border visible on every
  display; clicks pass through; window never takes focus; stays above apps;
  content protection hides it from screenshots/recordings.
- **bar**: transparent floating pill; dragging the blue dot moves the window;
  native tooltip appears on hover; clicking "Click-through 3s" makes clicks pass
  through for 3 seconds and then restores input.
- **host**: tray icon and Quit menu; `CmdOrCtrl+Shift+Space` increments the
  shortcut press count in the title; displays/cursor values match the desktop;
  `--secrets` round-trips the OS credential store.
- **audio**: device list populated; 16 kHz mono PCM16 capture completes with
  non-zero bytes; `--play` replays the captured audio; permission denial returns
  a clear error.
- **sidecar**: report is `ok: true` with `ping`, `config`, `activeWindow` and a
  clean shutdown time.

Automated headless checks cover overlay transparency pixels, window option
flags, the JSON-RPC client/process lifecycle, and fake-audio capture RMS. Real
window/audio behavior still needs one manual run on Windows, macOS and Linux
(X11/Wayland).

## Stop conditions

If any of these fail without a clear workaround, stop before a full UI rewrite:

- transparent/non-focusing click-through overlay on two or more target platforms
- content protection behavior on required platforms
- microphone capture/playback/device switching behavior on required platforms
- sidecar child-process JSON-RPC integration
- six-target `CGO_ENABLED=0` compilation
