export const FRAME_KIND_PCM16 = 0x01
export const FRAME_KIND_ADPCM = 0x02
export const VOICE_FRAME_HEADER_BYTES = 5

export interface VoiceBinaryFrame {
  codec: number
  epoch: number
  payload: Uint8Array
}

export interface VoiceAgentCapability {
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

export interface VoiceCapabilitiesResponse {
  agents: VoiceAgentCapability[]
}

export interface VoiceTicketResponse {
  ticket: string
  expiresAt: string
}

export interface VoiceClientTool {
  name: string
  description?: string
  parameters?: Record<string, unknown>
}

export interface VoicePendingApproval {
  id: string
  kind: string
  version: number
  threadId: string
  tool?: string
  summary: string
}

export interface VoiceTranscriptEntry {
  id: string
  role: "user" | "assistant" | "system"
  text: string
  final: boolean
  interrupted?: boolean
  spokenMs?: number
}

export type VoiceServerEvent =
  | {
      type: "session.ready"
      sessionId: string
      threadId: string
      agent: string
      voice: string
      codec: string
      sampleRateIn: number
      sampleRateOut: number
      resumed: boolean
    }
  | { type: "session.ended" }
  | { type: "pong"; at?: string }
  | { type: "transcript.user"; text: string; final: boolean }
  | {
      type: "transcript.assistant"
      text: string
      final: boolean
      epoch?: number
      interrupted?: boolean
      spokenMs?: number
    }
  | { type: "turn.complete"; epoch: number }
  | { type: "turn.interrupted"; epoch: number; playedMs: number }
  | { type: "moss.working"; threadId: string; callId: string; summary: string }
  | {
      type: "moss.progress"
      threadId: string
      callId: string
      tool: string
      state: string
      ok?: boolean
    }
  | { type: "moss.done"; threadId: string; callId: string; status: string }
  | {
      type: "approval.pending" | "interaction.pending"
      kind: string
      id: string
      version: number
      threadId: string
      tool?: string
      summary: string
    }
  | {
      type: "approval.resolved"
      kind: string
      id: string
      via: string
      to: string
    }
  | {
      type: "proactive.prompt" | "job.completed"
      id?: string
      threadId?: string
      summary?: string
      status?: string
      tool?: string
    }
  | {
      type: "tool.call"
      callId: string
      name: string
      arguments: Record<string, unknown>
    }
  | { type: "tool.cancel"; callIds: string[] }
  | {
      type: "error"
      message?: string
      reason?: string
      code?: string
      fatal?: boolean
    }

/** Encodes `[1B codec][4B uint32 BE epoch][PCM/ADPCM bytes]`. */
export function encodeVoiceFrame(
  codec: number,
  epoch: number,
  payload: Uint8Array
): Uint8Array<ArrayBuffer> {
  const buf = new ArrayBuffer(VOICE_FRAME_HEADER_BYTES + payload.byteLength)
  const out = new Uint8Array(buf)
  const view = new DataView(buf)
  view.setUint8(0, codec & 0xff)
  view.setUint32(1, epoch >>> 0, false)
  out.set(payload, VOICE_FRAME_HEADER_BYTES)
  return out
}

/** Decodes a symmetric binary voice WebSocket frame. */
export function decodeVoiceFrame(
  raw: ArrayBuffer | Uint8Array
): VoiceBinaryFrame {
  const bytes = raw instanceof Uint8Array ? raw : new Uint8Array(raw)
  if (bytes.byteLength < VOICE_FRAME_HEADER_BYTES) {
    throw new Error(`Binary voice frame too short: ${bytes.byteLength} bytes`)
  }
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  const codec = view.getUint8(0)
  if (codec !== FRAME_KIND_PCM16 && codec !== FRAME_KIND_ADPCM) {
    throw new Error(`Unsupported binary voice codec: 0x${codec.toString(16)}`)
  }
  const epoch = view.getUint32(1, false)
  return {
    codec,
    epoch,
    payload: bytes.subarray(VOICE_FRAME_HEADER_BYTES),
  }
}

export function buildAgentVoicePath(agentIdentity: string): string {
  return `/api/v1/substrate.reamde.dev/core/agent/${encodeURIComponent(agentIdentity)}/voice`
}

export function toWebSocketURL(
  baseHttpURL: string,
  pathAndQuery: string
): string {
  const u = new URL(pathAndQuery, baseHttpURL)
  u.protocol = u.protocol === "https:" ? "wss:" : "ws:"
  return u.toString()
}
