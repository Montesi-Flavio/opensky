const updateFeed = process.env.ICODE_DIVE_UPDATE_FEED || '';

module.exports = {
  appId: 'dev.icode.dive',
  productName: 'iCode Dive',
  copyright: 'Copyright © 2026 iCode contributors',
  // A release build embeds the update feed in resources/app-update.yml so
  // electron-updater checks the same GitHub releases. E2E/local builds can
  // override it with ICODE_DIVE_UPDATE_FEED.
  publish: updateFeed
    ? [{ provider: 'generic', url: updateFeed }]
    : [{ provider: 'github', owner: 'icodehq', repo: 'icode-dive', releaseType: 'release' }],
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
    { from: 'build/stage/agent-host', to: 'agent-host' },
    // The Agent Host runtime dependency is staged outside a source
    // node_modules directory and mapped to its final node_modules path.
    // electron-builder filters a root-level node_modules in extraResources.
    { from: 'build/stage/agent-host-zod', to: 'agent-host/node_modules/zod' },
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
  mac: {
    // DMG is the download installer; zip + latest-mac.yml are required by
    // electron-updater on macOS.
    target: [{ target: 'dmg' }, { target: 'zip' }],
    category: 'public.app-category.utilities',
    icon: 'icon.png',
    artifactName: 'iCode-Dive-${version}-mac-${arch}.${ext}',
    identity: null,
  },
  linux: {
    target: [{ target: 'AppImage' }],
    executableName: 'icode-dive',
    category: 'Utility',
    icon: 'icon.png',
    artifactName: 'iCode-Dive-${version}-linux-${arch}.${ext}',
  },
  asar: true,
  npmRebuild: false,
};
