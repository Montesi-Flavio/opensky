import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/barge_in.dart';
import 'package:icode_dive_desktop/src/live_controller.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/sidecar_client.dart';
import 'package:record/record.dart';

// Port of desktop/tests/bargeIn.test.ts, plus one LiveController scenario.

({double startMs, List<BargeInDecision> decisions}) frames(
  BargeInDetector detector,
  double startMs,
  int count,
  double micRms,
  double referenceRms, {
  bool active = true,
}) {
  var now = startMs;
  final decisions = <BargeInDecision>[];
  for (var i = 0; i < count; i++) {
    now += 20;
    decisions.add(detector.process(
      BargeInFrame(nowMs: now, micRms: micRms, referenceRms: referenceRms, active: active),
    ));
  }
  return (startMs: now, decisions: decisions);
}

({BargeInDetector detector, double startMs}) calibratedDetector([
  double referenceRms = 0.2,
  double micRms = 0.04,
]) {
  final detector = BargeInDetector();
  final result = frames(detector, 0, 22, micRms, referenceRms);
  expect(result.decisions.any((d) => d.triggered), isFalse, reason: 'calibration must not trigger');
  return (detector: detector, startMs: result.startMs);
}

bool anyTriggered(List<BargeInDecision> decisions) => decisions.any((d) => d.triggered);

/// A 20 ms PCM16 frame at 16 kHz with a constant level (its RMS).
Uint8List pcmFrame(double level, {int samples = 320}) {
  final data = ByteData(samples * 2);
  final value = (level * 32767).round().clamp(-32768, 32767);
  for (var i = 0; i < samples; i++) {
    data.setInt16(i * 2, value, Endian.little);
  }
  return data.buffer.asUint8List();
}

void main() {
  test('pcm16Rms decodes little-endian PCM16 levels', () {
    expect(pcm16Rms(Uint8List(0)), 0);
    expect(pcm16Rms(Uint8List(640)), 0);
    final fullScale = Uint8List(640);
    for (var i = 0; i < fullScale.length; i += 2) {
      fullScale[i] = 0x00;
      fullScale[i + 1] = 0x80; // -32768
    }
    expect(pcm16Rms(fullScale), closeTo(1, 1e-6));
    final half = Uint8List(640);
    for (var i = 0; i < half.length; i += 2) {
      half[i] = 0x00;
      half[i + 1] = 0x40; // 16384 = 0.5
    }
    expect(pcm16Rms(half), closeTo(0.5, 1e-6));
  });

  test('playback envelope reports recent reference RMS and ignores old audio', () {
    final samples = List<double>.filled(960, 0); // 40 ms at 24 kHz
    for (var i = 0; i < 480; i++) {
      samples[i] = 0.05;
    }
    for (var i = 480; i < 960; i++) {
      samples[i] = 0.2;
    }
    final envelope = buildPlaybackEnvelope(samples, 24000, 10);
    expect(envelope, hasLength(2));
    expect(envelope[0].rms, closeTo(0.05, 1e-6));
    expect(envelope[1].rms, closeTo(0.2, 1e-6));
    expect(recentPlaybackRms(envelope, 10.025), closeTo(0.2, 1e-6));
    expect(recentPlaybackRms(envelope, 10.3), closeTo(0.2, 1e-6)); // within lookback
    expect(recentPlaybackRms(envelope, 10.6), 0);
  });

  test('barge-in ignores speaker echo and triggers on louder user speech', () {
    final calibrated = calibratedDetector();
    var state = frames(calibrated.detector, calibrated.startMs, 40, 0.04, 0.2);
    expect(anyTriggered(state.decisions), isFalse);
    expect(state.decisions.any((d) => d.speech), isFalse);

    state = frames(calibrated.detector, state.startMs, 12, 0.15, 0.2);
    final triggerIndex = state.decisions.indexWhere((d) => d.triggered);
    expect(triggerIndex, greaterThanOrEqualTo(10), reason: 'expected a sustained speech trigger');
    expect(state.decisions.sublist(0, triggerIndex).every((d) => d.speech), isTrue);
  });

  test('barge-in works with headphones (near-zero echo) and during TTS silence', () {
    final calibrated = calibratedDetector(0.2, 0.001);
    var state = frames(calibrated.detector, calibrated.startMs, 10, 0.005, 0.2);
    expect(anyTriggered(state.decisions), isFalse);
    state = frames(calibrated.detector, state.startMs, 12, 0.06, 0.2);
    expect(anyTriggered(state.decisions), isTrue);

    final silentRef = calibratedDetector();
    final result = frames(silentRef.detector, silentRef.startMs, 12, 0.05, 0);
    expect(anyTriggered(result.decisions), isTrue);
  });

  test('barge-in echo estimate tracks TTS loudness changes without false triggers', () {
    final calibrated = calibratedDetector(0.2, 0.04);
    final louder = frames(calibrated.detector, calibrated.startMs, 40, 0.1, 0.5);
    expect(anyTriggered(louder.decisions), isFalse);
    expect(louder.decisions.any((d) => d.speech), isFalse);
  });

  test('barge-in tolerates short gaps and resets after a long gap or inactive frame', () {
    final first = calibratedDetector();
    var state = frames(first.detector, first.startMs, 6, 0.2, 0);
    final gap = frames(first.detector, state.startMs, 1, 0.001, 0);
    expect(gap.decisions[0].speech, isTrue);
    state = frames(first.detector, gap.startMs, 5, 0.2, 0);
    expect(anyTriggered(state.decisions), isTrue);

    final second = calibratedDetector();
    state = frames(second.detector, second.startMs, 6, 0.2, 0);
    final longGap = frames(second.detector, state.startMs, 4, 0.001, 0);
    expect(longGap.decisions[3].speech, isFalse);
    state = frames(second.detector, longGap.startMs, 6, 0.2, 0);
    expect(anyTriggered(state.decisions), isFalse);

    final third = calibratedDetector();
    state = frames(third.detector, third.startMs, 10, 0.2, 0);
    final inactive = frames(third.detector, state.startMs, 1, 0.2, 0, active: false);
    expect(inactive.decisions[0].speech, isFalse);
    state = frames(third.detector, inactive.startMs, 6, 0.2, 0);
    expect(anyTriggered(state.decisions), isFalse);
  });

  test('barge-in ignores delayed simulated speaker echo and triggers on speech over echo', () {
    const pattern = [
      0.04, 0.18, 0.12, 0.2, 0.03, 0.16, 0.22, 0.05, 0.15, 0.19, //
      0.02, 0.17, 0.14, 0.21, 0.04, 0.13, 0.2, 0.06, 0.18, 0.12,
    ];
    final detector = BargeInDetector();
    final reference = <double>[];
    double echoAt(int index) => index >= 0 ? pattern[index % pattern.length] * 0.3 : 0;
    double recent() => reference.sublist(math.max(0, reference.length - 20)).reduce(math.max);
    for (var i = 0; i < 240; i++) {
      reference.add(pattern[i % pattern.length]);
      final mic = echoAt(i - 6) + 0.004 + (i % 5) * 0.0004;
      final decision = detector.process(
        BargeInFrame(nowMs: (i + 1) * 20, micRms: mic, referenceRms: recent(), active: true),
      );
      expect(decision.triggered, isFalse, reason: 'false trigger at frame $i');
    }
    var triggered = false;
    for (var i = 240; i < 260; i++) {
      reference.add(pattern[i % pattern.length]);
      final mic = echoAt(i - 6) + 0.04 + 0.14; // user speech over echo
      final decision = detector.process(
        BargeInFrame(nowMs: (i + 1) * 20, micRms: mic, referenceRms: recent(), active: true),
      );
      if (decision.triggered) {
        triggered = true;
        break;
      }
    }
    expect(triggered, isTrue, reason: 'speech over echo should barge in');
  });

  test('open-mic barge-in ignores ambient noise and requires sustained louder speech', () {
    final detector = BargeInDetector();
    var nowMs = 0.0;
    const ambient = 0.03;
    for (var i = 0; i < 30; i++) {
      nowMs += 20;
      final decision = detector.process(BargeInFrame(
        nowMs: nowMs,
        micRms: 0.03,
        referenceRms: 0,
        active: true,
        ambientRms: ambient,
        openMic: true,
      ));
      expect(decision.triggered, isFalse, reason: 'ambient noise triggered at frame $i');
    }
    var triggeredAt = -1;
    for (var i = 1; i <= 20; i++) {
      nowMs += 20;
      final decision = detector.process(BargeInFrame(
        nowMs: nowMs,
        micRms: 0.12,
        referenceRms: 0,
        active: true,
        ambientRms: ambient,
        openMic: true,
      ));
      if (decision.triggered) {
        triggeredAt = i;
        break;
      }
    }
    expect(triggeredAt, greaterThanOrEqualTo(16));
  });

  test('open-mic barge-in uses a higher floor when ambient noise is unknown', () {
    final detector = BargeInDetector();
    var nowMs = 0.0;
    for (var i = 0; i < 20; i++) {
      nowMs += 20;
      final decision = detector.process(
        BargeInFrame(nowMs: nowMs, micRms: 0.03, referenceRms: 0, active: true, openMic: true),
      );
      expect(decision.triggered, isFalse, reason: 'quiet noise triggered without ambient baseline at $i');
    }
    var triggered = false;
    for (var i = 0; i < 20; i++) {
      nowMs += 20;
      final decision = detector.process(
        BargeInFrame(nowMs: nowMs, micRms: 0.08, referenceRms: 0, active: true, openMic: true),
      );
      if (decision.triggered) {
        triggered = true;
        break;
      }
    }
    expect(triggered, isTrue, reason: 'clear speech should still barge in during acting/thinking');
  });

  test('LiveController gates reply echo and barges in on sustained speech', () async {
    var now = DateTime.utc(2026, 12, 21, 12);
    final client = _FakeClient();
    final recorder = _FakeRecorder();
    final audio = _FakeAudio();
    final controller = LiveController(
      client: () => client,
      onState: (_) {},
      onEvent: (_) {},
      onError: (message) => fail('unexpected error: $message'),
      audioOutput: audio,
      recorderFactory: () => recorder,
      now: () => now,
    );
    await controller.start(const LiveStartParams(provider: 'mock'));
    expect(controller.capturing, isTrue);

    // 2 s of loud reply audio (24 kHz PCM16) starts playing.
    final reply = pcmFrame(0.2, samples: 48000);
    controller.handleEvent(LiveEvent({
      'type': 'output_audio',
      'sessionId': 's1',
      'pcm': base64Encode(reply),
      'sampleRate': 24000,
    }));
    expect(audio.played, 1);

    void mic(double level, int count) {
      for (var i = 0; i < count; i++) {
        now = now.add(const Duration(milliseconds: 20));
        recorder.chunks.add(pcmFrame(level));
      }
    }

    // Speaker echo during the reply is gated, not uploaded, and does not
    // interrupt.
    mic(0.04, 40);
    expect(client.audioFrames, 0);
    expect(client.interrupts, 0);

    // Sustained louder speech barges in: playback stops, the turn is
    // interrupted and the buffered speech is flushed to the sidecar.
    mic(0.2, 14);
    await pumpEventQueue();
    expect(client.interrupts, 1);
    expect(audio.stops, greaterThanOrEqualTo(1));
    expect(client.audioFrames, greaterThanOrEqualTo(11));

    // With playback stopped the mic streams normally again.
    final before = client.audioFrames;
    mic(0.01, 3);
    expect(client.audioFrames, before + 3);

    await controller.dispose();
  });

  test('LiveController uploads nothing while the model works, but lets speech interrupt', () async {
    var now = DateTime.utc(2026, 12, 21, 12);
    final client = _FakeClient();
    final recorder = _FakeRecorder();
    final controller = LiveController(
      client: () => client,
      onState: (_) {},
      onEvent: (_) {},
      onError: (message) => fail('unexpected error: $message'),
      audioOutput: _FakeAudio(),
      recorderFactory: () => recorder,
      now: () => now,
    );
    void mic(double level, int count) {
      for (var i = 0; i < count; i++) {
        now = now.add(const Duration(milliseconds: 20));
        recorder.chunks.add(pcmFrame(level));
      }
    }

    void event(Map<String, Object?> fields) => controller.handleEvent(LiveEvent({'sessionId': 's1', ...fields}));

    await controller.start(const LiveStartParams(provider: 'mock'));
    mic(0.01, 20);
    expect(client.audioFrames, 20);
    for (final state in ['thinking', 'acting']) {
      event({'type': 'state', 'state': state});
      mic(0.012, 30);
      expect(client.audioFrames, 20, reason: 'room noise while $state');
    }

    // An approval waits for a spoken answer: the microphone is open again.
    event({'type': 'approval_request', 'requestId': 'r1', 'callId': 'c1'});
    mic(0.01, 5);
    expect(client.audioFrames, 25);
    event({'type': 'approval_resolved', 'requestId': 'r1', 'allowed': true});
    mic(0.012, 5);
    expect(client.audioFrames, 25);
    expect(client.interrupts, 0);

    mic(0.2, 30);
    await pumpEventQueue();
    expect(client.interrupts, 1);
    expect(client.audioFrames, greaterThan(40), reason: 'the speech is sent after the interrupt');
    await controller.dispose();
  });

  group('agent mode', () {
    late _FakeClient client;
    late _FakeRecorder recorder;
    late _FakeAudio audio;
    late List<LiveState> states;
    late List<String> errors;
    late LiveController controller;

    setUp(() async {
      client = _FakeClient();
      recorder = _FakeRecorder();
      audio = _FakeAudio();
      states = [];
      errors = [];
      controller = LiveController(
        client: () => client,
        onState: states.add,
        onEvent: (_) {},
        onError: errors.add,
        audioOutput: audio,
        recorderFactory: () => recorder,
      );
      await controller.startAgent(const AgentStartParams());
    });
    tearDown(() => controller.dispose());

    void event(Map<String, Object?> fields) => controller.handleEvent(LiveEvent({'sessionId': 'a1', ...fields}));

    test('the microphone is open only while recording', () async {
      expect(controller.isAgentMode, isTrue);
      expect(controller.capturing, isFalse);
      expect(states, [LiveState.connecting, LiveState.ready]);

      await controller.startRecording();
      expect(controller.isRecording, isTrue);
      expect(controller.state, LiveState.listening);
      recorder.chunks
        ..add(pcmFrame(0.1))
        ..add(pcmFrame(0.1));
      expect(client.agentFrames, [0, 1]);
      expect(client.audioFrames, 0);

      await controller.stopRecordingAndCommit();
      expect(controller.capturing, isFalse);
      expect(controller.state, LiveState.transcribing);
      expect(client.commits, 1);
      expect(recorder.stops, 1);
      event({'type': 'state', 'state': 'thinking'});
      expect(controller.state, LiveState.thinking);
      await controller.interrupt();
      expect(client.agentInterrupts, 1);
      await controller.stop();
      expect(client.stopped, ['agent:a1']);
      expect(controller.isAgentMode, isFalse);
      expect(errors, isEmpty);
    });

    test('the running turn neither ends the recording nor talks into it', () async {
      event({'type': 'output_audio', 'pcm': base64Encode(pcmFrame(0.2)), 'sampleRate': 24000});
      expect(audio.played, 1);
      await controller.startRecording();
      expect(audio.stops, greaterThanOrEqualTo(1));
      event({'type': 'state', 'state': 'ready'});
      event({'type': 'output_audio', 'pcm': base64Encode(pcmFrame(0.2)), 'sampleRate': 24000});
      expect(controller.isRecording, isTrue);
      expect(controller.state, LiveState.listening);
      expect(audio.played, 1);
    });

    test('a failed turn is reported once and an interrupted one not at all', () async {
      Future<void> commit(Object error, {bool withEvent = false}) async {
        client.commitError = error;
        await controller.startRecording();
        await controller.stopRecordingAndCommit();
        if (withEvent) event({'type': 'error', 'message': 'transcription failed'});
        client.releaseCommit();
        await pumpEventQueue();
      }

      await commit(SidecarException('no audio captured'));
      expect(errors, hasLength(1));
      expect(controller.state, LiveState.ready);
      await commit(SidecarException('transcription failed'), withEvent: true);
      expect(errors, hasLength(2));
      await commit(SidecarException('context canceled'));
      expect(errors, hasLength(2));
    });

    test('stopping while the microphone opens leaves it closed', () async {
      recorder.opening = Completer<void>();
      final recording = controller.startRecording();
      await pumpEventQueue();
      final stopping = controller.stop();
      recorder.opening!.complete();
      await recording;
      await stopping;
      expect(controller.capturing, isFalse);
      expect(controller.isRecording, isFalse);
      expect(controller.state, LiveState.idle);
      expect(recorder.stops, 1);
    });
  });

  test('stopping while the session connects never opens the microphone', () async {
    final client = _FakeClient()..connecting = Completer<void>();
    final states = <LiveState>[];
    final controller = LiveController(
      client: () => client,
      onState: states.add,
      onEvent: (_) {},
      onError: (message) => fail('unexpected error: $message'),
      audioOutput: _FakeAudio(),
      recorderFactory: _FakeRecorder.new,
    );
    final started = controller.start(const LiveStartParams(provider: 'mock'));
    await controller.stop();
    client.connecting!.complete();
    await started;
    expect(controller.capturing, isFalse);
    expect(controller.sessionId, isNull);
    expect(client.stopped, ['s1']);
    expect(states, [LiveState.connecting, LiveState.idle]);
    await controller.dispose();
  });
}

class _FakeClient implements SidecarClient {
  int audioFrames = 0;
  int interrupts = 0;
  Completer<void>? connecting;
  final stopped = <String>[];
  final agentFrames = <int>[];
  int commits = 0;
  int agentInterrupts = 0;
  Object? commitError;
  Completer<void> _commit = Completer<void>();

  /// Lets the pending commit fail with [commitError].
  void releaseCommit() {
    _commit.complete();
    _commit = Completer<void>();
  }

  @override
  Future<AgentStartResult> agentStart(AgentStartParams params) async =>
      const AgentStartResult(sessionId: 'a1', state: LiveState.ready);

  @override
  void agentAudio(String sessionId, int seq, String pcmBase64, {int sampleRate = 16000, int? timestampMs}) =>
      agentFrames.add(seq);

  @override
  Future<void> agentAudioCommit(String sessionId) async {
    commits++;
    final error = commitError;
    if (error == null) return;
    await _commit.future;
    throw error;
  }

  @override
  Future<void> agentInterrupt(String sessionId) async => agentInterrupts++;

  @override
  Future<void> agentStop(String sessionId) async => stopped.add('agent:$sessionId');

  @override
  Future<LiveStartResult> liveStart(LiveStartParams params) async {
    await connecting?.future;
    return const LiveStartResult(sessionId: 's1', provider: 'mock', state: LiveState.listening);
  }

  @override
  void liveAudio(String sessionId, int seq, String pcmBase64, {int sampleRate = 16000, int? timestampMs}) {
    audioFrames++;
  }

  @override
  Future<void> liveInterrupt(String sessionId) async {
    interrupts++;
  }

  @override
  Future<void> liveStop(String sessionId) async => stopped.add(sessionId);

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _FakeRecorder implements AudioRecorder {
  /// The open stream's frames; every recording gets a new stream.
  StreamController<Uint8List> chunks = StreamController<Uint8List>(sync: true);
  Completer<void>? opening;
  int stops = 0;

  @override
  Future<bool> hasPermission({bool request = true}) async => true;

  @override
  Future<Stream<Uint8List>> startStream(RecordConfig config) async {
    await opening?.future;
    return (chunks = StreamController<Uint8List>(sync: true)).stream;
  }

  @override
  Future<String?> stop() async {
    stops++;
    return null;
  }

  @override
  Future<void> dispose() async {}

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _FakeAudio implements AudioOutput {
  int played = 0;
  int stops = 0;

  @override
  Future<void> play(Uint8List pcm16, int sampleRate) async {
    played++;
  }

  @override
  Future<void> stop() async {
    stops++;
  }
}
