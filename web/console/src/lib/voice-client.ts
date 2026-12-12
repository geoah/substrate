import { API_BASE } from "@/lib/api/http"
import { getToken } from "@/lib/api/session"

export const FRAME_KIND_PCM16 = 0x01
export const FRAME_KIND_ADPCM = 0x02
const HEADER_LEN = 5

export interface ConsoleVoiceAgentCapability {
  agent: string
  name: string
  provider: string
  wire?: string
  model: string
  voice: string
  mode: string
  source: string
  ready: boolean
  problem?: string
  idleTimeoutSeconds: number
  maxSessionSeconds: number
  proactive: boolean
  storeAudio: boolean
}

export interface ConsoleVoicePendingApproval {
  id: string
  kind: string
  version: number
  threadId: string
  tool?: string
  summary: string
}

export interface ConsoleVoiceTranscriptItem {
  id: string
  role: "user" | "assistant" | "system"
  text: string
  final: boolean
  messageId?: string
  interrupted?: boolean
  spokenMs?: number
}

export type ConsoleVoicePhase =
  | "idle"
  | "connecting"
  | "listening"
  | "thinking"
  | "working"
  | "speaking"
  | "approval"
  | "error"

export interface ConsoleVoiceSnapshot {
  phase: ConsoleVoicePhase
  muted: boolean
  epoch: number
  playedMs: number
  audioLevel: number
  threadId?: string
  sessionId?: string
  agent?: string
  voice?: string
  resumed: boolean
  mossSummary?: string
  mossTools: { tool: string; state: string; ok?: boolean }[]
  pendingApprovals: ConsoleVoicePendingApproval[]
  transcript: ConsoleVoiceTranscriptItem[]
  error?: string
}

export function encodeConsoleVoiceFrame(
  codec: number,
  epoch: number,
  payload: Uint8Array
): Uint8Array<ArrayBuffer> {
  const buf = new ArrayBuffer(HEADER_LEN + payload.byteLength)
  const out = new Uint8Array(buf)
  const view = new DataView(buf)
  view.setUint8(0, codec & 0xff)
  view.setUint32(1, epoch >>> 0, false)
  out.set(payload, HEADER_LEN)
  return out
}

export function decodeConsoleVoiceFrame(raw: ArrayBuffer | Uint8Array): {
  codec: number
  epoch: number
  payload: Uint8Array
} {
  const bytes = raw instanceof Uint8Array ? raw : new Uint8Array(raw)
  if (bytes.byteLength < HEADER_LEN) {
    throw new Error(`Binary frame too short: ${bytes.byteLength}`)
  }
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  const codec = view.getUint8(0)
  if (codec !== FRAME_KIND_PCM16 && codec !== FRAME_KIND_ADPCM) {
    throw new Error(`Unsupported binary codec: 0x${codec.toString(16)}`)
  }
  return {
    codec,
    epoch: view.getUint32(1, false),
    payload: bytes.subarray(HEADER_LEN),
  }
}

export async function fetchConsoleVoiceCapabilities(
  fetchImpl: typeof fetch = (...a) => globalThis.fetch(...a),
  token: string | null = getToken()
): Promise<ConsoleVoiceAgentCapability[]> {
  if (!token) throw new Error("Not signed in")
  const res = await fetchImpl(`${API_BASE}/voice`, {
    headers: { Authorization: `Bearer ${token}` },
  })
  if (!res.ok) {
    throw new Error(`Voice capabilities failed: ${res.status}`)
  }
  const body = (await res.json()) as { agents?: ConsoleVoiceAgentCapability[] }
  return body.agents ?? []
}

const WORKLET_CODE = `
class ConsoleVoiceProcessor extends AudioWorkletProcessor {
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
        captureRms: input && input.length > 0 ? Math.sqrt(capE / Math.max(1, input.length)) : 0,
        playbackRms: output && output.length > 0 ? Math.sqrt(playE / Math.max(1, output.length)) : 0,
        playedMs: Math.round((this.playedSamples * 1000) / this.sourceOutRate),
        playing,
      });
    }
    return true;
  }
}
registerProcessor('substrate-console-voice', ConsoleVoiceProcessor);
`

interface AudioHandle {
  enqueuePCM16: (pcm: Uint8Array, epoch: number) => void
  flushPlayback: (nextEpoch: number) => void
  setMuted: (muted: boolean) => void
  stop: () => Promise<void>
}

async function openConsoleAudio(callbacks: {
  onCapturePCM: (pcm: Uint8Array) => void
  onLevels: (l: {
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
    const node = new AudioWorkletNode(ctx, "substrate-console-voice", {
      numberOfInputs: 1,
      numberOfOutputs: 1,
      outputChannelCount: [1],
    })
    node.port.onmessage = (e: MessageEvent<unknown>) => {
      const m = e.data as
        | { type: "pcm"; buffer: ArrayBuffer }
        | {
            type: "levels"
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

export class ConsoleVoiceClient {
  private readonly opts: {
    agent: string
    threadId?: string
    newThread?: boolean
    token?: string
    origin?: string
    onStateChange: (snapshot: ConsoleVoiceSnapshot) => void
    fetchImpl?: typeof fetch
    webSocketFactory?: (url: string) => WebSocket
    audioFactory?: typeof openConsoleAudio
  }

  private ws: WebSocket | null = null
  private audio: AudioHandle | null = null
  private seq = 0
  private speechFrames = 0
  private playing = false
  private closed = false
  private generation = 0
  private snapshot: ConsoleVoiceSnapshot = {
    phase: "idle",
    muted: false,
    epoch: 1,
    playedMs: 0,
    audioLevel: 0,
    resumed: false,
    mossTools: [],
    pendingApprovals: [],
    transcript: [],
  }

  constructor(opts: ConsoleVoiceClient["opts"]) {
    this.opts = opts
  }

  async start(): Promise<void> {
    if (this.ws) return
    this.closed = false
    const attempt = ++this.generation
    this.speechFrames = 0
    this.playing = false
    this.update({
      phase: "connecting",
      error: undefined,
      epoch: 1,
      muted: false,
      playedMs: 0,
    })

    const token = this.opts.token ?? getToken()
    if (!token) {
      const err = new Error("Not signed in")
      this.update({ phase: "error", error: err.message })
      throw err
    }

    const fetchImpl = this.opts.fetchImpl ?? ((...a) => globalThis.fetch(...a))
    const wsFactory = this.opts.webSocketFactory ?? ((u) => new WebSocket(u))
    const audioFactory = this.opts.audioFactory ?? openConsoleAudio
    const origin =
      this.opts.origin ??
      (typeof window !== "undefined"
        ? window.location.origin
        : "http://localhost")

    try {
      const tRes = await fetchImpl(`${API_BASE}/voice/tickets`, {
        method: "POST",
        headers: { Authorization: `Bearer ${token}` },
      })
      if (!tRes.ok) {
        throw new Error(`Ticket request failed: ${tRes.status}`)
      }
      const { ticket } = (await tRes.json()) as { ticket: string }

      if (attempt !== this.generation) return
      const audio = await audioFactory({
        onCapturePCM: (pcm) => {
          if (
            attempt !== this.generation ||
            !this.ws ||
            this.ws.readyState !== WebSocket.OPEN ||
            this.snapshot.muted
          ) {
            return
          }
          // Four consecutive 20 ms frames above the speech threshold.
          if (this.playing) {
            const samples = new Int16Array(
              pcm.buffer,
              pcm.byteOffset,
              pcm.byteLength / 2
            )
            let energy = 0
            for (const v of samples) energy += (v / 32768) ** 2
            this.speechFrames =
              energy >= samples.length * 0.035 ** 2 ? this.speechFrames + 1 : 0
            if (this.speechFrames >= 4) this.bargeIn()
          }
          this.ws.send(
            encodeConsoleVoiceFrame(FRAME_KIND_PCM16, this.snapshot.epoch, pcm)
          )
        },
        onLevels: (l) => {
          if (attempt !== this.generation) return
          this.playing = l.playing
          if (!l.playing) this.speechFrames = 0
          const active = l.playing
            ? Math.max(l.playbackRms, l.captureRms * 0.4)
            : l.captureRms
          this.snapshot = {
            ...this.snapshot,
            playedMs: l.playedMs,
            audioLevel: Math.min(1, active * 4.5),
            phase:
              l.playing && this.snapshot.pendingApprovals.length === 0
                ? "speaking"
                : this.snapshot.phase === "speaking" && !l.playing
                  ? this.snapshot.mossSummary
                    ? "working"
                    : "listening"
                  : this.snapshot.phase,
          }
          this.opts.onStateChange(this.snapshot)
        },
      })

      if (attempt !== this.generation) {
        await audio.stop()
        return
      }
      this.audio = audio
      const wsURL = new URL(
        `${API_BASE}/substrate.reamde.dev/core/agent/${encodeURIComponent(this.opts.agent)}/voice?ticket=${encodeURIComponent(ticket)}`,
        origin
      )
      wsURL.protocol = wsURL.protocol === "https:" ? "wss:" : "ws:"
      const ws = wsFactory(wsURL.toString())
      ws.binaryType = "arraybuffer"
      this.ws = ws

      await new Promise<void>((resolve, reject) => {
        const clean = () => {
          ws.removeEventListener("open", onOpen)
          ws.removeEventListener("error", onErr)
          ws.removeEventListener("close", onErr)
        }
        const onOpen = () => {
          clean()
          resolve()
        }
        const onErr = () => {
          clean()
          reject(new Error("WebSocket handshake failed"))
        }
        ws.addEventListener("open", onOpen)
        ws.addEventListener("error", onErr)
        ws.addEventListener("close", onErr)
      })

      if (attempt !== this.generation) return
      ws.addEventListener("message", (ev: MessageEvent<unknown>) => {
        if (ws === this.ws) this.onMessage(ev.data)
      })
      ws.addEventListener("close", () => {
        if (!this.closed && ws === this.ws) {
          void this.stop(false)
        }
      })

      this.sendControl({
        type: "session.start",
        threadId: this.opts.threadId || undefined,
        newThread: this.opts.newThread || undefined,
        timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
        codec: "pcm16",
      })
    } catch (err) {
      if (attempt !== this.generation) return
      await this.stop(false)
      this.update({
        phase: "error",
        error: err instanceof Error ? err.message : String(err),
      })
      throw err
    }
  }

  setMuted(muted: boolean): void {
    this.speechFrames = 0
    this.audio?.setMuted(muted)
    this.update({ muted })
  }

  bargeIn(): void {
    this.speechFrames = 0
    this.playing = false
    const nextEpoch = this.snapshot.epoch + 1
    this.audio?.flushPlayback(nextEpoch)
    this.sendControl({ type: "barge_in", playedMs: this.snapshot.playedMs })
    this.update({ epoch: nextEpoch, phase: "listening" })
  }

  sendText(text: string): void {
    const trimmed = text.trim()
    if (!trimmed) return
    this.upsertTranscript("user", trimmed, false)
    if (this.snapshot.phase === "listening") {
      this.update({ phase: "thinking" })
    }
    this.sendControl({ type: "text", text: trimmed, turnComplete: true })
  }

  decideApproval(id: string, kind: string, decision: "approve" | "deny"): void {
    this.sendControl({ type: "approval.decide", id, kind, decision })
  }

  async stop(sendEnd = true): Promise<void> {
    if (this.closed && !this.ws && !this.audio) return
    this.closed = true
    const stopped = ++this.generation
    if (sendEnd && this.ws?.readyState === WebSocket.OPEN) {
      try {
        this.sendControl({ type: "audio.end" })
      } catch {
        // Ignore teardown send errors.
      }
    }
    const ws = this.ws
    this.ws = null
    ws?.close()
    const audio = this.audio
    this.audio = null
    if (audio) {
      try {
        await audio.stop()
      } catch {
        // Ignore teardown audio errors.
      }
    }
    if (stopped === this.generation && this.snapshot.phase !== "error") {
      this.update({ phase: "idle", audioLevel: 0 })
    }
  }

  private sendControl(payload: Record<string, unknown>): void {
    if (this.ws?.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify(payload))
    }
  }

  private onMessage(raw: unknown): void {
    if (raw instanceof ArrayBuffer || raw instanceof Uint8Array) {
      try {
        const frame = decodeConsoleVoiceFrame(raw)
        if (frame.codec !== FRAME_KIND_PCM16) return
        if (frame.epoch < this.snapshot.epoch) return
        if (frame.epoch > this.snapshot.epoch) {
          this.audio?.flushPlayback(frame.epoch)
          this.update({ epoch: frame.epoch })
        }
        this.audio?.enqueuePCM16(frame.payload, frame.epoch)
      } catch {
        // Ignore bad frame.
      }
      return
    }
    if (typeof raw !== "string") return

    let msg: Record<string, unknown>
    try {
      msg = JSON.parse(raw) as Record<string, unknown>
    } catch {
      return
    }
    if (typeof msg.epoch === "number" && msg.epoch < this.snapshot.epoch) return
    const asStr = (v: unknown, fallback = "") =>
      typeof v === "string" ? v : fallback

    switch (msg.type) {
      case "session.ready":
        this.update({
          phase: "listening",
          sessionId: asStr(msg.sessionId),
          threadId: asStr(msg.threadId),
          agent: asStr(msg.agent),
          voice: asStr(msg.voice),
          resumed: Boolean(msg.resumed),
        })
        break
      case "session.ended":
        void this.stop(false)
        break
      case "transcript.user":
        this.upsertTranscript(
          "user",
          asStr(msg.text),
          Boolean(msg.final),
          undefined,
          undefined,
          typeof msg.messageId === "string" ? msg.messageId : undefined
        )
        if (msg.final && this.snapshot.phase === "listening") {
          this.update({ phase: "thinking" })
        }
        break
      case "transcript.assistant":
        this.upsertTranscript(
          "assistant",
          asStr(msg.text),
          Boolean(msg.final),
          Boolean(msg.interrupted),
          typeof msg.spokenMs === "number" ? msg.spokenMs : undefined,
          typeof msg.messageId === "string" ? msg.messageId : undefined
        )
        break
      case "turn.interrupted": {
        const nextEp =
          typeof msg.epoch === "number" ? msg.epoch : this.snapshot.epoch + 1
        this.audio?.flushPlayback(nextEp)
        this.update({
          epoch: nextEp,
          playedMs:
            typeof msg.playedMs === "number"
              ? msg.playedMs
              : this.snapshot.playedMs,
          phase: "listening",
        })
        break
      }
      case "turn.complete":
        this.update({
          phase:
            this.snapshot.pendingApprovals.length > 0
              ? "approval"
              : this.snapshot.mossSummary
                ? "working"
                : "listening",
        })
        break
      case "moss.working":
        this.update({
          phase: "working",
          mossSummary: asStr(msg.summary, "Working"),
          mossTools: [],
        })
        break
      case "moss.progress":
        this.update({
          mossTools: [
            ...this.snapshot.mossTools.slice(-4),
            {
              tool: asStr(msg.tool),
              state: asStr(msg.state),
              ok: typeof msg.ok === "boolean" ? msg.ok : undefined,
            },
          ],
        })
        break
      case "moss.done":
        this.update({
          mossSummary: undefined,
          phase:
            this.snapshot.pendingApprovals.length > 0
              ? "approval"
              : "listening",
        })
        break
      case "approval.pending":
      case "interaction.pending": {
        const id = asStr(msg.id)
        const next: ConsoleVoicePendingApproval[] = [
          ...this.snapshot.pendingApprovals.filter((a) => a.id !== id),
          {
            id,
            kind: asStr(msg.kind),
            version: typeof msg.version === "number" ? msg.version : 1,
            threadId: asStr(msg.threadId),
            tool: typeof msg.tool === "string" ? msg.tool : undefined,
            summary: asStr(msg.summary, "Pending confirmation"),
          },
        ]
        this.update({ pendingApprovals: next, phase: "approval" })
        break
      }
      case "approval.resolved": {
        const id = asStr(msg.id)
        const next = this.snapshot.pendingApprovals.filter((a) => a.id !== id)
        const kindLabel = asStr(msg.kind).split("/").pop() ?? "item"
        this.upsertTranscript(
          "system",
          `${kindLabel} ${asStr(msg.to)} via ${asStr(msg.via, "voice")}`,
          true
        )
        this.update({
          pendingApprovals: next,
          phase:
            next.length > 0
              ? "approval"
              : this.snapshot.mossSummary
                ? "working"
                : "listening",
        })
        break
      }
      case "error":
        if (msg.fatal) {
          this.update({
            phase: "error",
            error: asStr(msg.message) || asStr(msg.reason, "Voice error"),
          })
          void this.stop(false)
        }
        break
    }
  }

  private upsertTranscript(
    role: "user" | "assistant" | "system",
    text: string,
    final: boolean,
    interrupted?: boolean,
    spokenMs?: number,
    messageId?: string
  ): void {
    if (!text) return
    const list = [...this.snapshot.transcript]
    const last = list[list.length - 1]
    if (last && last.role === role && !last.final) {
      list[list.length - 1] = {
        ...last,
        text,
        final,
        interrupted,
        spokenMs,
        ...(messageId && { messageId }),
      }
    } else {
      this.seq += 1
      list.push({
        id: `${role}-${this.seq}`,
        role,
        text,
        final,
        ...(messageId && { messageId }),
        interrupted,
        spokenMs,
      })
    }
    this.update({ transcript: list.slice(-50) })
  }

  private update(patch: Partial<ConsoleVoiceSnapshot>): void {
    this.snapshot = { ...this.snapshot, ...patch }
    this.opts.onStateChange(this.snapshot)
  }
}
