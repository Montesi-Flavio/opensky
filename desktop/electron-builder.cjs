module.exports = {
  appId: 'dev.icode.dive',
  productName: 'iCode Dive',
  copyright: 'Copyright © 2026 iCode contributors',
  directories: {
    output: 'release',
    buildResources: 'build',
  },
  files: [
    'dist/**/*',
    'package.json',
  ],
  extraResources: [
    { from: 'build/stage/sidecar', to: 'sidecar' },
    { from: 'build/stage/whisper', to: 'whisper' },
    { from: 'build/stage/LICENSE', to: 'LICENSE' },
    { from: 'build/stage/THIRD_PARTY_NOTICES.md', to: 'THIRD_PARTY_NOTICES.md' },
    { from: 'build/stage/icon.png', to: 'icon.png' },
  ],
  win: {
    target: [{ target: 'nsis', arch: ['x64'] }],
    icon: 'icon.png',
    artifactName: 'iCode-Dive-${version}-win-${arch}-setup.${ext}',
  },
  nsis: {
    oneClick: false,
    perMachine: false,
    allowToChangeInstallationDirectory: true,
    createDesktopShortcut: true,
    createStartMenuShortcut: true,
    shortcutName: 'iCode Dive',
    uninstallDisplayName: 'iCode Dive',
  },
  asar: true,
  npmRebuild: false,
};
