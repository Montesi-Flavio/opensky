#!/usr/bin/env node
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { Readable } from 'node:stream';
import { pipeline } from 'node:stream/promises';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const WHISPER_VERSION = 'v1.8.3';
const SOURCE_URL = `https://github.com/ggml-org/whisper.cpp/archive/refs/tags/${WHISPER_VERSION}.zip`;
const SOURCE_SHA256 = '18901a03ed093a2563cb101be345c155d40fb904528c03a1b12e4315a0497f1d';
const SUPPORTED_PLATFORMS = new Set([
  'win32-x64',
  'linux-x64',
  'linux-arm64',
  'darwin-x64',
  'darwin-arm64',
]);

const PREBUILT = {
  'win32-x64': {
    url: `https://github.com/ggml-org/whisper.cpp/releases/download/${WHISPER_VERSION}/whisper-blas-bin-x64.zip`,
    sha256: '2c9e6b95d9b679120553631d07b97d4bb1a56668a592052838dc9e7e24769c04',
    binary: 'whisper-server.exe',
  },
};

const MODELS = {
  base: {
    file: 'ggml-base-q5_1.bin',
    url: 'https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base-q5_1.bin',
    sha256: '422f1ae452ade6f30a004d7e5c6a43195e4433bc370bf23fac9cc591f01a8898',
  },
  small: {
    file: 'ggml-small-q5_1.bin',
    url: 'https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small-q5_1.bin',
    sha256: 'ae85e4a935d7a567bd102fe55afc16bb595bdb618e11b2fc7591bc08120411bb',
  },
};

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const sidecarDir = path.resolve(scriptDir, '..');
const defaultOut = path.join(sidecarDir, 'bin', 'whisper');

function usage() {
  console.log(`Usage: node sidecar/scripts/fetch-whisper.mjs [options]

Downloads whisper.cpp ${WHISPER_VERSION} and a quantized multilingual GGML model
into sidecar/bin/whisper (or --out) with SHA256 verification.

Options:
  --platform <key>   Target platform: win32-x64, linux-x64, linux-arm64,
                     darwin-x64, darwin-arm64 (default: current host)
  --model <name>     Model tier: base (default, ~60 MB) or small (~190 MB)
  --out <dir>        Output directory (default: sidecar/bin/whisper)
  --force            Re-download even when cached files are valid
  --help             Show this help

Windows x64 uses the pinned whisper-blas-bin-x64 release build.
Linux/macOS targets are built from the pinned source tag with cmake.`);
}

function parseArgs(argv) {
  const options = {
    platform: `${process.platform}-${process.arch}`,
    model: 'base',
    out: defaultOut,
    force: false,
  };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    switch (arg) {
      case '--help':
      case '-h':
        usage();
        process.exit(0);
        break;
      case '--platform':
        options.platform = argv[++i] ?? '';
        break;
      case '--model':
        options.model = argv[++i] ?? '';
        break;
      case '--out':
        options.out = path.resolve(argv[++i] ?? '');
        break;
      case '--force':
        options.force = true;
        break;
      default:
        throw new Error(`unknown option ${arg} (use --help)`);
    }
  }
  if (!SUPPORTED_PLATFORMS.has(options.platform)) {
    throw new Error(
      `unsupported platform ${JSON.stringify(options.platform)}; want one of ${[...SUPPORTED_PLATFORMS].join(', ')}`,
    );
  }
  if (!Object.hasOwn(MODELS, options.model)) {
    throw new Error(`unknown model ${JSON.stringify(options.model)}; want base or small`);
  }
  return options;
}

async function sha256File(filePath) {
  const hash = crypto.createHash('sha256');
  await pipeline(fs.createReadStream(filePath), hash);
  return hash.digest('hex');
}

async function ensureDownloaded(url, dest, expectedSha, force) {
  fs.mkdirSync(path.dirname(dest), { recursive: true });
  if (!force && fs.existsSync(dest)) {
    const existing = await sha256File(dest);
    if (existing === expectedSha) {
      console.log(`[cache] ${path.relative(process.cwd(), dest)}`);
      return;
    }
    console.warn(`checksum mismatch for cached ${dest}; re-downloading`);
    fs.rmSync(dest, { force: true });
  }
  const temp = `${dest}.part`;
  let lastError = null;
  for (let attempt = 1; attempt <= 3; attempt += 1) {
    fs.rmSync(temp, { force: true });
    console.log(`[download] ${url}${attempt > 1 ? ` (attempt ${attempt}/3)` : ''}`);
    try {
      const response = await fetch(url, { redirect: 'follow' });
      if (!response.ok || !response.body) {
        throw new Error(`GET ${url} failed: HTTP ${response.status}`);
      }
      await pipeline(Readable.fromWeb(response.body), fs.createWriteStream(temp));
      const actual = await sha256File(temp);
      if (actual !== expectedSha) {
        throw new Error(`checksum mismatch for ${url}: got ${actual}, want ${expectedSha}`);
      }
      fs.renameSync(temp, dest);
      const size = fs.statSync(dest).size;
      console.log(`[ok] ${path.basename(dest)} (${(size / (1024 * 1024)).toFixed(1)} MB)`);
      return;
    } catch (error) {
      lastError = error;
      fs.rmSync(temp, { force: true });
      if (attempt < 3) {
        console.warn(`download attempt ${attempt} failed: ${error instanceof Error ? error.message : String(error)}; retrying`);
        await new Promise((resolve) => setTimeout(resolve, attempt * 1500));
      }
    }
  }
  throw lastError instanceof Error ? lastError : new Error(String(lastError));
}

function escapePowerShell(value) {
  return value.replace(/'/g, "''");
}

function extractZip(zipPath, destDir) {
  fs.mkdirSync(destDir, { recursive: true });
  if (process.platform === 'win32') {
    const tarResult = spawnSync('tar.exe', ['-xf', zipPath, '-C', destDir], { stdio: 'inherit' });
    if (!tarResult.error && tarResult.status === 0) {
      return;
    }
    const command = `Expand-Archive -LiteralPath '${escapePowerShell(zipPath)}' -DestinationPath '${escapePowerShell(destDir)}' -Force`;
    const result = spawnSync('powershell.exe', ['-NoProfile', '-Command', command], {
      stdio: 'inherit',
    });
    if (result.error || result.status !== 0) {
      throw new Error(
        `zip extraction failed (tar: ${tarResult.error?.message ?? `exit ${tarResult.status}`}; Expand-Archive: ${result.error?.message ?? `exit ${result.status}`})`,
      );
    }
    return;
  }
  const result = spawnSync('unzip', ['-q', '-o', zipPath, '-d', destDir], { stdio: 'inherit' });
  if (result.error || result.status !== 0) {
    throw new Error(`unzip failed: ${result.error?.message ?? `exit ${result.status}`}; install unzip`);
  }
}

function findFileRecursive(root, fileName) {
  const entries = fs.readdirSync(root, { withFileTypes: true });
  for (const entry of entries) {
    const full = path.join(root, entry.name);
    if (entry.isDirectory()) {
      const found = findFileRecursive(full, fileName);
      if (found) return found;
    } else if (entry.name.toLowerCase() === fileName.toLowerCase()) {
      return full;
    }
  }
  return null;
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { stdio: 'inherit', ...options });
  if (result.error) {
    throw new Error(`failed to run ${command}: ${result.error.message}`);
  }
  if (result.status !== 0) {
    throw new Error(`${command} exited with code ${result.status}`);
  }
}

async function installPrebuilt(platformKey, outDir, cacheDir, force) {
  const prebuilt = PREBUILT[platformKey];
  const zipPath = path.join(cacheDir, `whisper-${WHISPER_VERSION}-${platformKey}.zip`);
  await ensureDownloaded(prebuilt.url, zipPath, prebuilt.sha256, force);
  const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), 'icode-dive-whisper-'));
  try {
    extractZip(zipPath, tempDir);
    const serverPath = findFileRecursive(tempDir, prebuilt.binary);
    if (!serverPath) {
      throw new Error(`${prebuilt.binary} not found in ${zipPath}`);
    }
    const sourceDir = path.dirname(serverPath);
    const targetDir = path.join(outDir, platformKey);
    fs.rmSync(targetDir, { recursive: true, force: true });
    fs.mkdirSync(targetDir, { recursive: true });
    for (const entry of fs.readdirSync(sourceDir, { withFileTypes: true })) {
      if (!entry.isFile()) continue;
      if (entry.name.toLowerCase() === prebuilt.binary.toLowerCase() || entry.name.toLowerCase().endsWith('.dll')) {
        fs.copyFileSync(path.join(sourceDir, entry.name), path.join(targetDir, entry.name));
      }
    }
    console.log(`[installed] ${path.relative(process.cwd(), path.join(targetDir, prebuilt.binary))}`);
    return `${platformKey}/${prebuilt.binary}`;
  } finally {
    fs.rmSync(tempDir, { recursive: true, force: true });
  }
}

async function installFromSource(platformKey, outDir, cacheDir, forceResolve) {
  const cmakeCheck = spawnSync('cmake', ['--version'], { stdio: 'ignore' });
  if (cmakeCheck.error || cmakeCheck.status !== 0) {
    throw new Error(
      `no prebuilt whisper.cpp binary for ${platformKey}; install cmake and a C++ compiler, then re-run`,
    );
  }
  const sourceZip = path.join(cacheDir, `whisper-src-${WHISPER_VERSION}.zip`);
  await ensureDownloaded(SOURCE_URL, sourceZip, SOURCE_SHA256, forceResolve);
  const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), 'icode-dive-whisper-src-'));
  try {
    extractZip(sourceZip, tempDir);
    const cmakeFile = findFileRecursive(tempDir, 'CMakeLists.txt');
    if (!cmakeFile) {
      throw new Error('whisper.cpp source archive has no CMakeLists.txt');
    }
    const sourceDir = path.dirname(cmakeFile);
    const buildDir = path.join(tempDir, 'build');
    run('cmake', [
      '-S', sourceDir,
      '-B', buildDir,
      '-DCMAKE_BUILD_TYPE=Release',
      '-DBUILD_SHARED_LIBS=OFF',
      '-DWHISPER_BUILD_TESTS=OFF',
      '-DWHISPER_BUILD_EXAMPLES=ON',
      '-DWHISPER_BUILD_SERVER=ON',
    ]);
    const jobs = String(Math.max(1, os.cpus().length));
    run('cmake', ['--build', buildDir, '--config', 'Release', '--target', 'whisper-server', '-j', jobs]);
    const built = findFileRecursive(buildDir, 'whisper-server');
    if (!built) {
      throw new Error('whisper-server executable was not produced by the build');
    }
    const targetDir = path.join(outDir, platformKey);
    fs.rmSync(targetDir, { recursive: true, force: true });
    fs.mkdirSync(targetDir, { recursive: true });
    const target = path.join(targetDir, 'whisper-server');
    fs.copyFileSync(built, target);
    fs.chmodSync(target, 0o755);
    console.log(`[installed] ${path.relative(process.cwd(), target)}`);
    return `${platformKey}/whisper-server`;
  } finally {
    fs.rmSync(tempDir, { recursive: true, force: true });
  }
}

function readManifest(outDir) {
  const manifestPath = path.join(outDir, 'manifest.json');
  try {
    const parsed = JSON.parse(fs.readFileSync(manifestPath, 'utf8'));
    return {
      whisperCppVersion: parsed.whisperCppVersion ?? WHISPER_VERSION,
      binaries: typeof parsed.binaries === 'object' && parsed.binaries ? parsed.binaries : {},
      models: typeof parsed.models === 'object' && parsed.models ? parsed.models : {},
      defaultModel: parsed.defaultModel ?? 'base',
    };
  } catch {
    return {
      whisperCppVersion: WHISPER_VERSION,
      binaries: {},
      models: {},
      defaultModel: 'base',
    };
  }
}

async function main() {
  const options = parseArgs(process.argv.slice(2));
  const outDir = options.out;
  const cacheDir = path.join(outDir, '.cache');
  fs.mkdirSync(cacheDir, { recursive: true });

  const model = MODELS[options.model];
  const modelPath = path.join(outDir, 'models', model.file);
  await ensureDownloaded(model.url, modelPath, model.sha256, options.force);

  let binaryRelPath;
  if (PREBUILT[options.platform]) {
    binaryRelPath = await installPrebuilt(options.platform, outDir, cacheDir, options.force);
  } else {
    binaryRelPath = await installFromSource(options.platform, outDir, cacheDir, options.force);
  }

  const manifest = readManifest(outDir);
  manifest.whisperCppVersion = WHISPER_VERSION;
  manifest.binaries[options.platform] = {
    path: binaryRelPath,
    version: WHISPER_VERSION,
  };
  manifest.models[options.model] = {
    path: `models/${model.file}`,
    sha256: model.sha256,
    size: fs.statSync(modelPath).size,
  };
  manifest.defaultModel = options.model;
  fs.writeFileSync(path.join(outDir, 'manifest.json'), `${JSON.stringify(manifest, null, 2)}\n`);
  console.log(`[manifest] ${path.relative(process.cwd(), path.join(outDir, 'manifest.json'))}`);
  console.log(`[ready] ${options.platform} / ${model.file}`);
}

main().catch((error) => {
  console.error(`fetch-whisper: ${error instanceof Error ? error.message : String(error)}`);
  process.exit(1);
});
