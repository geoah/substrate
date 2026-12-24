import { describe, expect, it } from "vitest"

import type { SubstrateRecord } from "@/lib/api/types"
import {
  isOwnSecret,
  packageSecrets,
  secretAgents,
  secretIdFor,
  secretUses,
} from "@/lib/secrets"

const CORE = "substrate.reamde.dev/core"
const LLM = "substrate.reamde.dev/llm"

function record(
  kind: string,
  id: string,
  properties: Record<string, unknown> = {}
): SubstrateRecord {
  return {
    kind,
    id,
    properties,
    labels: {},
    version: 1,
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  }
}
const secret = (id: string) => ({ ref: `${CORE}/secret/${id}` })

describe("secretIdFor", () => {
  it("makes an id the server takes from any name", () => {
    expect(secretIdFor("GitHub token", [])).toBe("github-token")
    expect(secretIdFor("  Clé d’accès: 2  ", [])).toBe("cle-d-acces-2")
    expect(secretIdFor("鍵", [])).toBe("secret")
    const long = secretIdFor("a".repeat(200), ["a".repeat(56)])
    expect(isOwnSecret({ id: long })).toBe(true)
  })

  it("never proposes an id that is taken", () => {
    expect(
      secretIdFor("GitHub token", ["github-token", "github-token-2"])
    ).toBe("github-token-3")
  })
})

it("tells the owner's own secrets from a package's", () => {
  expect(isOwnSecret({ id: "github-token" })).toBe(true)
  expect(isOwnSecret({ id: "example.com/weather/apiKey" })).toBe(false)
  expect(
    packageSecrets([
      record(`${CORE}/secret`, "github-token"),
      record(`${CORE}/secret`, "example.com/weather/apiKey"),
      record(`${CORE}/setting`, "example.com/weather/units"),
    ]).map((s) => [s.record.id, s.packageName])
  ).toEqual([["example.com/weather/apiKey", "Weather"]])
})

describe("secretUses", () => {
  const grant = (id: string, on: string, properties = {}) =>
    record(`${LLM}/grant`, id, {
      agent: { ref: `${LLM}/agent/example.com/helper/helper` },
      provider: { ref: `${LLM}/mcpserver/${on}` },
      tools: ["read_file"],
      ...properties,
    })

  it("finds every place a record can name a secret", () => {
    const uses = secretUses([
      record(`${LLM}/mcpserver`, "one", {
        label: "One",
        authTokenFrom: secret("s"),
        oauthClientSecretFrom: secret("s"),
        secretHeadersFrom: [{ name: "X-Key", secret: secret("s") }],
      }),
      record(`${LLM}/provider`, "openai", { apiKeyFrom: secret("s") }),
      record(`${LLM}/environment`, "shop", {
        label: "Shop",
        checkoutTokenFrom: secret("s"),
        variables: [
          { name: "NODE_ENV", value: "test" },
          { name: "NPM_TOKEN", from: secret("s") },
        ],
      }),
      record(`${LLM}/environmentprovider`, "box", {
        ssh: { address: "box.example.com", key: secret("s") },
      }),
      record(`${CORE}/secret`, "example.com/weather/apiKey", {
        displayName: "Weather key",
        valueFrom: secret("s"),
      }),
    ])
    expect(uses.get("s")?.map((use) => use.as)).toEqual([
      "Bearer token",
      "Client secret",
      "Header X-Key",
      "API key",
      "Repository token",
      "Variable NPM_TOKEN",
      "SSH key",
      "Weather key",
    ])
  })

  it("names the agents with a grant on what uses it, and no others", () => {
    const connection = record(`${LLM}/mcpserver`, "one", {
      authTokenFrom: secret("s"),
    })
    const agents = (...grants: SubstrateRecord[]) =>
      secretAgents(secretUses([connection, ...grants]).get("s") ?? [])
    expect(agents(grant("g", "one"), grant("h", "one"))).toHaveLength(1)
    expect(agents(grant("g", "other"))).toEqual([])
    expect(agents(grant("g", "one", { tools: [] }))).toEqual([])
    expect(
      agents({ ...grant("g", "one"), deletedAt: "2026-01-02T00:00:00Z" })
    ).toEqual([])
  })

  it("leaves out what was deleted", () => {
    expect(
      secretUses([
        {
          ...record(`${LLM}/provider`, "openai", { apiKeyFrom: secret("s") }),
          deletedAt: "2026-01-02T00:00:00Z",
        },
      ]).size
    ).toBe(0)
  })
})
