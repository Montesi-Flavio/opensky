import 'dart:async';

import 'package:flutter/services.dart';

import 'protocol.dart';

/// The popup side of the link to the main engine (`dive/window`).
class PopupChannel {
  PopupChannel([MethodChannel? channel]) : _channel = channel ?? const MethodChannel('dive/window') {
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'message' && call.arguments is String) {
        final message = decodeMessage(call.arguments as String);
        if (message == null) return null;
        if (message['type'] == 'reply') {
          final completer = _pending.remove(message['reqId']);
          if (completer != null) {
            if (message['ok'] == true) {
              completer.complete(message['data']);
            } else {
              completer.completeError(PopupRequestException(
                message['error'] as String? ?? 'request failed',
              ));
            }
          }
          return null;
        }
        _messages.add(message);
      }
      return null;
    });
  }

  final MethodChannel _channel;
  final _messages = StreamController<Map<String, dynamic>>.broadcast();
  final _pending = <int, Completer<Object?>>{};
  int _nextRequest = 1;

  Stream<Map<String, dynamic>> get messages => _messages.stream;

  /// Fire-and-forget message to the main engine.
  void send(String type, [Map<String, Object?> fields = const {}]) {
    unawaited(_channel.invokeMethod<void>('send', encodeMessage(type, fields)).catchError((_) {}));
  }

  /// A message the main engine answers; throws [PopupRequestException] on
  /// failure.
  Future<Object?> request(String type, [Map<String, Object?> fields = const {}]) {
    final id = _nextRequest++;
    final completer = Completer<Object?>();
    _pending[id] = completer;
    send(type, {...fields, 'reqId': id});
    return completer.future;
  }

  /// Starts moving the popup window with the mouse.
  void startDrag() {
    unawaited(_channel.invokeMethod<void>('startDrag').catchError((_) {}));
  }
}

class PopupRequestException implements Exception {
  PopupRequestException(this.message);

  final String message;

  @override
  String toString() => message;
}
