import fs from 'node:fs';
import path from 'node:path';
import type { BarAnchor } from '../shared/bar';

export interface BarPlacement {
  anchor: BarAnchor;
  /** Orb center in screen DIP coordinates. */
  x: number;
  y: number;
}

interface UiStateFile {
  version: 1;
  barPlacement?: BarPlacement;
}

const ANCHORS = new Set<BarAnchor>([
  'bottom-right',
  'bottom-left',
  'top-right',
  'top-left',
]);

function parsePlacement(raw: unknown): BarPlacement | null {
  if (!raw || typeof raw !== 'object') {
    return null;
  }
  const value = raw as Record<string, unknown>;
  const anchor = value.anchor;
  const x = value.x;
  const y = value.y;
  if (
    typeof anchor !== 'string' ||
    !ANCHORS.has(anchor as BarAnchor) ||
    typeof x !== 'number' ||
    typeof y !== 'number' ||
    !Number.isFinite(x) ||
    !Number.isFinite(y)
  ) {
    return null;
  }
  return {
    anchor: anchor as BarAnchor,
    x: Math.round(x),
    y: Math.round(y),
  };
}

export function loadBarPlacement(filePath: string): BarPlacement | null {
  try {
    const raw = JSON.parse(fs.readFileSync(filePath, 'utf8')) as unknown;
    if (!raw || typeof raw !== 'object') {
      return null;
    }
    return parsePlacement((raw as Record<string, unknown>).barPlacement);
  } catch {
    return null;
  }
}

export function saveBarPlacement(filePath: string, placement: BarPlacement): void {
  const state: UiStateFile = {
    version: 1,
    barPlacement: placement,
  };
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  const temp = `${filePath}.tmp`;
  fs.writeFileSync(temp, `${JSON.stringify(state, null, 2)}\n`, 'utf8');
  fs.renameSync(temp, filePath);
}
