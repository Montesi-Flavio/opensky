// AudioWorklet processor that emits 20 ms mono PCM16 frames at 16 kHz.
// The AudioContext is normally created at 16 kHz, but this processor falls back
// to nearest-neighbour downsampling if the browser keeps another rate.
class PCMWorkletProcessor extends AudioWorkletProcessor {
  constructor(options) {
    super();
    const processorOptions = (options && options.processorOptions) || {};
    this.targetRate = processorOptions.targetSampleRate || 16000;
    this.sourceRate = sampleRate;
    this.frameSamples = Math.max(1, Math.round(this.targetRate * 0.02));
    this.frame = new Int16Array(this.frameSamples);
    this.frameIndex = 0;
    this.resampleAccum = 0;
  }

  pushSample(sample) {
    let clamped = sample;
    if (!Number.isFinite(clamped)) {
      clamped = 0;
    } else if (clamped > 1) {
      clamped = 1;
    } else if (clamped < -1) {
      clamped = -1;
    }
    this.frame[this.frameIndex++] =
      clamped < 0 ? Math.round(clamped * 32768) : Math.round(clamped * 32767);
    if (this.frameIndex >= this.frameSamples) {
      const completed = this.frame;
      this.frame = new Int16Array(this.frameSamples);
      this.frameIndex = 0;
      this.port.postMessage(completed.buffer, [completed.buffer]);
    }
  }

  process(inputs) {
    const input = inputs[0];
    if (!input || input.length === 0) {
      return true;
    }
    const channels = input.length;
    const frames = input[0].length;
    const ratio = this.sourceRate / this.targetRate;

    if (Math.abs(ratio - 1) < 1e-6) {
      for (let i = 0; i < frames; i++) {
        let sample = input[0][i];
        if (channels > 1) {
          let sum = sample;
          for (let channel = 1; channel < channels; channel++) {
            sum += input[channel][i];
          }
          sample = sum / channels;
        }
        this.pushSample(sample);
      }
      return true;
    }

    for (let i = 0; i < frames; i++) {
      this.resampleAccum += this.targetRate;
      if (this.resampleAccum >= this.sourceRate) {
        this.resampleAccum -= this.sourceRate;
        let sample = input[0][i];
        if (channels > 1) {
          let sum = sample;
          for (let channel = 1; channel < channels; channel++) {
            sum += input[channel][i];
          }
          sample = sum / channels;
        }
        this.pushSample(sample);
      }
    }
    return true;
  }
}

registerProcessor('pcm-worklet', PCMWorkletProcessor);
