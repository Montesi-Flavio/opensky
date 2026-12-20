import test from 'node:test';
import assert from 'node:assert/strict';
import {
  anchorForPoint,
  boundsForOrbCenter,
  cornerBounds,
  dragWindowPosition,
  orbCenterForBounds,
  resizeBoundsKeepingAnchor,
  tooltipBounds,
  type LayoutRect,
} from '../src/shared/barLayout';

const area: LayoutRect = { x: 0, y: 0, width: 1920, height: 1032 };

function assertInside(bounds: LayoutRect, workArea: LayoutRect): void {
  assert.ok(bounds.x >= workArea.x, `x ${bounds.x} left of work area`);
  assert.ok(bounds.y >= workArea.y, `y ${bounds.y} above work area`);
  assert.ok(
    bounds.x + bounds.width <= workArea.x + workArea.width,
    `right edge ${bounds.x + bounds.width} outside work area`,
  );
  assert.ok(
    bounds.y + bounds.height <= workArea.y + workArea.height,
    `bottom edge ${bounds.y + bounds.height} outside work area`,
  );
}

test('corner bounds anchor each corner inside the work area', () => {
  const br = cornerBounds(area, 'bottom-right', 132, 122);
  assert.deepEqual(br, { x: 1788, y: 910, width: 132, height: 122 });
  const tl = cornerBounds(area, 'top-left', 132, 122);
  assert.deepEqual(tl, { x: 0, y: 0, width: 132, height: 122 });
  const tr = cornerBounds(area, 'top-right', 132, 122);
  assert.deepEqual(tr, { x: 1788, y: 0, width: 132, height: 122 });
  const bl = cornerBounds(area, 'bottom-left', 132, 122);
  assert.deepEqual(bl, { x: 0, y: 910, width: 132, height: 122 });
});

test('resizing keeps the anchored edges fixed instead of snapping to a corner', () => {
  // Orb dropped near the middle of the screen, keeping its bottom-right edge.
  const dropped: LayoutRect = { x: 800, y: 400, width: 132, height: 122 };
  const grown = resizeBoundsKeepingAnchor(area, dropped, 'bottom-right', 352, 294);
  assert.equal(grown.x + grown.width, dropped.x + dropped.width);
  assert.equal(grown.y + grown.height, dropped.y + dropped.height);
  assert.equal(grown.width, 352);
  assertInside(grown, area);

  const topLeft: LayoutRect = { x: 300, y: 200, width: 132, height: 122 };
  const grownTopLeft = resizeBoundsKeepingAnchor(area, topLeft, 'top-left', 352, 294);
  assert.equal(grownTopLeft.x, topLeft.x);
  assert.equal(grownTopLeft.y, topLeft.y);
  assertInside(grownTopLeft, area);
});

test('anchoring flips with the drop quadrant and preserves the orb screen center', () => {
  const dropped: LayoutRect = { x: 260, y: 300, width: 132, height: 122 };
  const center = orbCenterForBounds(dropped, 'bottom-right');
  const anchor = anchorForPoint(area, center);
  assert.equal(anchor, 'top-left');

  // The caption expands to the right/below after the anchor flips, but the
  // orb itself stays at the same screen position.
  const moved = boundsForOrbCenter(area, anchor, 352, 294, center);
  const movedCenter = orbCenterForBounds(moved, anchor);
  assert.equal(movedCenter.x, center.x);
  assert.equal(movedCenter.y, center.y);
  assertInside(moved, area);
});

test('bounds are clamped inside the work area near screen edges', () => {
  const dropped: LayoutRect = { x: 1850, y: 1000, width: 132, height: 122 };
  const center = orbCenterForBounds(dropped, 'bottom-right');
  const anchor = anchorForPoint(area, center);
  const next = boundsForOrbCenter(area, anchor, 132, 122, center);
  assertInside(next, area);
  assert.equal(next.x + next.width, area.width);
  assert.equal(next.y + next.height, area.height);
});

test('tooltip opens above a bottom-anchored orb and stays inside the work area', () => {
  const bar = { x: 1788, y: 910, width: 132, height: 122 };
  const tip = tooltipBounds(area, bar, 'bottom-right', 240, 28);
  assertInside(tip, area);
  // Right edge of the visible pill is aligned with the orb's right edge.
  assert.equal(tip.x + tip.width - 16, bar.x + bar.width - 32);
  // Pill bottom sits 12px above the orb top.
  assert.equal(tip.y + tip.height - 16, bar.y + bar.height - 26 - 68 - 12);
});

test('tooltip opens below a top-anchored orb and clamps at screen edges', () => {
  const bar = { x: 260, y: 40, width: 132, height: 122 };
  const tip = tooltipBounds(area, bar, 'top-left', 240, 28);
  assertInside(tip, area);
  assert.equal(tip.x + 16, bar.x + 32);
  assert.equal(tip.y + 16, bar.y + 28 + 68 + 12);

  const edge = { x: 1788, y: 0, width: 132, height: 122 };
  const clamped = tooltipBounds(area, edge, 'top-right', 240, 28);
  assertInside(clamped, area);
});

test('drag window position follows the cursor and clamps to the work area', () => {
  const offset = { x: 66, y: 62 };
  assert.deepEqual(
    dragWindowPosition(area, { x: 700, y: 500 }, offset, 132, 122),
    { x: 634, y: 438 },
  );
  assert.deepEqual(
    dragWindowPosition(area, { x: 0, y: 0 }, offset, 132, 122),
    { x: 0, y: 0 },
  );
  assert.deepEqual(
    dragWindowPosition(area, { x: 5000, y: 5000 }, offset, 132, 122),
    { x: area.width - 132, y: area.height - 122 },
  );
});
