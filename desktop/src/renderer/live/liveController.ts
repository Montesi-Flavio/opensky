import type { LiveEvent, LiveStartParams, LiveState } from '../../shared/rpc';

export interface LiveControllerCallbacks {
  onState(state: LiveState): void;
  onEvent(event: LiveEvent): void;
  onError(message: string): void;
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

/**
 * Renderer-side controller for a unified Live session. It opens the session
 * through the sidecar RPC, streams 16 kHz PCM16 microphone frames via the
 * AudioWorklet and forwards normalized live events to the UI.
 */
export class LiveController {
  private state: LiveState = 'idle';
  private sessionId: string | null = null;
  private capture: CaptureResources | null = null;
  private starting = false;
  private acceptingFrames = false;
  private seq = 0;
  private pendingFrames = new Set<Promise<unknown>>();
  private earlyEvents: LiveEvent[] = [];
  private disposed = false;

  constructor(private readonly callbacks: LiveControllerCallbacks) {}

  get currentState(): LiveState {
    return this.state;
  }

  get activeSessionId(): string | null {
    return this.sessionId;
  }

  async start(params: LiveStartParams): Promise<void> {
    if (this.disposed) {
      return;
    }
    if (this.starting || this.state !== 'idle') {
      this.callbacks.onError('Live session is already active');
      return;
    }
    this.starting = true;
    this.seq = 0;
    this.earlyEvents = [];
    this.setState('connecting');

    try {
      const started = await window.dive.liveStart(params);
      this.sessionId = started.sessionId;
      this.setState(started.state);
      await this.setupCapture();
    } catch (error) {
      const sessionId = this.sessionId;
      this.sessionId = null;
      this.starting = false;
      await this.cleanupLocalCapture();
      if (sessionId) {
        await window.dive.liveStop(sessionId).catch(() => undefined);
      }
      this.setState('idle');
      this.callbacks.onError(`Live session failed: ${errorMessage(error)}`);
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

  async stop(): Promise<void> {
    const sessionId = this.sessionId;
    this.starting = false;
    this.earlyEvents = [];
    await this.cleanupLocalCapture();
    if (sessionId) {
      try {
        await window.dive.liveStop(sessionId);
      } catch (error) {
        this.callbacks.onError(errorMessage(error));
      }
    }
    if (this.sessionId === sessionId) {
      this.sessionId = null;
    }
    this.setState('idle');
  }

  async interrupt(): Promise<void> {
    const sessionId = this.sessionId;
    if (!sessionId) {
      return;
    }
    try {
      await window.dive.liveInterrupt(sessionId);
    } catch (error) {
      this.callbacks.onError(errorMessage(error));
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
      this.callbacks.onError(errorMessage(error));
    }
  }

  dispose(): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;
    const sessionId = this.sessionId;
    this.sessionId = null;
    this.acceptingFrames = false;
    void this.cleanupLocalCapture().then(() => {
      if (sessionId) {
        return window.dive.liveStop(sessionId).catch(() => undefined);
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

    if (event.type === 'state' && event.state) {
      this.setState(event.state);
    } else if (event.type === 'error') {
      this.callbacks.onError(event.message || event.error || 'Live session failed');
    } else if (event.type === 'closed') {
      this.sessionId = null;
      void this.cleanupLocalCapture();
      this.setState('idle');
    }
    this.callbacks.onEvent(event);
  }

  private async setupCapture(): Promise<void> {
    const stream = await navigator.mediaDevices.getUserMedia({
      audio: {
        channelCount: 1,
        echoCancellation: true,
        noiseSuppression: true,
        autoGainControl: true,
      },
    });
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
    const seq = this.seq++;
    const pcmBase64 = encodeBase64(bytes);
    const timestampMs = Date.now();
    const pending = window.dive
      .liveAudio(sessionId, seq, pcmBase64, 16000, timestampMs)
      .catch((error) => {
        if (this.acceptingFrames && this.sessionId === sessionId) {
          this.callbacks.onError(`Live audio stream failed: ${errorMessage(error)}`);
          void this.stop();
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

  private setState(state: LiveState): void {
    if (this.state === state) {
      return;
    }
    this.state = state;
    this.callbacks.onState(state);
  }
}
