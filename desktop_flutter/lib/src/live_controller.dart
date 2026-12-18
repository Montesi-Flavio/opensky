import 'dart:async';
import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:record/record.dart';

import 'i18n/errors.dart';
import 'i18n/i18n.dart';
import 'models.dart';
import 'sidecar_client.dart';

/// Plays the model's spoken replies (PCM16 mono).
abstract interface class AudioOutput {
  /// Queues [pcm16] after whatever is already playing.
  Future<void> play(Uint8List pcm16, int sampleRate);

  /// Drops everything queued and stops at once.
  Future<void> stop();
}

/// waveOut playback in the Windows runner (windows/runner/audio_output.cpp).
class MethodChannelAudioOutput implements AudioOutput {
  const MethodChannelAudioOutput([this._channel = const MethodChannel('dive/shell')]);

  final MethodChannel _channel;

  @override
  Future<void> play(Uint8List pcm16, int sampleRate) async {
    try {
      await _channel.invokeMethod<bool>('audio.play', {'data': pcm16, 'sampleRate': sampleRate});
    } on Object {
      // Playback is best effort; the transcript still updates.
    }
  }

  @override
  Future<void> stop() async {
    try {
      await _channel.invokeMethod<bool>('audio.stop');
    } on Object {
      // Nothing to stop.
    }
  }
}

/// Owner of one realtime session: opens it with `live.start`, streams 16 kHz
/// PCM16 microphone frames as `live.audio`, plays `output_audio` and forwards
/// the session's events.
///
/// Port of desktop/src/renderer/live/liveController.ts. Electron runs it in the
/// Dive Bar's renderer; here the main engine owns it (the sidecar and the
/// microphone live there) and the Bar drives it over the popup protocol. The
/// `record` plugin replaces getUserMedia + the PCM AudioWorklet, and
/// [AudioOutput] replaces the Web Audio playback queue.
class LiveController {
  LiveController({
    required this._client,
    required this.onState,
    required this.onEvent,
    required this.onError,
    AudioOutput? audioOutput,
    AudioRecorder Function()? recorderFactory,
    DiveLocale Function()? locale,
  })  : _locale = locale ?? (() => DiveLocale.en),
        _audio = audioOutput ?? const MethodChannelAudioOutput(),
        _recorderFactory = recorderFactory ?? AudioRecorder.new;

  static const sampleRate = 16000;
  static const channels = 1;

  /// 20 ms of 16 kHz mono PCM16, like pcm-worklet.js.
  static const frameBytes = sampleRate ~/ 50 * 2;

  /// The current sidecar; it changes when settings restart it.
  final SidecarClient Function() _client;
  final void Function(LiveState state) onState;
  final void Function(LiveEvent event) onEvent;
  final void Function(String message) onError;

  /// The UI locale for error messages.
  final DiveLocale Function() _locale;
  final AudioOutput _audio;
  final AudioRecorder Function() _recorderFactory;

  LiveState _state = LiveState.idle;
  String? _sessionId;
  AudioRecorder? _recorder;
  StreamSubscription<Uint8List>? _subscription;
  Uint8List _carry = Uint8List(0);
  bool _recording = false;
  bool _starting = false;
  bool _acceptingFrames = false;
  bool _playing = false;
  bool _disposed = false;
  int _seq = 0;
  List<LiveEvent> _earlyEvents = [];

  LiveState get state => _state;
  String? get sessionId => _sessionId;

  /// Whether the microphone is streaming into the session.
  bool get capturing => _acceptingFrames;

  /// Opens a session. With [captureAudio] false (typed turns) the microphone
  /// stays closed. Errors go to [onError]; the controller returns to idle.
  /// [inputDeviceId] picks the microphone (empty: the OS default); when that
  /// device is gone the session falls back to the default and says so.
  Future<void> start(
    LiveStartParams params, {
    bool captureAudio = true,
    String? inputDeviceId,
  }) async {
    if (_disposed) {
      return;
    }
    if (_starting || _state != LiveState.idle) {
      onError(_t('live.error.alreadyActive'));
      return;
    }
    _starting = true;
    _seq = 0;
    _earlyEvents = [];
    _stopPlayback();
    _setState(LiveState.connecting);

    try {
      final started = await _client().liveStart(params);
      _sessionId = started.sessionId;
      _setState(started.state);
      if (captureAudio) {
        await _setupCapture(inputDeviceId);
      }
    } on Object catch (error) {
      final sessionId = _sessionId;
      _sessionId = null;
      _starting = false;
      await _cleanupLocalCapture();
      if (sessionId != null) {
        await _stopRemote(sessionId);
      }
      _setState(LiveState.idle);
      onError(_t('live.error.sessionFailed', {'detail': _message(error)}));
      return;
    }

    _starting = false;
    final buffered = _earlyEvents;
    _earlyEvents = [];
    buffered.forEach(handleEvent);
    if (_disposed || _state == LiveState.closed) {
      await stop();
    }
  }

  Future<void> stop() async {
    final sessionId = _sessionId;
    _starting = false;
    _earlyEvents = [];
    _stopPlayback();
    await _cleanupLocalCapture();
    if (sessionId != null) {
      try {
        await _client().liveStop(sessionId);
      } on Object catch (error) {
        onError(_message(error));
      }
    }
    if (_sessionId == sessionId) {
      _sessionId = null;
    }
    _setState(LiveState.idle);
  }

  Future<void> interrupt() async {
    _stopPlayback();
    final sessionId = _sessionId;
    if (sessionId == null) {
      return;
    }
    try {
      await _client().liveInterrupt(sessionId);
    } on Object catch (error) {
      onError(_message(error));
    }
  }

  Future<void> sendText(String text) async {
    final sessionId = _sessionId;
    final trimmed = text.trim();
    if (sessionId == null || trimmed.isEmpty) {
      return;
    }
    try {
      await _client().liveText(sessionId, trimmed);
    } on Object catch (error) {
      onError(_message(error));
    }
  }

  /// The runtime went away: drop the session without talking to it.
  Future<void> abandon() async {
    _sessionId = null;
    _starting = false;
    _earlyEvents = [];
    _stopPlayback();
    await _cleanupLocalCapture();
    _setState(LiveState.idle);
  }

  Future<void> dispose() async {
    if (_disposed) {
      return;
    }
    _disposed = true;
    final sessionId = _sessionId;
    _sessionId = null;
    _stopPlayback();
    await _cleanupLocalCapture();
    if (sessionId != null) {
      await _stopRemote(sessionId);
    }
    await _recorder?.dispose();
    _recorder = null;
    _setState(LiveState.closed);
  }

  void handleEvent(LiveEvent event) {
    if (_disposed) {
      return;
    }
    final eventSession = event.sessionId;
    if (_starting && _sessionId == null && eventSession != null) {
      _earlyEvents.add(event);
      return;
    }
    if (eventSession != null && _sessionId != null && eventSession != _sessionId) {
      return;
    }
    if (eventSession != null && _sessionId == null) {
      return;
    }

    final pcm = event.pcm;
    if (event.type == 'output_audio' && pcm != null && pcm.isNotEmpty) {
      _playAudio(pcm, event.sampleRate ?? 24000);
    }
    final state = event.state;
    if (event.type == 'state' && state != null) {
      _setState(state);
    } else if (event.type == 'error') {
      final text = event.errorText;
      onError(localizeLiveEventError(event.code, text.isNotEmpty ? text : null, _locale()));
    } else if (event.type == 'closed') {
      _sessionId = null;
      _stopPlayback();
      unawaited(_cleanupLocalCapture());
      _setState(LiveState.idle);
    }
    onEvent(event);
  }

  static const _captureConfig = RecordConfig(
    encoder: AudioEncoder.pcm16bits,
    sampleRate: sampleRate,
    numChannels: channels,
    echoCancel: true,
    noiseSuppress: true,
    autoGain: true,
  );

  /// Like `openMicrophone` in liveController.ts: the selected device, or the
  /// system default with a notice when it is no longer available.
  Future<Stream<Uint8List>> _openMicrophone(AudioRecorder recorder, String? inputDeviceId) async {
    final selected = inputDeviceId?.trim() ?? '';
    if (selected.isEmpty) return recorder.startStream(_captureConfig);
    InputDevice? device;
    try {
      for (final candidate in await recorder.listInputDevices()) {
        if (candidate.id == selected) device = candidate;
      }
    } on Object {
      device = null;
    }
    if (device != null) {
      try {
        return await recorder.startStream(_captureConfig.copyWith(device: (value: device)));
      } on Object {
        // Fall through to the default device.
      }
    }
    onError(_t('live.error.inputDeviceFallback'));
    return recorder.startStream(_captureConfig);
  }

  Future<void> _setupCapture(String? inputDeviceId) async {
    final recorder = _recorder ??= _recorderFactory();
    if (!await recorder.hasPermission()) {
      throw StateError('microphone permission denied');
    }
    if (_disposed || _sessionId == null) {
      return;
    }
    final stream = await _openMicrophone(recorder, inputDeviceId);
    _recording = true;
    final sessionId = _sessionId;
    if (_disposed || sessionId == null) {
      await _cleanupLocalCapture();
      return;
    }
    _carry = Uint8List(0);
    _subscription = stream.listen(
      (chunk) => _onChunk(sessionId, chunk),
      onError: (Object error) => _streamFailed(sessionId, error),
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
      _client().liveAudio(
        sessionId,
        _seq++,
        base64Encode(bytes),
        sampleRate: sampleRate,
        timestampMs: DateTime.now().millisecondsSinceEpoch,
      );
    } on Object catch (error) {
      _streamFailed(sessionId, error);
    }
  }

  void _streamFailed(String sessionId, Object error) {
    if (_acceptingFrames && _sessionId == sessionId) {
      onError(_t('live.error.audioStreamFailed', {'detail': _message(error)}));
      unawaited(stop());
    }
  }

  Future<void> _cleanupLocalCapture() async {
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

  void _playAudio(String pcmBase64, int rate) {
    final Uint8List bytes;
    try {
      bytes = base64Decode(pcmBase64);
    } on FormatException {
      return;
    }
    final even = bytes.length - bytes.length % 2;
    if (even <= 0) {
      return;
    }
    _playing = true;
    unawaited(_audio.play(
      even == bytes.length ? bytes : Uint8List.sublistView(bytes, 0, even),
      rate > 0 ? rate : 24000,
    ));
  }

  void _stopPlayback() {
    if (!_playing) {
      return;
    }
    _playing = false;
    unawaited(_audio.stop());
  }

  Future<void> _stopRemote(String sessionId) async {
    try {
      await _client().liveStop(sessionId);
    } on Object {
      // The sidecar may be gone; nothing left to stop.
    }
  }

  void _setState(LiveState state) {
    if (_state == state) {
      return;
    }
    _state = state;
    onState(state);
  }

  String _t(String key, [MessageParams? params]) => translate(_locale(), key, params);

  String _message(Object error) => localizeSidecarMessage(
        error is SidecarException ? error.message : (error is StateError ? error.message : cleanErrorMessage(error)),
        _locale(),
      );
}
