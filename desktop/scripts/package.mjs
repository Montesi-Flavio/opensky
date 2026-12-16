import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const desktopDir = path.resolve(scriptDir, '..');
const rootDir = path.resolve(desktopDir, '..');
const sidecarDir = path.join(rootDir, 'sidecar');
const buildDir = path.join(desktopDir, 'build');
const stageDir = path.join(buildDir, 'stage');
const releaseDir = path.join(desktopDir, 'release');
const whisperDir = path.join(sidecarDir, 'bin', 'whisper');

const args = process.argv.slice(2);
function flag(name) {
  return args.includes(name);
}
function option(name, fallback) {
  const index = args.indexOf(name);
  if (index < 0 || index + 1 >= args.length) {
    return fallback;
  }
  return args[index + 1];
}

const platformArg = option('--platform', process.platform);
const archArg = option('--arch', process.arch);
const platform = platformArg === 'win32' ? 'win' : platformArg === 'darwin' ? 'mac' : platformArg;
const arch = archArg === 'amd64' ? 'x64' : archArg;
const skipBuild = flag('--skip-build');
const skipSmoke = flag('--skip-smoke');

const runtimePlatform = { win: 'win32', mac: 'darwin', linux: 'linux' }[platform];
if (!runtimePlatform || !['x64', 'arm64'].includes(arch)) {
  throw new Error(`unsupported package target: platform=${platformArg}, arch=${archArg}`);
}
if (platform !== { win32: 'win', darwin: 'mac', linux: 'linux' }[process.platform]) {
  throw new Error(`packaging must run on the target OS (host=${process.platform}, requested=${runtimePlatform})`);
}
if (arch !== process.arch) {
  throw new Error(`packaging must run with a native ${arch} toolchain (host=${process.arch}, requested=${arch})`);
}
const sidecarName = platform === 'win' ? 'icode-dive-sidecar.exe' : 'icode-dive-sidecar';
const whisperKey = `${runtimePlatform}-${arch}`;
const smokeScreenshotName = platform === 'win' ? 'smoke-bar.png' : `smoke-bar-${platform}-${arch}.png`;

function fail(message) {
  throw new Error(message);
}

function requireFile(filePath, hint) {
  if (!fs.existsSync(filePath)) {
    fail(`missing ${filePath}${hint ? `\n${hint}` : ''}`);
  }
  if (fs.statSync(filePath).isFile() && fs.statSync(filePath).size === 0) {
    fail(`empty file: ${filePath}`);
  }
}

function run(command, commandArgs, options = {}) {
  const result = spawnSync(command, commandArgs, {
    cwd: options.cwd ?? desktopDir,
    stdio: 'inherit',
    env: options.env ?? process.env,
  });
  if (result.error) {
    throw result.error;
  }
  if (result.status !== 0) {
    throw new Error(`${command} ${commandArgs.join(' ')} exited with code ${result.status}`);
  }
}

function nodeBin(...parts) {
  return path.join(desktopDir, 'node_modules', ...parts);
}

function buildDesktop() {
  const tsc = nodeBin('typescript', 'bin', 'tsc');
  run(process.execPath, [tsc, '-p', 'tsconfig.main.json', '--noEmit']);
  run(process.execPath, [tsc, '-p', 'tsconfig.renderer.json', '--noEmit']);
  run(process.execPath, [tsc, '-p', 'tsconfig.main.json']);
  run(process.execPath, [nodeBin('vite', 'bin', 'vite.js'), 'build']);
}

function copyFiltered(source, destination) {
  fs.cpSync(source, destination, {
    recursive: true,
    filter: (src) => {
      const normalized = src.split(path.sep).join('/');
      return !normalized.includes('/.cache') && !normalized.endsWith('.zip');
    },
  });
}

function prepareStage() {
  const sidecarBinary = path.join(sidecarDir, 'bin', sidecarName);
  requireFile(
    sidecarBinary,
    'Run "npm run build:sidecar" (or omit --skip-build) before packaging.',
  );

  const manifestPath = path.join(whisperDir, 'manifest.json');
  requireFile(
    manifestPath,
    `Run "node sidecar/scripts/fetch-whisper.mjs --platform ${whisperKey} --model base" before packaging.`,
  );
  const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8'));
  const binaryEntry = manifest?.binaries?.[whisperKey]?.path;
  const modelName = manifest?.defaultModel ?? 'base';
  const modelEntry = manifest?.models?.[modelName]?.path;
  if (!binaryEntry || !modelEntry) {
    fail(`whisper manifest is missing ${whisperKey} binary or default model paths`);
  }
  requireFile(path.join(whisperDir, binaryEntry));
  requireFile(path.join(whisperDir, modelEntry));

  requireFile(path.join(desktopDir, 'dist', 'renderer', 'onboarding.html'), 'Run the desktop build before packaging.');

  const licensePath = path.join(rootDir, 'LICENSE');
  const noticesPath = path.join(rootDir, 'THIRD_PARTY_NOTICES.md');
  const iconSource = path.join(rootDir, 'assets', 'logo', 'opensky-icon.png');
  requireFile(licensePath);
  requireFile(noticesPath);
  requireFile(iconSource);

  fs.rmSync(buildDir, { recursive: true, force: true });
  fs.mkdirSync(path.join(stageDir, 'sidecar'), { recursive: true });
  const stagedSidecar = path.join(stageDir, 'sidecar', sidecarName);
  fs.copyFileSync(sidecarBinary, stagedSidecar);
  if (platform !== 'win') {
    fs.chmodSync(stagedSidecar, 0o755);
  }
  copyFiltered(whisperDir, path.join(stageDir, 'whisper'));
  if (platform !== 'win' && binaryEntry) {
    fs.chmodSync(path.join(stageDir, 'whisper', binaryEntry), 0o755);
  }
  fs.copyFileSync(licensePath, path.join(stageDir, 'LICENSE'));
  fs.copyFileSync(noticesPath, path.join(stageDir, 'THIRD_PARTY_NOTICES.md'));
  fs.copyFileSync(iconSource, path.join(stageDir, 'icon.png'));
  fs.copyFileSync(iconSource, path.join(buildDir, 'icon.png'));
}

function findDirRecursive(root, predicate) {
  const entries = fs.readdirSync(root, { withFileTypes: true });
  for (const entry of entries) {
    const full = path.join(root, entry.name);
    if (entry.isDirectory()) {
      if (predicate(full, entry.name)) return full;
      const found = findDirRecursive(full, predicate);
      if (found) return found;
    }
  }
  return null;
}

function verifyOutput() {
  let unpackedDir;
  let appExecutable;
  let resourcesDir;
  let installers;
  if (platform === 'win') {
    unpackedDir = path.join(releaseDir, 'win-unpacked');
    appExecutable = path.join(unpackedDir, 'iCode Dive.exe');
    resourcesDir = path.join(unpackedDir, 'resources');
    installers = fs
      .readdirSync(releaseDir)
      .filter((name) => name.toLowerCase().endsWith('.exe') && name.toLowerCase().includes('setup'));
    if (installers.length === 0) {
      fail('electron-builder did not produce an NSIS setup executable');
    }
  } else if (platform === 'linux') {
    unpackedDir = path.join(releaseDir, 'linux-unpacked');
    appExecutable = path.join(unpackedDir, 'icode-dive');
    resourcesDir = path.join(unpackedDir, 'resources');
    installers = fs
      .readdirSync(releaseDir)
      .filter((name) => name.toLowerCase().endsWith('.appimage'));
    if (installers.length === 0) {
      fail('electron-builder did not produce a Linux AppImage');
    }
  } else {
    const preferred = path.join(releaseDir, arch === 'arm64' ? 'mac-arm64' : 'mac', 'iCode Dive.app');
    const appBundle = fs.existsSync(preferred)
      ? preferred
      : findDirRecursive(releaseDir, (_full, name) => name === 'iCode Dive.app');
    if (!appBundle) {
      fail('electron-builder did not produce iCode Dive.app');
    }
    unpackedDir = path.dirname(appBundle);
    appExecutable = path.join(appBundle, 'Contents', 'MacOS', 'iCode Dive');
    resourcesDir = path.join(appBundle, 'Contents', 'Resources');
    installers = fs
      .readdirSync(releaseDir)
      .filter((name) => name.toLowerCase().endsWith('.dmg'));
    if (installers.length === 0) {
      fail('electron-builder did not produce a macOS DMG');
    }
  }
  const required = [
    appExecutable,
    path.join(resourcesDir, 'sidecar', sidecarName),
    path.join(resourcesDir, 'whisper', 'manifest.json'),
    path.join(resourcesDir, 'LICENSE'),
    path.join(resourcesDir, 'THIRD_PARTY_NOTICES.md'),
    path.join(resourcesDir, 'icon.png'),
  ];
  for (const filePath of required) {
    requireFile(filePath);
  }
  const manifest = JSON.parse(fs.readFileSync(path.join(resourcesDir, 'whisper', 'manifest.json'), 'utf8'));
  const binaryEntry = manifest?.binaries?.[whisperKey]?.path;
  const modelName = manifest?.defaultModel ?? 'base';
  const modelEntry = manifest?.models?.[modelName]?.path;
  if (!binaryEntry || !modelEntry) {
    fail(`packaged whisper manifest is missing ${whisperKey} binary or model`);
  }
  requireFile(path.join(resourcesDir, 'whisper', binaryEntry));
  requireFile(path.join(resourcesDir, 'whisper', modelEntry));
  for (const installer of installers) {
    requireFile(path.join(releaseDir, installer));
  }
  return { unpackedDir, appExecutable, installers: installers.sort() };
}

function runSmoke(appExecutable) {
  if (platform === 'linux' && !process.env.DISPLAY) {
    fail('packaged smoke on Linux needs a display; run under xvfb-run or pass --skip-smoke');
  }
  const smokeProfile = path.join(releaseDir, `smoke-profile-${platform}-${arch}`);
  const smokeScreenshot = path.join(releaseDir, smokeScreenshotName);
  fs.rmSync(smokeProfile, { recursive: true, force: true });
  fs.rmSync(smokeScreenshot, { force: true });
  const env = { ...process.env };
  env.ICODE_DIVE_SMOKE = '1';
  env.ICODE_DIVE_SMOKE_SCREENSHOT = smokeScreenshot;
  env.ICODE_DIVE_BRIDGE = 'mock';
  env.ICODE_DIVE_PROVIDER = 'mock';
  env.ICODE_DIVE_POLICY = 'review';
  env.ICODE_DIVE_PTT = 'off';
  env.ICODE_DIVE_STT_PROVIDER = 'mock';
  const result = spawnSync(
    appExecutable,
    [`--user-data-dir=${smokeProfile}`, '--no-sandbox', '--disable-gpu'],
    {
      cwd: path.dirname(appExecutable),
      env,
      stdio: 'inherit',
      timeout: 60_000,
    },
  );
  if (result.error) {
    throw result.error;
  }
  if (result.status !== 0) {
    fail(`packaged smoke exited with code ${result.status}`);
  }
  requireFile(smokeScreenshot);
  console.log(`PACKAGE_SMOKE_OK ${smokeScreenshot}`);
}

if (!skipBuild) {
  buildDesktop();
  run(process.execPath, [path.join('scripts', 'build-sidecar.mjs')]);
}

prepareStage();
fs.rmSync(releaseDir, { recursive: true, force: true });

const electronBuilder = nodeBin('electron-builder', 'cli.js');
requireFile(
  electronBuilder,
  'Install packaging dependencies with "npm install" before packaging.',
);
const builderArgs = ['--config', 'electron-builder.cjs', '--publish', 'never'];
if (platform === 'win') {
  builderArgs.push('--win', '--x64');
} else if (platform === 'linux') {
  builderArgs.push('--linux', '--x64');
} else {
  builderArgs.push('--mac', `--${arch}`);
}
run(process.execPath, [electronBuilder, ...builderArgs]);

const { appExecutable, installers } = verifyOutput();
if (!skipSmoke) {
  runSmoke(appExecutable);
}
console.log(`PACKAGE_OK installers=${installers.map((name) => path.join(releaseDir, name)).join(',')}`);
