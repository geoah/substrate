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
