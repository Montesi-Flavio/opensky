import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/i18n/i18n.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/settings.dart';
import 'package:icode_dive_desktop/src/shell/action_visuals.dart';
import 'package:icode_dive_desktop/src/shell/geometry.dart';
import 'package:icode_dive_desktop/src/shell/native_shell.dart';
import 'package:icode_dive_desktop/src/shell/protocol.dart';
import 'package:icode_dive_desktop/src/shell/ui_state.dart';
import 'package:path/path.dart' as p;

// Ports of desktop/tests/barLayout.test.ts, geometry.test.ts, uiState.test.ts
// and the actionFeedback cases of settings.test.ts.

const area = ScreenRect(0, 0, 1920, 1032);

void expectInside(ScreenRect bounds, ScreenRect workArea) {
  expect(bounds.x, greaterThanOrEqualTo(workArea.x));
  expect(bounds.y, greaterThanOrEqualTo(workArea.y));
  expect(bounds.right, lessThanOrEqualTo(workArea.right));
  expect(bounds.bottom, lessThanOrEqualTo(workArea.bottom));
}

void main() {
  group('bar layout', () {
    test('corner bounds anchor each corner inside the work area', () {
      expect(cornerBounds(area, BarAnchor.bottomRight, 132, 122), const ScreenRect(1788, 910, 132, 122));
      expect(cornerBounds(area, BarAnchor.topLeft, 132, 122), const ScreenRect(0, 0, 132, 122));
      expect(cornerBounds(area, BarAnchor.topRight, 132, 122), const ScreenRect(1788, 0, 132, 122));
      expect(cornerBounds(area, BarAnchor.bottomLeft, 132, 122), const ScreenRect(0, 910, 132, 122));
    });

    test('resizing keeps the anchored edges fixed instead of snapping to a corner', () {
      const dropped = ScreenRect(800, 400, 132, 122);
      final grown = resizeBoundsKeepingAnchor(area, dropped, BarAnchor.bottomRight, 352, 294);
      expect(grown.right, dropped.right);
      expect(grown.bottom, dropped.bottom);
      expect(grown.width, 352);
      expectInside(grown, area);

      const topLeft = ScreenRect(300, 200, 132, 122);
      final grownTopLeft = resizeBoundsKeepingAnchor(area, topLeft, BarAnchor.topLeft, 352, 294);
      expect(grownTopLeft.x, topLeft.x);
      expect(grownTopLeft.y, topLeft.y);
      expectInside(grownTopLeft, area);
    });

    test('anchoring flips with the drop quadrant and preserves the orb screen center', () {
      const dropped = ScreenRect(260, 300, 132, 122);
      final center = orbCenterForBounds(dropped, BarAnchor.bottomRight);
      final anchor = anchorForPoint(area, center);
      expect(anchor, BarAnchor.topLeft);
      final moved = boundsForOrbCenter(area, anchor, 352, 294, center);
      final movedCenter = orbCenterForBounds(moved, anchor);
      expect(movedCenter.x, center.x);
      expect(movedCenter.y, center.y);
      expectInside(moved, area);
    });

    test('the orb center scales with the display', () {
      const bounds = ScreenRect(1000, 500, 264, 244);
      final center = orbCenterForBounds(bounds, BarAnchor.bottomRight, 2);
      expect(center.x, 1264 - (32 + 34) * 2);
      expect(center.y, 744 - (26 + 34) * 2);
      final back = boundsForOrbCenter(const ScreenRect(0, 0, 3840, 2064), BarAnchor.bottomRight, 264, 244, center, 2);
      expect(back, bounds);
    });

    test('bounds are clamped inside the work area near screen edges', () {
      const dropped = ScreenRect(1850, 1000, 132, 122);
      final center = orbCenterForBounds(dropped, BarAnchor.bottomRight);
      final anchor = anchorForPoint(area, center);
      final next = boundsForOrbCenter(area, anchor, 132, 122, center);
      expectInside(next, area);
      expect(next.right, area.width);
      expect(next.bottom, area.height);
    });
  });

  group('drag geometry', () {
    test('segment intersects rect inside, crossing and touching bounds', () {
      const rect = ScreenRect(100, 100, 200, 100);
      expect(segmentIntersectsRect((x: 150, y: 150), (x: 250, y: 180), rect), isTrue);
      expect(segmentIntersectsRect((x: 0, y: 150), (x: 500, y: 150), rect), isTrue);
      expect(segmentIntersectsRect((x: 50, y: 50), (x: 400, y: 250), rect), isTrue);
      expect(segmentIntersectsRect((x: 100, y: 100), (x: 100, y: 100), rect), isTrue);
      expect(segmentIntersectsRect((x: 300, y: 150), (x: 350, y: 150), rect), isTrue);
      expect(segmentIntersectsRect((x: 150, y: 100), (x: 150, y: 50), rect), isTrue);
    });

    test('segment outside rect does not intersect', () {
      const rect = ScreenRect(100, 100, 200, 100);
      expect(segmentIntersectsRect((x: 0, y: 0), (x: 50, y: 50), rect), isFalse);
      expect(segmentIntersectsRect((x: 0, y: 300), (x: 500, y: 300), rect), isFalse);
      expect(segmentIntersectsRect((x: 301, y: 0), (x: 301, y: 300), rect), isFalse);
      expect(segmentIntersectsRect((x: 50, y: 50), (x: 50, y: 50), rect), isFalse);
      expect(segmentIntersectsRect((x: 0, y: 0), (x: 10, y: 10), const ScreenRect(0, 0, 0, 10)), isFalse);
    });

    test('displaysForSegment returns every crossed display including negative coords', () {
      DisplayInfo display(double x, double w, double h) =>
          DisplayInfo(bounds: ScreenRect(x, 0, w, h), workArea: ScreenRect(x, 0, w, h), scale: 1, primary: x == 0);
      final displays = [display(-1280, 1280, 720), display(0, 1920, 1080), display(1920, 1280, 720)];
      List<double> ids(LayoutPoint a, LayoutPoint b) => [for (final d in displaysForSegment(a, b, displays)) d.bounds.x];
      expect(ids((x: -600, y: 300), (x: -100, y: 400)), [-1280]);
      expect(ids((x: -600, y: 300), (x: 500, y: 500)), [-1280, 0]);
      expect(ids((x: -600, y: 300), (x: 2600, y: 400)), [-1280, 0, 1920]);
      expect(ids((x: 100, y: 100), (x: 200, y: 200)), [0]);
      expect(ids((x: -2000, y: 100), (x: -1500, y: 100)), isEmpty);
    });
  });

  group('ui state', () {
    test('saves and loads the orb placement', () {
      final dir = Directory.systemTemp.createTempSync('dive-ui-state');
      addTearDown(() => dir.deleteSync(recursive: true));
      final path = p.join(dir.path, 'nested', 'ui-state.json');
      expect(loadBarPlacement(path), isNull);
      saveBarPlacement(path, const BarPlacement(anchor: BarAnchor.topLeft, x: 120.4, y: 88.6));
      final loaded = loadBarPlacement(path)!;
      expect(loaded.anchor, BarAnchor.topLeft);
      expect(loaded.x, 120);
      expect(loaded.y, 89);
    });

    test('ignores invalid placements', () {
      final dir = Directory.systemTemp.createTempSync('dive-ui-state');
      addTearDown(() => dir.deleteSync(recursive: true));
      final path = p.join(dir.path, 'ui-state.json');
      File(path).writeAsStringSync('{"version":1,"barPlacement":{"anchor":"middle","x":1,"y":2}}');
      expect(loadBarPlacement(path), isNull);
      File(path).writeAsStringSync('not json');
      expect(loadBarPlacement(path), isNull);
    });
  });

  group('action feedback setting', () {
    test('defaults to auto and keeps valid modes', () {
      expect(const AppSettings().actionFeedback, 'auto');
      for (final mode in actionFeedbackModes) {
        expect(AppSettings.fromJson({'actionFeedback': mode}).actionFeedback, mode);
      }
      expect(AppSettings.fromJson({'actionFeedback': 'fancy'}).actionFeedback, 'auto');
      expect(AppSettings.fromJson({'actionFeedback': ' off '}).actionFeedback, 'off');
      expect(const AppSettings(actionFeedback: 'subtle').toJson()['actionFeedback'], 'subtle');
    });
  });

  group('action visuals', () {
    test('maps tools to overlay kinds', () {
      expect(overlayActionKindForTool('click'), OverlayActionKind.click);
      expect(overlayActionKindForTool(' Scroll '), OverlayActionKind.scroll);
      expect(overlayActionKindForTool('open_url'), OverlayActionKind.open);
      expect(overlayActionKindForTool('open_app'), OverlayActionKind.open);
      expect(overlayActionKindForTool('observe'), isNull);
    });

    test('an act result also ends its steps', () {
      expect(isResultOfCall('c1', 'c1'), isTrue);
      expect(isResultOfCall('c1', 'c1-3'), isTrue);
      expect(isResultOfCall('c1', 'c12'), isFalse);
      expect(isResultOfCall('c1', 'c1-x'), isFalse);
      expect(isResultOfCall('c1-3', 'c1'), isFalse);
    });

    test('classifies tool results', () {
      OverlayActionOutcome outcome(Map<String, dynamic> data) =>
          classifyOverlayResult('c1', LiveEvent({'type': 'tool_result', ...data}), DiveLocale.en).outcome;
      expect(outcome({'ok': true}), OverlayActionOutcome.success);
      expect(outcome({'ok': true, 'verdict': {'kind': 'contradicted'}}), OverlayActionOutcome.warning);
      expect(outcome({'ok': false, 'status': 'cancelled', 'error': 'cancelled: user took over input'}),
          OverlayActionOutcome.takeover);
      expect(outcome({'ok': false, 'status': 'cancelled'}), OverlayActionOutcome.cancelled);
      final stale = classifyOverlayResult(
        'c1',
        const LiveEvent({'type': 'tool_result', 'ok': false, 'status': 'rejected', 'error': 'stale observation'}),
        DiveLocale.en,
      );
      expect(stale.label, 'Not executed · screen changed');
      for (final error in ['stale_target: moved', 'stale_element: e3']) {
        expect(
          classifyOverlayResult(
            'c1',
            LiveEvent({'type': 'tool_result', 'ok': false, 'status': 'rejected', 'error': error}),
            DiveLocale.en,
          ).label,
          'Not executed · screen changed',
        );
      }
      expect(
        classifyOverlayResult('c1', const LiveEvent({'ok': false, 'error': 'approval denied'}), DiveLocale.it).label,
        'Non approvato',
      );
    });

    test('adds the notch count to a scroll label', () {
      final label = overlayActionLabel('scroll', {'direction': 'down'}, {'amount': 5}, DiveLocale.en);
      expect(label, endsWith('· 5 notches'));
    });
  });
}
