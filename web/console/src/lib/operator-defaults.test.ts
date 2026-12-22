/** The rules the Providers page reads the operator's defaults by: where an
 * AI model row's key comes from and the pill it wears, whose key a card
 * names, the operator's name, and the allowance read in the reader's own
 * time zone (the suite runs in Europe/Athens, UTC+2 in November). */

import { describe, expect, it } from "vitest"

import type { OperatorDefault, SubstrateRecord } from "@/lib/api/types"

import {
  billingModeLabel,
  cardState,
  modelKey,
  modelName,
  modelWhoseKey,
  operatorWords,
  packageWhoseKey,
  percentOf,
  providerBillingMode,
  resetWords,
  searchFailure,
  spendSplit,
  stateResolves,
  uncheckedKey,
  welcomeFacts,
} from "./operator-defaults"

function row(id: string, properties: Record<string, unknown> = {}) {
  return { id, properties } as unknown as SubstrateRecord
}

function item(
  over: Partial<OperatorDefault> & Pick<OperatorDefault, "id">
): OperatorDefault {
  return {
    slot: "llm",
    label: over.id,
    source: "operator",
    operatorOffers: true,
    readiness: "ready",
    ...over,
  }
}

const CRANE = operatorWords({ name: "Crane" })

describe("searchFailure and cardState", () => {
  const embeddings = (over: Partial<OperatorDefault>) =>
    item({
      id: "embeddings",
      slot: "embeddings",
      target: "substrate.reamde.dev/llm/provider/openai",
      ...over,
    })

  it("names a refused search key on the card the embeddings item names alone", () => {
    const items = [
      embeddings({
        readiness: "failing",
        message: "OpenAI refused the key (401)",
      }),
    ]
    expect(searchFailure(items, "openai")).toBe("OpenAI refused the key (401)")
    expect(searchFailure(items, "gemini")).toBeUndefined()
    expect(searchFailure([embeddings({})], "openai")).toBeUndefined()
    expect(
      searchFailure(
        [embeddings({ readiness: "not-set-up", message: "no row" })],
        "openai"
      )
    ).toBeUndefined()
  })

  it("turns On into Needs attention where search fails, and leaves the rest", () => {
    expect(cardState({ state: "on" }, "OpenAI refused the key (401)")).toBe(
      "attention"
    )
    expect(cardState({ state: "on" }, undefined)).toBe("on")
    expect(cardState({ state: "setup" }, "refused")).toBe("setup")
    expect(cardState({ state: "checking" }, "refused")).toBe("checking")
  })
})

describe("modelKey", () => {
  it("reads the operator's item: On, Set up, Needs attention", () => {
    expect(modelKey(row("openai"), item({ id: "llm/openai" })).state).toBe("on")
    expect(
      modelKey(
        row("openai"),
        item({ id: "llm/openai", source: "none", readiness: "not-set-up" })
      ).state
    ).toBe("setup")
    const failing = modelKey(
      row("openai", { apiKey: "••••" }),
      item({
        id: "llm/openai",
        source: "own",
        readiness: "failing",
        message: "401",
      })
    )
    expect(failing).toMatchObject({ state: "attention", message: "401" })
  })

  it("says a row with no key needs one, never in the server's words", () => {
    const keyless = modelKey(
      row("gemini", { label: "gemini" }),
      item({
        id: "llm/gemini",
        source: "none",
        operatorOffers: false,
        readiness: "not-set-up",
        message: "no apiKey: add your own key to the row to use it",
      })
    )
    expect(keyless).toMatchObject({ state: "setup", status: "Needs a key" })
    expect(keyless.message).toBeUndefined()
    expect(modelKey(row("gemini"), undefined).status).toBe("Needs a key")
  })

  it("keeps the server's reason where a key of the row's own does not resolve", () => {
    const broken = modelKey(
      row("proxy", { apiKey: "••••" }),
      item({
        id: "llm/proxy",
        source: "own",
        operatorOffers: false,
        readiness: "not-set-up",
        message: 'llm/provider row "proxy" declares no wire',
      })
    )
    expect(broken.state).toBe("setup")
    expect(broken.status).toBeUndefined()
    expect(broken.message).toBe('llm/provider row "proxy" declares no wire')
  })

  it("names the operator's models only where its key serves the row", () => {
    const models = ["gpt-5"]
    expect(
      modelKey(row("openai"), item({ id: "llm/openai", models })).models
    ).toEqual(models)
    expect(
      modelKey(row("openai"), item({ id: "llm/openai", source: "own", models }))
        .models
    ).toBeUndefined()
  })

  it("falls back to the row's own key without the operator's read", () => {
    expect(modelKey(row("a", { apiKey: "••••" }), undefined)).toEqual({
      state: "on",
      source: "own",
      operatorOffers: false,
    })
    expect(modelKey(row("a"), undefined).state).toBe("setup")
  })
})

describe("uncheckedKey", () => {
  it("never says Set up while the operator's read is unanswered or failed", () => {
    expect(uncheckedKey(row("a"), "checking")).toEqual({
      state: "checking",
      source: undefined,
      operatorOffers: false,
    })
    // A key of its own is the row's: the operator's is used only where the
    // row holds none.
    expect(uncheckedKey(row("a", { apiKey: "••••" }), "unchecked")).toEqual({
      state: "unchecked",
      source: "own",
      operatorOffers: false,
    })
    expect(stateResolves("checking")).toBeUndefined()
    expect(stateResolves("unchecked")).toBeUndefined()
    expect(stateResolves("setup")).toBe(false)
    expect(stateResolves("attention")).toBe(true)
  })
})

describe("modelWhoseKey", () => {
  it("names the operator's models in plain English, and your key plainly", () => {
    expect(
      modelWhoseKey(
        { state: "on", source: "operator", models: ["gpt-5", "gpt-5-mini"] },
        CRANE
      )
    ).toBe("Using Crane’s key, for gpt-5 and gpt-5-mini.")
    expect(modelWhoseKey({ state: "on", source: "operator" }, CRANE)).toBe(
      "Using Crane’s key"
    )
    expect(modelWhoseKey({ state: "on", source: "own" }, CRANE)).toBe(
      "Using your key"
    )
    expect(
      modelWhoseKey({ state: "checking", source: undefined }, CRANE)
    ).toBeUndefined()
  })
})

describe("names", () => {
  it("titles a row by its label, the seeded labels as the vendor's name", () => {
    expect(modelName(row("openai", { label: "openai" }))).toBe("OpenAI")
    expect(modelName(row("router", { label: "OpenRouter" }))).toBe("OpenRouter")
    expect(modelName(row("gemini"))).toBe("Gemini")
  })

  it("titles the well-known rows by the vendor's name, and a person's own label as written", () => {
    expect(modelName(row("azure", { label: "azure" }))).toBe("Azure OpenAI")
    expect(modelName(row("router", { label: "openrouter" }))).toBe("OpenRouter")
    expect(modelName(row("local", { label: "ollama" }))).toBe("Ollama")
    expect(modelName(row("gw", { label: "My gateway" }))).toBe("My gateway")
    expect(modelName(row("gw", { label: "my gateway" }))).toBe("my gateway")
  })

  it("names the operator by its site name, or as this server", () => {
    expect(CRANE.possessive).toBe("Crane’s")
    expect(operatorWords({}).Name).toBe("This server")
    expect(operatorWords(undefined).possessive).toBe("this server’s")
    expect(operatorWords({ name: "  " }).name).toBe("this server")
  })
})

describe("packageWhoseKey", () => {
  const pkg = "providers.substrate.reamde.dev/firecrawl"

  it("names the operator's tool key, and the reader's own where they replaced it", () => {
    const tool = item({ id: `function/${pkg}`, slot: "function" })
    expect(packageWhoseKey([tool], pkg, "Firecrawl", CRANE)).toEqual({
      line: "Using Crane’s key",
      notice: undefined,
    })
    expect(
      packageWhoseKey([{ ...tool, source: "own" }], pkg, "Firecrawl", CRANE)
    ).toEqual({ line: "Using your key" })
  })

  it("says nothing where the operator is not in the picture", () => {
    const own = item({
      id: `function/${pkg}`,
      slot: "function",
      source: "own",
      operatorOffers: false,
    })
    expect(packageWhoseKey([own], pkg, "Firecrawl", CRANE)).toBeUndefined()
    expect(packageWhoseKey([], pkg, "Firecrawl", CRANE)).toBeUndefined()
  })
})

describe("the allowance", () => {
  it("says when it resets in the reader's own time, and how soon", () => {
    const resetsAt = "2026-11-07T00:00:00Z"
    expect(resetWords(resetsAt, Date.parse("2026-11-06T13:20:00Z"))).toBe(
      "Resets at 02:00, in 10 hours"
    )
    expect(resetWords(resetsAt, Date.parse("2026-11-06T23:59:30Z"))).toBe(
      "Resets at 02:00, in under a minute"
    )
    expect(resetWords(resetsAt, Date.parse("2026-11-06T23:15:00Z"))).toBe(
      "Resets at 02:00, in 45 minutes"
    )
  })

  it("splits today's spend by slot, leaving out the ones that spent nothing", () => {
    expect(
      spendSplit({
        centsPerDay: 200,
        usedCents: 37,
        resetsAt: "2026-11-07T00:00:00Z",
        bySlot: [
          { slot: "llm", cents: 31 },
          { slot: "embeddings", cents: 6 },
          { slot: "function", cents: 0 },
        ],
      }).map((s) => [s.word, s.cents])
    ).toEqual([
      ["chat", 31],
      ["search by meaning", 6],
    ])
  })

  it("fills a share of the day's limit, and no further", () => {
    expect(percentOf(50, 200)).toBe(25)
    expect(percentOf(250, 200)).toBe(100)
    expect(percentOf(5, 0)).toBe(100)
  })
})

describe("welcomeFacts", () => {
  it("names what works on the operator's keys and the accounts waiting on the reader", () => {
    expect(
      welcomeFacts([
        item({ id: "llm/openai" }),
        item({ id: "embeddings", slot: "embeddings" }),
        item({ id: "llm/gemini", source: "own" }),
        item({
          id: "oauth/google",
          slot: "oauth",
          label: "Google",
          readiness: "needs-connect",
        }),
      ])
    ).toEqual({ works: ["chat", "search by meaning"], connect: ["Google"] })
  })

  it("names an account to connect by its brand, though the server labels it by its package word", () => {
    expect(
      welcomeFacts([
        item({
          id: "oauth/providers.substrate.reamde.dev/google",
          slot: "oauth",
          label: "google",
          target: "providers.substrate.reamde.dev/google",
          readiness: "needs-connect",
        }),
        item({
          id: "oauth/providers.substrate.reamde.dev/whoop",
          slot: "oauth",
          label: "whoop",
          target: "providers.substrate.reamde.dev/whoop",
          readiness: "reconnect-needed",
        }),
        item({
          id: "oauth/providers.substrate.reamde.dev/github",
          slot: "oauth",
          label: "github",
          target: "providers.substrate.reamde.dev/github",
          readiness: "needs-connect",
        }),
      ]).connect
    ).toEqual(["Google", "WHOOP", "GitHub"])
  })

  it("names a tool by what it does, never by its vendor, after chat and search by meaning", () => {
    expect(
      welcomeFacts([
        item({ id: "embeddings", slot: "embeddings" }),
        item({ id: "llm/openai" }),
        item({
          id: "function/providers.substrate.reamde.dev/firecrawl",
          slot: "function",
          label: "Firecrawl",
          target: "providers.substrate.reamde.dev/firecrawl",
        }),
        item({
          id: "function/providers.substrate.reamde.dev/other",
          slot: "function",
          label: "Othervendor",
        }),
      ]).works
    ).toEqual([
      "chat",
      "search by meaning",
      "web search",
      "tools for your agents",
    ])
  })
})

describe("a row on a plan's credits", () => {
  it("says what pays for it", () => {
    const credits = row("claude-team", { billingMode: "plancredits" })
    expect(providerBillingMode(credits)).toBe("plancredits")
    expect(providerBillingMode(row("anthropic", {}))).toBe("apikey")
    expect(billingModeLabel("plancredits")).toBe("Plan credits")
    const on = { state: "on", source: "own" } as const
    expect(modelWhoseKey(on, CRANE, credits)).toBe("Using plan credits")
    expect(
      modelWhoseKey(
        on,
        CRANE,
        row("claude-work", { billingMode: "plancredits", organization: "Acme" })
      )
    ).toBe("Using Acme’s plan credits")
    expect(modelWhoseKey(on, CRANE, row("anthropic", {}))).toBe(
      modelWhoseKey(on, CRANE)
    )
  })
})

describe("a row on a subscription", () => {
  it("says what pays for it and whether it is connected", () => {
    const sub = row("chatgpt-personal", {
      authType: "oauth2",
      billingMode: "subscription",
      oauthSession: { status: "disconnected" },
    })
    expect(providerBillingMode(sub)).toBe("subscription")
    expect(billingModeLabel("subscription")).toBe("Subscription")
    expect(modelKey(sub, undefined)).toMatchObject({
      state: "setup",
      status: "Not connected",
    })

    const revoked = row("chatgpt-work", {
      authType: "oauth2",
      oauthSession: { status: "revoked", lastError: "Token revoked" },
    })
    expect(modelKey(revoked, undefined)).toMatchObject({
      state: "attention",
      message: "Token revoked",
    })

    expect(modelWhoseKey({ state: "on", source: "own" }, CRANE, sub)).toBe(
      "Included in ChatGPT subscription"
    )
  })
})
