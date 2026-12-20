import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { loadBarPlacement, saveBarPlacement } from '../src/main/uiState';

function tempFile(): string {
  return path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'icode-dive-ui-state-')), 'ui-state.json');
}

test('bar placement round-trips through ui-state.json', () => {
  const file = tempFile();
  saveBarPlacement(file, { anchor: 'top-left', x: 412.4, y: 318.6 });
  assert.deepEqual(loadBarPlacement(file), { anchor: 'top-left', x: 412, y: 319 });
});

test('missing or malformed ui-state falls back to no saved placement', () => {
  const missing = tempFile();
  assert.equal(loadBarPlacement(missing), null);

  for (const contents of [
    'not json',
    'null',
    '{}',
    JSON.stringify({ version: 1, barPlacement: { anchor: 'center', x: 1, y: 2 } }),
    JSON.stringify({ version: 1, barPlacement: { anchor: 'bottom-right', x: '1', y: 2 } }),
    JSON.stringify({ version: 1, barPlacement: { anchor: 'bottom-right', x: 1, y: null } }),
  ]) {
    const file = tempFile();
    fs.writeFileSync(file, contents, 'utf8');
    assert.equal(loadBarPlacement(file), null, `unexpected placement for ${contents}`);
  }
});
