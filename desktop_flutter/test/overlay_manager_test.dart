import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/shell/displays.dart';
import 'package:icode_dive_desktop/src/shell/native_shell.dart';
import 'package:icode_dive_desktop/src/shell/overlay_manager.dart';
import 'package:icode_dive_desktop/src/shell/protocol.dart';

class _FakeShell implements DesktopShell {
  final created = <String>[];
  final sent = <String, List<Map<String, dynamic>>>{};

  @override
  Stream<Map<Object?, Object?>> get events => const Stream.empty();

  @override
  Future<bool> createPopup({
    required String id,
    required String entrypoint,
    required ScreenRect bounds,
    bool focusable = true,
    bool clickThrough = false,
  }) async {
    created.add(id);
    return true;
  }

  @override
  Future<void> sendToPopup(String id, String message) async {
    (sent[id] ??= []).add(decodeMessage(message)!);
  }

  @override
  Future<void> showPopup(String id, {bool activate = false}) async {}

  @override
  Future<void> hidePopup(String id) async {}

  @override
  Future<void> destroyPopup(String id) async {}

  @override
  dynamic noSuchMethod(Invocation invocation) => Future<void>.value();
}

DisplayInfo _display(double x, {double scale = 1, bool primary = false}) => DisplayInfo(
      bounds: ScreenRect(x, 0, 1920, 1080),
      workArea: ScreenRect(x, 0, 1920, 1040),
      scale: scale,
      primary: primary,
    );

void main() {
  late _FakeShell shell;
  late OverlayManager overlays;

  setUp(() {
    shell = _FakeShell();
    overlays = OverlayManager(
      shell: shell,
      displays: Displays([_display(0, primary: true), _display(1920, scale: 2)]),
    );
  });

  tearDown(() => overlays.dispose());

  test('an action is shown in display-local logical pixels', () {
    overlays.showAction(const OverlayActionSpec(
      id: 'c1',
      kind: OverlayActionKind.click,
      label: 'Click',
      screenX: 2120,
      screenY: 300,
      cursorScreenX: 2020,
      cursorScreenY: 100,
      boundsScreen: ScreenRect(2100, 280, 40, 40),
    ));
    final actions = overlays.actionsByOverlay.values.expand((a) => a).toList();
    expect(actions, hasLength(1));
    final action = actions.single;
    expect(action.x, 100);
    expect(action.y, 150);
    expect(action.cursorX, 50);
    expect(action.bounds!.width, 20);
    expect(action.primary, isTrue);
  });

  test('a drag across displays is drawn on both, the end display owns the label', () {
    overlays.showAction(const OverlayActionSpec(
      id: 'd1',
      kind: OverlayActionKind.drag,
      label: 'Drag',
      screenX: 2400,
      screenY: 500,
      fromScreenX: 1000,
      fromScreenY: 500,
      toScreenX: 2400,
      toScreenY: 500,
    ));
    final actions = overlays.actionsByOverlay.values.expand((a) => a).toList();
    expect(actions, hasLength(2));
    expect(actions.where((a) => a.primary), hasLength(1));
    expect(actions.firstWhere((a) => a.primary).toX, (2400 - 1920) / 2);
  });

  test('a freehand stroke is drawn on every display its path crosses', () {
    // Start and end on the first display, a waypoint on the second.
    overlays.showAction(const OverlayActionSpec(
      id: 'p1',
      kind: OverlayActionKind.drag,
      label: 'Draw a stroke',
      screenX: 1000,
      screenY: 600,
      fromScreenX: 1000,
      fromScreenY: 500,
      toScreenX: 1000,
      toScreenY: 600,
      pathScreen: [(x: 2400, y: 500), (x: 2400, y: 600)],
    ));
    final actions = overlays.actionsByOverlay.values.expand((a) => a).toList();
    expect(actions, hasLength(2));
    final primary = actions.firstWhere((a) => a.primary);
    expect(primary.toX, 1000);
    expect(primary.path, [(x: 2400.0, y: 500.0), (x: 2400.0, y: 600.0)]);
    final second = actions.firstWhere((a) => !a.primary);
    expect(second.path, [(x: (2400 - 1920) / 2, y: 250.0), (x: (2400 - 1920) / 2, y: 300.0)]);

    // The path survives the trip to the overlay process.
    final decoded = OverlayAction.fromJson(second.toJson());
    expect(decoded.path, second.path);
  });

  test('a new action replaces the previous one and results clear after the hold', () {
    _withManualTimers((async) {
      overlays.showAction(const OverlayActionSpec(
          id: 'a', kind: OverlayActionKind.click, label: 'A', screenX: 10, screenY: 10));
      overlays.showAction(const OverlayActionSpec(
          id: 'b', kind: OverlayActionKind.press, label: 'B', screenX: 20, screenY: 20, keys: ['ctrl', 'c']));
      expect(overlays.hasAction('a'), isFalse);
      expect(overlays.hasAction('b'), isTrue);
      overlays.finishAction(const OverlayActionResult(id: 'b', outcome: OverlayActionOutcome.success, label: 'Done'));
      expect(overlays.resultsByOverlay.values.expand((r) => r), hasLength(1));
      async(const Duration(milliseconds: 3300));
      expect(overlays.hasAction('b'), isFalse);
    });
  });

  test('a loaded overlay gets the feedback mode and pending actions', () async {
    overlays.showAction(const OverlayActionSpec(
        id: 'a', kind: OverlayActionKind.open, label: 'Open', screenX: 10, screenY: 10));
    overlays.setActionFeedback('subtle');
    final id = shell.created.single;
    overlays.handlePopupMessage(id, {'type': 'ready'});
    await Future<void>.delayed(Duration.zero);
    final types = [for (final m in shell.sent[id]!) m['type']];
    expect(types, containsAllInOrder(['locale', 'actionFeedback', 'action']));
    expect(shell.sent[id]!.firstWhere((m) => m['type'] == 'actionFeedback')['mode'], 'subtle');
  });
}

/// Runs [body] with timers driven by hand (no fake_async dependency).
void _withManualTimers(void Function(void Function(Duration) elapse) body) {
  final zoneTimers = <_ZoneTimer>[];
  var now = Duration.zero;
  runZoned(
    () => body((by) {
      now += by;
      for (final timer in [...zoneTimers]) {
        if (!timer.cancelled && timer.due <= now) {
          timer.cancelled = true;
          timer.callback();
        }
      }
    }),
    zoneSpecification: ZoneSpecification(
      createTimer: (self, parent, zone, duration, callback) {
        final timer = _ZoneTimer(now + duration, callback);
        zoneTimers.add(timer);
        return timer;
      },
    ),
  );
}

class _ZoneTimer implements Timer {
  _ZoneTimer(this.due, this.callback);

  final Duration due;
  final void Function() callback;
  bool cancelled = false;

  @override
  void cancel() => cancelled = true;

  @override
  bool get isActive => !cancelled;

  @override
  int get tick => 0;
}
