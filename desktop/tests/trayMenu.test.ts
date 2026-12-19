import test from 'node:test';
import assert from 'node:assert/strict';
import {
  TRAY_MENU_HEIGHT,
  TRAY_MENU_WIDTH,
  trayMenuAnchor,
  type TrayRect,
} from '../src/shared/trayMenu';

function assertMenuInside(point: { x: number; y: number }, area: TrayRect): void {
  assert.ok(point.x >= area.x + 8, `x ${point.x} left of work area ${area.x}`);
  assert.ok(point.y >= area.y + 8, `y ${point.y} above work area ${area.y}`);
  assert.ok(
    point.x + TRAY_MENU_WIDTH <= area.x + area.width - 8,
    `menu right edge ${point.x + TRAY_MENU_WIDTH} overlaps right work-area edge`,
  );
  assert.ok(
    point.y + TRAY_MENU_HEIGHT <= area.y + area.height - 8,
    `menu bottom edge ${point.y + TRAY_MENU_HEIGHT} overlaps taskbar/work-area bottom`,
  );
}

test('tray menu anchor stays above a bottom taskbar', () => {
  const workArea = { x: 0, y: 0, width: 2560, height: 1392 };
  const tray = { x: 2470, y: 1398, width: 24, height: 24 };
  const point = trayMenuAnchor(tray, workArea);
  assertMenuInside(point, workArea);
  assert.equal(point.y + TRAY_MENU_HEIGHT, workArea.height - 8);
});

test('tray menu anchor opens below a top taskbar and inside side taskbars', () => {
  const topArea = { x: 0, y: 48, width: 2560, height: 1392 };
  const topPoint = trayMenuAnchor({ x: 2470, y: 12, width: 24, height: 24 }, topArea);
  assertMenuInside(topPoint, topArea);
  assert.ok(topPoint.y >= topArea.y + 8);

  const leftArea = { x: 64, y: 0, width: 2496, height: 1440 };
  const leftPoint = trayMenuAnchor({ x: 20, y: 700, width: 24, height: 24 }, leftArea);
  assertMenuInside(leftPoint, leftArea);
  assert.equal(leftPoint.x, leftArea.x + 8);

  const rightArea = { x: 0, y: 0, width: 2500, height: 1440 };
  const rightPoint = trayMenuAnchor({ x: 2520, y: 700, width: 24, height: 24 }, rightArea);
  assertMenuInside(rightPoint, rightArea);
  assert.equal(rightPoint.x + TRAY_MENU_WIDTH, rightArea.width - 8);
});

test('tray menu anchor falls back inside the work area when tray bounds are missing', () => {
  const workArea = { x: 0, y: 0, width: 1920, height: 1032 };
  const point = trayMenuAnchor({ x: 0, y: 0, width: 0, height: 0 }, workArea);
  assertMenuInside(point, workArea);
});
