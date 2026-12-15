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

if (platform !== 'win' || arch !== 'x64') {
  throw new Error(
    `Phase 3C-3 currently packages Windows x64 only (requested: platform=${platform}, arch=${arch})`,
  );
}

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
  const sidecarExe = path.join(sidecarDir, 'bin', 'icode-dive-sidecar.exe');
  requireFile(
    sidecarExe,
    'Run "npm run build:sidecar" (or omit --skip-build) before packaging.',
  );

  const manifestPath = path.join(whisperDir, 'manifest.json');
  requireFile(
    manifestPath,
    'Run "node sidecar/scripts/fetch-whisper.mjs --platform win32-x64 --model base" before packaging.',
  );
  const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8'));
  const binaryEntry = manifest?.binaries?.['win32-x64']?.path;
  const modelName = manifest?.defaultModel ?? 'base';
  const modelEntry = manifest?.models?.[modelName]?.path;
  if (!binaryEntry || !modelEntry) {
    fail('whisper manifest is missing win32-x64 binary or default model paths');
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
  fs.copyFileSync(sidecarExe, path.join(stageDir, 'sidecar', 'icode-dive-sidecar.exe'));
  copyFiltered(whisperDir, path.join(stageDir, 'whisper'));
  fs.copyFileSync(licensePath, path.join(stageDir, 'LICENSE'));
  fs.copyFileSync(noticesPath, path.join(stageDir, 'THIRD_PARTY_NOTICES.md'));
  fs.copyFileSync(iconSource, path.join(stageDir, 'icon.png'));
  fs.copyFileSync(iconSource, path.join(buildDir, 'icon.png'));
}

function verifyOutput() {
  const unpackedDir = path.join(releaseDir, 'win-unpacked');
  const required = [
    path.join(unpackedDir, 'iCode Dive.exe'),
    path.join(unpackedDir, 'resources', 'sidecar', 'icode-dive-sidecar.exe'),
    path.join(unpackedDir, 'resources', 'whisper', 'manifest.json'),
    path.join(unpackedDir, 'resources', 'whisper', 'win32-x64', 'whisper-server.exe'),
    path.join(unpackedDir, 'resources', 'whisper', 'models', 'ggml-base-q5_1.bin'),
    path.join(unpackedDir, 'resources', 'LICENSE'),
    path.join(unpackedDir, 'resources', 'THIRD_PARTY_NOTICES.md'),
    path.join(unpackedDir, 'resources', 'icon.png'),
  ];
  for (const filePath of required) {
    requireFile(filePath);
  }
  const installers = fs
    .readdirSync(releaseDir)
    .filter((name) => name.toLowerCase().endsWith('.exe') && name.toLowerCase().includes('setup'));
  if (installers.length === 0) {
    fail('electron-builder did not produce an NSIS setup executable');
  }
  for (const installer of installers) {
    requireFile(path.join(releaseDir, installer));
  }
  return { unpackedDir, installers: installers.sort() };
}

function runSmoke(unpackedDir) {
  const smokeExe = path.join(unpackedDir, 'iCode Dive.exe');
  const smokeProfile = path.join(releaseDir, 'smoke-profile');
  const smokeScreenshot = path.join(releaseDir, 'smoke-bar.png');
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
    smokeExe,
    [`--user-data-dir=${smokeProfile}`, '--no-sandbox', '--disable-gpu'],
    {
      cwd: unpackedDir,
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
run(process.execPath, [
  electronBuilder,
  '--config',
  'electron-builder.cjs',
  '--win',
  '--x64',
  '--publish',
  'never',
]);

const { unpackedDir, installers } = verifyOutput();
if (!skipSmoke) {
  runSmoke(unpackedDir);
}
console.log(`PACKAGE_OK installers=${installers.map((name) => path.join(releaseDir, name)).join(',')}`);
