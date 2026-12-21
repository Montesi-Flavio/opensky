import 'dart:math' as math;
import 'dart:typed_data';

// Voice barge-in detector. Port of desktop/src/renderer/live/bargeIn.ts.
//
// While the assistant's spoken reply plays, the microphone upload is gated so
// speaker echo is not transcribed as user input. This module watches the gated
// microphone signal instead: it compares the mic RMS against the envelope of
// the reply audio that is currently playing (plus an adapting echo-gain
// estimate) and reports sustained speech that is louder than the expected
// self-echo. The LiveController then stops playback, interrupts the provider
// and flushes the buffered speech frames.
//
// Pure Dart with no audio dependencies, so the thresholds and the state machine
// can be unit-tested.

class BargeInFrame {
  const BargeInFrame({
    required this.nowMs,
    required this.micRms,
    required this.referenceRms,
    required this.active,
    this.ambientRms,
    this.openMic = false,
  });

  final double nowMs;
  final double micRms;
  final double referenceRms;
  final bool active;

  /// Rolling background-noise RMS used to ignore ambient sound.
  final double? ambientRms;

  /// True while monitoring the open mic during thinking/acting (no reply audio).
  final bool openMic;
}

class BargeInDecision {
  const BargeInDecision({required this.speech, required this.triggered});

  static const none = BargeInDecision(speech: false, triggered: false);

  /// Keep this frame in the candidate speech buffer (speech or a short gap).
  final bool speech;

  /// Sustained user speech was detected; barge in now.
  final bool triggered;
}

class BargeInOptions {
  const BargeInOptions({
    this.speechFloor = 0.022,
    this.speechOverEcho = 1.45,
    this.speechMargin = 0.012,
    this.minSpeechMs = 220,
    this.maxGapMs = 60,
    this.calibrationMs = 400,
    this.echoGainMax = 2,
    this.referenceFloor = 0.008,
    this.openMicSpeechFloor = 0.04,
    this.openMicMinSpeechMs = 320,
    this.ambientMultiplier = 2.2,
    this.ambientMargin = 0.008,
  });

  /// Absolute mic RMS floor (normalized 0..1) for speech.
  final double speechFloor;

  /// Mic level must exceed the expected echo by this factor.
  final double speechOverEcho;

  /// Additive margin above the expected echo (normalized RMS).
  final double speechMargin;

  /// Required sustained speech duration before triggering.
  final double minSpeechMs;

  /// Short gaps (between syllables/frames) allowed inside a candidate.
  final double maxGapMs;

  /// Reference-active audio used to calibrate the echo gain once.
  final double calibrationMs;

  /// Upper bound for the mic/reference echo gain estimate.
  final double echoGainMax;

  /// Reference RMS below this is treated as silence.
  final double referenceFloor;

  /// Minimum level for open-mic barge-in when no ambient floor is known.
  final double openMicSpeechFloor;

  /// Required duration for open-mic barge-in during thinking/acting.
  final double openMicMinSpeechMs;

  /// Ambient-noise multiplier added to the open-mic speech threshold.
  final double ambientMultiplier;

  /// Additive margin above ambient noise.
  final double ambientMargin;
}

class PlaybackEnvelopeSample {
  const PlaybackEnvelopeSample({required this.startSec, required this.endSec, required this.rms});

  final double startSec;
  final double endSec;
  final double rms;
}

double _clamp(double value, double min, double max) => math.min(max, math.max(min, value));

double _upperPercentile(List<double> values, double fraction) {
  if (values.isEmpty) return 0;
  final sorted = [...values]..sort();
  final index = math.min(sorted.length - 1, (sorted.length * fraction).floor());
  return sorted[index];
}

/// Normalized RMS (0..1) of a little-endian PCM16 frame.
double pcm16Rms(Uint8List bytes) {
  final samples = bytes.length ~/ 2;
  if (samples <= 0) return 0;
  var sum = 0.0;
  for (var i = 0; i < samples; i++) {
    var value = (bytes[i * 2 + 1] << 8) | bytes[i * 2];
    if (value & 0x8000 != 0) value -= 0x10000;
    final normalized = value / 32768;
    sum += normalized * normalized;
  }
  return math.sqrt(sum / samples);
}

/// 20 ms RMS blocks for a reply chunk ([samples] normalized to -1..1)
/// scheduled to start at [startSec] on the playback timeline.
List<PlaybackEnvelopeSample> buildPlaybackEnvelope(
  List<double> samples,
  int sampleRate,
  double startSec,
) {
  final rate = sampleRate > 0 ? sampleRate : 24000;
  final blockSamples = math.max(1, (rate * 0.02).round());
  final entries = <PlaybackEnvelopeSample>[];
  for (var offset = 0; offset < samples.length; offset += blockSamples) {
    final end = math.min(samples.length, offset + blockSamples);
    var sum = 0.0;
    for (var i = offset; i < end; i++) {
      final value = samples[i];
      sum += value * value;
    }
    entries.add(PlaybackEnvelopeSample(
      startSec: startSec + offset / rate,
      endSec: startSec + end / rate,
      rms: math.sqrt(sum / math.max(1, end - offset)),
    ));
  }
  return entries;
}

/// Little-endian PCM16 bytes as samples normalized to -1..1.
Float64List pcm16Samples(Uint8List bytes) {
  final count = bytes.length ~/ 2;
  final out = Float64List(count);
  for (var i = 0; i < count; i++) {
    var value = (bytes[i * 2 + 1] << 8) | bytes[i * 2];
    if (value & 0x8000 != 0) value -= 0x10000;
    out[i] = value / 32768;
  }
  return out;
}

/// The loudest reference RMS in a recent lookback window. The lookback absorbs
/// output-device and acoustic delay between scheduled audio and microphone
/// echo while ignoring audio scheduled too far in the future.
double recentPlaybackRms(
  List<PlaybackEnvelopeSample> entries,
  double nowSec, [
  double lookbackSec = 0.4,
]) {
  final cutoff = nowSec - lookbackSec;
  var maxRms = 0.0;
  for (var i = entries.length - 1; i >= 0; i--) {
    final entry = entries[i];
    if (entry.endSec < cutoff) break;
    if (entry.startSec > nowSec + 0.05) continue;
    if (entry.rms > maxRms) maxRms = entry.rms;
  }
  return maxRms;
}

/// Echo-aware local voice activity detector used for barge-in.
class BargeInDetector {
  BargeInDetector([this.options = const BargeInOptions()]);

  final BargeInOptions options;
  double _echoGain = 0;
  bool _calibrated = false;
  double _calibrationMs = 0;
  List<double> _calibrationRatios = [];
  bool _tracking = false;
  double _lastFrameMs = 0;
  double? _candidateStartMs;
  double _candidateLastSpeechMs = 0;
  double _candidateSpeechMs = 0;

  /// Clears calibration and all transient state (new session/device).
  void reset() {
    _echoGain = 0;
    _calibrated = false;
    _calibrationMs = 0;
    _calibrationRatios = [];
    endPlayback();
  }

  /// Ends the current playback segment and keeps the echo calibration.
  void endPlayback() {
    _tracking = false;
    _lastFrameMs = 0;
    resetCandidate();
  }

  void resetCandidate() {
    _candidateStartMs = null;
    _candidateLastSpeechMs = 0;
    _candidateSpeechMs = 0;
  }

  BargeInDecision process(BargeInFrame frame) {
    if (!frame.active) {
      endPlayback();
      return BargeInDecision.none;
    }
    if (!_tracking) {
      _tracking = true;
      _lastFrameMs = 0;
      resetCandidate();
    }
    final nowMs = frame.nowMs.isFinite ? frame.nowMs : _lastFrameMs + 20;
    final dtMs = _lastFrameMs > 0 ? _clamp(nowMs - _lastFrameMs, 0, 120) : 20.0;
    _lastFrameMs = nowMs;
    final micRms = frame.micRms.isFinite ? math.max(0.0, frame.micRms) : 0.0;
    final referenceRms = frame.referenceRms.isFinite ? math.max(0.0, frame.referenceRms) : 0.0;
    final referenceActive = referenceRms >= options.referenceFloor;

    if (!_calibrated) {
      if (referenceActive) {
        _calibrationRatios.add(_clamp(micRms / referenceRms, 0, options.echoGainMax));
        if (_calibrationRatios.length > 32) _calibrationRatios.removeAt(0);
        _calibrationMs += dtMs;
        if (_calibrationMs >= options.calibrationMs && _calibrationRatios.length >= 3) {
          // A high percentile, so delayed speaker echo (Bluetooth output, room
          // latency) is not underestimated by the silent frames at the onset.
          _echoGain = _clamp(_upperPercentile(_calibrationRatios, 0.8), 0, options.echoGainMax);
          _calibrated = true;
        } else {
          // Wait until the first reference-active window is calibrated, so the
          // reply's onset is not mistaken for user speech.
          resetCandidate();
          return BargeInDecision.none;
        }
      }
    } else if (referenceActive) {
      final ratio = _clamp(micRms / referenceRms, 0, options.echoGainMax);
      if (ratio < _echoGain) {
        // Decay very slowly: the reference is a short peak envelope, so its
        // ratio against an instantaneous delayed echo dips between syllables.
        _echoGain += (ratio - _echoGain) * 0.01;
      } else if (_candidateStartMs == null) {
        // Adapt slowly upward when no candidate is active, so a real speech
        // burst is not absorbed into the echo estimate at once.
        _echoGain += (ratio - _echoGain) * 0.05;
      }
      _echoGain = _clamp(_echoGain, 0, options.echoGainMax);
    }

    final predictedEcho = referenceActive && _calibrated ? _echoGain * referenceRms : 0.0;
    final ambient = frame.ambientRms;
    final ambientRms = ambient != null && ambient.isFinite && ambient > 0 ? ambient : 0.0;
    final ambientThreshold =
        ambientRms > 0 ? ambientRms * options.ambientMultiplier + options.ambientMargin : 0.0;
    final openMic = frame.openMic;
    final threshold = math.max(
      math.max(
        openMic ? options.openMicSpeechFloor : options.speechFloor,
        predictedEcho * options.speechOverEcho + options.speechMargin,
      ),
      ambientThreshold,
    );
    final speechLike = micRms >= threshold;

    if (!speechLike) {
      if (_candidateStartMs != null) {
        if (nowMs - _candidateLastSpeechMs > options.maxGapMs) {
          resetCandidate();
          return BargeInDecision.none;
        }
        // A short inter-syllable gap inside an ongoing candidate.
        return const BargeInDecision(speech: true, triggered: false);
      }
      return BargeInDecision.none;
    }

    if (_candidateStartMs == null) {
      _candidateStartMs = nowMs;
      _candidateSpeechMs = dtMs;
    } else {
      _candidateSpeechMs += dtMs;
    }
    _candidateLastSpeechMs = nowMs;
    final requiredMs = openMic ? options.openMicMinSpeechMs : options.minSpeechMs;
    if (_candidateSpeechMs >= requiredMs) {
      resetCandidate();
      return const BargeInDecision(speech: true, triggered: true);
    }
    return const BargeInDecision(speech: true, triggered: false);
  }
}
