// @vitest-environment node
import { build } from "vite"
import { expect, it, vi } from "vitest"

it("ships the voice processor as a same-origin script under the console CSP", async () => {
  // Force even large assets to inline so this still catches a missing
  // no-inline flag if the processor grows past Vite's default threshold.
  const result = await build({
    configFile: false,
    logLevel: "silent",
    build: {
      write: false,
      assetsInlineLimit: () => true,
      rolldownOptions: {
        input: `${import.meta.dirname}/audio-worklet.ts`,
        preserveEntrySignatures: "strict",
      },
    },
  })
  if (!("output" in result)) throw new Error("Expected one browser build")
  const processor = result.output.find(
    (file) => file.type === "asset" && file.fileName.endsWith(".js")
  )
  expect(processor).toBeDefined()
  expect(result.output[0].code).toContain(`/${processor?.fileName}`)
})

it("plays a long answer whole when it arrives at once", async () => {
  interface Processor {
    port: { onmessage: (e: { data: unknown }) => void }
    process: (inputs: unknown[], outputs: Float32Array[][]) => boolean
  }
  let made: (new () => Processor) | undefined
  vi.stubGlobal("sampleRate", 24000)
  vi.stubGlobal(
    "AudioWorkletProcessor",
    class {
      port = { postMessage() {} }
    }
  )
  vi.stubGlobal("registerProcessor", (_: string, processor: typeof made) => {
    made = processor
  })
  // @ts-expect-error The audio thread's own script has no types.
  await import("./voice-processor.js")
  const voice = new made!()
  const minute = 24000 * 60
  voice.port.onmessage({
    data: { type: "enqueue", epoch: 1, pcm: new Int16Array(minute).fill(9000) },
  })
  let heard = 0
  for (let at = 0; at < minute; at += 128) {
    const block = new Float32Array(128)
    voice.process([], [[block]])
    heard += block.filter(Boolean).length
  }
  vi.unstubAllGlobals()
  expect(heard).toBe(minute)
})

it("opens the microphone only when a muted session is first unmuted", async () => {
  const track = { stop: vi.fn() }
  const getUserMedia = vi.fn(async () => ({ getTracks: () => [track] }))
  const connect = vi.fn()
  const postMessage = vi.fn()
  vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } })
  vi.stubGlobal("window", {
    AudioContext: class {
      state = "running"
      destination = {}
      audioWorklet = { addModule: async () => {} }
      createMediaStreamSource = () => ({ connect, disconnect() {} })
      close = async () => {}
    },
  })
  vi.stubGlobal(
    "AudioWorkletNode",
    class {
      port = { postMessage, onmessage: null }
      connect() {}
      disconnect() {}
    }
  )
  const { openVoiceAudio } = await import("./audio-worklet")
  const quiet = { onCapturePCM() {}, onLevels() {} }
  const audio = await openVoiceAudio({ ...quiet, muted: true })
  void audio.setMuted(true)
  expect(getUserMedia).not.toHaveBeenCalled()
  await Promise.all([audio.setMuted(false), audio.setMuted(false)])
  expect(getUserMedia).toHaveBeenCalledOnce()
  expect(connect).toHaveBeenCalledOnce()
  expect(postMessage).toHaveBeenLastCalledWith({ type: "mute", muted: false })
  void audio.setMuted(true)
  void audio.setMuted(false)
  expect(getUserMedia).toHaveBeenCalledOnce()
  await audio.stop()
  expect(track.stop).toHaveBeenCalledOnce()

  // Muted again at the permission prompt, it opens muted.
  const again = await openVoiceAudio({ ...quiet, muted: true })
  const asked = again.setMuted(false)
  void again.setMuted(true)
  await asked
  expect(postMessage).toHaveBeenLastCalledWith({ type: "mute", muted: true })
  await again.stop()
  track.stop.mockClear()
  connect.mockClear()

  // A session ended at the permission prompt leaves no microphone open.
  const ended = await openVoiceAudio({ ...quiet, muted: true })
  const opening = ended.setMuted(false)
  await ended.stop()
  await opening
  expect(track.stop).toHaveBeenCalledOnce()
  expect(connect).not.toHaveBeenCalled()
  vi.unstubAllGlobals()
})
