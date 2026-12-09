import { describe, expect, it } from "vitest"
import {
  buildAgentVoicePath,
  decodeVoiceFrame,
  encodeVoiceFrame,
  FRAME_KIND_ADPCM,
  FRAME_KIND_PCM16,
  toWebSocketURL,
} from "./protocol"

describe("voice binary frame protocol", () => {
  it("encodes and decodes big-endian epoch-fenced frames", () => {
    const pcm = new Uint8Array([0x10, 0x20, 0x30, 0x40])
    const wire = encodeVoiceFrame(FRAME_KIND_PCM16, 0x01020304, pcm)
    expect(wire.byteLength).toBe(9)
    expect(wire[0]).toBe(0x01)
    expect(wire[1]).toBe(0x01)
    expect(wire[4]).toBe(0x04)

    const decoded = decodeVoiceFrame(wire)
    expect(decoded.codec).toBe(FRAME_KIND_PCM16)
    expect(decoded.epoch).toBe(0x01020304)
    expect(Array.from(decoded.payload)).toEqual([0x10, 0x20, 0x30, 0x40])
  })

  it("supports ADPCM and rejects malformed codecs or short frames", () => {
    const frame = decodeVoiceFrame(
      encodeVoiceFrame(FRAME_KIND_ADPCM, 7, new Uint8Array([0xaa]))
    )
    expect(frame.codec).toBe(FRAME_KIND_ADPCM)
    expect(frame.epoch).toBe(7)
    expect(() => decodeVoiceFrame(new Uint8Array([1, 2]))).toThrow()
    expect(() => decodeVoiceFrame(new Uint8Array([0x99, 0, 0, 0, 1]))).toThrow()
  })

  it("builds percent-encoded agent voice WebSocket URLs", () => {
    const path = buildAgentVoicePath("substrate.reamde.dev/assistant/moss")
    expect(path).toBe(
      "/api/v1/substrate.reamde.dev/core/agent/substrate.reamde.dev%2Fassistant%2Fmoss/voice"
    )
    expect(
      toWebSocketURL("https://home.example.com", `${path}?ticket=abc`)
    ).toBe(
      "wss://home.example.com/api/v1/substrate.reamde.dev/core/agent/substrate.reamde.dev%2Fassistant%2Fmoss/voice?ticket=abc"
    )
  })
})
