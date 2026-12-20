import type { BarAnchor } from './bar';

export interface LayoutRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface LayoutPoint {
  x: number;
  y: number;
}

// These mirror the orb size and .orb-stage padding in bar.css. The window is
// sized to the stage, so the orb stays at the stage's anchored corner and its
// screen position can be preserved across resize/anchor changes.
export const BAR_ORB_SIZE = 68;
export const BAR_ORB_RADIUS = BAR_ORB_SIZE / 2;
export const BAR_ORB_EDGE_X = 32;
export const BAR_ORB_EDGE_TOP = 28;
export const BAR_ORB_EDGE_BOTTOM = 26;

export function clampBarBounds(area: LayoutRect, bounds: LayoutRect): LayoutRect {
  const width = Math.min(bounds.width, area.width);
  const height = Math.min(bounds.height, area.height);
  const maxX = area.x + Math.max(0, area.width - width);
  const maxY = area.y + Math.max(0, area.height - height);
  return {
    x: Math.round(Math.min(Math.max(bounds.x, area.x), maxX)),
    y: Math.round(Math.min(Math.max(bounds.y, area.y), maxY)),
    width,
    height,
  };
}

export function cornerBounds(
  area: LayoutRect,
  anchor: BarAnchor,
  width: number,
  height: number,
): LayoutRect {
  const w = Math.min(width, area.width);
  const h = Math.min(height, area.height);
  const right = anchor.endsWith('right');
  const bottom = anchor.startsWith('bottom');
  return {
    x: right ? area.x + area.width - w : area.x,
    y: bottom ? area.y + area.height - h : area.y,
    width: w,
    height: h,
  };
}

export function anchorForPoint(area: LayoutRect, point: LayoutPoint): BarAnchor {
  const right = point.x >= area.x + area.width / 2;
  const bottom = point.y >= area.y + area.height / 2;
  return `${bottom ? 'bottom' : 'top'}-${right ? 'right' : 'left'}` as BarAnchor;
}

export function orbCenterForBounds(bounds: LayoutRect, anchor: BarAnchor): LayoutPoint {
  const left = anchor.endsWith('left');
  const top = anchor.startsWith('top');
  return {
    x: left
      ? bounds.x + BAR_ORB_EDGE_X + BAR_ORB_RADIUS
      : bounds.x + bounds.width - BAR_ORB_EDGE_X - BAR_ORB_RADIUS,
    y: top
      ? bounds.y + BAR_ORB_EDGE_TOP + BAR_ORB_RADIUS
      : bounds.y + bounds.height - BAR_ORB_EDGE_BOTTOM - BAR_ORB_RADIUS,
  };
}

export function boundsForOrbCenter(
  area: LayoutRect,
  anchor: BarAnchor,
  width: number,
  height: number,
  center: LayoutPoint,
): LayoutRect {
  const w = Math.min(width, area.width);
  const h = Math.min(height, area.height);
  const left = anchor.endsWith('left');
  const top = anchor.startsWith('top');
  const x = left
    ? center.x - BAR_ORB_EDGE_X - BAR_ORB_RADIUS
    : center.x + BAR_ORB_EDGE_X + BAR_ORB_RADIUS - w;
  const y = top
    ? center.y - BAR_ORB_EDGE_TOP - BAR_ORB_RADIUS
    : center.y + BAR_ORB_EDGE_BOTTOM + BAR_ORB_RADIUS - h;
  return clampBarBounds(area, { x, y, width: w, height: h });
}

export function resizeBoundsKeepingAnchor(
  area: LayoutRect,
  current: LayoutRect,
  anchor: BarAnchor,
  width: number,
  height: number,
): LayoutRect {
  const w = Math.min(width, area.width);
  const h = Math.min(height, area.height);
  const right = anchor.endsWith('right');
  const bottom = anchor.startsWith('bottom');
  const x = right ? current.x + current.width - w : current.x;
  const y = bottom ? current.y + current.height - h : current.y;
  return clampBarBounds(area, { x, y, width: w, height: h });
}

export const BAR_TOOLTIP_GAP = 12;
export const BAR_TOOLTIP_PAD = 16;

// Computes the tooltip window bounds around the orb. The tooltip has its own
// click-through window so showing it never resizes the bar window (which would
// regenerate pointerenter/pointerleave events and make the hint flicker).
export function tooltipBounds(
  workArea: LayoutRect,
  barBounds: LayoutRect,
  anchor: BarAnchor,
  tipWidth: number,
  tipHeight: number,
): LayoutRect {
  const center = orbCenterForBounds(barBounds, anchor);
  const orbLeft = center.x - BAR_ORB_RADIUS;
  const orbRight = center.x + BAR_ORB_RADIUS;
  const orbTop = center.y - BAR_ORB_RADIUS;
  const orbBottom = center.y + BAR_ORB_RADIUS;
  const width = Math.ceil(tipWidth) + BAR_TOOLTIP_PAD * 2;
  const height = Math.ceil(tipHeight) + BAR_TOOLTIP_PAD * 2;
  const x = anchor.endsWith('right')
    ? orbRight - Math.ceil(tipWidth) - BAR_TOOLTIP_PAD
    : orbLeft - BAR_TOOLTIP_PAD;
  const y = anchor.startsWith('top')
    ? orbBottom + BAR_TOOLTIP_GAP - BAR_TOOLTIP_PAD
    : orbTop - BAR_TOOLTIP_GAP - Math.ceil(tipHeight) - BAR_TOOLTIP_PAD;
  return clampBarBounds(workArea, { x, y, width, height });
}

export function dragWindowPosition(
  area: LayoutRect,
  cursor: LayoutPoint,
  offset: LayoutPoint,
  width: number,
  height: number,
): LayoutPoint {
  const maxX = area.x + Math.max(0, area.width - width);
  const maxY = area.y + Math.max(0, area.height - height);
  return {
    x: Math.round(Math.min(Math.max(cursor.x - offset.x, area.x), maxX)),
    y: Math.round(Math.min(Math.max(cursor.y - offset.y, area.y), maxY)),
  };
}
