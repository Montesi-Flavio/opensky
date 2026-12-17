import 'dart:async';

import '../i18n/i18n.dart';
import 'displays.dart';
import 'native_shell.dart';
import 'protocol.dart';

/// A point in physical screen pixels.
typedef ScreenPoint = ({double x, double y});

/// The target-anchored approval popup. Port of
/// desktop/src/main/confirmPill.ts; sizes are logical pixels scaled to the
/// anchor's display.
class ConfirmPillManager {
  ConfirmPillManager({required this.shell, required this.displays, DiveLocale Function()? locale})
      : _locale = locale ?? (() => DiveLocale.en);

  /// Creates the popup window; call once the displays are known.
  void init() => _ensureWindow();

  static const id = 'pill';
  static const width = 520.0;
  static const defaultHeight = 124.0;
  static const minHeight = 56.0;
  static const maxHeight = 360.0;
  static const displayMargin = 10.0;
  static const anchorGap = 16.0;
  static const revealFallback = Duration(milliseconds: 90);

  final DesktopShell shell;
  final Displays displays;
  final DiveLocale Function() _locale;
  bool _created = false;
  bool _loaded = false;
  bool _visible = false;
  bool _focused = false;
  ({PillApproval approval, ScreenPoint anchor})? _current;
  double _height = defaultHeight;
  bool _awaitingLayout = false;
  Timer? _revealTimer;
  bool _disposed = false;

  /// The request on screen, if any.
  String? get currentRequestId => _current?.approval.requestId;
  bool get isVisible => _visible;
  bool get isFocused => _visible && _focused;

  void handlePopupMessage(Map<String, dynamic> message) {
    switch (message['type']) {
      case 'ready':
        _loaded = true;
        _send('locale', {'locale': _locale().code});
        _positionWindow();
        if (_current != null) _beginShow();
      case 'resize':
        final height = message['height'];
        if (height is num) setHeight(height.toDouble());
    }
  }

  /// The pill's process ended on its own: start a new one, and show the
  /// pending request again once it is ready.
  void handlePopupExited() {
    if (_disposed) return;
    _created = false;
    _loaded = false;
    _visible = false;
    _focused = false;
    _cancelReveal();
    _ensureWindow();
  }

  /// Sends the UI locale to the pill (LOCALE_CHANGED in main.ts).
  void sendLocale() {
    if (_loaded) _send('locale', {'locale': _locale().code});
  }

  void handleFocus(bool focused) {
    _focused = focused;
  }

  void show(PillApproval approval, ScreenPoint anchor) {
    if (_disposed) return;
    _current = (approval: approval, anchor: anchor);
    _ensureWindow();
    if (!_loaded) return;
    _beginShow();
  }

  void hide() {
    _current = null;
    _cancelReveal();
    _awaitingLayout = false;
    if (!_created) return;
    if (_loaded) _send('hide');
    if (_visible) {
      _visible = false;
      unawaited(shell.hidePopup(id));
    }
  }

  void hideForRequest(String requestId) {
    if (_current?.approval.requestId == requestId) hide();
  }

  /// [rawHeight] is in logical pixels.
  void setHeight(double rawHeight) {
    if (!rawHeight.isFinite) return;
    final next = clampDouble(rawHeight.ceilToDouble(), minHeight, maxHeight);
    final changed = next != _height;
    _height = next;
    if (_current == null) return;
    if (changed) _positionWindow();
    if (_awaitingLayout && _loaded) _reveal();
  }

  void handleDisplayChange() {
    if (_current == null) return;
    _positionWindow();
  }

  void dispose() {
    if (_disposed) return;
    _disposed = true;
    _current = null;
    _cancelReveal();
    if (_created) unawaited(shell.destroyPopup(id));
    _created = false;
    _loaded = false;
  }

  void _ensureWindow() {
    if (_disposed || _created) return;
    _created = true;
    final display = displays.primary;
    final scale = display?.scale ?? 1;
    unawaited(shell.createPopup(
      id: id,
      entrypoint: 'pillMain',
      bounds: ScreenRect(
        display?.workArea.x ?? 0,
        display?.workArea.y ?? 0,
        width * scale,
        _height * scale,
      ),
    ));
  }

  void _beginShow() {
    final current = _current;
    if (!_loaded || current == null) return;
    _cancelReveal();
    if (_visible) {
      _positionWindow();
      _send('show', {'approval': current.approval.toJson()});
      return;
    }
    _awaitingLayout = true;
    _positionWindow();
    _send('show', {'approval': current.approval.toJson()});
    _revealTimer = Timer(revealFallback, () {
      _revealTimer = null;
      _reveal();
    });
  }

  void _reveal() {
    _cancelReveal();
    _awaitingLayout = false;
    if (_current == null || !_loaded) return;
    _positionWindow();
    if (!_visible) {
      _visible = true;
      unawaited(shell.showPopup(id));
    }
  }

  void _cancelReveal() {
    _revealTimer?.cancel();
    _revealTimer = null;
  }

  /// Where the pill goes for the current anchor, in physical pixels.
  ScreenRect? placement() {
    final current = _current;
    if (current == null) return null;
    final anchor = current.anchor;
    final display = displays.nearestPoint(anchor.x, anchor.y);
    if (display == null) return null;
    final s = display.scale;
    final area = display.workArea;
    final w = width * s;
    final h = _height * s;
    final margin = displayMargin * s;
    final gap = anchorGap * s;
    final x = clampDouble(
      (anchor.x - w / 2).roundToDouble(),
      area.x + margin,
      area.right - w - margin,
    );
    final spaceBelow = area.bottom - (anchor.y + gap) - margin;
    final spaceAbove = anchor.y - gap - (area.y + margin);
    final double preferredY;
    if (spaceBelow >= h) {
      preferredY = anchor.y + gap;
    } else if (spaceAbove >= h) {
      preferredY = anchor.y - gap - h;
    } else if (spaceBelow >= spaceAbove) {
      preferredY = anchor.y + gap;
    } else {
      preferredY = anchor.y - gap - h;
    }
    final y = clampDouble(preferredY.roundToDouble(), area.y + margin, area.bottom - h - margin);
    return ScreenRect(x.roundToDouble(), y.roundToDouble(), w.roundToDouble(), h.roundToDouble());
  }

  void _positionWindow() {
    final rect = placement();
    if (rect != null) unawaited(shell.setPopupBounds(id, rect));
  }

  void _send(String type, [Map<String, Object?> fields = const {}]) {
    unawaited(shell.sendToPopup(id, encodeMessage(type, fields)));
  }
}
