// Voice barge-in detector for the renderer.
//
// While the assistant's TTS audio is playing we keep the microphone upload
// gated to prevent speaker echo from being transcribed as user input. This
// module watches the gated microphone signal instead: it compares the mic RMS
// against the reference envelope of the TTS audio that is currently playing
// (plus an adapting echo-gain estimate), and reports sustained speech that is
// louder than the expected self-echo. The controller then stops playback,
// interrupts the provider, and flushes the buffered speech frames.
//
// It is deliberately pure TypeScript with no WebAudio/DOM dependencies so the
// thresholds and state machine can be unit-tested under Node.

export interface BargeInFrame {
  nowMs: number;
  micRms: number;
  referenceRms: number;
  active: boolean;
  /** Rolling background-noise RMS used to ignore ambient sound. */
  ambientRms?: number;
  /** True while monitoring the open mic during thinking/acting (no TTS). */
  openMic?: boolean;
}

export interface BargeInDecision {
  /** Keep this frame in the candidate speech buffer (speech or short gap). */
  speech: boolean;
  /** Sustained user speech was detected; trigger barge-in now. */
  triggered: boolean;
}

export interface BargeInOptions {
  /** Absolute mic RMS floor (normalized 0..1) for speech. */
  speechFloor: number;
  /** Mic level must exceed expected echo by this factor. */
  speechOverEcho: number;
  /** Additive margin above expected echo (normalized RMS). */
  speechMargin: number;
  /** Required sustained speech duration before triggering. */
  minSpeechMs: number;
  /** Short gaps (between syllables/frames) allowed inside a candidate. */
  maxGapMs: number;
  /** Reference-active audio used to calibrate the echo gain once. */
  calibrationMs: number;
  /** Upper bound for the mic/reference echo gain estimate. */
  echoGainMax: number;
  /** Reference RMS below this is treated as silence. */
  referenceFloor: number;
  /** Minimum level for open-mic barge-in when no ambient floor is known. */
  openMicSpeechFloor: number;
  /** Required duration for open-mic barge-in during thinking/acting. */
  openMicMinSpeechMs: number;
  /** Ambient-noise multiplier added to the open-mic speech threshold. */
  ambientMultiplier: number;
  /** Additive margin above ambient noise. */
  ambientMargin: number;
}

export const DEFAULT_BARGE_IN_OPTIONS: BargeInOptions = {
  speechFloor: 0.022,
  speechOverEcho: 1.45,
  speechMargin: 0.012,
  minSpeechMs: 220,
  maxGapMs: 60,
  calibrationMs: 400,
  echoGainMax: 2,
  referenceFloor: 0.008,
  openMicSpeechFloor: 0.04,
  openMicMinSpeechMs: 320,
  ambientMultiplier: 2.2,
  ambientMargin: 0.008,
};

export interface PlaybackEnvelopeSample {
  startSec: number;
  endSec: number;
  rms: number;
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

function upperPercentile(values: readonly number[], fraction: number): number {
  if (values.length === 0) {
    return 0;
  }
  const sorted = [...values].sort((a, b) => a - b);
  const index = Math.min(sorted.length - 1, Math.floor(sorted.length * fraction));
  return sorted[index];
}

/**
 * Normalized RMS (0..1) of a little-endian PCM16 frame.
 */
export function pcm16Rms(bytes: Uint8Array): number {
  const samples = Math.floor(bytes.length / 2);
  if (samples <= 0) {
    return 0;
  }
  let sum = 0;
  for (let i = 0; i < samples; i++) {
    const lo = bytes[i * 2];
    const hi = bytes[i * 2 + 1];
    let value = (hi << 8) | lo;
    if (value & 0x8000) {
      value -= 0x10000;
    }
    const normalized = value / 32768;
    sum += normalized * normalized;
  }
  return Math.sqrt(sum / samples);
}

/**
 * Build 20 ms RMS blocks for a decoded TTS chunk scheduled to start at
 * `startSec` in the playback AudioContext timeline.
 */
export function buildPlaybackEnvelope(
  samples: Float32Array,
  sampleRate: number,
  startSec: number,
): PlaybackEnvelopeSample[] {
  const rate = Number.isFinite(sampleRate) && sampleRate > 0 ? sampleRate : 24000;
  const blockSamples = Math.max(1, Math.round(rate * 0.02));
  const entries: PlaybackEnvelopeSample[] = [];
  for (let offset = 0; offset < samples.length; offset += blockSamples) {
    const end = Math.min(samples.length, offset + blockSamples);
    let sum = 0;
    for (let i = offset; i < end; i++) {
      const value = samples[i];
      sum += value * value;
    }
    const rms = Math.sqrt(sum / Math.max(1, end - offset));
    entries.push({
      startSec: startSec + offset / rate,
      endSec: startSec + end / rate,
      rms,
    });
  }
  return entries;
}

/**
 * Maximum reference RMS in a recent lookback window. The lookback absorbs
 * output-device and acoustic delay between scheduled audio and microphone
 * echo while ignoring audio scheduled too far in the future.
 */
export function recentPlaybackRms(
  entries: readonly PlaybackEnvelopeSample[],
  nowSec: number,
  lookbackSec = 0.4,
): number {
  const cutoff = nowSec - lookbackSec;
  let maxRms = 0;
  for (let i = entries.length - 1; i >= 0; i--) {
    const entry = entries[i];
    if (entry.endSec < cutoff) {
      break;
    }
    if (entry.startSec > nowSec + 0.05) {
      continue;
    }
    if (entry.rms > maxRms) {
      maxRms = entry.rms;
    }
  }
  return maxRms;
}

/**
 * Echo-aware local voice activity detector used for barge-in.
 */
export class BargeInDetector {
  private readonly options: BargeInOptions;
  private echoGain = 0;
  private calibrated = false;
  private calibrationMs = 0;
  private calibrationRatios: number[] = [];
  private tracking = false;
  private lastFrameMs = 0;
  private candidateStartMs: number | null = null;
  private candidateLastSpeechMs = 0;
  private candidateSpeechMs = 0;

  constructor(options: Partial<BargeInOptions> = {}) {
    this.options = { ...DEFAULT_BARGE_IN_OPTIONS, ...options };
  }

  /** Clear calibration and all transient state (new session/device). */
  reset(): void {
    this.echoGain = 0;
    this.calibrated = false;
    this.calibrationMs = 0;
    this.calibrationRatios = [];
    this.endPlayback();
  }

  /** End the current playback segment while keeping the echo calibration. */
  endPlayback(): void {
    this.tracking = false;
    this.lastFrameMs = 0;
    this.resetCandidate();
  }

  resetCandidate(): void {
    this.candidateStartMs = null;
    this.candidateLastSpeechMs = 0;
    this.candidateSpeechMs = 0;
  }

  process(frame: BargeInFrame): BargeInDecision {
    if (!frame.active) {
      this.endPlayback();
      return { speech: false, triggered: false };
    }
    if (!this.tracking) {
      this.tracking = true;
      this.lastFrameMs = 0;
      this.resetCandidate();
    }
    const nowMs = Number.isFinite(frame.nowMs) ? frame.nowMs : this.lastFrameMs + 20;
    const dtMs = this.lastFrameMs > 0 ? clamp(nowMs - this.lastFrameMs, 0, 120) : 20;
    this.lastFrameMs = nowMs;
    const micRms = Number.isFinite(frame.micRms) ? Math.max(0, frame.micRms) : 0;
    const referenceRms = Number.isFinite(frame.referenceRms)
      ? Math.max(0, frame.referenceRms)
      : 0;
    const referenceActive = referenceRms >= this.options.referenceFloor;

    if (!this.calibrated) {
      if (referenceActive) {
        this.calibrationRatios.push(
          clamp(micRms / referenceRms, 0, this.options.echoGainMax),
        );
        if (this.calibrationRatios.length > 32) {
          this.calibrationRatios.shift();
        }
        this.calibrationMs += dtMs;
        if (
          this.calibrationMs >= this.options.calibrationMs &&
          this.calibrationRatios.length >= 3
        ) {
          // Use a high percentile so delayed speaker echo (including Bluetooth
          // output/room latency) is not underestimated by the early silent
          // frames at playback onset.
          this.echoGain = clamp(
            upperPercentile(this.calibrationRatios, 0.8),
            0,
            this.options.echoGainMax,
          );
          this.calibrated = true;
        } else {
          // Wait until the first reference-active window has been calibrated;
          // this avoids mistaking the TTS onset for user speech.
          this.resetCandidate();
          return { speech: false, triggered: false };
        }
      }
    } else if (referenceActive) {
      const ratio = clamp(micRms / referenceRms, 0, this.options.echoGainMax);
      if (ratio < this.echoGain) {
        // Decay very slowly: referenceRms is a short peak envelope, so its
        // ratio against an instantaneous delayed echo naturally dips between
        // syllables. Fast decay would under-estimate the echo and cause
        // self-interrupts during louder TTS syllables.
        this.echoGain += (ratio - this.echoGain) * 0.01;
      } else if (this.candidateStartMs === null) {
        // Adapt slowly upward when no candidate is active so a real speech
        // burst is not immediately absorbed into the echo estimate.
        this.echoGain += (ratio - this.echoGain) * 0.05;
      }
      this.echoGain = clamp(this.echoGain, 0, this.options.echoGainMax);
    }

    const predictedEcho =
      referenceActive && this.calibrated ? this.echoGain * referenceRms : 0;
    const ambientRms =
      Number.isFinite(frame.ambientRms) && (frame.ambientRms ?? 0) > 0
        ? frame.ambientRms!
        : 0;
    const ambientThreshold =
      ambientRms > 0 ? ambientRms * this.options.ambientMultiplier + this.options.ambientMargin : 0;
    const openMic = frame.openMic === true;
    const threshold = Math.max(
      openMic ? this.options.openMicSpeechFloor : this.options.speechFloor,
      predictedEcho * this.options.speechOverEcho + this.options.speechMargin,
      ambientThreshold,
    );
    const speechLike = micRms >= threshold;

    if (!speechLike) {
      if (this.candidateStartMs !== null) {
        if (nowMs - this.candidateLastSpeechMs > this.options.maxGapMs) {
          this.resetCandidate();
          return { speech: false, triggered: false };
        }
        // Short inter-syllable gap inside an ongoing candidate.
        return { speech: true, triggered: false };
      }
      return { speech: false, triggered: false };
    }

    if (this.candidateStartMs === null) {
      this.candidateStartMs = nowMs;
      this.candidateSpeechMs = dtMs;
    } else {
      this.candidateSpeechMs += dtMs;
    }
    this.candidateLastSpeechMs = nowMs;
    const requiredMs = openMic ? this.options.openMicMinSpeechMs : this.options.minSpeechMs;
    if (this.candidateSpeechMs >= requiredMs) {
      this.resetCandidate();
      return { speech: true, triggered: true };
    }
    return { speech: true, triggered: false };
  }
}
