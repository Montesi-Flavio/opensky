import test from 'node:test';
import assert from 'node:assert/strict';
import {
  BargeInDetector,
  buildPlaybackEnvelope,
  pcm16Rms,
  recentPlaybackRms,
} from '../src/renderer/live/bargeIn';

function frames(
  detector: BargeInDetector,
  startMs: number,
  count: number,
  micRms: number,
  referenceRms: number,
  active = true,
) {
  let now = startMs;
  const decisions = [];
  for (let i = 0; i < count; i++) {
    now += 20;
    decisions.push(
      detector.process({ nowMs: now, micRms, referenceRms, active }),
    );
  }
  return { startMs: now, decisions };
}

function calibratedDetector(
  referenceRms = 0.2,
  micRms = 0.04,
): { detector: BargeInDetector; startMs: number } {
  const detector = new BargeInDetector();
  const result = frames(detector, 0, 22, micRms, referenceRms);
  assert.equal(
    result.decisions.some((decision) => decision.triggered),
    false,
    'calibration must not trigger',
  );
  return { detector, startMs: result.startMs };
}

test('pcm16Rms decodes little-endian PCM16 levels', () => {
  assert.equal(pcm16Rms(new Uint8Array([])), 0);
  const silence = new Uint8Array(640);
  assert.equal(pcm16Rms(silence), 0);
  const fullScale = new Uint8Array(640);
  for (let i = 0; i < fullScale.length; i += 2) {
    fullScale[i] = 0x00;
    fullScale[i + 1] = 0x80; // -32768
  }
  assert.ok(Math.abs(pcm16Rms(fullScale) - 1) < 1e-6);
  const half = new Uint8Array(640);
  for (let i = 0; i < half.length; i += 2) {
    half[i] = 0x00;
    half[i + 1] = 0x40; // 16384 = 0.5
  }
  assert.ok(Math.abs(pcm16Rms(half) - 0.5) < 1e-6);
});

test('playback envelope reports recent reference RMS and ignores old audio', () => {
  const samples = new Float32Array(960); // 40 ms at 24 kHz
  for (let i = 0; i < 480; i++) samples[i] = 0.05;
  for (let i = 480; i < 960; i++) samples[i] = 0.2;
  const envelope = buildPlaybackEnvelope(samples, 24000, 10);
  assert.equal(envelope.length, 2);
  assert.ok(Math.abs(envelope[0].rms - 0.05) < 1e-6);
  assert.ok(Math.abs(envelope[1].rms - 0.2) < 1e-6);
  assert.ok(Math.abs(recentPlaybackRms(envelope, 10.025) - 0.2) < 1e-6);
  assert.ok(Math.abs(recentPlaybackRms(envelope, 10.3) - 0.2) < 1e-6); // within lookback
  assert.equal(recentPlaybackRms(envelope, 10.6), 0);
});

test('barge-in ignores speaker echo and triggers on louder user speech', () => {
  const calibrated = calibratedDetector();
  let state = frames(calibrated.detector, calibrated.startMs, 40, 0.04, 0.2);
  assert.equal(state.decisions.some((decision) => decision.triggered), false);
  assert.equal(state.decisions.some((decision) => decision.speech), false);

  state = frames(calibrated.detector, state.startMs, 12, 0.15, 0.2);
  const triggerIndex = state.decisions.findIndex((decision) => decision.triggered);
  assert.ok(triggerIndex >= 10, `expected sustained speech trigger, got ${triggerIndex}`);
  assert.equal(
    state.decisions.slice(0, triggerIndex).every((decision) => decision.speech),
    true,
  );
});

test('barge-in works with headphones (near-zero echo) and during TTS silence', () => {
  const calibrated = calibratedDetector(0.2, 0.001);
  let state = frames(calibrated.detector, calibrated.startMs, 10, 0.005, 0.2);
  assert.equal(state.decisions.some((decision) => decision.triggered), false);
  state = frames(calibrated.detector, state.startMs, 12, 0.06, 0.2);
  assert.equal(
    state.decisions.some((decision) => decision.triggered),
    true,
  );

  const silentRef = calibratedDetector();
  const result = frames(silentRef.detector, silentRef.startMs, 12, 0.05, 0);
  assert.equal(result.decisions.some((decision) => decision.triggered), true);
});

test('barge-in echo estimate tracks TTS loudness changes without false triggers', () => {
  const calibrated = calibratedDetector(0.2, 0.04);
  const louder = frames(calibrated.detector, calibrated.startMs, 40, 0.1, 0.5);
  assert.equal(louder.decisions.some((decision) => decision.triggered), false);
  assert.equal(louder.decisions.some((decision) => decision.speech), false);
});

test('barge-in tolerates short gaps and resets after a long gap or inactive frame', () => {
  const first = calibratedDetector();
  let state = frames(first.detector, first.startMs, 6, 0.2, 0);
  const gap = frames(first.detector, state.startMs, 1, 0.001, 0);
  assert.equal(gap.decisions[0].speech, true);
  state = frames(first.detector, gap.startMs, 5, 0.2, 0);
  assert.equal(state.decisions.some((decision) => decision.triggered), true);

  const second = calibratedDetector();
  state = frames(second.detector, second.startMs, 6, 0.2, 0);
  const longGap = frames(second.detector, state.startMs, 4, 0.001, 0);
  assert.equal(longGap.decisions[3].speech, false);
  state = frames(second.detector, longGap.startMs, 6, 0.2, 0);
  assert.equal(state.decisions.some((decision) => decision.triggered), false);

  const third = calibratedDetector();
  state = frames(third.detector, third.startMs, 10, 0.2, 0);
  const inactive = frames(third.detector, state.startMs, 1, 0.2, 0, false);
  assert.equal(inactive.decisions[0].speech, false);
  state = frames(third.detector, inactive.startMs, 6, 0.2, 0);
  assert.equal(state.decisions.some((decision) => decision.triggered), false);
});

test('barge-in ignores delayed simulated speaker echo and triggers on speech over echo', () => {
  const pattern = [
    0.04, 0.18, 0.12, 0.2, 0.03, 0.16, 0.22, 0.05, 0.15, 0.19,
    0.02, 0.17, 0.14, 0.21, 0.04, 0.13, 0.2, 0.06, 0.18, 0.12,
  ];
  const detector = new BargeInDetector();
  const reference: number[] = [];
  const echoAt = (index: number) => (index >= 0 ? pattern[index % pattern.length] * 0.3 : 0);
  for (let i = 0; i < 240; i++) {
    const referenceNow = pattern[i % pattern.length];
    reference.push(referenceNow);
    const recentRef = Math.max(...reference.slice(-20));
    const mic = echoAt(i - 6) + 0.004 + (i % 5) * 0.0004;
    const decision = detector.process({
      nowMs: (i + 1) * 20,
      micRms: mic,
      referenceRms: recentRef,
      active: true,
    });
    assert.equal(decision.triggered, false, `false trigger at frame ${i}`);
  }
  let triggered = false;
  for (let i = 240; i < 260; i++) {
    const referenceNow = pattern[i % pattern.length];
    reference.push(referenceNow);
    const recentRef = Math.max(...reference.slice(-20));
    const mic = echoAt(i - 6) + 0.04 + 0.14; // user speech over echo
    const decision = detector.process({
      nowMs: (i + 1) * 20,
      micRms: mic,
      referenceRms: recentRef,
      active: true,
    });
    if (decision.triggered) {
      triggered = true;
      break;
    }
  }
  assert.equal(triggered, true, 'speech over echo should barge in');
});

test('open-mic barge-in ignores ambient noise and requires sustained louder speech', () => {
  const detector = new BargeInDetector();
  let nowMs = 0;
  const ambient = 0.03;
  for (let i = 0; i < 30; i++) {
    nowMs += 20;
    const decision = detector.process({
      nowMs,
      micRms: 0.03,
      referenceRms: 0,
      active: true,
      ambientRms: ambient,
      openMic: true,
    });
    assert.equal(decision.triggered, false, `ambient noise triggered at frame ${i}`);
  }
  let triggeredAt = -1;
  for (let i = 1; i <= 20; i++) {
    nowMs += 20;
    const decision = detector.process({
      nowMs,
      micRms: 0.12,
      referenceRms: 0,
      active: true,
      ambientRms: ambient,
      openMic: true,
    });
    if (decision.triggered) {
      triggeredAt = i;
      break;
    }
  }
  assert.ok(triggeredAt >= 16, `open-mic speech should require sustained frames, got ${triggeredAt}`);
});

test('open-mic barge-in uses a higher floor when ambient noise is unknown', () => {
  const detector = new BargeInDetector();
  let nowMs = 0;
  for (let i = 0; i < 20; i++) {
    nowMs += 20;
    const decision = detector.process({
      nowMs,
      micRms: 0.03,
      referenceRms: 0,
      active: true,
      openMic: true,
    });
    assert.equal(decision.triggered, false, `quiet noise triggered without ambient baseline at ${i}`);
  }
  let triggered = false;
  for (let i = 0; i < 20; i++) {
    nowMs += 20;
    const decision = detector.process({
      nowMs,
      micRms: 0.08,
      referenceRms: 0,
      active: true,
      openMic: true,
    });
    if (decision.triggered) {
      triggered = true;
      break;
    }
  }
  assert.equal(triggered, true, 'clear speech should still barge in during acting/thinking');
});
