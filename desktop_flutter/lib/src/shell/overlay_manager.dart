import 'dart:async';

import '../i18n/i18n.dart';
import 'displays.dart';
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

class _DisplayState {
  _DisplayState(this.id, this.display);

  final String id;
  final DisplayInfo display;
  bool loaded = false;
  bool visible = false;
  final Map<String, OverlayMark> marks = {};
  Timer? hideTimer;
}

class _MarkRecord {
  _MarkRecord(this.displayKey, this.timer);

  final String displayKey;
  final Timer? timer;
}

/// One transparent, click-through overlay per display that shows target
/// markers. Port of desktop/src/main/overlay.ts.
class OverlayManager {
  OverlayManager({required this.shell, required this.displays, DiveLocale Function()? locale})
      : _locale = locale ?? (() => DiveLocale.en);

  static const idPrefix = 'overlay:';

  final DesktopShell shell;
  final Displays displays;
  final DiveLocale Function() _locale;
  final Map<String, _DisplayState> _displays = {};
  final Map<String, _MarkRecord> _records = {};
  bool _suppressed = false;
  bool _disposed = false;
  int _nextWindow = 1;

  bool get suppressed => _suppressed;

  /// Marks per overlay, for tests.
  Map<String, List<OverlayMark>> get marksByOverlay => {
        for (final state in _displays.values) state.id: state.marks.values.toList(),
      };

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
    for (final mark in state.marks.values) {
      _send(state, 'mark', {'mark': mark.toJson()});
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
    for (final state in _displays.values) {
      state.marks.clear();
      if (state.loaded) {
        _send(state, 'clear', {'all': true});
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
    if (state.marks.isNotEmpty) return;
    state.hideTimer?.cancel();
    state.hideTimer = Timer(const Duration(milliseconds: 240), () {
      state.hideTimer = null;
      if (state.marks.isEmpty) _hide(state);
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
