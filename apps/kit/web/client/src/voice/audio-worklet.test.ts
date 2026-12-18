// @vitest-environment node
import { build } from "vite"
import { expect, it } from "vitest"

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
