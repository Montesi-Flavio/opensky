import type { AgentStartParams, LiveEvent, LiveStartParams, LiveState } from '../../shared/rpc';
import type { MessageKey, MessageParams } from '../../shared/i18n';
import {
  BargeInDetector,
  buildPlaybackEnvelope,
  pcm16Rms,
  recentPlaybackRms,
  type PlaybackEnvelopeSample,
} from './bargeIn';

export interface LiveControllerCallbacks {
  onState(state: LiveState): void;
  onEvent(event: LiveEvent): void;
  onError(message: string): void;
  translate(key: MessageKey, params?: MessageParams): string;
  localizeError(error: unknown): string;
  formatLiveError(code: string | undefined, message: string | undefined): string;
}

interface CaptureResources {
  stream: MediaStream;
  context: AudioContext;
  source: MediaStreamAudioSourceNode;
  node: AudioWorkletNode;
  gain: GainNode;
}

interface PlaybackResources {
  context: AudioContext;
  sources: Set<AudioBufferSourceNode>;
  nextStartTime: number;
  envelope: PlaybackEnvelopeSample[];
}

interface BufferedAudioFrame {
  bytes: Uint8Array;
  timestampMs: number;
}

function isInterruptedTurnReason(reason: string | undefined): boolean {
  const normalized = (reason ?? '').trim().toLowerCase();
  return normalized === 'cancelled' || normalized === 'canceled' || normalized === 'interrupted';
}

function encodeBase64(bytes: Uint8Array): string {
  let binary = '';
  const chunkSize = 0x8000;
  for (let offset = 0; offset < bytes.length; offset += chunkSize) {
    const chunk = bytes.subarray(offset, Math.min(bytes.length, offset + chunkSize));
    binary += String.fromCharCode(...chunk);
  }
  return btoa(binary);
}

function decodePcm16Base64(base64: string): Float32Array | null {
  let binary: string;
  try {
    binary = atob(base64);
  } catch {
    return null;
  }
  const sampleCount = Math.floor(binary.length / 2);
  if (sampleCount <= 0) {
    return null;
  }
  const samples = new Float32Array(sampleCount);
  for (let i = 0; i < sampleCount; i++) {
    const lo = binary.charCodeAt(i * 2);
    const hi = binary.charCodeAt(i * 2 + 1);
    let value = (hi << 8) | lo;
    if (value & 0x8000) {
      value -= 0x10000;
    }
    samples[i] = value / 32768;
  }
  return samples;
}

/**
 * Renderer-side controller for a unified Live session. It opens the session
 * through the sidecar RPC, streams 16 kHz PCM16 microphone frames via the
 * AudioWorklet and forwards normalized live events to the UI.
 */
export class LiveController {
  private state: LiveState = 'idle';
  private sessionId: string | null = null;
  private capture: CaptureResources | null = null;
  private playback: PlaybackResources | null = null;
  private starting = false;
  private acceptingFrames = false;
  private micGateUntil = 0;
  private seq = 0;
  private pendingFrames = new Set<Promise<unknown>>();
  private earlyEvents: LiveEvent[] = [];
  private disposed = false;
  private readonly bargeIn = new BargeInDetector();
  private candidateFrames: BufferedAudioFrame[] = [];
  private bargeInQueue: BufferedAudioFrame[] = [];
  private bargeInBusy = false;
  private bargeInCooldownUntil = 0;
  private ambientRms = 0;
  private approvalPending = false;
  private mode: 'idle' | 'realtime' | 'agent' = 'idle';
  private agentRecording = false;
  private agentInputDeviceId?: string;
  private agentSeq = 0;
  private pendingAgentFrames = new Set<Promise<unknown>>();

  constructor(private readonly callbacks: LiveControllerCallbacks) {}

  get currentState(): LiveState {
    return this.state;
  }

  get activeSessionId(): string | null {
    return this.sessionId;
  }

  get isRecording(): boolean {
    return this.agentRecording;
  }

  get isAgentMode(): boolean {
    return this.mode === 'agent';
  }

  async start(
    params: LiveStartParams,
    options?: { captureAudio?: boolean; inputDeviceId?: string },
  ): Promise<void> {
    if (this.disposed) {
      return;
    }
    if (this.starting || (this.state !== 'idle' && this.state !== 'closed')) {
      this.callbacks.onError(this.callbacks.translate('live.error.alreadyActive'));
      return;
    }
    this.starting = true;
    this.mode = 'realtime';
    this.seq = 0;
    this.earlyEvents = [];
    this.resetVoiceBargeIn();
    this.stopPlayback();
    this.setState('connecting');

    try {
      const started = await window.dive.liveStart(params);
      this.sessionId = started.sessionId;
      this.setState(started.state);
      if (options?.captureAudio !== false) {
        await this.setupCapture(options?.inputDeviceId);
      }
    } catch (error) {
      const sessionId = this.sessionId;
      this.sessionId = null;
      this.starting = false;
      this.mode = 'idle';
      await this.cleanupLocalCapture();
      if (sessionId) {
        await window.dive.liveStop(sessionId).catch(() => undefined);
      }
      this.setState('idle');
      this.callbacks.onError(
        this.callbacks.translate('live.error.sessionFailed', {
          detail: this.callbacks.localizeError(error),
        }),
      );
      return;
    }

    this.starting = false;
    const buffered = this.earlyEvents;
    this.earlyEvents = [];
    for (const event of buffered) {
      this.handleEvent(event);
    }
    if (this.disposed || (this.state as LiveState) === 'closed') {
      await this.stop();
    }
  }

  async startAgent(
    params: AgentStartParams,
    options?: { inputDeviceId?: string },
  ): Promise<void> {
    if (this.disposed) {
      return;
    }
    if (this.starting || (this.state !== 'idle' && this.state !== 'closed')) {
      this.callbacks.onError(this.callbacks.translate('live.error.alreadyActive'));
      return;
    }
    this.starting = true;
    this.mode = 'agent';
    this.agentRecording = false;
    this.agentInputDeviceId = options?.inputDeviceId;
    this.agentSeq = 0;
    this.earlyEvents = [];
    this.resetVoiceBargeIn();
    this.stopPlayback();
    this.setState('connecting');
    try {
      const started = await window.dive.agentStart(params);
      this.sessionId = started.sessionId;
      this.setState(started.state);
    } catch (error) {
      this.sessionId = null;
      this.starting = false;
      this.mode = 'idle';
      this.setState('idle');
      this.callbacks.onError(
        this.callbacks.translate('live.error.sessionFailed', {
          detail: this.callbacks.localizeError(error),
        }),
      );
      return;
    }
    this.starting = false;
    const buffered = this.earlyEvents;
    this.earlyEvents = [];
    for (const event of buffered) {
      this.handleEvent(event);
    }
    if (this.disposed || (this.state as LiveState) === 'closed') {
      await this.stop();
    }
  }

  async startRecording(): Promise<void> {
    if (this.disposed || this.mode !== 'agent' || !this.sessionId) {
      return;
    }
    if (this.agentRecording) {
      return;
    }
    this.stopPlayback();
    try {
      if (!this.capture) {
        await this.setupCapture(this.agentInputDeviceId);
      }
    } catch (error) {
      this.callbacks.onError(this.callbacks.localizeError(error));
      return;
    }
    if (this.disposed || this.mode !== 'agent' || !this.sessionId) {
      await this.cleanupLocalCapture();
      return;
    }
    this.agentSeq = 0;
    this.agentRecording = true;
    this.setState('listening');
  }

  async stopRecordingAndCommit(): Promise<void> {
    if (this.mode !== 'agent' || !this.agentRecording) {
      return;
    }
    const sessionId = this.sessionId;
    this.agentRecording = false;
    this.setState('transcribing');
    await this.cleanupLocalCapture();
    if (!sessionId || this.sessionId !== sessionId || this.disposed) {
      return;
    }
    void window.dive.agentAudioCommit(sessionId).catch((error) => {
      if (!this.disposed && this.sessionId === sessionId) {
        this.callbacks.onError(this.callbacks.localizeError(error));
        if (this.mode === 'agent' && this.state === 'transcribing') {
          this.setState('ready');
        }
      }
    });
  }

  async stop(): Promise<void> {
    const sessionId = this.sessionId;
    const mode = this.mode;
    this.starting = false;
    this.agentRecording = false;
    this.earlyEvents = [];
    this.stopPlayback();
    this.resetVoiceBargeIn();
    await this.cleanupLocalCapture();
    if (sessionId) {
      try {
        if (mode === 'agent') {
          await window.dive.agentStop(sessionId);
        } else {
          await window.dive.liveStop(sessionId);
        }
      } catch (error) {
        this.callbacks.onError(this.callbacks.localizeError(error));
      }
    }
    if (this.sessionId === sessionId) {
      this.sessionId = null;
    }
    this.mode = 'idle';
    this.setState('idle');
  }

  async interrupt(): Promise<void> {
    this.stopPlayback();
    this.bargeIn.resetCandidate();
    this.bargeInCooldownUntil = Date.now() + 600;
    const sessionId = this.sessionId;
    if (!sessionId) {
      return;
    }
    try {
      if (this.mode === 'agent') {
        await window.dive.agentInterrupt(sessionId);
      } else {
        await window.dive.liveInterrupt(sessionId);
      }
    } catch (error) {
      this.callbacks.onError(this.callbacks.localizeError(error));
    }
  }

  async sendText(text: string): Promise<void> {
    const sessionId = this.sessionId;
    const trimmed = text.trim();
    if (!sessionId || !trimmed) {
      return;
    }
    try {
      await window.dive.liveText(sessionId, trimmed);
    } catch (error) {
      this.callbacks.onError(this.callbacks.localizeError(error));
    }
  }

  dispose(): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;
    const sessionId = this.sessionId;
    const mode = this.mode;
    this.sessionId = null;
    this.acceptingFrames = false;
    this.agentRecording = false;
    this.stopPlayback();
    this.resetVoiceBargeIn();
    void this.cleanupLocalCapture().then(() => {
      if (sessionId) {
        return (mode === 'agent'
          ? window.dive.agentStop(sessionId)
          : window.dive.liveStop(sessionId)
        ).catch(() => undefined);
      }
      return undefined;
    });
    this.setState('closed');
  }

  handleEvent(event: LiveEvent): void {
    if (this.disposed) {
      return;
    }
    if (this.starting && !this.sessionId && event.sessionId) {
      this.earlyEvents.push(event);
      return;
    }
    if (event.sessionId && this.sessionId && event.sessionId !== this.sessionId) {
      return;
    }
    if (event.sessionId && !this.sessionId) {
      return;
    }

    if (event.type === 'output_audio' && event.pcm && !this.bargeInBusy) {
      this.playAudio(event.pcm, event.sampleRate ?? 24000);
    }
    if (event.type === 'approval_request') {
      this.approvalPending = true;
    } else if (event.type === 'tool_result') {
      this.approvalPending = false;
    } else if (event.type === 'turn_end' && isInterruptedTurnReason(event.reason)) {
      // Provider-side barge-in or a superseded turn: drop any locally buffered
      // TTS audio so it cannot keep playing over the user's new turn.
      this.stopPlayback();
    }
    if (event.type === 'state' && event.state) {
      this.setState(event.state);
    } else if (event.type === 'error') {
      this.callbacks.onError(
        this.callbacks.formatLiveError(event.code, event.message || event.error),
      );
    } else if (event.type === 'closed') {
      this.sessionId = null;
      this.mode = 'idle';
      this.agentRecording = false;
      this.stopPlayback();
      this.resetVoiceBargeIn();
      void this.cleanupLocalCapture();
      this.setState('idle');
    }
    this.callbacks.onEvent(event);
  }

  private async openMicrophone(inputDeviceId?: string): Promise<MediaStream> {
    const constraints: MediaTrackConstraints = {
      channelCount: 1,
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
    };
    const selected = inputDeviceId?.trim();
    if (!selected) {
      return navigator.mediaDevices.getUserMedia({ audio: constraints });
    }
    try {
      return await navigator.mediaDevices.getUserMedia({
        audio: { ...constraints, deviceId: { exact: selected } },
      });
    } catch (error) {
      const name =
        error && typeof error === 'object' && 'name' in error
          ? String((error as { name: unknown }).name)
          : '';
      if (name !== 'OverconstrainedError' && name !== 'NotFoundError') {
        throw error;
      }
      this.callbacks.onError(this.callbacks.translate('live.error.inputDeviceFallback'));
      return navigator.mediaDevices.getUserMedia({ audio: constraints });
    }
  }

  private async setupCapture(inputDeviceId?: string): Promise<void> {
    const stream = await this.openMicrophone(inputDeviceId);
    if (this.disposed || !this.sessionId) {
      for (const track of stream.getTracks()) {
        track.stop();
      }
      return;
    }

    let context: AudioContext;
    try {
      context = new AudioContext({ sampleRate: 16000 });
    } catch {
      context = new AudioContext();
    }
    try {
      if (context.state === 'suspended') {
        await context.resume().catch(() => undefined);
      }
      const workletUrl = new URL('worklets/pcm-worklet.js', window.location.href).href;
      await context.audioWorklet.addModule(workletUrl);
      if (this.disposed || !this.sessionId) {
        for (const track of stream.getTracks()) {
          track.stop();
        }
        await context.close().catch(() => undefined);
        return;
      }

      const source = context.createMediaStreamSource(stream);
      const node = new AudioWorkletNode(context, 'pcm-worklet', {
        numberOfInputs: 1,
        numberOfOutputs: 1,
        channelCount: 1,
        channelCountMode: 'explicit',
        processorOptions: { targetSampleRate: 16000 },
      });
      const gain = context.createGain();
      gain.gain.value = 0;

      const sessionId = this.sessionId;
      if (!sessionId) {
        for (const track of stream.getTracks()) {
          track.stop();
        }
        await context.close().catch(() => undefined);
        return;
      }
      node.port.onmessage = (event: MessageEvent) => {
        this.onFrame(sessionId, event.data as ArrayBuffer);
      };
      node.port.start();

      this.capture = { stream, context, source, node, gain };
      source.connect(node);
      node.connect(gain);
      gain.connect(context.destination);
      this.acceptingFrames = true;
    } catch (error) {
      for (const track of stream.getTracks()) {
        track.stop();
      }
      await context.close().catch(() => undefined);
      throw error;
    }
  }

  private onFrame(sessionId: string, data: ArrayBuffer): void {
    if (!this.acceptingFrames || this.sessionId !== sessionId) {
      return;
    }
    let bytes: Uint8Array;
    if (data instanceof ArrayBuffer) {
      bytes = new Uint8Array(data);
    } else if (ArrayBuffer.isView(data)) {
      const view = data as ArrayBufferView;
      bytes = new Uint8Array(view.buffer, view.byteOffset, view.byteLength);
    } else {
      return;
    }
    if (bytes.byteLength === 0) {
      return;
    }
    const nowMs = Date.now();
    if (this.mode === 'agent') {
      if (!this.agentRecording || this.sessionId !== sessionId) {
        return;
      }
      this.uploadAgentFrame(sessionId, bytes, nowMs);
      return;
    }
    if (this.bargeInBusy) {
      // Hold frames captured while the interrupt RPC is in flight so they are
      // flushed after response.cancel without racing the provider.
      this.bargeInQueue.push({ bytes: bytes.slice(), timestampMs: nowMs });
      if (this.bargeInQueue.length > 100) {
        this.bargeInQueue.shift();
      }
      return;
    }
    const playbackGate = nowMs < this.micGateUntil;
    if (playbackGate && this.approvalPending) {
      this.candidateFrames = [];
      this.bargeIn.resetCandidate();
      return;
    }
    const busyState =
      this.state === 'speaking' || this.state === 'acting' || this.state === 'thinking';
    // Keep the provider's server VAD from hearing ambient noise while a model
    // response or tool continuation is running. During thinking/acting any
    // uploaded frame can trigger a provider VAD speech_started, cancel the
    // tool continuation, and inject a phantom user turn. Monitor locally and
    // only flush the buffered speech after a real sustained barge-in.
    const workingGate = busyState && !this.approvalPending;
    const gateActive = playbackGate || workingGate;
    const monitorActive = gateActive;
    const micRms = pcm16Rms(bytes);
    if (!monitorActive) {
      this.updateAmbientNoise(micRms);
      this.bargeIn.process({ nowMs, micRms: 0, referenceRms: 0, active: false });
      this.uploadFrame(sessionId, bytes, nowMs);
      return;
    }
    const referenceRms = playbackGate ? this.currentPlaybackReferenceRms() : 0;
    const decision = this.bargeIn.process({
      nowMs,
      micRms,
      referenceRms,
      active: true,
      ambientRms: this.ambientRms,
      openMic: !playbackGate,
    });
    if (gateActive) {
      // Half-duplex guard: keep TTS echo and ambient noise out of the provider
      // stream, but watch the gated microphone for sustained user speech that
      // should barge in.
      if (!decision.speech) {
        this.candidateFrames = [];
        return;
      }
      this.candidateFrames.push({ bytes: bytes.slice(), timestampMs: nowMs });
      if (this.candidateFrames.length > 100) {
        this.candidateFrames.shift();
      }
      if (decision.triggered) {
        this.triggerGateBargeIn(sessionId);
      }
      return;
    }
  }

  private uploadAgentFrame(sessionId: string, bytes: Uint8Array, timestampMs: number): void {
    const seq = this.agentSeq++;
    const pcmBase64 = encodeBase64(bytes);
    const pending = window.dive
      .agentAudio(sessionId, seq, pcmBase64, 16000, timestampMs)
      .catch((error) => {
        if (this.mode === 'agent' && this.agentRecording && this.sessionId === sessionId) {
          this.callbacks.onError(this.callbacks.localizeError(error));
        }
      })
      .finally(() => {
        this.pendingAgentFrames.delete(pending);
      });
    this.pendingAgentFrames.add(pending);
  }

  private uploadFrame(sessionId: string, bytes: Uint8Array, timestampMs: number): void {
    const seq = this.seq++;
    const pcmBase64 = encodeBase64(bytes);
    const pending = window.dive
      .liveAudio(sessionId, seq, pcmBase64, 16000, timestampMs)
      .catch((error) => {
        if (this.acceptingFrames && this.sessionId === sessionId) {
          this.callbacks.onError(
            this.callbacks.translate('live.error.audioStreamFailed', {
              detail: this.callbacks.localizeError(error),
            }),
          );
          void this.stop();
        }
      })
      .finally(() => {
        this.pendingFrames.delete(pending);
      });
    this.pendingFrames.add(pending);
  }

  private triggerGateBargeIn(sessionId: string): void {
    if (this.bargeInBusy || this.disposed) {
      return;
    }
    this.bargeInBusy = true;
    const buffered = this.candidateFrames;
    this.candidateFrames = [];
    this.stopPlayback();
    this.bargeInCooldownUntil = Date.now() + 600;
    void this.finishGateBargeIn(sessionId, buffered);
  }

  private async finishGateBargeIn(
    sessionId: string,
    buffered: BufferedAudioFrame[],
  ): Promise<void> {
    try {
      await this.interrupt();
    } finally {
      if (!this.disposed && this.sessionId === sessionId) {
        const queued = this.bargeInQueue;
        this.bargeInQueue = [];
        for (const frame of [...buffered, ...queued]) {
          if (this.disposed || this.sessionId !== sessionId) {
            break;
          }
          this.uploadFrame(sessionId, frame.bytes, frame.timestampMs);
        }
      } else {
        this.bargeInQueue = [];
      }
      this.bargeInBusy = false;
      this.bargeIn.resetCandidate();
    }
  }

  private currentPlaybackReferenceRms(): number {
    const playback = this.playback;
    if (!playback || playback.context.state === 'closed') {
      return 0;
    }
    return recentPlaybackRms(playback.envelope, playback.context.currentTime);
  }

  // Track background mic noise while frames are streamed normally. Drops
  // quickly so the tail of a user utterance does not leave the floor high;
  // rises very slowly so short speech or keyboard bursts do not inflate it.
  private updateAmbientNoise(micRms: number): void {
    if (!Number.isFinite(micRms) || micRms <= 0) {
      return;
    }
    if (this.ambientRms <= 0) {
      this.ambientRms = micRms;
      return;
    }
    const alpha = micRms < this.ambientRms ? 0.25 : 0.002;
    this.ambientRms += (micRms - this.ambientRms) * alpha;
  }

  private resetVoiceBargeIn(): void {
    this.candidateFrames = [];
    this.bargeInQueue = [];
    this.bargeInBusy = false;
    this.bargeInCooldownUntil = 0;
    this.ambientRms = 0;
    this.approvalPending = false;
    this.bargeIn.reset();
  }

  private async cleanupLocalCapture(): Promise<void> {
    this.acceptingFrames = false;
    const capture = this.capture;
    this.capture = null;
    if (capture) {
      try {
        capture.node.port.onmessage = null;
        capture.source.disconnect();
        capture.node.disconnect();
        capture.gain.disconnect();
      } catch {
        // ignore disconnect errors
      }
      for (const track of capture.stream.getTracks()) {
        track.stop();
      }
      await capture.context.close().catch(() => undefined);
    }
    if (this.pendingFrames.size > 0) {
      await Promise.allSettled([...this.pendingFrames]);
      this.pendingFrames.clear();
    }
    if (this.pendingAgentFrames.size > 0) {
      await Promise.allSettled([...this.pendingAgentFrames]);
      this.pendingAgentFrames.clear();
    }
  }

  private ensurePlayback(): PlaybackResources | null {
    if (this.playback && this.playback.context.state !== 'closed') {
      return this.playback;
    }
    try {
      const context = new AudioContext();
      const playback: PlaybackResources = {
        context,
        sources: new Set<AudioBufferSourceNode>(),
        nextStartTime: 0,
        envelope: [],
      };
      this.playback = playback;
      return playback;
    } catch {
      return null;
    }
  }

  private playAudio(pcmBase64: string, sampleRate: number): void {
    const samples = decodePcm16Base64(pcmBase64);
    if (!samples) {
      return;
    }
    const playback = this.ensurePlayback();
    if (!playback) {
      return;
    }
    try {
      if (playback.context.state === 'suspended') {
        void playback.context.resume().catch(() => undefined);
      }
      const rate = Number.isFinite(sampleRate) && sampleRate > 0 ? Math.round(sampleRate) : 24000;
      const buffer = playback.context.createBuffer(1, samples.length, rate);
      buffer.getChannelData(0).set(samples);
      const source = playback.context.createBufferSource();
      source.buffer = buffer;
      source.connect(playback.context.destination);
      const now = playback.context.currentTime;
      if (playback.nextStartTime < now + 0.02) {
        playback.nextStartTime = now + 0.04;
      }
      const startAt = playback.nextStartTime;
      source.start(startAt);
      playback.nextStartTime = startAt + buffer.duration;
      playback.envelope.push(...buildPlaybackEnvelope(samples, rate, startAt));
      const cutoff = playback.context.currentTime - 1;
      while (playback.envelope.length > 0 && playback.envelope[0].endSec < cutoff) {
        playback.envelope.shift();
      }
      const remainingMs = Math.max(0, playback.nextStartTime - playback.context.currentTime) * 1000;
      this.micGateUntil = Math.max(this.micGateUntil, Date.now() + remainingMs + 250);
      playback.sources.add(source);
      source.onended = () => {
        playback.sources.delete(source);
      };
    } catch {
      // Audio playback is best-effort; the text transcript still updates.
    }
  }

  private stopPlayback(): void {
    this.micGateUntil = 0;
    this.candidateFrames = [];
    this.bargeIn.endPlayback();
    const playback = this.playback;
    this.playback = null;
    if (!playback) {
      return;
    }
    for (const source of playback.sources) {
      try {
        source.onended = null;
        source.stop();
      } catch {
        // ignore stop errors
      }
    }
    playback.sources.clear();
    try {
      void playback.context.close().catch(() => undefined);
    } catch {
      // ignore close errors
    }
  }

  private setState(state: LiveState): void {
    if (this.state === state) {
      return;
    }
    this.state = state;
    if (state === 'listening' || state === 'ready') {
      this.approvalPending = false;
      this.bargeIn.resetCandidate();
    } else if (state === 'idle' || state === 'closed') {
      this.resetVoiceBargeIn();
    }
    this.callbacks.onState(state);
  }
}
