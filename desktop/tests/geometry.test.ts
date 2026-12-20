import test from 'node:test';
import assert from 'node:assert/strict';
import {
  displayIdsForSegment,
  segmentIntersectsRect,
} from '../src/shared/geometry';

test('segment intersects rect inside, crossing and touching bounds', () => {
  const rect = { x: 100, y: 100, width: 200, height: 100 };
  assert.equal(segmentIntersectsRect({ x: 150, y: 150 }, { x: 250, y: 180 }, rect), true);
  assert.equal(segmentIntersectsRect({ x: 0, y: 150 }, { x: 500, y: 150 }, rect), true);
  assert.equal(segmentIntersectsRect({ x: 50, y: 50 }, { x: 400, y: 250 }, rect), true);
  assert.equal(segmentIntersectsRect({ x: 100, y: 100 }, { x: 100, y: 100 }, rect), true);
  assert.equal(segmentIntersectsRect({ x: 300, y: 150 }, { x: 350, y: 150 }, rect), true);
  assert.equal(segmentIntersectsRect({ x: 150, y: 100 }, { x: 150, y: 50 }, rect), true);
});

test('segment outside rect does not intersect', () => {
  const rect = { x: 100, y: 100, width: 200, height: 100 };
  assert.equal(segmentIntersectsRect({ x: 0, y: 0 }, { x: 50, y: 50 }, rect), false);
  assert.equal(segmentIntersectsRect({ x: 0, y: 300 }, { x: 500, y: 300 }, rect), false);
  assert.equal(segmentIntersectsRect({ x: 301, y: 0 }, { x: 301, y: 300 }, rect), false);
  assert.equal(segmentIntersectsRect({ x: 50, y: 50 }, { x: 50, y: 50 }, rect), false);
  assert.equal(segmentIntersectsRect({ x: 0, y: 0 }, { x: 10, y: 10 }, { x: 0, y: 0, width: 0, height: 10 }), false);
});

test('displayIdsForSegment returns every crossed display including negative coords', () => {
  const displays = [
    { id: 1, x: -1280, y: 0, width: 1280, height: 720 },
    { id: 2, x: 0, y: 0, width: 1920, height: 1080 },
    { id: 3, x: 1920, y: 0, width: 1280, height: 720 },
  ];
  assert.deepEqual(displayIdsForSegment({ x: -600, y: 300 }, { x: -100, y: 400 }, displays), [1]);
  assert.deepEqual(displayIdsForSegment({ x: -600, y: 300 }, { x: 500, y: 500 }, displays), [1, 2]);
  assert.deepEqual(displayIdsForSegment({ x: -600, y: 300 }, { x: 2600, y: 400 }, displays), [1, 2, 3]);
  assert.deepEqual(displayIdsForSegment({ x: 100, y: 100 }, { x: 200, y: 200 }, displays), [2]);
  assert.deepEqual(displayIdsForSegment({ x: -2000, y: 100 }, { x: -1500, y: 100 }, displays), []);
});
