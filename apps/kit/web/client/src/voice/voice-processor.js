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
    // A provider sends an answer faster than it is spoken. What waits here
    // is all there is of it, so there has to be room for a long one.
    this.ringCap = 24000 * 120;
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
