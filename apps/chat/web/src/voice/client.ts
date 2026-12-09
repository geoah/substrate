import { createVoiceAudioEngine } from "./audio-worklet"
import {
  buildAgentVoicePath,
  decodeVoiceFrame,
  encodeVoiceFrame,
  FRAME_KIND_PCM16,
  toWebSocketURL,
  type VoiceCapabilitiesResponse,
  type VoiceClientTool,
  type VoicePendingApproval,
  type VoiceServerEvent,
  type VoiceTicketResponse,
  type VoiceTranscriptEntry,
} from "./protocol"

export type VoicePhase =
  | "idle"
  | "connecting"
  | "listening"
  | "thinking"
  | "working"
  | "speaking"
  | "approval"
  | "error"

export interface VoiceClientSnapshot {
  phase: VoicePhase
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
  pendingApprovals: VoicePendingApproval[]
  transcript: VoiceTranscriptEntry[]
  error?: string
}

export interface VoiceClientOptions {
  baseUrl: string
  token: string
  agent: string
  threadId?: string
  newThread?: boolean
  timezone?: string
  voice?: string
  clientTools?: VoiceClientTool[]
  onClientTool?: (
    name: string,
    args: Record<string, unknown>
  ) => Promise<Record<string, unknown>>
  onStateChange: (snapshot: VoiceClientSnapshot) => void
  fetchImpl?: typeof fetch
  webSocketFactory?: (url: string) => WebSocket
  audioFactory?: typeof createVoiceAudioEngine
}

export async function fetchVoiceCapabilities(
  baseUrl: string,
  token: string,
  fetchImpl: typeof fetch = fetch
): Promise<VoiceCapabilitiesResponse> {
  const url = new URL("/api/v1/voice", baseUrl).toString()
  const res = await fetchImpl(url, {
    headers: { Authorization: `Bearer ${token}` },
  })
  if (!res.ok) {
    throw new Error(`GET /api/v1/voice failed: ${res.status}`)
  }
  return (await res.json()) as VoiceCapabilitiesResponse
}

export class VoiceClient {
  private readonly opts: VoiceClientOptions
  private readonly fetchImpl: typeof fetch
  private readonly wsFactory: (url: string) => WebSocket
  private readonly audioFactory: typeof createVoiceAudioEngine

  private ws: WebSocket | null = null
  private audio: Awaited<ReturnType<typeof createVoiceAudioEngine>> | null =
    null
  private seq = 0
  private closed = false
  private snapshot: VoiceClientSnapshot = {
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

  constructor(opts: VoiceClientOptions) {
    this.opts = opts
    this.fetchImpl = opts.fetchImpl ?? ((...a) => globalThis.fetch(...a))
    this.wsFactory = opts.webSocketFactory ?? ((url) => new WebSocket(url))
    this.audioFactory = opts.audioFactory ?? createVoiceAudioEngine
  }

  getSnapshot(): VoiceClientSnapshot {
    return this.snapshot
  }

  async start(): Promise<void> {
    if (this.ws) return
    this.closed = false
    this.update({ phase: "connecting", error: undefined })

    try {
      const ticketRes = await this.fetchImpl(
        new URL("/api/v1/voice/tickets", this.opts.baseUrl).toString(),
        {
          method: "POST",
          headers: { Authorization: `Bearer ${this.opts.token}` },
        }
      )
      if (!ticketRes.ok) {
        throw new Error(`Ticket request failed: ${ticketRes.status}`)
      }
      const ticket = (await ticketRes.json()) as VoiceTicketResponse

      this.audio = await this.audioFactory({
        onCapturePCM: (pcm) => this.sendCapturePCM(pcm),
        onLevels: (levels) => {
          const activeLevel = levels.playing
            ? Math.max(levels.playbackRms, levels.captureRms * 0.4)
            : levels.captureRms
          this.snapshot = {
            ...this.snapshot,
            playedMs: levels.playedMs,
            audioLevel: Math.min(1, activeLevel * 4.5),
          }
          if (
            levels.playing &&
            this.snapshot.phase !== "speaking" &&
            this.snapshot.pendingApprovals.length === 0
          ) {
            this.snapshot.phase = "speaking"
          }
          this.opts.onStateChange(this.snapshot)
        },
      })

      const wsPath = `${buildAgentVoicePath(this.opts.agent)}?ticket=${encodeURIComponent(ticket.ticket)}`
      const wsURL = toWebSocketURL(this.opts.baseUrl, wsPath)
      const ws = this.wsFactory(wsURL)
      ws.binaryType = "arraybuffer"
      this.ws = ws

      await new Promise<void>((resolve, reject) => {
        const cleanup = () => {
          ws.removeEventListener("open", onOpen)
          ws.removeEventListener("error", onErr)
        }
        const onOpen = () => {
          cleanup()
          resolve()
        }
        const onErr = () => {
          cleanup()
          reject(new Error("WebSocket handshake failed"))
        }
        ws.addEventListener("open", onOpen)
        ws.addEventListener("error", onErr)
      })

      if (this.closed) {
        ws.close()
        return
      }

      ws.addEventListener("message", (event: MessageEvent<unknown>) => {
        this.handleMessage(event.data)
      })
      ws.addEventListener("close", () => {
        if (!this.closed) {
          this.update({ phase: "idle" })
          void this.stop(false)
        }
      })
      ws.addEventListener("error", () => {
        this.update({ phase: "error", error: "Voice connection error" })
      })

      this.sendControl({
        type: "session.start",
        agent: this.opts.agent,
        threadId: this.opts.threadId || undefined,
        newThread: this.opts.newThread || undefined,
        timezone:
          this.opts.timezone ||
          Intl.DateTimeFormat().resolvedOptions().timeZone,
        voice: this.opts.voice || undefined,
        codec: "pcm16",
        clientTools: this.opts.clientTools,
      })
    } catch (err) {
      await this.stop(false)
      this.update({
        phase: "error",
        error: err instanceof Error ? err.message : String(err),
      })
      throw err
    }
  }

  setMuted(muted: boolean): void {
    this.audio?.setMuted(muted)
    this.update({ muted })
  }

  bargeIn(): void {
    const nextEpoch = this.snapshot.epoch + 1
    const playedMs = this.snapshot.playedMs
    this.audio?.flushPlayback(nextEpoch)
    this.sendControl({ type: "barge_in", playedMs })
    this.update({
      epoch: nextEpoch,
      phase: "listening",
    })
  }

  sendText(text: string): void {
    const trimmed = text.trim()
    if (!trimmed) return
    this.sendControl({ type: "text", text: trimmed, turnComplete: true })
  }

  decideApproval(id: string, kind: string, decision: "approve" | "deny"): void {
    this.sendControl({ type: "approval.decide", id, kind, decision })
  }

  async stop(sendEnd = true): Promise<void> {
    if (this.closed && !this.ws && !this.audio) return
    this.closed = true
    if (sendEnd && this.ws && this.ws.readyState === WebSocket.OPEN) {
      try {
        this.sendControl({ type: "audio.end" })
      } catch {
        // Ignore send errors on teardown.
      }
    }
    const ws = this.ws
    this.ws = null
    if (ws) {
      try {
        ws.close()
      } catch {
        // Ignore close errors.
      }
    }
    const audio = this.audio
    this.audio = null
    if (audio) {
      try {
        await audio.stop()
      } catch {
        // Ignore AudioContext close errors.
      }
    }
    if (this.snapshot.phase !== "error") {
      this.update({ phase: "idle", audioLevel: 0 })
    }
  }

  private sendCapturePCM(pcm: Uint8Array): void {
    if (
      !this.ws ||
      this.ws.readyState !== WebSocket.OPEN ||
      this.snapshot.muted
    ) {
      return
    }
    const wire = encodeVoiceFrame(FRAME_KIND_PCM16, this.snapshot.epoch, pcm)
    this.ws.send(wire)
  }

  private sendControl(payload: Record<string, unknown>): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return
    this.ws.send(JSON.stringify(payload))
  }

  private handleMessage(raw: unknown): void {
    if (raw instanceof ArrayBuffer) {
      this.handleBinary(raw)
      return
    }
    if (raw instanceof Uint8Array) {
      this.handleBinary(raw)
      return
    }
    if (typeof raw !== "string") return

    let ev: VoiceServerEvent
    try {
      ev = JSON.parse(raw) as VoiceServerEvent
    } catch {
      return
    }

    switch (ev.type) {
      case "session.ready":
        this.update({
          phase: "listening",
          sessionId: ev.sessionId,
          threadId: ev.threadId,
          agent: ev.agent,
          voice: ev.voice,
          resumed: ev.resumed,
        })
        break

      case "session.ended":
        void this.stop(false)
        break

      case "transcript.user":
        this.upsertTranscript("user", ev.text, ev.final)
        if (ev.final && this.snapshot.phase === "listening") {
          this.update({ phase: "thinking" })
        }
        break

      case "transcript.assistant":
        this.upsertTranscript(
          "assistant",
          ev.text,
          ev.final,
          ev.interrupted,
          ev.spokenMs
        )
        if (!ev.final && this.snapshot.phase === "thinking") {
          this.update({ phase: "speaking" })
        }
        break

      case "turn.interrupted":
        this.audio?.flushPlayback(ev.epoch)
        this.update({
          epoch: ev.epoch,
          playedMs: ev.playedMs,
          phase: "listening",
        })
        break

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
          mossSummary: ev.summary,
          mossTools: [],
        })
        break

      case "moss.progress":
        this.update({
          mossTools: [
            ...this.snapshot.mossTools.slice(-4),
            { tool: ev.tool, state: ev.state, ok: ev.ok },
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
        const next = [
          ...this.snapshot.pendingApprovals.filter((a) => a.id !== ev.id),
          {
            id: ev.id,
            kind: ev.kind,
            version: ev.version,
            threadId: ev.threadId,
            tool: ev.tool,
            summary: ev.summary,
          },
        ]
        this.update({
          pendingApprovals: next,
          phase: "approval",
        })
        break
      }

      case "approval.resolved": {
        const next = this.snapshot.pendingApprovals.filter(
          (a) => a.id !== ev.id
        )
        this.upsertTranscript(
          "system",
          `${ev.kind.split("/").pop()} ${ev.to} via ${ev.via}`,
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

      case "proactive.prompt":
      case "job.completed":
        if (ev.summary) {
          this.upsertTranscript("system", ev.summary, true)
        }
        break

      case "tool.call":
        void this.invokeClientTool(ev.callId, ev.name, ev.arguments)
        break

      case "error":
        if (ev.fatal) {
          this.update({
            phase: "error",
            error: ev.message || ev.reason || "Voice error",
          })
          void this.stop(false)
        } else if (ev.message) {
          this.upsertTranscript("system", ev.message, true)
        }
        break
    }
  }

  private async invokeClientTool(
    callId: string,
    name: string,
    args: Record<string, unknown>
  ): Promise<void> {
    if (!this.opts.onClientTool) {
      this.sendControl({
        type: "tool.result",
        callId,
        error: `No client handler registered for tool ${name}`,
      })
      return
    }
    try {
      const output = await this.opts.onClientTool(name, args)
      this.sendControl({ type: "tool.result", callId, output })
    } catch (err) {
      this.sendControl({
        type: "tool.result",
        callId,
        error: err instanceof Error ? err.message : String(err),
      })
    }
  }

  private handleBinary(raw: ArrayBuffer | Uint8Array): void {
    try {
      const frame = decodeVoiceFrame(raw)
      if (frame.codec !== FRAME_KIND_PCM16) return
      // Precision barge-in epoch fence: drop stale frames from superseded turns.
      if (frame.epoch < this.snapshot.epoch) return
      if (frame.epoch > this.snapshot.epoch) {
        this.audio?.flushPlayback(frame.epoch)
        this.update({ epoch: frame.epoch })
      }
      this.audio?.enqueuePCM16(frame.payload, frame.epoch)
    } catch {
      // Ignore malformed frame.
    }
  }

  private upsertTranscript(
    role: "user" | "assistant" | "system",
    text: string,
    final: boolean,
    interrupted?: boolean,
    spokenMs?: number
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
      }
    } else {
      this.seq += 1
      list.push({
        id: `${role}-${this.seq}`,
        role,
        text,
        final,
        interrupted,
        spokenMs,
      })
    }
    this.update({ transcript: list.slice(-50) })
  }

  private update(patch: Partial<VoiceClientSnapshot>): void {
    this.snapshot = { ...this.snapshot, ...patch }
    this.opts.onStateChange(this.snapshot)
  }
}
