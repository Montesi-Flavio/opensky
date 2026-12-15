# Third-party notices

iCode Dive is licensed under the Apache License 2.0 (see `LICENSE`).
Release builds bundle third-party software, including:

| Component | License | Project |
|---|---|---|
| Electron / Chromium / Node.js | MIT / BSD-style / MIT | https://github.com/electron/electron |
| React, React DOM | MIT | https://github.com/facebook/react |
| whisper.cpp (whisper-server, ggml) | MIT | https://github.com/ggml-org/whisper.cpp |
| OpenAI Whisper GGML model weights | MIT | https://github.com/openai/whisper |
| OpenBLAS | BSD-3-Clause | https://github.com/OpenMathLib/OpenBLAS |
| SDL2 | zlib | https://github.com/libsdl-org/SDL |

Build-time tooling (TypeScript, Vite, electron-builder, NSIS and related
packages) is used under its respective license and is not part of the iCode
Dive source license.

The full license texts for bundled third-party components are available from
the upstream projects linked above. When redistributing a packaged build,
keep `LICENSE`, this notice file, and the bundled component license files.
