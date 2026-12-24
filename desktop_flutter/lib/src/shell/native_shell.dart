import 'dart:async';

import 'package:flutter/services.dart';

/// A rectangle in physical screen pixels.
class ScreenRect {
  const ScreenRect(this.x, this.y, this.width, this.height);

  factory ScreenRect.fromMap(Map<Object?, Object?> map, [String prefix = '']) {
    double n(String key) {
      final value = map[prefix.isEmpty ? key : '$prefix${key[0].toUpperCase()}${key.substring(1)}'];
      return value is num ? value.toDouble() : 0;
    }

    return ScreenRect(n('x'), n('y'), n('width'), n('height'));
  }

  final double x;
  final double y;
  final double width;
  final double height;

  double get right => x + width;
  double get bottom => y + height;

  bool contains(double px, double py) => px >= x && px < right && py >= y && py < bottom;

  ScreenRect inflate(double delta) =>
      ScreenRect(x - delta, y - delta, width + delta * 2, height + delta * 2);

  bool overlaps(ScreenRect other) =>
      x <= other.right && right >= other.x && y <= other.bottom && bottom >= other.y;

  Map<String, Object> toMap() => {
        'x': x.round(),
        'y': y.round(),
        'width': width.round(),
        'height': height.round(),
      };

  @override
  bool operator ==(Object other) =>
      other is ScreenRect &&
      other.x == x &&
      other.y == y &&
      other.width == width &&
      other.height == height;

  @override
  int get hashCode => Object.hash(x, y, width, height);

  @override
  String toString() => 'ScreenRect($x, $y, $width×$height)';
}

class DisplayInfo {
  const DisplayInfo({
    required this.bounds,
    required this.workArea,
    required this.scale,
    required this.primary,
  });

  factory DisplayInfo.fromMap(Map<Object?, Object?> map) => DisplayInfo(
        bounds: ScreenRect.fromMap(map),
        workArea: ScreenRect.fromMap(map, 'work'),
        scale: map['scale'] is num ? (map['scale']! as num).toDouble() : 1,
        primary: map['primary'] == true,
      );

  final ScreenRect bounds;
  final ScreenRect workArea;

  /// Physical pixels per logical pixel.
  final double scale;
  final bool primary;

  String get key => '${bounds.x.round()},${bounds.y.round()},'
      '${bounds.width.round()}x${bounds.height.round()}';
}

class PopupInfo {
  const PopupInfo({
    required this.visible,
    required this.focused,
    required this.bounds,
    required this.scale,
  });

  factory PopupInfo.fromMap(Map<Object?, Object?> map) => PopupInfo(
        visible: map['visible'] == true,
        focused: map['focused'] == true,
        bounds: ScreenRect.fromMap(map),
        scale: map['scale'] is num ? (map['scale']! as num).toDouble() : 1,
      );

  final bool visible;
  final bool focused;
  final ScreenRect bounds;
  final double scale;
}

class TrayItem {
  const TrayItem({required this.id, required this.label, this.enabled = true})
      : separator = false;

  const TrayItem.separator()
      : id = '',
        label = '',
        enabled = false,
        separator = true;

  final String id;
  final String label;
  final bool enabled;
  final bool separator;

  Map<String, Object> toMap() =>
      {'id': id, 'label': label, 'enabled': enabled, 'separator': separator};
}

/// Native window management for the shell. The Windows runner implements it
/// in windows/runner/dive_shell.cpp; tests use a fake.
abstract interface class DesktopShell {
  /// Events from the runner: `popupMessage`, `popupFocus`, `popupMoved`,
  /// `mainClose`, `mainVisibility`, `mainFocus`, `mainMaximized`,
  /// `secondInstance`, `hotkey`, `tray` and `displayChanged`.
  Stream<Map<Object?, Object?>> get events;

  Future<bool> createPopup({
    required String id,
    required String entrypoint,
    required ScreenRect bounds,
    bool focusable = true,
    bool clickThrough = false,
  });
  Future<void> setPopupBounds(String id, ScreenRect bounds);
  Future<void> showPopup(String id, {bool activate = false});
  Future<void> hidePopup(String id);
  Future<void> destroyPopup(String id);
  Future<void> setPopupClickThrough(String id, bool enabled);

  /// Logical, window-relative rectangles that stay clickable while the popup
  /// is click-through. Null makes the whole popup follow the click-through
  /// flag.
  Future<void> setPopupHitRegions(String id, List<ScreenRect>? rects);
  Future<void> sendToPopup(String id, String message);
  Future<PopupInfo?> popupInfo(String id);

  Future<void> showMain({bool activate = true});
  Future<void> hideMain();
  Future<void> flashMain(bool enabled);
  Future<({bool visible, bool focused, bool minimized, bool maximized})> mainInfo();
  Future<void> setCloseToTray(bool enabled);

  // The main window is frameless; the Dart title bar drives these.
  Future<void> minimizeMain();
  Future<void> toggleMaximizeMain();

  /// Like the title bar's close button: hides to the tray when close-to-tray
  /// is on.
  Future<void> closeMain();

  /// Starts moving the main window with the pressed mouse button.
  Future<void> startDragMain();

  /// Resizes the main window to [width]x[height] logical pixels, centered on
  /// its monitor.
  Future<void> layoutMain({
    required double width,
    required double height,
    bool resizable = true,
    int? minWidth,
    int? minHeight,
  });

  /// Opens an https URL in the default browser.
  Future<bool> openUrl(String url);

  /// Shows a modal Save As dialog over the main window and returns the chosen
  /// path, or null when it is canceled. [extensions] are without dots.
  Future<String?> saveFileDialog({
    required String title,
    required String defaultPath,
    required String filterName,
    required List<String> extensions,
  });

  /// The native folder picker; null when cancelled.
  Future<String?> chooseFolderDialog({required String title});

  Future<List<DisplayInfo>> displays();
  Future<void> setContentProtection(bool enabled);
  Future<bool> setTray({required String tooltip, required List<TrayItem> items});
  Future<void> showBalloon(String title, String content);
  Future<bool> registerHotkey(int id, {required int modifiers, required int key});

  /// Closes the main window, which ends the process with [exitCode].
  Future<void> quit({int exitCode = 0});
}

class MethodChannelShell implements DesktopShell {
  MethodChannelShell([MethodChannel? channel])
      : _channel = channel ?? const MethodChannel('dive/shell') {
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'event' && call.arguments is Map) {
        _events.add(call.arguments as Map<Object?, Object?>);
      }
      return null;
    });
  }

  final MethodChannel _channel;
  final _events = StreamController<Map<Object?, Object?>>.broadcast();

  @override
  Stream<Map<Object?, Object?>> get events => _events.stream;

  Future<T?> _call<T>(String method, [Map<String, Object?>? args]) async {
    try {
      return await _channel.invokeMethod<T>(method, args);
    } on MissingPluginException {
      return null;
    } on PlatformException {
      return null;
    }
  }

  @override
  Future<bool> createPopup({
    required String id,
    required String entrypoint,
    required ScreenRect bounds,
    bool focusable = true,
    bool clickThrough = false,
  }) async =>
      await _call<bool>('popup.create', {
        'id': id,
        'entrypoint': entrypoint,
        ...bounds.toMap(),
        'focusable': focusable,
        'clickThrough': clickThrough,
      }) ??
      false;

  @override
  Future<void> setPopupBounds(String id, ScreenRect bounds) =>
      _call<bool>('popup.setBounds', {'id': id, ...bounds.toMap()});

  @override
  Future<void> showPopup(String id, {bool activate = false}) =>
      _call<bool>('popup.show', {'id': id, 'activate': activate});

  @override
  Future<void> hidePopup(String id) => _call<bool>('popup.hide', {'id': id});

  @override
  Future<void> destroyPopup(String id) => _call<bool>('popup.destroy', {'id': id});

  @override
  Future<void> setPopupClickThrough(String id, bool enabled) =>
      _call<bool>('popup.setClickThrough', {'id': id, 'enabled': enabled});

  @override
  Future<void> setPopupHitRegions(String id, List<ScreenRect>? rects) =>
      _call<bool>('popup.setHitRegions', {
        'id': id,
        'rects': rects?.map((rect) => rect.toMap()).toList(),
      });

  @override
  Future<void> sendToPopup(String id, String message) =>
      _call<bool>('popup.send', {'id': id, 'message': message});

  @override
  Future<PopupInfo?> popupInfo(String id) async {
    final result = await _call<Object?>('popup.info', {'id': id});
    return result is Map ? PopupInfo.fromMap(result) : null;
  }

  @override
  Future<void> showMain({bool activate = true}) => _call<bool>('main.show', {'activate': activate});

  @override
  Future<void> hideMain() => _call<bool>('main.hide');

  @override
  Future<void> flashMain(bool enabled) => _call<bool>('main.flash', {'enabled': enabled});

  @override
  Future<({bool visible, bool focused, bool minimized, bool maximized})> mainInfo() async {
    final result = await _call<Object?>('main.info');
    final map = result is Map ? result : const {};
    return (
      visible: map['visible'] == true,
      focused: map['focused'] == true,
      minimized: map['minimized'] == true,
      maximized: map['maximized'] == true,
    );
  }

  @override
  Future<void> minimizeMain() => _call<bool>('main.minimize');

  @override
  Future<void> toggleMaximizeMain() => _call<bool>('main.toggleMaximize');

  @override
  Future<void> closeMain() => _call<bool>('main.close');

  @override
  Future<void> startDragMain() => _call<bool>('main.startDrag');

  @override
  Future<void> layoutMain({
    required double width,
    required double height,
    bool resizable = true,
    int? minWidth,
    int? minHeight,
  }) =>
      _call<bool>('main.layout', {
        'width': width,
        'height': height,
        'resizable': resizable,
        'minWidth': ?minWidth,
        'minHeight': ?minHeight,
      });

  @override
  Future<bool> openUrl(String url) async => await _call<bool>('shell.openUrl', {'url': url}) ?? false;

  @override
  Future<String?> saveFileDialog({
    required String title,
    required String defaultPath,
    required String filterName,
    required List<String> extensions,
  }) =>
      _call<String>('dialog.saveFile', {
        'title': title,
        'defaultPath': defaultPath,
        'filterName': filterName,
        'extensions': extensions,
      });

  @override
  Future<String?> chooseFolderDialog({required String title}) =>
      _call<String>('dialog.chooseFolder', {'title': title});

  @override
  Future<void> setCloseToTray(bool enabled) =>
      _call<bool>('main.setCloseToTray', {'enabled': enabled});

  @override
  Future<List<DisplayInfo>> displays() async {
    final result = await _call<List<Object?>>('shell.displays');
    return [
      for (final item in result ?? const <Object?>[])
        if (item is Map) DisplayInfo.fromMap(item),
    ];
  }

  @override
  Future<void> setContentProtection(bool enabled) =>
      _call<bool>('shell.contentProtection', {'enabled': enabled});

  @override
  Future<bool> setTray({required String tooltip, required List<TrayItem> items}) async =>
      await _call<bool>('shell.tray', {
        'tooltip': tooltip,
        'items': items.map((item) => item.toMap()).toList(),
      }) ??
      false;

  @override
  Future<void> showBalloon(String title, String content) =>
      _call<bool>('shell.balloon', {'title': title, 'content': content});

  @override
  Future<bool> registerHotkey(int id, {required int modifiers, required int key}) async =>
      await _call<bool>('shell.hotkey', {'id': id, 'modifiers': modifiers, 'key': key}) ?? false;

  @override
  Future<void> quit({int exitCode = 0}) => _call<bool>('shell.quit', {'exitCode': exitCode});
}
