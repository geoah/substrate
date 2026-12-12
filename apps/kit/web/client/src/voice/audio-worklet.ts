const WORKLET_CODE = `
class VoiceProcessor extends AudioWorkletProcessor {
  constructor() {
    super();
    this.targetInRate = 16000;
    this.sourceOutRate = 24000;
    this.muted = false;
    this.capPos = 0;
    this.capPrev = 0;
    this.capBuf = new Int16Array(320);
    this.capOff = 0;
    this.ringCap = 24000 * 6;
    this.ring = new Float32Array(this.ringCap);
    this.ringR = 0;
    this.ringW = 0;
    this.ringCount = 0;
    this.playPos = 0;
    this.playedSamples = 0;
    this.epoch = 1;
    this.tick = 0;
    this.port.onmessage = (e) => {
      const m = e.data;
      if (!m || typeof m !== 'object') return;
      if (m.type === 'mute') this.muted = Boolean(m.muted);
      else if (m.type === 'flush') {
        this.ringR = 0;
        this.ringW = 0;
        this.ringCount = 0;
        this.playPos = 0;
        this.playedSamples = 0;
        if (typeof m.epoch === 'number') this.epoch = m.epoch;
      } else if (m.type === 'enqueue') {
        if (typeof m.epoch === 'number' && m.epoch < this.epoch) return;
        if (this.ringCount === 0) this.playedSamples = 0;
        const pcm = m.pcm;
        if (!(pcm instanceof Int16Array)) return;
        for (let i = 0; i < pcm.length; i++) {
          if (this.ringCount >= this.ringCap) {
            this.ringR = (this.ringR + 1) % this.ringCap;
            this.ringCount--;
          }
          this.ring[this.ringW] = pcm[i] / 32768.0;
          this.ringW = (this.ringW + 1) % this.ringCap;
          this.ringCount++;
        }
      }
    };
  }
  process(inputs, outputs) {
    const input = inputs[0] && inputs[0][0];
    const output = outputs[0] && outputs[0][0];
    const hw = sampleRate || 48000;
    let capE = 0;
    if (input && input.length > 0 && !this.muted) {
      const step = hw / this.targetInRate;
      while (this.capPos < input.length) {
        const idx = Math.floor(this.capPos);
        const frac = this.capPos - idx;
        const s0 = idx === 0 ? this.capPrev : input[idx - 1];
        const s1 = input[idx];
        const val = Math.max(-1, Math.min(1, s0 + (s1 - s0) * frac));
        capE += val * val;
        this.capBuf[this.capOff++] = val < 0 ? Math.round(val * 32768) : Math.round(val * 32767);
        if (this.capOff >= this.capBuf.length) {
          const copy = new Int16Array(this.capBuf);
          this.port.postMessage({ type: 'pcm', buffer: copy.buffer }, [copy.buffer]);
          this.capOff = 0;
        }
        this.capPos += step;
      }
      this.capPrev = input[input.length - 1];
      this.capPos -= input.length;
    } else if (this.muted) {
      this.capOff = 0;
    }
    let playE = 0;
    const playing = this.ringCount > 0;
    if (output && output.length > 0) {
      const step = this.sourceOutRate / hw;
      for (let i = 0; i < output.length; i++) {
        if (this.ringCount <= 0) {
          output[i] = 0;
          continue;
        }
        const cur = this.ringR;
        const nxt = this.ringCount > 1 ? (this.ringR + 1) % this.ringCap : cur;
        const val = this.ring[cur] + (this.ring[nxt] - this.ring[cur]) * this.playPos;
        output[i] = val;
        playE += val * val;
        this.playPos += step;
        while (this.playPos >= 1 && this.ringCount > 0) {
          this.ringR = (this.ringR + 1) % this.ringCap;
          this.ringCount--;
          this.playedSamples++;
          this.playPos -= 1;
        }
      }
    }
    if (++this.tick >= 3) {
      this.tick = 0;
      this.port.postMessage({
        type: 'levels',
        epoch: this.epoch,
        captureRms: input && input.length > 0 ? Math.sqrt(capE / Math.max(1, input.length)) : 0,
        playbackRms: output && output.length > 0 ? Math.sqrt(playE / Math.max(1, output.length)) : 0,
        playedMs: Math.round((this.playedSamples * 1000) / this.sourceOutRate),
        playing,
      });
    }
    return true;
  }
}
registerProcessor('substrate-voice', VoiceProcessor);
`

export interface AudioHandle {
  enqueuePCM16: (pcm: Uint8Array, epoch: number) => void
  flushPlayback: (nextEpoch: number) => void
  setMuted: (muted: boolean) => void
  stop: () => Promise<void>
}

export async function openVoiceAudio(callbacks: {
  onCapturePCM: (pcm: Uint8Array) => void
  onLevels: (l: {
    epoch: number
    captureRms: number
    playbackRms: number
    playedMs: number
    playing: boolean
  }) => void
}): Promise<AudioHandle> {
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: {
      channelCount: 1,
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
    },
  })
  let context: AudioContext | undefined
  try {
    const ctx = new window.AudioContext()
    context = ctx
    if (ctx.state === "suspended") {
      await ctx.resume()
    }
    const blob = new Blob([WORKLET_CODE], { type: "application/javascript" })
    const moduleURL = URL.createObjectURL(blob)
    try {
      await ctx.audioWorklet.addModule(moduleURL)
    } finally {
      URL.revokeObjectURL(moduleURL)
    }
    const source = ctx.createMediaStreamSource(stream)
    const node = new AudioWorkletNode(ctx, "substrate-voice", {
      numberOfInputs: 1,
      numberOfOutputs: 1,
      outputChannelCount: [1],
    })
    node.port.onmessage = (e: MessageEvent<unknown>) => {
      const m = e.data as
        | { type: "pcm"; buffer: ArrayBuffer }
        | {
            type: "levels"
            epoch: number
            captureRms: number
            playbackRms: number
            playedMs: number
            playing: boolean
          }
        | null
      if (!m || typeof m !== "object") return
      if (m.type === "pcm") {
        callbacks.onCapturePCM(new Uint8Array(m.buffer))
      } else if (m.type === "levels") {
        callbacks.onLevels(m)
      }
    }
    source.connect(node)
    node.connect(ctx.destination)
    return {
      enqueuePCM16(pcm, epoch) {
        const copy = new Uint8Array(pcm)
        const int16 = new Int16Array(
          copy.buffer,
          copy.byteOffset,
          Math.floor(copy.byteLength / 2)
        )
        node.port.postMessage({ type: "enqueue", pcm: int16, epoch }, [
          int16.buffer,
        ])
      },
      flushPlayback(nextEpoch) {
        node.port.postMessage({ type: "flush", epoch: nextEpoch })
      },
      setMuted(muted) {
        node.port.postMessage({ type: "mute", muted })
      },
      async stop() {
        node.port.onmessage = null
        for (const t of stream.getTracks()) t.stop()
        node.disconnect()
        source.disconnect()
        await ctx.close()
      },
    }
  } catch (error) {
    for (const track of stream.getTracks()) track.stop()
    await context?.close().catch(() => {})
    throw error
  }
}
