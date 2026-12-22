import 'dart:async';

import '../i18n/i18n.dart';
import 'displays.dart';
import 'geometry.dart';
import 'native_shell.dart';
import 'protocol.dart';

/// A marker in physical screen pixels.
class OverlayMarkSpec {
  const OverlayMarkSpec({
    required this.id,
    required this.kind,
    required this.screenX,
    required this.screenY,
    this.toScreenX,
    this.toScreenY,
    this.label,
    this.tone = OverlayTone.action,
    this.ttl,
  });

  final String id;
  final OverlayMarkKind kind;
  final double screenX;
  final double screenY;
  final double? toScreenX;
  final double? toScreenY;
  final String? label;
  final OverlayTone tone;
  final Duration? ttl;
}

/// An in-flight AI action in physical screen pixels (OverlayActionSpec in
/// desktop/src/main/overlay.ts).
class OverlayActionSpec {
  const OverlayActionSpec({
    required this.id,
    required this.kind,
    required this.label,
    required this.screenX,
    required this.screenY,
    this.fromScreenX,
    this.fromScreenY,
    this.toScreenX,
    this.toScreenY,
    this.cursorScreenX,
    this.cursorScreenY,
    this.boundsScreen,
    this.button,
    this.count,
    this.direction,
    this.amount,
    this.keys,
    this.text,
    this.durationMs,
    this.glideMs,
    this.pathScreen,
    this.ttl,
  });

  final String id;
  final OverlayActionKind kind;
  final String label;
  final double screenX;
  final double screenY;
  final double? fromScreenX;
  final double? fromScreenY;
  final double? toScreenX;
  final double? toScreenY;
  final double? cursorScreenX;
  final double? cursorScreenY;
  final ScreenRect? boundsScreen;
  final String? button;
  final int? count;
  final String? direction;
  final int? amount;
  final List<String>? keys;
  final String? text;
  final int? durationMs;
  final int? glideMs;

  /// A drag's waypoints between its start and end, in physical screen pixels.
  final List<LayoutPoint>? pathScreen;
  final Duration? ttl;

  /// The polyline of a drag (start, waypoints, end), or null.
  List<LayoutPoint>? get dragPolyline {
    final fromX = fromScreenX, fromY = fromScreenY, toX = toScreenX, toY = toScreenY;
    if (kind != OverlayActionKind.drag || fromX == null || fromY == null || toX == null || toY == null) return null;
    return [(x: fromX, y: fromY), ...?pathScreen, (x: toX, y: toY)];
  }

  /// The action in [display]'s overlay-local logical pixels.
  OverlayAction localFor(DisplayInfo display, {required bool primary}) {
    final b = display.bounds;
    final s = display.scale;
    double lx(double v) => (v - b.x) / s;
    double ly(double v) => (v - b.y) / s;
    final rect = boundsScreen;
    return OverlayAction(
      id: id,
      kind: kind,
      label: label,
      x: lx(screenX),
      y: ly(screenY),
      fromX: fromScreenX == null ? null : lx(fromScreenX!),
      fromY: fromScreenY == null ? null : ly(fromScreenY!),
      toX: toScreenX == null ? null : lx(toScreenX!),
      toY: toScreenY == null ? null : ly(toScreenY!),
      cursorX: cursorScreenX == null ? null : lx(cursorScreenX!),
      cursorY: cursorScreenY == null ? null : ly(cursorScreenY!),
      bounds: rect == null ? null : OverlayRect(lx(rect.x), ly(rect.y), rect.width / s, rect.height / s),
      button: button,
      count: count,
      direction: direction,
      amount: amount,
      keys: keys == null ? null : List.of(keys!),
      text: text,
      durationMs: durationMs,
      glideMs: glideMs,
      path: pathScreen == null ? null : [for (final point in pathScreen!) (x: lx(point.x), y: ly(point.y))],
      primary: primary,
      createdAt: DateTime.now().millisecondsSinceEpoch,
    );
  }
}

class _DisplayState {
  _DisplayState(this.id, this.display);

  final String id;
  final DisplayInfo display;
  bool loaded = false;
  bool visible = false;
  final Map<String, OverlayMark> marks = {};
  final Map<String, OverlayAction> actions = {};
  final Map<String, OverlayActionResult> actionResults = {};
  Timer? hideTimer;

  bool get empty => marks.isEmpty && actions.isEmpty;
}

class _ActionRecord {
  _ActionRecord(this.displayKeys, this.timer);

  final List<String> displayKeys;
  Timer? timer;
}

class _MarkRecord {
  _MarkRecord(this.displayKey, this.timer);

  final String displayKey;
  final Timer? timer;
}

/// One transparent, click-through overlay per display that shows target
/// markers and the AI action layer. Port of desktop/src/main/overlay.ts.
class OverlayManager {
  OverlayManager({
    required this.shell,
    required this.displays,
    DiveLocale Function()? locale,
    this._actionFeedback = 'auto',
  }) : _locale = locale ?? (() => DiveLocale.en);

  static const idPrefix = 'overlay:';
  static const defaultActionTtl = Duration(seconds: 15);
  static const actionResultHold = Duration(milliseconds: 3200);

  final DesktopShell shell;
  final Displays displays;
  final DiveLocale Function() _locale;
  final Map<String, _DisplayState> _displays = {};
  final Map<String, _MarkRecord> _records = {};
  final Map<String, _ActionRecord> _actionRecords = {};
  String _actionFeedback;
  bool _suppressed = false;
  bool _disposed = false;
  int _nextWindow = 1;

  bool get suppressed => _suppressed;

  /// Marks per overlay, for tests.
  Map<String, List<OverlayMark>> get marksByOverlay => {
        for (final state in _displays.values) state.id: state.marks.values.toList(),
      };

  /// Actions per overlay, for tests.
  Map<String, List<OverlayAction>> get actionsByOverlay => {
        for (final state in _displays.values) state.id: state.actions.values.toList(),
      };

  /// Results per overlay, for tests.
  Map<String, List<OverlayActionResult>> get resultsByOverlay => {
        for (final state in _displays.values) state.id: state.actionResults.values.toList(),
      };

  String get actionFeedback => _actionFeedback;

  /// Sends the AI action feedback mode to every loaded overlay.
  void setActionFeedback(String mode) {
    _actionFeedback = mode;
    for (final state in _displays.values) {
      if (state.loaded) _send(state, 'actionFeedback', {'mode': mode});
    }
  }

  /// Sends the UI locale to every loaded overlay (LOCALE_CHANGED in main.ts).
  void sendLocale() {
    for (final state in _displays.values) {
      if (state.loaded) _send(state, 'locale', {'locale': _locale().code});
    }
  }

  bool owns(String popupId) => popupId.startsWith(idPrefix);

  void handlePopupMessage(String popupId, Map<String, dynamic> message) {
    if (message['type'] != 'ready') return;
    final state = _displays.values.where((s) => s.id == popupId).firstOrNull;
    if (state == null) return;
    state.loaded = true;
    _send(state, 'locale', {'locale': _locale().code});
    _send(state, 'actionFeedback', {'mode': _actionFeedback});
    for (final mark in state.marks.values) {
      _send(state, 'mark', {'mark': mark.toJson()});
    }
    for (final action in state.actions.values) {
      _send(state, 'action', {'action': action.toJson()});
    }
    for (final result in state.actionResults.values) {
      _send(state, 'actionResult', {'result': result.toJson()});
    }
  }

  /// Shows an AI action. Only one action visual is active at a time: a new
  /// one replaces the previous action and result on every display. A drag is
  /// drawn on every display its path crosses; the display with its end owns
  /// the label and the result.
  void showAction(OverlayActionSpec spec) {
    if (_suppressed || _disposed) return;
    List<DisplayInfo> targets;
    DisplayInfo? primary;
    final polyline = spec.dragPolyline;
    if (polyline != null) {
      final crossed = <String>{};
      targets = [];
      for (var i = 0; i + 1 < polyline.length; i++) {
        for (final display in displaysForSegment(polyline[i], polyline[i + 1], displays.list)) {
          if (crossed.add(display.key)) targets.add(display);
        }
      }
      if (targets.isEmpty) {
        final nearest = displays.nearestPoint(spec.screenX, spec.screenY);
        targets = [?nearest];
      }
      primary = displays.nearestPoint(polyline.last.x, polyline.last.y);
      if (primary != null && !targets.any((d) => d.key == primary!.key)) targets = [...targets, primary];
    } else {
      primary = displays.nearestPoint(spec.screenX, spec.screenY);
      targets = [?primary];
    }
    if (targets.isEmpty) return;

    for (final other in _actionRecords.keys.toList()) {
      clearAction(other);
    }

    final keys = <String>[];
    for (final display in targets) {
      final state = _ensureDisplay(display);
      final local = spec.localFor(display, primary: display.key == primary?.key);
      state.actions[local.id] = local;
      state.actionResults.remove(local.id);
      state.hideTimer?.cancel();
      state.hideTimer = null;
      if (!state.visible) {
        state.visible = true;
        unawaited(shell.showPopup(state.id));
      }
      if (state.loaded) _send(state, 'action', {'action': local.toJson()});
      keys.add(display.key);
    }
    final ttl = spec.ttl != null && spec.ttl! > Duration.zero ? spec.ttl! : defaultActionTtl;
    _actionRecords[spec.id] = _ActionRecord(keys, Timer(ttl, () => clearAction(spec.id)));
  }

  /// Shows how an action ended, then clears it after [hold].
  void finishAction(OverlayActionResult result, {Duration? hold}) {
    if (_suppressed || _disposed) return;
    final record = _actionRecords[result.id];
    if (record == null) return;
    record.timer?.cancel();
    for (final key in record.displayKeys) {
      final state = _displays[key];
      if (state == null || !state.actions.containsKey(result.id)) continue;
      state.actionResults[result.id] = result;
      if (!state.visible) {
        state.visible = true;
        unawaited(shell.showPopup(state.id));
      }
      if (state.loaded) _send(state, 'actionResult', {'result': result.toJson()});
    }
    final wait = hold != null && hold > Duration.zero ? hold : actionResultHold;
    record.timer = Timer(wait, () => clearAction(result.id));
  }

  bool hasAction(String id) => _actionRecords.containsKey(id);

  void clearAction(String id) {
    final record = _actionRecords.remove(id);
    if (record == null) return;
    record.timer?.cancel();
    for (final key in record.displayKeys) {
      final state = _displays[key];
      if (state == null) continue;
      final hadAction = state.actions.remove(id) != null;
      final hadResult = state.actionResults.remove(id) != null;
      if ((hadAction || hadResult) && state.loaded) {
        _send(state, 'actionClear', {
          'ids': [id],
        });
      }
      _scheduleHideIfEmpty(state);
    }
  }

  void showMark(OverlayMarkSpec spec) {
    if (_suppressed || _disposed) return;
    final display = displays.nearestPoint(spec.screenX, spec.screenY);
    if (display == null) return;
    final state = _ensureDisplay(display);
    final b = display.bounds;
    final s = display.scale;
    final local = OverlayMark(
      id: spec.id,
      kind: spec.kind,
      x: (spec.screenX - b.x) / s,
      y: (spec.screenY - b.y) / s,
      toX: spec.toScreenX == null ? null : (spec.toScreenX! - b.x) / s,
      toY: spec.toScreenY == null ? null : (spec.toScreenY! - b.y) / s,
      label: spec.label,
      tone: spec.tone,
    );
    state.marks[local.id] = local;
    state.hideTimer?.cancel();
    state.hideTimer = null;
    if (!state.visible) {
      state.visible = true;
      unawaited(shell.showPopup(state.id));
    }
    if (state.loaded) {
      _send(state, 'mark', {'mark': local.toJson()});
    }
    _records.remove(spec.id)?.timer?.cancel();
    final ttl = spec.ttl;
    final timer = ttl != null && ttl > Duration.zero ? Timer(ttl, () => clearMark(spec.id)) : null;
    _records[spec.id] = _MarkRecord(display.key, timer);
  }

  void clearMark(String id) {
    final record = _records.remove(id);
    if (record == null) return;
    record.timer?.cancel();
    final state = _displays[record.displayKey];
    if (state == null) return;
    state.marks.remove(id);
    if (state.loaded) {
      _send(state, 'clear', {
        'ids': [id],
      });
    }
    _scheduleHideIfEmpty(state);
  }

  void clearAll({bool immediate = false}) {
    for (final record in _records.values) {
      record.timer?.cancel();
    }
    _records.clear();
    for (final record in _actionRecords.values) {
      record.timer?.cancel();
    }
    _actionRecords.clear();
    for (final state in _displays.values) {
      state.marks.clear();
      state.actions.clear();
      state.actionResults.clear();
      if (state.loaded) {
        _send(state, 'clear', {'all': true});
        _send(state, 'actionClear', {'all': true});
      }
      if (immediate) {
        state.hideTimer?.cancel();
        state.hideTimer = null;
        _hide(state);
      } else {
        _scheduleHideIfEmpty(state);
      }
    }
  }

  void suppress() {
    _suppressed = true;
    clearAll(immediate: true);
  }

  void resume() {
    _suppressed = false;
  }

  /// An overlay's process ended on its own. Its marks are dropped; the next
  /// mark on that display starts a new overlay.
  void handlePopupExited(String popupId) {
    final entry = _displays.entries.where((e) => e.value.id == popupId).firstOrNull;
    if (entry == null) return;
    entry.value.hideTimer?.cancel();
    _displays.remove(entry.key);
    _records.removeWhere((_, record) {
      if (record.displayKey != entry.key) return false;
      record.timer?.cancel();
      return true;
    });
    for (final record in _actionRecords.values) {
      record.displayKeys.remove(entry.key);
    }
  }

  void handleDisplayChange() {
    clearAll(immediate: true);
    _destroyAll();
  }

  void dispose() {
    if (_disposed) return;
    _disposed = true;
    clearAll(immediate: true);
    _destroyAll();
  }

  void _destroyAll() {
    for (final state in _displays.values) {
      state.hideTimer?.cancel();
      unawaited(shell.destroyPopup(state.id));
    }
    _displays.clear();
  }

  _DisplayState _ensureDisplay(DisplayInfo display) {
    final existing = _displays[display.key];
    if (existing != null) return existing;
    final state = _DisplayState('$idPrefix${_nextWindow++}', display);
    _displays[display.key] = state;
    unawaited(shell.createPopup(
      id: state.id,
      entrypoint: 'overlayMain',
      bounds: display.bounds,
      focusable: false,
      clickThrough: true,
    ));
    return state;
  }

  void _scheduleHideIfEmpty(_DisplayState state) {
    if (!state.empty) return;
    state.hideTimer?.cancel();
    state.hideTimer = Timer(const Duration(milliseconds: 240), () {
      state.hideTimer = null;
      if (state.empty) _hide(state);
    });
  }

  void _hide(_DisplayState state) {
    if (!state.visible) return;
    state.visible = false;
    unawaited(shell.hidePopup(state.id));
  }

  void _send(_DisplayState state, String type, Map<String, Object?> fields) {
    unawaited(shell.sendToPopup(state.id, encodeMessage(type, fields)));
  }
}
