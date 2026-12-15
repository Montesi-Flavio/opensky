import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const desktopDir = path.resolve(scriptDir, '..');
const sidecarDir = path.resolve(desktopDir, '..', 'sidecar');
const binDir = path.join(sidecarDir, 'bin');
fs.mkdirSync(binDir, { recursive: true });

const outputName = process.platform === 'win32' ? 'icode-dive-sidecar.exe' : 'icode-dive-sidecar';
const outputPath = path.join(binDir, outputName);

const result = spawnSync('go', ['build', '-o', outputPath, './cmd/sidecar'], {
  cwd: sidecarDir,
  stdio: 'inherit',
  shell: process.platform === 'win32',
});
process.exit(result.status ?? 1);
