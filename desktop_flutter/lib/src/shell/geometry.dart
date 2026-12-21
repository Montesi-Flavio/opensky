import 'dart:math' as math;

import 'displays.dart' show clampDouble;
import 'native_shell.dart';
import 'protocol.dart';

// Port of desktop/src/shared/barLayout.ts, geometry.ts and trayMenu.ts.
// Electron works in DIPs; the Flutter shell positions windows in physical
// pixels, so the orb measurements take the display's [scale].

typedef LayoutPoint = ({double x, double y});

// The orb size and the stage padding around it (bar.css / BarApp). The window
// is sized to the stage, so the orb stays at the stage's anchored corner and
// its screen position can be kept across resizes and anchor changes.
const barOrbSize = 68.0;
const barOrbRadius = barOrbSize / 2;
const barOrbEdgeX = 32.0;
const barOrbEdgeTop = 28.0;
const barOrbEdgeBottom = 26.0;

ScreenRect clampBarBounds(ScreenRect area, ScreenRect bounds) {
  final width = math.min(bounds.width, area.width);
  final height = math.min(bounds.height, area.height);
  final maxX = area.x + math.max(0, area.width - width);
  final maxY = area.y + math.max(0, area.height - height);
  return ScreenRect(
    clampDouble(bounds.x, area.x, maxX).roundToDouble(),
    clampDouble(bounds.y, area.y, maxY).roundToDouble(),
    width,
    height,
  );
}

ScreenRect cornerBounds(ScreenRect area, BarAnchor anchor, double width, double height) {
  final w = math.min(width, area.width);
  final h = math.min(height, area.height);
  return ScreenRect(
    anchor.right ? area.x + area.width - w : area.x,
    anchor.bottom ? area.y + area.height - h : area.y,
    w,
    h,
  );
}

BarAnchor anchorForPoint(ScreenRect area, LayoutPoint point) => BarAnchor.of(
      bottom: point.y >= area.y + area.height / 2,
      right: point.x >= area.x + area.width / 2,
    );

LayoutPoint orbCenterForBounds(ScreenRect bounds, BarAnchor anchor, [double scale = 1]) {
  final edgeX = (barOrbEdgeX + barOrbRadius) * scale;
  return (
    x: anchor.right ? bounds.x + bounds.width - edgeX : bounds.x + edgeX,
    y: anchor.bottom
        ? bounds.y + bounds.height - (barOrbEdgeBottom + barOrbRadius) * scale
        : bounds.y + (barOrbEdgeTop + barOrbRadius) * scale,
  );
}

ScreenRect boundsForOrbCenter(
  ScreenRect area,
  BarAnchor anchor,
  double width,
  double height,
  LayoutPoint center, [
  double scale = 1,
]) {
  final w = math.min(width, area.width);
  final h = math.min(height, area.height);
  final edgeX = (barOrbEdgeX + barOrbRadius) * scale;
  final x = anchor.right ? center.x + edgeX - w : center.x - edgeX;
  final y = anchor.bottom
      ? center.y + (barOrbEdgeBottom + barOrbRadius) * scale - h
      : center.y - (barOrbEdgeTop + barOrbRadius) * scale;
  return clampBarBounds(area, ScreenRect(x, y, w, h));
}

ScreenRect resizeBoundsKeepingAnchor(
  ScreenRect area,
  ScreenRect current,
  BarAnchor anchor,
  double width,
  double height,
) {
  final w = math.min(width, area.width);
  final h = math.min(height, area.height);
  final x = anchor.right ? current.x + current.width - w : current.x;
  final y = anchor.bottom ? current.y + current.height - h : current.y;
  return clampBarBounds(area, ScreenRect(x, y, w, h));
}

/// Whether the closed segment [from]–[to] crosses [rect] (Liang–Barsky).
bool segmentIntersectsRect(LayoutPoint from, LayoutPoint to, ScreenRect rect) {
  final values = [from.x, from.y, to.x, to.y, rect.x, rect.y, rect.width, rect.height];
  if (values.any((v) => !v.isFinite) || rect.width <= 0 || rect.height <= 0) return false;
  final dx = to.x - from.x;
  final dy = to.y - from.y;
  var t0 = 0.0;
  var t1 = 1.0;
  final p = [-dx, dx, -dy, dy];
  final q = [
    from.x - rect.x,
    rect.x + rect.width - from.x,
    from.y - rect.y,
    rect.y + rect.height - from.y,
  ];
  for (var i = 0; i < 4; i++) {
    if (p[i] == 0) {
      if (q[i] < 0) return false;
      continue;
    }
    final ratio = q[i] / p[i];
    if (p[i] < 0) {
      if (ratio > t0) t0 = ratio;
    } else if (ratio < t1) {
      t1 = ratio;
    }
    if (t0 > t1) return false;
  }
  return true;
}

/// The displays a drag from [from] to [to] crosses, in list order.
List<DisplayInfo> displaysForSegment(LayoutPoint from, LayoutPoint to, List<DisplayInfo> displays) => [
      for (final display in displays)
        if (segmentIntersectsRect(from, to, display.bounds)) display,
    ];
