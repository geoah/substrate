import type { SubstrateClient } from "../client"
import { openVoiceAudio, type AudioHandle } from "./audio-worklet"
import {
  buildAgentVoicePath,
  decodeVoiceFrame,
  encodeVoiceFrame,
  FRAME_KIND_PCM16,
  toWebSocketURL,
  type VoiceAgentCapability,
  type VoiceCapabilitiesResponse,
  type VoiceClientTool,
  type VoicePendingApproval,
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

// A handoff and its individual calls have different lifetimes. The
// transcript owns finished calls. Only active work belongs here.
export type VoiceWork =
  | { callId: string; summary: string }
  | {
      callId: string
      toolCallId: string
      tool: string
      callable?: string
      /** How the call reads, from revision 5 of `voice`. */
      line?: VoiceToolLine
    }

/** An icon and one sentence in three forms. `@substrate/chat` calls the same
 * shape `ToolLine`. */
export interface VoiceToolLine {
  icon: string
  action: string
  doing: string
  done: string
}

const asStr = (v: unknown, fallback = "") =>
  typeof v === "string" ? v : fallback

function voiceToolLine(value: unknown): VoiceToolLine | undefined {
  const line = (value ?? {}) as Partial<Record<keyof VoiceToolLine, unknown>>
  const action = asStr(line.action)
  const doing = asStr(line.doing)
  const done = asStr(line.done)
  if (!action || !doing || !done) return undefined
  return { icon: asStr(line.icon, "tool"), action, doing, done }
}

/** An individual tool appears once, through its handoff summary, a
 * persisted card, or its temporary activity line. */
export function visibleVoiceWork(
  work: readonly VoiceWork[],
  shown?: ReadonlySet<string>
): VoiceWork[] {
  const groups = new Set(
    work.flatMap((w) => ("summary" in w ? [w.callId] : []))
  )
  return work.filter(
    (w) =>
      "summary" in w || (!groups.has(w.callId) && !shown?.has(w.toolCallId))
  )
}

export interface VoiceClientSnapshot {
  phase: VoicePhase
  muted: boolean
  epoch: number
  playedMs: number
  audioLevel: number
  threadId?: string
  sessionId?: string
  agent?: string
  provider?: string
  wire?: string
  model?: string
  voice?: string
  resumed: boolean
  work: VoiceWork[]
  proactive: boolean
  proactiveSpeech: boolean
  pendingApprovals: VoicePendingApproval[]
  transcript: VoiceTranscriptEntry[]
  notice?: string
  error?: string
  errorReason?: string
  limitKind?: string
  retryAt?: string
}

export function fetchVoiceCapabilities(
  client: SubstrateClient,
  signal?: AbortSignal
): Promise<VoiceAgentCapability[]> {
  return client
    .json<VoiceCapabilitiesResponse>("GET", "/api/v1/voice", { signal })
    .then((body) => body.agents ?? [])
}

export const INITIAL_VOICE_SNAPSHOT: VoiceClientSnapshot = {
  phase: "idle",
  muted: false,
  epoch: 1,
  playedMs: 0,
  audioLevel: 0,
  resumed: false,
  work: [],
  proactive: false,
  proactiveSpeech: false,
  pendingApprovals: [],
  transcript: [],
}

export interface VoiceClientOptions {
  client: SubstrateClient
  agent: string
  threadId?: string
  newThread?: boolean
  environment?: string
  timezone?: string
  provider?: string
  model?: string
  voice?: string
  /** Starts with the microphone closed, for a session begun by typing. The
   * browser is asked for it when it is first unmuted. */
  muted?: boolean
  clientTools?: VoiceClientTool[]
  onClientTool?: (
    name: string,
    args: Record<string, unknown>,
    signal: AbortSignal
  ) => Promise<Record<string, unknown>>
  onStateChange: (snapshot: VoiceClientSnapshot) => void
  onThreadChanged?: (threadId: string) => void
  webSocketFactory?: (url: string) => WebSocket
  audioFactory?: typeof openVoiceAudio
}

const NO_MICROPHONE =
  "The microphone could not be opened. Allow it in your browser, or keep typing."

/** Owns one live connection. Audio telemetry can be sampled independently of
 * turn changes so microphone activity never drives transcript rendering. */
export class VoiceClient {
  private readonly opts: VoiceClientOptions
  private readonly calls = new Map<string, AbortController>()
  private ws: WebSocket | null = null
  private audio: AudioHandle | null = null
  private seq = 0
  private speechFrames = 0
  private playing = false
  private lastPlaybackPosSentAt = 0
  private closed = false
  private wantsMuted = false
  private generation = 0
  private snapshot = INITIAL_VOICE_SNAPSHOT

  constructor(opts: VoiceClientOptions) {
    this.opts = opts
  }

  getSnapshot(): VoiceClientSnapshot {
    return this.snapshot
  }

  async start(): Promise<void> {
    if (this.ws || this.snapshot.phase === "connecting") return
    this.closed = false
    const attempt = ++this.generation
    this.speechFrames = 0
    this.playing = false
    this.lastPlaybackPosSentAt = 0
    this.snapshot = INITIAL_VOICE_SNAPSHOT
    this.update({ phase: "connecting", muted: this.opts.muted ?? false })

    const wsFactory = this.opts.webSocketFactory ?? ((u) => new WebSocket(u))
    const audioFactory = this.opts.audioFactory ?? openVoiceAudio
    const { client } = this.opts
    try {
      if (!client.token) throw new Error("Not signed in")
      const audio = await audioFactory({
        muted: this.snapshot.muted,
        onCapturePCM: (pcm) => {
          if (
            attempt !== this.generation ||
            !this.ws ||
            this.ws.readyState !== WebSocket.OPEN ||
            this.snapshot.muted
          ) {
            return
          }
          // Four consecutive 20 ms frames above the speech threshold. Full-duplex
          // wires like Soniox Omnio detect speech interruption upstream.
          if (this.playing && this.snapshot.wire !== "sonioxomnio") {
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
            encodeVoiceFrame(FRAME_KIND_PCM16, this.snapshot.epoch, pcm)
          )
        },
        onLevels: (l) => {
          // Telemetry can still be crossing the worklet port after a
          // local interrupt. Never reopen playback for the old epoch.
          if (attempt !== this.generation || l.epoch !== this.snapshot.epoch)
            return
          const changed = l.playing !== this.playing
          this.playing = l.playing
          if (!l.playing) this.speechFrames = 0
          if (this.snapshot.wire === "sonioxomnio" && this.snapshot.sessionId) {
            const now = Date.now()
            if (changed && !l.playing) {
              this.lastPlaybackPosSentAt = now
              this.sendControl({
                type: "playback.position",
                epoch: l.epoch,
                playedMs: Math.round(l.playedMs),
                playing: false,
              })
            } else if (
              l.playing &&
              (changed || now - this.lastPlaybackPosSentAt >= 250)
            ) {
              this.lastPlaybackPosSentAt = now
              this.sendControl({
                type: "playback.position",
                epoch: l.epoch,
                playedMs: Math.round(l.playedMs),
                playing: true,
              })
            }
          }
          // The worklet reports levels every few milliseconds. They are
          // playback telemetry, not a reason to render the conversation.
          const active = l.playing
            ? Math.max(l.playbackRms, l.captureRms * 0.4)
            : l.captureRms
          this.snapshot = {
            ...this.snapshot,
            playedMs: l.playedMs,
            audioLevel: Math.min(1, active * 4.5),
          }
          if (changed && this.snapshot.sessionId) {
            this.update({ phase: this.restingPhase() })
          }
        },
      })

      if (attempt !== this.generation) {
        await audio.stop()
        return
      }
      this.audio = audio
      this.setMuted(this.snapshot.muted)
      // Permission prompts can stay open longer than a ticket is valid.
      const { ticket } = await client.json<VoiceTicketResponse>(
        "POST",
        "/api/v1/voice/tickets"
      )

      if (attempt !== this.generation) return
      const path = buildAgentVoicePath(this.opts.agent)
      const ws = wsFactory(toWebSocketURL(client.url(path, { ticket })))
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

      const sent = this.sendControl({
        type: "session.start",
        agent: this.opts.agent,
        clientTools: this.opts.clientTools,
        ...(this.opts.provider ? { provider: this.opts.provider } : {}),
        ...(this.opts.model ? { model: this.opts.model } : {}),
        voice: this.opts.voice,
        threadId: this.opts.threadId || undefined,
        newThread: this.opts.newThread || undefined,
        environment: this.opts.environment || undefined,
        timezone:
          this.opts.timezone ||
          Intl.DateTimeFormat().resolvedOptions().timeZone,
        codec: "pcm16",
      })
      if (!sent) throw new Error("Voice connection closed during setup.")
    } catch (err) {
      if (attempt !== this.generation) return
      const stop = this.stop(false)
      this.update({
        phase: "error",
        error: err instanceof Error ? err.message : String(err),
      })
      await stop
      throw err
    }
  }

  setMuted(muted: boolean): void {
    this.speechFrames = 0
    this.wantsMuted = muted
    const audio = this.audio
    const opening = audio?.setMuted(muted)
    if (!opening) {
      this.update({ muted })
      return
    }
    // The first unmute asks for the microphone, and the session stays muted
    // until it is given.
    this.update({ muted: true })
    opening.then(
      () => {
        if (this.audio !== audio) return
        const { notice } = this.snapshot
        this.update({
          muted: this.wantsMuted,
          notice: notice === NO_MICROPHONE ? undefined : notice,
        })
      },
      () => {
        if (this.audio === audio)
          this.update({ muted: true, notice: NO_MICROPHONE })
      }
    )
  }

  bargeIn(): void {
    this.speechFrames = 0
    this.playing = false
    const nextEpoch = this.snapshot.epoch + 1
    this.audio?.flushPlayback(nextEpoch)
    this.sendControl({
      type: "barge_in",
      epoch: this.snapshot.epoch,
      playedMs: this.snapshot.playedMs,
    })
    this.update({ epoch: nextEpoch, phase: this.restingPhase() })
  }

  dismissNotice(): void {
    this.update({ notice: undefined })
  }

  setProactiveSpeech(enabled: boolean): void {
    if (this.snapshot.proactive)
      this.sendControl({
        type: "session.preferences",
        proactiveSpeech: enabled,
      })
  }

  sendText(text: string): boolean {
    const trimmed = text.trim()
    if (!trimmed || this.closed || !this.snapshot.sessionId) return false
    if (!this.sendControl({ type: "text", text: trimmed, turnComplete: true }))
      return false
    this.upsertTranscript("user", trimmed, false)
    if (this.snapshot.phase === "listening") this.update({ phase: "thinking" })
    return true
  }

  private restingPhase(
    work = this.snapshot.work,
    pending = this.snapshot.pendingApprovals
  ): VoicePhase {
    if (this.playing) return "speaking"
    if (pending.length) return "approval"
    return work.length ? "working" : "listening"
  }

  private updateWork(work: VoiceWork[]): void {
    this.update({ work, phase: this.restingPhase(work) })
  }

  decideApproval(id: string, kind: string, decision: "approve" | "deny"): void {
    this.sendControl({ type: "approval.decide", id, kind, decision })
  }

  async stop(sendEnd = true): Promise<void> {
    if (this.closed && !this.ws && !this.audio) return
    this.closed = true
    const stopped = ++this.generation
    for (const call of this.calls.values()) call.abort()
    this.calls.clear()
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
      this.snapshot = INITIAL_VOICE_SNAPSHOT
      this.opts.onStateChange(this.snapshot)
    }
  }

  private sendControl(payload: Record<string, unknown>): boolean {
    if (this.ws?.readyState !== WebSocket.OPEN) return false
    try {
      this.ws.send(JSON.stringify(payload))
      return true
    } catch {
      return false
    }
  }

  private onMessage(raw: unknown): void {
    if (raw instanceof ArrayBuffer || raw instanceof Uint8Array) {
      try {
        const frame = decodeVoiceFrame(raw)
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
      const parsed: unknown = JSON.parse(raw)
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return
      msg = parsed as Record<string, unknown>
    } catch {
      return
    }
    if (typeof msg.epoch === "number" && msg.epoch < this.snapshot.epoch) return
    const callId = asStr(msg.callId)
    const changed = () => {
      if (this.snapshot.threadId)
        this.opts.onThreadChanged?.(this.snapshot.threadId)
    }
    switch (msg.type) {
      case "session.preferences":
        this.update({
          proactiveSpeech:
            this.snapshot.proactive && msg.proactiveSpeech === true,
        })
        break
      case "session.ready":
        this.update({
          phase: "listening",
          sessionId: asStr(msg.sessionId),
          threadId: asStr(msg.threadId),
          agent: asStr(msg.agent),
          provider: asStr(msg.provider) || undefined,
          wire: asStr(msg.wire) || undefined,
          model: asStr(msg.model) || undefined,
          voice: asStr(msg.voice),
          resumed: Boolean(msg.resumed),
          proactive: msg.proactive === true,
          proactiveSpeech:
            msg.proactive === true && msg.proactiveSpeech === true,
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
        if (msg.final) changed()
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
        if (msg.final) changed()
        break
      case "turn.interrupted": {
        this.playing = false
        this.speechFrames = 0
        const nextEp =
          typeof msg.epoch === "number" ? msg.epoch : this.snapshot.epoch + 1
        if (nextEp !== this.snapshot.epoch) this.audio?.flushPlayback(nextEp)
        this.update({
          epoch: nextEp,
          // Generated words can be ahead of the speaker. Only the
          // interrupted final that follows describes what was heard.
          transcript: this.snapshot.transcript.filter(
            (t) => t.role !== "assistant" || t.final
          ),
          playedMs:
            typeof msg.playedMs === "number"
              ? msg.playedMs
              : this.snapshot.playedMs,
          phase: this.restingPhase(),
        })
        break
      }
      case "turn.complete":
        this.update({ phase: this.restingPhase() })
        break
      case "moss.working":
        this.updateWork([
          ...this.snapshot.work.filter(
            (w) => w.callId !== callId || "tool" in w
          ),
          { callId, summary: asStr(msg.summary, "Working") },
        ])
        break
      case "moss.progress": {
        const tool = asStr(msg.tool)
        // Older servers only identify the containing handoff.
        const toolCallId = asStr(msg.toolCallId) || tool
        const work = this.snapshot.work.filter(
          (w) =>
            !("tool" in w && w.callId === callId && w.toolCallId === toolCallId)
        )
        if (msg.state === "started") {
          work.push({
            callId,
            toolCallId,
            tool,
            callable: asStr(msg.callable) || undefined,
            line: voiceToolLine(msg.line),
          })
        } else if (msg.state === "finished") {
          changed()
        } else break
        this.updateWork(work)
        break
      }
      case "tool.call": {
        const args = msg.arguments
        void this.invokeClientTool(
          callId,
          asStr(msg.name),
          args && typeof args === "object" && !Array.isArray(args)
            ? (args as Record<string, unknown>)
            : {}
        )
        break
      }
      case "tool.cancel": {
        const ids = new Set(Array.isArray(msg.callIds) ? msg.callIds : [])
        for (const id of ids) {
          if (typeof id !== "string") continue
          this.calls.get(id)?.abort()
          this.calls.delete(id)
        }
        this.updateWork(this.snapshot.work.filter((w) => !ids.has(w.callId)))
        break
      }
      case "moss.done":
        this.updateWork(this.snapshot.work.filter((w) => w.callId !== callId))
        changed()
        break
      case "proactive.prompt":
      case "job.completed":
        this.update({
          notice: asStr(msg.summary, "A background task has an update."),
        })
        if (msg.type === "job.completed") changed()
        break
      case "approval.pending":
      case "interaction.pending": {
        const id = asStr(msg.id)
        const next: VoicePendingApproval[] = [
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
        this.update({
          pendingApprovals: next,
          phase: this.restingPhase(undefined, next),
        })
        changed()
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
          phase: this.restingPhase(undefined, next),
        })
        changed()
        break
      }
      case "error":
        if (msg.fatal) {
          this.update({
            phase: "error",
            error: asStr(msg.message) || asStr(msg.reason, "Voice error"),
            errorReason: asStr(msg.reason) || undefined,
            limitKind: asStr(msg.limitKind) || undefined,
            retryAt: asStr(msg.retryAt) || undefined,
          })
          void this.stop(false)
        } else {
          this.update({
            notice: asStr(msg.message) || asStr(msg.reason, "Voice error"),
          })
        }
        break
    }
  }

  private async invokeClientTool(
    callId: string,
    name: string,
    args: Record<string, unknown>
  ): Promise<void> {
    if (!callId || this.calls.has(callId)) return
    if (
      !this.opts.onClientTool ||
      !this.opts.clientTools?.some((t) => t.name === name)
    ) {
      this.sendControl({
        type: "tool.result",
        callId,
        error: "This device does not offer that tool.",
      })
      return
    }
    const call = new AbortController()
    this.calls.set(callId, call)
    try {
      const output = await this.opts.onClientTool(name, args, call.signal)
      if (!call.signal.aborted)
        this.sendControl({ type: "tool.result", callId, output })
    } catch {
      if (!call.signal.aborted)
        this.sendControl({
          type: "tool.result",
          callId,
          error: "The device could not complete this action.",
        })
    } finally {
      // A late completion cannot settle a call from a later session.
      if (this.calls.get(callId) === call) this.calls.delete(callId)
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
    const list = [...this.snapshot.transcript]
    // A line stays open until its words are final, which can be after the
    // other side has started to speak.
    let at = list.findLastIndex((t) => t.role === role)
    const open = at >= 0 && !list[at].final ? list[at] : undefined
    if (open) list.splice(at, 1)
    if (!text) {
      if (open && !final) this.update({ transcript: list })
      return
    }
    // It keeps its place, unless something was finished after it.
    if (!open || list.slice(at).some((t) => t.final)) at = list.length
    // The words that cut a reply are still open when what was heard of it comes.
    const next = open || !final ? -1 : list.findIndex((t) => !t.final)
    if (next >= 0) at = next
    if (!open) this.seq += 1
    list.splice(at, 0, {
      id: open?.id ?? `${role}-${this.seq}`,
      role,
      text,
      final,
      ...(messageId && { messageId }),
      interrupted,
      spokenMs,
    })
    this.update({ transcript: list.slice(-50) })
  }

  private update(patch: Partial<VoiceClientSnapshot>): void {
    this.snapshot = { ...this.snapshot, ...patch }
    this.opts.onStateChange(this.snapshot)
  }
}
