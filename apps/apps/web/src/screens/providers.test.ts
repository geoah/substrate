import { SubstrateClient } from "@substrate/client"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
// eslint-disable-next-line no-restricted-imports -- apps-web does not depend on @substrate/testing, and adding it would change the lockfile
import { FakeSubstrate } from "../../../../kit/web/testing/src/index"
import { builderRowHasKey } from "./providers"

const PROVIDER = "substrate.reamde.dev/llm/provider"

let fake: FakeSubstrate
let client: SubstrateClient

/** The next read of the operator's defaults answers these items. */
function operatorAnswers(items: Record<string, unknown>[]) {
  fake.fail({ method: "GET", path: /^\/api\/v1\/operator\/defaults$/ }, 200, {
    operator: { name: "Example" },
    items,
  })
}

beforeEach(() => {
  fake = new FakeSubstrate()
  vi.stubGlobal("fetch", fake.fetch)
  client = new SubstrateClient(fake.origin, "tok")
  // The three rows a registration seeds, none with a key.
  for (const id of ["anthropic", "openai", "gemini"])
    fake.seed(PROVIDER, id, { label: id })
})
afterEach(() => {
  vi.unstubAllGlobals()
})

describe("builderRowHasKey", () => {
  it("is false where no row has a key and the server has no operator read", async () => {
    await expect(builderRowHasKey(client)).resolves.toBe(false)
  })

  it("is true where a row the builder runs on holds its own key", async () => {
    fake.seed(PROVIDER, "openai", { label: "openai", apiKey: "•••" })
    await expect(builderRowHasKey(client)).resolves.toBe(true)
  })

  it("is true where the operator serves a builder row and its model", async () => {
    operatorAnswers([
      {
        id: "llm/anthropic",
        slot: "llm",
        source: "operator",
        operatorOffers: true,
        readiness: "ready",
        models: ["claude-opus-5-5", "claude-haiku-5-5"],
      },
    ])
    await expect(builderRowHasKey(client)).resolves.toBe(true)
  })

  it("is true where the operator serves a row and names no models", async () => {
    operatorAnswers([
      {
        id: "llm/openai",
        slot: "llm",
        source: "operator",
        operatorOffers: true,
        readiness: "ready",
      },
    ])
    await expect(builderRowHasKey(client)).resolves.toBe(true)
  })

  it.each([
    [
      "the operator's key does not allow the builder's model",
      {
        id: "llm/anthropic",
        source: "operator",
        readiness: "ready",
        models: ["claude-haiku-5-5"],
      },
    ],
    [
      "the row is not set up",
      { id: "llm/anthropic", source: "none", readiness: "not-set-up" },
    ],
    [
      "the operator's key is failing",
      { id: "llm/anthropic", source: "operator", readiness: "failing" },
    ],
    [
      "the operator pays for another slot alone",
      { id: "embeddings", source: "operator", readiness: "ready" },
    ],
    [
      "the operator serves a row the builder does not run on",
      { id: "llm/mistral", source: "operator", readiness: "ready" },
    ],
  ])("is false where %s", async (_, item) => {
    operatorAnswers([item])
    await expect(builderRowHasKey(client)).resolves.toBe(false)
  })

  it("fails where the operator's read fails, so the note says nothing", async () => {
    fake.fail({ method: "GET", path: /^\/api\/v1\/operator\/defaults$/ }, 503)
    await expect(builderRowHasKey(client)).rejects.toThrow()
  })

  it("reads the builder agent's runsOn models for custom provider rows", async () => {
    fake.seed(PROVIDER, "openrouter", { label: "OpenRouter", apiKey: "•••" })
    fake.seed("substrate.reamde.dev/llm/model", "openrouter:claude-opus", {
      provider: { ref: `${PROVIDER}/openrouter` },
      model: "claude-opus",
    })
    fake.seed("substrate.reamde.dev/core/agent", "~/apps/builder", {
      runsOn: ["substrate.reamde.dev/llm/model/openrouter:claude-opus"],
    })
    await expect(builderRowHasKey(client)).resolves.toBe(true)
  })

  it("reads the builder agent's direct provider property too", async () => {
    fake.seed(PROVIDER, "bedrock", { label: "Bedrock", apiKey: "•••" })
    fake.seed("substrate.reamde.dev/core/agent", "~/apps/builder", {
      provider: { ref: `${PROVIDER}/bedrock` },
      model: "claude-sonnet",
    })
    await expect(builderRowHasKey(client)).resolves.toBe(true)
  })
})
