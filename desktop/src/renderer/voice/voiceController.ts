import type { VoiceEvent, VoiceState } from '../../shared/rpc';

export interface VoiceControllerCallbacks {
  onState(state: VoiceState): void;
  onTranscript(text: string, event: VoiceEvent): void;
  onError(message: string, code?: string): void;
}

interface CaptureResources {
  stream: MediaStream;
  context: AudioContext;
  source: MediaStreamAudioSourceNode;
  node: AudioWorkletNode;
  gain: GainNode;
}

function errorMessage(error: unknown): string {
  if (error instanceof Error) {
    return error.message;
  }
  return String(error);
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

export class VoiceController {
  private state: VoiceState = 'idle';
  private sessionId: string | null = null;
  private capture: CaptureResources | null = null;
  private starting = false;
  private pendingStop = false;
  private pendingCancel = false;
  private seq = 0;
  private acceptingFrames = false;
  private pendingFrames = new Set<Promise<unknown>>();
  private disposed = false;

  constructor(private readonly callbacks: VoiceControllerCallbacks) {}

  get currentState(): VoiceState {
    return this.state;
  }

  async start(): Promise<void> {
    if (this.disposed) {
      return;
    }
    if (this.starting || this.state !== 'idle') {
      this.callbacks.onError('Voice capture is already active');
      return;
    }
    this.starting = true;
    this.pendingStop = false;
    this.pendingCancel = false;
    this.seq = 0;
    this.setState('listening');

    try {
      await this.setupCapture();
    } catch (error) {
      await this.cleanupLocalCapture();
      const sessionId = this.sessionId;
      this.sessionId = null;
      if (sessionId) {
        await window.dive.voiceCancel(sessionId).catch(() => undefined);
      }
      this.starting = false;
      const canceled = this.pendingCancel;
      this.pendingStop = false;
      this.pendingCancel = false;
      this.setState('idle');
      if (!canceled) {
        this.callbacks.onError(`Microphone unavailable: ${errorMessage(error)}`);
      }
      return;
    }

    this.starting = false;
    if (this.pendingCancel) {
      this.pendingCancel = false;
      this.pendingStop = false;
      await this.cancel();
      return;
    }
    if (this.pendingStop) {
      this.pendingStop = false;
      await this.stop();
    }
  }

  async stop(): Promise<void> {
    if (this.starting) {
      this.pendingStop = true;
      return;
    }
    if (this.state !== 'listening' || !this.sessionId) {
      return;
    }
    const sessionId = this.sessionId;
    await this.cleanupLocalCapture();
    this.setState('processing');
    try {
      await window.dive.voiceStop(sessionId);
    } catch (error) {
      if (this.sessionId === sessionId) {
        this.sessionId = null;
      }
      this.setState('idle');
      this.callbacks.onError(errorMessage(error));
    }
  }

  async cancel(): Promise<void> {
    if (this.starting) {
      this.pendingCancel = true;
      this.pendingStop = false;
      return;
    }
    const sessionId = this.sessionId;
    this.sessionId = null;
    await this.cleanupLocalCapture();
    if (sessionId) {
      await window.dive.voiceCancel(sessionId).catch(() => undefined);
    }
    this.setState('idle');
  }

  dispose(): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;
    const sessionId = this.sessionId;
    this.sessionId = null;
    void this.cleanupLocalCapture().then(() => {
      if (sessionId) {
        return window.dive.voiceCancel(sessionId).catch(() => undefined);
      }
      return undefined;
    });
    this.setState('idle');
  }

  handleEvent(event: VoiceEvent): void {
    if (this.disposed) {
      return;
    }
    if (event.sessionId && event.sessionId !== this.sessionId) {
      return;
    }

    if (event.type === 'voice_transcript') {
      if (event.final && event.text) {
        this.callbacks.onTranscript(event.text, event);
      }
      return;
    }

    if (event.type === 'voice_error') {
      this.callbacks.onError(event.message || 'Voice capture failed', event.code);
      if (this.capture) {
        void this.cleanupLocalCapture();
      }
      return;
    }

    if (event.type === 'voice_state') {
      if (event.state === 'processing') {
        this.setState('processing');
      } else if (event.state === 'idle') {
        void this.cleanupLocalCapture();
        this.sessionId = null;
        this.setState('idle');
      }
    }
  }

  private async setupCapture(): Promise<void> {
    const started = await window.dive.voiceStart(16000, 1, 'pcm16');
    this.sessionId = started.sessionId;
    if (this.pendingCancel || this.disposed) {
      return;
    }

    const stream = await navigator.mediaDevices.getUserMedia({
      audio: {
        channelCount: 1,
        echoCancellation: false,
        noiseSuppression: false,
        autoGainControl: false,
      },
    });
    if (this.pendingCancel || this.disposed) {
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
      if (this.pendingCancel || this.disposed) {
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
    const seq = this.seq++;
    const pcmBase64 = encodeBase64(bytes);
    const pending = window.dive
      .voicePcm(sessionId, seq, pcmBase64)
      .catch((error) => {
        if (this.acceptingFrames && this.sessionId === sessionId) {
          this.callbacks.onError(`Voice stream failed: ${errorMessage(error)}`);
          void this.cancel();
        }
      })
      .finally(() => {
        this.pendingFrames.delete(pending);
      });
    this.pendingFrames.add(pending);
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
  }

  private setState(state: VoiceState): void {
    if (this.state === state) {
      return;
    }
    this.state = state;
    this.callbacks.onState(state);
  }
}
