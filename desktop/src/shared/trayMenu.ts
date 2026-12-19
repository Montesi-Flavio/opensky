export interface TrayRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface TrayPoint {
  x: number;
  y: number;
}

// Conservative DIP estimate for the Windows tray menu (three items plus a
// separator and vertical padding). Electron's Views menu uses the supplied
// point as its top-left anchor and only avoids display bounds, not the
// taskbar, so the computed anchor must stay inside the monitor work area.
export const TRAY_MENU_WIDTH = 176;
export const TRAY_MENU_HEIGHT = 124;

const EDGE_PADDING = 8;
const TRAY_GAP = 4;

export function trayMenuAnchor(trayBounds: TrayRect, workArea: TrayRect): TrayPoint {
  const minX = workArea.x + EDGE_PADDING;
  const maxX = workArea.x + Math.max(0, workArea.width - TRAY_MENU_WIDTH - EDGE_PADDING);
  const minY = workArea.y + EDGE_PADDING;
  const maxY = workArea.y + Math.max(0, workArea.height - TRAY_MENU_HEIGHT - EDGE_PADDING);

  const hasBounds = trayBounds.width > 0 && trayBounds.height > 0;
  let x = hasBounds
    ? trayBounds.x + trayBounds.width - TRAY_MENU_WIDTH
    : workArea.x + workArea.width - TRAY_MENU_WIDTH - EDGE_PADDING;

  let y = maxY;
  if (hasBounds) {
    const above = trayBounds.y - TRAY_MENU_HEIGHT - TRAY_GAP;
    const below = trayBounds.y + trayBounds.height + TRAY_GAP;
    if (above >= minY) {
      y = above;
    } else if (below <= maxY) {
      y = below;
    } else {
      y = maxY;
    }
  }

  return {
    x: Math.round(Math.min(Math.max(x, minX), maxX)),
    y: Math.round(Math.min(Math.max(y, minY), maxY)),
  };
}
