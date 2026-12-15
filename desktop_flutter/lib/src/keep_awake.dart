import 'dart:ffi';
import 'dart:io';

typedef _SetThreadExecutionStateNative = Uint32 Function(Uint32 flags);
typedef _SetThreadExecutionStateDart = int Function(int flags);

/// Keeps the system from sleeping while the microphone is open.
///
/// Same effect as Electron's `powerSaveBlocker.start('prevent-app-suspension')`.
/// A no-op on platforms other than Windows.
class KeepAwake {
  static const _esContinuous = 0x80000000;
  static const _esSystemRequired = 0x00000001;

  _SetThreadExecutionStateDart? _setState;
  bool _loaded = false;
  bool _active = false;

  bool get isActive => _active;

  void set(bool active) {
    if (_active == active) {
      return;
    }
    _active = active;
    _function()?.call(active ? _esContinuous | _esSystemRequired : _esContinuous);
  }

  _SetThreadExecutionStateDart? _function() {
    if (!_loaded) {
      _loaded = true;
      if (Platform.isWindows) {
        try {
          _setState = DynamicLibrary.open('kernel32.dll').lookupFunction<
              _SetThreadExecutionStateNative,
              _SetThreadExecutionStateDart>('SetThreadExecutionState');
        } on Object {
          _setState = null;
        }
      }
    }
    return _setState;
  }
}
