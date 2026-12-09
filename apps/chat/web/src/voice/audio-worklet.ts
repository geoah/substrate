export interface WorkletLevelEvent {
  captureRms: number
  playbackRms: number
  playedMs: number
  playing: boolean
}

const WORKLET_SOURCE = `
class SubstrateVoiceProcessor extends AudioWorkletProcessor {
  constructor(options) {
    super();
    const opts = (options && options.processorOptions) || {};
    this.targetInRate = opts.targetInRate || 16000;
    this.sourceOutRate = opts.sourceOutRate || 24000;
    this.muted = false;
    this.captureResamplePos = 0;
    this.capturePrevSample = 0;
    this.captureBuf = new Int16Array(320); // 20ms at 16kHz
    this.captureOffset = 0;

    // ~6s ring buffer at 24kHz mono float32
    this.ringCapacity = 24000 * 6;
    this.ring = new Float32Array(this.ringCapacity);
    this.ringRead = 0;
    this.ringWrite = 0;
    this.ringCount = 0;
    this.playResamplePos = 0;
    this.playedSourceSamples = 0;
    this.currentEpoch = 1;
    this.levelTick = 0;

    this.port.onmessage = (event) => {
      const msg = event.data;
      if (!msg || typeof msg !== 'object') return;
      if (msg.type === 'mute') {
        this.muted = Boolean(msg.muted);
      } else if (msg.type === 'flush') {
        this.ringRead = 0;
        this.ringWrite = 0;
        this.ringCount = 0;
        this.playResamplePos = 0;
        this.playedSourceSamples = 0;
        if (typeof msg.epoch === 'number') {
          this.currentEpoch = msg.epoch;
        }
      } else if (msg.type === 'enqueue') {
        if (typeof msg.epoch === 'number' && msg.epoch < this.currentEpoch) {
          return;
        }
        const pcm = msg.pcm;
        if (!(pcm instanceof Int16Array)) return;
        for (let i = 0; i < pcm.length; i++) {
          if (this.ringCount >= this.ringCapacity) {
            this.ringRead = (this.ringRead + 1) % this.ringCapacity;
            this.ringCount--;
          }
          this.ring[this.ringWrite] = pcm[i] / 32768.0;
          this.ringWrite = (this.ringWrite + 1) % this.ringCapacity;
          this.ringCount++;
        }
      }
    };
  }

  process(inputs, outputs) {
    const input = inputs[0] && inputs[0][0];
    const output = outputs[0] && outputs[0][0];
    const hwRate = sampleRate || 48000;

    let capEnergy = 0;
    if (input && input.length > 0 && !this.muted) {
      const step = hwRate / this.targetInRate;
      while (this.captureResamplePos < input.length) {
        const idx = Math.floor(this.captureResamplePos);
        const frac = this.captureResamplePos - idx;
        const s0 = idx === 0 ? this.capturePrevSample : input[idx - 1];
        const s1 = input[idx];
        const interp = s0 + (s1 - s0) * frac;
        const clamped = Math.max(-1, Math.min(1, interp));
        capEnergy += clamped * clamped;
        this.captureBuf[this.captureOffset++] =
          clamped < 0 ? Math.round(clamped * 32768) : Math.round(clamped * 32767);
        if (this.captureOffset >= this.captureBuf.length) {
          const outCopy = new Int16Array(this.captureBuf);
          this.port.postMessage({ type: 'pcm', buffer: outCopy.buffer }, [outCopy.buffer]);
          this.captureOffset = 0;
        }
        this.captureResamplePos += step;
      }
      this.capturePrevSample = input[input.length - 1];
      this.captureResamplePos -= input.length;
    } else if (this.captureOffset > 0 && this.muted) {
      this.captureOffset = 0;
    }

    let playEnergy = 0;
    const playing = this.ringCount > 0;
    if (output && output.length > 0) {
      const step = this.sourceOutRate / hwRate;
      for (let i = 0; i < output.length; i++) {
        if (this.ringCount <= 0) {
          output[i] = 0;
          continue;
        }
        const curIdx = this.ringRead;
        const nextIdx = this.ringCount > 1 ? (this.ringRead + 1) % this.ringCapacity : curIdx;
        const frac = this.playResamplePos;
        const val = this.ring[curIdx] + (this.ring[nextIdx] - this.ring[curIdx]) * frac;
        output[i] = val;
        playEnergy += val * val;
        this.playResamplePos += step;
        while (this.playResamplePos >= 1 && this.ringCount > 0) {
          this.ringRead = (this.ringRead + 1) % this.ringCapacity;
          this.ringCount--;
          this.playedSourceSamples++;
          this.playResamplePos -= 1;
        }
      }
    }

    this.levelTick++;
    if (this.levelTick >= 3) {
      this.levelTick = 0;
      const capRms = input && input.length > 0 ? Math.sqrt(capEnergy / Math.max(1, input.length)) : 0;
      const playRms = output && output.length > 0 ? Math.sqrt(playEnergy / Math.max(1, output.length)) : 0;
      this.port.postMessage({
        type: 'levels',
        captureRms: capRms,
        playbackRms: playRms,
        playedMs: Math.round((this.playedSourceSamples * 1000) / this.sourceOutRate),
        playing,
      });
    }
    return true;
  }
}

registerProcessor('substrate-voice-processor', SubstrateVoiceProcessor);
`

export async function createVoiceAudioEngine(callbacks: {
  onCapturePCM: (pcm: Uint8Array) => void
  onLevels: (levels: WorkletLevelEvent) => void
}): Promise<{
  enqueuePCM16: (pcmBytes: Uint8Array, epoch: number) => void
  flushPlayback: (nextEpoch: number) => void
  setMuted: (muted: boolean) => void
  stop: () => Promise<void>
}> {
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: {
      channelCount: 1,
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
    },
  })

  const AudioCtx = window.AudioContext
  const ctx = new AudioCtx()
  if (ctx.state === "suspended") {
    await ctx.resume()
  }

  const blob = new Blob([WORKLET_SOURCE], { type: "application/javascript" })
  const moduleURL = URL.createObjectURL(blob)
  try {
    await ctx.audioWorklet.addModule(moduleURL)
  } finally {
    URL.revokeObjectURL(moduleURL)
  }

  const source = ctx.createMediaStreamSource(stream)
  const node = new AudioWorkletNode(ctx, "substrate-voice-processor", {
    numberOfInputs: 1,
    numberOfOutputs: 1,
    outputChannelCount: [1],
    processorOptions: {
      targetInRate: 16000,
      sourceOutRate: 24000,
    },
  })

  node.port.onmessage = (event: MessageEvent<unknown>) => {
    const data = event.data as
      | { type: "pcm"; buffer: ArrayBuffer }
      | ({ type: "levels" } & WorkletLevelEvent)
      | null
    if (!data || typeof data !== "object") return
    if (data.type === "pcm") {
      callbacks.onCapturePCM(new Uint8Array(data.buffer))
    } else if (data.type === "levels") {
      callbacks.onLevels({
        captureRms: data.captureRms,
        playbackRms: data.playbackRms,
        playedMs: data.playedMs,
        playing: data.playing,
      })
    }
  }

  source.connect(node)
  node.connect(ctx.destination)

  return {
    enqueuePCM16(pcmBytes: Uint8Array, epoch: number) {
      const aligned = new Uint8Array(pcmBytes)
      const int16 = new Int16Array(
        aligned.buffer,
        aligned.byteOffset,
        Math.floor(aligned.byteLength / 2)
      )
      node.port.postMessage({ type: "enqueue", pcm: int16, epoch }, [
        int16.buffer,
      ])
    },
    flushPlayback(nextEpoch: number) {
      node.port.postMessage({ type: "flush", epoch: nextEpoch })
    },
    setMuted(muted: boolean) {
      node.port.postMessage({ type: "mute", muted })
    },
    async stop() {
      node.disconnect()
      source.disconnect()
      for (const tr of stream.getTracks()) {
        tr.stop()
      }
      await ctx.close()
    },
  }
}
