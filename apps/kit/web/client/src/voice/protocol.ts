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

export interface VoiceProviderCapability {
  id: string
  label: string
  wire: string
  defaultModel?: string
  defaultVoice?: string
  models?: string[]
  voices?: string[]
  source: string
  ready: boolean
  problem?: string
}

export interface VoiceCapabilitiesResponse {
  agents: VoiceAgentCapability[]
  providers?: VoiceProviderCapability[]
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
  messageId?: string
  interrupted?: boolean
  spokenMs?: number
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

export function toWebSocketURL(httpURL: string): string {
  const u = new URL(httpURL)
  u.protocol = u.protocol === "https:" ? "wss:" : "ws:"
  return u.toString()
}
