export interface Point2D {
  x: number;
  y: number;
}

export interface Rect2D {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface DisplayRect extends Rect2D {
  id: number;
}

/**
 * Returns true when the closed segment from -> to intersects the rectangle.
 * Uses Liang-Barsky clipping in the same coordinate space as the inputs.
 */
export function segmentIntersectsRect(
  from: Point2D,
  to: Point2D,
  rect: Rect2D,
): boolean {
  if (
    !Number.isFinite(from.x) ||
    !Number.isFinite(from.y) ||
    !Number.isFinite(to.x) ||
    !Number.isFinite(to.y) ||
    !Number.isFinite(rect.x) ||
    !Number.isFinite(rect.y) ||
    !Number.isFinite(rect.width) ||
    !Number.isFinite(rect.height) ||
    rect.width <= 0 ||
    rect.height <= 0
  ) {
    return false;
  }
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  let t0 = 0;
  let t1 = 1;
  const p = [-dx, dx, -dy, dy];
  const q = [
    from.x - rect.x,
    rect.x + rect.width - from.x,
    from.y - rect.y,
    rect.y + rect.height - from.y,
  ];
  for (let i = 0; i < 4; i++) {
    if (p[i] === 0) {
      if (q[i] < 0) {
        return false;
      }
      continue;
    }
    const ratio = q[i] / p[i];
    if (p[i] < 0) {
      if (ratio > t0) {
        t0 = ratio;
      }
    } else if (ratio < t1) {
      t1 = ratio;
    }
    if (t0 > t1) {
      return false;
    }
  }
  return true;
}

/** Display ids whose bounds intersect the drag segment, in input order. */
export function displayIdsForSegment(
  from: Point2D,
  to: Point2D,
  displays: readonly DisplayRect[],
): number[] {
  const ids: number[] = [];
  for (const display of displays) {
    if (segmentIntersectsRect(from, to, display) && !ids.includes(display.id)) {
      ids.push(display.id);
    }
  }
  return ids;
}
