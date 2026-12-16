import 'dart:math' as math;

import 'native_shell.dart';

/// Display lookups in physical pixels, like Electron's `screen` helpers.
class Displays {
  Displays([this.list = const []]);

  List<DisplayInfo> list;

  DisplayInfo? get primary =>
      list.where((display) => display.primary).firstOrNull ?? list.firstOrNull;

  /// The display containing the point, else the nearest one.
  DisplayInfo? nearestPoint(double x, double y) {
    DisplayInfo? best;
    var bestDistance = double.infinity;
    for (final display in list) {
      final b = display.bounds;
      if (b.contains(x, y)) return display;
      final dx = x < b.x ? b.x - x : (x > b.right ? x - b.right : 0.0);
      final dy = y < b.y ? b.y - y : (y > b.bottom ? y - b.bottom : 0.0);
      final distance = dx * dx + dy * dy;
      if (distance < bestDistance) {
        bestDistance = distance;
        best = display;
      }
    }
    return best;
  }

  /// The display that overlaps [rect] the most.
  DisplayInfo? matching(ScreenRect rect) {
    DisplayInfo? best;
    var bestArea = 0.0;
    for (final display in list) {
      final b = display.bounds;
      final w = math.min(b.right, rect.right) - math.max(b.x, rect.x);
      final h = math.min(b.bottom, rect.bottom) - math.max(b.y, rect.y);
      final area = w > 0 && h > 0 ? w * h : 0.0;
      if (area > bestArea) {
        bestArea = area;
        best = display;
      }
    }
    return best ?? nearestPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
  }
}

double clampDouble(double value, double min, double max) {
  if (max < min) return min;
  return value < min ? min : (value > max ? max : value);
}
