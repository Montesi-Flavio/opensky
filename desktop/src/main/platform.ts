import path from 'node:path';
import { sidecarExecutableName } from '../shared/platform';

export interface PathResolveOptions {
  isPackaged: boolean;
  resourcesPath: string;
  appPath: string;
  env: NodeJS.ProcessEnv;
  platform?: string;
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
