import 'dart:async';
import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:record/record.dart';

import 'barge_in.dart';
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

class _BufferedFrame {
  _BufferedFrame(this.bytes, this.timestampMs);

  final Uint8List bytes;
  final int timestampMs;
}

bool _isInterruptedTurnReason(String? reason) {
  final normalized = (reason ?? '').trim().toLowerCase();
  return normalized == 'cancelled' || normalized == 'canceled' || normalized == 'interrupted';
}

/// Which kind of session [LiveController] owns.
enum _SessionMode { idle, realtime, agent }

/// Owner of the voice session. In realtime mode it opens the session with
/// `live.start` and streams 16 kHz PCM16 microphone frames as `live.audio`; in
/// agent mode ([startAgent]) the microphone is push-to-talk: [startRecording]
/// opens it and [stopRecordingAndCommit] closes it and submits the utterance.
/// Both play `output_audio` and forward the session's events.
///
/// Port of desktop/src/renderer/live/liveController.ts. Electron runs it in the
/// Dive Bar's renderer; here the main engine owns it (the sidecar and the
/// microphone live there) and the Bar drives it over the popup protocol. The
/// `record` plugin replaces getUserMedia + the PCM AudioWorklet, and
/// [AudioOutput] replaces the Web Audio playback queue.
///
/// Voice barge-in (bargeIn.ts, realtime mode only): while a spoken reply plays,
/// and while the model thinks or acts, the microphone upload is gated, so that
/// neither speaker echo nor room noise reaches the provider (its voice detection
/// would cancel the running tool and start a phantom turn). Sustained speech,
/// louder than the expected echo or than the ambient noise, stops playback,
/// interrupts the turn and flushes the buffered speech. waveOut playback has no clock the Dart side can
/// read, so the controller keeps its own playback timeline in wall-clock time.
class LiveController {
  LiveController({
    required this._client,
    required this.onState,
    required this.onEvent,
    required this.onError,
    AudioOutput? audioOutput,
    AudioRecorder Function()? recorderFactory,
    DiveLocale Function()? locale,
    DateTime Function()? now,
  })  : _locale = locale ?? (() => DiveLocale.en),
        _now = now ?? DateTime.now,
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

  /// The clock for frame timestamps, the playback timeline and barge-in.
  final DateTime Function() _now;

  LiveState _state = LiveState.idle;
  String? _sessionId;
  AudioRecorder? _recorder;
  StreamSubscription<Uint8List>? _subscription;
  Uint8List _carry = Uint8List(0);
  bool _recording = false;
  bool _starting = false;

  /// Counts [stop] calls, so that [start] notices one while it connects.
  int _stops = 0;
  bool _acceptingFrames = false;
  bool _playing = false;
  bool _disposed = false;
  int _seq = 0;
  List<LiveEvent> _earlyEvents = [];

  // Voice barge-in.
  final _bargeIn = BargeInDetector();
  int _micGateUntil = 0;
  List<_BufferedFrame> _candidateFrames = [];
  List<_BufferedFrame> _bargeInQueue = [];
  bool _bargeInBusy = false;
  double _ambientRms = 0;
  bool _approvalPending = false;

  // Agent mode.
  _SessionMode _mode = _SessionMode.idle;
  bool _agentRecording = false;
  bool _openingRecording = false;
  String? _agentInputDeviceId;

  /// Counts the session's `error` events, so that a failed request does not
  /// repeat what its event already said.
  int _errorEvents = 0;

  /// Wall-clock end (ms) of the reply audio queued so far, and the RMS
  /// envelope of that audio on the same timeline (in seconds).
  double _playbackEndMs = 0;
  final List<PlaybackEnvelopeSample> _envelope = [];

  int get _nowMs => _now().millisecondsSinceEpoch;

  LiveState get state => _state;
  String? get sessionId => _sessionId;

  /// Whether the microphone is streaming into the session.
  bool get capturing => _acceptingFrames;

  /// Agent mode: an utterance is being recorded.
  bool get isRecording => _agentRecording;

  /// The open session is a turn-based agent session.
  bool get isAgentMode => _mode == _SessionMode.agent;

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
    if (!_canStart()) return;
    _starting = true;
    _mode = _SessionMode.realtime;
    _seq = 0;
    _earlyEvents = [];
    _resetVoiceBargeIn();
    _stopPlayback();
    _setState(LiveState.connecting);
    final stops = _stops;

    try {
      final started = await _client().liveStart(params);
      if (stops != _stops) {
        // Stopped while connecting: do not open the microphone after all.
        await _stopRemote(started.sessionId, _SessionMode.realtime);
        return;
      }
      _sessionId = started.sessionId;
      _setState(started.state);
      if (captureAudio) {
        await _setupCapture(inputDeviceId);
      }
    } on Object catch (error) {
      if (stops != _stops) return;
      final sessionId = _sessionId;
      _sessionId = null;
      _starting = false;
      _mode = _SessionMode.idle;
      await _cleanupLocalCapture();
      if (sessionId != null) {
        await _stopRemote(sessionId, _SessionMode.realtime);
      }
      _setState(LiveState.idle);
      onError(_t('live.error.sessionFailed', {'detail': _message(error)}));
      return;
    }

    await _finishStart();
  }

  /// Opens a turn-based agent session. The microphone stays closed until
  /// [startRecording]. Errors are reported like in [start].
  Future<void> startAgent(AgentStartParams params, {String? inputDeviceId}) async {
    if (_disposed || !_canStart()) return;
    _starting = true;
    _mode = _SessionMode.agent;
    _agentRecording = false;
    _agentInputDeviceId = inputDeviceId;
    _earlyEvents = [];
    _resetVoiceBargeIn();
    _stopPlayback();
    _setState(LiveState.connecting);
    final stops = _stops;
    try {
      final started = await _client().agentStart(params);
      if (stops != _stops) {
        await _stopRemote(started.sessionId, _SessionMode.agent);
        return;
      }
      _sessionId = started.sessionId;
      _setState(started.state);
    } on Object catch (error) {
      if (stops != _stops) return;
      _sessionId = null;
      _starting = false;
      _mode = _SessionMode.idle;
      _setState(LiveState.idle);
      onError(_t('live.error.sessionFailed', {'detail': _message(error)}));
      return;
    }
    await _finishStart();
  }

  bool _canStart() {
    if (!_starting && (_state == LiveState.idle || _state == LiveState.closed)) return true;
    onError(_t('live.error.alreadyActive'));
    return false;
  }

  Future<void> _finishStart() async {
    _starting = false;
    final buffered = _earlyEvents;
    _earlyEvents = [];
    buffered.forEach(handleEvent);
    if (_disposed || _state == LiveState.closed) {
      await stop();
    }
  }

  /// Agent mode: opens the microphone for one utterance and silences the reply
  /// that is playing.
  Future<void> startRecording() async {
    final sessionId = _sessionId;
    if (_disposed || !isAgentMode || sessionId == null || _agentRecording || _openingRecording) {
      return;
    }
    final stops = _stops;
    _openingRecording = true;
    _stopPlayback();
    try {
      await _setupCapture(_agentInputDeviceId);
    } on Object catch (error) {
      await _cleanupLocalCapture();
      onError(_message(error));
      return;
    } finally {
      _openingRecording = false;
    }
    if (_disposed || stops != _stops || !isAgentMode || _sessionId != sessionId) {
      return;
    }
    _seq = 0;
    _stopPlayback();
    _agentRecording = true;
    _setState(LiveState.listening, always: true);
  }

  /// Agent mode: closes the microphone and submits the utterance. Returns once
  /// it is on its way; the turn itself is followed through the events.
  Future<void> stopRecordingAndCommit() async {
    if (!isAgentMode || !_agentRecording) return;
    final sessionId = _sessionId;
    _agentRecording = false;
    _setState(LiveState.transcribing, always: true);
    await _cleanupLocalCapture();
    if (sessionId == null || _sessionId != sessionId || _disposed) return;
    unawaited(_agentTurn(sessionId, () => _client().agentAudioCommit(sessionId)));
  }

  /// Runs a request that answers only when the whole turn is over.
  Future<void> _agentTurn(String sessionId, Future<void> Function() request) async {
    final errorEvents = _errorEvents;
    try {
      await request();
    } on Object catch (error) {
      if (_disposed || _sessionId != sessionId) return;
      final cancelled = _rawMessage(error).contains('context canceled');
      if (!cancelled && errorEvents == _errorEvents) onError(_message(error));
      if (isAgentMode && _state == LiveState.transcribing) _setState(LiveState.ready);
    }
  }

  Future<void> stop() async {
    _stops++;
    final sessionId = _sessionId;
    final mode = _mode;
    _starting = false;
    _agentRecording = false;
    _earlyEvents = [];
    _stopPlayback();
    _resetVoiceBargeIn();
    await _cleanupLocalCapture();
    if (sessionId != null) {
      try {
        await _stopSession(sessionId, mode);
      } on Object catch (error) {
        onError(_message(error));
      }
    }
    if (_sessionId == sessionId) {
      _sessionId = null;
    }
    _mode = _SessionMode.idle;
    _setState(LiveState.idle);
  }

  Future<void> interrupt() async {
    _stopPlayback();
    _bargeIn.resetCandidate();
    final sessionId = _sessionId;
    if (sessionId == null) {
      return;
    }
    try {
      if (isAgentMode) {
        await _client().agentInterrupt(sessionId);
      } else {
        await _client().liveInterrupt(sessionId);
      }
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
    if (isAgentMode) {
      // Like a committed utterance: do not wait for the whole turn.
      _stopPlayback();
      unawaited(_agentTurn(sessionId, () => _client().agentText(sessionId, trimmed)));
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
    _mode = _SessionMode.idle;
    _agentRecording = false;
    _starting = false;
    _earlyEvents = [];
    _stopPlayback();
    _resetVoiceBargeIn();
    await _cleanupLocalCapture();
    _setState(LiveState.idle);
  }

  Future<void> dispose() async {
    if (_disposed) {
      return;
    }
    _disposed = true;
    final sessionId = _sessionId;
    final mode = _mode;
    _sessionId = null;
    _agentRecording = false;
    _stopPlayback();
    _resetVoiceBargeIn();
    await _cleanupLocalCapture();
    if (sessionId != null) {
      await _stopRemote(sessionId, mode);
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

    if (_agentRecording && (event.type == 'state' || event.type == 'output_audio')) {
      // The user is talking (a spoken answer to an approval, for example): the
      // turn still running must neither end the recording nor talk into it.
      return;
    }

    final pcm = event.pcm;
    if (event.type == 'output_audio' && pcm != null && pcm.isNotEmpty && !_bargeInBusy) {
      _playAudio(pcm, event.sampleRate ?? 24000);
    }
    if (event.type == 'approval_request') {
      _approvalPending = true;
    } else if (event.type == 'tool_result' || event.type == 'approval_resolved') {
      _approvalPending = false;
    } else if (event.type == 'turn_end' && _isInterruptedTurnReason(event.reason)) {
      // Provider-side barge-in or a superseded turn: drop the queued reply
      // audio so it cannot keep playing over the user's new turn.
      _stopPlayback();
    }
    final state = event.state;
    if (event.type == 'state' && state != null) {
      _setState(state);
    } else if (event.type == 'error') {
      _errorEvents++;
      final text = event.errorText;
      onError(localizeLiveEventError(event.code, text.isNotEmpty ? text : null, _locale()));
    } else if (event.type == 'closed') {
      _sessionId = null;
      _mode = _SessionMode.idle;
      _agentRecording = false;
      _stopPlayback();
      _resetVoiceBargeIn();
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
    final sessionId = _sessionId;
    final stops = _stops;
    bool gone() => _disposed || stops != _stops || _sessionId != sessionId;
    final recorder = _recorder ??= _recorderFactory();
    if (!await recorder.hasPermission()) {
      throw StateError('microphone permission denied');
    }
    if (sessionId == null || gone()) {
      return;
    }
    final stream = await _openMicrophone(recorder, inputDeviceId);
    _recording = true;
    if (gone()) {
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
    if (!_acceptingFrames || _sessionId != sessionId || bytes.isEmpty) {
      return;
    }
    final nowMs = _nowMs;
    if (isAgentMode) {
      if (_agentRecording) _uploadFrame(sessionId, bytes, nowMs);
      return;
    }
    if (_bargeInBusy) {
      // Hold frames captured while the interrupt is in flight; they are sent
      // after the cancel so they do not race the provider.
      _bargeInQueue.add(_BufferedFrame(Uint8List.fromList(bytes), nowMs));
      if (_bargeInQueue.length > 100) _bargeInQueue.removeAt(0);
      return;
    }
    final playbackGate = nowMs < _micGateUntil;
    if (playbackGate && _approvalPending) {
      _candidateFrames = [];
      _bargeIn.resetCandidate();
      return;
    }
    final busyState =
        _state == LiveState.speaking || _state == LiveState.acting || _state == LiveState.thinking;
    // Any frame uploaded while the model works can start a phantom user turn at
    // the provider and cancel the tool that is running.
    final gateActive = playbackGate || (busyState && !_approvalPending);
    final micRms = pcm16Rms(bytes);
    if (!gateActive) {
      _candidateFrames = [];
      _updateAmbientNoise(micRms);
      _bargeIn.process(BargeInFrame(nowMs: nowMs.toDouble(), micRms: 0, referenceRms: 0, active: false));
      _uploadFrame(sessionId, bytes, nowMs);
      return;
    }
    final referenceRms = playbackGate ? recentPlaybackRms(_envelope, nowMs / 1000) : 0.0;
    final decision = _bargeIn.process(BargeInFrame(
      nowMs: nowMs.toDouble(),
      micRms: micRms,
      referenceRms: referenceRms,
      active: true,
      ambientRms: _ambientRms,
      openMic: !playbackGate,
    ));
    // Half-duplex guard: keep reply echo and room noise out of the provider
    // stream, but watch the gated microphone for sustained speech that should
    // barge in.
    if (!decision.speech) {
      _candidateFrames = [];
      return;
    }
    _candidateFrames.add(_BufferedFrame(Uint8List.fromList(bytes), nowMs));
    if (_candidateFrames.length > 100) _candidateFrames.removeAt(0);
    if (decision.triggered) _triggerGateBargeIn(sessionId);
  }

  void _uploadFrame(String sessionId, Uint8List bytes, int timestampMs) {
    final pcm = base64Encode(bytes);
    try {
      if (isAgentMode) {
        _client().agentAudio(sessionId, _seq++, pcm, sampleRate: sampleRate, timestampMs: timestampMs);
      } else {
        _client().liveAudio(sessionId, _seq++, pcm, sampleRate: sampleRate, timestampMs: timestampMs);
      }
    } on Object catch (error) {
      _streamFailed(sessionId, error);
    }
  }

  void _triggerGateBargeIn(String sessionId) {
    if (_bargeInBusy || _disposed) return;
    _bargeInBusy = true;
    final buffered = _candidateFrames;
    _candidateFrames = [];
    _stopPlayback();
    unawaited(_finishGateBargeIn(sessionId, buffered));
  }

  Future<void> _finishGateBargeIn(String sessionId, List<_BufferedFrame> buffered) async {
    try {
      await interrupt();
    } finally {
      if (!_disposed && _sessionId == sessionId) {
        final queued = _bargeInQueue;
        _bargeInQueue = [];
        for (final frame in [...buffered, ...queued]) {
          if (_disposed || _sessionId != sessionId) break;
          _uploadFrame(sessionId, frame.bytes, frame.timestampMs);
        }
      } else {
        _bargeInQueue = [];
      }
      _bargeInBusy = false;
      _bargeIn.resetCandidate();
    }
  }

  /// Background mic noise while frames stream normally. It drops quickly so
  /// the tail of an utterance does not leave the floor high, and rises very
  /// slowly so short speech or keyboard bursts do not inflate it.
  void _updateAmbientNoise(double micRms) {
    if (!micRms.isFinite || micRms <= 0) return;
    if (_ambientRms <= 0) {
      _ambientRms = micRms;
      return;
    }
    final alpha = micRms < _ambientRms ? 0.25 : 0.002;
    _ambientRms += (micRms - _ambientRms) * alpha;
  }

  void _resetVoiceBargeIn() {
    _candidateFrames = [];
    _bargeInQueue = [];
    _bargeInBusy = false;
    _ambientRms = 0;
    _approvalPending = false;
    _bargeIn.reset();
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
    final pcm16 = even == bytes.length ? bytes : Uint8List.sublistView(bytes, 0, even);
    final playRate = rate > 0 ? rate : 24000;
    _playing = true;
    unawaited(_audio.play(pcm16, playRate));

    // The chunk plays after what is already queued.
    final nowMs = _nowMs.toDouble();
    final startMs = _playbackEndMs > nowMs ? _playbackEndMs : nowMs;
    final samples = pcm16Samples(pcm16);
    _playbackEndMs = startMs + samples.length / playRate * 1000;
    _envelope.addAll(buildPlaybackEnvelope(samples, playRate, startMs / 1000));
    final cutoff = nowMs / 1000 - 1;
    var drop = 0;
    while (drop < _envelope.length && _envelope[drop].endSec < cutoff) {
      drop++;
    }
    if (drop > 0) _envelope.removeRange(0, drop);
    final gateUntil = _playbackEndMs.ceil() + 250;
    if (gateUntil > _micGateUntil) _micGateUntil = gateUntil;
  }

  void _stopPlayback() {
    _micGateUntil = 0;
    _candidateFrames = [];
    _bargeIn.endPlayback();
    _playbackEndMs = 0;
    _envelope.clear();
    if (!_playing) {
      return;
    }
    _playing = false;
    unawaited(_audio.stop());
  }

  Future<void> _stopSession(String sessionId, _SessionMode mode) =>
      mode == _SessionMode.agent ? _client().agentStop(sessionId) : _client().liveStop(sessionId);

  Future<void> _stopRemote(String sessionId, _SessionMode mode) async {
    try {
      await _stopSession(sessionId, mode);
    } on Object {
      // The sidecar may be gone; nothing left to stop.
    }
  }

  /// [always] reports the state even when it is the current one, because
  /// [isRecording] changed with it.
  void _setState(LiveState state, {bool always = false}) {
    if (_state == state && !always) {
      return;
    }
    _state = state;
    if (state == LiveState.listening || state == LiveState.ready) {
      _approvalPending = false;
      _bargeIn.resetCandidate();
    } else if (state == LiveState.idle || state == LiveState.closed) {
      _resetVoiceBargeIn();
    }
    onState(state);
  }

  String _t(String key, [MessageParams? params]) => translate(_locale(), key, params);

  String _rawMessage(Object error) =>
      error is SidecarException ? error.message : (error is StateError ? error.message : cleanErrorMessage(error));

  String _message(Object error) => localizeSidecarMessage(_rawMessage(error), _locale());
}
