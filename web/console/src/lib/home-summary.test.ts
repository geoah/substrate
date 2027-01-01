import { describe, expect, it } from "vitest"

import type { BundleStatus } from "@/lib/api/types"
import { dataSummary, namesSummary, providersSummary } from "./home-summary"

function status(over: Partial<BundleStatus>): BundleStatus {
  return {
    id: "providers.substrate.reamde.dev/google",
    name: "google",
    authority: "providers.substrate.reamde.dev",
    package: "google",
    installed: true,
    enabled: true,
    accounts: 0,
    functions: 4,
    kinds: 14,
    liveRecords: 0,
    provider: true,
    ...over,
  }
}

describe("providersSummary", () => {
  it("counts providers and leaves samples, standard collections and add-ons out", () => {
    const summary = providersSummary([
      status({ accounts: 1 }),
      status({
        id: "~/tasks",
        authority: "~",
        package: "tasks",
        provider: false,
      }),
      status({
        id: "substrate.reamde.dev/clinical",
        authority: "substrate.reamde.dev",
        package: "clinical",
        provider: false,
      }),
      status({
        id: "providers.substrate.reamde.dev/slacklive",
        package: "slacklive",
        addonFor: "providers.substrate.reamde.dev/slack",
      }),
    ])
    expect(summary).toEqual({ big: "1 in use", sub: "1 connected" })
  })

  it("summarizes disconnected providers and AI models concisely", () => {
    expect(
      providersSummary(
        [
          status({ accounts: 1 }),
          status({ id: "providers.substrate.reamde.dev/linear", accounts: 0 }),
          status({
            id: "providers.substrate.reamde.dev/notion",
            setup: [{ code: "missing", message: "no config" }],
          }),
        ],
        ["OpenAI", "Anthropic"]
      )
    ).toEqual({
      big: "5 in use",
      sub: "1 connected · 2 need attention · 2 AI models",
    })
    expect(providersSummary([], ["OpenAI"])).toEqual({
      big: "1 in use",
      sub: "1 AI model",
    })
  })

  it("invites a first provider when there is none", () => {
    expect(providersSummary([]).big).toBe("None in use")
  })
})

describe("dataSummary and namesSummary", () => {
  it("reads counts in words", () => {
    expect(dataSummary(12, 2, 5)).toEqual({
      big: "12 collections",
      sub: "5 built in · 2 providers",
    })
    expect(dataSummary(1, 0, 1)).toEqual({
      big: "1 collection",
      sub: "1 built in",
    })
    expect(namesSummary(["a", "b", "c"])).toBe("a, b and c")
    expect(namesSummary(["a", "b", "c", "d", "e"])).toBe("a, b and 3 more")
  })
})
