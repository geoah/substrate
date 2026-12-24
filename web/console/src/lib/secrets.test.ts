import { describe, expect, it } from "vitest"

import type { SubstrateRecord } from "@/lib/api/types"
import {
  cleanSecretValue,
  freeSecretName,
  heldValues,
  isOwnSecret,
  otherSecrets,
  packageSecrets,
  secretAgents,
  secretIdFor,
  secretUses,
  takesMoves,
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
    expect(takesMoves({ id: long })).toBe(true)
  })

  it("never proposes an id that is taken", () => {
    expect(
      secretIdFor("GitHub token", ["github-token", "github-token-2"])
    ).toBe("github-token-3")
  })
})

it("proposes a name that no secret has", () => {
  const secrets = ["Notes token", "notes token 2"].map((displayName) =>
    record(`${CORE}/secret`, "x", { displayName })
  )
  expect(freeSecretName("Shop token", secrets)).toBe("Shop token")
  expect(freeSecretName("Notes Token ", secrets)).toBe("Notes Token 3")
  expect(freeSecretName("", secrets)).toBe("")
})

it("keeps the last line break of a private key alone", () => {
  expect(cleanSecretValue(" demo-token\n")).toBe("demo-token")
  const key = "-----BEGIN PRIVATE KEY-----\nAA\n-----END PRIVATE KEY-----"
  expect(cleanSecretValue(`${key}\n\n`)).toBe(`${key}\n`)
})

it("tells the owner's own secrets from a package's and from the rest", () => {
  const ids = ["GitHub_Webhook", "hooks/shop", "example.com/weather/apiKey"]
  const records = ids.map((id) => record(`${CORE}/secret`, id))
  expect(records.filter(isOwnSecret).map((r) => r.id)).toEqual([ids[0]])
  expect(otherSecrets(records).map((r) => r.id)).toEqual([ids[1]])
  expect(takesMoves({ id: "GitHub_Webhook" })).toBe(false)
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
      "Repository access",
      "Variable NPM_TOKEN",
      "SSH key",
      "Weather key",
    ])
  })

  it("names the agents with a grant on what uses it, and no others", () => {
    const connection = record(`${LLM}/mcpserver`, "one", {
      requireGrant: true,
      authTokenFrom: secret("s"),
    })
    const agents = (...grants: SubstrateRecord[]) =>
      secretAgents(secretUses([connection, ...grants]).get("s") ?? [], 4)
    expect(agents(grant("g", "one"), grant("h", "one"))).toBe("Helper")
    expect(agents(grant("g", "other"))).toBe("")
    expect(agents(grant("g", "one", { tools: [] }))).toBe("")
    expect(
      agents({ ...grant("g", "one"), deletedAt: "2026-01-02T00:00:00Z" })
    ).toBe("")
  })

  it("says that a connection which asks for no grant is open to agents", () => {
    const connection = (id: string, properties = {}) =>
      record(`${LLM}/mcpserver`, id, {
        authTokenFrom: secret("s"),
        ...properties,
      })
    const agents = (...records: SubstrateRecord[]) =>
      secretAgents(secretUses(records).get("s") ?? [], 4)
    expect(agents(connection("one"), grant("g", "one"))).toBe(
      "Any agent that may use this connection"
    )
    expect(agents(connection("one"), connection("two"))).toBe(
      "Any agent that may use One and Two"
    )
    expect(
      agents(
        connection("one"),
        connection("two", { requireGrant: true }),
        grant("g", "two")
      )
    ).toBe("Helper, and any agent that may use One")
    // The connection of an environment always asks.
    expect(agents(connection("one"), record(`${LLM}/environment`, "one"))).toBe(
      ""
    )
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

describe("heldValues", () => {
  const properties = (record: SubstrateRecord) =>
    heldValues(record).map((v) => [v.property, v.header, v.proposed])

  it("lists what a connection keeps to itself, header by header", () => {
    expect(
      properties(
        record(`${LLM}/mcpserver`, "tools", {
          label: "Tools",
          auth: { type: "headers", secretHeaderNames: ["X-Key", "X-Team"] },
          authSecretHeaders: "<redacted>",
          oauthClientSecret: "<redacted>",
          authTokenFrom: secret("github-token"),
          secretHeadersFrom: [
            { name: "x-team", secret: secret("github-token") },
          ],
        })
      )
    ).toEqual([
      ["oauthClientSecret", undefined, "Tools client secret"],
      ["authSecretHeaders", "X-Key", "Tools X-Key"],
    ])
  })

  it("knows a model's key, a repository token and a package's secret", () => {
    const value = "<redacted>"
    expect([
      ...properties(record(`${LLM}/provider`, "openai", { apiKey: value })),
      ...properties(
        record(`${LLM}/environment`, "shop", { checkoutToken: value })
      ),
      ...properties(
        record(`${CORE}/secret`, "example.com/weather/apiKey", {
          displayName: "Weather key",
          value,
        })
      ),
    ]).toEqual([
      ["apiKey", undefined, "OpenAI API key"],
      ["checkoutToken", undefined, "Shop repository token"],
      ["value", undefined, "Weather key"],
    ])
  })

  it("has nothing to say about the owner's own secrets or a reference", () => {
    expect(
      properties(record(`${CORE}/secret`, "github-token", { value: "x" }))
    ).toEqual([])
    expect(
      properties(
        record(`${LLM}/provider`, "openai", { apiKeyFrom: secret("a") })
      )
    ).toEqual([])
  })
})
