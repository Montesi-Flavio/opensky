import { app } from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import type { PathResolveOptions } from './platform';

export function pathOptions(): PathResolveOptions {
  return {
    isPackaged: app.isPackaged,
    resourcesPath: process.resourcesPath,
    appPath: app.getAppPath(),
    env: process.env,
  };
}

export function resolveIconPath(): string | undefined {
  const candidates = app.isPackaged
    ? [path.join(process.resourcesPath, 'icon.png')]
    : [
        path.resolve(app.getAppPath(), '..', 'assets', 'logo', 'opensky-icon.png'),
        path.resolve(app.getAppPath(), '..', 'assets', 'logo', 'opensky-avatar.png'),
      ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }
  return undefined;
}
