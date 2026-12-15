import fs from 'node:fs';
import path from 'node:path';
import { platformKey, sidecarExecutableName, whisperExecutableName } from '../shared/platform';

export interface PathResolveOptions {
  isPackaged: boolean;
  resourcesPath: string;
  appPath: string;
  env: NodeJS.ProcessEnv;
  platform?: string;
  arch?: string;
}

export interface WhisperPaths {
  binary: string;
  model: string;
}

interface WhisperManifest {
  whisperCppVersion?: string;
  binaries?: Record<string, { path?: string; version?: string }>;
  models?: Record<string, { path?: string; sha256?: string; size?: number }>;
  defaultModel?: string;
}

export function resolveSidecarBinary(options: PathResolveOptions): string {
  if (options.env.ICODE_DIVE_SIDECAR) {
    return options.env.ICODE_DIVE_SIDECAR;
  }
  const platform = options.platform ?? process.platform;
  if (options.isPackaged) {
    return path.join(options.resourcesPath, 'sidecar', sidecarExecutableName(platform));
  }
  return path.resolve(options.appPath, '..', 'sidecar', 'bin', sidecarExecutableName(platform));
}

export function resolveWhisperPaths(options: PathResolveOptions): WhisperPaths | null {
  const platform = options.platform ?? process.platform;
  const arch = options.arch ?? process.arch;
  const baseDir = options.isPackaged
    ? path.join(options.resourcesPath, 'whisper')
    : path.resolve(options.appPath, '..', 'sidecar', 'bin', 'whisper');

  let manifest: WhisperManifest | null = null;
  try {
    manifest = JSON.parse(fs.readFileSync(path.join(baseDir, 'manifest.json'), 'utf8')) as WhisperManifest;
  } catch {
    manifest = null;
  }

  const key = platformKey(platform, arch);
  const manifestBinaryPath = manifest?.binaries?.[key]?.path
    ? path.resolve(baseDir, manifest.binaries[key].path as string)
    : path.join(baseDir, key, whisperExecutableName(platform));
  const defaultModel = manifest?.defaultModel ?? 'base';
  const modelEntry = manifest?.models?.[defaultModel];
  const manifestModelPath = modelEntry?.path ? path.resolve(baseDir, modelEntry.path) : '';

  const envBin = (options.env.ICODE_DIVE_WHISPER_BIN ?? '').trim();
  const envModel = (options.env.ICODE_DIVE_WHISPER_MODEL ?? '').trim();
  const binary = envBin || manifestBinaryPath;
  const model = envModel || manifestModelPath;
  if (!binary || !model) {
    return null;
  }
  if (envBin || envModel) {
    return { binary, model };
  }
  if (fs.existsSync(binary) && fs.existsSync(model)) {
    return { binary, model };
  }
  return null;
}
