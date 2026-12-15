import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:record/record.dart';

import 'models.dart';
import 'sidecar_client.dart';

/// Push-to-talk capture: 16 kHz mono PCM16 in 20 ms frames, streamed to the
/// sidecar as `voice.pcm` notifications.
///
/// Port of desktop/src/renderer/voice/voiceController.ts. The `record` plugin
/// replaces getUserMedia + AudioWorklet and delivers PCM16 at 16 kHz directly.
class VoiceController {
  VoiceController({
    required this._client,
    required this.onState,
    required this.onTranscript,
    required this.onError,
    AudioRecorder Function()? recorderFactory,
  }) : _recorderFactory = recorderFactory ?? AudioRecorder.new;

  static const sampleRate = 16000;
  static const channels = 1;

  /// 20 ms of 16 kHz mono PCM16.
  static const frameBytes = sampleRate ~/ 50 * 2;

  /// The current sidecar; it changes when settings restart it.
  final SidecarClient Function() _client;
  final void Function(VoiceState state) onState;
  final void Function(String text, VoiceEvent event) onTranscript;
  final void Function(String message, [String? code]) onError;
  final AudioRecorder Function() _recorderFactory;

  AudioRecorder? _recorder;
  StreamSubscription<Uint8List>? _subscription;
  Uint8List _carry = Uint8List(0);
  VoiceState _state = VoiceState.idle;
  String? _sessionId;
  bool _starting = false;
  bool _pendingStop = false;
  bool _pendingCancel = false;
  bool _acceptingFrames = false;
  bool _recording = false;
  bool _disposed = false;
  int _seq = 0;

  VoiceState get state => _state;

  Future<void> start() async {
    if (_disposed) {
      return;
    }
    if (_starting || _state != VoiceState.idle) {
      onError('Voice capture is already active');
      return;
    }
    _starting = true;
    _pendingStop = false;
    _pendingCancel = false;
    _seq = 0;
    _setState(VoiceState.listening);

    try {
      await _setupCapture();
    } on Object catch (error) {
      await _cleanupLocalCapture();
      final sessionId = _sessionId;
      _sessionId = null;
      if (sessionId != null) {
        await _cancelRemote(sessionId);
      }
      _starting = false;
      final canceled = _pendingCancel;
      _pendingStop = false;
      _pendingCancel = false;
      _setState(VoiceState.idle);
      if (!canceled) {
        onError('Microphone unavailable: $error');
      }
      return;
    }

    _starting = false;
    if (_pendingCancel) {
      _pendingCancel = false;
      _pendingStop = false;
      await cancel();
      return;
    }
    if (_pendingStop) {
      _pendingStop = false;
      await stop();
    }
  }

  Future<void> stop() async {
    if (_starting) {
      _pendingStop = true;
      return;
    }
    final sessionId = _sessionId;
    if (_state != VoiceState.listening || sessionId == null) {
      return;
    }
    await _cleanupLocalCapture(flush: true);
    _setState(VoiceState.processing);
    try {
      await _client().voiceStop(sessionId);
    } on Object catch (error) {
      if (_sessionId == sessionId) {
        _sessionId = null;
      }
      _setState(VoiceState.idle);
      onError('$error');
    }
  }

  Future<void> cancel() async {
    if (_starting) {
      _pendingCancel = true;
      _pendingStop = false;
      return;
    }
    final sessionId = _sessionId;
    _sessionId = null;
    await _cleanupLocalCapture();
    if (sessionId != null) {
      await _cancelRemote(sessionId);
    }
    _setState(VoiceState.idle);
  }

  Future<void> dispose() async {
    if (_disposed) {
      return;
    }
    _disposed = true;
    final sessionId = _sessionId;
    _sessionId = null;
    _setState(VoiceState.idle);
    await _cleanupLocalCapture();
    if (sessionId != null) {
      await _cancelRemote(sessionId);
    }
    await _recorder?.dispose();
    _recorder = null;
  }

  void handleEvent(VoiceEvent event) {
    if (_disposed) {
      return;
    }
    final eventSession = event.sessionId;
    if (eventSession != null && eventSession.isNotEmpty && eventSession != _sessionId) {
      return;
    }

    switch (event.type) {
      case 'voice_transcript':
        final text = event.text;
        if (event.isFinal && text != null && text.isNotEmpty) {
          onTranscript(text, event);
        }
      case 'voice_error':
        onError(event.message ?? 'Voice capture failed', event.code);
        if (_recording) {
          unawaited(_cleanupLocalCapture());
        }
      case 'voice_state':
        if (event.state == VoiceState.processing) {
          _setState(VoiceState.processing);
        } else if (event.state == VoiceState.idle) {
          unawaited(_cleanupLocalCapture());
          _sessionId = null;
          _setState(VoiceState.idle);
        }
    }
  }

  Future<void> _setupCapture() async {
    final started = await _client().voiceStart(sampleRate, channels, 'pcm16');
    _sessionId = started.sessionId;
    if (_pendingCancel || _disposed) {
      return;
    }

    final recorder = _recorder ??= _recorderFactory();
    if (!await recorder.hasPermission()) {
      throw StateError('microphone permission denied');
    }
    if (_pendingCancel || _disposed) {
      return;
    }

    final stream = await recorder.startStream(const RecordConfig(
      encoder: AudioEncoder.pcm16bits,
      sampleRate: sampleRate,
      numChannels: channels,
      echoCancel: true,
      noiseSuppress: true,
      autoGain: true,
    ));
    _recording = true;

    final sessionId = _sessionId;
    if (_pendingCancel || _disposed || sessionId == null) {
      return;
    }
    _carry = Uint8List(0);
    _subscription = stream.listen(
      (chunk) => _onChunk(sessionId, chunk),
      onError: (Object error) {
        if (_acceptingFrames && _sessionId == sessionId) {
          onError('Voice stream failed: $error');
          unawaited(cancel());
        }
      },
    );
    _acceptingFrames = true;
  }

  void _onChunk(String sessionId, Uint8List chunk) {
    if (!_acceptingFrames || _sessionId != sessionId || chunk.isEmpty) {
      return;
    }
    final Uint8List data;
    if (_carry.isEmpty) {
      data = chunk;
    } else {
      data = Uint8List(_carry.length + chunk.length)
        ..setAll(0, _carry)
        ..setAll(_carry.length, chunk);
    }
    var offset = 0;
    while (data.length - offset >= frameBytes) {
      _sendFrame(sessionId, Uint8List.sublistView(data, offset, offset + frameBytes));
      offset += frameBytes;
    }
    _carry = Uint8List.fromList(Uint8List.sublistView(data, offset));
  }

  void _sendFrame(String sessionId, Uint8List bytes) {
    if (!_acceptingFrames || _sessionId != sessionId) {
      return;
    }
    try {
      _client().voicePcm(sessionId, _seq++, base64Encode(bytes));
    } on Object catch (error) {
      if (_acceptingFrames && _sessionId == sessionId) {
        onError('Voice stream failed: $error');
        unawaited(cancel());
      }
    }
  }

  Future<void> _cleanupLocalCapture({bool flush = false}) async {
    final sessionId = _sessionId;
    if (flush && sessionId != null) {
      final evenLength = _carry.length - _carry.length % 2;
      if (evenLength > 0) {
        _sendFrame(sessionId, Uint8List.sublistView(_carry, 0, evenLength));
      }
    }
    _acceptingFrames = false;
    _carry = Uint8List(0);
    final subscription = _subscription;
    _subscription = null;
    await subscription?.cancel();
    if (_recording) {
      _recording = false;
      try {
        await _recorder?.stop();
      } on Object {
        // The device may already be gone.
      }
    }
  }

  Future<void> _cancelRemote(String sessionId) async {
    try {
      await _client().voiceCancel(sessionId);
    } on Object {
      // The sidecar may be gone; nothing left to cancel.
    }
  }

  void _setState(VoiceState state) {
    if (_state == state) {
      return;
    }
    _state = state;
    onState(state);
  }
}
